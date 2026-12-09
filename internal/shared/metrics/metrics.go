// Package metrics публикует метрики Prometheus и HTTP-middleware.
package metrics

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const providerTimeout = 2 * time.Second

// Options содержит провайдеры бизнес-метрик и логгер.
type Options struct {
	Logger        *slog.Logger
	OutboxPending func(ctx context.Context) (float64, error)
	ReviewPending func(ctx context.Context) (float64, error)
	AIDailyCost   func(ctx context.Context) (float64, error)
	AIDailyBudget func() float64
}

// Metrics содержит реестр и метрики приложения.
type Metrics struct {
	registry *prometheus.Registry
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
	inFlight prometheus.Gauge
}

// New создаёт отдельный реестр метрик.
func New(opts Options) *Metrics {
	registry := prometheus.NewRegistry()
	registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	requests := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "Число HTTP-запросов по методу, маршруту и классу статуса.",
	}, []string{"method", "route", "status"})

	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "Длительность HTTP-запросов в секундах.",
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
	}, []string{"method", "route"})

	inFlight := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "http_requests_in_flight",
		Help: "Число HTTP-запросов, обрабатываемых в данный момент.",
	})

	registry.MustRegister(requests, duration, inFlight)
	registry.MustRegister(newBusinessCollector(opts))

	return &Metrics{
		registry: registry,
		requests: requests,
		duration: duration,
		inFlight: inFlight,
	}
}

// Middleware измеряет HTTP-запросы по шаблону маршрута.
func (m *Metrics) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		m.inFlight.Inc()
		c.Next()
		m.inFlight.Dec()

		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		method := c.Request.Method
		status := statusClass(c.Writer.Status())
		m.requests.WithLabelValues(method, route, status).Inc()
		m.duration.WithLabelValues(method, route).Observe(time.Since(start).Seconds())
	}
}

// Handler отдаёт метрики; непустой токен защищает маршрут.
func (m *Metrics) Handler(token string) http.Handler {
	handler := promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token != "" {
			provided := requestToken(r)
			switch {
			case provided == "":
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			case subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1:
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}

		handler.ServeHTTP(w, r)
	})
}

// Registry возвращает реестр для проверок.
func (m *Metrics) Registry() *prometheus.Registry {
	return m.registry
}

func requestToken(r *http.Request) string {
	if header := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(header, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	}

	return strings.TrimSpace(r.Header.Get("X-Metrics-Token"))
}

func statusClass(code int) string {
	switch {
	case code >= 200 && code < 300:
		return "2xx"
	case code >= 300 && code < 400:
		return "3xx"
	case code >= 400 && code < 500:
		return "4xx"
	case code >= 500 && code < 600:
		return "5xx"
	default:
		return strconv.Itoa(code)
	}
}

type businessCollector struct {
	logger   *slog.Logger
	outbox   func(context.Context) (float64, error)
	review   func(context.Context) (float64, error)
	aiCost   func(context.Context) (float64, error)
	aiBudget func() float64

	outboxDesc   *prometheus.Desc
	reviewDesc   *prometheus.Desc
	aiCostDesc   *prometheus.Desc
	aiBudgetDesc *prometheus.Desc
}

func newBusinessCollector(opts Options) *businessCollector {
	return &businessCollector{
		logger:       opts.Logger,
		outbox:       opts.OutboxPending,
		review:       opts.ReviewPending,
		aiCost:       opts.AIDailyCost,
		aiBudget:     opts.AIDailyBudget,
		outboxDesc:   prometheus.NewDesc("notify_outbox_pending", "Число писем, ожидающих отправки.", nil, nil),
		reviewDesc:   prometheus.NewDesc("review_queue_pending", "Число работ в очереди ручной проверки.", nil, nil),
		aiCostDesc:   prometheus.NewDesc("ai_daily_cost", "Стоимость AI за текущие сутки.", nil, nil),
		aiBudgetDesc: prometheus.NewDesc("ai_daily_budget", "Суточный бюджет AI.", nil, nil),
	}
}

func (c *businessCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.outboxDesc
	ch <- c.reviewDesc
	ch <- c.aiCostDesc
	ch <- c.aiBudgetDesc
}

func (c *businessCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), providerTimeout)
	defer cancel()

	c.collectGauge(ctx, ch, c.outboxDesc, "notify_outbox_pending", c.outbox)
	c.collectGauge(ctx, ch, c.reviewDesc, "review_queue_pending", c.review)
	c.collectGauge(ctx, ch, c.aiCostDesc, "ai_daily_cost", c.aiCost)
	if c.aiBudget != nil {
		ch <- prometheus.MustNewConstMetric(c.aiBudgetDesc, prometheus.GaugeValue, c.aiBudget())
	}
}

func (c *businessCollector) collectGauge(ctx context.Context, ch chan<- prometheus.Metric, desc *prometheus.Desc, name string, provider func(context.Context) (float64, error)) {
	if provider == nil {
		return
	}

	value, err := provider(ctx)
	if err != nil {
		if c.logger != nil {
			c.logger.Warn("не удалось прочитать метрику", "metric", name, "error", err)
		}
		return
	}

	ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, value)
}

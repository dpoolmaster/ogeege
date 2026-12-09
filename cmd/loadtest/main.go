// Command loadtest запускает воспроизводимый нагрузочный профиль.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type config struct {
	base        string
	profile     string
	concurrency int
	duration    time.Duration
	reportPath  string
	exam        string
	topic       string
	session     string
	email       string
	password    string
	aiDisabled  bool
	timeout     time.Duration
}

type sample struct {
	path    string
	elapsed time.Duration
	err     bool
}

type collector struct {
	mu      sync.Mutex
	samples []sample
}

func (c *collector) add(path string, elapsed time.Duration, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.samples = append(c.samples, sample{path: path, elapsed: elapsed, err: err != nil})
}

func main() {
	cfg := parseFlags()
	if err := run(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "loadtest: %v\n", err)
		os.Exit(1)
	}
}

func parseFlags() config {
	var cfg config
	flag.StringVar(&cfg.base, "base", "http://localhost:8092", "базовый URL приложения")
	flag.StringVar(&cfg.profile, "profile", "public", "профиль: public или student")
	flag.IntVar(&cfg.concurrency, "concurrency", 0, "число одновременных клиентов (0 — по профилю)")
	flag.DurationVar(&cfg.duration, "duration", 30*time.Second, "длительность нагрузки")
	flag.StringVar(&cfg.reportPath, "report", "", "файл для отчёта")
	flag.StringVar(&cfg.exam, "exam", "oge_math", "код трека для публичных страниц")
	flag.StringVar(&cfg.topic, "topic", "", "UUID темы для старта практики")
	flag.StringVar(&cfg.session, "session", "", "готовое значение cookie сессии ученика")
	flag.StringVar(&cfg.email, "email", "", "email подготовленной учётной записи")
	flag.StringVar(&cfg.password, "password", "", "пароль подготовленной учётной записи")
	flag.BoolVar(&cfg.aiDisabled, "ai-disabled", false, "отметить, что сервер запущен с AI_ENABLED=false")
	flag.DurationVar(&cfg.timeout, "timeout", 30*time.Second, "таймаут одного запроса")
	flag.Parse()

	if cfg.concurrency <= 0 {
		switch cfg.profile {
		case "student":
			cfg.concurrency = 100
		default:
			cfg.concurrency = 500
		}
	}

	return cfg
}

func run(cfg config) error {
	if cfg.profile != "public" && cfg.profile != "student" {
		return fmt.Errorf("неизвестный профиль %q", cfg.profile)
	}
	if cfg.profile == "student" && strings.TrimSpace(cfg.topic) == "" {
		return errors.New("для профиля student укажите -topic")
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		return fmt.Errorf("создать cookie jar: %w", err)
	}
	client := &http.Client{
		Timeout: cfg.timeout,
		Jar:     jar,
		Transport: &http.Transport{
			MaxIdleConns:        cfg.concurrency * 2,
			MaxIdleConnsPerHost: cfg.concurrency,
			MaxConnsPerHost:     cfg.concurrency,
		},
	}

	if cfg.session != "" {
		base, err := url.Parse(cfg.base)
		if err != nil {
			return fmt.Errorf("разобрать базовый URL: %w", err)
		}
		jar.SetCookies(base, []*http.Cookie{{Name: "session", Value: cfg.session, Path: "/"}})
	} else if cfg.profile == "student" {
		if cfg.email == "" || cfg.password == "" {
			return errors.New("для профиля student нужен -session или -email и -password")
		}
		if err := login(context.Background(), client, jar, cfg); err != nil {
			return err
		}
	}

	col := &collector{}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.duration)
	defer cancel()

	var wg sync.WaitGroup
	for i := 0; i < cfg.concurrency; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			if cfg.profile == "student" {
				studentLoop(ctx, client, jar, cfg, col)
				return
			}
			publicLoop(ctx, client, cfg, col)
		}(i)
	}
	wg.Wait()

	report := buildReport(cfg, col)
	if _, err := fmt.Fprint(os.Stdout, report); err != nil {
		return fmt.Errorf("вывести отчёт: %w", err)
	}
	if cfg.reportPath != "" {
		if err := os.WriteFile(cfg.reportPath, []byte(report), 0o644); err != nil {
			return fmt.Errorf("записать отчёт: %w", err)
		}
	}

	return nil
}

func publicLoop(ctx context.Context, client *http.Client, cfg config, col *collector) {
	paths := []string{"/", "/bank", "/tracks/" + cfg.exam, "/articles"}
	for index := 0; ; index++ {
		if ctx.Err() != nil {
			return
		}
		path := paths[index%len(paths)]
		elapsed, err := measure(client, http.MethodGet, cfg.base+path, nil, nil, cfg.timeout)
		col.add("GET "+path, elapsed, err)
	}
}

func studentLoop(ctx context.Context, client *http.Client, jar http.CookieJar, cfg config, col *collector) {
	for _, path := range []string{"/app", "/app/plan", "/app/gaps", "/app/progress"} {
		if ctx.Err() != nil {
			return
		}
		elapsed, err := measure(client, http.MethodGet, cfg.base+path, nil, nil, cfg.timeout)
		col.add("GET "+path, elapsed, err)
	}

	sessionID, elapsed, err := startSession(client, jar, cfg)
	col.add("POST /api/sessions", elapsed, err)
	if err != nil {
		return
	}

	itemID, elapsed, err := firstItem(client, cfg, sessionID)
	col.add("GET /api/sessions/:id", elapsed, err)
	if err != nil {
		return
	}

	body := []byte(`{"answer":"1"}`)
	elapsed, err = measure(client, http.MethodPatch, cfg.base+"/api/sessions/"+sessionID+"/items/"+itemID, body, jar, cfg.timeout)
	col.add("PATCH /api/sessions/:id/items/:itemId", elapsed, err)
}

func startSession(client *http.Client, jar http.CookieJar, cfg config) (string, time.Duration, error) {
	payload, err := json.Marshal(map[string]string{"kind": "practice", "topic_id": cfg.topic})
	if err != nil {
		return "", 0, err
	}
	start := time.Now()
	body, err := doRequest(client, http.MethodPost, cfg.base+"/api/sessions", payload, jar, cfg.timeout)
	elapsed := time.Since(start)
	if err != nil {
		return "", elapsed, err
	}

	var response struct {
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return "", elapsed, fmt.Errorf("разобрать сессию: %w", err)
	}
	if response.Session.ID == "" {
		return "", elapsed, errors.New("сервер не вернул идентификатор сессии")
	}

	return response.Session.ID, elapsed, nil
}

func firstItem(client *http.Client, cfg config, sessionID string) (string, time.Duration, error) {
	start := time.Now()
	body, err := doRequest(client, http.MethodGet, cfg.base+"/api/sessions/"+sessionID, nil, nil, cfg.timeout)
	elapsed := time.Since(start)
	if err != nil {
		return "", elapsed, err
	}

	var response struct {
		Session struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		} `json:"session"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return "", elapsed, fmt.Errorf("разобрать сессию: %w", err)
	}
	if len(response.Session.Items) == 0 || response.Session.Items[0].ID == "" {
		return "", elapsed, errors.New("в сессии нет заданий")
	}

	return response.Session.Items[0].ID, elapsed, nil
}

func login(ctx context.Context, client *http.Client, jar http.CookieJar, cfg config) error {
	base, err := url.Parse(cfg.base)
	if err != nil {
		return fmt.Errorf("разобрать базовый URL: %w", err)
	}

	if _, err := doRequest(client, http.MethodGet, cfg.base+"/login", nil, nil, cfg.timeout); err != nil {
		return fmt.Errorf("открыть страницу входа: %w", err)
	}
	token := cookieValue(jar, base, "csrf_token")
	if token == "" {
		return errors.New("сервер не выдал CSRF-токен")
	}

	payload, err := json.Marshal(map[string]string{"email": cfg.email, "password": cfg.password})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.base+"/api/auth/login", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-CSRF-Token", token)
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("войти: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	_, _ = io.Copy(io.Discard, response.Body)
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("войти: статус %d", response.StatusCode)
	}
	for _, cookie := range response.Cookies() {
		if cookie.Name == "session" {
			// Локальный стенд работает по HTTP, а сервер помечает cookie
			// Secure. Для нагрузки сохраняем небезопасную копию, чтобы jar
			// отправлял её по http.
			jar.SetCookies(base, []*http.Cookie{{Name: cookie.Name, Value: cookie.Value, Path: "/"}})
		}
	}
	if cookieValue(jar, base, "session") == "" {
		return errors.New("сервер не выдал cookie сессии")
	}

	return nil
}

func measure(client *http.Client, method, url string, body []byte, jar http.CookieJar, timeout time.Duration) (time.Duration, error) {
	start := time.Now()
	_, err := doRequest(client, method, url, body, jar, timeout)
	return time.Since(start), err
}

func doRequest(client *http.Client, method, url string, body []byte, jar http.CookieJar, timeout time.Duration) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	// Запрос не отменяется завершением окна нагрузки: иначе уже начатые
	// запросы попадали бы в отчёт как ошибки.
	reqCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(reqCtx, method, url, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if jar != nil {
		if token := cookieValue(jar, request.URL, "csrf_token"); token != "" && method != http.MethodGet {
			request.Header.Set("X-CSRF-Token", token)
		}
	}

	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode >= 400 {
		return nil, fmt.Errorf("статус %d", response.StatusCode)
	}

	return data, nil
}

func cookieValue(jar http.CookieJar, base *url.URL, name string) string {
	for _, cookie := range jar.Cookies(base) {
		if cookie.Name == name {
			return cookie.Value
		}
	}

	return ""
}

type stats struct {
	count  int
	errors int
	p50    time.Duration
	p95    time.Duration
	p99    time.Duration
}

func buildReport(cfg config, col *collector) string {
	byPath := make(map[string][]sample)
	for _, item := range col.samples {
		byPath[item.path] = append(byPath[item.path], item)
	}

	paths := make([]string, 0, len(byPath))
	for path := range byPath {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	var builder strings.Builder
	fmt.Fprintf(&builder, "profile=%s concurrency=%d duration=%s ai_disabled=%t\n", cfg.profile, cfg.concurrency, cfg.duration, cfg.aiDisabled)
	for _, path := range paths {
		itemStats := calculateStats(byPath[path])
		fmt.Fprintf(&builder, "%s count=%d errors=%d p50=%s p95=%s p99=%s\n",
			path, itemStats.count, itemStats.errors, itemStats.p50, itemStats.p95, itemStats.p99)
	}

	return builder.String()
}

func calculateStats(items []sample) stats {
	result := stats{count: len(items)}
	durations := make([]time.Duration, 0, len(items))
	for _, item := range items {
		if item.err {
			result.errors++
			continue
		}
		durations = append(durations, item.elapsed)
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })

	result.p50 = percentile(durations, 50)
	result.p95 = percentile(durations, 95)
	result.p99 = percentile(durations, 99)

	return result
}

func percentile(values []time.Duration, percent float64) time.Duration {
	if len(values) == 0 {
		return 0
	}
	index := int(math.Ceil(percent/100*float64(len(values)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(values) {
		index = len(values) - 1
	}

	return values[index]
}

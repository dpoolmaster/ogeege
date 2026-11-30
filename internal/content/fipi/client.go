// Package fipi реализует вежливый клиент, разбор и конвейер импорта заданий
// открытого банка ФИПИ. Пакет не знает о предметах и треках: вся специфика
// задаётся данными.
package fipi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ErrSessionLost возвращается, когда источник сообщает об отсутствии сессии.
var ErrSessionLost = errors.New("сессия источника потеряна")

// ErrUnavailable возвращается после исчерпания попыток при временных ошибках.
var ErrUnavailable = errors.New("источник временно недоступен")

// Options содержит настройки клиента источника.
type Options struct {
	BaseURL     string
	UserAgent   string
	MinInterval time.Duration
	MaxAttempts int
	Concurrency int
	Timeout     time.Duration
	Jitter      time.Duration
	HTTPClient  *http.Client
	Logger      *slog.Logger
	Sleep       func(context.Context, time.Duration) error
	Now         func() time.Time
}

// Client выполняет вежливые запросы к одному источнику.
type Client struct {
	baseURL     string
	userAgent   string
	minInterval time.Duration
	maxAttempts int
	jitter      time.Duration
	sem         chan struct{}
	http        *http.Client
	sleep       func(context.Context, time.Duration) error
	now         func() time.Time
	logger      *slog.Logger
	mu          sync.Mutex
	lastByHost  map[string]time.Time
	csrfToken   string
}

// NewClient создаёт клиент источника.
func NewClient(opts Options) *Client {
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		jar, _ := cookiejar.New(nil)
		httpClient = &http.Client{Timeout: opts.Timeout, Jar: jar}
		if tlsConfig, err := defaultTLSConfig(); err != nil {
			opts.Logger.Warn("не удалось собрать TLS-конфигурацию источника", "error", err)
		} else {
			httpClient.Transport = &http.Transport{TLSClientConfig: tlsConfig}
		}
	} else if httpClient.Jar == nil {
		jar, _ := cookiejar.New(nil)
		httpClient.Jar = jar
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = 3
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 1
	}
	if opts.UserAgent == "" {
		opts.UserAgent = "oge-ege-import/1.0 (+https://example.invalid)"
	}
	if opts.Sleep == nil {
		opts.Sleep = sleepContext
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}

	return &Client{
		baseURL:     strings.TrimRight(opts.BaseURL, "/"),
		userAgent:   opts.UserAgent,
		minInterval: opts.MinInterval,
		maxAttempts: opts.MaxAttempts,
		jitter:      opts.Jitter,
		sem:         make(chan struct{}, opts.Concurrency),
		http:        httpClient,
		sleep:       opts.Sleep,
		now:         opts.Now,
		logger:      opts.Logger,
		lastByHost:  make(map[string]time.Time),
	}
}

// SetCSRFToken сохраняет токен формы источника.
func (c *Client) SetCSRFToken(token string) {
	c.mu.Lock()
	c.csrfToken = token
	c.mu.Unlock()
}

// InvalidateCSRFToken сбрасывает сохранённый токен формы источника.
func (c *Client) InvalidateCSRFToken() {
	c.SetCSRFToken("")
}

// CSRFToken возвращает токен формы источника, загружая его при необходимости.
func (c *Client) CSRFToken(ctx context.Context, proj string) (string, error) {
	c.mu.Lock()
	token := c.csrfToken
	c.mu.Unlock()
	if token != "" {
		return token, nil
	}
	if proj == "" {
		return "", errors.New("не указан проект источника")
	}
	raw, err := c.Get(ctx, bankIndexURL(c.baseURL, proj))
	if err != nil {
		return "", err
	}
	token = extractCSRFToken(raw)
	if token == "" {
		return "", errors.New("источник не вернул токен формы")
	}
	c.SetCSRFToken(token)

	return token, nil
}

// Get загружает страницу и декодирует её в UTF-8.
func (c *Client) Get(ctx context.Context, rawURL string) ([]byte, error) {
	return c.execute(ctx, rawURL, func(ctx context.Context) (*http.Request, error) {
		return c.newRequest(ctx, http.MethodGet, rawURL, nil, "")
	})
}

// PostForm отправляет форму и декодирует ответ в UTF-8.
func (c *Client) PostForm(ctx context.Context, rawURL string, values url.Values) ([]byte, error) {
	body := values.Encode()
	return c.execute(ctx, rawURL, func(ctx context.Context) (*http.Request, error) {
		return c.newRequest(ctx, http.MethodPost, rawURL, strings.NewReader(body), "application/x-www-form-urlencoded")
	})
}

func (c *Client) execute(ctx context.Context, rawURL string, build func(context.Context) (*http.Request, error)) ([]byte, error) {
	if err := c.acquire(ctx); err != nil {
		return nil, err
	}
	defer c.release()

	var lastErr error
	for attempt := 0; attempt < c.maxAttempts; attempt++ {
		if err := c.wait(ctx, rawURL); err != nil {
			return nil, err
		}
		request, err := build(ctx)
		if err != nil {
			return nil, err
		}
		body, status, err := c.doRequest(request)
		if err != nil {
			lastErr = err
		} else {
			switch {
			case status == http.StatusForbidden || sessionLost(body):
				lastErr = ErrSessionLost
				if err := c.recreateSession(ctx); err != nil {
					return nil, err
				}
				continue
			case status == http.StatusTooManyRequests || status >= http.StatusInternalServerError:
				lastErr = fmt.Errorf("%w: код %d", ErrUnavailable, status)
			case status >= http.StatusBadRequest:
				return nil, fmt.Errorf("источник вернул код %d", status)
			default:
				return body, nil
			}
		}
		if attempt+1 < c.maxAttempts {
			if err := c.sleep(ctx, backoff(attempt)); err != nil {
				return nil, err
			}
		}
	}
	if lastErr == nil {
		lastErr = ErrUnavailable
	}

	return nil, lastErr
}

func (c *Client) newRequest(ctx context.Context, method, rawURL string, body io.Reader, contentType string) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, fmt.Errorf("создать запрос к источнику: %w", err)
	}
	request.Header.Set("User-Agent", c.userAgent)
	request.Header.Set("Accept", "text/html,application/xhtml+xml")
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}

	return request, nil
}

func (c *Client) doRequest(request *http.Request) ([]byte, int, error) {
	response, err := c.http.Do(request)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, 0, err
		}
		return nil, 0, fmt.Errorf("запросить источник: %w", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()

	raw, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return nil, response.StatusCode, fmt.Errorf("прочитать ответ источника: %w", err)
	}

	return decodeBody(raw, response.Header.Get("Content-Type")), response.StatusCode, nil
}

func (c *Client) recreateSession(ctx context.Context) error {
	c.logger.Warn("пересоздание сессии источника")
	c.InvalidateCSRFToken()
	if c.http.Jar != nil {
		c.http.Jar = newJar()
	}
	if c.baseURL == "" {
		return nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL, nil)
	if err != nil {
		return fmt.Errorf("создать запрос сессии: %w", err)
	}
	request.Header.Set("User-Agent", c.userAgent)
	response, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("создать сессию источника: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	_ = response.Body.Close()

	return nil
}

func (c *Client) acquire(ctx context.Context) error {
	select {
	case c.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) release() {
	<-c.sem
}

func (c *Client) wait(ctx context.Context, rawURL string) error {
	host := hostOf(rawURL)
	if c.minInterval <= 0 {
		return nil
	}
	c.mu.Lock()
	now := c.now()
	wait := time.Duration(0)
	if last, ok := c.lastByHost[host]; ok {
		next := last.Add(c.minInterval + c.jitterValue())
		if now.Before(next) {
			wait = next.Sub(now)
		}
	}
	c.lastByHost[host] = now.Add(wait)
	c.mu.Unlock()

	return c.sleep(ctx, wait)
}

func (c *Client) jitterValue() time.Duration {
	if c.jitter <= 0 {
		return 0
	}

	return time.Duration(rand.Int63n(int64(c.jitter) + 1))
}

func hostOf(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}

	return parsed.Host
}

func backoff(attempt int) time.Duration {
	delay := 500 * time.Millisecond << uint(attempt)
	if delay > 30*time.Second {
		delay = 30 * time.Second
	}

	return delay
}

func sessionLost(body []byte) bool {
	text := strings.ToLower(string(body))

	return strings.Contains(text, "пользователь не определен") ||
		strings.Contains(text, "пользователь не определён")
}

func sleepContext(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func newJar() http.CookieJar {
	jar, _ := cookiejar.New(nil)

	return jar
}

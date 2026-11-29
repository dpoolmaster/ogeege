package fipi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientRespectsMinInterval(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	var (
		mu     sync.Mutex
		sleeps []time.Duration
	)
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	client := NewClient(Options{
		BaseURL:     server.URL,
		MinInterval: 100 * time.Millisecond,
		MaxAttempts: 2,
		Now:         func() time.Time { return now },
		Sleep: func(_ context.Context, duration time.Duration) error {
			mu.Lock()
			sleeps = append(sleeps, duration)
			mu.Unlock()
			return nil
		},
	})

	if _, err := client.Get(context.Background(), server.URL+"/a"); err != nil {
		t.Fatalf("первый запрос: %v", err)
	}
	if _, err := client.Get(context.Background(), server.URL+"/b"); err != nil {
		t.Fatalf("второй запрос: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(sleeps) != 2 {
		t.Fatalf("сон вызывался %d раз, ожидалось 2", len(sleeps))
	}
	if sleeps[1] < 100*time.Millisecond {
		t.Fatalf("интервал %s меньше минимального", sleeps[1])
	}
}

func TestClientRetriesTemporaryErrors(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	client := NewClient(Options{
		BaseURL:     server.URL,
		MaxAttempts: 3,
		Sleep:       func(context.Context, time.Duration) error { return nil },
	})

	body, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if string(body) != "ok" {
		t.Fatalf("тело = %q, ожидалось ok", body)
	}
	if calls.Load() != 3 {
		t.Fatalf("запросов = %d, ожидалось 3", calls.Load())
	}
}

func TestClientExhaustsAttempts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()

	client := NewClient(Options{
		BaseURL:     server.URL,
		MaxAttempts: 2,
		Sleep:       func(context.Context, time.Duration) error { return nil },
	})

	_, err := client.Get(context.Background(), server.URL)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("ожидался ErrUnavailable, получено %v", err)
	}
}

func TestClientRecreatesSession(t *testing.T) {
	var (
		sessionCalls atomic.Int32
		taskCalls    atomic.Int32
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			sessionCalls.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "PHPSESSID", Value: "new"})
			_, _ = w.Write([]byte("session"))
			return
		}
		if taskCalls.Add(1) == 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	client := NewClient(Options{
		BaseURL:     server.URL,
		MaxAttempts: 3,
		Sleep:       func(context.Context, time.Duration) error { return nil },
	})

	body, err := client.Get(context.Background(), server.URL+"/task")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if string(body) != "ok" {
		t.Fatalf("тело = %q, ожидалось ok", body)
	}
	if sessionCalls.Load() == 0 {
		t.Fatal("сессия не пересоздавалась")
	}
}

func TestClientRecreatesSessionOnLostMessage(t *testing.T) {
	var (
		sessionCalls atomic.Int32
		taskCalls    atomic.Int32
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			sessionCalls.Add(1)
			_, _ = w.Write([]byte("session"))
			return
		}
		if taskCalls.Add(1) == 1 {
			_, _ = w.Write([]byte("Пользователь не определен"))
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	client := NewClient(Options{
		BaseURL:     server.URL,
		MaxAttempts: 3,
		Sleep:       func(context.Context, time.Duration) error { return nil },
	})

	body, err := client.Get(context.Background(), server.URL+"/task")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if string(body) != "ok" {
		t.Fatalf("тело = %q, ожидалось ok", body)
	}
	if sessionCalls.Load() == 0 {
		t.Fatal("сессия не пересоздавалась")
	}
}

func TestDecodeWindows1251(t *testing.T) {
	// "Привет" в windows-1251.
	raw := []byte{0xCF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2}
	decoded := decodeBody(raw, "text/html; charset=windows-1251")
	if string(decoded) != "Привет" {
		t.Fatalf("декодировано %q, ожидалось Привет", decoded)
	}
}

func TestDecodeBodyKeepsUTF8(t *testing.T) {
	raw := []byte("Привет")
	if got := decodeBody(raw, "text/html"); string(got) != "Привет" {
		t.Fatalf("декодировано %q", got)
	}
}

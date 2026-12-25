package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func response(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func testClient(handler roundTripFunc) *Client {
	return NewClient(ClientOptions{
		Timeout:    time.Second,
		MaxRetries: 2,
		HTTPClient: &http.Client{Transport: handler},
	})
}

func testParams() ChatParams {
	return ChatParams{
		BaseURL:     "https://provider.test/v1",
		APIKey:      "secret",
		Model:       "test-model",
		Temperature: 0.2,
		MaxTokens:   2000,
	}
}

func TestClientChatSuccess(t *testing.T) {
	client := testClient(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/v1/chat/completions" {
			t.Fatalf("путь = %s", request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer secret" {
			t.Fatalf("нет авторизации")
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("прочитать тело: %v", err)
		}
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("разобрать тело: %v", err)
		}
		if payload["model"] != "test-model" || payload["temperature"] != 0.2 || payload["max_tokens"] != float64(2000) {
			t.Fatalf("параметры запроса = %+v", payload)
		}
		return response(http.StatusOK, `{"model":"m","choices":[{"message":{"content":"{\"ok\":true}"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`), nil
	})

	result, err := client.Chat(context.Background(), testParams(), []Message{{Role: "user", Content: "привет"}}, true)
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if result.Content != `{"ok":true}` || result.TokensIn != 10 || result.TokensOut != 5 {
		t.Fatalf("результат = %+v", result)
	}
}

func TestClientRetriesTemporaryError(t *testing.T) {
	var attempts atomic.Int32
	client := testClient(func(*http.Request) (*http.Response, error) {
		if attempts.Add(1) == 1 {
			return response(http.StatusTooManyRequests, `{"error":"rate limit"}`), nil
		}
		return response(http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`), nil
	})

	result, err := client.Chat(context.Background(), testParams(), []Message{{Role: "user", Content: "привет"}}, false)
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if result.Content != "ok" || attempts.Load() != 2 {
		t.Fatalf("попыток = %d, результат = %q", attempts.Load(), result.Content)
	}
}

func TestClientTemporaryErrorAfterRetries(t *testing.T) {
	client := testClient(func(*http.Request) (*http.Response, error) {
		return response(http.StatusBadGateway, `upstream`), nil
	})

	_, err := client.Chat(context.Background(), testParams(), []Message{{Role: "user", Content: "привет"}}, false)
	var clientErr *ClientError
	if !errors.As(err, &clientErr) || !clientErr.Temporary {
		t.Fatalf("ожидалась временная ошибка, получено %v", err)
	}
}

func TestClientTimeoutIsTemporary(t *testing.T) {
	client := NewClient(ClientOptions{
		Timeout: 10 * time.Millisecond,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			<-request.Context().Done()

			return nil, request.Context().Err()
		})},
	})

	_, err := client.Chat(context.Background(), testParams(), []Message{{Role: "user", Content: "привет"}}, false)
	var clientErr *ClientError
	if !errors.As(err, &clientErr) || !clientErr.Temporary || !clientErr.Timeout {
		t.Fatalf("ожидалась временная ошибка таймаута, получено %v", err)
	}
}

func TestClientTimeoutCoversAllAttempts(t *testing.T) {
	var attempts atomic.Int32
	client := NewClient(ClientOptions{
		Timeout:    50 * time.Millisecond,
		MaxRetries: 2,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			attempts.Add(1)
			<-request.Context().Done()

			return nil, request.Context().Err()
		})},
	})

	started := time.Now()
	_, err := client.Chat(context.Background(), testParams(), []Message{{Role: "user", Content: "привет"}}, false)
	elapsed := time.Since(started)

	var clientErr *ClientError
	if !errors.As(err, &clientErr) || !clientErr.Timeout {
		t.Fatalf("ожидалась ошибка таймаута, получено %v", err)
	}
	// Таймаут общий для обращения: повторы не должны растягивать ожидание
	// в AI_MAX_RETRIES+1 раз.
	if elapsed > 200*time.Millisecond {
		t.Fatalf("ожидание = %s, бюджет таймаута не соблюдается", elapsed)
	}
	if attempts.Load() != 1 {
		t.Fatalf("попыток = %d, после таймаута повтор не нужен", attempts.Load())
	}
}

func TestClientRepeatsAfterTimeoutNotExhausted(t *testing.T) {
	var attempts atomic.Int32
	client := NewClient(ClientOptions{
		Timeout:    time.Second,
		MaxRetries: 2,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			if attempts.Add(1) == 1 {
				return nil, context.DeadlineExceeded
			}
			return response(http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`), nil
		})},
	})

	result, err := client.Chat(context.Background(), testParams(), []Message{{Role: "user", Content: "привет"}}, false)
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if result.Content != "ok" || attempts.Load() != 2 {
		t.Fatalf("попыток = %d, результат = %q", attempts.Load(), result.Content)
	}
}

func TestClientDetectsUnsupportedResponseFormat(t *testing.T) {
	client := testClient(func(*http.Request) (*http.Response, error) {
		return response(http.StatusBadRequest, `{"error":"response_format is not supported"}`), nil
	})

	_, err := client.Chat(context.Background(), testParams(), []Message{{Role: "user", Content: "привет"}}, true)
	var clientErr *ClientError
	if !errors.As(err, &clientErr) || !clientErr.UnsupportedJSON {
		t.Fatalf("ожидалась неподдерживаемая схема, получено %v", err)
	}
}

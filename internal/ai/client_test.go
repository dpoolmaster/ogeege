package ai

import (
	"context"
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
		BaseURL:    "https://provider.test/v1",
		APIKey:     "secret",
		Model:      "test-model",
		Timeout:    time.Second,
		MaxRetries: 2,
		HTTPClient: &http.Client{Transport: handler},
	})
}

func TestClientChatSuccess(t *testing.T) {
	client := testClient(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/v1/chat/completions" {
			t.Fatalf("путь = %s", request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer secret" {
			t.Fatalf("нет авторизации")
		}
		return response(http.StatusOK, `{"model":"m","choices":[{"message":{"content":"{\"ok\":true}"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`), nil
	})

	result, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "привет"}}, true)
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

	result, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "привет"}}, false)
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

	_, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "привет"}}, false)
	var clientErr *ClientError
	if !errors.As(err, &clientErr) || !clientErr.Temporary {
		t.Fatalf("ожидалась временная ошибка, получено %v", err)
	}
}

func TestClientTimeoutIsTemporary(t *testing.T) {
	client := NewClient(ClientOptions{
		BaseURL: "https://provider.test/v1",
		Timeout: 10 * time.Millisecond,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			time.Sleep(50 * time.Millisecond)
			return response(http.StatusOK, `{}`), nil
		})},
	})

	_, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "привет"}}, false)
	var clientErr *ClientError
	if !errors.As(err, &clientErr) || !clientErr.Temporary {
		t.Fatalf("ожидалась временная ошибка таймаута, получено %v", err)
	}
}

func TestClientDetectsUnsupportedResponseFormat(t *testing.T) {
	client := testClient(func(*http.Request) (*http.Response, error) {
		return response(http.StatusBadRequest, `{"error":"response_format is not supported"}`), nil
	})

	_, err := client.Chat(context.Background(), []Message{{Role: "user", Content: "привет"}}, true)
	var clientErr *ClientError
	if !errors.As(err, &clientErr) || !clientErr.UnsupportedJSON {
		t.Fatalf("ожидалась неподдерживаемая схема, получено %v", err)
	}
}

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/config"
)

// recordedRequest — тело запроса, полученное тестовым провайдером.
type recordedRequest struct {
	Messages       []Message       `json:"messages"`
	ResponseFormat *responseFormat `json:"response_format"`
	MaxTokens      int             `json:"max_tokens"`
}

func mustUUID() uuid.UUID {
	return uuid.Must(uuid.NewV7())
}

func TestGenerateTextSendsSingleUserMessage(t *testing.T) {
	repo := newFakeRepo()
	var received recordedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		if err := json.Unmarshal(body, &received); err != nil {
			t.Fatalf("разобрать запрос: %v", err)
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"[{\"code\":\"a\"}]"}}],"usage":{"prompt_tokens":100,"completion_tokens":20}}`)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true})

	result, err := service.GenerateText(context.Background(), TemplateGenerateTheory, "готовый промпт", mustUUID())
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if result.Content != `[{"code":"a"}]` {
		t.Fatalf("ответ = %q", result.Content)
	}
	if len(received.Messages) != 1 || received.Messages[0].Role != "user" || received.Messages[0].Content != "готовый промпт" {
		t.Fatalf("сообщения = %+v, ожидалось одно пользовательское", received.Messages)
	}
	if received.ResponseFormat != nil {
		t.Fatal("схема структурированного ответа не должна использоваться")
	}
}

func TestGenerateTextJournalsRequest(t *testing.T) {
	repo := newFakeRepo()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":1000,"completion_tokens":500}}`)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true})
	repo.resolved.Model.CostPer1KTokens = 2

	if _, err := service.GenerateText(context.Background(), TemplateGenerateTheory, "промпт", mustUUID()); err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if len(repo.requests) != 1 {
		t.Fatalf("запросов в журнале = %d", len(repo.requests))
	}
	request := repo.requests[0]
	if request.Kind != TemplateGenerateTheory {
		t.Fatalf("вид запроса = %q", request.Kind)
	}
	if request.TemplateID != nil {
		t.Fatal("у генерации текста нет шаблона из БД")
	}
	if request.Model != "test-model" {
		t.Fatalf("модель в журнале = %q", request.Model)
	}
	if request.TokensIn != 1000 || request.TokensOut != 500 {
		t.Fatalf("токены = %d/%d", request.TokensIn, request.TokensOut)
	}
	if request.Cost != 3 {
		t.Fatalf("стоимость = %v, ожидалось 3", request.Cost)
	}
	if repo.usage.Requests != 1 || repo.usage.Cost != 3 {
		t.Fatalf("статистика = %+v", repo.usage)
	}
}

func TestGenerateTextDisabled(t *testing.T) {
	repo := newFakeRepo()
	service := testService(t, repo, "http://127.0.0.1:1", config.AIConfig{Enabled: false})

	_, err := service.GenerateText(context.Background(), TemplateGenerateTheory, "промпт", mustUUID())
	if !errors.Is(err, ErrDisabled) {
		t.Fatalf("ошибка = %v, ожидалась ErrDisabled", err)
	}
	if len(repo.requests) != 0 {
		t.Fatal("при отключённом AI запрос не должен отправляться")
	}
}

func TestGenerateTextBudgetExhausted(t *testing.T) {
	repo := newFakeRepo()
	repo.usage.Cost = 10
	service := testService(t, repo, "http://127.0.0.1:1", config.AIConfig{Enabled: true, DailyBudget: 5})

	_, err := service.GenerateText(context.Background(), TemplateGenerateTheory, "промпт", mustUUID())
	if !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("ошибка = %v, ожидалась ErrBudgetExhausted", err)
	}
	if len(repo.requests) != 0 {
		t.Fatal("при исчерпанном бюджете запрос не должен отправляться")
	}
}

func TestGenerateTextProviderError(t *testing.T) {
	repo := newFakeRepo()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"boom"}`)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true})

	_, err := service.GenerateText(context.Background(), TemplateGenerateTheory, "промпт", mustUUID())
	if err == nil {
		t.Fatal("ожидалась ошибка провайдера")
	}
	if len(repo.requests) != 1 || repo.requests[0].Status != RequestError {
		t.Fatalf("запрос с ошибкой не записан: %+v", repo.requests)
	}
	if repo.usage.Errors != 1 {
		t.Fatalf("ошибка не учтена в статистике: %+v", repo.usage)
	}
}

func TestGenerateTextEmptyPrompt(t *testing.T) {
	repo := newFakeRepo()
	service := testService(t, repo, "http://127.0.0.1:1", config.AIConfig{Enabled: true})

	_, err := service.GenerateText(context.Background(), TemplateGenerateTheory, "   ", mustUUID())
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("ошибка = %v, ожидалась ErrInvalid", err)
	}
}

func TestGenerateTextEmptyAnswer(t *testing.T) {
	repo := newFakeRepo()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"   "}}],"usage":{"prompt_tokens":1000,"completion_tokens":2000}}`)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true})

	_, err := service.GenerateText(context.Background(), TemplateGenerateTheory, "промпт", mustUUID())
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("ошибка = %v, ожидалась ErrInvalid", err)
	}
	if len(repo.requests) != 1 || repo.requests[0].Status != RequestError {
		t.Fatalf("пустой ответ должен попадать в журнал как ошибка: %+v", repo.requests)
	}
}

func TestGenerateTextTimeout(t *testing.T) {
	repo := newFakeRepo()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Ответ дольше отведённого времени: клиент обязан вернуть ошибку, не
		// дожидаясь провайдера.
		time.Sleep(300 * time.Millisecond)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true})
	service.client.timeout = 40 * time.Millisecond

	started := time.Now()
	_, err := service.GenerateText(context.Background(), TemplateGenerateTheory, "промпт", mustUUID())
	elapsed := time.Since(started)

	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("ошибка = %v, ожидалась ErrTimeout", err)
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("ожидание = %s, таймаут не соблюдается", elapsed)
	}
	if len(repo.requests) != 1 || repo.requests[0].Status != RequestError {
		t.Fatalf("запрос с таймаутом не записан: %+v", repo.requests)
	}
}

func TestGenerateTextJournalsNoSystemPrompt(t *testing.T) {
	repo := newFakeRepo()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true})

	if _, err := service.GenerateText(context.Background(), TemplateGenerateTheory, "только промпт", mustUUID()); err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	payload := string(repo.requests[0].Payload)
	if strings.Contains(payload, `"system"`) {
		t.Fatalf("в журнале есть системное сообщение: %s", payload)
	}
}

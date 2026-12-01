package ai

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"

	"oge-ege/internal/shared/config"
)

func suggestTemplate() *Template {
	return &Template{
		ID:             uuid.Must(uuid.NewV7()),
		Code:           TemplateSuggestAnswer,
		Version:        1,
		Status:         TemplateActive,
		SystemPrompt:   "system {{statement}}",
		UserPrompt:     "user {{statement}}",
		ResponseSchema: json.RawMessage(`{}`),
	}
}

func TestSuggestShortAnswerSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"answer\":\"29\"}"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	defer server.Close()

	repo := newFakeRepo()
	repo.templates[TemplateSuggestAnswer] = suggestTemplate()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true, Model: "test"})

	answer, degraded, err := service.SuggestShortAnswer(context.Background(), "Вычислите")
	if err != nil {
		t.Fatalf("предложить ответ: %v", err)
	}
	if degraded {
		t.Fatal("неожиданная деградация")
	}
	if answer != "29" {
		t.Fatalf("ответ = %q, ожидался 29", answer)
	}
	if len(repo.requests) != 1 {
		t.Fatalf("запросов в журнале = %d, ожидался 1", len(repo.requests))
	}
	if repo.requests[0].Kind != TemplateSuggestAnswer {
		t.Fatalf("вид запроса = %q", repo.requests[0].Kind)
	}
}

func TestSuggestShortAnswerDisabled(t *testing.T) {
	repo := newFakeRepo()
	service := testService(t, repo, "http://example.invalid", config.AIConfig{Enabled: false})

	_, degraded, err := service.SuggestShortAnswer(context.Background(), "Вычислите")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !degraded {
		t.Fatal("ожидалась деградация при выключенном AI")
	}
	if len(repo.requests) != 0 {
		t.Fatal("выключенный AI не должен писать журнал")
	}
}

func TestSuggestShortAnswerBudget(t *testing.T) {
	repo := newFakeRepo()
	repo.templates[TemplateSuggestAnswer] = suggestTemplate()
	repo.usage.Cost = 2
	service := testService(t, repo, "http://example.invalid", config.AIConfig{Enabled: true, DailyBudget: 1})

	_, degraded, err := service.SuggestShortAnswer(context.Background(), "Вычислите")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !degraded {
		t.Fatal("ожидалась деградация при исчерпанном бюджете")
	}
	if len(repo.requests) != 0 {
		t.Fatal("при исчерпанном бюджете запрос не выполняется")
	}
}

func TestSuggestShortAnswerProviderErrorDegrades(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	repo := newFakeRepo()
	repo.templates[TemplateSuggestAnswer] = suggestTemplate()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true, Model: "test"})

	_, degraded, err := service.SuggestShortAnswer(context.Background(), "Вычислите")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !degraded {
		t.Fatal("ожидалась деградация при недоступности провайдера")
	}
	if len(repo.requests) != 1 {
		t.Fatalf("ошибочный вызов должен попасть в журнал: %d", len(repo.requests))
	}
}

func TestSuggestShortAnswerMissingTemplate(t *testing.T) {
	repo := newFakeRepo()
	service := testService(t, repo, "http://example.invalid", config.AIConfig{Enabled: true})

	_, degraded, err := service.SuggestShortAnswer(context.Background(), "Вычислите")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !degraded {
		t.Fatal("ожидалась деградация без шаблона")
	}
}

func TestSuggestShortAnswerInvalidResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"не json"}}]}`))
	}))
	defer server.Close()

	repo := newFakeRepo()
	repo.templates[TemplateSuggestAnswer] = suggestTemplate()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true, Model: "test"})

	answer, degraded, err := service.SuggestShortAnswer(context.Background(), "Вычислите")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if degraded {
		t.Fatal("некорректный ответ модели не должен считаться недоступностью AI")
	}
	if answer != "" {
		t.Fatalf("ответ = %q, ожидалась пустая строка", answer)
	}
	if len(repo.requests) != 1 {
		t.Fatalf("запросов в журнале = %d, ожидался 1", len(repo.requests))
	}
	if repo.requests[0].Status != RequestError {
		t.Fatalf("статус запроса = %q, ожидался error", repo.requests[0].Status)
	}
}

func TestSuggestShortAnswerNumericAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"answer\":5}"}}]}`))
	}))
	defer server.Close()

	repo := newFakeRepo()
	repo.templates[TemplateSuggestAnswer] = suggestTemplate()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true, Model: "test"})

	answer, degraded, err := service.SuggestShortAnswer(context.Background(), "Вычислите")
	if err != nil {
		t.Fatalf("предложить ответ: %v", err)
	}
	if degraded {
		t.Fatal("неожиданная деградация")
	}
	if answer != "5" {
		t.Fatalf("ответ = %q, ожидался 5", answer)
	}
}

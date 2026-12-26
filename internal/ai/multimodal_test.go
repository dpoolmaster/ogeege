package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"oge-ege/internal/shared/config"
)

func TestMessageJSONWithoutImagesKeepsStringContent(t *testing.T) {
	data, err := json.Marshal(Message{Role: "user", Content: "Просто текст"})
	if err != nil {
		t.Fatalf("сериализовать сообщение: %v", err)
	}
	var body struct {
		Role    string `json:"role"`
		Content any    `json:"content"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatalf("разобрать сообщение: %v", err)
	}
	if body.Role != "user" || body.Content != "Просто текст" {
		t.Fatalf("сообщение = %s", data)
	}
}

func TestMessageJSONWithImagesBuildsOrderedParts(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', 1, 2, 3}
	jpeg := []byte{0xff, 0xd8, 0xff, 1}
	message := Message{
		Role:    "user",
		Content: "Условие",
		Images: []Image{
			{Source: "/media/tasks/a.png", MediaType: "image/png", Data: png},
			{Source: "/drawings/b.svg", MediaType: "image/jpeg", Data: jpeg},
		},
	}
	data, err := json.Marshal(message)
	if err != nil {
		t.Fatalf("сериализовать сообщение: %v", err)
	}
	var body struct {
		Role    string `json:"role"`
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			ImageURL struct {
				URL string `json:"url"`
			} `json:"image_url"`
		} `json:"content"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatalf("разобрать сообщение: %v", err)
	}
	if len(body.Content) != 3 {
		t.Fatalf("частей = %d, ожидалось 3: %s", len(body.Content), data)
	}
	if body.Content[0].Type != "text" || body.Content[0].Text != "Условие" {
		t.Fatalf("текстовая часть = %+v", body.Content[0])
	}
	wantPNG := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	wantJPEG := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg)
	if body.Content[1].Type != "image_url" || body.Content[1].ImageURL.URL != wantPNG {
		t.Fatalf("часть 1 = %+v", body.Content[1])
	}
	if body.Content[2].Type != "image_url" || body.Content[2].ImageURL.URL != wantJPEG {
		t.Fatalf("часть 2 = %+v", body.Content[2])
	}
}

func TestMessageRejectsSVGAndUnsupportedImages(t *testing.T) {
	for _, mediaType := range []string{"image/svg+xml", "image/bmp", ""} {
		t.Run(mediaType, func(t *testing.T) {
			_, err := json.Marshal(Message{
				Role: "user", Content: "x",
				Images: []Image{{MediaType: mediaType, Data: []byte("data")}},
			})
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("ошибка = %v, ожидалась ErrInvalid", err)
			}
		})
	}

	t.Run("Chat не обращается к провайдеру", func(t *testing.T) {
		var calls int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			atomic.AddInt32(&calls, 1)
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
		}))
		defer server.Close()
		client := NewClient(ClientOptions{})
		_, err := client.Chat(context.Background(), ChatParams{BaseURL: server.URL, Model: "m"}, []Message{{
			Role: "user", Content: "x",
			Images: []Image{{MediaType: "image/svg+xml", Data: []byte("<svg/>")}},
		}}, false)
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("ошибка = %v, ожидалась ErrInvalid", err)
		}
		if atomic.LoadInt32(&calls) != 0 {
			t.Fatalf("провайдер вызван %d раз", calls)
		}
	})
}

func TestGenerateTaskSolutionWithImages(t *testing.T) {
	repo := newFakeRepo()
	repo.templates[TemplateGenerateTaskSolution] = taskSolutionTemplate()

	var rawBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		rawBody, _ = io.ReadAll(request.Body)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{\"answer\":\"2; 3\",\"solution\":\"Ответ: 2; 3\"}"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true})
	repo.resolved.Model.SupportsImages = true

	png := []byte{0x89, 'P', 'N', 'G', 1, 2, 3}
	svgPNG := []byte{0x89, 'P', 'N', 'G', 9, 8, 7}
	input := taskSolutionInput()
	input.Images = []GenerateTaskSolutionImage{
		{Placement: "условие", Source: "/media/tasks/a.png", MediaType: "image/png", Data: png},
		{Placement: "вариант ответа 1", Source: "/drawings/b.svg", MediaType: "image/png", Data: svgPNG},
	}
	if _, err := service.GenerateTaskSolution(context.Background(), input); err != nil {
		t.Fatalf("ошибка: %v", err)
	}

	var body struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(rawBody, &body); err != nil {
		t.Fatalf("разобрать запрос: %v", err)
	}
	if len(body.Messages) != 2 {
		t.Fatalf("сообщений = %d", len(body.Messages))
	}
	var parts []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ImageURL struct {
			URL string `json:"url"`
		} `json:"image_url"`
	}
	if err := json.Unmarshal(body.Messages[1].Content, &parts); err != nil {
		t.Fatalf("content пользователя не массив частей: %s", body.Messages[1].Content)
	}
	if len(parts) != 3 || parts[0].Type != "text" || parts[1].Type != "image_url" || parts[2].Type != "image_url" {
		t.Fatalf("части = %+v", parts)
	}
	if !strings.Contains(parts[0].Text, "рисунок 1 — условие; рисунок 2 — вариант ответа 1") {
		t.Fatalf("подстановка изображений = %q", parts[0].Text)
	}
	if parts[1].ImageURL.URL != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(png) ||
		parts[2].ImageURL.URL != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(svgPNG) {
		t.Fatalf("data-URI изображений = %q, %q", parts[1].ImageURL.URL, parts[2].ImageURL.URL)
	}

	if len(repo.requests) != 1 {
		t.Fatalf("запросов в журнале = %d", len(repo.requests))
	}
	payload := string(repo.requests[0].Payload)
	if strings.Contains(payload, "data:image") || strings.Contains(payload, base64.StdEncoding.EncodeToString(png)) {
		t.Fatalf("в журнале остался base64: %s", payload)
	}
	for _, want := range []string{
		`"source":"/media/tasks/a.png"`, `"source":"/drawings/b.svg"`,
		`"media_type":"image/png"`, `"size":7`,
	} {
		if !strings.Contains(payload, want) {
			t.Fatalf("в payload журнала нет %s: %s", want, payload)
		}
	}
}

func TestGenerateTaskSolutionRejectsTextOnlyModelWithImages(t *testing.T) {
	repo := newFakeRepo()
	repo.templates[TemplateGenerateTaskSolution] = taskSolutionTemplate()

	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&calls, 1)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true})

	input := taskSolutionInput()
	input.Images = []GenerateTaskSolutionImage{{
		Placement: "условие", Source: "/media/tasks/a.png", MediaType: "image/png", Data: []byte{0x89, 'P', 'N', 'G'},
	}}
	_, err := service.GenerateTaskSolution(context.Background(), input)
	if !errors.Is(err, ErrImagesUnsupported) {
		t.Fatalf("ошибка = %v, ожидалась ErrImagesUnsupported", err)
	}
	if !strings.Contains(err.Error(), "Поддерживает изображения") {
		t.Fatalf("ошибка без подсказки: %v", err)
	}
	if atomic.LoadInt32(&calls) != 0 {
		t.Fatal("провайдер не должен вызываться для text-only модели")
	}
}

func TestGenerateTaskSolutionWithoutImagesPrompt(t *testing.T) {
	repo := newFakeRepo()
	repo.templates[TemplateGenerateTaskSolution] = taskSolutionTemplate()
	var received recordedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		_ = json.Unmarshal(body, &received)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{\"answer\":\"2\",\"solution\":\"Ответ\"}"}}]}`)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true})

	if _, err := service.GenerateTaskSolution(context.Background(), taskSolutionInput()); err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if !strings.Contains(received.Messages[1].Content, "Изображения не приложены") {
		t.Fatalf("нет подстановки об отсутствии изображений: %s", received.Messages[1].Content)
	}
	if strings.Contains(string(repo.requests[0].Payload), "data:image") {
		t.Fatalf("в журнале неожиданные изображения: %s", repo.requests[0].Payload)
	}
}

package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Message — сообщение чата OpenAI-совместимого протокола.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatResult — ответ провайдера.
type ChatResult struct {
	Content   string
	Model     string
	TokensIn  int
	TokensOut int
}

// ClientError описывает ошибку провайдера.
type ClientError struct {
	StatusCode      int
	Temporary       bool
	UnsupportedJSON bool
	Message         string
}

// Error возвращает текст ошибки без секретов.
func (e *ClientError) Error() string {
	if e.StatusCode == 0 {
		return e.Message
	}

	return fmt.Sprintf("AI-провайдер вернул код %d: %s", e.StatusCode, e.Message)
}

// ClientOptions содержит настройки HTTP-клиента провайдера.
type ClientOptions struct {
	BaseURL     string
	APIKey      string
	Model       string
	Temperature float64
	MaxTokens   int
	Timeout     time.Duration
	MaxRetries  int
	HTTPClient  *http.Client
}

// Client обращается к OpenAI-совместимому провайдеру.
type Client struct {
	baseURL     string
	apiKey      string
	model       string
	temperature float64
	maxTokens   int
	maxRetries  int
	httpClient  *http.Client
}

// NewClient создаёт клиент провайдера.
func NewClient(opts ClientOptions) *Client {
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: opts.Timeout}
	}

	return &Client{
		baseURL:     strings.TrimRight(opts.BaseURL, "/"),
		apiKey:      opts.APIKey,
		model:       opts.Model,
		temperature: opts.Temperature,
		maxTokens:   opts.MaxTokens,
		maxRetries:  opts.MaxRetries,
		httpClient:  httpClient,
	}
}

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []Message       `json:"messages"`
	Temperature    float64         `json:"temperature"`
	MaxTokens      int             `json:"max_tokens"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type chatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Chat отправляет запрос и повторяет временные ошибки не более MaxRetries раз.
func (c *Client) Chat(ctx context.Context, messages []Message, jsonMode bool) (ChatResult, error) {
	attempts := c.maxRetries + 1
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		result, err := c.do(ctx, messages, jsonMode)
		if err == nil {
			return result, nil
		}
		lastErr = err

		var clientErr *ClientError
		if errors.As(err, &clientErr) && !clientErr.Temporary {
			return ChatResult{}, err
		}
		if attempt+1 < attempts {
			if err := sleep(ctx, time.Duration(attempt+1)*200*time.Millisecond); err != nil {
				return ChatResult{}, err
			}
		}
	}

	return ChatResult{}, lastErr
}

func (c *Client) do(ctx context.Context, messages []Message, jsonMode bool) (ChatResult, error) {
	body := chatRequest{
		Model:       c.model,
		Messages:    messages,
		Temperature: c.temperature,
		MaxTokens:   c.maxTokens,
	}
	if jsonMode {
		body.ResponseFormat = &responseFormat{Type: "json_object"}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return ChatResult{}, fmt.Errorf("собрать запрос AI: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return ChatResult{}, fmt.Errorf("создать запрос AI: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return ChatResult{}, &ClientError{Temporary: true, Message: "истёк таймаут запроса"}
		}
		return ChatResult{}, &ClientError{Temporary: true, Message: "сетевая ошибка провайдера"}
	}
	defer func() {
		_ = response.Body.Close()
	}()

	raw, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return ChatResult{}, &ClientError{Temporary: true, Message: "не удалось прочитать ответ провайдера"}
	}
	if response.StatusCode != http.StatusOK {
		message := strings.TrimSpace(string(raw))
		if len(message) > 500 {
			message = message[:500]
		}
		return ChatResult{}, &ClientError{
			StatusCode:      response.StatusCode,
			Temporary:       response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500,
			UnsupportedJSON: response.StatusCode == http.StatusBadRequest && strings.Contains(strings.ToLower(message), "response_format"),
			Message:         message,
		}
	}

	var parsed chatResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ChatResult{}, &ClientError{Temporary: true, Message: "провайдер вернул некорректный JSON"}
	}
	if len(parsed.Choices) == 0 {
		return ChatResult{}, &ClientError{Temporary: true, Message: "провайдер не вернул вариантов ответа"}
	}

	return ChatResult{
		Content:   parsed.Choices[0].Message.Content,
		Model:     parsed.Model,
		TokensIn:  parsed.Usage.PromptTokens,
		TokensOut: parsed.Usage.CompletionTokens,
	}, nil
}

func sleep(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

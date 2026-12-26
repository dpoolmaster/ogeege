package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Image — растровое изображение, прикладываемое к сообщению AI.
// Source — адрес или источник изображения (попадает в журнал вместо base64).
type Image struct {
	Source    string
	MediaType string
	Data      []byte
}

// Message — сообщение чата OpenAI-совместимого протокола.
type Message struct {
	Role    string  `json:"role"`
	Content string  `json:"content"`
	Images  []Image `json:"-"`
}

// Validate проверяет поддерживаемые типы изображений сообщения.
func (m Message) Validate() error {
	for _, image := range m.Images {
		mediaType := strings.ToLower(strings.TrimSpace(image.MediaType))
		switch mediaType {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
		default:
			return fmt.Errorf("%w: неподдерживаемый тип изображения %q: допустимы только PNG, JPEG, GIF и WebP", ErrInvalid, image.MediaType)
		}
		if len(image.Data) == 0 {
			return fmt.Errorf("%w: изображение %q пустое", ErrInvalid, image.Source)
		}
	}

	return nil
}

// MarshalJSON сериализует сообщение: без изображений content остаётся строкой,
// с изображениями — массивом частей text и image_url с data-URI.
func (m Message) MarshalJSON() ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	if len(m.Images) == 0 {
		return json.Marshal(struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		}{Role: m.Role, Content: m.Content})
	}

	parts := make([]contentPart, 0, len(m.Images)+1)
	parts = append(parts, contentPart{Type: "text", Text: m.Content})
	for _, image := range m.Images {
		uri := "data:" + strings.ToLower(strings.TrimSpace(image.MediaType)) +
			";base64," + base64.StdEncoding.EncodeToString(image.Data)
		parts = append(parts, contentPart{
			Type:     "image_url",
			ImageURL: &imageURLPart{URL: uri},
		})
	}

	return json.Marshal(struct {
		Role    string        `json:"role"`
		Content []contentPart `json:"content"`
	}{Role: m.Role, Content: parts})
}

type contentPart struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *imageURLPart `json:"image_url,omitempty"`
}

type imageURLPart struct {
	URL string `json:"url"`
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
	Timeout         bool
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

// ClientOptions содержит глобальные настройки HTTP-клиента провайдера.
type ClientOptions struct {
	Timeout    time.Duration
	MaxRetries int
	HTTPClient *http.Client
}

// ChatParams — параметры вызова выбранной модели и провайдера.
type ChatParams struct {
	BaseURL     string
	APIKey      string
	Model       string
	Temperature float64
	MaxTokens   int
}

// Client обращается к OpenAI-совместимому провайдеру.
type Client struct {
	maxRetries int
	timeout    time.Duration
	httpClient *http.Client
}

// NewClient создаёт клиент провайдера.
func NewClient(opts ClientOptions) *Client {
	httpClient := opts.HTTPClient
	if httpClient == nil {
		// Таймаут задаётся бюджетом вызова в Chat, а не клиентом HTTP:
		// иначе одна попытка могла бы израсходовать весь бюджет.
		httpClient = &http.Client{}
	}

	return &Client{
		maxRetries: opts.MaxRetries,
		timeout:    opts.Timeout,
		httpClient: httpClient,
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
//
// Таймаут из конфигурации ограничивает всё обращение целиком, включая повторы
// и паузы между ними. Без этого бюджет из AI_MAX_RETRIES+1 попыток растягивал
// ожидание ответа администратора в несколько раз.
func (c *Client) Chat(ctx context.Context, params ChatParams, messages []Message, jsonMode bool) (ChatResult, error) {
	for _, message := range messages {
		if err := message.Validate(); err != nil {
			return ChatResult{}, err
		}
	}
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}

	attempts := c.maxRetries + 1
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		result, err := c.do(ctx, params, messages, jsonMode)
		if err == nil {
			return result, nil
		}
		lastErr = err

		var clientErr *ClientError
		if errors.As(err, &clientErr) && !clientErr.Temporary {
			return ChatResult{}, err
		}
		// Повтор бессмысленен, если время обращения уже исчерпано: следующая
		// попытка не успеет получить ответ, а администратор продолжит ждать.
		if clientErr != nil && clientErr.Timeout {
			return ChatResult{}, err
		}
		if ctx.Err() != nil {
			return ChatResult{}, err
		}
		if attempt+1 < attempts {
			if err := sleep(ctx, time.Duration(attempt+1)*200*time.Millisecond); err != nil {
				return ChatResult{}, &ClientError{Temporary: true, Timeout: true, Message: "истёк таймаут запроса"}
			}
		}
	}

	return ChatResult{}, lastErr
}

func (c *Client) do(ctx context.Context, params ChatParams, messages []Message, jsonMode bool) (ChatResult, error) {
	body := chatRequest{
		Model:       params.Model,
		Messages:    messages,
		Temperature: params.Temperature,
		MaxTokens:   params.MaxTokens,
	}
	if jsonMode {
		body.ResponseFormat = &responseFormat{Type: "json_object"}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return ChatResult{}, fmt.Errorf("собрать запрос AI: %w", err)
	}

	baseURL := strings.TrimRight(params.BaseURL, "/")
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return ChatResult{}, fmt.Errorf("создать запрос AI: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if params.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+params.APIKey)
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		// Timeout означает именно исчерпание общего бюджета обращения. Ошибку
		// таймаута самого HTTP-клиента повторяем: у неё может остаться запас.
		overallTimeout := errors.Is(ctx.Err(), context.DeadlineExceeded)
		switch {
		case errors.Is(err, context.DeadlineExceeded) && overallTimeout:
			return ChatResult{}, &ClientError{Temporary: true, Timeout: true, Message: "истёк таймаут запроса"}
		case errors.Is(err, context.DeadlineExceeded):
			return ChatResult{}, &ClientError{Temporary: true, Message: "истёк таймаут запроса"}
		case errors.Is(err, context.Canceled):
			return ChatResult{}, &ClientError{Temporary: true, Message: "запрос к провайдеру отменён"}
		}
		return ChatResult{}, &ClientError{Temporary: true, Message: "сетевая ошибка провайдера"}
	}
	defer func() {
		_ = response.Body.Close()
	}()

	raw, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		// Обрыв чтения после истечения таймаута — тоже таймаут, а не сетевой сбой.
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return ChatResult{}, &ClientError{Temporary: true, Timeout: true, Message: "истёк таймаут запроса"}
		}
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

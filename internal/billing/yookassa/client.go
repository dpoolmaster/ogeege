package yookassa

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	defaultBaseURL     = "https://api.yookassa.ru"
	defaultMaxResponse = 1 << 20
	currencyRUB        = "RUB"
	apiPaymentsPath    = "/v3/payments"
	apiRefundsPath     = "/v3/refunds"
)

// Client — HTTP-клиент YooKassa на стандартной библиотеке.
type Client struct {
	baseURL    string
	shopID     string
	secretKey  string
	httpClient *http.Client
	maxBytes   int64
}

// Options содержит настройки клиента.
type Options struct {
	BaseURL   string
	ShopID    string
	SecretKey string
	Timeout   time.Duration
	MaxBytes  int64
	Transport http.RoundTripper
}

// NewClient создаёт клиент YooKassa.
func NewClient(options Options) *Client {
	baseURL := strings.TrimRight(strings.TrimSpace(options.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	timeout := options.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	maxBytes := options.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxResponse
	}

	return &Client{
		baseURL:   baseURL,
		shopID:    options.ShopID,
		secretKey: options.SecretKey,
		httpClient: &http.Client{
			Timeout:   timeout,
			Transport: options.Transport,
		},
		maxBytes: maxBytes,
	}
}

type amountJSON struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

type confirmationJSON struct {
	Type            string `json:"type,omitempty"`
	ReturnURL       string `json:"return_url,omitempty"`
	ConfirmationURL string `json:"confirmation_url,omitempty"`
}

type receiptItemJSON struct {
	Description    string     `json:"description"`
	Quantity       string     `json:"quantity"`
	Amount         amountJSON `json:"amount"`
	VatCode        int        `json:"vat_code"`
	PaymentSubject string     `json:"payment_subject,omitempty"`
	PaymentMode    string     `json:"payment_mode,omitempty"`
}

type receiptJSON struct {
	Customer struct {
		Email string `json:"email"`
	} `json:"customer"`
	Items []receiptItemJSON `json:"items"`
}

type createPaymentRequest struct {
	Amount       amountJSON        `json:"amount"`
	Capture      bool              `json:"capture"`
	Confirmation confirmationJSON  `json:"confirmation"`
	Description  string            `json:"description,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
	Receipt      *receiptJSON      `json:"receipt,omitempty"`
}

type paymentResponse struct {
	ID                  string            `json:"id"`
	Status              string            `json:"status"`
	Paid                bool              `json:"paid"`
	Amount              amountJSON        `json:"amount"`
	Confirmation        confirmationJSON  `json:"confirmation"`
	ReceiptRegistration string            `json:"receipt_registration"`
	Metadata            map[string]string `json:"metadata"`
}

type createRefundRequest struct {
	PaymentID string     `json:"payment_id"`
	Amount    amountJSON `json:"amount"`
}

type refundResponse struct {
	ID     string     `json:"id"`
	Status string     `json:"status"`
	Amount amountJSON `json:"amount"`
}

// CreatePayment создаёт платёж и возвращает ссылку подтверждения.
func (c *Client) CreatePayment(ctx context.Context, in CreatePaymentInput) (*Payment, error) {
	currency := in.Currency
	if currency == "" {
		currency = currencyRUB
	}
	body := createPaymentRequest{
		Amount:       amountJSON{Value: formatAmount(in.AmountKopecks), Currency: currency},
		Capture:      true,
		Confirmation: confirmationJSON{Type: "redirect", ReturnURL: in.ReturnURL},
		Description:  in.Description,
		Metadata: map[string]string{
			"order_id": in.OrderID,
			"user_id":  in.UserID,
		},
	}
	if strings.TrimSpace(in.ReceiptEmail) != "" {
		receipt := &receiptJSON{
			Items: []receiptItemJSON{{
				Description:    in.Description,
				Quantity:       "1.00",
				Amount:         amountJSON{Value: formatAmount(in.AmountKopecks), Currency: currency},
				VatCode:        1,
				PaymentSubject: "service",
				PaymentMode:    "full_payment",
			}},
		}
		receipt.Customer.Email = strings.TrimSpace(in.ReceiptEmail)
		body.Receipt = receipt
	}

	var response paymentResponse
	if err := c.do(ctx, http.MethodPost, apiPaymentsPath, in.IdempotencyKey, body, &response); err != nil {
		return nil, err
	}

	return mapPayment(response)
}

// GetPayment возвращает состояние платежа у провайдера.
func (c *Client) GetPayment(ctx context.Context, id string) (*Payment, error) {
	var response paymentResponse
	if err := c.do(ctx, http.MethodGet, apiPaymentsPath+"/"+id, "", nil, &response); err != nil {
		return nil, err
	}

	return mapPayment(response)
}

// CreateRefund создаёт возврат по платежу.
func (c *Client) CreateRefund(ctx context.Context, in CreateRefundInput) (*Refund, error) {
	currency := in.Currency
	if currency == "" {
		currency = currencyRUB
	}
	body := createRefundRequest{
		PaymentID: in.PaymentID,
		Amount:    amountJSON{Value: formatAmount(in.AmountKopecks), Currency: currency},
	}

	var response refundResponse
	if err := c.do(ctx, http.MethodPost, apiRefundsPath, in.IdempotencyKey, body, &response); err != nil {
		return nil, err
	}
	amount, err := parseAmount(response.Amount.Value)
	if err != nil {
		return nil, err
	}

	return &Refund{
		ID:            response.ID,
		Status:        response.Status,
		AmountKopecks: amount,
		Currency:      response.Amount.Currency,
		RawJSON:       mustJSON(response),
	}, nil
}

func mapPayment(response paymentResponse) (*Payment, error) {
	amount, err := parseAmount(response.Amount.Value)
	if err != nil {
		return nil, err
	}

	return &Payment{
		ID:                  response.ID,
		Status:              response.Status,
		Paid:                response.Paid,
		AmountKopecks:       amount,
		Currency:            response.Amount.Currency,
		ConfirmationURL:     response.Confirmation.ConfirmationURL,
		ReceiptRegistration: response.ReceiptRegistration,
		RawJSON:             mustJSON(response),
	}, nil
}

func (c *Client) do(ctx context.Context, method, path, idempotencyKey string, body any, target any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("собрать запрос YooKassa: %w", err)
		}
		reader = bytes.NewReader(raw)
	}

	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("создать запрос YooKassa: %w", err)
	}
	request.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(c.shopID+":"+c.secretKey)))
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if idempotencyKey != "" {
		request.Header.Set("Idempotence-Key", idempotencyKey)
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("выполнить запрос YooKassa: %w", err)
	}
	defer func() { _ = response.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(response.Body, c.maxBytes+1))
	if err != nil {
		return fmt.Errorf("прочитать ответ YooKassa: %w", err)
	}
	if int64(len(raw)) > c.maxBytes {
		return fmt.Errorf("%w: ответ больше %d байт", ErrInvalidResponse, c.maxBytes)
	}

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return &Error{StatusCode: response.StatusCode, Message: providerMessage(raw)}
	}
	if target == nil {
		return nil
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}

	return nil
}

func providerMessage(raw []byte) string {
	var payload struct {
		Description string `json:"description"`
		Type        string `json:"type"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return strings.TrimSpace(string(raw))
	}
	if payload.Description != "" {
		return payload.Description
	}

	return payload.Type
}

func formatAmount(kopecks int64) string {
	sign := ""
	if kopecks < 0 {
		sign = "-"
		kopecks = -kopecks
	}

	return fmt.Sprintf("%s%d.%02d", sign, kopecks/100, kopecks%100)
}

func parseAmount(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, fmt.Errorf("%w: пустая сумма", ErrInvalidResponse)
	}
	parts := strings.SplitN(value, ".", 2)
	rubles, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: сумма %q", ErrInvalidResponse, value)
	}
	var kopecks int64
	if len(parts) == 2 {
		fraction := parts[1]
		if len(fraction) > 2 {
			fraction = fraction[:2]
		}
		for len(fraction) < 2 {
			fraction += "0"
		}
		kopecks, err = strconv.ParseInt(fraction, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%w: сумма %q", ErrInvalidResponse, value)
		}
	}

	return rubles*100 + kopecks, nil
}

func mustJSON(value any) []byte {
	raw, err := json.Marshal(value)
	if err != nil {
		return []byte(`{}`)
	}

	return raw
}

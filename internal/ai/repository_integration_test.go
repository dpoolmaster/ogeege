package ai

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func TestRepositoryIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("начать транзакцию: %v", err)
	}
	defer func() {
		_ = tx.Rollback(context.Background())
	}()

	repo := NewPgRepository()
	now := time.Now().UTC()
	template := &Template{
		ID: uuid.Must(uuid.NewV7()), Code: "it_" + uuid.Must(uuid.NewV7()).String(),
		Version: 1, SystemPrompt: "system", UserPrompt: "user",
		ResponseSchema: json.RawMessage(`{}`), Status: TemplateDraft, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateTemplate(ctx, tx, template); err != nil {
		t.Fatalf("создать шаблон: %v", err)
	}
	if err := repo.SetTemplateStatus(ctx, tx, template.ID, TemplateActive, now); err != nil {
		t.Fatalf("активировать шаблон: %v", err)
	}
	active, err := repo.GetActiveTemplate(ctx, tx, template.Code, "", "")
	if err != nil || active.ID != template.ID {
		t.Fatalf("активный шаблон = %+v, ошибка = %v", active, err)
	}

	kind := "it_" + uuid.Must(uuid.NewV7()).String()
	request := &Request{
		ID: uuid.Must(uuid.NewV7()), Kind: kind, TemplateID: &template.ID,
		TemplateVersion: 1, Model: "test", Payload: json.RawMessage(`[]`), Status: RequestSuccess,
		CreatedAt: now,
	}
	if err := repo.CreateRequest(ctx, tx, request); err != nil {
		t.Fatalf("создать запрос: %v", err)
	}
	older := &Request{
		ID: uuid.Must(uuid.NewV7()), Kind: kind, Model: "test",
		Payload: json.RawMessage(`[]`), Status: RequestSuccess, CreatedAt: now.Add(-time.Minute),
	}
	if err := repo.CreateRequest(ctx, tx, older); err != nil {
		t.Fatalf("создать старый запрос: %v", err)
	}
	newer := &Request{
		ID: uuid.Must(uuid.NewV7()), Kind: kind, Model: "test",
		Payload: json.RawMessage(`[]`), Status: RequestSuccess, CreatedAt: now.Add(time.Minute),
	}
	if err := repo.CreateRequest(ctx, tx, newer); err != nil {
		t.Fatalf("создать новый запрос: %v", err)
	}
	firstPage, err := repo.ListRequests(ctx, tx, RequestFilter{Kind: kind, Page: 1, PageSize: 2})
	if err != nil {
		t.Fatalf("выбрать первую страницу: %v", err)
	}
	if len(firstPage) != 2 || firstPage[0].ID != newer.ID || firstPage[1].ID != request.ID {
		t.Fatalf("первая страница = %+v", firstPage)
	}
	secondPage, err := repo.ListRequests(ctx, tx, RequestFilter{Kind: kind, Page: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("выбрать вторую страницу: %v", err)
	}
	if len(secondPage) != 1 || secondPage[0].ID != older.ID {
		t.Fatalf("вторая страница = %+v", secondPage)
	}
	total, err := repo.CountRequests(ctx, tx, RequestFilter{Kind: kind})
	if err != nil || total != 3 {
		t.Fatalf("количество запросов = %d, ошибка = %v", total, err)
	}

	answerID := uuid.Must(uuid.NewV7())
	review := &Review{
		ID: uuid.Must(uuid.NewV7()), AnswerID: answerID, RequestID: &request.ID,
		TemplateID: &template.ID, TemplateVersion: 1, Model: "test", Verdict: "correct",
		AwardedPoints: 2, MaxPoints: 2, Confidence: 0.9, Criteria: []CriterionScore{{Code: "C1", Points: 2}},
		CreatedAt: now,
	}
	if err := repo.CreateReview(ctx, tx, review); err != nil {
		t.Fatalf("создать черновик: %v", err)
	}
	loaded, err := repo.GetReviewByAnswer(ctx, tx, answerID)
	if err != nil || loaded.ID != review.ID || len(loaded.Criteria) != 1 {
		t.Fatalf("черновик = %+v, ошибка = %v", loaded, err)
	}

	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	// Статистика накапливается вне транзакции теста, поэтому проверяется
	// приращение, а не абсолютное значение за сутки.
	before, err := repo.GetUsage(ctx, tx, day)
	if err != nil {
		t.Fatalf("прочитать статистику до записи: %v", err)
	}
	if err := repo.UpsertUsage(ctx, tx, day, 10, 5, 0.5, false); err != nil {
		t.Fatalf("обновить статистику: %v", err)
	}
	usage, err := repo.GetUsage(ctx, tx, day)
	if err != nil {
		t.Fatalf("прочитать статистику: %v", err)
	}
	if usage.Requests != before.Requests+1 {
		t.Fatalf("число запросов = %d, ожидалось %d", usage.Requests, before.Requests+1)
	}
	if usage.TokensIn != before.TokensIn+10 || usage.TokensOut != before.TokensOut+5 {
		t.Fatalf("токены = %d/%d, ожидалось %d/%d", usage.TokensIn, usage.TokensOut, before.TokensIn+10, before.TokensOut+5)
	}
	if usage.Cost != before.Cost+0.5 {
		t.Fatalf("стоимость = %v, ожидалось %v", usage.Cost, before.Cost+0.5)
	}
}

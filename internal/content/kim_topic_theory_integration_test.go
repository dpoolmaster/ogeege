package content

import (
	"context"
	"math/rand"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestKimTopicTheoryStatesIntegration(t *testing.T) {
	databaseURL, _ := os.LookupEnv("TEST_DATABASE_URL")
	if databaseURL == "" {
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
	service := NewService(repo, tx, txOnly{tx: tx}, clock.New(), rand.New(rand.NewSource(1)), discardLogger())

	exam := createExam(t, ctx, service, "it_theory_states_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	kim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)

	publishedTopic := createNestedTopic(t, ctx, service, exam.ID, "published", "Опубликованная")
	publishedWithDraftTopic := createNestedTopic(t, ctx, service, exam.ID, "published-draft", "Опубликованная с черновиком")
	olderDraftTopic := createNestedTopic(t, ctx, service, exam.ID, "older-draft", "Черновик старше опубликованной")
	emptyTopic := createNestedTopic(t, ctx, service, exam.ID, "empty", "Пустая")
	unpublishedTopic := createNestedTopic(t, ctx, service, exam.ID, "unpublished", "Черновик")
	missingTopic := createNestedTopic(t, ctx, service, exam.ID, "missing", "Без теории")

	links := []KimTopicInput{
		{TopicID: publishedTopic.ID, Weight: 0},
		{TopicID: publishedWithDraftTopic.ID, Weight: 0},
		{TopicID: olderDraftTopic.ID, Weight: 0},
		{TopicID: emptyTopic.ID, Weight: 0},
		{TopicID: unpublishedTopic.ID, Weight: 0},
		{TopicID: missingTopic.ID, Weight: 0},
	}
	if _, err := service.SetKimTopics(ctx, kim.ID, links); err != nil {
		t.Fatalf("связать темы: %v", err)
	}

	createTheory(t, ctx, service, publishedTopic.ID)
	createTheory(t, ctx, service, publishedWithDraftTopic.ID)
	if _, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: publishedWithDraftTopic.ID, ContentMD: "Новый черновик"}); err != nil {
		t.Fatalf("создать более новый черновик: %v", err)
	}

	if _, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: olderDraftTopic.ID, ContentMD: "Старый черновик"}); err != nil {
		t.Fatalf("создать старый черновик: %v", err)
	}
	olderPublished, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: olderDraftTopic.ID, ContentMD: "Опубликованная версия"})
	if err != nil {
		t.Fatalf("создать опубликованную версию: %v", err)
	}
	if _, err := service.PublishTheory(ctx, olderPublished.ID); err != nil {
		t.Fatalf("опубликовать версию: %v", err)
	}

	if _, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: unpublishedTopic.ID, ContentMD: "Только черновик"}); err != nil {
		t.Fatalf("создать черновик теории: %v", err)
	}

	now := clock.New().Now()
	emptyTheory := &Theory{
		ID:        uuid.Must(uuid.NewV7()),
		TopicID:   emptyTopic.ID,
		ContentMD: "  \n\t ",
		Version:   1,
		Status:    StatusPublished,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := repo.CreateTheory(ctx, tx, emptyTheory); err != nil {
		t.Fatalf("создать пустую опубликованную теорию: %v", err)
	}
	if _, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: emptyTopic.ID, ContentMD: "Новый черновик"}); err != nil {
		t.Fatalf("создать более новый черновик пустой теории: %v", err)
	}

	codes, err := service.ListKimTopicCodes(ctx, &year.ID)
	if err != nil {
		t.Fatalf("прочитать коды тем: %v", err)
	}

	byCode := make(map[string]KimTopicCode, len(codes))
	for _, code := range codes {
		byCode[code.Code] = code
	}

	tests := []struct {
		topicID uuid.UUID
		code    string
		want    TheoryState
	}{
		{topicID: publishedTopic.ID, code: publishedTopic.Code, want: TheoryStatePublished},
		{topicID: publishedWithDraftTopic.ID, code: publishedWithDraftTopic.Code, want: TheoryStatePublishedWithDraft},
		{topicID: olderDraftTopic.ID, code: olderDraftTopic.Code, want: TheoryStatePublished},
		{topicID: emptyTopic.ID, code: emptyTopic.Code, want: TheoryStateEmpty},
		{topicID: unpublishedTopic.ID, code: unpublishedTopic.Code, want: TheoryStateUnpublished},
		{topicID: missingTopic.ID, code: missingTopic.Code, want: TheoryStateMissing},
	}
	if len(codes) != len(tests) {
		t.Fatalf("кодов тем = %d, ожидалось %d: %+v", len(codes), len(tests), codes)
	}
	for _, tt := range tests {
		got, ok := byCode[tt.code]
		if !ok {
			t.Fatalf("код %q не найден в списке", tt.code)
		}
		if got.KimNumberID != kim.ID || got.TopicID != tt.topicID || got.TheoryState != tt.want {
			t.Fatalf("код %q = %+v, ожидалось состояние %q и тема %s", tt.code, got, tt.want, tt.topicID)
		}
	}
}

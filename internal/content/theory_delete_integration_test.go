package content

import (
	"context"
	"errors"
	"math/rand"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestDeleteTheoryVersionConsequencesIntegration(t *testing.T) {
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
	defer func() { _ = tx.Rollback(context.Background()) }()

	repo := NewPgRepository()
	service := NewService(repo, tx, txOnly{tx: tx}, clock.New(), rand.New(rand.NewSource(1)), discardLogger())

	exam := createExam(t, ctx, service, "theory_delete_"+uuid.Must(uuid.NewV7()).String())

	t.Run("последний черновик не оставляет теме теорию и не блокирует её удаление", func(t *testing.T) {
		topic := createTopic(t, ctx, service, exam.ID, nil, "delete-topic-"+uuid.Must(uuid.NewV7()).String(), "Тема с черновиком")
		draft, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: topic.ID, ContentMD: "Черновик"})
		if err != nil {
			t.Fatalf("создать черновик: %v", err)
		}
		if err := service.DeleteTheoryVersion(ctx, draft.ID); err != nil {
			t.Fatalf("удалить черновик: %v", err)
		}

		loaded, err := service.repo.GetTopic(ctx, service.db, topic.ID)
		if err != nil {
			t.Fatalf("прочитать тему: %v", err)
		}
		if loaded.HasTheory {
			t.Fatal("после удаления последнего черновика тема всё ещё имеет теорию")
		}
		if err := service.DeleteTopic(ctx, topic.ID); err != nil {
			t.Fatalf("удаление темы заблокировано теорией: %v", err)
		}
	})

	t.Run("новая версия получает номер удалённой максимальной", func(t *testing.T) {
		topic := createTopic(t, ctx, service, exam.ID, nil, "reuse-topic-"+uuid.Must(uuid.NewV7()).String(), "Тема с версиями")
		first, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: topic.ID, ContentMD: "Версия 1"})
		if err != nil {
			t.Fatalf("создать первую версию: %v", err)
		}
		if _, err := service.PublishTheory(ctx, first.ID); err != nil {
			t.Fatalf("опубликовать первую версию: %v", err)
		}
		second, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: topic.ID, ContentMD: "Версия 2"})
		if err != nil {
			t.Fatalf("создать вторую версию: %v", err)
		}
		if second.Version != 2 {
			t.Fatalf("номер второй версии = %d, ожидалось 2", second.Version)
		}
		if err := service.DeleteTheoryVersion(ctx, second.ID); err != nil {
			t.Fatalf("удалить максимальную версию: %v", err)
		}

		third, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: topic.ID, ContentMD: "Новая версия"})
		if err != nil {
			t.Fatalf("создать версию после удаления: %v", err)
		}
		if third.Version != second.Version {
			t.Fatalf("номер новой версии = %d, ожидалось %d", third.Version, second.Version)
		}
	})

	t.Run("архивная версия удаляется", func(t *testing.T) {
		topic := createTopic(t, ctx, service, exam.ID, nil, "archive-topic-"+uuid.Must(uuid.NewV7()).String(), "Тема с архивом")
		archived := &Theory{
			ID:        uuid.Must(uuid.NewV7()),
			TopicID:   topic.ID,
			ContentMD: "Архив",
			Version:   1,
			Status:    StatusArchived,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		if err := repo.CreateTheory(ctx, tx, archived); err != nil {
			t.Fatalf("создать архивную версию: %v", err)
		}
		if err := service.DeleteTheoryVersion(ctx, archived.ID); err != nil {
			t.Fatalf("удалить архивную версию: %v", err)
		}
		if _, err := service.GetTheory(ctx, archived.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("архивная версия осталась: %v", err)
		}
	})
}

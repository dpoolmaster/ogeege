package notify

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func TestPgRepositoryIntegration(t *testing.T) {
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

	repo := NewPgRepository()
	prefix := "test-" + uuid.Must(uuid.NewV7()).String()
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM notify.outbox WHERE dedup_key LIKE $1`, prefix+"%")
	})

	template, err := repo.GetActiveTemplate(ctx, pool, TemplateCodeVerification, ChannelEmail)
	if err != nil {
		t.Fatalf("активный шаблон: %v", err)
	}
	if !strings.Contains(template.BodyMD, "{{.link}}") {
		t.Fatalf("шаблон не содержит ссылку: %s", template.BodyMD)
	}

	item := &OutboxItem{
		ID:          uuid.Must(uuid.NewV7()),
		Channel:     ChannelEmail,
		Recipient:   "student@example.ru",
		Template:    TemplateCodeVerification,
		Payload:     map[string]any{"link": "https://example.ru/verify"},
		Status:      StatusPending,
		ScheduledAt: time.Now().Add(-time.Second),
		DedupKey:    prefix + "-1",
	}
	if err := repo.InsertOutbox(ctx, pool, item); err != nil {
		t.Fatalf("вставить письмо: %v", err)
	}

	duplicate := *item
	duplicate.ID = uuid.Must(uuid.NewV7())
	if err := repo.InsertOutbox(ctx, pool, &duplicate); err != nil {
		t.Fatalf("вставить дубликат: %v", err)
	}

	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notify.outbox WHERE dedup_key = $1`, item.DedupKey).Scan(&count); err != nil {
		t.Fatalf("посчитать письма: %v", err)
	}
	if count != 1 {
		t.Fatalf("ожидалось 1 письмо после дедупликации, получено %d", count)
	}

	due, err := repo.FetchDue(ctx, pool, time.Now(), 10000)
	if err != nil {
		t.Fatalf("выбрать письма: %v", err)
	}
	found := false
	for _, dueItem := range due {
		if dueItem.ID == item.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("письмо не попало в выборку outbox")
	}

	if err := repo.MarkSent(ctx, pool, item.ID, time.Now(), 1); err != nil {
		t.Fatalf("пометить отправленным: %v", err)
	}
	stored, err := repo.GetOutbox(ctx, pool, item.ID)
	if err != nil {
		t.Fatalf("прочитать письмо: %v", err)
	}
	if stored.Status != StatusSent || stored.Attempts != 1 {
		t.Fatalf("состояние = %s/%d", stored.Status, stored.Attempts)
	}

	retryItem := &OutboxItem{
		ID:          uuid.Must(uuid.NewV7()),
		Channel:     ChannelEmail,
		Recipient:   "student@example.ru",
		Template:    TemplateCodeVerification,
		Payload:     map[string]any{"link": "https://example.ru/verify"},
		Status:      StatusPending,
		ScheduledAt: time.Now().Add(-time.Second),
		DedupKey:    prefix + "-2",
	}
	if err := repo.InsertOutbox(ctx, pool, retryItem); err != nil {
		t.Fatalf("вставить письмо для повтора: %v", err)
	}
	future := time.Now().Add(time.Minute)
	if err := repo.Reschedule(ctx, pool, retryItem.ID, 1, future, "временная ошибка"); err != nil {
		t.Fatalf("перенести отправку: %v", err)
	}
	stored, err = repo.GetOutbox(ctx, pool, retryItem.ID)
	if err != nil {
		t.Fatalf("прочитать письмо: %v", err)
	}
	if stored.Status != StatusPending || stored.Attempts != 1 {
		t.Fatalf("состояние после переноса = %s/%d", stored.Status, stored.Attempts)
	}

	failedItem := *retryItem
	failedItem.ID = uuid.Must(uuid.NewV7())
	failedItem.DedupKey = prefix + "-3"
	if err := repo.InsertOutbox(ctx, pool, &failedItem); err != nil {
		t.Fatalf("вставить письмо для отказа: %v", err)
	}
	if err := repo.MarkFailed(ctx, pool, failedItem.ID, MaxAttempts, "окончательная ошибка"); err != nil {
		t.Fatalf("пометить неуспешным: %v", err)
	}
	stored, err = repo.GetOutbox(ctx, pool, failedItem.ID)
	if err != nil {
		t.Fatalf("прочитать письмо: %v", err)
	}
	if stored.Status != StatusFailed || stored.Attempts != MaxAttempts {
		t.Fatalf("состояние после отказа = %s/%d", stored.Status, stored.Attempts)
	}
}

func TestPgRepositoryInAppIntegration(t *testing.T) {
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

	repo := NewPgRepository()
	owner := uuid.Must(uuid.NewV7())
	other := uuid.Must(uuid.NewV7())
	prefix := "test-" + uuid.Must(uuid.NewV7()).String()
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM notify.inapp WHERE user_id = ANY($1)`, []uuid.UUID{owner, other})
	})

	for _, channel := range []Channel{ChannelEmail, ChannelInApp} {
		template, err := repo.GetActiveTemplate(ctx, pool, TemplateCodeSessionReminder, channel)
		if err != nil {
			t.Fatalf("шаблон %s: %v", channel, err)
		}
		if template.Channel != channel {
			t.Fatalf("канал шаблона = %s, ожидался %s", template.Channel, channel)
		}
	}

	base := time.Now().Add(-time.Hour)
	items := make([]*InAppNotification, 0, 3)
	for i := 0; i < 3; i++ {
		item := &InAppNotification{
			ID:        uuid.Must(uuid.NewV7()),
			UserID:    owner,
			Code:      TemplateCodeSessionReminder,
			Title:     "Напоминание",
			Body:      "Текст",
			Link:      "/app/plan",
			DedupKey:  prefix + "-" + string(rune('a'+i)),
			CreatedAt: base.Add(time.Duration(i) * time.Minute),
			UpdatedAt: base,
		}
		if err := repo.InsertInApp(ctx, pool, item); err != nil {
			t.Fatalf("вставить уведомление: %v", err)
		}
		items = append(items, item)
	}

	duplicate := *items[0]
	duplicate.ID = uuid.Must(uuid.NewV7())
	if err := repo.InsertInApp(ctx, pool, &duplicate); err != nil {
		t.Fatalf("вставить дубликат: %v", err)
	}

	page, err := repo.ListInApp(ctx, pool, owner, nil, 2)
	if err != nil {
		t.Fatalf("список ленты: %v", err)
	}
	if len(page) != 2 {
		t.Fatalf("размер страницы = %d", len(page))
	}
	if page[0].ID != items[2].ID {
		t.Fatal("лента не начинается с нового уведомления")
	}

	next, err := repo.ListInApp(ctx, pool, owner, &InAppCursor{CreatedAt: page[1].CreatedAt, ID: page[1].ID}, 2)
	if err != nil {
		t.Fatalf("следующая страница: %v", err)
	}
	if len(next) != 1 || next[0].ID != items[0].ID {
		t.Fatalf("курсор вернул %d элементов", len(next))
	}

	foreign, err := repo.ListInApp(ctx, pool, other, nil, 10)
	if err != nil {
		t.Fatalf("чужая лента: %v", err)
	}
	if len(foreign) != 0 {
		t.Fatalf("чужой пользователь видит %d уведомлений", len(foreign))
	}

	if count, err := repo.CountUnreadInApp(ctx, pool, owner); err != nil || count != 3 {
		t.Fatalf("непрочитанных = %d, ошибка %v", count, err)
	}

	if err := repo.MarkInAppRead(ctx, pool, other, items[0].ID, time.Now()); !errors.Is(err, ErrInAppNotFound) {
		t.Fatalf("чужое уведомление: получено %v", err)
	}
	now := time.Now()
	if err := repo.MarkInAppRead(ctx, pool, owner, items[0].ID, now); err != nil {
		t.Fatalf("отметить одно: %v", err)
	}
	if err := repo.MarkInAppRead(ctx, pool, owner, items[0].ID, now.Add(time.Minute)); err != nil {
		t.Fatalf("повторная отметка: %v", err)
	}
	if count, err := repo.CountUnreadInApp(ctx, pool, owner); err != nil || count != 2 {
		t.Fatalf("после отметки непрочитанных = %d, ошибка %v", count, err)
	}

	marked, err := repo.MarkAllInAppRead(ctx, pool, owner, now)
	if err != nil {
		t.Fatalf("отметить все: %v", err)
	}
	if marked != 2 {
		t.Fatalf("отмечено %d уведомлений", marked)
	}
	if count, err := repo.CountUnreadInApp(ctx, pool, owner); err != nil || count != 0 {
		t.Fatalf("после отметки всех непрочитанных = %d, ошибка %v", count, err)
	}

	if err := repo.DeleteInAppByUser(ctx, pool, owner); err != nil {
		t.Fatalf("удалить ленту: %v", err)
	}
	after, err := repo.ListInApp(ctx, pool, owner, nil, 10)
	if err != nil {
		t.Fatalf("список после удаления: %v", err)
	}
	if len(after) != 0 {
		t.Fatalf("после обезличивания осталось %d уведомлений", len(after))
	}
}

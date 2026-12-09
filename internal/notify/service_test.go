package notify

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/logging"
	"oge-ege/internal/shared/mailer"
)

type fixedClock struct {
	now time.Time
}

func (f fixedClock) Now() time.Time { return f.now }

type fakeTx struct{}

func (fakeTx) WithTx(_ context.Context, fn func(q db.Querier) error) error {
	return fn(nil)
}

type fakeSender struct {
	messages []mailer.Message
	err      error
}

func (f *fakeSender) Send(_ context.Context, msg mailer.Message) error {
	f.messages = append(f.messages, msg)
	return f.err
}

type fakeRepo struct {
	templates map[string]*Template
	items     map[uuid.UUID]*OutboxItem
	due       []*OutboxItem
	inapp     map[uuid.UUID]*InAppNotification
}

func templateKey(code string, channel Channel) string {
	return code + "|" + string(channel)
}

func newFakeRepo() *fakeRepo {
	repo := &fakeRepo{
		templates: map[string]*Template{},
		items:     make(map[uuid.UUID]*OutboxItem),
		inapp:     make(map[uuid.UUID]*InAppNotification),
	}
	repo.addTemplate(&Template{
		Code:    TemplateCodeVerification,
		Subject: "Подтвердите email",
		BodyMD:  "Ссылка: {{.link}}",
		Channel: ChannelEmail,
		Version: 1,
		Status:  "active",
	})
	repo.addTemplate(&Template{
		Code:    TemplateCodeSessionReminder,
		Subject: "Напоминание: {{.date}}",
		BodyMD:  "Невыполненных пунктов: {{.count}}. План: {{.link}}",
		Channel: ChannelInApp,
		Version: 1,
		Status:  "active",
	})
	return repo
}

func (f *fakeRepo) addTemplate(template *Template) {
	f.templates[templateKey(template.Code, template.Channel)] = template
}

func (f *fakeRepo) InsertOutbox(_ context.Context, _ db.Querier, item *OutboxItem) error {
	for _, existing := range f.items {
		if item.DedupKey != "" && item.DedupKey == existing.DedupKey {
			return nil
		}
	}
	copied := *item
	f.items[item.ID] = &copied
	return nil
}

func (f *fakeRepo) GetActiveTemplate(_ context.Context, _ db.Querier, code string, channel Channel) (*Template, error) {
	template, ok := f.templates[templateKey(code, channel)]
	if !ok {
		return nil, errors.New("шаблон не найден")
	}
	return template, nil
}

func (f *fakeRepo) FetchDue(_ context.Context, _ db.Querier, _ time.Time, _ int) ([]OutboxItem, error) {
	items := make([]OutboxItem, 0, len(f.due))
	for _, item := range f.due {
		items = append(items, *item)
	}
	return items, nil
}

func (f *fakeRepo) MarkSent(_ context.Context, _ db.Querier, id uuid.UUID, now time.Time, attempts int) error {
	item, ok := f.items[id]
	if !ok {
		return errors.New("письмо не найдено")
	}
	item.Status = StatusSent
	item.Attempts = attempts
	item.SentAt = &now
	item.LastError = nil
	return nil
}

func (f *fakeRepo) Reschedule(_ context.Context, _ db.Querier, id uuid.UUID, attempts int, scheduledAt time.Time, lastError string) error {
	item, ok := f.items[id]
	if !ok {
		return errors.New("письмо не найдено")
	}
	item.Status = StatusPending
	item.Attempts = attempts
	item.ScheduledAt = scheduledAt
	item.LastError = &lastError
	return nil
}

func (f *fakeRepo) MarkFailed(_ context.Context, _ db.Querier, id uuid.UUID, attempts int, lastError string) error {
	item, ok := f.items[id]
	if !ok {
		return errors.New("письмо не найдено")
	}
	item.Status = StatusFailed
	item.Attempts = attempts
	item.LastError = &lastError
	return nil
}

func (f *fakeRepo) GetOutbox(_ context.Context, _ db.Querier, id uuid.UUID) (*OutboxItem, error) {
	item, ok := f.items[id]
	if !ok {
		return nil, errors.New("письмо не найдено")
	}
	return item, nil
}

func (f *fakeRepo) EraseRecipient(_ context.Context, _ db.Querier, userID uuid.UUID, recipient string) error {
	for _, item := range f.items {
		if item.UserID == userID {
			item.Recipient = recipient
			item.Payload = map[string]any{}
			item.DedupKey = ""
		}
	}
	return nil
}

func (f *fakeRepo) CountPendingOutbox(_ context.Context, _ db.Querier) (int, error) {
	count := 0
	for _, item := range f.items {
		if item.Status == StatusPending {
			count++
		}
	}
	return count, nil
}

func (f *fakeRepo) InsertInApp(_ context.Context, _ db.Querier, item *InAppNotification) error {
	if item.DedupKey != "" {
		for _, existing := range f.inapp {
			if existing.DedupKey == item.DedupKey {
				return nil
			}
		}
	}
	copied := *item
	f.inapp[item.ID] = &copied
	return nil
}

func (f *fakeRepo) ListInApp(_ context.Context, _ db.Querier, userID uuid.UUID, cursor *InAppCursor, limit int) ([]InAppNotification, error) {
	var items []InAppNotification
	for _, item := range f.inapp {
		if item.UserID != userID {
			continue
		}
		if cursor != nil {
			if item.CreatedAt.After(cursor.CreatedAt) || (item.CreatedAt.Equal(cursor.CreatedAt) && item.ID.String() >= cursor.ID.String()) {
				continue
			}
		}
		items = append(items, *item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].ID.String() > items[j].ID.String()
		}
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

func (f *fakeRepo) CountUnreadInApp(_ context.Context, _ db.Querier, userID uuid.UUID) (int, error) {
	count := 0
	for _, item := range f.inapp {
		if item.UserID == userID && item.ReadAt == nil {
			count++
		}
	}
	return count, nil
}

func (f *fakeRepo) MarkInAppRead(_ context.Context, _ db.Querier, userID, id uuid.UUID, now time.Time) error {
	item, ok := f.inapp[id]
	if !ok || item.UserID != userID {
		return ErrInAppNotFound
	}
	if item.ReadAt == nil {
		item.ReadAt = &now
	}
	return nil
}

func (f *fakeRepo) MarkAllInAppRead(_ context.Context, _ db.Querier, userID uuid.UUID, now time.Time) (int, error) {
	count := 0
	for _, item := range f.inapp {
		if item.UserID == userID && item.ReadAt == nil {
			item.ReadAt = &now
			count++
		}
	}
	return count, nil
}

func (f *fakeRepo) DeleteInAppByUser(_ context.Context, _ db.Querier, userID uuid.UUID) error {
	for id, item := range f.inapp {
		if item.UserID == userID {
			delete(f.inapp, id)
		}
	}
	return nil
}

func TestEnqueueDoesNotSendSynchronously(t *testing.T) {
	repo := newFakeRepo()
	sender := &fakeSender{}
	svc := NewService(repo, fakeTx{}, sender, fixedClock{now: time.Now()}, discardLogger())

	err := svc.Enqueue(context.Background(), nil, Message{
		Recipient: "student@example.ru",
		Template:  TemplateCodeVerification,
		Payload:   map[string]any{"link": "https://example.ru/verify"},
		DedupKey:  "verification:1",
	})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	if len(sender.messages) != 0 {
		t.Fatal("письмо не должно отправляться синхронно")
	}
	if len(repo.items) != 1 {
		t.Fatalf("в outbox ожидалось 1 письмо, получено %d", len(repo.items))
	}
}

func TestEnqueueDeduplicates(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, fakeTx{}, &fakeSender{}, fixedClock{now: time.Now()}, discardLogger())

	msg := Message{
		Recipient: "student@example.ru",
		Template:  TemplateCodeVerification,
		Payload:   map[string]any{"link": "https://example.ru/verify"},
		DedupKey:  "verification:1",
	}
	if err := svc.Enqueue(context.Background(), nil, msg); err != nil {
		t.Fatalf("первая постановка: %v", err)
	}
	if err := svc.Enqueue(context.Background(), nil, msg); err != nil {
		t.Fatalf("повторная постановка: %v", err)
	}

	if len(repo.items) != 1 {
		t.Fatalf("ожидалось 1 письмо, получено %d", len(repo.items))
	}
}

func TestProcessDueSuccess(t *testing.T) {
	now := time.Date(2026, time.November, 26, 12, 0, 0, 0, time.UTC)
	repo := newFakeRepo()
	item := newDueItem(0)
	repo.items[item.ID] = item
	repo.due = []*OutboxItem{item}

	sender := &fakeSender{}
	svc := NewService(repo, fakeTx{}, sender, fixedClock{now: now}, discardLogger())

	processed, err := svc.ProcessDue(context.Background())
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if processed != 1 {
		t.Fatalf("обработано %d писем", processed)
	}
	if len(sender.messages) != 1 || sender.messages[0].To != item.Recipient {
		t.Fatalf("письмо не отправлено: %+v", sender.messages)
	}
	if item.Status != StatusSent || item.Attempts != 1 {
		t.Fatalf("состояние письма = %s/%d", item.Status, item.Attempts)
	}
}

func TestProcessDueRetryThenSuccess(t *testing.T) {
	now := time.Date(2026, time.November, 26, 12, 0, 0, 0, time.UTC)
	repo := newFakeRepo()
	item := newDueItem(0)
	repo.items[item.ID] = item
	repo.due = []*OutboxItem{item}

	sender := &fakeSender{err: errors.New("временная ошибка")}
	svc := NewService(repo, fakeTx{}, sender, fixedClock{now: now}, discardLogger())

	if _, err := svc.ProcessDue(context.Background()); err != nil {
		t.Fatalf("первая попытка: %v", err)
	}
	if item.Status != StatusPending || item.Attempts != 1 {
		t.Fatalf("после ошибки состояние = %s/%d", item.Status, item.Attempts)
	}
	if !item.ScheduledAt.After(now) {
		t.Fatalf("повтор не отложен: %s", item.ScheduledAt)
	}

	sender.err = nil
	if _, err := svc.ProcessDue(context.Background()); err != nil {
		t.Fatalf("вторая попытка: %v", err)
	}
	if item.Status != StatusSent || item.Attempts != 2 {
		t.Fatalf("после успеха состояние = %s/%d", item.Status, item.Attempts)
	}
}

func TestProcessDueExhaustsAttempts(t *testing.T) {
	now := time.Date(2026, time.November, 26, 12, 0, 0, 0, time.UTC)
	repo := newFakeRepo()
	item := newDueItem(MaxAttempts - 1)
	repo.items[item.ID] = item
	repo.due = []*OutboxItem{item}

	svc := NewService(repo, fakeTx{}, &fakeSender{err: errors.New("ошибка")}, fixedClock{now: now}, discardLogger())

	if _, err := svc.ProcessDue(context.Background()); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if item.Status != StatusFailed || item.Attempts != MaxAttempts {
		t.Fatalf("состояние = %s/%d", item.Status, item.Attempts)
	}
	if item.LastError == nil || *item.LastError == "" {
		t.Fatal("причина ошибки не сохранена")
	}
}

func TestProcessDueSkipsAlreadySent(t *testing.T) {
	repo := newFakeRepo()
	item := newDueItem(0)
	item.Status = StatusSent
	repo.items[item.ID] = item
	repo.due = []*OutboxItem{item}

	sender := &fakeSender{}
	svc := NewService(repo, fakeTx{}, sender, fixedClock{now: time.Now()}, discardLogger())

	processed, err := svc.ProcessDue(context.Background())
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if processed != 0 || len(sender.messages) != 0 {
		t.Fatalf("отправленное письмо обработано повторно: %d/%d", processed, len(sender.messages))
	}
}

func TestProcessDueLogsWithoutPersonalData(t *testing.T) {
	var logs bytes.Buffer
	logger := logging.NewWithWriter(&logs, "debug")

	repo := newFakeRepo()
	item := newDueItem(0)
	item.Recipient = "student@example.ru"
	item.Payload = map[string]any{"link": "https://example.ru/verify?token=secret-token"}
	repo.items[item.ID] = item
	repo.due = []*OutboxItem{item}

	svc := NewService(repo, fakeTx{}, &fakeSender{err: errors.New("ошибка")}, fixedClock{now: time.Now()}, logger)

	if _, err := svc.ProcessDue(context.Background()); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	output := logs.String()
	for _, secret := range []string{"student@example.ru", "secret-token", "Ссылка:"} {
		if strings.Contains(output, secret) {
			t.Fatalf("лог содержит персональные данные %q: %s", secret, output)
		}
	}
	if !strings.Contains(output, "attempts") {
		t.Fatalf("лог не содержит числа попыток: %s", output)
	}
}

func newDueItem(attempts int) *OutboxItem {
	return &OutboxItem{
		ID:          uuid.Must(uuid.NewV7()),
		Recipient:   "student@example.ru",
		Template:    TemplateCodeVerification,
		Channel:     ChannelEmail,
		Payload:     map[string]any{"link": "https://example.ru/verify"},
		Status:      StatusPending,
		Attempts:    attempts,
		ScheduledAt: time.Now(),
	}
}

func discardLogger() *slog.Logger {
	return logging.NewWithWriter(&bytes.Buffer{}, "error")
}

func TestErasePII(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, fakeTx{}, &fakeSender{}, fixedClock{now: time.Now()}, discardLogger())

	userID := uuid.Must(uuid.NewV7())
	item := &OutboxItem{
		ID:        uuid.Must(uuid.NewV7()),
		UserID:    userID,
		Channel:   ChannelEmail,
		Recipient: "student@example.ru",
		Template:  TemplateCodeVerification,
		Payload:   map[string]any{"email": "student@example.ru"},
		Status:    StatusPending,
		DedupKey:  "verification:1",
	}
	repo.items[item.ID] = item

	if err := svc.ErasePII(context.Background(), userID); err != nil {
		t.Fatalf("обезличивание: %v", err)
	}
	if item.Recipient == "student@example.ru" {
		t.Fatal("email получателя не заменён")
	}
	if len(item.Payload) != 0 {
		t.Fatalf("payload писем не очищен: %+v", item.Payload)
	}
}

func TestInAppMessageValidate(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		message InAppMessage
		wantErr bool
	}{
		{name: "корректное", message: InAppMessage{UserID: userID, Template: TemplateCodeSessionReminder, Link: "/app/plan"}},
		{name: "пустой пользователь", message: InAppMessage{Template: TemplateCodeSessionReminder}, wantErr: true},
		{name: "пустой шаблон", message: InAppMessage{UserID: userID}, wantErr: true},
		{name: "внешняя ссылка", message: InAppMessage{UserID: userID, Template: TemplateCodeSessionReminder, Link: "https://evil.example"}, wantErr: true},
		{name: "протокол-относительная ссылка", message: InAppMessage{UserID: userID, Template: TemplateCodeSessionReminder, Link: "//evil.example"}, wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.message.Validate()
			if test.wantErr && err == nil {
				t.Fatal("ожидалась ошибка")
			}
			if !test.wantErr && err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
		})
	}
}

func TestEnqueueInAppRendersAndDeduplicates(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, fakeTx{}, &fakeSender{}, fixedClock{now: time.Now()}, discardLogger())
	userID := uuid.Must(uuid.NewV7())

	msg := InAppMessage{
		UserID:   userID,
		Template: TemplateCodeSessionReminder,
		Payload:  map[string]any{"date": "9 декабря", "count": 2, "link": "/app/plan"},
		Link:     "/app/plan",
		DedupKey: "session_reminder:1",
	}
	if err := svc.EnqueueInApp(context.Background(), nil, msg); err != nil {
		t.Fatalf("первая постановка: %v", err)
	}
	if err := svc.EnqueueInApp(context.Background(), nil, msg); err != nil {
		t.Fatalf("повторная постановка: %v", err)
	}

	if len(repo.inapp) != 1 {
		t.Fatalf("ожидалось 1 уведомление, получено %d", len(repo.inapp))
	}
	for _, item := range repo.inapp {
		if item.Title != "Напоминание: 9 декабря" {
			t.Fatalf("заголовок = %q", item.Title)
		}
		if !strings.Contains(item.Body, "Невыполненных пунктов: 2") {
			t.Fatalf("тело = %q", item.Body)
		}
		if item.Code != TemplateCodeSessionReminder {
			t.Fatalf("код = %q", item.Code)
		}
	}
}

func TestEnqueueInAppRejectsExternalLink(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, fakeTx{}, &fakeSender{}, fixedClock{now: time.Now()}, discardLogger())

	err := svc.EnqueueInApp(context.Background(), nil, InAppMessage{
		UserID:   uuid.Must(uuid.NewV7()),
		Template: TemplateCodeSessionReminder,
		Link:     "https://evil.example/steal",
	})
	if err == nil {
		t.Fatal("ожидалась ошибка внешней ссылки")
	}
	if len(repo.inapp) != 0 {
		t.Fatal("уведомление с внешней ссылкой не должно сохраняться")
	}
}

func TestInAppReadOwnerAndIdempotency(t *testing.T) {
	repo := newFakeRepo()
	now := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC)
	svc := NewService(repo, fakeTx{}, &fakeSender{}, fixedClock{now: now}, discardLogger())
	owner := uuid.Must(uuid.NewV7())
	other := uuid.Must(uuid.NewV7())

	if err := svc.EnqueueInApp(context.Background(), nil, InAppMessage{
		UserID: owner, Template: TemplateCodeSessionReminder, Link: "/app/plan",
	}); err != nil {
		t.Fatalf("постановка: %v", err)
	}
	var id uuid.UUID
	for key := range repo.inapp {
		id = key
	}

	if err := svc.MarkInAppRead(context.Background(), other, id); !errors.Is(err, ErrInAppNotFound) {
		t.Fatalf("чужое уведомление: получено %v", err)
	}
	if err := svc.MarkInAppRead(context.Background(), owner, id); err != nil {
		t.Fatalf("первая отметка: %v", err)
	}
	readAt := repo.inapp[id].ReadAt
	if readAt == nil {
		t.Fatal("время прочтения не установлено")
	}
	if err := svc.MarkInAppRead(context.Background(), owner, id); err != nil {
		t.Fatalf("повторная отметка: %v", err)
	}
	if !repo.inapp[id].ReadAt.Equal(*readAt) {
		t.Fatal("повторная отметка изменила время прочтения")
	}
	if count, err := svc.UnreadInAppCount(context.Background(), owner); err != nil || count != 0 {
		t.Fatalf("непрочитанных = %d, ошибка %v", count, err)
	}
}

func TestGetActiveTemplateSeparatesChannels(t *testing.T) {
	repo := newFakeRepo()
	repo.addTemplate(&Template{Code: TemplateCodeSessionReminder, Subject: "Письмо", BodyMD: "email", Channel: ChannelEmail, Version: 1, Status: "active"})

	email, err := repo.GetActiveTemplate(context.Background(), nil, TemplateCodeSessionReminder, ChannelEmail)
	if err != nil {
		t.Fatalf("email-шаблон: %v", err)
	}
	inapp, err := repo.GetActiveTemplate(context.Background(), nil, TemplateCodeSessionReminder, ChannelInApp)
	if err != nil {
		t.Fatalf("inapp-шаблон: %v", err)
	}
	if email.Subject == inapp.Subject {
		t.Fatal("каналы вернули один и тот же шаблон")
	}
}

func TestErasePIIRemovesInApp(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, fakeTx{}, &fakeSender{}, fixedClock{now: time.Now()}, discardLogger())
	userID := uuid.Must(uuid.NewV7())

	if err := svc.EnqueueInApp(context.Background(), nil, InAppMessage{
		UserID: userID, Template: TemplateCodeSessionReminder, Link: "/app/plan",
	}); err != nil {
		t.Fatalf("постановка: %v", err)
	}
	if err := svc.ErasePII(context.Background(), userID); err != nil {
		t.Fatalf("обезличивание: %v", err)
	}
	if len(repo.inapp) != 0 {
		t.Fatalf("in-app строки остались: %d", len(repo.inapp))
	}
}

func TestRenderInAppKeepsCyrillicAndSpecialChars(t *testing.T) {
	repo := newFakeRepo()
	repo.addTemplate(&Template{
		Code:    "test_render",
		Subject: "Заголовок «{{.title}}»",
		BodyMD:  "Текст: {{.body}} & <теги> не разметка",
		Channel: ChannelInApp,
		Version: 1,
		Status:  "active",
	})
	svc := NewService(repo, fakeTx{}, &fakeSender{}, fixedClock{now: time.Now()}, discardLogger())

	if err := svc.EnqueueInApp(context.Background(), nil, InAppMessage{
		UserID:   uuid.Must(uuid.NewV7()),
		Template: "test_render",
		Payload:  map[string]any{"title": "ёжик", "body": "a & b"},
		Link:     "/app",
	}); err != nil {
		t.Fatalf("постановка: %v", err)
	}
	for _, item := range repo.inapp {
		if item.Title != "Заголовок «ёжик»" {
			t.Fatalf("заголовок = %q", item.Title)
		}
		if !strings.Contains(item.Body, "a & b") || !strings.Contains(item.Body, "<теги>") {
			t.Fatalf("тело искажено: %q", item.Body)
		}
	}
}

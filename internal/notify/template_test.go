package notify

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/logging"
)

func TestLeadNotificationTemplateMatchesMigration(t *testing.T) {
	body, err := os.ReadFile("../../migrations/000009_notify_lead_template.up.sql")
	if err != nil {
		t.Fatalf("прочитать миграцию шаблона: %v", err)
	}
	if !strings.Contains(string(body), "'"+TemplateCodeLeadNotification+"'") {
		t.Fatalf("код шаблона %q не совпадает с миграцией", TemplateCodeLeadNotification)
	}
}

func TestBackupFailureTemplateMatchesMigration(t *testing.T) {
	body, err := os.ReadFile("../../migrations/000023_notify_backup_failure_template.up.sql")
	if err != nil {
		t.Fatalf("прочитать миграцию шаблона: %v", err)
	}
	if !strings.Contains(string(body), "'"+TemplateCodeBackupFailure+"'") {
		t.Fatalf("код шаблона %q не совпадает с миграцией", TemplateCodeBackupFailure)
	}
}

func TestInAppTemplatesPresentInMigration(t *testing.T) {
	body, err := os.ReadFile("../../migrations/000040_notify_templates_channels.up.sql")
	if err != nil {
		t.Fatalf("прочитать миграцию каналов: %v", err)
	}
	content := string(body)

	for _, code := range []string{TemplateCodeSessionReminder, TemplateCodeReviewResult, TemplateCodeWeeklyReport} {
		if !strings.Contains(content, "'"+code+"'") {
			t.Errorf("в миграции отсутствует код шаблона %q", code)
		}
	}
	if strings.Count(content, "'inapp'") < 3 {
		t.Error("в миграции меньше трёх in-app шаблонов")
	}
}

// TestInAppLogsDoNotContainStudentData проверяет, что журналы постановки
// in-app уведомления не содержат ответов ученика, эталонов и персональных данных.
func TestInAppLogsDoNotContainStudentData(t *testing.T) {
	repo := newFakeRepo()
	repo.addTemplate(&Template{
		Code:    "test_logs",
		Subject: "Уведомление",
		BodyMD:  "Текст уведомления",
		Channel: ChannelInApp,
		Version: 1,
		Status:  "active",
	})
	var logs bytes.Buffer
	logger := logging.NewWithWriter(&logs, "debug")
	svc := NewService(repo, fakeTx{}, &fakeSender{}, fixedClock{now: time.Now()}, logger)

	err := svc.EnqueueInApp(context.Background(), nil, InAppMessage{
		UserID:   uuid.Must(uuid.NewV7()),
		Template: "test_logs",
		Payload: map[string]any{
			"answer": "секретный ответ ученика",
			"email":  "student@example.ru",
			"rubric": "эталонное решение",
		},
		Link: "/app/plan",
	})
	if err != nil {
		t.Fatalf("постановка: %v", err)
	}

	output := logs.String()
	for _, forbidden := range []string{"секретный ответ", "student@example.ru", "эталонное решение"} {
		if strings.Contains(output, forbidden) {
			t.Fatalf("журнал содержит персональные данные %q: %s", forbidden, output)
		}
	}
}

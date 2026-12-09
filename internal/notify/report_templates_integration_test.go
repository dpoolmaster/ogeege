package notify

import (
	"context"
	"os"
	"strings"
	"testing"

	"oge-ege/internal/shared/db"
)

// TestReportTemplatesRenderIntegration проверяет, что активные шаблоны
// parent_invite и weekly_report подставляются с реальным составом payload
// модулей progress и parent и не содержат запрещённых полей.
func TestReportTemplatesRenderIntegration(t *testing.T) {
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
	weeklyPayload := map[string]any{
		"tasks":    "10",
		"correct":  "7",
		"minutes":  "30",
		"sessions": "3",
		"summary":  "Прогноз первичного балла: 10.0 из 32.0.",
		"link":     "/app/progress",
	}
	reminderPayload := map[string]any{"count": 2, "link": "/app/plan"}
	reviewPayload := map[string]any{"link": "/app/sessions/00000000-0000-7000-8000-000000000000/result"}

	tests := []struct {
		code    string
		channel Channel
		payload map[string]any
	}{
		{code: TemplateCodeParentInvite, channel: ChannelEmail, payload: map[string]any{
			"student_name": "Иван Петров",
			"link":         "https://example.test/parent/invites/token",
		}},
		{code: TemplateCodeWeeklyReport, channel: ChannelEmail, payload: weeklyPayload},
		{code: TemplateCodeWeeklyReport, channel: ChannelInApp, payload: weeklyPayload},
		{code: TemplateCodeSessionReminder, channel: ChannelEmail, payload: reminderPayload},
		{code: TemplateCodeSessionReminder, channel: ChannelInApp, payload: reminderPayload},
		{code: TemplateCodeReviewResult, channel: ChannelEmail, payload: reviewPayload},
		{code: TemplateCodeReviewResult, channel: ChannelInApp, payload: reviewPayload},
	}

	for _, test := range tests {
		t.Run(test.code+"/"+string(test.channel), func(t *testing.T) {
			template, err := repo.GetActiveTemplate(ctx, pool, test.code, test.channel)
			if err != nil {
				t.Fatalf("активный шаблон %q не найден: %v", test.code, err)
			}
			subject, body, err := renderTemplate(template, test.payload)
			if err != nil {
				t.Fatalf("рендер шаблона: %v", err)
			}
			for name, text := range map[string]string{"subject": subject, "body": body} {
				if strings.Contains(text, "<no value>") {
					t.Fatalf("%s шаблона %q содержит незаполненный плейсхолдер: %s", name, test.code, text)
				}
			}
			lower := strings.ToLower(body)
			for _, forbidden := range []string{"answer", "statement", "rubric", "reference"} {
				if strings.Contains(lower, forbidden) {
					t.Fatalf("шаблон %q содержит запрещённое поле %q: %s", test.code, forbidden, body)
				}
			}
		})
	}
}

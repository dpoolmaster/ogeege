package admin

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

// TestSubtopicsTheoryBatchScenarioIntegration проходит сквозной сценарий
// пакетной генерации: частично заполненная крупная тема, прогресс, черновики
// и продолжение после ошибки без изменения существующих версий теории.
func TestSubtopicsTheoryBatchScenarioIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 4)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	clk := clock.New()
	tx := db.NewTxManager(pool)
	contentService := content.NewService(content.NewPgRepository(), pool, tx, clk, nil, logger)
	service := NewService(contentService, nil, NewPgRepository(), pool, tx, clk, logger)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, IP: "127.0.0.1"}

	grade := 9
	exam, err := contentService.CreateExam(ctx, content.ExamInput{
		Code: "batch_it_" + uuid.Must(uuid.NewV7()).String(), Title: "Пакетная генерация",
		Subject: "math", TheoryPromptFile: "prompts/theory-generator.md", TargetGrade: &grade,
	})
	if err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM admin.audit_log WHERE actor_id = $1`, actor.ID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM content.theory WHERE topic_id IN (SELECT id FROM content.topics WHERE exam_id = $1)`, exam.ID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM content.topics WHERE exam_id = $1 AND parent_id IS NOT NULL`, exam.ID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM content.topics WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM content.exams WHERE id = $1`, exam.ID)
	})

	section, err := contentService.CreateTopic(ctx, content.TopicInput{
		ExamID: exam.ID, Code: "batch-section", Title: "Раздел", OrderIndex: 1,
	})
	if err != nil {
		t.Fatalf("создать раздел: %v", err)
	}
	topic, err := contentService.CreateTopic(ctx, content.TopicInput{
		ExamID: exam.ID, ParentID: &section.ID, Code: "batch-topic", Title: "Крупная тема", OrderIndex: 1,
	})
	if err != nil {
		t.Fatalf("создать крупную тему: %v", err)
	}
	createSubtopic := func(code, title string, order int) *content.Topic {
		t.Helper()
		subtopic, createErr := contentService.CreateTopic(ctx, content.TopicInput{
			ExamID: exam.ID, ParentID: &topic.ID, Code: code, Title: title, OrderIndex: order,
		})
		if createErr != nil {
			t.Fatalf("создать подтему %q: %v", code, createErr)
		}

		return subtopic
	}
	existingSubtopic := createSubtopic("batch-existing", "Тема A", 1)
	failingSubtopic := createSubtopic("batch-failing", "Тема B", 2)
	freshSubtopic := createSubtopic("batch-fresh", "Тема C", 3)

	existingTheory, err := contentService.CreateTheoryVersion(ctx, content.TheoryInput{
		TopicID: existingSubtopic.ID, ContentMD: "Опубликованная теория $x^2$",
	})
	if err != nil {
		t.Fatalf("создать существующую теорию: %v", err)
	}
	existingTheory, err = contentService.PublishTheory(ctx, existingTheory.ID)
	if err != nil {
		t.Fatalf("опубликовать существующую теорию: %v", err)
	}

	var callsMu sync.Mutex
	callsByTitle := make(map[string]int)
	generator := &batchGenerator{handler: func(_ int, prompt string) (*ai.GenerateTextResult, error) {
		switch {
		case strings.Contains(prompt, "Тема B"):
			callsMu.Lock()
			callsByTitle["b"]++
			call := callsByTitle["b"]
			callsMu.Unlock()
			if call == 1 {
				return &ai.GenerateTextResult{Content: "  ", Model: "test-model"}, nil
			}

			return &ai.GenerateTextResult{Content: "Черновик темы B $x^2$", Model: "test-model"}, nil
		case strings.Contains(prompt, "Тема C"):
			return &ai.GenerateTextResult{Content: "Черновик темы C $x^2$", Model: "test-model"}, nil
		default:
			t.Errorf("модель вызвана для заполненной подтемы: %s", prompt)

			return &ai.GenerateTextResult{Content: "лишний вызов"}, nil
		}
	}}
	service.SetTextGenerator(generator)

	if _, err := service.StartSubtopicsTheoryGeneration(ctx, actor, topic.ID, false); err != nil {
		t.Fatalf("первый запуск: %v", err)
	}
	first := waitForBatchFinished(t, service, actor, topic.ID)
	if first.Status != TheoryBatchCompletedWithErrors {
		t.Fatalf("статус первого запуска = %q, ошибка = %q", first.Status, first.Error)
	}
	if first.Counts.Total != 3 || first.Counts.Skipped != 1 || first.Counts.Done != 1 || first.Counts.Errors != 1 {
		t.Fatalf("счётчики первого запуска = %+v", first.Counts)
	}

	assertTheory := func(subtopicID uuid.UUID, wantCount int, wantStatus content.Status) []content.Theory {
		t.Helper()
		versions, listErr := contentService.ListTheoryVersions(ctx, subtopicID)
		if listErr != nil {
			t.Fatalf("прочитать версии теории: %v", listErr)
		}
		if len(versions) != wantCount {
			t.Fatalf("версий теории %s = %d, ожидалось %d", subtopicID, len(versions), wantCount)
		}
		if wantCount > 0 && versions[len(versions)-1].Status != wantStatus {
			t.Fatalf("статус последней версии %s = %q, ожидался %q", subtopicID, versions[len(versions)-1].Status, wantStatus)
		}

		return versions
	}
	existingVersions := assertTheory(existingSubtopic.ID, 1, content.StatusPublished)
	if existingVersions[0].ID != existingTheory.ID || existingVersions[0].ContentMD != existingTheory.ContentMD {
		t.Fatalf("существующая теория изменилась: %+v", existingVersions[0])
	}
	assertTheory(failingSubtopic.ID, 0, content.StatusDraft)
	freshFirst := assertTheory(freshSubtopic.ID, 1, content.StatusDraft)
	if freshFirst[0].ContentMD != "Черновик темы C $x^2$" {
		t.Fatalf("черновик темы C = %+v", freshFirst[0])
	}

	if _, err := service.StartSubtopicsTheoryGeneration(ctx, actor, topic.ID, false); err != nil {
		t.Fatalf("повторный запуск: %v", err)
	}
	second := waitForBatchFinished(t, service, actor, topic.ID)
	if second.Status != TheoryBatchCompleted {
		t.Fatalf("статус повторного запуска = %q, ошибка = %q", second.Status, second.Error)
	}
	if second.Counts.Total != 3 || second.Counts.Skipped != 2 || second.Counts.Done != 1 || second.Counts.Errors != 0 {
		t.Fatalf("счётчики повторного запуска = %+v", second.Counts)
	}
	assertTheory(existingSubtopic.ID, 1, content.StatusPublished)
	assertTheory(failingSubtopic.ID, 1, content.StatusDraft)
	freshSecond := assertTheory(freshSubtopic.ID, 1, content.StatusDraft)
	if freshSecond[0].ID != freshFirst[0].ID || freshSecond[0].ContentMD != freshFirst[0].ContentMD {
		t.Fatalf("черновик темы C изменился при повторе: было %+v, стало %+v", freshFirst[0], freshSecond[0])
	}

	_, err = service.StartSubtopicsTheoryGeneration(ctx, actor, topic.ID, false)
	var validation *content.ValidationError
	if !errors.As(err, &validation) || !strings.Contains(validation.Message, "генерировать нечего") {
		t.Fatalf("запуск после заполнения всех подтем: ошибка = %v", err)
	}

	auditEntries, err := service.ListAudit(ctx, Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleAdmin}, AuditFilter{ActorID: &actor.ID})
	if err != nil {
		t.Fatalf("прочитать аудит: %v", err)
	}
	actions := make(map[string]int)
	for _, entry := range auditEntries {
		actions[entry.Action]++
	}
	if actions["generate_theory"] != 2 || actions["create"] != 2 {
		t.Fatalf("записи аудита = %+v", actions)
	}
}

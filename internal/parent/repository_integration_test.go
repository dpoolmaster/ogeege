package parent

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

// TestLinksMultiplicityIntegration проверяет, что у одного ученика может быть
// несколько активных родителей, у одного родителя — несколько детей, а
// повторная привязка к тому же ученику не создаёт вторую активную пару.
func TestLinksMultiplicityIntegration(t *testing.T) {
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
	studentID := uuid.New()
	parentOne := uuid.New()
	parentTwo := uuid.New()
	otherStudent := uuid.New()
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM parent.report_settings WHERE parent_user_id = ANY($1)`, []uuid.UUID{parentOne, parentTwo})
		_, _ = pool.Exec(context.Background(), `DELETE FROM parent.links WHERE parent_user_id = ANY($1) OR student_user_id = ANY($1)`, []uuid.UUID{parentOne, parentTwo, studentID, otherStudent})
	})

	now := time.Now().UTC()
	confirmed := now
	first, err := repo.UpsertActiveLink(ctx, pool, &Link{
		ID: uuid.New(), ParentUserID: parentOne, StudentUserID: studentID, ConfirmedAt: &confirmed,
	})
	if err != nil {
		t.Fatalf("первая привязка: %v", err)
	}
	second, err := repo.UpsertActiveLink(ctx, pool, &Link{
		ID: uuid.New(), ParentUserID: parentTwo, StudentUserID: studentID, ConfirmedAt: &confirmed,
	})
	if err != nil {
		t.Fatalf("второй родитель: %v", err)
	}
	if first.ID == second.ID {
		t.Fatal("два родителя должны иметь независимые привязки")
	}

	// Повторная привязка того же родителя к тому же ученику возвращает существующую.
	again, err := repo.UpsertActiveLink(ctx, pool, &Link{
		ID: uuid.New(), ParentUserID: parentOne, StudentUserID: studentID, ConfirmedAt: &confirmed,
	})
	if err != nil {
		t.Fatalf("повторная привязка: %v", err)
	}
	if again.ID != first.ID {
		t.Fatal("повторная привязка создала вторую активную пару")
	}

	// Несколько детей одного родителя.
	if _, err := repo.UpsertActiveLink(ctx, pool, &Link{
		ID: uuid.New(), ParentUserID: parentOne, StudentUserID: otherStudent, ConfirmedAt: &confirmed,
	}); err != nil {
		t.Fatalf("второй ребёнок: %v", err)
	}
	children, err := repo.ListActiveLinksByParent(ctx, pool, parentOne)
	if err != nil {
		t.Fatalf("список детей: %v", err)
	}
	if len(children) != 2 {
		t.Fatalf("детей = %d, ожидалось два", len(children))
	}

	// Отзыв одной привязки не влияет на другую.
	if err := repo.RevokeLink(ctx, pool, first.ID, now); err != nil {
		t.Fatalf("отзыв: %v", err)
	}
	if _, err := repo.GetActiveLink(ctx, pool, parentTwo, studentID); err != nil {
		t.Fatalf("вторая привязка должна остаться активной: %v", err)
	}
	if _, err := repo.GetActiveLink(ctx, pool, parentOne, studentID); err == nil {
		t.Fatal("отозванная привязка не должна быть активной")
	}
}

// TestReportCandidatesIntegration проверяет, что выборка получателей отчёта
// не падает на JOIN настроек и учитывает отключённую настройку.
func TestReportCandidatesIntegration(t *testing.T) {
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
	parentID := uuid.New()
	studentID := uuid.New()
	disabledParent := uuid.New()
	disabledStudent := uuid.New()
	ids := []uuid.UUID{parentID, studentID, disabledParent, disabledStudent}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM parent.report_settings WHERE parent_user_id = ANY($1)`, ids)
		_, _ = pool.Exec(context.Background(), `DELETE FROM parent.links WHERE parent_user_id = ANY($1)`, ids)
	})

	confirmed := time.Now().UTC()
	enabled, err := repo.UpsertActiveLink(ctx, pool, &Link{
		ID: uuid.New(), ParentUserID: parentID, StudentUserID: studentID, ConfirmedAt: &confirmed,
	})
	if err != nil {
		t.Fatalf("привязка: %v", err)
	}
	disabled, err := repo.UpsertActiveLink(ctx, pool, &Link{
		ID: uuid.New(), ParentUserID: disabledParent, StudentUserID: disabledStudent, ConfirmedAt: &confirmed,
	})
	if err != nil {
		t.Fatalf("привязка: %v", err)
	}
	if err := repo.UpsertReportSettings(ctx, pool, &ReportSettings{
		ID: uuid.New(), LinkID: enabled.ID, ParentUserID: parentID, WeeklyEmail: true, UpdatedAt: confirmed,
	}); err != nil {
		t.Fatalf("настройки: %v", err)
	}
	if err := repo.UpsertReportSettings(ctx, pool, &ReportSettings{
		ID: uuid.New(), LinkID: disabled.ID, ParentUserID: disabledParent, WeeklyEmail: false, UpdatedAt: confirmed,
	}); err != nil {
		t.Fatalf("настройки: %v", err)
	}

	links, err := repo.ListReportCandidates(ctx, pool)
	if err != nil {
		t.Fatalf("получатели: %v", err)
	}
	found := map[uuid.UUID]bool{}
	for _, link := range links {
		found[link.ID] = true
	}
	if !found[enabled.ID] {
		t.Fatal("привязка с включёнными отчётами не найдена")
	}
	if found[disabled.ID] {
		t.Fatal("привязка с отключёнными отчётами попала в получатели")
	}
}

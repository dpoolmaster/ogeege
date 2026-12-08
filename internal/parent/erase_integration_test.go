package parent

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

// TestErasePIIIntegration проверяет, что при удалении аккаунта родителя и ученика
// привязки отозваны, приглашения удалены, сохранённые отчёты очищены, а email и
// имя ребёнка в схеме parent отсутствуют.
func TestErasePIIIntegration(t *testing.T) {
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
	email := "erase-" + uuid.NewString() + "@example.ru"
	ids := []uuid.UUID{parentID, studentID}
	t.Cleanup(func() {
		background := context.Background()
		_, _ = pool.Exec(background, `DELETE FROM parent.weekly_reports WHERE parent_user_id = ANY($1) OR student_user_id = ANY($1)`, ids)
		_, _ = pool.Exec(background, `DELETE FROM parent.report_settings WHERE parent_user_id = ANY($1)`, ids)
		_, _ = pool.Exec(background, `DELETE FROM parent.links WHERE parent_user_id = ANY($1) OR student_user_id = ANY($1)`, ids)
		_, _ = pool.Exec(background, `DELETE FROM parent.invites WHERE student_user_id = ANY($1)`, ids)
	})

	confirmed := time.Now().UTC()
	link, err := repo.UpsertActiveLink(ctx, pool, &Link{
		ID: uuid.New(), ParentUserID: parentID, StudentUserID: studentID, ConfirmedAt: &confirmed,
	})
	if err != nil {
		t.Fatalf("привязка: %v", err)
	}
	if err := repo.CreateInvite(ctx, pool, &Invite{
		ID: uuid.New(), StudentUserID: studentID, Email: email,
		TokenHash: auth.HashToken("token"), Status: InviteActive,
		ExpiresAt: confirmed.Add(InviteTTL), CreatedAt: confirmed,
	}); err != nil {
		t.Fatalf("приглашение: %v", err)
	}
	report, err := json.Marshal(parentWeeklyReport{WeekStart: "2026-01-05", Tasks: 1})
	if err != nil {
		t.Fatalf("отчёт: %v", err)
	}
	if _, err := repo.InsertWeeklyReport(ctx, pool, &WeeklyReport{
		ID: uuid.New(), ParentUserID: parentID, StudentUserID: studentID,
		WeekStart: confirmed, Report: report,
	}); err != nil {
		t.Fatalf("недельный отчёт: %v", err)
	}

	service := &Service{
		repo: repo, db: pool, tx: db.NewTxManager(pool), clock: clock.New(),
		account: weeklyParentAccount{email: email}, logger: parentTestLogger(),
	}
	if err := service.ErasePII(ctx, studentID); err != nil {
		t.Fatalf("обезличить ученика: %v", err)
	}
	if err := service.ErasePII(ctx, parentID); err != nil {
		t.Fatalf("обезличить родителя: %v", err)
	}

	if _, err := repo.GetActiveLink(ctx, pool, parentID, studentID); err == nil {
		t.Fatal("привязка осталась активной")
	}
	var invites, reports int
	if err := pool.QueryRow(ctx, `SELECT count(*)::int FROM parent.invites WHERE student_user_id = $1 OR email = $2`, studentID, email).Scan(&invites); err != nil {
		t.Fatalf("посчитать приглашения: %v", err)
	}
	if invites != 0 {
		t.Fatalf("приглашений осталось: %d", invites)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*)::int FROM parent.weekly_reports WHERE parent_user_id = $1 OR student_user_id = $1`, parentID).Scan(&reports); err != nil {
		t.Fatalf("посчитать отчёты: %v", err)
	}
	if reports != 0 {
		t.Fatalf("отчётов осталось: %d", reports)
	}
	_ = link
}

type weeklyParentAccount struct {
	email string
}

func (a weeklyParentAccount) GetUser(_ context.Context, id uuid.UUID) (*auth.User, error) {
	return &auth.User{ID: id, Email: a.email}, nil
}

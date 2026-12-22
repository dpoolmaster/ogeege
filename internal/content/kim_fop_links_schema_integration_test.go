package content

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"oge-ege/internal/shared/db"
)

func TestKimFopContentLinksSchemaIntegration(t *testing.T) {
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
	now := time.Now().UTC()
	exam := &Exam{
		ID: uuid.Must(uuid.NewV7()), Code: "kim_fop_schema_" + uuid.Must(uuid.NewV7()).String(),
		Title: "Схема связей", Subject: "math", Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	year1 := &ExamYear{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027,
		DurationMinutes: 235, Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	year2 := &ExamYear{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2028,
		DurationMinutes: 235, Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	kim1 := &KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year1.ID, Number: 1, Part: 1,
		AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, CreatedAt: now, UpdatedAt: now,
	}
	kim2 := &KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year1.ID, Number: 2, Part: 1,
		AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, CreatedAt: now, UpdatedAt: now,
	}
	document := &FopDocument{
		ID: uuid.Must(uuid.NewV7()), OrderNumber: "schema-" + uuid.Must(uuid.NewV7()).String(),
		OrderDate:    time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		RevisionDate: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC),
		SourceFile:   "fop.pdf", SourceTitle: "Приказ", TotalPages: 100,
		CreatedAt: now, UpdatedAt: now,
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kim_content_elements WHERE exam_year_id IN ($1, $2)`, year1.ID, year2.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.fop_documents WHERE id = $1`, document.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exam_years WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exams WHERE id = $1`, exam.ID)
	})

	if err := repo.CreateExam(ctx, pool, exam); err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	if err := repo.CreateExamYear(ctx, pool, year1); err != nil {
		t.Fatalf("создать год 1: %v", err)
	}
	if err := repo.CreateExamYear(ctx, pool, year2); err != nil {
		t.Fatalf("создать год 2: %v", err)
	}
	if err := repo.CreateKimNumber(ctx, pool, kim1); err != nil {
		t.Fatalf("создать номер КИМ 1: %v", err)
	}
	if err := repo.CreateKimNumber(ctx, pool, kim2); err != nil {
		t.Fatalf("создать номер КИМ 2: %v", err)
	}
	if err := repo.CreateFopDocument(ctx, pool, document); err != nil {
		t.Fatalf("создать документ ФОП: %v", err)
	}

	const insertLink = `
INSERT INTO content.kim_content_elements (id, exam_year_id, kim_number, fop_document_id, content_code)
VALUES ($1, $2, $3, $4, $5)
`
	link1 := uuid.Must(uuid.NewV7())
	if _, err := pool.Exec(ctx, insertLink, link1, year1.ID, 1, document.ID, "1.1"); err != nil {
		t.Fatalf("вставить связь: %v", err)
	}
	link2 := uuid.Must(uuid.NewV7())
	if _, err := pool.Exec(ctx, insertLink, link2, year1.ID, 2, document.ID, "1.2"); err != nil {
		t.Fatalf("вставить вторую связь: %v", err)
	}

	if _, err := pool.Exec(ctx, insertLink, uuid.Must(uuid.NewV7()), year1.ID, 1, document.ID, "1.1"); err == nil {
		t.Fatal("дубль пары не отклонён")
	} else {
		assertPgErrorCode(t, err, "23505")
	}

	if _, err := pool.Exec(ctx, insertLink, uuid.Must(uuid.NewV7()), year2.ID, 1, document.ID, "1.3"); err == nil {
		t.Fatal("связь для чужого года не отклонена")
	} else {
		assertPgErrorCode(t, err, "23503")
	}

	if _, err := pool.Exec(ctx, insertLink, uuid.Must(uuid.NewV7()), year1.ID, 99, document.ID, "1.4"); err == nil {
		t.Fatal("связь для чужого номера не отклонена")
	} else {
		assertPgErrorCode(t, err, "23503")
	}

	if _, err := pool.Exec(ctx, `DELETE FROM content.fop_documents WHERE id = $1`, document.ID); err == nil {
		t.Fatal("удаление документа ФОП со связями не отклонено")
	} else {
		assertPgErrorCode(t, err, "23503")
	}

	if _, err := pool.Exec(ctx, `DELETE FROM content.kim_numbers WHERE id = $1`, kim1.ID); err != nil {
		t.Fatalf("удалить номер КИМ: %v", err)
	}
	var remaining []uuid.UUID
	rows, err := pool.Query(ctx, `SELECT id FROM content.kim_content_elements WHERE exam_year_id = $1`, year1.ID)
	if err != nil {
		t.Fatalf("прочитать оставшиеся связи: %v", err)
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			t.Fatalf("прочитать идентификатор связи: %v", err)
		}
		remaining = append(remaining, id)
	}
	rows.Close()
	if len(remaining) != 1 || remaining[0] != link2 {
		t.Fatalf("после удаления номера КИМ остались связи %v, ожидалась только %s", remaining, link2)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM content.kim_numbers WHERE id = $1`, kim2.ID); err != nil {
		t.Fatalf("удалить номер КИМ 2: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM content.fop_documents WHERE id = $1`, document.ID); err != nil {
		t.Fatalf("удалить документ ФОП без связей: %v", err)
	}
}

func assertPgErrorCode(t *testing.T, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != code {
		t.Fatalf("ожидалась ошибка PostgreSQL %s, получено %v", code, err)
	}
}

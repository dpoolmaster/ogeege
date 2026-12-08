package content

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type yearKesLoader struct {
	snapshots map[uuid.UUID]*KesSnapshot
}

func (l *yearKesLoader) Load(_ context.Context, examYearID uuid.UUID) (*KesSnapshot, error) {
	snapshot := l.snapshots[examYearID]
	copy := *snapshot
	return &copy, nil
}

func TestKesImportTwoYearsIntegration(t *testing.T) {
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
	service := NewService(repo, pool, db.NewTxManager(pool), clock.New(), nil, discardLogger())
	now := time.Now().UTC()
	exam := &Exam{
		ID: uuid.Must(uuid.NewV7()), Code: "kes_two_" + uuid.Must(uuid.NewV7()).String(),
		Title: "Тест", Subject: "math", Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	year1 := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2025, DurationMinutes: 235, Status: StatusDraft, CreatedAt: now, UpdatedAt: now}
	year2 := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2026, DurationMinutes: 235, Status: StatusDraft, CreatedAt: now, UpdatedAt: now}
	topic := &Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "1", Title: "Числа", OrderIndex: 1, NodeType: NodeTopic, CreatedAt: now, UpdatedAt: now}
	kim := &KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: year1.ID, Number: 1, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, CreatedAt: now, UpdatedAt: now}
	task := &Task{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year1.ID, KimNumberID: kim.ID,
		Difficulty: DifficultyEasy, StatementMD: "Старое задание", AnswerSpec: []byte(`{"kind":"number","accepted":["1"]}`),
		Source: "seed", Status: StatusDraft, ContentHash: ContentHash("Старое задание"),
		Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.tasks WHERE exam_year_id IN ($1, $2)`, year1.ID, year2.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kim_numbers WHERE exam_year_id IN ($1, $2)`, year1.ID, year2.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kes_elements WHERE codifier_id IN (SELECT id FROM content.kes_codifiers WHERE exam_year_id IN ($1, $2))`, year1.ID, year2.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kes_codifiers WHERE exam_year_id IN ($1, $2)`, year1.ID, year2.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.topics WHERE exam_id = $1`, exam.ID)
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
	if err := repo.CreateTopic(ctx, pool, topic); err != nil {
		t.Fatalf("создать тему: %v", err)
	}
	if err := repo.CreateKimNumber(ctx, pool, kim); err != nil {
		t.Fatalf("создать номер КИМ: %v", err)
	}
	loader := &yearKesLoader{snapshots: map[uuid.UUID]*KesSnapshot{
		year1.ID: {Source: "bank", Nodes: []KesNode{{Code: "1", Title: "Числа", Included: true, Children: []KesNode{{Code: "1.1", Title: "Натуральные", Included: true}}}}},
		year2.ID: {Source: "bank", Nodes: []KesNode{{Code: "1", Title: "Числа", Included: true, Children: []KesNode{{Code: "1.2", Title: "Дроби", Included: true}}}}},
	}}
	service.SetKesLoader(loader)

	first := loader.snapshots[year1.ID]
	if _, err := service.ApplyKesImport(ctx, year1.ID, first.Hash()); err != nil {
		t.Fatalf("применить снимок 2025: %v", err)
	}
	year1Snapshot, err := service.GetKesSnapshot(ctx, year1.ID)
	if err != nil {
		t.Fatalf("прочитать снимок 2025: %v", err)
	}
	var year1ElementID uuid.UUID
	for _, element := range year1Snapshot.Elements {
		if element.Code == "1.1" {
			year1ElementID = element.ID
		}
	}
	task.KesElementID = &year1ElementID
	if err := repo.CreateTask(ctx, pool, task); err != nil {
		t.Fatalf("создать задание: %v", err)
	}

	second := loader.snapshots[year2.ID]
	if _, err := service.ApplyKesImport(ctx, year2.ID, second.Hash()); err != nil {
		t.Fatalf("применить снимок 2026: %v", err)
	}
	year2Snapshot, err := service.GetKesSnapshot(ctx, year2.ID)
	if err != nil {
		t.Fatalf("прочитать снимок 2026: %v", err)
	}

	if year1Snapshot.Codifier.ID == year2Snapshot.Codifier.ID {
		t.Fatal("годы получили общий снимок")
	}
	if len(year1Snapshot.Elements) != 2 || len(year2Snapshot.Elements) != 2 {
		t.Fatalf("элементы годов: %d и %d", len(year1Snapshot.Elements), len(year2Snapshot.Elements))
	}
	if year1Snapshot.Elements[1].Code != "1.1" || year2Snapshot.Elements[1].Code != "1.2" {
		t.Fatalf("коды годов: %s и %s", year1Snapshot.Elements[1].Code, year2Snapshot.Elements[1].Code)
	}
	storedTask, err := repo.GetTask(ctx, pool, task.ID)
	if err != nil {
		t.Fatalf("задание года 1 исчезло: %v", err)
	}
	if storedTask.ExamYearID != year1.ID {
		t.Fatalf("задание привязано к другому году: %s", storedTask.ExamYearID)
	}
	if storedTask.KesElementID == nil || *storedTask.KesElementID != year1ElementID {
		t.Fatalf("ссылка на КЭС задания изменилась: %v", storedTask.KesElementID)
	}
}

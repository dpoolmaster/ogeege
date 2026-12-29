package content

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type referenceRepo struct {
	validationRepo
	task     *Task
	created  []*Task
	updated  *Task
	versions []*TaskVersion
}

func (r *referenceRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *referenceRepo) CreateTask(_ context.Context, _ db.Querier, task *Task) error {
	copied := *task
	r.created = append(r.created, &copied)
	return nil
}

func (r *referenceRepo) UpdateTask(_ context.Context, _ db.Querier, task *Task) error {
	copied := *task
	r.updated = &copied
	r.task = &copied
	return nil
}

func (r *referenceRepo) CreateTaskVersion(_ context.Context, _ db.Querier, version *TaskVersion) error {
	copied := *version
	r.versions = append(r.versions, &copied)
	return nil
}

func (r *referenceRepo) DeleteTaskAIFillMarks(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *referenceRepo) ReplaceTaskOptions(context.Context, db.Querier, uuid.UUID, []TaskOption) error {
	return nil
}

func (r *referenceRepo) ListTaskOptions(context.Context, db.Querier, uuid.UUID) ([]TaskOption, error) {
	return nil, nil
}

func (r *referenceRepo) GetTask(_ context.Context, _ db.Querier, id uuid.UUID) (*Task, error) {
	if r.task == nil || r.task.ID != id {
		return nil, ErrNotFound
	}
	copied := *r.task
	return &copied, nil
}

func (r *referenceRepo) GetTaskByHashInYear(context.Context, db.Querier, uuid.UUID, []byte) (*Task, error) {
	return nil, ErrNotFound
}

func TestShortAnswerReferenceSolutionSaveVersionAndImport(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())

	base := validationRepo{
		exam:    &Exam{ID: examID, Code: "oge_math", Status: StatusPublished},
		year:    &ExamYear{ID: yearID, ExamID: examID, Year: 2027, Status: StatusPublished},
		kim:     &KimNumber{ID: kimID, ExamYearID: yearID, Number: 1, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1},
		topic:   &Topic{ID: topicID, ExamID: examID, Code: "numbers", Title: "Числа"},
		kimLink: &KimTopic{KimNumberID: kimID, TopicID: topicID},
	}
	repo := &referenceRepo{validationRepo: base}
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
	ctx := context.Background()

	input := TaskInput{
		ExamYearID: yearID, KimNumberID: kimID, TopicID: &topicID,
		Difficulty: DifficultyEasy, StatementMD: "Вычислите $1+1$",
		AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["2"]}`), Source: "seed",
		ReferenceSolutionMD: "## Решение\n\nСкладываем: $1+1=2$.",
	}
	created, err := service.CreateTask(ctx, input)
	if err != nil {
		t.Fatalf("создать задание с эталоном: %v", err)
	}
	if created.ReferenceSolutionMD != input.ReferenceSolutionMD || len(repo.created) != 1 ||
		repo.created[0].ReferenceSolutionMD != input.ReferenceSolutionMD {
		t.Fatalf("эталон не сохранён: %+v", created)
	}

	published := *created
	published.Status = StatusPublished
	published.IsPublic = true
	repo.task = &published
	nextInput := input
	nextInput.ReferenceSolutionMD = "## Новое решение\n\nОтвет: $2$."
	updated, err := service.UpdateTask(ctx, published.ID, nextInput, nil)
	if err != nil {
		t.Fatalf("обновить опубликованное задание: %v", err)
	}
	if updated.ReferenceSolutionMD != nextInput.ReferenceSolutionMD || len(repo.versions) != 1 {
		t.Fatalf("новая версия с эталоном не создана: %+v, версии %+v", updated, repo.versions)
	}
	if repo.versions[0].ReferenceSolutionMD != input.ReferenceSolutionMD {
		t.Fatalf("прежняя версия потеряла эталон: %+v", repo.versions[0])
	}

	report, err := service.ImportTasks(ctx, []ImportItem{{
		ExamYearID: yearID, KimNumberID: kimID, TopicID: &topicID,
		Difficulty: DifficultyEasy, StatementMD: "Импортированное задание $2+2$",
		AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["4"]}`), Source: "fipi",
		ReferenceSolutionMD: "## Импортированный эталон\n\nОтвет: $4$.",
	}})
	if err != nil {
		t.Fatalf("импорт: %v", err)
	}
	if len(report.Created) != 1 || len(repo.created) != 2 {
		t.Fatalf("отчёт импорта = %+v, создано = %d", report, len(repo.created))
	}
	if !strings.Contains(repo.created[1].ReferenceSolutionMD, "Импортированный эталон") {
		t.Fatalf("импорт потерял эталон: %q", repo.created[1].ReferenceSolutionMD)
	}
}

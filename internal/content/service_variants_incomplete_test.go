package content

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type variantIncompleteRepo struct {
	Repository
	year     *ExamYear
	tasks    map[uuid.UUID]*Task
	variant  *Variant
	created  bool
	status   Status
	statused bool
}

func (r *variantIncompleteRepo) GetExamYear(_ context.Context, _ db.Querier, id uuid.UUID) (*ExamYear, error) {
	if r.year == nil || r.year.ID != id {
		return nil, ErrNotFound
	}
	return r.year, nil
}

func (r *variantIncompleteRepo) GetTask(_ context.Context, _ db.Querier, id uuid.UUID) (*Task, error) {
	task, ok := r.tasks[id]
	if !ok {
		return nil, ErrNotFound
	}
	copied := *task
	return &copied, nil
}

func (r *variantIncompleteRepo) CreateVariant(_ context.Context, _ db.Querier, _ *Variant) error {
	r.created = true
	return nil
}

func (r *variantIncompleteRepo) GetVariant(_ context.Context, _ db.Querier, id uuid.UUID) (*Variant, error) {
	if r.variant == nil || r.variant.ID != id {
		return nil, ErrNotFound
	}
	copied := *r.variant
	copied.Tasks = append([]VariantTask(nil), r.variant.Tasks...)
	return &copied, nil
}

func (r *variantIncompleteRepo) SetVariantStatus(_ context.Context, _ db.Querier, _ uuid.UUID, status Status, _ time.Time) error {
	r.status = status
	r.statused = true
	return nil
}

func TestCreateVariantRejectsTaskWithoutAnswerRules(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	incompleteID := uuid.Must(uuid.NewV7())
	completeID := uuid.Must(uuid.NewV7())
	repo := &variantIncompleteRepo{
		year: &ExamYear{ID: yearID, Year: 2027, DurationMinutes: 180},
		tasks: map[uuid.UUID]*Task{
			incompleteID: {ID: incompleteID, ExamYearID: yearID, AnswerSpec: json.RawMessage(`{}`)},
			completeID:   {ID: completeID, ExamYearID: yearID, AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["2"]}`)},
		},
	}
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
	input := VariantInput{
		ExamYearID: yearID, Title: "Вариант", Kind: VariantPractice, DurationMinutes: 60,
		Tasks: []VariantTaskInput{{TaskID: completeID, Points: 1}},
	}

	_, err := service.CreateVariant(context.Background(), VariantInput{
		ExamYearID: yearID, Title: "Вариант", Kind: VariantPractice, DurationMinutes: 60,
		Tasks: []VariantTaskInput{{TaskID: incompleteID, Points: 1}},
	})
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Field != "task_id" {
		t.Fatalf("ошибка = %v, ожидалась ошибка task_id", err)
	}
	if repo.created {
		t.Fatal("вариант с неполным заданием не должен создаваться")
	}

	if _, err := service.CreateVariant(context.Background(), input); err != nil {
		t.Fatalf("создать вариант с полным заданием: %v", err)
	}
	if !repo.created {
		t.Fatal("вариант с полным заданием не создан")
	}
}

func TestPublishVariantRejectsTaskWithoutAnswerRules(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	variantID := uuid.Must(uuid.NewV7())
	incompleteID := uuid.Must(uuid.NewV7())
	completeID := uuid.Must(uuid.NewV7())
	repo := &variantIncompleteRepo{
		tasks: map[uuid.UUID]*Task{
			incompleteID: {ID: incompleteID, ExamYearID: yearID, AnswerSpec: json.RawMessage(`{}`)},
			completeID:   {ID: completeID, ExamYearID: yearID, AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["2"]}`)},
		},
		variant: &Variant{
			ID: variantID, ExamYearID: yearID, Status: StatusDraft,
			Tasks: []VariantTask{{Position: 1, TaskID: incompleteID, Points: 1}},
		},
	}
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	_, err := service.PublishVariant(context.Background(), variantID)
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Field != "tasks" {
		t.Fatalf("ошибка = %v, ожидалась ошибка tasks", err)
	}
	if repo.statused {
		t.Fatal("вариант с неполным заданием не должен публиковаться")
	}

	repo.variant.Tasks = []VariantTask{{Position: 1, TaskID: completeID, Points: 1}}
	if _, err := service.PublishVariant(context.Background(), variantID); err != nil {
		t.Fatalf("опубликовать полный вариант: %v", err)
	}
	if !repo.statused || repo.status != StatusPublished {
		t.Fatalf("статус варианта = %q, statused=%v", repo.status, repo.statused)
	}
}

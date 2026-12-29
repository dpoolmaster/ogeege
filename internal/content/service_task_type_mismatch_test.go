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

type taskMismatchRepo struct {
	validationRepo
	task          *Task
	options       []TaskOption
	statusChanged bool
	updated       bool
}

func (r *taskMismatchRepo) GetTask(_ context.Context, _ db.Querier, id uuid.UUID) (*Task, error) {
	if r.task == nil || r.task.ID != id {
		return nil, ErrNotFound
	}

	return r.task, nil
}

func (r *taskMismatchRepo) ListTaskOptions(context.Context, db.Querier, uuid.UUID) ([]TaskOption, error) {
	return r.options, nil
}

func (r *taskMismatchRepo) SetTaskStatus(context.Context, db.Querier, uuid.UUID, Status, bool, time.Time) error {
	r.statusChanged = true

	return nil
}

func (r *taskMismatchRepo) DeleteTaskAIFillMarks(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *taskMismatchRepo) UpdateTask(context.Context, db.Querier, *Task) error {
	r.updated = true

	return nil
}

func (r *taskMismatchRepo) CreateTaskVersion(context.Context, db.Querier, *TaskVersion) error {
	r.updated = true

	return nil
}

func TestTaskTypeMismatchRejectedOnPublishAndUpdate(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	shortKim := &KimNumber{ID: kimID, ExamYearID: yearID, Number: 1, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1}

	newRepo := func(task *Task) *taskMismatchRepo {
		return &taskMismatchRepo{
			validationRepo: validationRepo{
				exam:  &Exam{ID: examID, Code: "oge_math", Status: StatusPublished},
				year:  &ExamYear{ID: yearID, ExamID: examID, Year: 2027},
				kim:   shortKim,
				topic: &Topic{ID: topicID, ExamID: examID, Code: "numbers"},
			},
			task: task,
		}
	}
	extendedSpec := json.RawMessage(`{"kind":"extended"}`)

	t.Run("публикация отклоняется", func(t *testing.T) {
		repo := newRepo(&Task{
			ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, KimNumberID: kimID, TopicID: &topicID,
			Difficulty: DifficultyEasy, StatementMD: "Задание", AnswerSpec: extendedSpec,
			Source: "seed", Status: StatusDraft, Version: 1,
		})
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		_, err := service.PublishTask(context.Background(), repo.task.ID, nil)
		var validationErr *ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "answer_spec" {
			t.Fatalf("ошибка = %v, ожидалась ошибка answer_spec", err)
		}
		if repo.statusChanged {
			t.Fatal("задание не должно публиковаться при рассогласовании типов")
		}
	})

	t.Run("изменение отклоняется", func(t *testing.T) {
		repo := newRepo(&Task{
			ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, KimNumberID: kimID, TopicID: &topicID,
			Difficulty: DifficultyEasy, StatementMD: "Задание", AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["1"]}`),
			Source: "seed", Status: StatusPublished, IsPublic: true, Version: 2,
		})
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		_, err := service.UpdateTask(context.Background(), repo.task.ID, TaskInput{
			ExamYearID: yearID, KimNumberID: kimID, TopicID: &topicID,
			Difficulty: DifficultyEasy, StatementMD: "Задание", AnswerSpec: extendedSpec, Source: "seed",
		}, nil)
		var validationErr *ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "answer_spec" {
			t.Fatalf("ошибка = %v, ожидалась ошибка answer_spec", err)
		}
		if repo.updated {
			t.Fatal("прежняя версия задания не должна меняться")
		}
		if string(repo.task.AnswerSpec) != `{"kind":"number","accepted":["1"]}` || repo.task.Version != 2 {
			t.Fatalf("задание изменилось: %+v", repo.task)
		}
	})
}

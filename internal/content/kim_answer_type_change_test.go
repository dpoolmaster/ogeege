package content

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type kimChangeRepo struct {
	validationRepo
	tasks   []Task
	updated bool
}

func (r *kimChangeRepo) ListTasks(_ context.Context, _ db.Querier, filter TaskFilter) ([]Task, error) {
	var result []Task
	for _, task := range r.tasks {
		if filter.KimNumberID != nil && task.KimNumberID != *filter.KimNumberID {
			continue
		}
		result = append(result, task)
	}

	return result, nil
}

func (r *kimChangeRepo) UpdateKimNumber(_ context.Context, _ db.Querier, number *KimNumber) error {
	r.updated = true
	*r.kim = *number

	return nil
}

func TestUpdateKimNumberRejectsIncompatibleTasks(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		current    AnswerType
		next       AnswerType
		taskKind   string
		wantErr    bool
		wantUpdate bool
	}{
		{name: "короткий тип с коротким заданием", current: AnswerTypeShort, next: AnswerTypeShort, taskKind: "number", wantUpdate: true},
		{name: "развёрнутый тип с развёрнутым заданием", current: AnswerTypeShort, next: AnswerTypeExtended, taskKind: "extended", wantUpdate: true},
		{name: "развёрнутый тип с коротким заданием", current: AnswerTypeShort, next: AnswerTypeExtended, taskKind: "number", wantErr: true},
		{name: "короткий тип с развёрнутым заданием", current: AnswerTypeExtended, next: AnswerTypeShort, taskKind: "extended", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kim := &KimNumber{ID: kimID, ExamYearID: yearID, Number: 1, Part: 1, AnswerType: tt.current, MaxPrimaryScore: 1}
			repo := &kimChangeRepo{
				validationRepo: validationRepo{
					exam: &Exam{ID: examID, Code: "oge_math"},
					year: &ExamYear{ID: yearID, ExamID: examID},
					kim:  kim,
				},
				tasks: []Task{{
					ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, KimNumberID: kimID, TopicID: &topicID,
					AnswerSpec: json.RawMessage(`{"kind":"` + tt.taskKind + `"}`), Status: StatusDraft,
				}},
			}
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

			_, err := service.UpdateKimNumber(context.Background(), kimID, KimNumberInput{
				ExamYearID: yearID, Number: 1, Part: 1, AnswerType: tt.next, MaxPrimaryScore: 1,
			})
			if tt.wantErr {
				var validationErr *ValidationError
				if !errors.As(err, &validationErr) || validationErr.Field != "answer_type" {
					t.Fatalf("ошибка = %v, ожидалась ошибка answer_type", err)
				}
				if repo.updated {
					t.Fatal("номер КИМ не должен меняться при конфликте")
				}

				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if !repo.updated || kim.AnswerType != tt.next {
				t.Fatalf("номер КИМ не обновлён: %+v", kim)
			}
		})
	}
}

package content

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestValidateTaskPublishSubtopic(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	subtopicID := uuid.Must(uuid.NewV7())

	base := validationRepo{
		exam:  &Exam{ID: examID, Code: "oge_math", Status: StatusPublished},
		year:  &ExamYear{ID: yearID, ExamID: examID, Year: 2026},
		kim:   &KimNumber{ID: kimID, ExamYearID: yearID, Number: 1, Part: 1, MaxPrimaryScore: 1},
		topic: &Topic{ID: subtopicID, ExamID: examID, Code: "subtopic", NodeType: NodeSubtopic},
	}
	input := TaskInput{
		ExamYearID:  yearID,
		KimNumberID: kimID,
		TopicID:     &subtopicID,
		Difficulty:  DifficultyEasy,
		StatementMD: "Вычислите $1+1$",
		AnswerSpec:  json.RawMessage(`{"kind":"number","accepted":["2"]}`),
		Source:      "seed",
	}

	t.Run("подтема со связью", func(t *testing.T) {
		repo := base
		repo.kimLink = &KimTopic{KimNumberID: kimID, TopicID: subtopicID}
		service := NewService(&repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		if err := service.validateTask(context.Background(), service.db, input, true, false); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
	})

	t.Run("подтема без связи", func(t *testing.T) {
		repo := base
		service := NewService(&repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		err := service.validateTask(context.Background(), service.db, input, true, false)
		var validationErr *ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "topic_id" {
			t.Fatalf("ошибка = %v, ожидалась ошибка валидации topic_id", err)
		}
	})
}

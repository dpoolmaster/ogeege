package content

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func sectionTargetRepo() *validationRepo {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())

	return &validationRepo{
		exam:  &Exam{ID: examID, Code: "oge_math", Status: StatusPublished},
		year:  &ExamYear{ID: yearID, ExamID: examID, Year: 2026},
		kim:   &KimNumber{ID: kimID, ExamYearID: yearID, Number: 1, Part: 1, MaxPrimaryScore: 1},
		topic: &Topic{ID: sectionID, ExamID: examID, Code: "section", NodeType: NodeSection},
	}
}

func TestValidateTaskRejectsSection(t *testing.T) {
	repo := sectionTargetRepo()
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	err := service.validateTask(context.Background(), service.db, TaskInput{
		ExamYearID:  repo.year.ID,
		KimNumberID: repo.kim.ID,
		TopicID:     &repo.topic.ID,
		Difficulty:  DifficultyEasy,
		StatementMD: "Вычислите $1+1$",
		AnswerSpec:  json.RawMessage(`{"kind":"number","accepted":["2"]}`),
		Source:      "seed",
	}, false, false)

	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Field != "topic_id" {
		t.Fatalf("ошибка = %v, ожидалась ошибка валидации topic_id", err)
	}
}

func TestSetKimTopicsRejectsSection(t *testing.T) {
	repo := sectionTargetRepo()
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	_, err := service.SetKimTopics(context.Background(), repo.kim.ID, []KimTopicInput{{TopicID: repo.topic.ID, Weight: 1}})
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Field != "topic_id" {
		t.Fatalf("ошибка = %v, ожидалась ошибка валидации topic_id", err)
	}
}

func TestEnsureKimTopicRejectsSection(t *testing.T) {
	repo := sectionTargetRepo()
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	err := service.EnsureKimTopic(context.Background(), repo.kim.ID, repo.topic.ID, 1)
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Field != "topic_id" {
		t.Fatalf("ошибка = %v, ожидалась ошибка валидации topic_id", err)
	}
}

package content

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type importMismatchRepo struct {
	*importTestRepo
	exam    *Exam
	kim     *KimNumber
	topic   *Topic
	kimLink *KimTopic
	created bool
	options bool
}

func (r *importMismatchRepo) GetExam(_ context.Context, _ db.Querier, id uuid.UUID) (*Exam, error) {
	if r.exam == nil || r.exam.ID != id {
		return nil, ErrNotFound
	}

	return r.exam, nil
}

func (r *importMismatchRepo) GetKimNumber(_ context.Context, _ db.Querier, id uuid.UUID) (*KimNumber, error) {
	if r.kim == nil || r.kim.ID != id {
		return nil, ErrNotFound
	}

	return r.kim, nil
}

func (r *importMismatchRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *importMismatchRepo) GetTopic(_ context.Context, _ db.Querier, id uuid.UUID) (*Topic, error) {
	if r.topic == nil || r.topic.ID != id {
		return nil, ErrNotFound
	}

	return r.topic, nil
}

func (r *importMismatchRepo) GetKimTopic(_ context.Context, _ db.Querier, kimID, topicID uuid.UUID) (*KimTopic, error) {
	if r.kimLink == nil || r.kimLink.KimNumberID != kimID || r.kimLink.TopicID != topicID {
		return nil, ErrNotFound
	}

	return r.kimLink, nil
}

func (r *importMismatchRepo) CreateTask(_ context.Context, _ db.Querier, task *Task) error {
	r.created = true
	r.tasks = append(r.tasks, *task)

	return nil
}

func (r *importMismatchRepo) ReplaceTaskOptions(context.Context, db.Querier, uuid.UUID, []TaskOption) error {
	r.options = true

	return nil
}

func TestImportRejectsExtendedOnShortKim(t *testing.T) {
	exam := &Exam{ID: uuid.Must(uuid.NewV7()), Code: "oge_math", Status: StatusPublished}
	year := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, Status: StatusPublished}
	kim := &KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 1, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1}
	topic := &Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "numbers", Title: "Числа"}

	base := newImportTestRepo()
	base.years[year.ID] = year
	repo := &importMismatchRepo{importTestRepo: base, exam: exam, kim: kim, topic: topic}
	service := NewService(repo, nil, fakeTx{}, importFixedClock{now: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}, nil, discardLogger())

	report, err := service.ImportTasks(context.Background(), []ImportItem{{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyEasy, StatementMD: "Развёрнутое задание",
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`), Source: "seed",
	}})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(report.Created) != 0 {
		t.Fatalf("созданные задания = %+v, ожидалось пусто", report.Created)
	}
	if len(report.Rejected) != 1 {
		t.Fatalf("отклонённые = %+v, ожидалось одно", report.Rejected)
	}
	if !strings.Contains(report.Rejected[0].Reason, "тип проверки не соответствует типу ответа") {
		t.Fatalf("причина = %q", report.Rejected[0].Reason)
	}
	if repo.created || repo.options {
		t.Fatal("рассогласованный элемент не должен создавать задание")
	}
}

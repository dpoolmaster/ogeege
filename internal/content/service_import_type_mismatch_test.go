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
	exam          *Exam
	kim           *KimNumber
	topic         *Topic
	kimLink       *KimTopic
	created       bool
	options       bool
	changeRecords int
}

func (r *importMismatchRepo) InsertTaskChange(_ context.Context, _ db.Querier, _ *TaskChange) error {
	r.changeRecords++

	return nil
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

func TestImportRejectsShortOnExtendedKim(t *testing.T) {
	exam := &Exam{ID: uuid.Must(uuid.NewV7()), Code: "oge_math", Status: StatusPublished}
	year := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, Status: StatusPublished}
	kim := &KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 2, Part: 2, AnswerType: AnswerTypeExtended, MaxPrimaryScore: 2}
	topic := &Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "numbers", Title: "Числа"}

	base := newImportTestRepo()
	base.years[year.ID] = year
	repo := &importMismatchRepo{importTestRepo: base, exam: exam, kim: kim, topic: topic}
	service := NewService(repo, nil, fakeTx{}, importFixedClock{now: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}, nil, discardLogger())

	report, err := service.ImportTasks(context.Background(), []ImportItem{{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyEasy, StatementMD: "Короткое задание",
		AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["2"]}`), Source: "seed",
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

func TestConfirmImportItemAnswerRejectsAnswerTypeMismatch(t *testing.T) {
	tests := []struct {
		name           string
		itemAnswerType string
		kimAnswerType  AnswerType
	}{
		{name: "развёрнутый ответ на коротком номере", itemAnswerType: string(AnswerTypeExtended), kimAnswerType: AnswerTypeShort},
		{name: "короткий ответ на развёрнутом номере", itemAnswerType: string(AnswerTypeShort), kimAnswerType: AnswerTypeExtended},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exam := &Exam{ID: uuid.Must(uuid.NewV7()), Code: "oge_math", Status: StatusPublished}
			year := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, Status: StatusPublished}
			kim := &KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 1, Part: 1, AnswerType: tt.kimAnswerType, MaxPrimaryScore: 1}
			topic := &Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "numbers", Title: "Числа"}

			base := newImportTestRepo()
			base.years[year.ID] = year
			job := &ImportJob{
				ID: uuid.Must(uuid.NewV7()), Kind: ImportKindFipiScan, ExamYearID: year.ID,
				Status: ImportJobCompleted, CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
			}
			base.jobs[job.ID] = job
			item := ImportQueueItem{
				ID: uuid.Must(uuid.NewV7()), JobID: job.ID, ExamYearID: year.ID, Source: "fipi",
				ExternalID: "mismatch-" + uuid.Must(uuid.NewV7()).String(), Status: ImportItemNeedsReview,
				AnswerType: tt.itemAnswerType, KesCodes: []string{}, Images: []ImportImage{}, Options: []ImportOption{},
				KimNumberID: &kim.ID, TopicID: &topic.ID, StatementMD: "Задание для подтверждения",
				ReviewReason: "ответ не подтверждён", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
			}
			base.items = append(base.items, item)

			repo := &importMismatchRepo{importTestRepo: base, exam: exam, kim: kim, topic: topic}
			service := NewService(repo, nil, fakeTx{}, importFixedClock{now: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}, nil, discardLogger())

			_, err := service.ConfirmImportItemAnswer(context.Background(), item.ID, "42", nil)
			if err == nil {
				t.Fatal("ожидалась ошибка при рассогласовании типов")
			}
			if !strings.Contains(err.Error(), "тип проверки не соответствует типу ответа") {
				t.Fatalf("ошибка = %q, ожидалось сообщение о несоответствии типа проверки", err)
			}
			if repo.created || repo.options {
				t.Fatal("рассогласованный подтверждённый ответ не должен создавать задание")
			}
			if len(base.tasks) != 0 {
				t.Fatalf("созданные задания = %+v, ожидалось пусто", base.tasks)
			}
			stored, getErr := base.GetImportItem(context.Background(), nil, item.ID)
			if getErr != nil {
				t.Fatalf("прочитать элемент после ошибки: %v", getErr)
			}
			if stored.Status != ImportItemNeedsReview || stored.AnswerVerified || stored.AnswerCandidate != "" {
				t.Fatalf("элемент после ошибки = %+v, ожидалось сохранение needs_review без подтверждённого ответа", stored)
			}
		})
	}
}

func TestConfirmImportItemAnswerAllowsEmptyAnswerForExtended(t *testing.T) {
	exam := &Exam{ID: uuid.Must(uuid.NewV7()), Code: "oge_math", Status: StatusPublished}
	year := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, Status: StatusPublished}
	kim := &KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 20, Part: 2, AnswerType: AnswerTypeExtended, MaxPrimaryScore: 2}
	topic := &Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "inequalities", Title: "Неравенства"}

	base := newImportTestRepo()
	base.years[year.ID] = year
	job := &ImportJob{
		ID: uuid.Must(uuid.NewV7()), Kind: ImportKindFipiScan, ExamYearID: year.ID,
		Status: ImportJobCompleted, NeedsReview: 1, CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
	}
	base.jobs[job.ID] = job
	item := ImportQueueItem{
		ID: uuid.Must(uuid.NewV7()), JobID: job.ID, ExamYearID: year.ID, Source: "fipi",
		ExternalID: "extended-" + uuid.Must(uuid.NewV7()).String(), Status: ImportItemNeedsReview,
		AnswerType: string(AnswerTypeExtended), KesCodes: []string{}, Images: []ImportImage{}, Options: []ImportOption{},
		KimNumberID: &kim.ID, TopicID: &topic.ID, StatementMD: "Решите неравенство",
		CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
	}
	base.items = append(base.items, item)

	repo := &importMismatchRepo{importTestRepo: base, exam: exam, kim: kim, topic: topic}
	service := NewService(repo, nil, fakeTx{}, importFixedClock{now: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}, nil, discardLogger())

	confirmed, err := service.ConfirmImportItemAnswer(context.Background(), item.ID, "", nil)
	if err != nil {
		t.Fatalf("подтвердить развёрнутый ответ без текста ответа: %v", err)
	}
	if confirmed.TaskID == nil || confirmed.Status != ImportItemImported {
		t.Fatalf("элемент = %+v, ожидалось imported с заданием", confirmed)
	}
	if !repo.created || len(base.tasks) != 1 {
		t.Fatalf("задание не создано: created=%v tasks=%+v", repo.created, base.tasks)
	}
	storedJob := base.jobs[job.ID]
	if storedJob.NeedsReview != 0 || storedJob.Verified != 1 {
		t.Fatalf("счётчики работы = %+v", storedJob)
	}
}

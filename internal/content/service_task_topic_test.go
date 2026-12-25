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

type taskTopicRepo struct {
	Repository
	task          *Task
	options       []TaskOption
	year          *ExamYear
	exam          *Exam
	kim           *KimNumber
	topics        map[uuid.UUID]*Topic
	kimLinks      map[string]bool
	candidates    []TaskTopicCandidate
	examTopics    []Topic
	kimNumbers    []TopicKimNumber
	kimNumbersErr error
	kimYearID     uuid.UUID
	kimTopicID    uuid.UUID
	kimCalls      int
	versions      []*TaskVersion
	updateCalls   int
	updatedTopic  uuid.UUID
	updatedVer    int
	updatedAt     time.Time
}

func newTaskTopicRepo() *taskTopicRepo {
	return &taskTopicRepo{topics: make(map[uuid.UUID]*Topic), kimLinks: make(map[string]bool)}
}

func (r *taskTopicRepo) addKimLink(kimID, topicID uuid.UUID) {
	r.kimLinks[kimID.String()+"|"+topicID.String()] = true
}

func (r *taskTopicRepo) GetTask(_ context.Context, _ db.Querier, id uuid.UUID) (*Task, error) {
	if r.task == nil || r.task.ID != id {
		return nil, ErrNotFound
	}
	copied := *r.task

	return &copied, nil
}

func (r *taskTopicRepo) ListTaskOptions(_ context.Context, _ db.Querier, taskID uuid.UUID) ([]TaskOption, error) {
	if r.task == nil || r.task.ID != taskID {
		return nil, nil
	}

	return r.options, nil
}

func (r *taskTopicRepo) GetExamYear(_ context.Context, _ db.Querier, id uuid.UUID) (*ExamYear, error) {
	if r.year == nil || r.year.ID != id {
		return nil, ErrNotFound
	}

	return r.year, nil
}

func (r *taskTopicRepo) GetExam(_ context.Context, _ db.Querier, id uuid.UUID) (*Exam, error) {
	if r.exam == nil || r.exam.ID != id {
		return nil, ErrNotFound
	}

	return r.exam, nil
}

func (r *taskTopicRepo) GetKimNumber(_ context.Context, _ db.Querier, id uuid.UUID) (*KimNumber, error) {
	if r.kim == nil || r.kim.ID != id {
		return nil, ErrNotFound
	}

	return r.kim, nil
}

func (r *taskTopicRepo) ListTaskTopicCandidates(_ context.Context, _ db.Querier, _ uuid.UUID, _ uuid.UUID) ([]TaskTopicCandidate, error) {
	return r.candidates, nil
}

func (r *taskTopicRepo) ListExamTopics(_ context.Context, _ db.Querier, _ uuid.UUID) ([]Topic, error) {
	return r.examTopics, nil
}

func (r *taskTopicRepo) ListTopicKimNumbers(_ context.Context, _ db.Querier, examYearID, topicID uuid.UUID) ([]TopicKimNumber, error) {
	r.kimCalls++
	r.kimYearID = examYearID
	r.kimTopicID = topicID
	if r.kimNumbersErr != nil {
		return nil, r.kimNumbersErr
	}
	return r.kimNumbers, nil
}

func (r *taskTopicRepo) GetTopic(_ context.Context, _ db.Querier, id uuid.UUID) (*Topic, error) {
	topic, ok := r.topics[id]
	if !ok {
		return nil, ErrNotFound
	}

	return topic, nil
}

func (r *taskTopicRepo) GetKimTopic(_ context.Context, _ db.Querier, kimNumberID, topicID uuid.UUID) (*KimTopic, error) {
	if !r.kimLinks[kimNumberID.String()+"|"+topicID.String()] {
		return nil, ErrNotFound
	}

	return &KimTopic{KimNumberID: kimNumberID, TopicID: topicID, Weight: 1}, nil
}

func (r *taskTopicRepo) CreateTaskVersion(_ context.Context, _ db.Querier, version *TaskVersion) error {
	copied := *version
	r.versions = append(r.versions, &copied)

	return nil
}

func (r *taskTopicRepo) UpdateTaskTopic(_ context.Context, _ db.Querier, _ uuid.UUID, topicID uuid.UUID, version int, now time.Time) error {
	r.updateCalls++
	r.updatedTopic = topicID
	r.updatedVer = version
	r.updatedAt = now
	if r.task != nil {
		r.task.TopicID = &topicID
		r.task.Version = version
		r.task.UpdatedAt = now
	}

	return nil
}

func TestGetTaskTopicFormDataReturnsYearExamAndTopics(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	repo := newTaskTopicRepo()
	repo.exam = &Exam{ID: examID, Code: "oge_math", Title: "ОГЭ математика", Subject: "math"}
	repo.year = &ExamYear{ID: yearID, ExamID: examID, Year: 2026}
	repo.examTopics = []Topic{
		{ID: sectionID, ExamID: examID, Code: "1", Title: "Числа", NodeType: NodeSection},
		{ID: topicID, ExamID: examID, ParentID: &sectionID, Code: "1.2", Title: "Обыкновенные дроби", NodeType: NodeTopic},
	}
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	data, err := service.GetTaskTopicFormData(context.Background(), yearID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if data.Exam.Subject != "math" || data.ExamYear.Year != 2026 || len(data.Topics) != 2 ||
		data.Topics[1].Code != "1.2" || data.Topics[1].NodeType != NodeTopic {
		t.Fatalf("данные формы = %+v", data)
	}
}

func TestGetTaskTopicFormDataMissingYear(t *testing.T) {
	service := NewService(newTaskTopicRepo(), nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	_, err := service.GetTaskTopicFormData(context.Background(), uuid.Must(uuid.NewV7()))
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("ошибка = %v, ожидалась ErrNotFound", err)
	}
}

func TestListTopicKimNumbers(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	repo := newTaskTopicRepo()
	repo.kimNumbers = []TopicKimNumber{{KimNumberID: kimID, Number: 12}, {KimNumberID: uuid.Must(uuid.NewV7()), Number: 20}}
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	items, err := service.ListTopicKimNumbers(context.Background(), yearID, topicID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(items) != 2 || items[0].KimNumberID != kimID || items[0].Number != 12 || items[1].Number != 20 {
		t.Fatalf("КИМ = %+v", items)
	}
	if repo.kimCalls != 1 || repo.kimYearID != yearID || repo.kimTopicID != topicID {
		t.Fatalf("вызов репозитория = %+v", repo)
	}
}

func TestListTopicKimNumbersEmpty(t *testing.T) {
	service := NewService(newTaskTopicRepo(), nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	items, err := service.ListTopicKimNumbers(context.Background(), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()))
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("ожидался пустой список, получено %+v", items)
	}
}

func TestGetTaskTopicDataCollectsTaskAndCandidates(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	candidateID := uuid.Must(uuid.NewV7())
	repo := newTaskTopicRepo()
	repo.exam = &Exam{ID: examID, Code: "oge_math", Title: "ОГЭ математика", Subject: "math"}
	repo.year = &ExamYear{ID: yearID, ExamID: examID, Year: 2026}
	repo.kim = &KimNumber{ID: kimID, ExamYearID: yearID, Number: 3, Part: 1, AnswerType: AnswerTypeShort}
	repo.task = &Task{
		ID: taskID, ExamYearID: yearID, KimNumberID: kimID, TopicID: &topicID,
		Difficulty: DifficultyMedium, StatementMD: "Найдите значение", AnswerSpec: json.RawMessage(`{"kind":"number"}`),
		AnswerDisplay: "4", ReferenceSolutionMD: "эталон", Source: "seed", Status: StatusPublished,
	}
	repo.options = []TaskOption{{ID: uuid.Must(uuid.NewV7()), TaskID: taskID, Position: 1, ContentMD: "вариант"}}
	repo.candidates = []TaskTopicCandidate{{
		ID: candidateID, Code: "1.2.3", Title: "Дроби", NodeType: NodeSubtopic,
		ParentContext: "1 Числа / 1.2 Обыкновенные дроби",
	}}
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	data, err := service.GetTaskTopicData(context.Background(), taskID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if data.Task.StatementMD != "Найдите значение" || len(data.Task.Options) != 1 ||
		data.Task.Options[0].ContentMD != "вариант" {
		t.Fatalf("задание = %+v", data.Task)
	}
	if data.Exam.Subject != "math" || data.ExamYear.Year != 2026 || data.KimNumber.AnswerType != AnswerTypeShort {
		t.Fatalf("контекст = %+v %+v %+v", data.Exam, data.ExamYear, data.KimNumber)
	}
	if len(data.Candidates) != 1 || data.Candidates[0].Code != "1.2.3" ||
		data.Candidates[0].ParentContext != "1 Числа / 1.2 Обыкновенные дроби" {
		t.Fatalf("кандидаты = %+v", data.Candidates)
	}
}

func TestGetTaskTopicDataEmptyCatalog(t *testing.T) {
	repo := newTaskTopicRepo()
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())
	repo.exam = &Exam{ID: examID, Subject: "math"}
	repo.year = &ExamYear{ID: yearID, ExamID: examID, Year: 2026}
	repo.kim = &KimNumber{ID: kimID, ExamYearID: yearID, Number: 1, AnswerType: AnswerTypeShort}
	repo.task = &Task{ID: taskID, ExamYearID: yearID, KimNumberID: kimID, AnswerSpec: json.RawMessage(`{"kind":"number"}`)}
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	data, err := service.GetTaskTopicData(context.Background(), taskID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if data.Candidates == nil || len(data.Candidates) != 0 {
		t.Fatalf("каталог = %#v, ожидался пустой не nil", data.Candidates)
	}
}

func TestSetTaskTopicDraftAndPublished(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())
	oldTopicID := uuid.Must(uuid.NewV7())
	newTopicID := uuid.Must(uuid.NewV7())

	build := func(status Status, version int) *taskTopicRepo {
		repo := newTaskTopicRepo()
		repo.exam = &Exam{ID: examID, Subject: "math"}
		repo.year = &ExamYear{ID: yearID, ExamID: examID, Year: 2026}
		repo.kim = &KimNumber{ID: kimID, ExamYearID: yearID, Number: 1, AnswerType: AnswerTypeShort}
		repo.topics[newTopicID] = &Topic{ID: newTopicID, ExamID: examID, Code: "1.2.3", Title: "Дроби", NodeType: NodeSubtopic}
		repo.task = &Task{
			ID: taskID, ExamYearID: yearID, KimNumberID: kimID, TopicID: &oldTopicID,
			StatementMD: "Старое условие", AnswerSpec: json.RawMessage(`{"kind":"number"}`),
			Difficulty: DifficultyEasy, Source: "seed", Status: status, Version: version,
		}
		repo.addKimLink(kimID, newTopicID)

		return repo
	}

	t.Run("черновик не увеличивает версию", func(t *testing.T) {
		repo := build(StatusDraft, 1)
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		task, err := service.SetTaskTopic(context.Background(), taskID, newTopicID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if repo.updateCalls != 1 || repo.updatedTopic != newTopicID || repo.updatedVer != 1 || len(repo.versions) != 0 {
			t.Fatalf("черновик сохранён неверно: calls=%d topic=%s version=%d versions=%d", repo.updateCalls, repo.updatedTopic, repo.updatedVer, len(repo.versions))
		}
		if task.TopicID == nil || *task.TopicID != newTopicID || !task.TopicIsSubtopic || !task.HasKimSubtopics || task.Version != 1 {
			t.Fatalf("ответ = %+v", task)
		}
	})

	t.Run("опубликованное задание сохраняет версию", func(t *testing.T) {
		repo := build(StatusPublished, 3)
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		task, err := service.SetTaskTopic(context.Background(), taskID, newTopicID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(repo.versions) != 1 {
			t.Fatalf("сохранённых версий = %d, ожидалась 1", len(repo.versions))
		}
		saved := repo.versions[0]
		if saved.Version != 3 || saved.TopicID == nil || *saved.TopicID != oldTopicID {
			t.Fatalf("предыдущая версия = %+v", saved)
		}
		if repo.updatedVer != 4 || task.Version != 4 || task.StatementMD != "Старое условие" {
			t.Fatalf("обновление = %+v", task)
		}
	})
}

func TestSetTaskTopicRejectsInvalidTopic(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	otherExamID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	missingTopicID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name        string
		topic       *Topic
		withKimLink bool
	}{
		{name: "раздел", topic: &Topic{ID: topicID, ExamID: examID, NodeType: NodeSection}, withKimLink: true},
		{name: "крупная тема", topic: &Topic{ID: topicID, ExamID: examID, NodeType: NodeTopic}, withKimLink: true},
		{name: "другой трек", topic: &Topic{ID: topicID, ExamID: otherExamID, NodeType: NodeSubtopic}, withKimLink: true},
		{name: "нет связи с КИМ", topic: &Topic{ID: topicID, ExamID: examID, NodeType: NodeSubtopic}, withKimLink: false},
		{name: "тема не найдена", topic: nil, withKimLink: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newTaskTopicRepo()
			repo.exam = &Exam{ID: examID}
			repo.year = &ExamYear{ID: yearID, ExamID: examID, Year: 2026}
			repo.kim = &KimNumber{ID: kimID, ExamYearID: yearID}
			repo.task = &Task{ID: taskID, ExamYearID: yearID, KimNumberID: kimID, Status: StatusDraft, Version: 1}
			target := missingTopicID
			if tt.topic != nil {
				repo.topics[tt.topic.ID] = tt.topic
				target = tt.topic.ID
			}
			if tt.withKimLink {
				repo.addKimLink(kimID, target)
			}
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

			_, err := service.SetTaskTopic(context.Background(), taskID, target)
			var validationErr *ValidationError
			if !errors.As(err, &validationErr) || validationErr.Field != "topic_id" {
				t.Fatalf("ошибка = %v, ожидалась ошибка валидации topic_id", err)
			}
			if repo.updateCalls != 0 || len(repo.versions) != 0 {
				t.Fatalf("при отказе данные изменены: calls=%d versions=%d", repo.updateCalls, len(repo.versions))
			}
		})
	}
}

func TestSetTaskTopicMissingTask(t *testing.T) {
	service := NewService(newTaskTopicRepo(), nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	_, err := service.SetTaskTopic(context.Background(), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()))
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("ошибка = %v, ожидалась ErrNotFound", err)
	}
}

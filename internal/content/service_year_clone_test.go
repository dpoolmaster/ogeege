package content

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type cloneTestRepo struct {
	Repository
	years       map[uuid.UUID]*ExamYear
	kims        []KimNumber
	rubrics     []Rubric
	scales      map[uuid.UUID][]ScoreScale
	tasks       []Task
	options     map[uuid.UUID][]TaskOption
	attachments map[uuid.UUID][]TaskAttachment

	createdTasks       []*Task
	createdRubrics     []*Rubric
	createdAttachments []*TaskAttachment
	replacedOptions    map[uuid.UUID][]TaskOption
	replacedScales     map[uuid.UUID][]ScoreScale
}

func newCloneTestRepo() *cloneTestRepo {
	return &cloneTestRepo{
		years:           map[uuid.UUID]*ExamYear{},
		scales:          map[uuid.UUID][]ScoreScale{},
		options:         map[uuid.UUID][]TaskOption{},
		attachments:     map[uuid.UUID][]TaskAttachment{},
		replacedOptions: map[uuid.UUID][]TaskOption{},
		replacedScales:  map[uuid.UUID][]ScoreScale{},
	}
}

func (r *cloneTestRepo) GetExamYear(_ context.Context, _ db.Querier, id uuid.UUID) (*ExamYear, error) {
	year, ok := r.years[id]
	if !ok {
		return nil, ErrNotFound
	}

	return year, nil
}

func (r *cloneTestRepo) ListKimNumbers(_ context.Context, _ db.Querier, filter KimNumberFilter) ([]KimNumber, error) {
	var result []KimNumber
	for _, kim := range r.kims {
		if filter.ExamYearID != nil && kim.ExamYearID != *filter.ExamYearID {
			continue
		}
		result = append(result, kim)
	}

	return result, nil
}

func (r *cloneTestRepo) GetKimNumber(_ context.Context, _ db.Querier, id uuid.UUID) (*KimNumber, error) {
	for i := range r.kims {
		if r.kims[i].ID == id {
			return &r.kims[i], nil
		}
	}

	return nil, ErrNotFound
}

func (r *cloneTestRepo) ListRubrics(_ context.Context, _ db.Querier, filter RubricFilter) ([]Rubric, error) {
	var result []Rubric
	for _, rubric := range r.rubrics {
		if filter.ExamYearID != nil && rubric.ExamYearID != *filter.ExamYearID {
			continue
		}
		if filter.KimNumberID != nil && rubric.KimNumberID != *filter.KimNumberID {
			continue
		}
		result = append(result, rubric)
	}

	return result, nil
}

func (r *cloneTestRepo) ListScoreScales(_ context.Context, _ db.Querier, examYearID uuid.UUID) ([]ScoreScale, error) {
	return r.scales[examYearID], nil
}

func (r *cloneTestRepo) ReplaceScoreScales(_ context.Context, _ db.Querier, examYearID uuid.UUID, entries []ScoreScale) error {
	r.replacedScales[examYearID] = entries
	r.scales[examYearID] = entries

	return nil
}

func (r *cloneTestRepo) ListTasks(_ context.Context, _ db.Querier, filter TaskFilter) ([]Task, error) {
	var result []Task
	for _, task := range r.tasks {
		if filter.ExamYearID != nil && task.ExamYearID != *filter.ExamYearID {
			continue
		}
		result = append(result, task)
	}

	return result, nil
}

func (r *cloneTestRepo) GetTaskByHashInYear(_ context.Context, _ db.Querier, examYearID uuid.UUID, hash []byte) (*Task, error) {
	for _, task := range r.tasks {
		if task.ExamYearID == examYearID && string(task.ContentHash) == string(hash) {
			return &task, nil
		}
	}

	return nil, ErrNotFound
}

func (r *cloneTestRepo) ListTaskOptions(_ context.Context, _ db.Querier, taskID uuid.UUID) ([]TaskOption, error) {
	return r.options[taskID], nil
}

func (r *cloneTestRepo) ListTaskAttachments(_ context.Context, _ db.Querier, taskID uuid.UUID) ([]TaskAttachment, error) {
	return r.attachments[taskID], nil
}

func (r *cloneTestRepo) CreateTask(_ context.Context, _ db.Querier, task *Task) error {
	r.createdTasks = append(r.createdTasks, task)
	r.tasks = append(r.tasks, *task)

	return nil
}

func (r *cloneTestRepo) ReplaceTaskOptions(_ context.Context, _ db.Querier, taskID uuid.UUID, options []TaskOption) error {
	r.replacedOptions[taskID] = options

	return nil
}

func (r *cloneTestRepo) CreateTaskAttachment(_ context.Context, _ db.Querier, attachment *TaskAttachment) error {
	r.createdAttachments = append(r.createdAttachments, attachment)

	return nil
}

func (r *cloneTestRepo) CreateRubric(_ context.Context, _ db.Querier, rubric *Rubric) error {
	r.createdRubrics = append(r.createdRubrics, rubric)

	return nil
}

func TestCloneExamYearSkipsIncompatibleAnswerType(t *testing.T) {
	now := time.Date(2027, time.September, 1, 10, 0, 0, 0, time.UTC)
	repo := newCloneTestRepo()
	examID := uuid.Must(uuid.NewV7())
	sourceID := uuid.Must(uuid.NewV7())
	targetID := uuid.Must(uuid.NewV7())
	repo.years[sourceID] = &ExamYear{ID: sourceID, ExamID: examID, Year: 2026}
	repo.years[targetID] = &ExamYear{ID: targetID, ExamID: examID, Year: 2027}

	sourceExtended := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: sourceID, Number: 1, AnswerType: AnswerTypeExtended, MaxPrimaryScore: 2}
	targetShort := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: targetID, Number: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1}
	sourceShort := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: sourceID, Number: 2, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1}
	targetShortTwo := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: targetID, Number: 2, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1}
	repo.kims = []KimNumber{sourceExtended, sourceShort, targetShort, targetShortTwo}

	repo.tasks = []Task{
		{
			ID: uuid.Must(uuid.NewV7()), ExamYearID: sourceID, KimNumberID: sourceExtended.ID, Difficulty: DifficultyMedium,
			StatementMD: "Развёрнутое", AnswerSpec: json.RawMessage(`{"kind":"extended"}`), Source: "fipi",
			Status: StatusPublished, IsPublic: true, ContentHash: ContentHash("Развёрнутое"), Version: 1,
		},
		{
			ID: uuid.Must(uuid.NewV7()), ExamYearID: sourceID, KimNumberID: sourceShort.ID, Difficulty: DifficultyEasy,
			StatementMD: "Короткое", AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["1"]}`), Source: "fipi",
			Status: StatusPublished, IsPublic: true, ContentHash: ContentHash("Короткое"), Version: 1,
		},
	}

	service := newCloneTestService(repo, now)
	report, err := service.CloneExamYear(context.Background(), sourceID, targetID, nil)
	if err != nil {
		t.Fatalf("перенести год: %v", err)
	}
	if report.TasksCopied != 1 || report.TasksSkipped != 1 {
		t.Fatalf("задания: скопировано %d, пропущено %d", report.TasksCopied, report.TasksSkipped)
	}
	if len(report.Warnings) != 1 || !strings.Contains(report.Warnings[0], "номер КИМ 1") {
		t.Fatalf("отчёт о пропуске = %+v", report.Warnings)
	}
	if len(repo.createdTasks) != 1 || repo.createdTasks[0].KimNumberID != targetShortTwo.ID {
		t.Fatalf("скопированные задания = %+v", repo.createdTasks)
	}
}

func newCloneTestService(repo *cloneTestRepo, now time.Time) *Service {
	return NewService(repo, nil, fakeTx{}, importFixedClock{now: now}, nil, discardLogger())
}

func TestCloneExamYearCopiesStructure(t *testing.T) {
	now := time.Date(2027, time.September, 1, 10, 0, 0, 0, time.UTC)
	repo := newCloneTestRepo()
	examID := uuid.Must(uuid.NewV7())
	sourceID := uuid.Must(uuid.NewV7())
	targetID := uuid.Must(uuid.NewV7())
	repo.years[sourceID] = &ExamYear{ID: sourceID, ExamID: examID, Year: 2026}
	repo.years[targetID] = &ExamYear{ID: targetID, ExamID: examID, Year: 2027}

	sourceKim := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: sourceID, Number: 1}
	targetKim := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: targetID, Number: 1}
	repo.kims = []KimNumber{sourceKim, targetKim}

	oldOptionA := uuid.Must(uuid.NewV7())
	oldOptionB := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())
	statement := "Выберите верный вариант"
	spec, err := json.Marshal(map[string]any{"kind": "choice", "option_ids": []string{oldOptionA.String()}})
	if err != nil {
		t.Fatalf("собрать answer_spec: %v", err)
	}
	repo.tasks = []Task{
		{
			ID: taskID, ExamYearID: sourceID, KimNumberID: sourceKim.ID, Difficulty: DifficultyEasy,
			StatementMD: statement, AnswerSpec: spec, AnswerDisplay: "1", Source: "fipi",
			Status: StatusPublished, IsPublic: true, ContentHash: ContentHash(statement), Version: 1,
		},
		{
			ID: uuid.Must(uuid.NewV7()), ExamYearID: sourceID, KimNumberID: sourceKim.ID, Difficulty: DifficultyEasy,
			StatementMD: "Архив", AnswerSpec: spec, Source: "fipi", Status: StatusArchived,
			ContentHash: ContentHash("Архив"), Version: 1,
		},
	}
	repo.options[taskID] = []TaskOption{
		{ID: oldOptionA, TaskID: taskID, Position: 1, ContentMD: "4", IsCorrect: true},
		{ID: oldOptionB, TaskID: taskID, Position: 2, ContentMD: "5", IsCorrect: false},
	}
	repo.attachments[taskID] = []TaskAttachment{{ID: uuid.Must(uuid.NewV7()), TaskID: taskID, Kind: "image", StorageKey: "key-1"}}
	repo.rubrics = []Rubric{{
		ID: uuid.Must(uuid.NewV7()), KimNumberID: sourceKim.ID, ExamYearID: sourceID,
		Version: 1, Criteria: RubricCriteria{{Code: "К1", Description: "Критерий", MaxPoints: 2}}, Status: StatusPublished,
	}}
	repo.scales[sourceID] = []ScoreScale{{ID: uuid.Must(uuid.NewV7()), ExamYearID: sourceID, PrimaryScore: 1, TestScore: 5}}

	service := newCloneTestService(repo, now)
	report, err := service.CloneExamYear(context.Background(), sourceID, targetID, nil)
	if err != nil {
		t.Fatalf("перенести год: %v", err)
	}
	if report.TasksCopied != 1 || report.TasksSkipped != 1 {
		t.Fatalf("задания: скопировано %d, пропущено %d", report.TasksCopied, report.TasksSkipped)
	}
	if report.RubricsCopied != 1 || report.ScoreScalesCopied != 1 || report.AttachmentsCopied != 1 {
		t.Fatalf("отчёт = %+v", report)
	}
	if len(repo.createdTasks) != 1 {
		t.Fatalf("создано заданий = %d", len(repo.createdTasks))
	}
	cloned := repo.createdTasks[0]
	if cloned.ExamYearID != targetID || cloned.KimNumberID != targetKim.ID {
		t.Fatalf("привязка задания = %s/%s", cloned.ExamYearID, cloned.KimNumberID)
	}
	if cloned.Status != StatusDraft || cloned.IsPublic {
		t.Fatalf("задание должно быть черновиком, получено %s public=%v", cloned.Status, cloned.IsPublic)
	}
	options := repo.replacedOptions[cloned.ID]
	if len(options) != 2 {
		t.Fatalf("вариантов = %d, ожидалось 2", len(options))
	}
	if options[0].ID == oldOptionA {
		t.Fatal("идентификаторы вариантов должны быть новыми")
	}
	var payload struct {
		OptionIDs []string `json:"option_ids"`
	}
	if err := json.Unmarshal(cloned.AnswerSpec, &payload); err != nil {
		t.Fatalf("разобрать answer_spec: %v", err)
	}
	if len(payload.OptionIDs) != 1 || payload.OptionIDs[0] != options[0].ID.String() {
		t.Fatalf("option_ids = %v, ожидался %s", payload.OptionIDs, options[0].ID)
	}
	if len(repo.createdAttachments) != 1 || repo.createdAttachments[0].StorageKey != "key-1" {
		t.Fatalf("изображения = %+v", repo.createdAttachments)
	}
}

func TestCloneExamYearReportsMissingKimNumbers(t *testing.T) {
	now := time.Date(2027, time.September, 1, 10, 0, 0, 0, time.UTC)
	repo := newCloneTestRepo()
	examID := uuid.Must(uuid.NewV7())
	sourceID := uuid.Must(uuid.NewV7())
	targetID := uuid.Must(uuid.NewV7())
	repo.years[sourceID] = &ExamYear{ID: sourceID, ExamID: examID, Year: 2026}
	repo.years[targetID] = &ExamYear{ID: targetID, ExamID: examID, Year: 2027}

	sourceKim := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: sourceID, Number: 7}
	repo.kims = []KimNumber{sourceKim}
	statement := "Задание седьмого номера"
	repo.tasks = []Task{{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: sourceID, KimNumberID: sourceKim.ID, Difficulty: DifficultyEasy,
		StatementMD: statement, AnswerSpec: json.RawMessage(`{"kind":"short","answer":"1"}`),
		Source: "fipi", Status: StatusPublished, ContentHash: ContentHash(statement), Version: 1,
	}}

	service := newCloneTestService(repo, now)
	report, err := service.CloneExamYear(context.Background(), sourceID, targetID, nil)
	if err != nil {
		t.Fatalf("перенести год: %v", err)
	}
	if len(report.MissingNumbers) != 1 || report.MissingNumbers[0] != 7 {
		t.Fatalf("пропущенные номера = %v", report.MissingNumbers)
	}
	if report.TasksCopied != 0 || report.TasksSkipped != 1 {
		t.Fatalf("задания: скопировано %d, пропущено %d", report.TasksCopied, report.TasksSkipped)
	}
}

func TestCloneExamYearKeepsFilledRubricsAndScales(t *testing.T) {
	now := time.Date(2027, time.September, 1, 10, 0, 0, 0, time.UTC)
	repo := newCloneTestRepo()
	examID := uuid.Must(uuid.NewV7())
	sourceID := uuid.Must(uuid.NewV7())
	targetID := uuid.Must(uuid.NewV7())
	repo.years[sourceID] = &ExamYear{ID: sourceID, ExamID: examID, Year: 2026}
	repo.years[targetID] = &ExamYear{ID: targetID, ExamID: examID, Year: 2027}

	sourceKim := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: sourceID, Number: 1}
	targetKim := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: targetID, Number: 1}
	repo.kims = []KimNumber{sourceKim, targetKim}
	repo.rubrics = []Rubric{
		{ID: uuid.Must(uuid.NewV7()), KimNumberID: sourceKim.ID, ExamYearID: sourceID, Version: 1, Status: StatusPublished},
		{ID: uuid.Must(uuid.NewV7()), KimNumberID: targetKim.ID, ExamYearID: targetID, Version: 1, Status: StatusPublished},
	}
	repo.scales[sourceID] = []ScoreScale{{ID: uuid.Must(uuid.NewV7()), PrimaryScore: 1, TestScore: 5}}
	repo.scales[targetID] = []ScoreScale{{ID: uuid.Must(uuid.NewV7()), PrimaryScore: 1, TestScore: 7}}

	service := newCloneTestService(repo, now)
	report, err := service.CloneExamYear(context.Background(), sourceID, targetID, nil)
	if err != nil {
		t.Fatalf("перенести год: %v", err)
	}
	if report.RubricsCopied != 0 || report.ScoreScalesCopied != 0 {
		t.Fatalf("заполненные данные не должны перезаписываться: %+v", report)
	}
	if len(report.Warnings) != 2 {
		t.Fatalf("предупреждения = %v", report.Warnings)
	}
}

func TestCloneExamYearRejectsDifferentExams(t *testing.T) {
	repo := newCloneTestRepo()
	sourceID := uuid.Must(uuid.NewV7())
	targetID := uuid.Must(uuid.NewV7())
	repo.years[sourceID] = &ExamYear{ID: sourceID, ExamID: uuid.Must(uuid.NewV7()), Year: 2026}
	repo.years[targetID] = &ExamYear{ID: targetID, ExamID: uuid.Must(uuid.NewV7()), Year: 2027}

	service := newCloneTestService(repo, time.Date(2027, time.September, 1, 10, 0, 0, 0, time.UTC))
	_, err := service.CloneExamYear(context.Background(), sourceID, targetID, nil)
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Field != "target_exam_year_id" {
		t.Fatalf("ожидалась ошибка трека, получено %v", err)
	}
}

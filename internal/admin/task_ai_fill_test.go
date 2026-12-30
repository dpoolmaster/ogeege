package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/httpserver"
)

type taskAIFillApplyCall struct {
	TaskID            uuid.UUID
	ExpectedUpdatedAt time.Time
	Patch             content.TaskAIFillStepPatch
	Actor             *content.TaskChangeActor
}

type taskAIFillErrorCall struct {
	TaskID  uuid.UUID
	Step    string
	Message string
}

type taskAIFillContentFake struct {
	ContentAdmin

	mu              sync.Mutex
	tasks           map[uuid.UUID]*content.Task
	candidates      []content.Task
	stats           content.TaskAIFillStats
	applyCalls      []taskAIFillApplyCall
	errorCalls      []taskAIFillErrorCall
	completeCalls   []uuid.UUID
	conflictTaskIDs map[uuid.UUID]bool
	lastFilter      content.TaskFilter
	lastLimit       int

	formData       *content.TaskTopicFormData
	branches       []content.TopicFopBranch
	kimDescription string
	topicFormCalls int
}

func newTaskAIFillContentFake() *taskAIFillContentFake {
	return &taskAIFillContentFake{
		tasks:           make(map[uuid.UUID]*content.Task),
		conflictTaskIDs: make(map[uuid.UUID]bool),
	}
}

func (f *taskAIFillContentFake) addTaskLocked(task *content.Task) {
	copied := *task
	copied.Options = append([]content.TaskOption(nil), task.Options...)
	f.tasks[task.ID] = &copied
}

func (f *taskAIFillContentFake) addTask(task *content.Task) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addTaskLocked(task)
}

func (f *taskAIFillContentFake) setCandidates(tasks ...*content.Task) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, task := range tasks {
		f.addTaskLocked(task)
	}
	f.candidates = make([]content.Task, 0, len(tasks))
	for _, task := range tasks {
		f.candidates = append(f.candidates, *f.tasks[task.ID])
	}
	f.stats = content.TaskAIFillStats{All: len(tasks)}
}

func (f *taskAIFillContentFake) GetTask(_ context.Context, id uuid.UUID) (*content.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.tasks[id]
	if !ok {
		return nil, content.ErrNotFound
	}
	copied := *task
	copied.Options = append([]content.TaskOption(nil), task.Options...)
	return &copied, nil
}

func (f *taskAIFillContentFake) TaskAIFillStats(_ context.Context, filter content.TaskFilter) (content.TaskAIFillStats, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastFilter = filter
	return f.stats, nil
}

func (f *taskAIFillContentFake) ListTaskAIFillCandidates(_ context.Context, filter content.TaskFilter, limit int) ([]content.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastFilter = filter
	f.lastLimit = limit
	result := make([]content.Task, 0, len(f.candidates))
	for _, task := range f.candidates {
		if len(result) >= limit {
			break
		}
		result = append(result, task)
	}
	return result, nil
}

func cloneTaskAIFillPatch(patch content.TaskAIFillStepPatch) content.TaskAIFillStepPatch {
	result := content.TaskAIFillStepPatch{}
	if patch.TopicID != nil {
		id := *patch.TopicID
		result.TopicID = &id
	}
	if patch.KimNumberID != nil {
		id := *patch.KimNumberID
		result.KimNumberID = &id
	}
	if patch.ReferenceSolutionMD != nil {
		value := *patch.ReferenceSolutionMD
		result.ReferenceSolutionMD = &value
	}
	if patch.AnswerDisplay != nil {
		value := *patch.AnswerDisplay
		result.AnswerDisplay = &value
	}
	return result
}

func (f *taskAIFillContentFake) ApplyTaskAIFillStep(
	_ context.Context, taskID uuid.UUID, expectedUpdatedAt time.Time,
	patch content.TaskAIFillStepPatch, actor *content.TaskChangeActor,
) (*content.TaskAIFillStepResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var copiedActor *content.TaskChangeActor
	if actor != nil {
		copied := *actor
		copiedActor = &copied
	}
	f.applyCalls = append(f.applyCalls, taskAIFillApplyCall{
		TaskID: taskID, ExpectedUpdatedAt: expectedUpdatedAt,
		Patch: cloneTaskAIFillPatch(patch), Actor: copiedActor,
	})
	if f.conflictTaskIDs[taskID] {
		return nil, fmt.Errorf("задание изменено: %w", content.ErrConflict)
	}
	task, ok := f.tasks[taskID]
	if !ok {
		return nil, content.ErrNotFound
	}
	if task.Status != content.StatusDraft {
		return nil, fmt.Errorf("не черновик: %w", content.ErrConflict)
	}
	if !task.UpdatedAt.Equal(expectedUpdatedAt) {
		return nil, fmt.Errorf("задание изменено: %w", content.ErrConflict)
	}
	changed := make([]content.TaskChangeField, 0)
	if patch.TopicID != nil {
		id := *patch.TopicID
		task.TopicID = &id
		task.TopicIsSubtopic = true
		task.HasKimSubtopics = true
		changed = append(changed, content.TaskChangeField{Field: "topic_id"})
	}
	if patch.KimNumberID != nil {
		old := task.KimNumberID
		task.KimNumberID = *patch.KimNumberID
		if old != task.KimNumberID {
			now := task.UpdatedAt.Add(time.Minute)
			task.KimChangedAt = &now
			previous := 1
			task.PreviousKimNumber = &previous
		}
		changed = append(changed, content.TaskChangeField{Field: "kim_number_id"})
	}
	if patch.ReferenceSolutionMD != nil {
		task.ReferenceSolutionMD = *patch.ReferenceSolutionMD
		changed = append(changed, content.TaskChangeField{Field: "reference_solution_md"})
	}
	if patch.AnswerDisplay != nil {
		task.AnswerDisplay = *patch.AnswerDisplay
		changed = append(changed, content.TaskChangeField{Field: "answer_display"})
	}
	task.UpdatedAt = task.UpdatedAt.Add(time.Minute)
	copied := *task
	return &content.TaskAIFillStepResult{Task: copied, ChangedFields: changed}, nil
}

func (f *taskAIFillContentFake) CompleteTaskAIFill(_ context.Context, taskID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.completeCalls = append(f.completeCalls, taskID)
	task, ok := f.tasks[taskID]
	if !ok {
		return content.ErrNotFound
	}
	task.AIFillErrorStep = ""
	task.AIFillErrorMessage = ""
	task.AIFillFailedAt = nil
	return nil
}

func (f *taskAIFillContentFake) MarkTaskAIFillError(_ context.Context, taskID uuid.UUID, step, message string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errorCalls = append(f.errorCalls, taskAIFillErrorCall{TaskID: taskID, Step: step, Message: message})
	task, ok := f.tasks[taskID]
	if !ok {
		return content.ErrNotFound
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	task.AIFillErrorStep = step
	task.AIFillErrorMessage = message
	task.AIFillFailedAt = &now
	return nil
}

func (f *taskAIFillContentFake) MarkTaskAIFillKimChange(_ context.Context, taskID uuid.UUID, previousKimNumber int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.tasks[taskID]
	if !ok {
		return content.ErrNotFound
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	task.KimChangedAt = &now
	previous := previousKimNumber
	task.PreviousKimNumber = &previous
	return nil
}

func (f *taskAIFillContentFake) BuildTaskSolutionContext(_ context.Context, in content.TaskSolutionInput) (*content.TaskSolutionContext, error) {
	options := make([]string, 0, len(in.Options))
	for _, option := range in.Options {
		options = append(options, option.ContentMD)
	}
	return &content.TaskSolutionContext{
		ExamSubject: "math", AnswerType: "short", AnswerKind: "number",
		TrackTitle: "ОГЭ математика", SubjectTitle: "Математика", ExamYear: "2025/2026",
		Grade: "9", TopicPath: "Алгебра", KimNumber: 1, KimTitle: "Задание 1",
		KimPart: 1, KimAnswerType: "краткий ответ", Difficulty: "лёгкое",
		StatementMD: in.StatementMD, Options: options, AnswerDisplay: in.AnswerDisplay,
		AnswerRules: "Тип проверки: числовой ответ.",
	}, nil
}

func (f *taskAIFillContentFake) GetTaskTopicFormData(_ context.Context, examYearID uuid.UUID, _ content.AnswerType) (*content.TaskTopicFormData, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.topicFormCalls++
	if f.formData == nil {
		return nil, content.ErrNotFound
	}
	copied := *f.formData
	if copied.ExamYear.ID != examYearID {
		return nil, content.ErrNotFound
	}
	return &copied, nil
}

func (f *taskAIFillContentFake) GetKimNumber(_ context.Context, id uuid.UUID) (*content.KimNumber, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.formData == nil {
		return nil, content.ErrNotFound
	}
	return &content.KimNumber{
		ID: id, ExamYearID: f.formData.ExamYear.ID, Number: 1,
		AnswerType: content.AnswerTypeShort, Description: f.kimDescription,
	}, nil
}

func (f *taskAIFillContentFake) ListTopicFopBranches(context.Context, uuid.UUID, uuid.UUID) ([]content.TopicFopBranch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]content.TopicFopBranch(nil), f.branches...), nil
}

func (f *taskAIFillContentFake) IsTopicLinkedToKim(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return true, nil
}

func (f *taskAIFillContentFake) configureTopicSuggestion(task *content.Task, topicID, kimID uuid.UUID, kimNumber int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	examID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	branchID := uuid.Must(uuid.NewV7())
	f.formData = &content.TaskTopicFormData{
		Exam:     content.Exam{ID: examID, Code: "oge_math", Title: "ОГЭ математика", Subject: "math"},
		ExamYear: content.ExamYear{ID: task.ExamYearID, ExamID: examID, Year: 2026},
		Topics: []content.Topic{
			{ID: sectionID, ExamID: examID, Code: "1", Title: "Числа", NodeType: content.NodeSection},
			{ID: branchID, ExamID: examID, ParentID: &sectionID, Code: "1.1", Title: "Числа и вычисления", NodeType: content.NodeTopic},
			{ID: topicID, ExamID: examID, ParentID: &branchID, Code: "1.1.1", Title: "Дроби", NodeType: content.NodeSubtopic},
		},
		CompatibleTopicIDs: map[uuid.UUID]struct{}{topicID: {}},
	}
	f.branches = []content.TopicFopBranch{{
		ContentCode: "fop-code",
		KimNumbers: []content.TopicKimNumber{{
			KimNumberID: kimID, Number: kimNumber, AnswerType: content.AnswerTypeShort,
			Description: "Проверяет умение работать с дробями",
		}},
	}}
	f.kimDescription = "Проверяет умение работать с дробями"
}

func taskAIFillTestTask(statement string) *content.Task {
	return &content.Task{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: uuid.Must(uuid.NewV7()),
		KimNumberID: uuid.Must(uuid.NewV7()), Difficulty: content.DifficultyEasy,
		StatementMD: statement, AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["1"]}`),
		Source: "seed", Status: content.StatusDraft, Version: 1,
		UpdatedAt: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC),
	}
}

func taskAIFillSubtopicTask(statement string) *content.Task {
	task := taskAIFillTestTask(statement)
	topicID := uuid.Must(uuid.NewV7())
	task.TopicID = &topicID
	task.TopicIsSubtopic = true
	return task
}

func newTaskAIFillTestService(t *testing.T) (*Service, *taskAIFillContentFake, *fakeAuditRepo, Actor) {
	t.Helper()
	contentAdmin := newTaskAIFillContentFake()
	audit := &fakeAuditRepo{}
	service := newAdminService(contentAdmin, newFakeUsers(), audit)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, IP: "127.0.0.1"}
	return service, contentAdmin, audit, actor
}

func waitTaskAIFillIdle(t *testing.T, service *Service) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		service.taskAIFillMu.Lock()
		run := service.taskAIFillRun
		active := run != nil && run.active
		service.taskAIFillMu.Unlock()
		if !active {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("пакет AI-заполнения не завершился вовремя")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func taskAIFillStatus(t *testing.T, service *Service, actor Actor, afterSeq int64) *TaskAIFillStatusView {
	t.Helper()
	view, err := service.TaskAIFillStatus(context.Background(), actor, afterSeq)
	if err != nil {
		t.Fatalf("статус AI-заполнения: %v", err)
	}
	return view
}

func snapshotTask(t *testing.T, contentAdmin *taskAIFillContentFake, id uuid.UUID) *content.Task {
	t.Helper()
	task, err := contentAdmin.GetTask(context.Background(), id)
	if err != nil {
		t.Fatalf("прочитать задание: %v", err)
	}
	return task
}

func TestTaskAIFillWorkerRunsStepsInOrderAndOverwritesPair(t *testing.T) {
	service, contentAdmin, audit, actor := newTaskAIFillTestService(t)
	task := taskAIFillTestTask("Задача с рисунком")
	task.AnswerDisplay = "старый ответ"
	newKimID := uuid.Must(uuid.NewV7())
	suggestedTopicID := uuid.Must(uuid.NewV7())
	contentAdmin.configureTopicSuggestion(task, suggestedTopicID, newKimID, 2)
	contentAdmin.mu.Lock()
	contentAdmin.branches[0].KimNumbers = append(contentAdmin.branches[0].KimNumbers, content.TopicKimNumber{
		KimNumberID: uuid.Must(uuid.NewV7()), Number: 3, AnswerType: content.AnswerTypeShort,
		Description: "Другое описание",
	})
	contentAdmin.mu.Unlock()
	contentAdmin.setCandidates(task)

	topicAI := &taskTopicAI{
		branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "topic-model"},
		subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.1.1", Model: "topic-model"},
		kimResult:      &ai.DetermineTaskKimResult{FopCode: "fop-code", KimNumber: 2, Model: "kim-model"},
	}
	service.SetTaskTopicDeterminer(topicAI)
	generator := &taskSolutionAIFake{results: []*ai.GenerateTaskSolutionResult{{
		Answer: "42", Content: "Решение\n" + illustrationMarker("geometry", "Чертёж", "Описание"), Model: "solution-model",
	}}}
	service.SetTaskSolutionGenerator(generator)
	drawingID := uuid.Must(uuid.NewV7())
	drawingURL := "/drawings/" + drawingID.String() + ".svg"
	service.SetIllustrationGenerator(&illustrationGeneratorFake{
		result: &IllustrationResult{DrawingID: drawingID, URL: drawingURL, Caption: "Чертёж"},
	})
	library := newIllustrationLibraryFake()
	library.drawings[drawingID] = &IllustrationResult{DrawingID: drawingID, URL: drawingURL, Caption: "Чертёж"}
	service.SetDrawingLibrary(library)

	started, err := service.StartTaskAIFill(context.Background(), actor, content.TaskFilter{Query: "рисунок"}, 1)
	if err != nil {
		t.Fatalf("запуск AI-заполнения: %v", err)
	}
	if started.Run == nil || started.Run.Status != TaskAIFillRunning || started.Run.Limit != 1 {
		t.Fatalf("начальный статус = %+v", started)
	}
	waitTaskAIFillIdle(t, service)
	final := taskAIFillStatus(t, service, actor, 0)
	if final.Run.Status != TaskAIFillCompleted || final.Run.Counts.Total != 1 ||
		final.Run.Counts.Processed != 1 || final.Run.Counts.Succeeded != 1 || final.Run.Counts.Failed != 0 {
		t.Fatalf("итоговый статус = %+v", final.Run)
	}

	contentAdmin.mu.Lock()
	applyCalls := append([]taskAIFillApplyCall(nil), contentAdmin.applyCalls...)
	errorCalls := append([]taskAIFillErrorCall(nil), contentAdmin.errorCalls...)
	completeCalls := append([]uuid.UUID(nil), contentAdmin.completeCalls...)
	contentAdmin.mu.Unlock()
	if len(errorCalls) != 0 || len(completeCalls) != 1 || completeCalls[0] != task.ID {
		t.Fatalf("ошибки = %+v, завершения = %+v", errorCalls, completeCalls)
	}
	if len(applyCalls) != 3 {
		t.Fatalf("шагов применено %d, ожидалось 3", len(applyCalls))
	}
	if applyCalls[0].Patch.TopicID == nil || *applyCalls[0].Patch.TopicID != suggestedTopicID ||
		applyCalls[0].Patch.KimNumberID == nil || *applyCalls[0].Patch.KimNumberID != newKimID ||
		applyCalls[0].Patch.ReferenceSolutionMD != nil || applyCalls[0].Patch.AnswerDisplay != nil {
		t.Fatalf("первый шаг = %+v", applyCalls[0].Patch)
	}
	if applyCalls[0].Actor == nil || applyCalls[0].Actor.ID != actor.ID || applyCalls[0].Actor.Role != string(actor.Role) {
		t.Fatalf("автор шага = %+v", applyCalls[0].Actor)
	}
	if applyCalls[1].Patch.ReferenceSolutionMD == nil || !strings.Contains(*applyCalls[1].Patch.ReferenceSolutionMD, "```illustration") ||
		applyCalls[1].Patch.AnswerDisplay == nil || *applyCalls[1].Patch.AnswerDisplay != "42" ||
		applyCalls[1].Patch.TopicID != nil || applyCalls[1].Patch.KimNumberID != nil {
		t.Fatalf("второй шаг = %+v", applyCalls[1].Patch)
	}
	if applyCalls[2].Patch.ReferenceSolutionMD == nil || strings.Contains(*applyCalls[2].Patch.ReferenceSolutionMD, "```illustration") ||
		!strings.Contains(*applyCalls[2].Patch.ReferenceSolutionMD, "![Чертёж]("+drawingURL+")") ||
		applyCalls[2].Patch.AnswerDisplay != nil {
		t.Fatalf("третий шаг = %+v", applyCalls[2].Patch)
	}
	if !applyCalls[1].ExpectedUpdatedAt.Equal(applyCalls[0].ExpectedUpdatedAt.Add(time.Minute)) ||
		!applyCalls[2].ExpectedUpdatedAt.Equal(applyCalls[1].ExpectedUpdatedAt.Add(time.Minute)) {
		t.Fatalf("expectedUpdatedAt шагов = %+v", applyCalls)
	}

	finalTask := snapshotTask(t, contentAdmin, task.ID)
	if finalTask.TopicID == nil || *finalTask.TopicID != suggestedTopicID || finalTask.KimNumberID != newKimID ||
		finalTask.AnswerDisplay != "42" || finalTask.Version != 1 ||
		finalTask.KimChangedAt == nil || finalTask.PreviousKimNumber == nil || *finalTask.PreviousKimNumber != 1 ||
		strings.Contains(finalTask.ReferenceSolutionMD, "```illustration") {
		t.Fatalf("итоговое задание = %+v", finalTask)
	}

	if len(generator.inputs) != 1 || len(topicAI.branchInputs) != 1 || len(topicAI.subtopicInputs) != 1 {
		t.Fatalf("вызовы AI: решение %d, раздел %d, подтема %d", len(generator.inputs), len(topicAI.branchInputs), len(topicAI.subtopicInputs))
	}
	if topicAI.branchInputs[0].KimDescription != "Проверяет умение работать с дробями" ||
		topicAI.subtopicInputs[0].KimDescription != "Проверяет умение работать с дробями" {
		t.Fatalf("описание КИМ в AI-заполнении = %q / %q",
			topicAI.branchInputs[0].KimDescription, topicAI.subtopicInputs[0].KimDescription)
	}
	if topicAI.kimInput.KimDescriptions[2] != "Проверяет умение работать с дробями" {
		t.Fatalf("описания кандидатов КИМ в AI-заполнении = %+v", topicAI.kimInput.KimDescriptions)
	}

	previousSeq := final.Log[len(final.Log)-2].Seq
	lastSeq := final.Log[len(final.Log)-1].Seq
	if lastSeq != final.LastSeq || lastSeq <= previousSeq {
		t.Fatalf("последовательность лога = %d, %d, last_seq = %d", previousSeq, lastSeq, final.LastSeq)
	}
	tail := taskAIFillStatus(t, service, actor, previousSeq)
	if len(tail.Log) != 1 || tail.Log[0].Seq != lastSeq || tail.LastSeq != lastSeq {
		t.Fatalf("догрузка лога = %+v", tail)
	}
	empty := taskAIFillStatus(t, service, actor, lastSeq)
	if len(empty.Log) != 0 {
		t.Fatalf("догрузка без новых записей вернула %+v", empty.Log)
	}
	if len(final.Log) < 3 || !strings.Contains(final.Log[0].Message, "Запуск") {
		t.Fatalf("лог запуска = %+v", final.Log)
	}
	foundSummary := false
	for _, entry := range final.Log {
		if entry.Kind == "summary" && strings.Contains(entry.Message, "Итог AI-заполнения") {
			foundSummary = true
		}
	}
	if !foundSummary {
		t.Fatalf("в логе нет итога пакета: %+v", final.Log)
	}

	actions := make(map[string]int)
	for _, entry := range audit.entries {
		actions[entry.Action]++
	}
	if actions["start_task_ai_fill"] != 1 || actions["complete_task_ai_fill"] != 1 {
		t.Fatalf("аудит пакета = %+v", actions)
	}
}

func TestTaskAIFillWorkerSkipsTaskWithoutAnswerRulesBeforeAI(t *testing.T) {
	service, contentAdmin, _, actor := newTaskAIFillTestService(t)
	task := taskAIFillTestTask("Задание без правил проверки")
	task.AnswerSpec = json.RawMessage(`{}`)
	contentAdmin.setCandidates(task)
	topicAI := &taskTopicAI{}
	service.SetTaskTopicDeterminer(topicAI)
	generator := &taskSolutionAIFake{}
	service.SetTaskSolutionGenerator(generator)

	if _, err := service.StartTaskAIFill(context.Background(), actor, content.TaskFilter{}, 1); err != nil {
		t.Fatalf("запуск AI-заполнения: %v", err)
	}
	waitTaskAIFillIdle(t, service)
	final := taskAIFillStatus(t, service, actor, 0)
	if final.Run.Status != TaskAIFillCompleted || final.Run.Counts.Skipped != 1 || final.Run.Counts.Succeeded != 0 {
		t.Fatalf("итог = %+v", final.Run)
	}
	if len(generator.inputs) != 0 || len(topicAI.branchInputs) != 0 || len(topicAI.subtopicInputs) != 0 {
		t.Fatalf("AI вызван для задания без правил: solution=%d topic=%d/%d",
			len(generator.inputs), len(topicAI.branchInputs), len(topicAI.subtopicInputs))
	}
	contentAdmin.mu.Lock()
	applyCalls := len(contentAdmin.applyCalls)
	contentAdmin.mu.Unlock()
	if applyCalls != 0 {
		t.Fatalf("шаги применены к заданию без правил: %d", applyCalls)
	}
	foundReason := false
	for _, entry := range final.Log {
		if strings.Contains(entry.Message, "не заданы правила проверки ответа") {
			foundReason = true
		}
	}
	if !foundReason {
		t.Fatalf("в журнале нет причины пропуска: %+v", final.Log)
	}
}

func TestTaskAIFillWorkerGeneratesOnlyIllustrations(t *testing.T) {
	service, contentAdmin, _, actor := newTaskAIFillTestService(t)
	task := taskAIFillSubtopicTask("Только рисунки")
	task.ReferenceSolutionMD = "Готовое решение\n" + illustrationMarker("geometry", "Чертёж", "Описание")
	task.AnswerDisplay = "42"
	contentAdmin.setCandidates(task)
	drawingID := uuid.Must(uuid.NewV7())
	drawingURL := "/drawings/" + drawingID.String() + ".svg"
	service.SetIllustrationGenerator(&illustrationGeneratorFake{
		result: &IllustrationResult{DrawingID: drawingID, URL: drawingURL, Caption: "Чертёж"},
	})
	library := newIllustrationLibraryFake()
	library.drawings[drawingID] = &IllustrationResult{DrawingID: drawingID, URL: drawingURL, Caption: "Чертёж"}
	service.SetDrawingLibrary(library)

	if _, err := service.StartTaskAIFill(context.Background(), actor, content.TaskFilter{}, 1); err != nil {
		t.Fatalf("запуск: %v", err)
	}
	waitTaskAIFillIdle(t, service)
	final := taskAIFillStatus(t, service, actor, 0)
	if final.Run.Status != TaskAIFillCompleted || final.Run.Counts.Succeeded != 1 {
		t.Fatalf("статус = %+v", final.Run)
	}
	contentAdmin.mu.Lock()
	applyCalls := append([]taskAIFillApplyCall(nil), contentAdmin.applyCalls...)
	contentAdmin.mu.Unlock()
	if len(applyCalls) != 1 || applyCalls[0].Patch.ReferenceSolutionMD == nil ||
		applyCalls[0].Patch.AnswerDisplay != nil || applyCalls[0].Patch.TopicID != nil || applyCalls[0].Patch.KimNumberID != nil {
		t.Fatalf("шаги = %+v", applyCalls)
	}
	updated := snapshotTask(t, contentAdmin, task.ID)
	if updated.AnswerDisplay != "42" || strings.Contains(updated.ReferenceSolutionMD, "```illustration") ||
		!strings.Contains(updated.ReferenceSolutionMD, drawingURL) {
		t.Fatalf("задание после рисунков = %+v", updated)
	}
}

func TestTaskAIFillWorkerOverwritesPairWhenAnswerMissing(t *testing.T) {
	service, contentAdmin, _, actor := newTaskAIFillTestService(t)
	task := taskAIFillSubtopicTask("Нет ответа")
	task.ReferenceSolutionMD = "Старое решение"
	task.AnswerDisplay = ""
	contentAdmin.setCandidates(task)
	service.SetTaskSolutionGenerator(&taskSolutionAIFake{results: []*ai.GenerateTaskSolutionResult{{
		Answer: "5", Content: "Новое решение", Model: "solution-model",
	}}})

	if _, err := service.StartTaskAIFill(context.Background(), actor, content.TaskFilter{}, 1); err != nil {
		t.Fatalf("запуск: %v", err)
	}
	waitTaskAIFillIdle(t, service)
	final := taskAIFillStatus(t, service, actor, 0)
	if final.Run.Status != TaskAIFillCompleted || final.Run.Counts.Succeeded != 1 {
		t.Fatalf("статус = %+v", final.Run)
	}
	contentAdmin.mu.Lock()
	applyCalls := append([]taskAIFillApplyCall(nil), contentAdmin.applyCalls...)
	contentAdmin.mu.Unlock()
	if len(applyCalls) != 1 || applyCalls[0].Patch.ReferenceSolutionMD == nil || *applyCalls[0].Patch.ReferenceSolutionMD != "Новое решение" ||
		applyCalls[0].Patch.AnswerDisplay == nil || *applyCalls[0].Patch.AnswerDisplay != "5" {
		t.Fatalf("шаг пары = %+v", applyCalls)
	}
	updated := snapshotTask(t, contentAdmin, task.ID)
	if updated.ReferenceSolutionMD != "Новое решение" || updated.AnswerDisplay != "5" {
		t.Fatalf("пара не перезаписана: %+v", updated)
	}
}

func TestTaskAIFillSystemErrorClassification(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "AI отключён", err: ai.ErrDisabled, want: true},
		{name: "AI не настроен", err: fmt.Errorf("нет модели: %w", ai.ErrNotConfigured), want: true},
		{name: "бюджет исчерпан", err: ai.ErrBudgetExhausted, want: true},
		{name: "нет генераторов", err: errTaskAIFillNotConfigured, want: true},
		{name: "ошибка провайдера", err: errors.New("провайдер недоступен"), want: false},
		{name: "отмена", err: context.Canceled, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isTaskAIFillSystemError(tt.err); got != tt.want {
				t.Fatalf("isTaskAIFillSystemError(%v) = %v, ожидалось %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestTaskAIFillWorkerTaskErrorContinuesAndMarksStep(t *testing.T) {
	service, contentAdmin, audit, actor := newTaskAIFillTestService(t)
	first := taskAIFillSubtopicTask("Первое задание с ошибкой")
	second := taskAIFillSubtopicTask("Второе задание")
	contentAdmin.setCandidates(first, second)
	service.SetTaskSolutionGenerator(&taskSolutionAIFake{
		errs: []error{errors.New("провайдер недоступен"), nil},
		results: []*ai.GenerateTaskSolutionResult{
			nil,
			{Answer: "2", Content: "Решение второго", Model: "solution-model"},
		},
	})

	if _, err := service.StartTaskAIFill(context.Background(), actor, content.TaskFilter{}, 2); err != nil {
		t.Fatalf("запуск: %v", err)
	}
	waitTaskAIFillIdle(t, service)
	final := taskAIFillStatus(t, service, actor, 0)
	if final.Run.Status != TaskAIFillCompleted || final.Run.Counts.Processed != 2 ||
		final.Run.Counts.Succeeded != 1 || final.Run.Counts.Failed != 1 {
		t.Fatalf("статус = %+v", final.Run)
	}
	contentAdmin.mu.Lock()
	errorCalls := append([]taskAIFillErrorCall(nil), contentAdmin.errorCalls...)
	completeCalls := append([]uuid.UUID(nil), contentAdmin.completeCalls...)
	contentAdmin.mu.Unlock()
	if len(errorCalls) != 1 || errorCalls[0].TaskID != first.ID || errorCalls[0].Step != content.TaskAIFillStepSolution ||
		!strings.Contains(errorCalls[0].Message, "провайдер недоступен") {
		t.Fatalf("метка ошибки = %+v", errorCalls)
	}
	if len(completeCalls) != 1 || completeCalls[0] != second.ID {
		t.Fatalf("завершения = %+v", completeCalls)
	}
	firstTask := snapshotTask(t, contentAdmin, first.ID)
	if firstTask.AIFillErrorStep != content.TaskAIFillStepSolution || firstTask.AIFillErrorMessage == "" {
		t.Fatalf("ошибочное задание = %+v", firstTask)
	}
	secondTask := snapshotTask(t, contentAdmin, second.ID)
	if secondTask.ReferenceSolutionMD != "Решение второго" || secondTask.AnswerDisplay != "2" {
		t.Fatalf("второе задание = %+v", secondTask)
	}
	foundError := false
	for _, entry := range final.Log {
		if entry.Kind == "error" && strings.Contains(entry.Message, "провайдер недоступен") {
			foundError = true
		}
	}
	if !foundError {
		t.Fatalf("в логе нет ошибки задания: %+v", final.Log)
	}
	actions := make(map[string]int)
	for _, entry := range audit.entries {
		actions[entry.Action]++
	}
	if actions["start_task_ai_fill"] != 1 || actions["fail_task_ai_fill"] != 1 || actions["complete_task_ai_fill"] != 1 {
		t.Fatalf("аудит итогов заданий = %+v", actions)
	}
}

func TestTaskAIFillWorkerIllustrationErrorKeepsSavedSolution(t *testing.T) {
	service, contentAdmin, _, actor := newTaskAIFillTestService(t)
	task := taskAIFillSubtopicTask("Ошибка рисунка")
	contentAdmin.setCandidates(task)
	service.SetTaskSolutionGenerator(&taskSolutionAIFake{results: []*ai.GenerateTaskSolutionResult{{
		Answer: "7", Content: "Решение\n" + illustrationMarker("geometry", "Чертёж", "Описание"), Model: "solution-model",
	}}})
	service.SetIllustrationGenerator(&illustrationGeneratorFake{err: errors.New("инструмент рисунков недоступен")})
	service.SetDrawingLibrary(newIllustrationLibraryFake())

	if _, err := service.StartTaskAIFill(context.Background(), actor, content.TaskFilter{}, 1); err != nil {
		t.Fatalf("запуск: %v", err)
	}
	waitTaskAIFillIdle(t, service)
	final := taskAIFillStatus(t, service, actor, 0)
	if final.Run.Status != TaskAIFillCompleted || final.Run.Counts.Failed != 1 || final.Run.Counts.Succeeded != 0 {
		t.Fatalf("статус = %+v", final.Run)
	}
	contentAdmin.mu.Lock()
	applyCalls := append([]taskAIFillApplyCall(nil), contentAdmin.applyCalls...)
	completeCalls := append([]uuid.UUID(nil), contentAdmin.completeCalls...)
	contentAdmin.mu.Unlock()
	if len(applyCalls) != 1 || len(completeCalls) != 0 {
		t.Fatalf("шаги = %+v, завершения = %+v", applyCalls, completeCalls)
	}
	updated := snapshotTask(t, contentAdmin, task.ID)
	if updated.AnswerDisplay != "7" || !strings.Contains(updated.ReferenceSolutionMD, "Решение") ||
		updated.AIFillErrorStep != content.TaskAIFillStepIllustrations ||
		!strings.Contains(updated.AIFillErrorMessage, "инструмент рисунков недоступен") {
		t.Fatalf("задание после ошибки рисунка = %+v", updated)
	}
}

func TestTaskAIFillWorkerChangedTaskMarksErrorAndContinues(t *testing.T) {
	service, contentAdmin, _, actor := newTaskAIFillTestService(t)
	first := taskAIFillSubtopicTask("Изменённое задание")
	second := taskAIFillSubtopicTask("Второе задание после конфликта")
	contentAdmin.setCandidates(first, second)
	contentAdmin.mu.Lock()
	contentAdmin.conflictTaskIDs[first.ID] = true
	contentAdmin.mu.Unlock()
	service.SetTaskSolutionGenerator(&taskSolutionAIFake{results: []*ai.GenerateTaskSolutionResult{{
		Answer: "1", Content: "Решение", Model: "solution-model",
	}}})

	if _, err := service.StartTaskAIFill(context.Background(), actor, content.TaskFilter{}, 2); err != nil {
		t.Fatalf("запуск: %v", err)
	}
	waitTaskAIFillIdle(t, service)
	final := taskAIFillStatus(t, service, actor, 0)
	if final.Run.Status != TaskAIFillCompleted || final.Run.Counts.Failed != 1 || final.Run.Counts.Succeeded != 1 {
		t.Fatalf("статус = %+v", final.Run)
	}
	contentAdmin.mu.Lock()
	errorCalls := append([]taskAIFillErrorCall(nil), contentAdmin.errorCalls...)
	completeCalls := append([]uuid.UUID(nil), contentAdmin.completeCalls...)
	contentAdmin.mu.Unlock()
	if len(errorCalls) != 1 || errorCalls[0].TaskID != first.ID || errorCalls[0].Step != content.TaskAIFillStepSolution {
		t.Fatalf("ошибка конфликта = %+v", errorCalls)
	}
	if len(completeCalls) != 1 || completeCalls[0] != second.ID {
		t.Fatalf("завершения = %+v", completeCalls)
	}
	firstTask := snapshotTask(t, contentAdmin, first.ID)
	if firstTask.AIFillErrorStep != content.TaskAIFillStepSolution || firstTask.ReferenceSolutionMD != "" {
		t.Fatalf("конфликтное задание изменилось: %+v", firstTask)
	}
}

func TestTaskAIFillWorkerSystemErrorStopsBatchAndAllowsRestart(t *testing.T) {
	service, contentAdmin, _, actor := newTaskAIFillTestService(t)
	first := taskAIFillSubtopicTask("Первое при системной ошибке")
	second := taskAIFillSubtopicTask("Второе при системной ошибке")
	contentAdmin.setCandidates(first, second)
	generator := &taskSolutionAIFake{errs: []error{ai.ErrDisabled}}
	service.SetTaskSolutionGenerator(generator)

	if _, err := service.StartTaskAIFill(context.Background(), actor, content.TaskFilter{}, 2); err != nil {
		t.Fatalf("запуск: %v", err)
	}
	waitTaskAIFillIdle(t, service)
	final := taskAIFillStatus(t, service, actor, 0)
	if final.Run.Status != TaskAIFillFailed || !strings.Contains(final.Run.Error, "AI отключён") {
		t.Fatalf("статус системной ошибки = %+v", final.Run)
	}
	contentAdmin.mu.Lock()
	errorCalls := len(contentAdmin.errorCalls)
	completeCalls := len(contentAdmin.completeCalls)
	contentAdmin.mu.Unlock()
	if errorCalls != 0 || completeCalls != 0 || len(generator.inputs) != 1 {
		t.Fatalf("системная ошибка пометила задание: ошибки %d, завершения %d, вызовы AI %d", errorCalls, completeCalls, len(generator.inputs))
	}
	foundSystem := false
	for _, entry := range final.Log {
		if entry.Kind == "error" && strings.Contains(entry.Message, "Системная ошибка AI") {
			foundSystem = true
		}
	}
	if !foundSystem {
		t.Fatalf("в логе нет системной ошибки: %+v", final.Log)
	}

	service.SetTaskSolutionGenerator(&taskSolutionAIFake{results: []*ai.GenerateTaskSolutionResult{{
		Answer: "1", Content: "Решение после перезапуска", Model: "solution-model",
	}}})
	if _, err := service.StartTaskAIFill(context.Background(), actor, content.TaskFilter{}, 2); err != nil {
		t.Fatalf("повторный запуск после системной ошибки: %v", err)
	}
	waitTaskAIFillIdle(t, service)
	restarted := taskAIFillStatus(t, service, actor, 0)
	if restarted.Run.Status != TaskAIFillCompleted || restarted.Run.Counts.Succeeded != 2 {
		t.Fatalf("статус повторного запуска = %+v", restarted.Run)
	}
}

type blockingTaskSolutionAI struct {
	started chan struct{}
	once    sync.Once
}

func (b *blockingTaskSolutionAI) GenerateTaskSolution(ctx context.Context, _ ai.GenerateTaskSolutionInput) (*ai.GenerateTaskSolutionResult, error) {
	b.once.Do(func() { close(b.started) })
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestTaskAIFillWorkerAbortKeepsSavedStepsWithoutError(t *testing.T) {
	service, contentAdmin, audit, actor := newTaskAIFillTestService(t)
	task := taskAIFillTestTask("Задание для прерывания")
	contentAdmin.configureTopicSuggestion(task, uuid.Must(uuid.NewV7()), task.KimNumberID, 1)
	contentAdmin.setCandidates(task)
	service.SetTaskTopicDeterminer(&taskTopicAI{
		branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "topic-model"},
		subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.1.1", Model: "topic-model"},
	})
	blocking := &blockingTaskSolutionAI{started: make(chan struct{})}
	service.SetTaskSolutionGenerator(blocking)

	if _, err := service.StartTaskAIFill(context.Background(), actor, content.TaskFilter{}, 1); err != nil {
		t.Fatalf("запуск: %v", err)
	}
	select {
	case <-blocking.started:
	case <-time.After(2 * time.Second):
		t.Fatal("генерация решения не началась")
	}
	aborted, err := service.AbortTaskAIFill(context.Background(), actor)
	if err != nil {
		t.Fatalf("прервать пакет: %v", err)
	}
	if aborted.Run == nil || aborted.Run.Status != TaskAIFillAborted {
		t.Fatalf("статус после прерывания = %+v", aborted)
	}
	foundAbort := false
	for _, entry := range aborted.Log {
		if entry.Kind == "abort" && strings.Contains(strings.ToLower(entry.Message), "прервано пользователем") {
			foundAbort = true
		}
	}
	if !foundAbort {
		t.Fatalf("в логе нет сообщения о прерывании: %+v", aborted.Log)
	}
	waitTaskAIFillIdle(t, service)
	final := taskAIFillStatus(t, service, actor, 0)
	if final.Run.Status != TaskAIFillAborted || final.Run.Counts.Processed != 0 {
		t.Fatalf("итоговый статус прерывания = %+v", final.Run)
	}
	contentAdmin.mu.Lock()
	applyCalls := append([]taskAIFillApplyCall(nil), contentAdmin.applyCalls...)
	errorCalls := len(contentAdmin.errorCalls)
	completeCalls := len(contentAdmin.completeCalls)
	contentAdmin.mu.Unlock()
	if len(applyCalls) != 1 || applyCalls[0].Patch.TopicID == nil {
		t.Fatalf("сохранённые шаги прерванного задания = %+v", applyCalls)
	}
	if errorCalls != 0 || completeCalls != 0 {
		t.Fatalf("прерванное задание получило ошибку или завершение: ошибок %d, завершений %d", errorCalls, completeCalls)
	}
	updated := snapshotTask(t, contentAdmin, task.ID)
	if updated.TopicID == nil || updated.AIFillErrorStep != "" {
		t.Fatalf("состояние прерванного задания = %+v", updated)
	}
	if _, err := service.AbortTaskAIFill(context.Background(), actor); err == nil {
		t.Fatal("ожидалась ошибка прерывания неактивного запуска")
	}
	foundAbortAudit := false
	for _, entry := range audit.entries {
		if entry.Action == "abort_task_ai_fill" {
			foundAbortAudit = true
		}
	}
	if !foundAbortAudit {
		t.Fatalf("в аудите нет прерывания: %+v", audit.entries)
	}

	service.SetTaskSolutionGenerator(&taskSolutionAIFake{results: []*ai.GenerateTaskSolutionResult{{
		Answer: "1", Content: "Решение после прерывания", Model: "solution-model",
	}}})
	if _, err := service.StartTaskAIFill(context.Background(), actor, content.TaskFilter{}, 1); err != nil {
		t.Fatalf("запуск после прерывания: %v", err)
	}
	waitTaskAIFillIdle(t, service)
	restarted := taskAIFillStatus(t, service, actor, 0)
	if restarted.Run.Status != TaskAIFillCompleted || restarted.Run.Counts.Succeeded != 1 {
		t.Fatalf("статус после повторного запуска = %+v", restarted.Run)
	}
}

func TestTaskAIFillStatsAndStatusHandlers(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	contentAdmin := newTaskAIFillContentFake()
	contentAdmin.stats = content.TaskAIFillStats{TopicMissing: 1, SolutionMissing: 2, AnswerMissing: 3, IllustrationsMissing: 4, All: 5}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	router := newAdminRouter(methodist, contentAdmin, service)

	t.Run("статистика по фильтрам", func(t *testing.T) {
		taskID := uuid.Must(uuid.NewV7())
		yearID := uuid.Must(uuid.NewV7())
		kimID := uuid.Must(uuid.NewV7())
		topicID := uuid.Must(uuid.NewV7())
		rec := perform(t, router, http.MethodGet,
			"/api/admin/tasks/ai-fill/stats?id="+taskID.String()+"&exam_year_id="+yearID.String()+"&kim_number_id="+kimID.String()+"&topic_id="+topicID.String()+"&status=draft&query=слово", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
		}
		var body taskAIFillStatsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body != (taskAIFillStatsResponse{TopicMissing: 1, SolutionMissing: 2, AnswerMissing: 3, IllustrationsMissing: 4, All: 5}) {
			t.Fatalf("статистика = %+v", body)
		}
		contentAdmin.mu.Lock()
		filter := contentAdmin.lastFilter
		contentAdmin.mu.Unlock()
		if filter.TaskID == nil || *filter.TaskID != taskID ||
			filter.ExamYearID == nil || *filter.ExamYearID != yearID ||
			filter.KimNumberID == nil || *filter.KimNumberID != kimID ||
			filter.TopicID == nil || *filter.TopicID != topicID ||
			filter.Status == nil || *filter.Status != content.StatusDraft || filter.Query != "слово" {
			t.Fatalf("фильтр статистики = %+v", filter)
		}
	})

	t.Run("доступ без прав", func(t *testing.T) {
		studentRouter := newAdminRouter(student, contentAdmin, service)
		if rec := perform(t, studentRouter, http.MethodGet, "/api/admin/tasks/ai-fill/stats", ""); rec.Code != http.StatusForbidden {
			t.Fatalf("ученик: статус = %d", rec.Code)
		}
		if rec := perform(t, studentRouter, http.MethodPost, "/api/admin/tasks/ai-fill/start", `{"limit":1}`); rec.Code != http.StatusForbidden {
			t.Fatalf("ученик start: статус = %d", rec.Code)
		}
		if rec := perform(t, studentRouter, http.MethodGet, "/api/admin/tasks/ai-fill/status", ""); rec.Code != http.StatusForbidden {
			t.Fatalf("ученик status: статус = %d", rec.Code)
		}
		if rec := perform(t, studentRouter, http.MethodPost, "/api/admin/tasks/ai-fill/abort", ""); rec.Code != http.StatusForbidden {
			t.Fatalf("ученик abort: статус = %d", rec.Code)
		}
		anonymousRouter := newAdminRouter(nil, contentAdmin, service)
		if rec := perform(t, anonymousRouter, http.MethodGet, "/api/admin/tasks/ai-fill/status", ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("аноним: статус = %d", rec.Code)
		}
	})

	t.Run("валидация N", func(t *testing.T) {
		contentAdmin.mu.Lock()
		contentAdmin.stats = content.TaskAIFillStats{All: 2}
		contentAdmin.mu.Unlock()
		for _, body := range []string{`{"limit":0}`, `{"limit":-1}`, `{"limit":3}`} {
			rec := perform(t, router, http.MethodPost, "/api/admin/tasks/ai-fill/start", body)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("тело %s: статус = %d, ответ = %s", body, rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"limit"`) {
				t.Fatalf("тело %s: нет ошибки поля limit: %s", body, rec.Body.String())
			}
		}
		badStatus := perform(t, router, http.MethodPost, "/api/admin/tasks/ai-fill/start", `{"limit":1,"status":"unknown"}`)
		if badStatus.Code != http.StatusUnprocessableEntity {
			t.Fatalf("неизвестный статус: код = %d, тело = %s", badStatus.Code, badStatus.Body.String())
		}
		if rec := perform(t, router, http.MethodGet, "/api/admin/tasks/ai-fill/status?after_seq=bad", ""); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("битый after_seq: статус = %d", rec.Code)
		}
	})

	t.Run("запуск, конфликт, лог, прерывание", func(t *testing.T) {
		contentAdmin = newTaskAIFillContentFake()
		task := taskAIFillSubtopicTask("Активное задание")
		contentAdmin.setCandidates(task)
		blocking := &blockingTaskSolutionAI{started: make(chan struct{})}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTaskSolutionGenerator(blocking)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/tasks/ai-fill/start",
			`{"id":"`+task.ID.String()+`","limit":1,"query":"активное"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("запуск: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var started taskAIFillStatusResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || started.Run == nil {
			t.Fatalf("ответ запуска: %s, ошибка %v", rec.Body.String(), err)
		}
		if started.Run.Status != string(TaskAIFillRunning) || len(started.Log) == 0 {
			t.Fatalf("состояние запуска = %+v", started)
		}
		contentAdmin.mu.Lock()
		filter := contentAdmin.lastFilter
		limit := contentAdmin.lastLimit
		contentAdmin.mu.Unlock()
		if filter.TaskID == nil || *filter.TaskID != task.ID || filter.Query != "активное" || limit != 1 {
			t.Fatalf("параметры запуска: фильтр %+v, лимит %d", filter, limit)
		}
		select {
		case <-blocking.started:
		case <-time.After(2 * time.Second):
			t.Fatal("обработка не началась")
		}

		conflict := perform(t, router, http.MethodPost, "/api/admin/tasks/ai-fill/start", `{"limit":1}`)
		if conflict.Code != http.StatusConflict {
			t.Fatalf("конфликт: статус = %d, тело = %s", conflict.Code, conflict.Body.String())
		}

		statusRec := perform(t, router, http.MethodGet, "/api/admin/tasks/ai-fill/status?after_seq=0", "")
		if statusRec.Code != http.StatusOK || statusRec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("статус: код %d, Cache-Control %q", statusRec.Code, statusRec.Header().Get("Cache-Control"))
		}
		var status taskAIFillStatusResponse
		if err := json.Unmarshal(statusRec.Body.Bytes(), &status); err != nil || status.Run == nil {
			t.Fatalf("ответ статуса: %s, ошибка %v", statusRec.Body.String(), err)
		}
		if len(status.Log) == 0 || status.LastSeq == 0 {
			t.Fatalf("лог статуса пуст: %+v", status)
		}
		lastSeq := status.LastSeq
		tailRec := perform(t, router, http.MethodGet, fmt.Sprintf("/api/admin/tasks/ai-fill/status?after_seq=%d", lastSeq), "")
		if tailRec.Code != http.StatusOK {
			t.Fatalf("догрузка: статус = %d", tailRec.Code)
		}
		var tail taskAIFillStatusResponse
		if err := json.Unmarshal(tailRec.Body.Bytes(), &tail); err != nil {
			t.Fatalf("ответ догрузки не JSON: %v", err)
		}
		if len(tail.Log) != 0 || tail.LastSeq != lastSeq {
			t.Fatalf("догрузка без новых записей = %+v", tail)
		}

		abortRec := perform(t, router, http.MethodPost, "/api/admin/tasks/ai-fill/abort", "")
		if abortRec.Code != http.StatusOK {
			t.Fatalf("прерывание: статус = %d, тело = %s", abortRec.Code, abortRec.Body.String())
		}
		var aborted taskAIFillStatusResponse
		if err := json.Unmarshal(abortRec.Body.Bytes(), &aborted); err != nil || aborted.Run == nil {
			t.Fatalf("ответ прерывания: %s, ошибка %v", abortRec.Body.String(), err)
		}
		if aborted.Run.Status != string(TaskAIFillAborted) {
			t.Fatalf("статус прерывания = %+v", aborted.Run)
		}
		foundAbort := false
		for _, entry := range aborted.Log {
			if entry.Kind == "abort" {
				foundAbort = true
			}
		}
		if !foundAbort {
			t.Fatalf("в логе нет прерывания: %+v", aborted.Log)
		}
		waitTaskAIFillIdle(t, service)
	})
}

func TestTaskAIFillHandlerRequiresCSRF(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	contentAdmin := newTaskAIFillContentFake()
	task := taskAIFillSubtopicTask("CSRF задание")
	contentAdmin.setCandidates(task)
	blocking := &blockingTaskSolutionAI{started: make(chan struct{})}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTaskSolutionGenerator(blocking)
	handler := NewHandler(contentAdmin, service, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	csrf := httpserver.NewCSRF("secret", false, nil)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, methodist)
		c.Next()
	})
	router.Use(csrf.Middleware())
	handler.Register(router.Group("/api/admin"))

	rec := perform(t, router, http.MethodPost, "/api/admin/tasks/ai-fill/start", `{"limit":1}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("start без CSRF: статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if view := taskAIFillStatus(t, service, Actor{ID: methodist.ID, Role: methodist.Role}, 0); view.Run != nil {
		t.Fatalf("запуск без CSRF создал пакет: %+v", view.Run)
	}

	rec = perform(t, router, http.MethodGet, "/api/admin/tasks/ai-fill/stats", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET статистики: статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var token string
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "csrf_token" {
			token = cookie.Value
		}
	}
	if token == "" {
		t.Fatal("CSRF-cookie не выдана")
	}

	startRequest := httptest.NewRequest(http.MethodPost, "/api/admin/tasks/ai-fill/start", strings.NewReader(`{"limit":1}`))
	startRequest.Header.Set("Content-Type", "application/json")
	startRequest.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})
	startRequest.Header.Set("X-CSRF-Token", token)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, startRequest)
	if rec.Code != http.StatusOK {
		t.Fatalf("start с CSRF: статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	select {
	case <-blocking.started:
	case <-time.After(2 * time.Second):
		t.Fatal("обработка не началась")
	}

	rec = perform(t, router, http.MethodPost, "/api/admin/tasks/ai-fill/abort", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("abort без CSRF: статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if view := taskAIFillStatus(t, service, Actor{ID: methodist.ID, Role: methodist.Role}, 0); view.Run.Status != TaskAIFillRunning {
		t.Fatalf("abort без CSRF остановил пакет: %+v", view.Run)
	}

	abortRequest := httptest.NewRequest(http.MethodPost, "/api/admin/tasks/ai-fill/abort", strings.NewReader(""))
	abortRequest.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})
	abortRequest.Header.Set("X-CSRF-Token", token)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, abortRequest)
	if rec.Code != http.StatusOK {
		t.Fatalf("abort с CSRF: статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	waitTaskAIFillIdle(t, service)
}

package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/content"
)

type taskTopicContent struct {
	ContentAdmin
	data             *content.TaskTopicData
	dataErr          error
	formData         *content.TaskTopicFormData
	formDataErr      error
	formAnswerType   content.AnswerType
	kimNumber        *content.KimNumber
	kimNumberErr     error
	branches         []content.TopicFopBranch
	branchErr        error
	branchCalls      int
	branchExamYearID uuid.UUID
	branchTopicID    uuid.UUID
	kimLinked        func(kimNumberID, topicID uuid.UUID) bool
	linkErr          error
	linkCalls        int
	setTask          *content.Task
	setErr           error
	setCalls         int
	setTaskID        uuid.UUID
	setTopicID       uuid.UUID
}

func (f *taskTopicContent) GetTaskTopicData(_ context.Context, taskID uuid.UUID) (*content.TaskTopicData, error) {
	if f.dataErr != nil {
		return nil, f.dataErr
	}
	if f.data == nil || f.data.Task.ID != taskID {
		return nil, content.ErrNotFound
	}
	return f.data, nil
}

func (f *taskTopicContent) GetTaskTopicFormData(_ context.Context, examYearID uuid.UUID, answerType content.AnswerType) (*content.TaskTopicFormData, error) {
	f.formAnswerType = answerType
	if f.formDataErr != nil {
		return nil, f.formDataErr
	}
	if f.formData == nil || f.formData.ExamYear.ID != examYearID {
		return nil, content.ErrNotFound
	}
	return f.formData, nil
}

func (f *taskTopicContent) GetKimNumber(_ context.Context, id uuid.UUID) (*content.KimNumber, error) {
	if f.kimNumberErr != nil {
		return nil, f.kimNumberErr
	}
	if f.kimNumber == nil || f.kimNumber.ID != id {
		return nil, content.ErrNotFound
	}
	copied := *f.kimNumber
	return &copied, nil
}

func (f *taskTopicContent) ListTopicFopBranches(_ context.Context, examYearID, topicID uuid.UUID) ([]content.TopicFopBranch, error) {
	f.branchCalls++
	f.branchExamYearID = examYearID
	f.branchTopicID = topicID
	if f.branchErr != nil {
		return nil, f.branchErr
	}
	return f.branches, nil
}

func (f *taskTopicContent) IsTopicLinkedToKim(_ context.Context, kimNumberID, topicID uuid.UUID) (bool, error) {
	f.linkCalls++
	if f.linkErr != nil {
		return false, f.linkErr
	}
	if f.kimLinked != nil {
		return f.kimLinked(kimNumberID, topicID), nil
	}
	return true, nil
}

func (f *taskTopicContent) SetTaskTopic(_ context.Context, taskID, topicID uuid.UUID, _ *content.TaskChangeActor) (*content.Task, error) {
	f.setCalls++
	f.setTaskID = taskID
	f.setTopicID = topicID
	if f.setErr != nil {
		return nil, f.setErr
	}
	if f.setTask != nil {
		return f.setTask, nil
	}
	return &content.Task{ID: taskID, TopicID: &topicID, TopicIsSubtopic: true, HasKimSubtopics: true}, nil
}

type taskTopicAI struct {
	result          *ai.DetermineTaskTopicResult
	err             error
	calls           int
	input           ai.DetermineTaskTopicInput
	branchResult    *ai.DetermineTaskTopicResult
	branchResults   []*ai.DetermineTaskTopicResult
	branchErr       error
	branchCalls     int
	branchInput     ai.DetermineTaskTopicInput
	branchInputs    []ai.DetermineTaskTopicInput
	subtopicResult  *ai.DetermineTaskTopicResult
	subtopicResults []*ai.DetermineTaskTopicResult
	subtopicErr     error
	subtopicCalls   int
	subtopicInput   ai.DetermineTaskTopicInput
	subtopicInputs  []ai.DetermineTaskTopicInput
	kimResult       *ai.DetermineTaskKimResult
	kimErr          error
	kimCalls        int
	kimInput        ai.DetermineTaskKimInput
}

func (f *taskTopicAI) DetermineTaskTopic(_ context.Context, in ai.DetermineTaskTopicInput) (*ai.DetermineTaskTopicResult, error) {
	f.calls++
	f.input = in
	if f.err != nil {
		return nil, f.err
	}
	return f.result, nil
}

func (f *taskTopicAI) DetermineTaskTopicBranch(_ context.Context, in ai.DetermineTaskTopicInput) (*ai.DetermineTaskTopicResult, error) {
	f.branchCalls++
	f.branchInput = in
	f.branchInputs = append(f.branchInputs, in)
	if f.branchErr != nil {
		return nil, f.branchErr
	}
	if len(f.branchResults) > 0 {
		result := f.branchResults[0]
		f.branchResults = f.branchResults[1:]
		return result, nil
	}
	if f.branchResult != nil {
		return f.branchResult, nil
	}
	return f.result, nil
}

func (f *taskTopicAI) DetermineTaskTopicSubtopic(_ context.Context, in ai.DetermineTaskTopicInput) (*ai.DetermineTaskTopicResult, error) {
	f.subtopicCalls++
	f.subtopicInput = in
	f.subtopicInputs = append(f.subtopicInputs, in)
	if f.subtopicErr != nil {
		return nil, f.subtopicErr
	}
	if len(f.subtopicResults) > 0 {
		result := f.subtopicResults[0]
		f.subtopicResults = f.subtopicResults[1:]
		return result, nil
	}
	if f.subtopicResult != nil {
		return f.subtopicResult, nil
	}
	return f.result, nil
}

func (f *taskTopicAI) DetermineTaskKim(_ context.Context, in ai.DetermineTaskKimInput) (*ai.DetermineTaskKimResult, error) {
	f.kimCalls++
	f.kimInput = in
	if f.kimErr != nil {
		return nil, f.kimErr
	}
	return f.kimResult, nil
}

func newTaskTopicService(contentAdmin ContentAdmin, determiner TaskTopicDeterminer) (*Service, *fakeAuditRepo) {
	repo := &fakeAuditRepo{}
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	if determiner != nil {
		service.SetTaskTopicDeterminer(determiner)
	}
	return service, repo
}

func taskTopicDataFixture(taskID, examID, yearID, kimID uuid.UUID, candidates ...content.TaskTopicCandidate) *content.TaskTopicData {
	return &content.TaskTopicData{
		Task: content.Task{
			ID: taskID, ExamYearID: yearID, KimNumberID: kimID,
			StatementMD: "Найдите значение выражения", AnswerDisplay: "4",
			ReferenceSolutionMD: "2+2=4", Difficulty: content.DifficultyMedium, Source: "fipi",
			Options: []content.TaskOption{{Position: 1, ContentMD: "вариант 1"}},
		},
		Exam:       content.Exam{ID: examID, Code: "oge_math", Title: "ОГЭ математика", Subject: "math"},
		ExamYear:   content.ExamYear{ID: yearID, ExamID: examID, Year: 2026},
		KimNumber:  content.KimNumber{ID: kimID, ExamYearID: yearID, Number: 3, Part: 1, AnswerType: content.AnswerTypeShort},
		Candidates: candidates,
	}
}

func TestDetermineTaskTopicSuccessAndAudit(t *testing.T) {
	taskID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	candidate := content.TaskTopicCandidate{
		ID: topicID, Code: "1.2.3", Title: "Дроби", NodeType: content.NodeSubtopic,
		ParentContext: "1 Числа / 1.2 Обыкновенные дроби",
	}
	contentAdmin := &taskTopicContent{
		data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), candidate),
	}
	determiner := &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3", Model: "test-model"}}
	service, auditRepo := newTaskTopicService(contentAdmin, determiner)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, IP: "127.0.0.1"}

	suggestion, err := service.DetermineTaskTopic(context.Background(), actor, taskID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if suggestion.TaskID != taskID || suggestion.TopicID != topicID || suggestion.Code != "1.2.3" ||
		suggestion.Title != "Дроби" || suggestion.Model != "test-model" {
		t.Fatalf("предложение = %+v", suggestion)
	}
	if determiner.calls != 1 {
		t.Fatalf("вызовов AI = %d", determiner.calls)
	}
	input := determiner.input
	if input.UserID != actor.ID || input.Subject != "math" || input.AnswerKind != "short" ||
		input.TrackTitle != "ОГЭ математика" || input.ExamYear != 2026 || input.KimNumber != 3 ||
		input.StatementMD != "Найдите значение выражения" || len(input.Options) != 1 ||
		input.AnswerDisplay != "4" || input.ReferenceSolutionMD != "2+2=4" ||
		input.Difficulty != "medium" || input.Source != "fipi" ||
		len(input.Candidates) != 1 || input.Candidates[0].Code != "1.2.3" ||
		input.Candidates[0].ParentContext != candidate.ParentContext {
		t.Fatalf("вход AI = %+v", input)
	}
	if len(auditRepo.entries) != 1 {
		t.Fatalf("записей аудита = %d", len(auditRepo.entries))
	}
	entry := auditRepo.entries[0]
	if entry.ActorID != actor.ID || entry.Action != "determine_task_topic" || entry.Entity != "task" ||
		entry.EntityID == nil || *entry.EntityID != taskID {
		t.Fatalf("аудит = %+v", entry)
	}
	if !strings.Contains(string(entry.After), `"success":true`) || !strings.Contains(string(entry.After), `"code":"1.2.3"`) {
		t.Fatalf("результат аудита = %s", entry.After)
	}
}

func TestDetermineTaskTopicErrors(t *testing.T) {
	taskID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())

	t.Run("неизвестный код", func(t *testing.T) {
		contentAdmin := &taskTopicContent{
			data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()),
				content.TaskTopicCandidate{ID: topicID, Code: "1.2.3", Title: "Дроби", NodeType: content.NodeSubtopic}),
		}
		service, auditRepo := newTaskTopicService(contentAdmin, &taskTopicAI{
			result: &ai.DetermineTaskTopicResult{TopicCode: "9.9.9", Model: "test-model"},
		})
		_, err := service.DetermineTaskTopic(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskID)
		if !errors.Is(err, ErrInvalidTopicSuggestion) {
			t.Fatalf("ошибка = %v, ожидалась ErrInvalidTopicSuggestion", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит ошибки = %+v", auditRepo.entries)
		}
	})

	t.Run("недопустимый тип темы", func(t *testing.T) {
		contentAdmin := &taskTopicContent{
			data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()),
				content.TaskTopicCandidate{ID: topicID, Code: "1.2.3", Title: "Дроби", NodeType: content.NodeTopic}),
		}
		service, _ := newTaskTopicService(contentAdmin, &taskTopicAI{
			result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3", Model: "test-model"},
		})
		_, err := service.DetermineTaskTopic(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskID)
		if !errors.Is(err, ErrInvalidTopicSuggestion) {
			t.Fatalf("ошибка = %v, ожидалась ErrInvalidTopicSuggestion", err)
		}
	})

	t.Run("ошибка AI", func(t *testing.T) {
		contentAdmin := &taskTopicContent{
			data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()),
				content.TaskTopicCandidate{ID: topicID, Code: "1.2.3", Title: "Дроби", NodeType: content.NodeSubtopic}),
		}
		service, auditRepo := newTaskTopicService(contentAdmin, &taskTopicAI{err: ai.ErrDisabled})
		_, err := service.DetermineTaskTopic(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskID)
		if !errors.Is(err, ai.ErrDisabled) {
			t.Fatalf("ошибка = %v, ожидалась ai.ErrDisabled", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит ошибки = %+v", auditRepo.entries)
		}
	})

	t.Run("пустой каталог", func(t *testing.T) {
		contentAdmin := &taskTopicContent{
			data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())),
		}
		determiner := &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3"}}
		service, _ := newTaskTopicService(contentAdmin, determiner)
		_, err := service.DetermineTaskTopic(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskID)
		if !errors.Is(err, ErrNoTopicCandidates) {
			t.Fatalf("ошибка = %v, ожидалась ErrNoTopicCandidates", err)
		}
		if determiner.calls != 0 {
			t.Fatalf("AI вызван при пустом каталоге: %d", determiner.calls)
		}
	})
}

func TestTaskTopicRoleMatrix(t *testing.T) {
	taskID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	for _, role := range []auth.Role{auth.RoleStudent, auth.RoleParent} {
		t.Run(string(role), func(t *testing.T) {
			contentAdmin := &taskTopicContent{
				data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()),
					content.TaskTopicCandidate{ID: topicID, Code: "1.2.3", Title: "Дроби", NodeType: content.NodeSubtopic}),
			}
			determiner := &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3"}}
			service, auditRepo := newTaskTopicService(contentAdmin, determiner)
			actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: role}

			if _, err := service.DetermineTaskTopic(context.Background(), actor, taskID); !errors.Is(err, ErrForbidden) {
				t.Fatalf("определение: ошибка = %v, ожидалась ErrForbidden", err)
			}
			if _, err := service.AcceptTaskTopic(context.Background(), actor, taskID, topicID); !errors.Is(err, ErrForbidden) {
				t.Fatalf("принятие: ошибка = %v, ожидалась ErrForbidden", err)
			}
			if determiner.calls != 0 || contentAdmin.setCalls != 0 || len(auditRepo.entries) != 0 {
				t.Fatalf("запрещённая операция оставила следы: ai=%d set=%d audit=%d", determiner.calls, contentAdmin.setCalls, len(auditRepo.entries))
			}
		})
	}
}

func TestAcceptTaskTopicSuccessAndFailure(t *testing.T) {
	taskID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	updated := &content.Task{
		ID: taskID, TopicID: &topicID, TopicIsSubtopic: true, HasKimSubtopics: true,
		Status: content.StatusPublished, Version: 3,
	}

	t.Run("успех", func(t *testing.T) {
		contentAdmin := &taskTopicContent{setTask: updated}
		service, auditRepo := newTaskTopicService(contentAdmin, nil)
		actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

		task, err := service.AcceptTaskTopic(context.Background(), actor, taskID, topicID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if task.ID != taskID || task.Version != 3 || task.TopicID == nil || *task.TopicID != topicID {
			t.Fatalf("задание = %+v", task)
		}
		if contentAdmin.setCalls != 1 || contentAdmin.setTaskID != taskID || contentAdmin.setTopicID != topicID {
			t.Fatalf("вызов content = %+v", contentAdmin)
		}
		if len(auditRepo.entries) != 1 {
			t.Fatalf("записей аудита = %d", len(auditRepo.entries))
		}
		entry := auditRepo.entries[0]
		if entry.ActorID != actor.ID || entry.Action != "accept_task_topic" || entry.Entity != "task" ||
			entry.EntityID == nil || *entry.EntityID != taskID ||
			!strings.Contains(string(entry.After), `"success":true`) ||
			!strings.Contains(string(entry.After), `"version":3`) {
			t.Fatalf("аудит = %+v (%s)", entry, entry.After)
		}
	})

	t.Run("черновик", func(t *testing.T) {
		draft := &content.Task{
			ID: taskID, TopicID: &topicID, TopicIsSubtopic: true, HasKimSubtopics: true,
			Status: content.StatusDraft, Version: 1,
		}
		contentAdmin := &taskTopicContent{setTask: draft}
		service, auditRepo := newTaskTopicService(contentAdmin, nil)
		actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

		task, err := service.AcceptTaskTopic(context.Background(), actor, taskID, topicID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if task.Version != 1 || task.Status != content.StatusDraft {
			t.Fatalf("задание = %+v", task)
		}
		if len(auditRepo.entries) != 1 || auditRepo.entries[0].ActorID != actor.ID ||
			!strings.Contains(string(auditRepo.entries[0].After), `"version":1`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("тема стала недопустимой", func(t *testing.T) {
		validationErr := &content.ValidationError{Field: "topic_id", Message: "тема не связана с номером КИМ"}
		contentAdmin := &taskTopicContent{setErr: validationErr}
		service, auditRepo := newTaskTopicService(contentAdmin, nil)
		actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleAdmin}

		_, err := service.AcceptTaskTopic(context.Background(), actor, taskID, topicID)
		var gotValidation *content.ValidationError
		if !errors.As(err, &gotValidation) || gotValidation.Field != "topic_id" {
			t.Fatalf("ошибка = %v, ожидалась ошибка валидации topic_id", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит ошибки = %+v", auditRepo.entries)
		}
	})
}

type taskTopicFormFixture struct {
	data               *content.TaskTopicFormData
	sectionID          uuid.UUID
	section2ID         uuid.UUID
	branchID           uuid.UUID
	sub1ID             uuid.UUID
	sub2ID             uuid.UUID
	branchNoChildrenID uuid.UUID
}

func newTaskTopicFormFixture(yearID uuid.UUID) taskTopicFormFixture {
	examID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	section2ID := uuid.Must(uuid.NewV7())
	branchID := uuid.Must(uuid.NewV7())
	sub1ID := uuid.Must(uuid.NewV7())
	sub2ID := uuid.Must(uuid.NewV7())
	branchNoChildrenID := uuid.Must(uuid.NewV7())
	return taskTopicFormFixture{
		sectionID: sectionID, section2ID: section2ID, branchID: branchID, sub1ID: sub1ID, sub2ID: sub2ID,
		branchNoChildrenID: branchNoChildrenID,
		data: &content.TaskTopicFormData{
			Exam:     content.Exam{ID: examID, Code: "oge_math", Title: "ОГЭ математика", Subject: "math"},
			ExamYear: content.ExamYear{ID: yearID, ExamID: examID, Year: 2026},
			CompatibleTopicIDs: map[uuid.UUID]struct{}{
				sub1ID: {}, sub2ID: {}, branchNoChildrenID: {},
			},
			Topics: []content.Topic{
				{ID: sectionID, ExamID: examID, Code: "1", Title: "Числа", NodeType: content.NodeSection},
				{ID: branchID, ExamID: examID, ParentID: &sectionID, Code: "1.2", Title: "Обыкновенные дроби", NodeType: content.NodeTopic},
				{ID: sub1ID, ExamID: examID, ParentID: &branchID, Code: "1.2.1", Title: "Дроби", NodeType: content.NodeSubtopic},
				{ID: sub2ID, ExamID: examID, ParentID: &branchID, Code: "1.2.2", Title: "Проценты", NodeType: content.NodeSubtopic},
				{ID: section2ID, ExamID: examID, Code: "2", Title: "Алгебра", NodeType: content.NodeSection},
				{ID: branchNoChildrenID, ExamID: examID, ParentID: &section2ID, Code: "2.1", Title: "Уравнения", NodeType: content.NodeTopic},
			},
		},
	}
}

func TestDetermineTaskTopicFormTwoStep(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	fixture := newTaskTopicFormFixture(yearID)
	kimID := uuid.Must(uuid.NewV7())
	contentAdmin := &taskTopicContent{
		formData: fixture.data,
		branches: []content.TopicFopBranch{{
			ContentCode: "1.2.2", KimNumbers: []content.TopicKimNumber{{KimNumberID: kimID, Number: 18}},
			Nodes: []content.TopicFopBranchNode{{Depth: 0, Text: "Целевой узел"}},
		}},
	}
	determiner := &taskTopicAI{
		branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "section-model"},
		subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "sub-model"},
	}
	service, auditRepo := newTaskTopicService(contentAdmin, determiner)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, IP: "127.0.0.1"}

	suggestion, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
		ExamYearID: yearID, StatementMD: "  Найдите 20% от числа 40  ",
		Options: []string{"8", "10", "   "}, AnswerDisplay: "8", ReferenceSolutionMD: "40 * 0.2 = 8",
	})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if suggestion.TopicID != fixture.sub2ID || suggestion.Code != "1.2.2" ||
		suggestion.Title != "Проценты" || suggestion.Model != "sub-model" ||
		suggestion.KimNumberID == nil || *suggestion.KimNumberID != kimID || suggestion.KimNumber != 18 {
		t.Fatalf("предложение = %+v", suggestion)
	}
	if contentAdmin.branchCalls != 1 || contentAdmin.branchExamYearID != yearID || contentAdmin.branchTopicID != fixture.sub2ID {
		t.Fatalf("вызов веток ФОП = %+v", contentAdmin)
	}
	if determiner.branchCalls != 1 || determiner.subtopicCalls != 1 || determiner.calls != 0 {
		t.Fatalf("вызовы AI: branch=%d subtopic=%d old=%d", determiner.branchCalls, determiner.subtopicCalls, determiner.calls)
	}
	branchInput := determiner.branchInput
	if branchInput.Subject != "math" || branchInput.TrackTitle != "ОГЭ математика" ||
		branchInput.ExamYear != 2026 || branchInput.StatementMD != "Найдите 20% от числа 40" ||
		branchInput.AnswerKind != "" || branchInput.KimAnswerType != "short" ||
		branchInput.KimNumber != 0 || len(branchInput.Options) != 2 ||
		branchInput.AnswerDisplay != "8" || branchInput.ReferenceSolutionMD != "40 * 0.2 = 8" {
		t.Fatalf("вход первого шага = %+v", branchInput)
	}
	if contentAdmin.formAnswerType != content.AnswerTypeShort {
		t.Fatalf("ожидаемый тип ответа = %q", contentAdmin.formAnswerType)
	}
	if len(branchInput.Candidates) != 2 || branchInput.Candidates[0].Code != "1" ||
		branchInput.Candidates[0].Title != "Числа" || branchInput.Candidates[0].ParentContext != "" ||
		branchInput.Candidates[1].Code != "2" || branchInput.Candidates[1].Title != "Алгебра" {
		t.Fatalf("кандидаты первого шага = %+v", branchInput.Candidates)
	}
	subtopicInput := determiner.subtopicInput
	if subtopicInput.SectionCode != "1" || subtopicInput.SectionTitle != "Числа" ||
		len(subtopicInput.Candidates) != 2 || subtopicInput.Candidates[0].Code != "1.2.1" ||
		subtopicInput.Candidates[0].ParentContext != "1 Числа / 1.2 Обыкновенные дроби" ||
		subtopicInput.Candidates[1].Code != "1.2.2" {
		t.Fatalf("вход второго шага = %+v", subtopicInput)
	}
	if len(auditRepo.entries) != 1 {
		t.Fatalf("записей аудита = %d", len(auditRepo.entries))
	}
	entry := auditRepo.entries[0]
	if entry.ActorID != actor.ID || entry.Action != "determine_task_topic_form" ||
		entry.Entity != "task" || entry.EntityID != nil {
		t.Fatalf("аудит = %+v", entry)
	}
	after := string(entry.After)
	for _, fragment := range []string{
		`"success":true`, `"section_code":"1"`, `"topic_id":"` + fixture.sub2ID.String() + `"`,
		`"code":"1.2.2"`, `"title":"Проценты"`, `"model":"sub-model"`,
		`"kim_number_id":"` + kimID.String() + `"`, `"kim_number":18`,
	} {
		if !strings.Contains(after, fragment) {
			t.Fatalf("в аудите нет %q: %s", fragment, after)
		}
	}
	if strings.Contains(after, "Найдите 20%") {
		t.Fatalf("в аудит попал текст задания: %s", after)
	}
}

func TestDetermineTaskTopicFormPassesKimDescription(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	fixture := newTaskTopicFormFixture(yearID)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	tests := []struct {
		name            string
		kimNumberID     *uuid.UUID
		kim             *content.KimNumber
		wantDescription string
	}{
		{
			name: "номер выбран и описание заполнено",
			kimNumberID: func() *uuid.UUID {
				id := uuid.Must(uuid.NewV7())
				return &id
			}(),
			kim: &content.KimNumber{
				ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 20,
				AnswerType: content.AnswerTypeShort, Description: "Проверяет проценты",
			},
			wantDescription: "Проверяет проценты",
		},
		{
			name:            "номер не выбран",
			wantDescription: "",
		},
		{
			name: "номер выбран с пустым описанием",
			kimNumberID: func() *uuid.UUID {
				id := uuid.Must(uuid.NewV7())
				return &id
			}(),
			kim: &content.KimNumber{
				ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 20,
				AnswerType: content.AnswerTypeShort, Description: "   ",
			},
			wantDescription: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kim := tt.kim
			if kim != nil && tt.kimNumberID != nil {
				kim.ID = *tt.kimNumberID
			}
			contentAdmin := &taskTopicContent{formData: fixture.data, kimNumber: kim}
			determiner := &taskTopicAI{
				branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "section-model"},
				subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "topic-model"},
			}
			service, _ := newTaskTopicService(contentAdmin, determiner)

			if _, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
				ExamYearID: yearID, KimNumberID: tt.kimNumberID, StatementMD: "Найдите 20% от 40",
			}); err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if determiner.branchInput.KimDescription != tt.wantDescription ||
				determiner.subtopicInput.KimDescription != tt.wantDescription {
				t.Fatalf("описание в AI-входах = %q / %q, ожидалось %q",
					determiner.branchInput.KimDescription, determiner.subtopicInput.KimDescription,
					tt.wantDescription)
			}
		})
	}
}

func TestDetermineTaskTopicFormSectionWithLeafTopic(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	fixture := newTaskTopicFormFixture(yearID)
	contentAdmin := &taskTopicContent{formData: fixture.data}
	determiner := &taskTopicAI{
		branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "2", Model: "section-model"},
		subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "2.1", Model: "topic-model"},
	}
	service, auditRepo := newTaskTopicService(contentAdmin, determiner)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	suggestion, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
		ExamYearID: yearID, StatementMD: "Решите уравнение x + 1 = 3",
	})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if suggestion.TopicID != fixture.branchNoChildrenID || suggestion.Code != "2.1" ||
		suggestion.Title != "Уравнения" || suggestion.Model != "topic-model" ||
		suggestion.KimNumberID != nil || suggestion.KimNumber != 0 {
		t.Fatalf("предложение = %+v", suggestion)
	}
	if determiner.branchCalls != 1 || determiner.subtopicCalls != 1 {
		t.Fatalf("вызовы AI: branch=%d subtopic=%d", determiner.branchCalls, determiner.subtopicCalls)
	}
	if determiner.subtopicInput.SectionCode != "2" || determiner.subtopicInput.SectionTitle != "Алгебра" ||
		len(determiner.subtopicInput.Candidates) != 1 ||
		determiner.subtopicInput.Candidates[0].Code != "2.1" ||
		determiner.subtopicInput.Candidates[0].ParentContext != "2 Алгебра" {
		t.Fatalf("вход второго шага = %+v", determiner.subtopicInput)
	}
	if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"section_code":"2"`) ||
		!strings.Contains(string(auditRepo.entries[0].After), `"code":"2.1"`) {
		t.Fatalf("аудит = %+v", auditRepo.entries)
	}
}

func TestDetermineTaskTopicFormChoosesKimByLLM(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	fixture := newTaskTopicFormFixture(yearID)
	kim1 := uuid.Must(uuid.NewV7())
	kim12 := uuid.Must(uuid.NewV7())
	kim20 := uuid.Must(uuid.NewV7())
	contentAdmin := &taskTopicContent{
		formData: fixture.data,
		branches: []content.TopicFopBranch{
			{
				ContentCode: "146.4.3.4",
				KimNumbers: []content.TopicKimNumber{
					{KimNumberID: kim1, Number: 1}, {KimNumberID: kim12, Number: 12, Description: "Проверяет формулы"},
				},
				Nodes: []content.TopicFopBranchNode{
					{Depth: 0, Text: "Буквенные выражения"},
					{Depth: 1, Text: "Применение букв для записи выражений"},
				},
			},
			{
				ContentCode: "146.5.2.2",
				KimNumbers: []content.TopicKimNumber{
					{KimNumberID: kim1, Number: 1}, {KimNumberID: kim12, Number: 12, Description: "Проверяет формулы"},
					{KimNumberID: kim20, Number: 20, Description: "Проверяет вычисления по формулам"},
				},
				Nodes: []content.TopicFopBranchNode{
					{Depth: 0, Text: "Алгебраические выражения"},
					{Depth: 1, Text: "Вычисления по формулам"},
				},
			},
		},
	}
	determiner := &taskTopicAI{
		branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "section-model"},
		subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "topic-model"},
		kimResult:      &ai.DetermineTaskKimResult{FopCode: "146.5.2.2", KimNumber: 12, Model: "kim-model"},
	}
	service, auditRepo := newTaskTopicService(contentAdmin, determiner)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	suggestion, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
		ExamYearID: yearID, StatementMD: "Найдите площадь квадрата", Options: []string{"4", "8"},
		AnswerDisplay: "4", ReferenceSolutionMD: "S = a^2",
	})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if suggestion.TopicID != fixture.sub2ID || suggestion.KimNumberID == nil ||
		*suggestion.KimNumberID != kim12 || suggestion.KimNumber != 12 || suggestion.Model != "kim-model" {
		t.Fatalf("предложение = %+v", suggestion)
	}
	if determiner.kimCalls != 1 {
		t.Fatalf("вызовов выбора КИМ = %d", determiner.kimCalls)
	}
	kimInput := determiner.kimInput
	if kimInput.Subject != "math" || kimInput.ExamYear != 2026 ||
		kimInput.StatementMD != "Найдите площадь квадрата" || len(kimInput.Options) != 2 ||
		kimInput.AnswerDisplay != "4" || kimInput.ReferenceSolutionMD != "S = a^2" ||
		kimInput.SectionCode != "1" || kimInput.SectionTitle != "Числа" ||
		kimInput.TopicCode != "1.2.2" || kimInput.TopicTitle != "Проценты" ||
		len(kimInput.Branches) != 2 {
		t.Fatalf("вход выбора КИМ = %+v", kimInput)
	}
	if len(kimInput.KimDescriptions) != 3 || kimInput.KimDescriptions[1] != "" ||
		kimInput.KimDescriptions[12] != "Проверяет формулы" ||
		kimInput.KimDescriptions[20] != "Проверяет вычисления по формулам" {
		t.Fatalf("описания кандидатов КИМ = %+v", kimInput.KimDescriptions)
	}
	firstBranch := kimInput.Branches[0]
	if firstBranch.ContentCode != "146.4.3.4" || len(firstBranch.KimNumbers) != 2 ||
		firstBranch.KimNumbers[0] != 1 || firstBranch.KimNumbers[1] != 12 ||
		len(firstBranch.Nodes) != 2 || firstBranch.Nodes[0].Depth != 0 ||
		firstBranch.Nodes[0].Text != "Буквенные выражения" ||
		firstBranch.Nodes[1].Depth != 1 ||
		firstBranch.Nodes[1].Text != "Применение букв для записи выражений" {
		t.Fatalf("первая ветка ФОП = %+v", firstBranch)
	}
	secondBranch := kimInput.Branches[1]
	if secondBranch.ContentCode != "146.5.2.2" || len(secondBranch.KimNumbers) != 3 ||
		secondBranch.KimNumbers[2] != 20 || secondBranch.Nodes[1].Text != "Вычисления по формулам" {
		t.Fatalf("вторая ветка ФОП = %+v", secondBranch)
	}
	if len(auditRepo.entries) != 1 {
		t.Fatalf("записей аудита = %d", len(auditRepo.entries))
	}
	after := string(auditRepo.entries[0].After)
	for _, fragment := range []string{`"kim_number":12`, `"kim_number_id":"` + kim12.String() + `"`, `"model":"kim-model"`} {
		if !strings.Contains(after, fragment) {
			t.Fatalf("в аудите нет %q: %s", fragment, after)
		}
	}
}

func TestDetermineTaskTopicFormAnswerTypeSource(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	fixture := newTaskTopicFormFixture(yearID)
	otherYearID := uuid.Must(uuid.NewV7())
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	newDeterminer := func() *taskTopicAI {
		return &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "section-model"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "topic-model"},
		}
	}

	t.Run("тип из выбранного КИМ extended", func(t *testing.T) {
		formKimID := uuid.Must(uuid.NewV7())
		contentAdmin := &taskTopicContent{
			formData:  fixture.data,
			kimNumber: &content.KimNumber{ID: formKimID, ExamYearID: yearID, Number: 20, AnswerType: content.AnswerTypeExtended},
		}
		determiner := newDeterminer()
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)

		suggestion, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
			ExamYearID: yearID, KimNumberID: &formKimID, StatementMD: "Докажите утверждение",
		})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if suggestion.TopicID != fixture.sub2ID || suggestion.KimNumberID != nil || suggestion.KimNumber != 0 {
			t.Fatalf("предложение = %+v", suggestion)
		}
		if contentAdmin.formAnswerType != content.AnswerTypeExtended ||
			determiner.branchInput.KimAnswerType != "extended" ||
			determiner.subtopicInput.KimAnswerType != "extended" {
			t.Fatalf("тип ответа не передан: form=%q branch=%q subtopic=%q",
				contentAdmin.formAnswerType, determiner.branchInput.KimAnswerType, determiner.subtopicInput.KimAnswerType)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"answer_type":"extended"`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("вид проверки extended без выбранного КИМ", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data}
		determiner := newDeterminer()
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)

		_, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
			ExamYearID: yearID, AnswerKind: "extended", StatementMD: "Докажите утверждение",
		})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if contentAdmin.formAnswerType != content.AnswerTypeExtended ||
			determiner.branchInput.KimAnswerType != "extended" {
			t.Fatalf("тип ответа = %q / %q", contentAdmin.formAnswerType, determiner.branchInput.KimAnswerType)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"answer_type":"extended"`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("вид проверки number без выбранного КИМ даёт short", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data}
		determiner := newDeterminer()
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)

		_, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
			ExamYearID: yearID, AnswerKind: "number", StatementMD: "Найдите значение",
		})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if contentAdmin.formAnswerType != content.AnswerTypeShort ||
			determiner.branchInput.KimAnswerType != "short" {
			t.Fatalf("тип ответа = %q / %q", contentAdmin.formAnswerType, determiner.branchInput.KimAnswerType)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"answer_type":"short"`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("выбранный КИМ другого учебного года отклоняется", func(t *testing.T) {
		formKimID := uuid.Must(uuid.NewV7())
		contentAdmin := &taskTopicContent{
			formData:  fixture.data,
			kimNumber: &content.KimNumber{ID: formKimID, ExamYearID: otherYearID, Number: 20, AnswerType: content.AnswerTypeExtended},
		}
		determiner := &taskTopicAI{}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)

		_, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
			ExamYearID: yearID, KimNumberID: &formKimID, StatementMD: "Условие",
		})
		var validationErr *content.ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "kim_number_id" {
			t.Fatalf("ошибка = %v, ожидалась ошибка валидации kim_number_id", err)
		}
		if determiner.branchCalls != 0 || contentAdmin.formAnswerType != "" {
			t.Fatalf("AI вызван или данные формы запрошены: calls=%d type=%q", determiner.branchCalls, contentAdmin.formAnswerType)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("выбранный КИМ не найден", func(t *testing.T) {
		formKimID := uuid.Must(uuid.NewV7())
		contentAdmin := &taskTopicContent{formData: fixture.data}
		service, _ := newTaskTopicService(contentAdmin, &taskTopicAI{})

		_, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
			ExamYearID: yearID, KimNumberID: &formKimID, StatementMD: "Условие",
		})
		var validationErr *content.ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "kim_number_id" {
			t.Fatalf("ошибка = %v, ожидалась ошибка валидации kim_number_id", err)
		}
	})

	t.Run("ошибка чтения выбранного КИМа", func(t *testing.T) {
		formKimID := uuid.Must(uuid.NewV7())
		contentAdmin := &taskTopicContent{formData: fixture.data, kimNumberErr: errors.New("база недоступна")}
		service, _ := newTaskTopicService(contentAdmin, &taskTopicAI{})

		_, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
			ExamYearID: yearID, KimNumberID: &formKimID, StatementMD: "Условие",
		})
		var validationErr *content.ValidationError
		if err == nil || errors.As(err, &validationErr) {
			t.Fatalf("ошибка = %v, ожидалась системная ошибка", err)
		}
	})
}

func TestDetermineTaskTopicFormFiltersCompatibleTopics(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	fixture := newTaskTopicFormFixture(yearID)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	copyWithCompatible := func(ids ...uuid.UUID) *content.TaskTopicFormData {
		copied := *fixture.data
		copied.CompatibleTopicIDs = make(map[uuid.UUID]struct{}, len(ids))
		for _, id := range ids {
			copied.CompatibleTopicIDs[id] = struct{}{}
		}
		return &copied
	}

	t.Run("раздел без совместимых тем не передаётся модели", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: copyWithCompatible(fixture.sub2ID)}
		determiner := &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "section-model"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "topic-model"},
		}
		service, _ := newTaskTopicService(contentAdmin, determiner)

		suggestion, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
			ExamYearID: yearID, StatementMD: "Условие",
		})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if suggestion.TopicID != fixture.sub2ID {
			t.Fatalf("предложение = %+v", suggestion)
		}
		if len(determiner.branchInput.Candidates) != 1 || determiner.branchInput.Candidates[0].Code != "1" {
			t.Fatalf("разделы для модели = %+v", determiner.branchInput.Candidates)
		}
		if len(determiner.subtopicInput.Candidates) != 1 || determiner.subtopicInput.Candidates[0].Code != "1.2.2" {
			t.Fatalf("листья для модели = %+v", determiner.subtopicInput.Candidates)
		}
	})

	t.Run("лист без подтем остаётся кандидатом своего раздела", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: copyWithCompatible(fixture.branchNoChildrenID)}
		determiner := &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "2", Model: "section-model"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "2.1", Model: "topic-model"},
		}
		service, _ := newTaskTopicService(contentAdmin, determiner)

		suggestion, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
			ExamYearID: yearID, StatementMD: "Условие",
		})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if suggestion.TopicID != fixture.branchNoChildrenID {
			t.Fatalf("предложение = %+v", suggestion)
		}
		if len(determiner.branchInput.Candidates) != 1 || determiner.branchInput.Candidates[0].Code != "2" {
			t.Fatalf("разделы для модели = %+v", determiner.branchInput.Candidates)
		}
		if len(determiner.subtopicInput.Candidates) != 1 || determiner.subtopicInput.Candidates[0].Code != "2.1" {
			t.Fatalf("листья для модели = %+v", determiner.subtopicInput.Candidates)
		}
	})

	t.Run("нет листьев для типа ответа", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: copyWithCompatible()}
		determiner := &taskTopicAI{}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)

		_, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
			ExamYearID: yearID, AnswerKind: "extended", StatementMD: "Условие",
		})
		if !errors.Is(err, ErrNoCompatibleTopics) {
			t.Fatalf("ошибка = %v, ожидалась ErrNoCompatibleTopics", err)
		}
		if !strings.Contains(err.Error(), "развёрнутый ответ") {
			t.Fatalf("в ошибке нет типа ответа: %v", err)
		}
		if determiner.branchCalls != 0 {
			t.Fatalf("модель вызвана %d раз", determiner.branchCalls)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"answer_type":"extended"`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})
}

func TestDetermineTaskTopicFormFiltersKimBranchesByAnswerType(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	fixture := newTaskTopicFormFixture(yearID)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	shortKimID := uuid.Must(uuid.NewV7())
	emptyKimID := uuid.Must(uuid.NewV7())
	extendedKimID := uuid.Must(uuid.NewV7())
	extended20ID := uuid.Must(uuid.NewV7())

	branches := []content.TopicFopBranch{
		{
			ContentCode: "146.1.1.1",
			KimNumbers: []content.TopicKimNumber{
				{KimNumberID: shortKimID, Number: 1, AnswerType: content.AnswerTypeShort},
			},
			Nodes: []content.TopicFopBranchNode{{Depth: 0, Text: "Только краткий"}},
		},
		{
			ContentCode: "146.5.2.2",
			KimNumbers: []content.TopicKimNumber{
				{KimNumberID: shortKimID, Number: 1, AnswerType: content.AnswerTypeShort},
				{KimNumberID: extendedKimID, Number: 12, AnswerType: content.AnswerTypeExtended},
				{KimNumberID: emptyKimID, Number: 13, AnswerType: ""},
			},
			Nodes: []content.TopicFopBranchNode{{Depth: 0, Text: "Алгебраические выражения"}},
		},
		{
			ContentCode: "146.4.3.4",
			KimNumbers: []content.TopicKimNumber{
				{KimNumberID: extended20ID, Number: 20, AnswerType: content.AnswerTypeExtended},
			},
			Nodes: []content.TopicFopBranchNode{{Depth: 0, Text: "Доказательства"}},
		},
	}

	t.Run("модель получает только совместимые ветки и номера", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data, branches: branches}
		determiner := &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "m1"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "m2"},
			kimResult:      &ai.DetermineTaskKimResult{FopCode: "146.5.2.2", KimNumber: 12, Model: "m3"},
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)

		suggestion, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
			ExamYearID: yearID, AnswerKind: "extended", StatementMD: "Докажите утверждение",
		})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if suggestion.KimNumberID == nil || *suggestion.KimNumberID != extendedKimID || suggestion.KimNumber != 12 {
			t.Fatalf("предложение = %+v", suggestion)
		}
		if determiner.branchInput.KimAnswerType != "extended" ||
			determiner.subtopicInput.KimAnswerType != "extended" ||
			determiner.kimInput.KimAnswerType != "extended" {
			t.Fatalf("тип ответа AI-входов = %q / %q / %q",
				determiner.branchInput.KimAnswerType, determiner.subtopicInput.KimAnswerType, determiner.kimInput.KimAnswerType)
		}
		if len(determiner.kimInput.Branches) != 2 {
			t.Fatalf("ветки для модели = %+v", determiner.kimInput.Branches)
		}
		first := determiner.kimInput.Branches[0]
		if first.ContentCode != "146.5.2.2" || len(first.KimNumbers) != 1 || first.KimNumbers[0] != 12 {
			t.Fatalf("первая ветка = %+v", first)
		}
		second := determiner.kimInput.Branches[1]
		if second.ContentCode != "146.4.3.4" || len(second.KimNumbers) != 1 || second.KimNumbers[0] != 20 {
			t.Fatalf("вторая ветка = %+v", second)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"answer_type":"extended"`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("модель вернула отфильтрованный КИМ другого типа", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data, branches: branches}
		determiner := &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "m1"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "m2"},
			kimResult:      &ai.DetermineTaskKimResult{FopCode: "146.5.2.2", KimNumber: 13, Model: "m3"},
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)

		_, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
			ExamYearID: yearID, AnswerKind: "extended", StatementMD: "Докажите утверждение",
		})
		if !errors.Is(err, ErrInvalidKimSuggestion) {
			t.Fatalf("ошибка = %v, ожидалась ErrInvalidKimSuggestion", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})
}

func TestDetermineTaskTopicFormKeepsSelectedKimWithoutCompatibleBranches(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	fixture := newTaskTopicFormFixture(yearID)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	formKimID := uuid.Must(uuid.NewV7())
	shortKimID := uuid.Must(uuid.NewV7())
	contentAdmin := &taskTopicContent{
		formData:  fixture.data,
		kimNumber: &content.KimNumber{ID: formKimID, ExamYearID: yearID, Number: 20, AnswerType: content.AnswerTypeExtended},
		branches: []content.TopicFopBranch{{
			ContentCode: "1.2.2",
			KimNumbers: []content.TopicKimNumber{
				{KimNumberID: shortKimID, Number: 1, AnswerType: content.AnswerTypeShort},
			},
			Nodes: []content.TopicFopBranchNode{{Depth: 0, Text: "Только краткий"}},
		}},
		kimLinked: func(kimNumberID, topicID uuid.UUID) bool {
			return kimNumberID == formKimID && topicID == fixture.sub2ID
		},
	}
	determiner := &taskTopicAI{
		branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "section-model"},
		subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "topic-model"},
	}
	service, auditRepo := newTaskTopicService(contentAdmin, determiner)

	suggestion, err := service.DetermineTaskTopicForm(context.Background(), actor, TaskTopicFormInput{
		ExamYearID: yearID, KimNumberID: &formKimID, StatementMD: "Докажите утверждение",
	})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if suggestion.TopicID != fixture.sub2ID || suggestion.KimNumberID != nil || suggestion.KimNumber != 0 {
		t.Fatalf("предложение = %+v", suggestion)
	}
	if determiner.kimCalls != 0 {
		t.Fatalf("выбор КИМ моделью вызван %d раз", determiner.kimCalls)
	}
	if contentAdmin.linkCalls != 1 {
		t.Fatalf("проверок связи = %d", contentAdmin.linkCalls)
	}
	after := string(auditRepo.entries[0].After)
	if !strings.Contains(after, `"answer_type":"extended"`) || strings.Contains(after, `"kim_number_id"`) {
		t.Fatalf("аудит = %s", after)
	}
}

func TestDetermineTaskTopicFormKimSelectionErrors(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	fixture := newTaskTopicFormFixture(yearID)
	candidates := []content.TopicFopBranch{{
		ContentCode: "146.5.2.2",
		KimNumbers: []content.TopicKimNumber{
			{KimNumberID: uuid.Must(uuid.NewV7()), Number: 1},
			{KimNumberID: uuid.Must(uuid.NewV7()), Number: 12},
		},
		Nodes: []content.TopicFopBranchNode{{Depth: 0, Text: "Алгебраические выражения"}},
	}}

	t.Run("модель вернула номер вне списка", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data, branches: candidates}
		determiner := &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "m1"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "m2"},
			kimResult:      &ai.DetermineTaskKimResult{FopCode: "146.5.2.2", KimNumber: 99, Model: "m3"},
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)
		_, err := service.DetermineTaskTopicForm(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
		if !errors.Is(err, ErrInvalidKimSuggestion) {
			t.Fatalf("ошибка = %v, ожидалась ErrInvalidKimSuggestion", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("модель вернула ветку ФОП вне списка", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data, branches: candidates}
		determiner := &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "m1"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "m2"},
			kimResult:      &ai.DetermineTaskKimResult{FopCode: "9.9.9", KimNumber: 12, Model: "m3"},
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)
		_, err := service.DetermineTaskTopicForm(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
		if !errors.Is(err, ErrInvalidKimSuggestion) {
			t.Fatalf("ошибка = %v, ожидалась ErrInvalidKimSuggestion", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("модель вернула КИМ не из ветки", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data, branches: candidates}
		determiner := &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "m1"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "m2"},
			kimResult:      &ai.DetermineTaskKimResult{FopCode: "146.5.2.2", KimNumber: 20, Model: "m3"},
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)
		_, err := service.DetermineTaskTopicForm(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
		if !errors.Is(err, ErrInvalidKimSuggestion) {
			t.Fatalf("ошибка = %v, ожидалась ErrInvalidKimSuggestion", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("ошибка AI при выборе КИМ", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data, branches: candidates}
		determiner := &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "m1"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "m2"},
			kimErr:         ai.ErrDisabled,
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)
		_, err := service.DetermineTaskTopicForm(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
		if !errors.Is(err, ai.ErrDisabled) {
			t.Fatalf("ошибка = %v, ожидалась ai.ErrDisabled", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})
}

func TestDetermineTaskTopicFormRetriesUnlinkedTopic(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	fixture := newTaskTopicFormFixture(yearID)
	kimID := uuid.Must(uuid.NewV7())
	branches := []content.TopicFopBranch{{
		ContentCode: "1.2.2",
		KimNumbers:  []content.TopicKimNumber{{KimNumberID: kimID, Number: 18}},
		Nodes:       []content.TopicFopBranchNode{{Depth: 0, Text: "Целевой узел"}},
	}}

	t.Run("повтор без неподходящей темы", func(t *testing.T) {
		contentAdmin := &taskTopicContent{
			formData: fixture.data,
			branches: branches,
			kimLinked: func(_, topicID uuid.UUID) bool {
				return topicID == fixture.sub1ID
			},
		}
		determiner := &taskTopicAI{
			branchResult: &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "section-model"},
			subtopicResults: []*ai.DetermineTaskTopicResult{
				{TopicCode: "1.2.2", Model: "topic-model-1"},
				{TopicCode: "1.2.1", Model: "topic-model-2"},
			},
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)

		suggestion, err := service.DetermineTaskTopicForm(context.Background(),
			Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if suggestion.TopicID != fixture.sub1ID || suggestion.Code != "1.2.1" ||
			suggestion.Model != "topic-model-2" || suggestion.KimNumberID == nil ||
			*suggestion.KimNumberID != kimID || suggestion.KimNumber != 18 {
			t.Fatalf("предложение = %+v", suggestion)
		}
		if determiner.branchCalls != 2 || determiner.subtopicCalls != 2 || contentAdmin.linkCalls != 2 {
			t.Fatalf("вызовы: branch=%d subtopic=%d link=%d",
				determiner.branchCalls, determiner.subtopicCalls, contentAdmin.linkCalls)
		}
		firstLeaves := determiner.subtopicInputs[0].Candidates
		if len(firstLeaves) != 2 || firstLeaves[0].Code != "1.2.1" || firstLeaves[1].Code != "1.2.2" {
			t.Fatalf("кандидаты первой попытки = %+v", firstLeaves)
		}
		secondLeaves := determiner.subtopicInputs[1].Candidates
		if len(secondLeaves) != 1 || secondLeaves[0].Code != "1.2.1" {
			t.Fatalf("кандидаты второй попытки = %+v", secondLeaves)
		}
		if len(auditRepo.entries) != 1 {
			t.Fatalf("записей аудита = %d", len(auditRepo.entries))
		}
		after := string(auditRepo.entries[0].After)
		for _, fragment := range []string{`"success":true`, `"code":"1.2.1"`, `"retries":1`} {
			if !strings.Contains(after, fragment) {
				t.Fatalf("в аудите нет %q: %s", fragment, after)
			}
		}
	})

	t.Run("ветки ФОП без КИМ: проверяется выбранный в форме КИМ", func(t *testing.T) {
		formKimID := uuid.Must(uuid.NewV7())
		contentAdmin := &taskTopicContent{
			formData:  fixture.data,
			kimNumber: &content.KimNumber{ID: formKimID, ExamYearID: yearID, Number: 18, AnswerType: content.AnswerTypeShort},
			kimLinked: func(kimNumberID, topicID uuid.UUID) bool {
				return kimNumberID == formKimID && topicID == fixture.sub1ID
			},
		}
		determiner := &taskTopicAI{
			branchResult: &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "section-model"},
			subtopicResults: []*ai.DetermineTaskTopicResult{
				{TopicCode: "1.2.2", Model: "topic-model-1"},
				{TopicCode: "1.2.1", Model: "topic-model-2"},
			},
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)

		suggestion, err := service.DetermineTaskTopicForm(context.Background(),
			Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, KimNumberID: &formKimID, StatementMD: "Условие"})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if suggestion.TopicID != fixture.sub1ID || suggestion.Code != "1.2.1" ||
			suggestion.KimNumberID != nil || suggestion.KimNumber != 0 {
			t.Fatalf("предложение = %+v", suggestion)
		}
		if determiner.branchCalls != 2 || determiner.subtopicCalls != 2 || contentAdmin.linkCalls != 2 {
			t.Fatalf("вызовы: branch=%d subtopic=%d link=%d",
				determiner.branchCalls, determiner.subtopicCalls, contentAdmin.linkCalls)
		}
		secondLeaves := determiner.subtopicInputs[1].Candidates
		if len(secondLeaves) != 1 || secondLeaves[0].Code != "1.2.1" {
			t.Fatalf("кандидаты второй попытки = %+v", secondLeaves)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"retries":1`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("не более двух повторов", func(t *testing.T) {
		contentAdmin := &taskTopicContent{
			formData: fixture.data,
			branches: branches,
			kimLinked: func(_, _ uuid.UUID) bool {
				return false
			},
		}
		determiner := &taskTopicAI{
			branchResults: []*ai.DetermineTaskTopicResult{
				{TopicCode: "1", Model: "section-model-1"},
				{TopicCode: "1", Model: "section-model-2"},
				{TopicCode: "2", Model: "section-model-3"},
			},
			subtopicResults: []*ai.DetermineTaskTopicResult{
				{TopicCode: "1.2.2", Model: "topic-model-1"},
				{TopicCode: "1.2.1", Model: "topic-model-2"},
				{TopicCode: "2.1", Model: "topic-model-3"},
			},
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)

		_, err := service.DetermineTaskTopicForm(context.Background(),
			Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
		if !errors.Is(err, ErrTopicNotLinkedToKim) {
			t.Fatalf("ошибка = %v, ожидалась ErrTopicNotLinkedToKim", err)
		}
		if !strings.Contains(err.Error(), "тема не связана с выбранным номером КИМ") {
			t.Fatalf("текст ошибки = %v", err)
		}
		if determiner.branchCalls != 3 || determiner.subtopicCalls != 3 || contentAdmin.linkCalls != 3 {
			t.Fatalf("вызовы: branch=%d subtopic=%d link=%d",
				determiner.branchCalls, determiner.subtopicCalls, contentAdmin.linkCalls)
		}
		thirdSections := determiner.branchInputs[2].Candidates
		if len(thirdSections) != 1 || thirdSections[0].Code != "2" {
			t.Fatalf("кандидаты третьего раздела = %+v", thirdSections)
		}
		thirdLeaves := determiner.subtopicInputs[2].Candidates
		if len(thirdLeaves) != 1 || thirdLeaves[0].Code != "2.1" {
			t.Fatalf("кандидаты третьей попытки = %+v", thirdLeaves)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) ||
			!strings.Contains(string(auditRepo.entries[0].After), `"retries":2`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("ошибка проверки связи", func(t *testing.T) {
		contentAdmin := &taskTopicContent{
			formData: fixture.data,
			branches: branches,
			linkErr:  errors.New("база недоступна"),
		}
		determiner := &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "m1"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "m2"},
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)

		_, err := service.DetermineTaskTopicForm(context.Background(),
			Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
		if err == nil || errors.Is(err, ErrTopicNotLinkedToKim) {
			t.Fatalf("ошибка = %v, ожидалась ошибка проверки связи", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})
}

func TestDetermineTaskTopicFormErrors(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	fixture := newTaskTopicFormFixture(yearID)

	t.Run("неизвестный раздел", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data}
		determiner := &taskTopicAI{branchResult: &ai.DetermineTaskTopicResult{TopicCode: "9.9", Model: "m"}}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)
		_, err := service.DetermineTaskTopicForm(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
		if !errors.Is(err, ErrInvalidTopicSuggestion) {
			t.Fatalf("ошибка = %v, ожидалась ErrInvalidTopicSuggestion", err)
		}
		if determiner.subtopicCalls != 0 || len(auditRepo.entries) != 1 ||
			!strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("вызовы=%d аудит=%+v", determiner.subtopicCalls, auditRepo.entries)
		}
	})

	t.Run("неизвестная подтема", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data}
		determiner := &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "m1"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "9.9.9", Model: "m2"},
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)
		_, err := service.DetermineTaskTopicForm(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
		if !errors.Is(err, ErrInvalidTopicSuggestion) {
			t.Fatalf("ошибка = %v, ожидалась ErrInvalidTopicSuggestion", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("пустой каталог", func(t *testing.T) {
		empty := *fixture.data
		empty.Topics = nil
		contentAdmin := &taskTopicContent{formData: &empty}
		determiner := &taskTopicAI{}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)
		_, err := service.DetermineTaskTopicForm(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
		if !errors.Is(err, ErrEmptyTopicCatalog) {
			t.Fatalf("ошибка = %v, ожидалась ErrEmptyTopicCatalog", err)
		}
		if determiner.branchCalls != 0 || len(auditRepo.entries) != 1 {
			t.Fatalf("вызовы=%d аудит=%+v", determiner.branchCalls, auditRepo.entries)
		}
	})

	t.Run("нет совместимых тем", func(t *testing.T) {
		empty := *fixture.data
		empty.Topics = []content.Topic{{ID: fixture.sectionID, ExamID: empty.Exam.ID, Code: "1", Title: "Числа", NodeType: content.NodeSection}}
		contentAdmin := &taskTopicContent{formData: &empty}
		determiner := &taskTopicAI{branchResult: &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "m"}}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)
		_, err := service.DetermineTaskTopicForm(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
		if !errors.Is(err, ErrNoCompatibleTopics) {
			t.Fatalf("ошибка = %v, ожидалась ErrNoCompatibleTopics", err)
		}
		if !strings.Contains(err.Error(), "краткий ответ") {
			t.Fatalf("в ошибке нет типа ответа: %v", err)
		}
		if determiner.branchCalls != 0 || determiner.subtopicCalls != 0 || len(auditRepo.entries) != 1 {
			t.Fatalf("вызовы=%d/%d аудит=%+v", determiner.branchCalls, determiner.subtopicCalls, auditRepo.entries)
		}
	})

	t.Run("пустое условие", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data}
		determiner := &taskTopicAI{}
		service, _ := newTaskTopicService(contentAdmin, determiner)
		_, err := service.DetermineTaskTopicForm(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "   "})
		var validationErr *content.ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "statement_md" {
			t.Fatalf("ошибка = %v, ожидалась ошибка валидации statement_md", err)
		}
		if determiner.branchCalls != 0 {
			t.Fatalf("AI вызван при пустом условии: %d", determiner.branchCalls)
		}
	})

	t.Run("ошибка AI", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data}
		determiner := &taskTopicAI{branchErr: ai.ErrDisabled}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)
		_, err := service.DetermineTaskTopicForm(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
		if !errors.Is(err, ai.ErrDisabled) {
			t.Fatalf("ошибка = %v, ожидалась ai.ErrDisabled", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("ошибка поиска веток ФОП", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data, branchErr: errors.New("база недоступна")}
		determiner := &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "m1"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "m2"},
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)
		_, err := service.DetermineTaskTopicForm(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist},
			TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
		if err == nil || errors.Is(err, ErrInvalidTopicSuggestion) {
			t.Fatalf("ошибка = %v, ожидалась ошибка поиска КИМ", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("роли без доступа", func(t *testing.T) {
		for _, role := range []auth.Role{auth.RoleStudent, auth.RoleParent} {
			contentAdmin := &taskTopicContent{formData: fixture.data}
			determiner := &taskTopicAI{}
			service, auditRepo := newTaskTopicService(contentAdmin, determiner)
			_, err := service.DetermineTaskTopicForm(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: role},
				TaskTopicFormInput{ExamYearID: yearID, StatementMD: "Условие"})
			if !errors.Is(err, ErrForbidden) {
				t.Fatalf("%s: ошибка = %v, ожидалась ErrForbidden", role, err)
			}
			if determiner.branchCalls != 0 || len(auditRepo.entries) != 0 {
				t.Fatalf("%s: запрещённая операция оставила следы", role)
			}
		}
	})
}

func TestDetermineTaskTopicFormHandler(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	fixture := newTaskTopicFormFixture(yearID)
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "s@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	validBody := `{"exam_year_id":"` + yearID.String() + `","statement_md":"Найдите 20% от 40","options":["8","10"],"answer_display":"8","reference_solution_md":"40 * 0.2 = 8"}`

	t.Run("успешное определение", func(t *testing.T) {
		kimID := uuid.Must(uuid.NewV7())
		contentAdmin := &taskTopicContent{
			formData: fixture.data,
			branches: []content.TopicFopBranch{{
				ContentCode: "1.2.2", KimNumbers: []content.TopicKimNumber{{KimNumberID: kimID, Number: 18}},
				Nodes: []content.TopicFopBranchNode{{Depth: 0, Text: "Целевой узел"}},
			}},
		}
		determiner := &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "section-model"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "sub-model"},
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/tasks/determine-topic", validBody)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body determineTaskTopicResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.TopicID != fixture.sub2ID || body.Code != "1.2.2" || body.Title != "Проценты" || body.Model != "sub-model" ||
			body.KimNumberID == nil || *body.KimNumberID != kimID || body.KimNumber != 18 {
			t.Fatalf("ответ = %+v", body)
		}
		if len(auditRepo.entries) != 1 || auditRepo.entries[0].ActorID != methodist.ID {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("успешное определение с уже выбранным КИМ", func(t *testing.T) {
		formKimID := uuid.Must(uuid.NewV7())
		contentAdmin := &taskTopicContent{
			formData:  fixture.data,
			kimNumber: &content.KimNumber{ID: formKimID, ExamYearID: yearID, Number: 18, AnswerType: content.AnswerTypeShort},
			kimLinked: func(kimNumberID, topicID uuid.UUID) bool {
				return kimNumberID == formKimID && topicID == fixture.sub1ID
			},
		}
		determiner := &taskTopicAI{
			branchResult: &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "section-model"},
			subtopicResults: []*ai.DetermineTaskTopicResult{
				{TopicCode: "1.2.2", Model: "topic-model-1"},
				{TopicCode: "1.2.1", Model: "topic-model-2"},
			},
		}
		service, _ := newTaskTopicService(contentAdmin, determiner)
		router := newAdminRouter(methodist, contentAdmin, service)
		body := `{"exam_year_id":"` + yearID.String() + `","kim_number_id":"` + formKimID.String() +
			`","statement_md":"Найдите 20% от 40"}`

		rec := perform(t, router, http.MethodPost, "/api/admin/tasks/determine-topic", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var response determineTaskTopicResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if response.TopicID != fixture.sub1ID || response.Code != "1.2.1" ||
			response.KimNumberID != nil || response.KimNumber != 0 {
			t.Fatalf("ответ = %+v", response)
		}
	})

	t.Run("answer_kind передаётся в сервис", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data}
		determiner := &taskTopicAI{
			branchResult:   &ai.DetermineTaskTopicResult{TopicCode: "1", Model: "section-model"},
			subtopicResult: &ai.DetermineTaskTopicResult{TopicCode: "1.2.2", Model: "topic-model"},
		}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)
		router := newAdminRouter(methodist, contentAdmin, service)
		body := `{"exam_year_id":"` + yearID.String() + `","answer_kind":"extended","statement_md":"Докажите утверждение"}`

		rec := perform(t, router, http.MethodPost, "/api/admin/tasks/determine-topic", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.formAnswerType != content.AnswerTypeExtended ||
			determiner.branchInput.KimAnswerType != "extended" {
			t.Fatalf("тип ответа = %q / %q", contentAdmin.formAnswerType, determiner.branchInput.KimAnswerType)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"answer_type":"extended"`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("выбранный КИМ другого учебного года", func(t *testing.T) {
		formKimID := uuid.Must(uuid.NewV7())
		contentAdmin := &taskTopicContent{
			formData:  fixture.data,
			kimNumber: &content.KimNumber{ID: formKimID, ExamYearID: uuid.Must(uuid.NewV7()), Number: 18, AnswerType: content.AnswerTypeShort},
		}
		determiner := &taskTopicAI{}
		service, _ := newTaskTopicService(contentAdmin, determiner)
		router := newAdminRouter(methodist, contentAdmin, service)
		body := `{"exam_year_id":"` + yearID.String() + `","kim_number_id":"` + formKimID.String() + `","statement_md":"Условие"}`

		rec := perform(t, router, http.MethodPost, "/api/admin/tasks/determine-topic", body)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "kim_number_id") {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if determiner.branchCalls != 0 {
			t.Fatal("AI вызван при чужом учебном годе КИМа")
		}
	})

	t.Run("нет совместимых тем", func(t *testing.T) {
		filtered := *fixture.data
		filtered.CompatibleTopicIDs = map[uuid.UUID]struct{}{}
		contentAdmin := &taskTopicContent{formData: &filtered}
		determiner := &taskTopicAI{}
		service, _ := newTaskTopicService(contentAdmin, determiner)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/tasks/determine-topic", validBody)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "no_compatible_topics") {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if determiner.branchCalls != 0 {
			t.Fatal("AI вызван при отсутствии совместимых тем")
		}
	})

	t.Run("роль без доступа", func(t *testing.T) {
		contentAdmin := &taskTopicContent{formData: fixture.data}
		determiner := &taskTopicAI{}
		service, auditRepo := newTaskTopicService(contentAdmin, determiner)
		router := newAdminRouter(student, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/tasks/determine-topic", validBody)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if determiner.branchCalls != 0 || len(auditRepo.entries) != 0 {
			t.Fatal("запрещённый запрос оставил следы")
		}
	})

	t.Run("валидация входа", func(t *testing.T) {
		tests := []struct {
			name      string
			body      string
			wantField string
		}{
			{name: "нет года", body: `{"statement_md":"Условие"}`, wantField: "exam_year_id"},
			{name: "некорректный год", body: `{"exam_year_id":"bad","statement_md":"Условие"}`, wantField: "exam_year_id"},
			{name: "некорректный КИМ", body: `{"exam_year_id":"` + yearID.String() + `","kim_number_id":"bad","statement_md":"Условие"}`, wantField: "kim_number_id"},
			{name: "пустое условие", body: `{"exam_year_id":"` + yearID.String() + `","statement_md":"   "}`, wantField: "statement_md"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				contentAdmin := &taskTopicContent{formData: fixture.data}
				determiner := &taskTopicAI{}
				service, auditRepo := newTaskTopicService(contentAdmin, determiner)
				router := newAdminRouter(methodist, contentAdmin, service)

				rec := perform(t, router, http.MethodPost, "/api/admin/tasks/determine-topic", tt.body)
				if rec.Code != http.StatusUnprocessableEntity {
					t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
				}
				if !strings.Contains(rec.Body.String(), tt.wantField) {
					t.Fatalf("нет ошибки поля %s: %s", tt.wantField, rec.Body.String())
				}
				if determiner.branchCalls != 0 || len(auditRepo.entries) != 0 {
					t.Fatal("невалидный запрос оставил следы")
				}
			})
		}
	})

	t.Run("ошибки определения", func(t *testing.T) {
		empty := *fixture.data
		empty.Topics = nil
		tests := []struct {
			name       string
			content    *taskTopicContent
			determiner *taskTopicAI
			wantStatus int
		}{
			{
				name: "пустой каталог", content: &taskTopicContent{formData: &empty},
				determiner: &taskTopicAI{}, wantStatus: http.StatusUnprocessableEntity,
			},
			{
				name: "AI отключён", content: &taskTopicContent{formData: fixture.data},
				determiner: &taskTopicAI{branchErr: ai.ErrDisabled}, wantStatus: http.StatusServiceUnavailable,
			},
			{
				name: "неизвестный код", content: &taskTopicContent{formData: fixture.data},
				determiner: &taskTopicAI{branchResult: &ai.DetermineTaskTopicResult{TopicCode: "9.9"}},
				wantStatus: http.StatusUnprocessableEntity,
			},
			{
				name: "тема не связана с выбранным номером КИМ",
				content: &taskTopicContent{
					formData: fixture.data,
					branches: []content.TopicFopBranch{{
						ContentCode: "1.2.2",
						KimNumbers: []content.TopicKimNumber{
							{KimNumberID: uuid.Must(uuid.NewV7()), Number: 18},
						},
						Nodes: []content.TopicFopBranchNode{{Depth: 0, Text: "Целевой узел"}},
					}},
					kimLinked: func(_, _ uuid.UUID) bool { return false },
				},
				determiner: &taskTopicAI{
					branchResults: []*ai.DetermineTaskTopicResult{
						{TopicCode: "1"}, {TopicCode: "1"}, {TopicCode: "2"},
					},
					subtopicResults: []*ai.DetermineTaskTopicResult{
						{TopicCode: "1.2.2"}, {TopicCode: "1.2.1"}, {TopicCode: "2.1"},
					},
				},
				wantStatus: http.StatusUnprocessableEntity,
			},
			{
				name: "год не найден", content: &taskTopicContent{formDataErr: content.ErrNotFound},
				determiner: &taskTopicAI{}, wantStatus: http.StatusNotFound,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				service, _ := newTaskTopicService(tt.content, tt.determiner)
				router := newAdminRouter(methodist, tt.content, service)
				rec := perform(t, router, http.MethodPost, "/api/admin/tasks/determine-topic", validBody)
				if rec.Code != tt.wantStatus {
					t.Fatalf("статус = %d, ожидался %d, тело = %s", rec.Code, tt.wantStatus, rec.Body.String())
				}
			})
		}
	})
}

func TestTaskTopicHandlers(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	admin := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "a@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "s@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	taskID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	candidate := content.TaskTopicCandidate{
		ID: topicID, Code: "1.2.3", Title: "Дроби", NodeType: content.NodeSubtopic,
		ParentContext: "1 Числа / 1.2 Обыкновенные дроби",
	}

	newRouter := func(user *auth.User, contentAdmin ContentAdmin, determiner TaskTopicDeterminer) (*Service, *fakeAuditRepo, *gin.Engine) {
		service, repo := newTaskTopicService(contentAdmin, determiner)
		return service, repo, newAdminRouter(user, contentAdmin, service)
	}

	t.Run("определение темы методистом и администратором", func(t *testing.T) {
		for _, user := range []*auth.User{methodist, admin} {
			contentAdmin := &taskTopicContent{
				data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), candidate),
			}
			_, auditRepo, router := newRouter(user, contentAdmin, &taskTopicAI{
				result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3", Model: "test-model"},
			})
			rec := perform(t, router, http.MethodPost, "/api/admin/tasks/"+taskID.String()+"/determine-topic", "")
			if rec.Code != http.StatusOK {
				t.Fatalf("%s: статус = %d, тело = %s", user.Role, rec.Code, rec.Body.String())
			}
			var body determineTaskTopicResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("ответ не JSON: %v", err)
			}
			if body.TopicID != topicID || body.Code != "1.2.3" || body.Title != "Дроби" || body.Model != "test-model" {
				t.Fatalf("ответ = %+v", body)
			}
			if len(auditRepo.entries) != 1 {
				t.Fatalf("записей аудита = %d", len(auditRepo.entries))
			}
		}
	})

	t.Run("роли без доступа отклоняются", func(t *testing.T) {
		contentAdmin := &taskTopicContent{
			data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), candidate),
		}
		_, _, router := newRouter(student, contentAdmin, &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3"}})

		if rec := perform(t, router, http.MethodPost, "/api/admin/tasks/"+taskID.String()+"/determine-topic", ""); rec.Code != http.StatusForbidden {
			t.Fatalf("определение: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		body := `{"topic_id":"` + topicID.String() + `"}`
		if rec := perform(t, router, http.MethodPut, "/api/admin/tasks/"+taskID.String()+"/topic", body); rec.Code != http.StatusForbidden {
			t.Fatalf("принятие: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("валидация topic_id", func(t *testing.T) {
		contentAdmin := &taskTopicContent{}
		_, _, router := newRouter(methodist, contentAdmin, nil)

		for _, body := range []string{`{}`, `{"topic_id":"   "}`, `{"topic_id":"not-a-uuid"}`} {
			rec := perform(t, router, http.MethodPut, "/api/admin/tasks/"+taskID.String()+"/topic", body)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("тело %s: статус = %d, ответ = %s", body, rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "topic_id") {
				t.Fatalf("нет ошибки поля topic_id: %s", rec.Body.String())
			}
		}
		if contentAdmin.setCalls != 0 {
			t.Fatalf("при ошибке валидации content вызван %d раз", contentAdmin.setCalls)
		}
	})

	t.Run("принятие темы возвращает обновлённое задание", func(t *testing.T) {
		updated := &content.Task{
			ID: taskID, TopicID: &topicID, TopicIsSubtopic: true, HasKimSubtopics: true,
			Status: content.StatusPublished, Version: 3,
		}
		contentAdmin := &taskTopicContent{setTask: updated}
		_, auditRepo, router := newRouter(methodist, contentAdmin, nil)

		rec := perform(t, router, http.MethodPut, "/api/admin/tasks/"+taskID.String()+"/topic",
			`{"topic_id":"`+topicID.String()+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body taskResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.ID != taskID || body.TopicID == nil || *body.TopicID != topicID ||
			!body.TopicIsSubtopic || !body.HasKimSubtopics || body.Version != 3 {
			t.Fatalf("ответ = %+v", body)
		}
		if len(auditRepo.entries) != 1 {
			t.Fatalf("записей аудита = %d", len(auditRepo.entries))
		}
	})

	t.Run("ошибки определения и принятия", func(t *testing.T) {
		tests := []struct {
			name       string
			content    *taskTopicContent
			determiner TaskTopicDeterminer
			method     string
			path       string
			body       string
			wantStatus int
		}{
			{
				name: "пустой каталог", content: &taskTopicContent{data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()))},
				determiner: &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3"}},
				method:     http.MethodPost, path: "/api/admin/tasks/" + taskID.String() + "/determine-topic", wantStatus: http.StatusUnprocessableEntity,
			},
			{
				name:       "неизвестный код",
				content:    &taskTopicContent{data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), candidate)},
				determiner: &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "9.9.9"}},
				method:     http.MethodPost, path: "/api/admin/tasks/" + taskID.String() + "/determine-topic", wantStatus: http.StatusUnprocessableEntity,
			},
			{
				name:       "AI отключён",
				content:    &taskTopicContent{data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), candidate)},
				determiner: &taskTopicAI{err: ai.ErrDisabled},
				method:     http.MethodPost, path: "/api/admin/tasks/" + taskID.String() + "/determine-topic", wantStatus: http.StatusServiceUnavailable,
			},
			{
				name: "задание не найдено", content: &taskTopicContent{dataErr: content.ErrNotFound},
				determiner: &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3"}},
				method:     http.MethodPost, path: "/api/admin/tasks/" + taskID.String() + "/determine-topic", wantStatus: http.StatusNotFound,
			},
			{
				name:    "принятие недопустимой темы",
				content: &taskTopicContent{setErr: &content.ValidationError{Field: "topic_id", Message: "тема не связана с номером КИМ"}},
				method:  http.MethodPut, path: "/api/admin/tasks/" + taskID.String() + "/topic",
				body: `{"topic_id":"` + topicID.String() + `"}`, wantStatus: http.StatusUnprocessableEntity,
			},
			{
				name: "задание удалено до принятия", content: &taskTopicContent{setErr: content.ErrNotFound},
				method: http.MethodPut, path: "/api/admin/tasks/" + taskID.String() + "/topic",
				body: `{"topic_id":"` + topicID.String() + `"}`, wantStatus: http.StatusNotFound,
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				_, _, router := newRouter(methodist, tt.content, tt.determiner)
				rec := perform(t, router, tt.method, tt.path, tt.body)
				if rec.Code != tt.wantStatus {
					t.Fatalf("статус = %d, ожидался %d, тело = %s", rec.Code, tt.wantStatus, rec.Body.String())
				}
			})
		}
	})

	t.Run("список заданий отдаёт признаки темы", func(t *testing.T) {
		contentAdmin := &fakeContent{tasks: []content.Task{{
			ID: taskID, TopicIsSubtopic: true, HasKimSubtopics: true, Status: content.StatusDraft,
		}}, taskTotal: 1}
		_, _, router := newRouter(methodist, contentAdmin, nil)

		rec := perform(t, router, http.MethodGet, "/api/admin/tasks?page=1&page_size=20", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body taskPageResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if len(body.Items) != 1 || !body.Items[0].TopicIsSubtopic || !body.Items[0].HasKimSubtopics {
			t.Fatalf("ответ = %+v", body.Items)
		}
	})
}

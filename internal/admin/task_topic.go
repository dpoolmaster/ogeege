package admin

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/content"
)

type taskTopicDetermineAudit struct {
	Success bool       `json:"success"`
	TopicID *uuid.UUID `json:"topic_id,omitempty"`
	Code    string     `json:"code,omitempty"`
	Title   string     `json:"title,omitempty"`
	Model   string     `json:"model,omitempty"`
	Error   string     `json:"error,omitempty"`
}

type taskTopicAcceptAudit struct {
	Success bool      `json:"success"`
	TopicID uuid.UUID `json:"topic_id"`
	Version int       `json:"version,omitempty"`
	Error   string    `json:"error,omitempty"`
}

type taskTopicFormDetermineAudit struct {
	Success    bool       `json:"success"`
	ExamYearID uuid.UUID  `json:"exam_year_id"`
	BranchCode string     `json:"branch_code,omitempty"`
	TopicID    *uuid.UUID `json:"topic_id,omitempty"`
	Code       string     `json:"code,omitempty"`
	Title      string     `json:"title,omitempty"`
	Model      string     `json:"model,omitempty"`
	Error      string     `json:"error,omitempty"`
}

type taskTopicFormCandidate struct {
	Topic         content.Topic
	ParentContext string
}

func taskTopicFormAIInput(actor Actor, data *content.TaskTopicFormData, in TaskTopicFormInput) ai.DetermineTaskTopicInput {
	options := make([]string, 0, len(in.Options))
	for _, option := range in.Options {
		if option = strings.TrimSpace(option); option != "" {
			options = append(options, option)
		}
	}

	return ai.DetermineTaskTopicInput{
		UserID:              actor.ID,
		Subject:             data.Exam.Subject,
		TrackTitle:          data.Exam.Title,
		ExamYear:            data.ExamYear.Year,
		StatementMD:         strings.TrimSpace(in.StatementMD),
		Options:             options,
		AnswerDisplay:       in.AnswerDisplay,
		ReferenceSolutionMD: in.ReferenceSolutionMD,
	}
}

func taskTopicFormAICandidates(candidates []taskTopicFormCandidate) []ai.TaskTopicCandidate {
	result := make([]ai.TaskTopicCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		result = append(result, ai.TaskTopicCandidate{
			Code: candidate.Topic.Code, Title: candidate.Topic.Title, ParentContext: candidate.ParentContext,
		})
	}

	return result
}

// taskTopicFormParentContext строит путь предков темы «раздел / тема».
func taskTopicFormParentContext(byID map[uuid.UUID]content.Topic, topic content.Topic) string {
	parts := make([]string, 0, 2)
	seen := make(map[uuid.UUID]struct{}, 3)
	current := topic
	for current.ParentID != nil {
		if _, ok := seen[current.ID]; ok {
			break
		}
		seen[current.ID] = struct{}{}
		parent, ok := byID[*current.ParentID]
		if !ok {
			break
		}
		current = parent
		label := strings.TrimSpace(strings.TrimSpace(parent.Code) + " " + strings.TrimSpace(parent.Title))
		if label != "" {
			parts = append([]string{label}, parts...)
		}
	}

	return strings.Join(parts, " / ")
}

func findTaskTopicFormCandidate(candidates []taskTopicFormCandidate, code string) (taskTopicFormCandidate, bool) {
	code = strings.TrimSpace(code)
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate.Topic.Code) == code {
			return candidate, true
		}
	}

	return taskTopicFormCandidate{}, false
}

// DetermineTaskTopicForm определяет тему по данным формы задания без номера КИМ
// в два шага: сначала крупная тема рубрикатора, затем подтема внутри неё.
// Если у выбранной темы нет подтем, она сама считается листовой. Задание не
// изменяется; возвращается только предложение темы.
func (s *Service) DetermineTaskTopicForm(ctx context.Context, actor Actor, in TaskTopicFormInput) (suggestion *TaskTopicFormSuggestion, err error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	audit := taskTopicFormDetermineAudit{ExamYearID: in.ExamYearID}
	defer func() {
		if err != nil {
			audit.Error = err.Error()
			audit.Success = false
		} else {
			audit.Success = true
		}
		s.recordAudit(ctx, actor, "determine_task_topic_form", "task", nil, nil, audit)
	}()

	if strings.TrimSpace(in.StatementMD) == "" {
		return nil, &content.ValidationError{Field: "statement_md", Message: "условие задания обязательно"}
	}
	if s.topicAI == nil {
		return nil, errors.New("определение темы не настроено")
	}
	data, err := s.content.GetTaskTopicFormData(ctx, in.ExamYearID)
	if err != nil {
		return nil, err
	}

	byID := make(map[uuid.UUID]content.Topic, len(data.Topics))
	for _, topic := range data.Topics {
		byID[topic.ID] = topic
	}
	branches := make([]taskTopicFormCandidate, 0)
	for _, topic := range data.Topics {
		if topic.NodeType != content.NodeTopic {
			continue
		}
		branches = append(branches, taskTopicFormCandidate{
			Topic: topic, ParentContext: taskTopicFormParentContext(byID, topic),
		})
	}
	if len(branches) == 0 {
		return nil, ErrEmptyTopicCatalog
	}

	aiInput := taskTopicFormAIInput(actor, data, in)
	aiInput.Candidates = taskTopicFormAICandidates(branches)
	branchResult, err := s.topicAI.DetermineTaskTopicBranch(ctx, aiInput)
	if err != nil {
		return nil, err
	}
	branchCode := strings.TrimSpace(branchResult.TopicCode)
	audit.BranchCode = branchCode
	audit.Model = branchResult.Model
	branch, ok := findTaskTopicFormCandidate(branches, branchCode)
	if !ok {
		return nil, fmt.Errorf("%w: неизвестный код темы %q", ErrInvalidTopicSuggestion, branchCode)
	}

	final := branch
	children := make([]taskTopicFormCandidate, 0)
	for _, topic := range data.Topics {
		if topic.ParentID == nil || *topic.ParentID != branch.Topic.ID || topic.NodeType != content.NodeSubtopic {
			continue
		}
		children = append(children, taskTopicFormCandidate{
			Topic: topic, ParentContext: taskTopicFormParentContext(byID, topic),
		})
	}
	if len(children) > 0 {
		aiInput.BranchCode = branch.Topic.Code
		aiInput.BranchTitle = branch.Topic.Title
		aiInput.Candidates = taskTopicFormAICandidates(children)
		childResult, childErr := s.topicAI.DetermineTaskTopicSubtopic(ctx, aiInput)
		if childErr != nil {
			return nil, childErr
		}
		childCode := strings.TrimSpace(childResult.TopicCode)
		audit.Model = childResult.Model
		child, found := findTaskTopicFormCandidate(children, childCode)
		if !found {
			return nil, fmt.Errorf("%w: неизвестный код темы %q", ErrInvalidTopicSuggestion, childCode)
		}
		final = child
	}

	topicID := final.Topic.ID
	audit.TopicID = &topicID
	audit.Code = final.Topic.Code
	audit.Title = final.Topic.Title

	return &TaskTopicFormSuggestion{
		TopicID: final.Topic.ID,
		Code:    final.Topic.Code,
		Title:   final.Topic.Title,
		Model:   audit.Model,
	}, nil
}

// DetermineTaskTopic читает данные задания, вызывает AI и возвращает
// предложенную тему только если её код есть среди связанных с КИМ подтем.
// Задание при этом не изменяется.
func (s *Service) DetermineTaskTopic(ctx context.Context, actor Actor, taskID uuid.UUID) (suggestion *TaskTopicSuggestion, err error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	audit := taskTopicDetermineAudit{}
	defer func() {
		if err != nil {
			audit.Error = err.Error()
			audit.Success = false
		} else {
			audit.Success = true
		}
		s.recordAudit(ctx, actor, "determine_task_topic", "task", &taskID, nil, audit)
	}()

	if s.topicAI == nil {
		return nil, errors.New("определение темы не настроено")
	}
	data, err := s.content.GetTaskTopicData(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if len(data.Candidates) == 0 {
		return nil, ErrNoTopicCandidates
	}

	options := make([]string, 0, len(data.Task.Options))
	for _, option := range data.Task.Options {
		options = append(options, option.ContentMD)
	}
	candidates := make([]ai.TaskTopicCandidate, 0, len(data.Candidates))
	for _, candidate := range data.Candidates {
		candidates = append(candidates, ai.TaskTopicCandidate{
			Code: candidate.Code, Title: candidate.Title, ParentContext: candidate.ParentContext,
		})
	}
	result, err := s.topicAI.DetermineTaskTopic(ctx, ai.DetermineTaskTopicInput{
		UserID:              actor.ID,
		Subject:             data.Exam.Subject,
		AnswerKind:          string(data.KimNumber.AnswerType),
		TrackTitle:          data.Exam.Title,
		ExamYear:            data.ExamYear.Year,
		KimNumber:           data.KimNumber.Number,
		KimAnswerType:       string(data.KimNumber.AnswerType),
		StatementMD:         data.Task.StatementMD,
		Options:             options,
		AnswerDisplay:       data.Task.AnswerDisplay,
		ReferenceSolutionMD: data.Task.ReferenceSolutionMD,
		Difficulty:          string(data.Task.Difficulty),
		Source:              data.Task.Source,
		Candidates:          candidates,
	})
	if err != nil {
		return nil, err
	}
	code := strings.TrimSpace(result.TopicCode)
	audit.Code = code
	audit.Model = result.Model

	var candidate *content.TaskTopicCandidate
	for index := range data.Candidates {
		if strings.TrimSpace(data.Candidates[index].Code) == code {
			candidate = &data.Candidates[index]
			break
		}
	}
	if candidate == nil {
		return nil, fmt.Errorf("%w: неизвестный код темы %q", ErrInvalidTopicSuggestion, code)
	}
	if candidate.NodeType != content.NodeSubtopic {
		return nil, fmt.Errorf("%w: тема %q не является подтемой", ErrInvalidTopicSuggestion, code)
	}

	suggestion = &TaskTopicSuggestion{
		TaskID: taskID, TopicID: candidate.ID, Code: candidate.Code, Title: candidate.Title, Model: result.Model,
	}
	topicID := candidate.ID
	audit.TopicID = &topicID
	audit.Title = candidate.Title

	return suggestion, nil
}

// AcceptTaskTopic сохраняет предложенную тему через транзакционную операцию
// content, записывает аудит и возвращает обновлённое задание.
func (s *Service) AcceptTaskTopic(ctx context.Context, actor Actor, taskID, topicID uuid.UUID) (task *content.Task, err error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	audit := taskTopicAcceptAudit{TopicID: topicID}
	defer func() {
		if err != nil {
			audit.Error = err.Error()
			audit.Success = false
		} else {
			audit.Success = true
			if task != nil {
				audit.Version = task.Version
			}
		}
		s.recordAudit(ctx, actor, "accept_task_topic", "task", &taskID, nil, audit)
	}()

	task, err = s.content.SetTaskTopic(ctx, taskID, topicID)
	if err != nil {
		return nil, err
	}

	return task, nil
}

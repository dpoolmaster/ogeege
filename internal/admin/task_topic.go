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
	Success     bool       `json:"success"`
	ExamYearID  uuid.UUID  `json:"exam_year_id"`
	AnswerType  string     `json:"answer_type,omitempty"`
	SectionCode string     `json:"section_code,omitempty"`
	TopicID     *uuid.UUID `json:"topic_id,omitempty"`
	Code        string     `json:"code,omitempty"`
	Title       string     `json:"title,omitempty"`
	KimNumberID *uuid.UUID `json:"kim_number_id,omitempty"`
	KimNumber   int        `json:"kim_number,omitempty"`
	Retries     int        `json:"retries,omitempty"`
	Model       string     `json:"model,omitempty"`
	Error       string     `json:"error,omitempty"`
}

const taskTopicFormMaxRetries = 2

type taskTopicFormSectionEntry struct {
	candidate taskTopicFormCandidate
	leaves    []taskTopicFormCandidate
}

type taskTopicFormCandidate struct {
	Topic         content.Topic
	ParentContext string
}

func taskTopicFormAIInput(
	actor Actor, data *content.TaskTopicFormData, in TaskTopicFormInput,
	answerType content.AnswerType, kimDescription string,
) ai.DetermineTaskTopicInput {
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
		KimAnswerType:       string(answerType),
		KimDescription:      strings.TrimSpace(kimDescription),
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

// taskTopicFormSectionLeaves возвращает листовые темы раздела в порядке
// иерархии: для подтемы родительский контекст содержит раздел и тему, для
// темы без подтем — только раздел.
func taskTopicFormSectionLeaves(section content.Topic, byID map[uuid.UUID]content.Topic, childrenByParent map[uuid.UUID][]content.Topic) []taskTopicFormCandidate {
	leaves := make([]taskTopicFormCandidate, 0)
	var visit func(parentID uuid.UUID)
	visit = func(parentID uuid.UUID) {
		for _, child := range childrenByParent[parentID] {
			if child.NodeType == content.NodeSection {
				continue
			}
			hasChildren := false
			for _, descendant := range childrenByParent[child.ID] {
				if descendant.NodeType != content.NodeSection {
					hasChildren = true
					break
				}
			}
			if hasChildren {
				visit(child.ID)
				continue
			}
			leaves = append(leaves, taskTopicFormCandidate{
				Topic: child, ParentContext: taskTopicFormParentContext(byID, child),
			})
		}
	}
	visit(section.ID)

	return leaves
}

// DetermineTaskTopicForm определяет тему по данным формы задания без номера КИМ
// в два шага: сначала раздел рубрикатора, затем листовая тема внутри него.
// На втором шаге модели передаётся вся иерархия подразделов выбранного раздела
// через родительский контекст кандидатов. Задание не изменяется; возвращается
// только предложение темы. Тип ответа определяется по выбранному КИМ или виду
// проверки задания и не меняется; модель получает только совместимые темы и
// номера КИМ. Если выбранная тема не связана с итоговым КИМ, поиск повторяется
// с исключением этой темы, но не более двух раз.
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
	answerType, kim, err := s.taskTopicFormAnswerType(ctx, in)
	if err != nil {
		return nil, err
	}
	audit.AnswerType = string(answerType)
	kimDescription := ""
	if kim != nil {
		kimDescription = kim.Description
	}
	data, err := s.content.GetTaskTopicFormData(ctx, in.ExamYearID, answerType)
	if err != nil {
		return nil, err
	}

	byID := make(map[uuid.UUID]content.Topic, len(data.Topics))
	childrenByParent := make(map[uuid.UUID][]content.Topic, len(data.Topics))
	for _, topic := range data.Topics {
		byID[topic.ID] = topic
		if topic.ParentID != nil {
			childrenByParent[*topic.ParentID] = append(childrenByParent[*topic.ParentID], topic)
		}
	}
	hasSections := false
	for _, topic := range data.Topics {
		if topic.NodeType == content.NodeSection {
			hasSections = true
			break
		}
	}
	if !hasSections {
		return nil, ErrEmptyTopicCatalog
	}
	sectionEntries := make([]taskTopicFormSectionEntry, 0)
	for _, topic := range data.Topics {
		if topic.NodeType != content.NodeSection {
			continue
		}
		leaves := taskTopicFormCompatibleLeaves(
			taskTopicFormSectionLeaves(topic, byID, childrenByParent), data.CompatibleTopicIDs,
		)
		if len(leaves) == 0 {
			continue
		}
		sectionEntries = append(sectionEntries, taskTopicFormSectionEntry{
			candidate: taskTopicFormCandidate{
				Topic: topic, ParentContext: taskTopicFormParentContext(byID, topic),
			},
			leaves: leaves,
		})
	}
	if len(sectionEntries) == 0 {
		return nil, fmt.Errorf("%w: тип ответа «%s»", ErrNoCompatibleTopics, taskTopicFormAnswerTypeTitle(answerType))
	}

	aiInput := taskTopicFormAIInput(actor, data, in, answerType, kimDescription)
	excluded := make(map[uuid.UUID]struct{})
	for {
		audit.SectionCode = ""
		audit.TopicID = nil
		audit.Code = ""
		audit.Title = ""
		audit.KimNumberID = nil
		audit.KimNumber = 0
		audit.Model = ""

		sections := make([]taskTopicFormCandidate, 0, len(sectionEntries))
		for _, entry := range sectionEntries {
			if len(excluded) > 0 && len(taskTopicFormFilterCandidates(entry.leaves, excluded)) == 0 {
				continue
			}
			sections = append(sections, entry.candidate)
		}
		if len(sections) == 0 {
			return nil, fmt.Errorf("%w: не осталось тем-кандидатов", ErrTopicNotLinkedToKim)
		}

		aiInput.Candidates = taskTopicFormAICandidates(sections)
		sectionResult, sectionErr := s.topicAI.DetermineTaskTopicBranch(ctx, aiInput)
		if sectionErr != nil {
			return nil, sectionErr
		}
		sectionCode := strings.TrimSpace(sectionResult.TopicCode)
		audit.SectionCode = sectionCode
		audit.Model = sectionResult.Model
		section, ok := findTaskTopicFormCandidate(sections, sectionCode)
		if !ok {
			return nil, fmt.Errorf("%w: неизвестный код раздела %q", ErrInvalidTopicSuggestion, sectionCode)
		}

		var leaves []taskTopicFormCandidate
		for _, entry := range sectionEntries {
			if entry.candidate.Topic.ID == section.Topic.ID {
				leaves = taskTopicFormFilterCandidates(entry.leaves, excluded)
				break
			}
		}
		if len(leaves) == 0 {
			return nil, fmt.Errorf("%w: в разделе %q нет тем", ErrEmptyTopicCatalog, sectionCode)
		}
		aiInput.SectionCode = section.Topic.Code
		aiInput.SectionTitle = section.Topic.Title
		aiInput.Candidates = taskTopicFormAICandidates(leaves)
		topicResult, topicErr := s.topicAI.DetermineTaskTopicSubtopic(ctx, aiInput)
		if topicErr != nil {
			return nil, topicErr
		}
		topicCode := strings.TrimSpace(topicResult.TopicCode)
		audit.Model = topicResult.Model
		final, found := findTaskTopicFormCandidate(leaves, topicCode)
		if !found {
			return nil, fmt.Errorf("%w: неизвестный код темы %q", ErrInvalidTopicSuggestion, topicCode)
		}

		topicID := final.Topic.ID
		audit.TopicID = &topicID
		audit.Code = final.Topic.Code
		audit.Title = final.Topic.Title

		suggestion = &TaskTopicFormSuggestion{
			TopicID: final.Topic.ID,
			Code:    final.Topic.Code,
			Title:   final.Topic.Title,
			Model:   audit.Model,
		}
		branches, branchErr := s.content.ListTopicFopBranches(ctx, in.ExamYearID, final.Topic.ID)
		if branchErr != nil {
			return nil, branchErr
		}
		chosen, kimModel, kimErr := s.determineTaskTopicFormKim(
			ctx, actor, data, aiInput, section, final, branches, answerType,
		)
		if kimErr != nil {
			return nil, kimErr
		}
		if kimModel != "" {
			audit.Model = kimModel
			suggestion.Model = kimModel
		}
		var linkKimID *uuid.UUID
		if chosen != nil {
			if !content.AnswerTypeCompatible(string(answerType), chosen.AnswerType) {
				return nil, fmt.Errorf("%w: КИМ %d имеет тип ответа %q, ожидался %q",
					ErrInvalidKimSuggestion, chosen.Number, chosen.AnswerType, answerType)
			}
			suggestion.KimNumberID = &chosen.KimNumberID
			suggestion.KimNumber = chosen.Number
			audit.KimNumberID = &chosen.KimNumberID
			audit.KimNumber = chosen.Number
			linkKimID = &chosen.KimNumberID
		} else if in.KimNumberID != nil {
			// Ветки ФОП не дали КИМ: в форме останется уже выбранный номер,
			// поэтому проверяем связь именно с ним.
			linkKimID = in.KimNumberID
		}
		if linkKimID != nil {
			linked, linkErr := s.content.IsTopicLinkedToKim(ctx, *linkKimID, final.Topic.ID)
			if linkErr != nil {
				return nil, linkErr
			}
			if !linked {
				if len(excluded) >= taskTopicFormMaxRetries {
					if chosen != nil {
						return nil, fmt.Errorf("%w: тема %q не связана с КИМ %d, попытки исчерпаны",
							ErrTopicNotLinkedToKim, final.Topic.Code, chosen.Number)
					}
					return nil, fmt.Errorf("%w: тема %q не связана с выбранным номером КИМ, попытки исчерпаны",
						ErrTopicNotLinkedToKim, final.Topic.Code)
				}
				excluded[final.Topic.ID] = struct{}{}
				audit.Retries = len(excluded)
				suggestion = nil
				continue
			}
		}

		return suggestion, nil
	}
}

func taskTopicFormFilterCandidates(candidates []taskTopicFormCandidate, excluded map[uuid.UUID]struct{}) []taskTopicFormCandidate {
	if len(excluded) == 0 {
		return candidates
	}
	filtered := make([]taskTopicFormCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if _, skip := excluded[candidate.Topic.ID]; skip {
			continue
		}
		filtered = append(filtered, candidate)
	}

	return filtered
}

// taskTopicFormAnswerType определяет ожидаемый тип ответа: по выбранному
// в форме номеру КИМ этого учебного года, а без него — по виду проверки.
// Возвращает уже прочитанный номер КИМ, чтобы не запрашивать его повторно.
func (s *Service) taskTopicFormAnswerType(
	ctx context.Context, in TaskTopicFormInput,
) (content.AnswerType, *content.KimNumber, error) {
	if in.KimNumberID == nil {
		return content.RequiredKimAnswerType(in.AnswerKind), nil, nil
	}
	kim, err := s.content.GetKimNumber(ctx, *in.KimNumberID)
	if err != nil {
		if errors.Is(err, content.ErrNotFound) {
			return "", nil, &content.ValidationError{Field: "kim_number_id", Message: "номер КИМ не найден"}
		}
		return "", nil, fmt.Errorf("прочитать номер КИМ: %w", err)
	}
	if kim == nil || kim.ExamYearID != in.ExamYearID {
		return "", nil, &content.ValidationError{Field: "kim_number_id", Message: "номер КИМ принадлежит другому учебному году"}
	}

	return content.RequiredKimAnswerType(string(kim.AnswerType)), kim, nil
}

func taskTopicFormAnswerTypeTitle(answerType content.AnswerType) string {
	if answerType == content.AnswerTypeExtended {
		return "развёрнутый ответ"
	}

	return "краткий ответ"
}

func taskTopicFormCompatibleLeaves(candidates []taskTopicFormCandidate, compatible map[uuid.UUID]struct{}) []taskTopicFormCandidate {
	if len(candidates) == 0 || len(compatible) == 0 {
		return nil
	}
	leaves := make([]taskTopicFormCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if _, ok := compatible[candidate.Topic.ID]; ok {
			leaves = append(leaves, candidate)
		}
	}

	return leaves
}

func taskTopicFormFilterBranches(branches []content.TopicFopBranch, answerType content.AnswerType) []content.TopicFopBranch {
	filtered := make([]content.TopicFopBranch, 0, len(branches))
	for _, branch := range branches {
		numbers := make([]content.TopicKimNumber, 0, len(branch.KimNumbers))
		for _, kim := range branch.KimNumbers {
			if content.AnswerTypeCompatible(string(answerType), kim.AnswerType) {
				numbers = append(numbers, kim)
			}
		}
		if len(numbers) == 0 {
			continue
		}
		branch.KimNumbers = numbers
		filtered = append(filtered, branch)
	}

	return filtered
}

func (s *Service) determineTaskTopicFormKim(
	ctx context.Context,
	actor Actor,
	data *content.TaskTopicFormData,
	aiInput ai.DetermineTaskTopicInput,
	section, topic taskTopicFormCandidate,
	branches []content.TopicFopBranch,
	answerType content.AnswerType,
) (*content.TopicKimNumber, string, error) {
	branches = taskTopicFormFilterBranches(branches, answerType)
	kimByNumber := make(map[int]content.TopicKimNumber)
	for _, branch := range branches {
		for _, kim := range branch.KimNumbers {
			kimByNumber[kim.Number] = kim
		}
	}
	if len(kimByNumber) == 0 {
		return nil, "", nil
	}
	if len(branches) == 1 && len(kimByNumber) == 1 {
		chosen := branches[0].KimNumbers[0]
		return &chosen, "", nil
	}
	aiBranches := make([]ai.DetermineTaskKimBranch, 0, len(branches))
	for _, branch := range branches {
		numbers := make([]int, 0, len(branch.KimNumbers))
		for _, kim := range branch.KimNumbers {
			numbers = append(numbers, kim.Number)
		}
		nodes := make([]ai.DetermineTaskKimBranchNode, 0, len(branch.Nodes))
		for _, node := range branch.Nodes {
			nodes = append(nodes, ai.DetermineTaskKimBranchNode{Depth: node.Depth, Text: node.Text})
		}
		aiBranches = append(aiBranches, ai.DetermineTaskKimBranch{
			ContentCode: branch.ContentCode, KimNumbers: numbers, Nodes: nodes,
		})
	}
	kimDescriptions := make(map[int]string, len(kimByNumber))
	for number, kim := range kimByNumber {
		kimDescriptions[number] = kim.Description
	}
	kimResult, err := s.topicAI.DetermineTaskKim(ctx, ai.DetermineTaskKimInput{
		UserID:              actor.ID,
		Subject:             data.Exam.Subject,
		TrackTitle:          data.Exam.Title,
		ExamYear:            data.ExamYear.Year,
		KimAnswerType:       string(answerType),
		StatementMD:         aiInput.StatementMD,
		Options:             aiInput.Options,
		AnswerDisplay:       aiInput.AnswerDisplay,
		ReferenceSolutionMD: aiInput.ReferenceSolutionMD,
		SectionCode:         section.Topic.Code,
		SectionTitle:        section.Topic.Title,
		TopicCode:           topic.Topic.Code,
		TopicTitle:          topic.Topic.Title,
		Branches:            aiBranches,
		KimDescriptions:     kimDescriptions,
	})
	if err != nil {
		return nil, "", err
	}
	var branch *content.TopicFopBranch
	for index := range branches {
		if branches[index].ContentCode == kimResult.FopCode {
			branch = &branches[index]
			break
		}
	}
	if branch == nil {
		return nil, "", fmt.Errorf("%w: ветка ФОП %q не входит в список кандидатов", ErrInvalidKimSuggestion, kimResult.FopCode)
	}
	for _, kim := range branch.KimNumbers {
		if kim.Number == kimResult.KimNumber {
			chosen := kim
			return &chosen, kimResult.Model, nil
		}
	}

	return nil, "", fmt.Errorf("%w: КИМ %d не входит в ветку %q", ErrInvalidKimSuggestion, kimResult.KimNumber, kimResult.FopCode)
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
		KimDescription:      data.KimNumber.Description,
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

	task, err = s.content.SetTaskTopic(ctx, taskID, topicID, taskChangeActor(actor))
	if err != nil {
		return nil, err
	}

	return task, nil
}

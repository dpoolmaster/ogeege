package content

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

const emptyChangeValue = "—"

type taskChangeSnapshot struct {
	KimNumberID         uuid.UUID
	TopicID             *uuid.UUID
	Difficulty          Difficulty
	StatementMD         string
	AnswerSpec          json.RawMessage
	AnswerDisplay       string
	ReferenceSolutionMD string
	Source              string
	SourceRef           string
	Options             []TaskOption
	Status              Status
}

type taskChangeFormatter struct {
	repo        Repository
	q           db.Querier
	kimLabels   map[uuid.UUID]string
	topicLabels map[uuid.UUID]string
}

func newTaskChangeFormatter(repo Repository, q db.Querier) *taskChangeFormatter {
	return &taskChangeFormatter{
		repo:        repo,
		q:           q,
		kimLabels:   make(map[uuid.UUID]string),
		topicLabels: make(map[uuid.UUID]string),
	}
}

func taskSnapshot(task Task) taskChangeSnapshot {
	return taskChangeSnapshot{
		KimNumberID:         task.KimNumberID,
		TopicID:             task.TopicID,
		Difficulty:          task.Difficulty,
		StatementMD:         task.StatementMD,
		AnswerSpec:          append(json.RawMessage(nil), task.AnswerSpec...),
		AnswerDisplay:       task.AnswerDisplay,
		ReferenceSolutionMD: task.ReferenceSolutionMD,
		Source:              task.Source,
		SourceRef:           task.SourceRef,
		Options:             task.Options,
		Status:              task.Status,
	}
}

func (f *taskChangeFormatter) diff(ctx context.Context, before, after taskChangeSnapshot) ([]TaskChangeField, error) {
	changes := make([]TaskChangeField, 0)

	if before.KimNumberID != after.KimNumberID {
		beforeValue, err := f.kimLabel(ctx, before.KimNumberID)
		if err != nil {
			return nil, err
		}
		afterValue, err := f.kimLabel(ctx, after.KimNumberID)
		if err != nil {
			return nil, err
		}
		changes = append(changes, changeField("kim_number_id", "Номер КИМ", beforeValue, afterValue))
	}
	if !sameUUIDPtr(before.TopicID, after.TopicID) {
		beforeValue, err := f.topicLabel(ctx, before.TopicID)
		if err != nil {
			return nil, err
		}
		afterValue, err := f.topicLabel(ctx, after.TopicID)
		if err != nil {
			return nil, err
		}
		changes = append(changes, changeField("topic_id", "Тема", beforeValue, afterValue))
	}
	if before.Difficulty != after.Difficulty {
		changes = append(changes, changeField(
			"difficulty", "Сложность",
			difficultyChangeLabel(before.Difficulty), difficultyChangeLabel(after.Difficulty),
		))
	}
	if before.StatementMD != after.StatementMD {
		changes = append(changes, changeField("statement_md", "Условие", displayChangeValue(before.StatementMD), displayChangeValue(after.StatementMD)))
	}
	if canonicalJSON(before.AnswerSpec) != canonicalJSON(after.AnswerSpec) {
		changes = append(changes, changeField(
			"answer_spec", "Правила проверки ответа",
			displayChangeValue(formatAnswerSpec(before.AnswerSpec, before.Options)),
			displayChangeValue(formatAnswerSpec(after.AnswerSpec, after.Options)),
		))
	}
	if before.AnswerDisplay != after.AnswerDisplay {
		changes = append(changes, changeField("answer_display", "Отображаемый ответ", displayChangeValue(before.AnswerDisplay), displayChangeValue(after.AnswerDisplay)))
	}
	if before.ReferenceSolutionMD != after.ReferenceSolutionMD {
		changes = append(changes, changeField(
			"reference_solution_md", "Эталонное решение",
			displayChangeValue(before.ReferenceSolutionMD), displayChangeValue(after.ReferenceSolutionMD),
		))
	}
	if before.Source != after.Source {
		changes = append(changes, changeField("source", "Источник", displayChangeValue(before.Source), displayChangeValue(after.Source)))
	}
	if before.SourceRef != after.SourceRef {
		changes = append(changes, changeField("source_ref", "Ссылка на источник", displayChangeValue(before.SourceRef), displayChangeValue(after.SourceRef)))
	}
	if !sameTaskOptions(before.Options, after.Options) {
		changes = append(changes, changeField(
			"options", "Варианты ответа",
			displayChangeValue(formatTaskOptions(before.Options)),
			displayChangeValue(formatTaskOptions(after.Options)),
		))
	}
	if before.Status != after.Status {
		changes = append(changes, changeField("status", "Статус", statusChangeLabel(before.Status), statusChangeLabel(after.Status)))
	}

	return changes, nil
}

func (f *taskChangeFormatter) kimLabel(ctx context.Context, id uuid.UUID) (string, error) {
	if label, ok := f.kimLabels[id]; ok {
		return label, nil
	}
	kim, err := f.repo.GetKimNumber(ctx, f.q, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return emptyChangeValue, nil
		}
		return "", fmt.Errorf("прочитать номер КИМ для истории: %w", err)
	}
	label := kimNumberChangeLabel(*kim)
	f.kimLabels[id] = label

	return label, nil
}

func (f *taskChangeFormatter) topicLabel(ctx context.Context, id *uuid.UUID) (string, error) {
	if id == nil {
		return "Без темы", nil
	}
	if label, ok := f.topicLabelMap()[*id]; ok {
		return label, nil
	}
	topic, err := f.repo.GetTopic(ctx, f.q, *id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "Тема недоступна", nil
		}
		return "", fmt.Errorf("прочитать тему для истории: %w", err)
	}
	label := topicChangeLabel(*topic)
	f.topicLabelMap()[*id] = label

	return label, nil
}

func (f *taskChangeFormatter) topicLabelMap() map[uuid.UUID]string {
	if f.topicLabels == nil {
		f.topicLabels = make(map[uuid.UUID]string)
	}

	return f.topicLabels
}

func recordTaskChange(
	ctx context.Context,
	repo Repository,
	q db.Querier,
	before Task,
	after Task,
	action TaskChangeAction,
	actor *TaskChangeActor,
	now time.Time,
) error {
	_, err := recordTaskChangeFields(ctx, repo, q, before, after, action, actor, now)

	return err
}

func recordTaskChangeFields(
	ctx context.Context,
	repo Repository,
	q db.Querier,
	before Task,
	after Task,
	action TaskChangeAction,
	actor *TaskChangeActor,
	now time.Time,
) ([]TaskChangeField, error) {
	if actor == nil {
		return nil, nil
	}
	formatter := newTaskChangeFormatter(repo, q)
	changes, err := formatter.diff(ctx, taskSnapshot(before), taskSnapshot(after))
	if err != nil {
		return nil, fmt.Errorf("сформировать изменения задания: %w", err)
	}
	if len(changes) == 0 {
		return changes, nil
	}
	id, err := ids.New()
	if err != nil {
		return nil, err
	}

	if err := repo.InsertTaskChange(ctx, q, &TaskChange{
		ID:        id,
		TaskID:    after.ID,
		ActorID:   actor.ID,
		ActorRole: actor.Role,
		Action:    action,
		Changes:   changes,
		CreatedAt: now,
	}); err != nil {
		return nil, fmt.Errorf("записать изменение задания: %w", err)
	}

	return changes, nil
}

func changeField(field, label, before, after string) TaskChangeField {
	return TaskChangeField{Field: field, Label: label, Before: before, After: after}
}

func displayChangeValue(value string) string {
	if strings.TrimSpace(value) == "" {
		return emptyChangeValue
	}

	return value
}

func sameUUIDPtr(first, second *uuid.UUID) bool {
	if first == nil || second == nil {
		return first == nil && second == nil
	}

	return *first == *second
}

func canonicalJSON(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return string(trimmed)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return string(trimmed)
	}

	return string(encoded)
}

func sameTaskOptions(first, second []TaskOption) bool {
	firstNormalized := normalizeTaskOptions(first)
	secondNormalized := normalizeTaskOptions(second)
	if len(firstNormalized) != len(secondNormalized) {
		return false
	}
	for index := range firstNormalized {
		a := firstNormalized[index]
		b := secondNormalized[index]
		if a.Position != b.Position || a.ContentMD != b.ContentMD || a.IsCorrect != b.IsCorrect {
			return false
		}
	}

	return true
}

func normalizeTaskOptions(options []TaskOption) []TaskOption {
	result := append([]TaskOption(nil), options...)
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Position != result[j].Position {
			return result[i].Position < result[j].Position
		}
		return result[i].ContentMD < result[j].ContentMD
	})

	return result
}

func formatTaskOptions(options []TaskOption) string {
	if len(options) == 0 {
		return ""
	}
	normalized := normalizeTaskOptions(options)
	lines := make([]string, 0, len(normalized))
	for _, option := range normalized {
		line := fmt.Sprintf("%d. %s", option.Position, option.ContentMD)
		if option.IsCorrect {
			line += " (правильный)"
		}
		lines = append(lines, line)
	}

	return strings.Join(lines, "\n")
}

func difficultyChangeLabel(difficulty Difficulty) string {
	switch difficulty {
	case DifficultyEasy:
		return "Лёгкое"
	case DifficultyMedium:
		return "Среднее"
	case DifficultyHard:
		return "Сложное"
	case "":
		return emptyChangeValue
	default:
		return string(difficulty)
	}
}

func statusChangeLabel(status Status) string {
	switch status {
	case StatusDraft:
		return "Черновик"
	case StatusPublished:
		return "Опубликовано"
	case StatusArchived:
		return "Архив"
	case "":
		return emptyChangeValue
	default:
		return string(status)
	}
}

func kimNumberChangeLabel(kim KimNumber) string {
	title := strings.TrimSpace(kim.Title)
	if title == "" {
		return fmt.Sprintf("№%d (часть %d)", kim.Number, kim.Part)
	}
	if containsNumberToken(title, kim.Number) {
		return title
	}

	return fmt.Sprintf("№%d. %s", kim.Number, title)
}

func containsNumberToken(text string, number int) bool {
	digits := strconv.Itoa(number)
	for start := 0; start+len(digits) <= len(text); start++ {
		if text[start:start+len(digits)] != digits {
			continue
		}
		beforeOK := start == 0 || !isASCIIDigit(rune(text[start-1]))
		end := start + len(digits)
		afterOK := end == len(text) || !isASCIIDigit(rune(text[end]))
		if beforeOK && afterOK {
			return true
		}
	}

	return false
}

func topicChangeLabel(topic Topic) string {
	code := strings.TrimSpace(topic.Code)
	title := strings.TrimSpace(topic.Title)
	switch {
	case code == "" && title == "":
		return emptyChangeValue
	case code == "":
		return title
	case title == "":
		return code
	default:
		return code + ". " + title
	}
}

type answerSpecChange struct {
	Kind          string               `json:"kind"`
	Accepted      []string             `json:"accepted"`
	OptionIDs     []string             `json:"option_ids"`
	Tolerance     *answerSpecTolerance `json:"tolerance"`
	Units         []string             `json:"units"`
	CaseSensitive bool                 `json:"case_sensitive"`
	IgnoreYo      bool                 `json:"ignore_yo"`
	IgnoreHyphen  bool                 `json:"ignore_hyphen"`
	Length        int                  `json:"length"`
	OrderMatters  *bool                `json:"order_matters"`
}

type answerSpecTolerance struct {
	Type  string  `json:"type"`
	Value float64 `json:"value"`
}

func formatAnswerSpec(raw json.RawMessage, options []TaskOption) string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return ""
	}
	var spec answerSpecChange
	if err := json.Unmarshal(raw, &spec); err != nil {
		return "Некорректные правила проверки ответа"
	}
	lines := []string{fmt.Sprintf("Тип: %s (%s)", spec.Kind, answerSpecKindLabel(spec.Kind))}
	if len(spec.Accepted) > 0 {
		lines = append(lines, "Принятые ответы: "+strings.Join(spec.Accepted, "; "))
	}
	switch spec.Kind {
	case "number":
		if spec.Tolerance != nil {
			lines = append(lines, fmt.Sprintf("Допуск: %s %s", answerSpecToleranceLabel(spec.Tolerance.Type), strconv.FormatFloat(spec.Tolerance.Value, 'f', -1, 64)))
		}
		if len(spec.Units) > 0 {
			lines = append(lines, "Единицы: "+strings.Join(spec.Units, ", "))
		}
	case "text":
		lines = append(lines,
			"Учёт регистра: "+yesNo(spec.CaseSensitive),
			"Игнорировать «ё»: "+yesNo(spec.IgnoreYo),
			"Игнорировать дефис: "+yesNo(spec.IgnoreHyphen),
		)
	case "digits":
		lines = append(lines, fmt.Sprintf("Длина: %d", spec.Length))
		orderMatters := true
		if spec.OrderMatters != nil {
			orderMatters = *spec.OrderMatters
		}
		lines = append(lines, "Порядок важен: "+yesNo(orderMatters))
	case "choice":
		lines = append(lines, "Правильные варианты:")
		lines = append(lines, formatChoiceOptions(spec.OptionIDs, options)...)
	}

	return strings.Join(lines, "\n")
}

func formatChoiceOptions(optionIDs []string, options []TaskOption) []string {
	correct := make(map[string]struct{}, len(optionIDs))
	for _, id := range optionIDs {
		correct[strings.TrimSpace(id)] = struct{}{}
	}
	normalized := normalizeTaskOptions(options)
	lines := make([]string, 0, len(correct))
	for _, option := range normalized {
		if _, ok := correct[option.ID.String()]; !ok {
			continue
		}
		lines = append(lines, fmt.Sprintf("%d. %s", option.Position, option.ContentMD))
	}
	if len(lines) == 0 {
		return []string{emptyChangeValue}
	}

	return lines
}

func answerSpecKindLabel(kind string) string {
	switch kind {
	case "number":
		return "числовой ответ"
	case "text":
		return "текстовый ответ"
	case "digits":
		return "последовательность цифр"
	case "interval":
		return "интервал"
	case "choice":
		return "выбор варианта"
	case "extended":
		return "развёрнутый ответ"
	case "":
		return "тип не указан"
	default:
		return "неизвестный тип"
	}
}

func answerSpecToleranceLabel(kind string) string {
	switch kind {
	case "absolute":
		return "абсолютный"
	case "relative":
		return "относительный"
	default:
		return kind
	}
}

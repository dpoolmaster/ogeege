package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// TaskSolutionInput содержит данные формы задания для сборки контекста
// генерации эталонного решения.
type TaskSolutionInput struct {
	ExamYearID    uuid.UUID
	KimNumberID   uuid.UUID
	TopicID       *uuid.UUID
	Difficulty    Difficulty
	StatementMD   string
	AnswerSpec    json.RawMessage
	AnswerDisplay string
	Options       []TaskOptionInput
}

// TaskSolutionContext содержит человекочитаемые данные задания для подстановки
// в промпт генерации эталонного решения. Коды трека, темы и предмета в поля
// подстановок не входят: коды хранятся только во внутренних полях выбора
// шаблона.
type TaskSolutionContext struct {
	ExamSubject    string
	AnswerType     string
	AnswerKind     string
	TrackTitle     string
	SubjectTitle   string
	ExamYear       string
	Grade          string
	TopicPath      string
	KimNumber      int
	KimTitle       string
	KimDescription string
	KimPart        int
	KimAnswerType  string
	Difficulty     string
	StatementMD    string
	Options        []string
	Images         []TaskSolutionImage
	AnswerDisplay  string
	AnswerRules    string
}

type taskSolutionSpec struct {
	Kind          string                 `json:"kind"`
	Accepted      []string               `json:"accepted"`
	OptionIDs     []string               `json:"option_ids"`
	Tolerance     *taskSolutionTolerance `json:"tolerance"`
	Units         []string               `json:"units"`
	CaseSensitive bool                   `json:"case_sensitive"`
	IgnoreYo      bool                   `json:"ignore_yo"`
	IgnoreHyphen  bool                   `json:"ignore_hyphen"`
	Length        int                    `json:"length"`
	OrderMatters  *bool                  `json:"order_matters"`
}

type taskSolutionTolerance struct {
	Type  string  `json:"type"`
	Value float64 `json:"value"`
}

// BuildTaskSolutionContext проверяет данные формы задания и собирает
// человекочитаемый контекст для промпта генерации эталонного решения.
func (s *Service) BuildTaskSolutionContext(ctx context.Context, in TaskSolutionInput) (*TaskSolutionContext, error) {
	year, err := s.repo.GetExamYear(ctx, s.db, in.ExamYearID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, invalid("exam_year_id", "учебный год не найден")
		}
		return nil, fmt.Errorf("прочитать учебный год: %w", err)
	}
	exam, err := s.repo.GetExam(ctx, s.db, year.ExamID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, invalid("exam_year_id", "трек учебного года не найден")
		}
		return nil, fmt.Errorf("прочитать трек: %w", err)
	}
	kim, err := s.repo.GetKimNumber(ctx, s.db, in.KimNumberID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, invalid("kim_number_id", "номер КИМ не найден")
		}
		return nil, fmt.Errorf("прочитать номер КИМ: %w", err)
	}
	if kim.ExamYearID != year.ID {
		return nil, invalid("kim_number_id", "номер КИМ принадлежит другому учебному году")
	}
	if !in.Difficulty.Valid() {
		return nil, invalid("difficulty", "неизвестная сложность")
	}
	if strings.TrimSpace(in.StatementMD) == "" {
		return nil, invalid("statement_md", "условие задания обязательно")
	}
	kind, err := taskSolutionAnswerKind(in.AnswerSpec)
	if err != nil {
		return nil, invalid("answer_spec", "правила проверки должны быть корректным JSON")
	}
	if kind != "" && !AnswerTypeCompatible(kind, kim.AnswerType) {
		return nil, invalid("answer_spec", "тип проверки не соответствует типу ответа номера КИМ")
	}
	statementMD, transformedOptions, images, err := ExtractTaskSolutionImages(in.StatementMD, in.Options)
	if err != nil {
		return nil, err
	}
	if in.TopicID == nil {
		return nil, invalid("topic_id", "тема обязательна")
	}

	topic, err := s.repo.GetTopic(ctx, s.db, *in.TopicID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, invalid("topic_id", "тема не найдена")
		}
		return nil, fmt.Errorf("прочитать тему: %w", err)
	}
	if topic.ExamID != year.ExamID {
		return nil, invalid("topic_id", "тема принадлежит другому треку")
	}
	if topic.NodeType == NodeSection {
		return nil, invalid("topic_id", "раздел не может быть темой задания")
	}

	chain, err := s.topicChain(ctx, topic)
	if err != nil {
		return nil, err
	}
	grade := "не указан"
	if resolved := resolveTheoryGrade(chain, exam); resolved != nil {
		grade = strconv.Itoa(*resolved)
	}

	rules, err := s.formatTaskAnswerRules(ctx, in.AnswerSpec, kind, transformedOptions, kim, year)
	if err != nil {
		return nil, err
	}

	return &TaskSolutionContext{
		ExamSubject:    exam.Subject,
		AnswerType:     string(kim.AnswerType),
		AnswerKind:     kind,
		TrackTitle:     exam.Title,
		SubjectTitle:   subjectTitle(exam.Subject),
		ExamYear:       year.AcademicYearLabel(),
		Grade:          grade,
		TopicPath:      topicPath(chain),
		KimNumber:      kim.Number,
		KimTitle:       strings.TrimSpace(kim.Title),
		KimDescription: strings.TrimSpace(kim.Description),
		KimPart:        kim.Part,
		KimAnswerType:  answerTypeLabel(kim.AnswerType),
		Difficulty:     difficultyLabel(in.Difficulty),
		StatementMD:    strings.TrimSpace(statementMD),
		Options:        orderedOptionContents(transformedOptions),
		Images:         images,
		AnswerDisplay:  strings.TrimSpace(in.AnswerDisplay),
		AnswerRules:    rules,
	}, nil
}

// taskSolutionAnswerKind возвращает выбранный тип проверки или пустую строку,
// если правила проверки ответа ещё не заданы.
func taskSolutionAnswerKind(spec json.RawMessage) (string, error) {
	if strings.TrimSpace(string(spec)) == "" {
		return "", nil
	}
	kind, err := answerSpecKind(spec)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(kind), nil
}

// FormatTaskAnswerRules форматирует answer_spec в человекочитаемый текст для
// подстановки в промпт. Отсутствующие или неполные правила не блокируют
// генерацию: модель определяет ответ самостоятельно. Для extended учитывает
// опубликованную рубрику; её отсутствие даёт явную фразу.
func (s *Service) formatTaskAnswerRules(
	ctx context.Context,
	spec json.RawMessage,
	kind string,
	options []TaskOptionInput,
	kim *KimNumber,
	year *ExamYear,
) (string, error) {
	var parsed taskSolutionSpec
	if trimmed := strings.TrimSpace(string(spec)); trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
			return "", invalid("answer_spec", "правила проверки должны быть корректным JSON")
		}
	}
	if strings.TrimSpace(kind) == "" {
		return "Правила проверки ответа не заданы — определи правильный итоговый ответ самостоятельно по условию задания, приложенным рисункам и вариантам ответа.", nil
	}

	var builder strings.Builder
	switch kind {
	case "number":
		builder.WriteString("Тип проверки: числовой ответ.\n")
		builder.WriteString("Допустимые ответы: " + listOrNone(parsed.Accepted) + ".\n")
		builder.WriteString("Единицы измерения: " + listOrNone(parsed.Units) + ".\n")
		builder.WriteString("Допуск: " + formatTolerance(parsed.Tolerance) + ".")
	case "text":
		builder.WriteString("Тип проверки: текстовый ответ.\n")
		builder.WriteString("Допустимые формулировки: " + listOrNone(parsed.Accepted) + ".\n")
		builder.WriteString("Учитывать регистр: " + yesNo(parsed.CaseSensitive) + ".\n")
		builder.WriteString("Не различать «ё» и «е»: " + yesNo(parsed.IgnoreYo) + ".\n")
		builder.WriteString("Не различать дефис и пробел: " + yesNo(parsed.IgnoreHyphen) + ".")
	case "digits":
		orderMatters := true
		if parsed.OrderMatters != nil {
			orderMatters = *parsed.OrderMatters
		}
		length := "не ограничена"
		if parsed.Length > 0 {
			length = strconv.Itoa(parsed.Length)
		}
		builder.WriteString("Тип проверки: ответ из цифр.\n")
		builder.WriteString("Допустимые последовательности цифр: " + listOrNone(parsed.Accepted) + ".\n")
		builder.WriteString("Длина последовательности: " + length + ".\n")
		builder.WriteString("Порядок цифр важен: " + yesNo(orderMatters) + ".")
	case "interval":
		builder.WriteString("Тип проверки: промежуток.\n")
		builder.WriteString("Допустимые промежутки: " + listOrNone(parsed.Accepted) + ".")
	case "choice":
		builder.WriteString("Тип проверки: выбор варианта.\n")
		builder.WriteString("Правильные варианты:\n")
		builder.WriteString(formatCorrectOptions(parsed.OptionIDs, options))
	case "extended":
		builder.WriteString("Тип проверки: развёрнутый ответ (проверяет методист).")
		rubric, err := s.GetActiveRubric(ctx, kim.ID, year.ID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return "", fmt.Errorf("прочитать опубликованную рубрику: %w", err)
		}
		if rubric == nil || len(rubric.Criteria) == 0 {
			builder.WriteString("\nОпубликованная рубрика для этого номера КИМ и учебного года не найдена: критерии проверки не заданы.")
			break
		}
		builder.WriteString("\nКритерии опубликованной рубрики (версия " + strconv.Itoa(rubric.Version) + "):\n")
		for _, criterion := range rubric.Criteria {
			fmt.Fprintf(&builder, "- %s (максимум %d): %s\n", criterion.Code, criterion.MaxPoints, criterion.Description)
		}
		return strings.TrimRight(builder.String(), "\n"), nil
	default:
		return "", invalid("answer_spec", "неизвестный тип правил проверки")
	}

	return builder.String(), nil
}

func subjectTitle(code string) string {
	for _, subject := range Subjects() {
		if subject.Code == code {
			return subject.Title
		}
	}

	return "не указан"
}

func answerTypeLabel(answerType AnswerType) string {
	switch answerType {
	case AnswerTypeShort:
		return "краткий ответ"
	case AnswerTypeExtended:
		return "развёрнутый ответ"
	default:
		return "не указан"
	}
}

func difficultyLabel(difficulty Difficulty) string {
	switch difficulty {
	case DifficultyEasy:
		return "лёгкое"
	case DifficultyMedium:
		return "среднее"
	case DifficultyHard:
		return "сложное"
	default:
		return "не указана"
	}
}

func orderedOptionContents(options []TaskOptionInput) []string {
	ordered := append([]TaskOptionInput(nil), options...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Position < ordered[j].Position
	})
	result := make([]string, 0, len(ordered))
	for _, option := range ordered {
		if content := strings.TrimSpace(option.ContentMD); content != "" {
			result = append(result, content)
		}
	}

	return result
}

func formatCorrectOptions(optionIDs []string, options []TaskOptionInput) string {
	ordered := append([]TaskOptionInput(nil), options...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Position < ordered[j].Position
	})
	correct := make(map[string]struct{}, len(optionIDs))
	for _, id := range optionIDs {
		correct[strings.TrimSpace(id)] = struct{}{}
	}
	lines := make([]string, 0, len(optionIDs))
	for _, option := range ordered {
		if _, ok := correct[option.ID.String()]; !ok {
			continue
		}
		lines = append(lines, "- "+strings.TrimSpace(option.ContentMD))
	}
	if len(lines) == 0 {
		return "правильные варианты не заданы"
	}

	return strings.Join(lines, "\n")
}

func formatTolerance(tolerance *taskSolutionTolerance) string {
	if tolerance == nil {
		return "не задан"
	}
	kind := tolerance.Type
	switch kind {
	case "absolute":
		kind = "абсолютный"
	case "relative":
		kind = "относительный"
	}

	return fmt.Sprintf("%s, значение %g", kind, tolerance.Value)
}

func listOrNone(items []string) string {
	cleaned := make([]string, 0, len(items))
	for _, item := range items {
		if value := strings.TrimSpace(item); value != "" {
			cleaned = append(cleaned, value)
		}
	}
	if len(cleaned) == 0 {
		return "не заданы"
	}

	return strings.Join(cleaned, ", ")
}

func yesNo(value bool) string {
	if value {
		return "да"
	}

	return "нет"
}

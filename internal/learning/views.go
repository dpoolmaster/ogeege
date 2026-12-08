package learning

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"oge-ege/internal/grading"
	"oge-ege/internal/shared/markdown"
	"oge-ege/internal/shared/render/ui"
)

func parseFormInt(value string) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0
	}

	return parsed
}

func cabinetNav(active string) []ui.NavGroup {
	return []ui.NavGroup{{
		Title: "Подготовка",
		Items: []ui.NavItem{
			{Label: "Сегодня", Href: "/app", Active: active == "today"},
			{Label: "Диагностика", Href: "/app/diagnostics", Active: active == "diagnostics"},
			{Label: "Пробник", Href: "/app/trial", Active: active == "trial"},
			{Label: "Практика", Href: "/app/practice", Active: active == "practice"},
			{Label: "Повторение", Href: "/app/review", Active: active == "review"},
			{Label: "Карта пробелов", Href: "/app/gaps", Active: active == "gaps"},
			{Label: "Прогресс", Href: "/app/progress", Active: active == "progress"},
			{Label: "План", Href: "/app/plan", Active: active == "plan"},
			{Label: "Цель", Href: "/app/goal", Active: active == "goal"},
		},
	}}
}

func selectClass(fieldError string) string {
	if fieldError != "" {
		return "v-field v-field--invalid"
	}

	return "v-field"
}

func ariaInvalid(fieldError string) string {
	if fieldError != "" {
		return "true"
	}

	return "false"
}

func kindLabel(kind ItemKind) string {
	switch kind {
	case KindDiagnostic:
		return "Диагностика"
	case KindTheory:
		return "Теория"
	case KindPractice:
		return "Практика"
	case KindReview:
		return "Повторение"
	default:
		return string(kind)
	}
}

func phaseLabel(phase Phase) string {
	switch phase {
	case PhaseDiagnostics:
		return "Диагностика"
	case PhaseBase:
		return "База"
	case PhasePractice:
		return "Практика"
	case PhaseReview:
		return "Повторение"
	default:
		return string(phase)
	}
}

func statusLabel(status ItemStatus) string {
	if status == ItemDone {
		return "выполнено"
	}

	return "запланировано"
}

func formatDate(value time.Time) string {
	return value.Format("02.01.2006")
}

func scoreText(value float64) string {
	if value == float64(int(value)) {
		return strconv.Itoa(int(value))
	}

	return strconv.FormatFloat(value, 'f', 1, 64)
}

func resultPercent(value, max float64) int {
	if max <= 0 {
		return 0
	}

	return int(value * 100 / max)
}

func answerText(answer *Answer) string {
	if answer == nil {
		return ""
	}

	return answer.RawAnswer
}

func itemTarget(item PlanItemView) string {
	switch {
	case item.TopicTitle != "":
		return item.TopicTitle
	case item.KimNumber > 0:
		return fmt.Sprintf("Номер КИМ %d", item.KimNumber)
	default:
		return "Общая подготовка"
	}
}

func resultRows(view ResultView) [][]string {
	rows := make([][]string, 0, len(view.Items))
	for _, item := range view.Items {
		result := "неверно"
		awarded := scoreText(item.Awarded) + " из " + scoreText(item.MaxPoints)
		reason := item.Reason
		switch item.Status {
		case AnswerPending:
			result = "ожидает проверки"
			awarded = "— из " + scoreText(item.MaxPoints)
			reason = "итоговый балл будет обновлён после проверки"
		case AnswerInReview:
			result = "проверяется методистом"
			awarded = "— из " + scoreText(item.MaxPoints)
			reason = "итоговый балл будет обновлён после проверки"
		case AnswerSubmitted:
			if strings.TrimSpace(item.RawAnswer) == "" {
				result = "пропущено"
				awarded = "— из " + scoreText(item.MaxPoints)
			} else {
				result = "сохранён"
			}
		default:
			if item.Correct {
				result = "верно"
			}
		}
		rows = append(rows, []string{
			strconv.Itoa(item.Position),
			strconv.Itoa(item.KimNumber),
			item.TopicTitle,
			result,
			awarded,
			reason,
		})
	}

	return rows
}

func sessionTitle(kind string) string {
	switch kind {
	case SessionKindPractice:
		return "Практика"
	case SessionKindReview:
		return "Работа над ошибками"
	default:
		return "Диагностика"
	}
}

func sessionResultTitle(kind string) string {
	return "Результат: " + strings.ToLower(sessionTitle(kind))
}

func sessionItemMeta(kind string) string {
	switch kind {
	case SessionKindPractice:
		return "Задание практики"
	case SessionKindReview:
		return "Задание повторения"
	default:
		return "Задание диагностики"
	}
}

func sessionFinishLabel(kind string) string {
	switch kind {
	case SessionKindPractice:
		return "Завершить практику"
	case SessionKindReview:
		return "Завершить повторение"
	default:
		return "Завершить диагностику"
	}
}

func sessionNav(kind string) string {
	switch kind {
	case SessionKindPractice:
		return "practice"
	case SessionKindReview:
		return "review"
	default:
		return "diagnostics"
	}
}

func choiceInputType(spec json.RawMessage) string {
	var payload struct {
		OptionIDs []string `json:"option_ids"`
	}
	if err := json.Unmarshal(spec, &payload); err == nil && len(payload.OptionIDs) > 1 {
		return "checkbox"
	}

	return "radio"
}

func answerHint(spec json.RawMessage) string {
	var payload struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(spec, &payload); err != nil {
		return ""
	}
	switch {
	case payload.Kind == "digits":
		return "Введите цифры по порядку"
	case grading.RequiresReview(payload.Kind):
		return "Развёрнутый ответ проверит методист; итоговый балл появится после проверки"
	default:
		return ""
	}
}

func isExtendedSpec(spec json.RawMessage) bool {
	var payload struct {
		Kind string `json:"kind"`
	}

	return json.Unmarshal(spec, &payload) == nil && grading.RequiresReview(payload.Kind)
}

func answerHasOption(answer *Answer, optionID uuid.UUID) bool {
	if answer == nil {
		return false
	}
	for _, value := range strings.FieldsFunc(answer.RawAnswer, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t'
	}) {
		if value == optionID.String() {
			return true
		}
	}

	return false
}

func deadlineText(value *time.Time) string {
	if value == nil {
		return "—"
	}

	return value.Format("02.01.2006 15:04")
}

func deadlineRFC(value *time.Time) string {
	if value == nil {
		return ""
	}

	return value.Format(time.RFC3339)
}

func remainingText(seconds int) string {
	if seconds <= 0 {
		return "Время истекло"
	}
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	if hours > 0 {
		return strconv.Itoa(hours) + " ч " + strconv.Itoa(minutes) + " мин"
	}

	return strconv.Itoa(minutes) + " мин"
}

func answerStatusLabel(status AnswerStatus) string {
	switch status {
	case AnswerPending:
		return "ожидает проверки"
	case AnswerInReview:
		return "проверяется методистом"
	case AnswerAIChecked:
		return "проверен автоматически"
	case AnswerReviewed:
		return "проверен методистом"
	case AnswerSubmitted:
		return "сохранён"
	case AnswerChecked:
		return "проверен"
	default:
		return string(status)
	}
}

func reviewStatusLabel(status string) string {
	switch status {
	case "pending":
		return "часть 2 проверяется"
	case "completed":
		return "часть 2 проверена"
	default:
		return "итоговый"
	}
}

func resultStatusLabel(status ResultStatus) string {
	if status == ResultPendingReview {
		return "ожидает проверки части 2"
	}

	return "итоговый"
}

func trialResultRows(view ResultView) [][]string {
	rows := make([][]string, 0, len(view.Items))
	for _, item := range view.Items {
		result := answerStatusLabel(item.Status)
		awarded := scoreText(item.Awarded) + " из " + scoreText(item.MaxPoints)
		reason := item.Reason
		switch {
		case item.NeedsReview:
			result = "ожидает проверки"
			reason = "ждёт проверки методиста"
			awarded = "— из " + scoreText(item.MaxPoints)
		case item.Status == AnswerChecked, item.Status == AnswerAIChecked, item.Status == AnswerReviewed:
			if item.Correct {
				result = "верно"
			} else {
				result = "неверно"
			}
		case item.Status == AnswerSubmitted:
			if strings.TrimSpace(item.RawAnswer) == "" {
				result = "пропущено"
			} else {
				result = item.Reason
			}
		}
		rows = append(rows, []string{
			strconv.Itoa(item.Position),
			strconv.Itoa(item.KimNumber),
			item.TopicTitle,
			result,
			awarded,
			reason,
		})
	}

	return rows
}

func criteriaText(criteria []CriterionAward) string {
	parts := make([]string, 0, len(criteria))
	for _, criterion := range criteria {
		parts = append(parts, criterion.Code+": "+scoreText(criterion.Points))
	}

	return strings.Join(parts, ", ")
}

func hasPart2Details(view ResultView) bool {
	for _, item := range view.Items {
		if item.Status == AnswerAIChecked || item.Status == AnswerReviewed || item.Status == AnswerInReview || item.Status == AnswerPending {
			return true
		}
	}

	return false
}

func trialResultTones(view ResultView) []ui.Tone {
	tones := make([]ui.Tone, 0, len(view.Items))
	for _, item := range view.Items {
		if item.NeedsReview {
			tones = append(tones, ui.ToneWarn)
			continue
		}
		tones = append(tones, "")
	}

	return tones
}

// renderStatementHTML выводит условие как безопасный Markdown с формулами.
// При ошибке рендера возвращается исходный текст без поломки остального экрана.
func renderStatementHTML(source string) string {
	html, err := markdown.Render(source)
	if err != nil {
		return templ.EscapeString(source)
	}

	return html
}

package progress

import (
	"fmt"
	"strconv"
	"strings"

	"oge-ege/internal/shared/render/ui"
)

// PageData содержит данные Templ-страницы прогресса.
type PageData struct {
	Brand    string
	Overview *Overview
	State    string
	Message  string
	Notice   string
	Error    string
}

const (
	stateOK          = "ok"
	stateEmpty       = "empty"
	stateNoGoal      = "no_goal"
	stateError       = "error"
	stateLoading     = "loading"
	stateUnavailable = "unavailable"
)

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

func formatScore(value float64) string {
	if value == float64(int(value)) {
		return strconv.Itoa(int(value))
	}

	return strconv.FormatFloat(value, 'f', 1, 64)
}

func formatMinutes(seconds int) string {
	minutes := seconds / 60
	if minutes < 1 && seconds > 0 {
		return "< 1 мин"
	}

	return strconv.Itoa(minutes) + " мин"
}

func formatPercent(value float64) string {
	return strconv.Itoa(int(value*100)) + "%"
}

func dynamicsLabel(dynamics string) string {
	switch dynamics {
	case "up":
		return "рост"
	case "down":
		return "снижение"
	case "flat":
		return "без изменений"
	case "unknown":
		return "не изучена"
	default:
		return "мало данных"
	}
}

func masteryText(studied bool, mastery float64) string {
	if !studied {
		return "не изучена"
	}

	return formatPercent(mastery)
}

func probabilityText(studied bool, probability float64) string {
	if !studied {
		return "не изучен"
	}

	return formatPercent(probability)
}

func forecastTone(low bool) ui.Tone {
	if low {
		return ui.ToneWarn
	}

	return ui.ToneOK
}

func forecastConfidenceText(low bool) string {
	if low {
		return "недостоверный прогноз"
	}

	return "прогноз устойчив"
}

func topicRows(rows []TopicRow) [][]string {
	result := make([][]string, 0, len(rows))
	for _, row := range rows {
		result = append(result, []string{
			row.Title,
			masteryText(row.Studied, row.Mastery),
			strconv.Itoa(row.Attempts),
			dynamicsLabel(row.Dynamics),
		})
	}

	return result
}

func kimRows(rows []KimRow) [][]string {
	result := make([][]string, 0, len(rows))
	for _, row := range rows {
		result = append(result, []string{
			strconv.Itoa(row.Number),
			probabilityText(row.Studied, row.Probability),
			strconv.Itoa(row.MaxPrimaryScore),
			formatScore(row.Contribution),
		})
	}

	return result
}

func contributionRows(rows []ForecastContribution) [][]string {
	result := make([][]string, 0, len(rows))
	for _, row := range rows {
		result = append(result, []string{
			strconv.Itoa(row.Number),
			formatPercent(row.Probability),
			strconv.Itoa(row.MaxPrimaryScore),
			formatScore(row.Contribution),
		})
	}

	return result
}

func priorityTopicTitles(rows []ForecastTopic) string {
	titles := make([]string, 0, len(rows))
	for _, row := range rows {
		titles = append(titles, row.Title)
	}

	return strings.Join(titles, ", ")
}

func forecastScoreText(view ForecastView) string {
	return fmt.Sprintf("%s из %s", formatScore(view.ExpectedPrimary), formatScore(view.MaxPrimary))
}

func forecastIntervalText(view ForecastView) string {
	return fmt.Sprintf("%s–%s", formatScore(view.IntervalLow), formatScore(view.IntervalHigh))
}

func forecastResultText(view ForecastView) string {
	parts := make([]string, 0, 2)
	if view.TestScore != nil {
		parts = append(parts, "Тестовый балл: "+strconv.Itoa(*view.TestScore))
	}
	if view.Grade != nil {
		parts = append(parts, "Оценка: "+strconv.Itoa(*view.Grade))
	}

	return strings.Join(parts, " · ")
}

package parent

import (
	"strconv"

	"oge-ege/internal/progress"
	"oge-ege/internal/shared/render/ui"
)

func parentNav(active string) []ui.NavGroup {
	return []ui.NavGroup{{
		Title: "Родителю",
		Items: []ui.NavItem{
			{Label: "Дети", Href: "/parent", Active: active == "children"},
			{Label: "Профиль", Href: "/account", Active: active == "account"},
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

func masteryText(studied bool, mastery float64) string {
	if !studied {
		return "не изучена"
	}

	return formatPercent(mastery)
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

func topicRows(rows []progress.TopicRow) [][]string {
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

func mockRows(rows []progress.MockSummary) [][]string {
	result := make([][]string, 0, len(rows))
	for _, row := range rows {
		test := "—"
		if row.TestScore != nil {
			test = strconv.Itoa(*row.TestScore)
		}
		result = append(result, []string{
			row.FinishedAt,
			formatScore(row.PrimaryScore) + " из " + formatScore(row.MaxScore),
			test,
		})
	}

	return result
}

func forecastIntervalText(low, high float64) string {
	return formatScore(low) + "–" + formatScore(high)
}

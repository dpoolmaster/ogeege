package progress

import (
	"sort"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/learning"
)

// localDate возвращает дату в часовом поясе как полночь UTC. Агрегаты хранят
// только календарную дату, поэтому часовой пояс влияет на разрез, а не на тип.
func localDate(value time.Time, loc *time.Location) time.Time {
	local := value.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

// startOfWeek возвращает понедельник недели, содержащей дату.
func startOfWeek(date time.Time) time.Time {
	weekday := int(date.Weekday())
	if weekday == 0 {
		weekday = 7
	}

	return date.AddDate(0, 0, -(weekday - 1))
}

// buildDailyStats раскладывает сессии и проверенные ответы по локальным датам.
func buildDailyStats(snapshot learning.ProgressSnapshot, loc *time.Location, now time.Time) []DailyStat {
	type bucket struct {
		tasks    int
		correct  int
		seconds  int
		sessions int
	}

	dateBySession := make(map[uuid.UUID]time.Time, len(snapshot.Sessions))
	buckets := make(map[time.Time]*bucket)
	for _, session := range snapshot.Sessions {
		finished := session.FinishedAt
		var duration int
		if finished != nil {
			duration = int(finished.Sub(session.StartedAt).Seconds())
		} else {
			duration = int(now.Sub(session.StartedAt).Seconds())
			finished = &now
		}
		if duration < 0 {
			duration = 0
		}
		date := localDate(*finished, loc)
		dateBySession[session.SessionID] = date
		item := buckets[date]
		if item == nil {
			item = &bucket{}
			buckets[date] = item
		}
		item.seconds += duration
		item.sessions++
	}

	for _, answer := range snapshot.Items {
		date, ok := dateBySession[answer.SessionID]
		if !ok {
			continue
		}
		item := buckets[date]
		if item == nil {
			item = &bucket{}
			buckets[date] = item
		}
		item.tasks++
		if answer.IsCorrect != nil && *answer.IsCorrect {
			item.correct++
		}
	}

	dates := make([]time.Time, 0, len(buckets))
	for date := range buckets {
		dates = append(dates, date)
	}
	sort.Slice(dates, func(i, j int) bool { return dates[i].Before(dates[j]) })

	stats := make([]DailyStat, 0, len(dates))
	for _, date := range dates {
		item := buckets[date]
		stats = append(stats, DailyStat{
			Date:     date,
			Tasks:    item.tasks,
			Correct:  item.correct,
			Seconds:  item.seconds,
			Sessions: item.sessions,
		})
	}

	return stats
}

// sumPeriod суммирует статистику за полуинтервал [from, to).
func sumPeriod(stats []DailyStat, from, to time.Time) PeriodStats {
	var period PeriodStats
	for _, stat := range stats {
		if stat.Date.Before(from) || !stat.Date.Before(to) {
			continue
		}
		period.Tasks += stat.Tasks
		period.Correct += stat.Correct
		period.Seconds += stat.Seconds
		period.Sessions += stat.Sessions
	}
	period.HasData = period.Tasks > 0 || period.Sessions > 0

	return period
}

// topicWindow — окно проверенных ответов темы за период.
type topicWindow struct {
	total   int
	correct int
}

// buildTopicRows собирает разрез по темам. Единицы без попыток помечаются как
// неизученные и не получают нулевое освоение.
func buildTopicRows(snapshot learning.ProgressSnapshot, loc *time.Location, weekStart, weekEnd time.Time) []TopicRow {
	mastery := make(map[uuid.UUID]learning.TopicMasterySnapshot, len(snapshot.TopicMastery))
	for _, record := range snapshot.TopicMastery {
		mastery[record.TopicID] = record
	}

	windows := make(map[uuid.UUID]*topicWindow)
	for _, item := range snapshot.Items {
		if item.TopicID == nil || item.CheckedAt == nil {
			continue
		}
		date := localDate(*item.CheckedAt, loc)
		if date.Before(weekStart) || !date.Before(weekEnd) {
			continue
		}
		bucket := windows[*item.TopicID]
		if bucket == nil {
			bucket = &topicWindow{}
			windows[*item.TopicID] = bucket
		}
		bucket.total++
		if item.IsCorrect != nil && *item.IsCorrect {
			bucket.correct++
		}
	}

	rows := make([]TopicRow, 0, len(snapshot.Priorities))
	for _, priority := range snapshot.Priorities {
		record := mastery[priority.TopicID]
		studied := record.Attempts > 0
		rows = append(rows, TopicRow{
			TopicID:  priority.TopicID,
			Title:    priority.Title,
			Mastery:  record.Mastery,
			Attempts: record.Attempts,
			Studied:  studied,
			Dynamics: topicDynamics(studied, record.Mastery, windows[priority.TopicID]),
		})
	}

	return rows
}

func topicDynamics(studied bool, mastery float64, window *topicWindow) string {
	if !studied {
		return "unknown"
	}
	if window == nil || window.total < 2 {
		return "insufficient"
	}
	rate := float64(window.correct) / float64(window.total)
	switch {
	case rate >= mastery+0.1:
		return "up"
	case rate <= mastery-0.1:
		return "down"
	default:
		return "flat"
	}
}

// buildKimRows собирает разрез по номерам КИМ с вкладом в первичный балл.
func buildKimRows(kims []content.KimNumber, mastery []learning.KimMasterySnapshot) []KimRow {
	records := make(map[uuid.UUID]learning.KimMasterySnapshot, len(mastery))
	for _, record := range mastery {
		records[record.KimNumberID] = record
	}

	sorted := make([]content.KimNumber, len(kims))
	copy(sorted, kims)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Number < sorted[j].Number })

	rows := make([]KimRow, 0, len(sorted))
	for _, kim := range sorted {
		record := records[kim.ID]
		studied := record.Attempts > 0
		probability := record.Mastery
		contribution := 0.0
		if studied {
			contribution = probability * float64(kim.MaxPrimaryScore)
		}
		rows = append(rows, KimRow{
			KimNumberID:     kim.ID,
			Number:          kim.Number,
			MaxPrimaryScore: kim.MaxPrimaryScore,
			Probability:     probability,
			Contribution:    contribution,
			Studied:         studied,
		})
	}

	return rows
}

// buildForecastTopics сортирует темы по потенциальному приросту первичного балла.
func buildForecastTopics(priorities []learning.TopicPrioritySnapshot, totalMax float64) []ForecastTopic {
	topics := make([]ForecastTopic, 0, len(priorities))
	for _, priority := range priorities {
		topics = append(topics, ForecastTopic{
			TopicID:  priority.TopicID,
			Title:    priority.Title,
			Gain:     priority.Weight * (1 - priority.Mastery) * totalMax,
			Mastery:  priority.Mastery,
			Attempts: priority.Attempts,
		})
	}
	sort.SliceStable(topics, func(i, j int) bool {
		if topics[i].Gain != topics[j].Gain {
			return topics[i].Gain > topics[j].Gain
		}

		return topics[i].Title < topics[j].Title
	})

	return topics
}

package learning

import (
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	maxIntervalDays = 60
	maxEase         = 2.5
	minEase         = 1.3
)

// NextReview рассчитывает интервал, легкость и дату следующего повторения темы.
func NextReview(intervalDays int, ease float64, success bool, now time.Time) (int, float64, time.Time) {
	if intervalDays <= 0 {
		intervalDays = defaultIntervalDays
	}
	if ease <= 0 {
		ease = defaultEase
	}

	if success {
		intervalDays = int(math.Round(float64(intervalDays) * ease))
		if intervalDays < 1 {
			intervalDays = 1
		}
		if intervalDays > maxIntervalDays {
			intervalDays = maxIntervalDays
		}
		ease = math.Min(ease+0.1, maxEase)
	} else {
		intervalDays = defaultIntervalDays
		ease = math.Max(ease-0.2, minEase)
	}

	return intervalDays, ease, now.AddDate(0, 0, intervalDays)
}

// topicIntervalState собирает сохранённые непустые ответы сессии по теме.
type topicIntervalState struct {
	answers []Answer
	blocked bool
}

func collectTopicIntervalStates(items []SessionItem, answers map[uuid.UUID]Answer) map[uuid.UUID]*topicIntervalState {
	states := make(map[uuid.UUID]*topicIntervalState)
	for _, item := range items {
		answer, ok := answers[item.ID]
		if !ok || strings.TrimSpace(answer.RawAnswer) == "" {
			continue
		}
		var snapshot TaskSnapshot
		if err := json.Unmarshal(item.TaskSnapshot, &snapshot); err != nil || snapshot.TopicID == nil {
			continue
		}
		state := states[*snapshot.TopicID]
		if state == nil {
			state = &topicIntervalState{}
			states[*snapshot.TopicID] = state
		}
		state.answers = append(state.answers, answer)
		if !isFinalAnswerStatus(answer.Status) {
			state.blocked = true
		}
	}

	return states
}

func transitionedToFinal(state *topicIntervalState, previous map[uuid.UUID]AnswerStatus) bool {
	for _, answer := range state.answers {
		prev, tracked := previous[answer.SessionItemID]
		if !tracked {
			continue
		}
		if isFinalAnswerStatus(answer.Status) && !isFinalAnswerStatus(prev) {
			return true
		}
	}

	return false
}

// applyCompletionIntervals обновляет интервалы тем, у которых на момент
// завершения сессии все сохранённые ответы уже получили итоговый вердикт.
func applyCompletionIntervals(
	userID uuid.UUID,
	topicMastery map[uuid.UUID]TopicMastery,
	items []SessionItem,
	answers map[uuid.UUID]Answer,
	finishedAt time.Time,
) []uuid.UUID {
	states := collectTopicIntervalStates(items, answers)

	return applyTopicIntervals(userID, topicMastery, states, nil, finishedAt, false)
}

// applyTransitionIntervals обновляет интервалы тем, по которым в результате
// перехода ответа в итоговый статус впервые получены все итоговые вердикты.
func applyTransitionIntervals(
	userID uuid.UUID,
	topicMastery map[uuid.UUID]TopicMastery,
	items []SessionItem,
	answers map[uuid.UUID]Answer,
	previous map[uuid.UUID]AnswerStatus,
	finishedAt time.Time,
) []uuid.UUID {
	states := collectTopicIntervalStates(items, answers)

	return applyTopicIntervals(userID, topicMastery, states, previous, finishedAt, true)
}

func applyTopicIntervals(
	userID uuid.UUID,
	topicMastery map[uuid.UUID]TopicMastery,
	states map[uuid.UUID]*topicIntervalState,
	previous map[uuid.UUID]AnswerStatus,
	finishedAt time.Time,
	requireTransition bool,
) []uuid.UUID {
	touched := make([]uuid.UUID, 0, len(states))
	for topicID, state := range states {
		if state.blocked {
			continue
		}
		if requireTransition && !transitionedToFinal(state, previous) {
			continue
		}
		success := true
		for _, answer := range state.answers {
			if answer.IsCorrect != nil && !*answer.IsCorrect {
				success = false
				break
			}
		}

		record := topicMastery[topicID]
		record.UserID = userID
		record.TopicID = topicID
		intervalDays, ease, nextReviewAt := NextReview(record.IntervalDays, record.Ease, success, finishedAt)
		record.IntervalDays = intervalDays
		record.Ease = ease
		record.NextReviewAt = &nextReviewAt
		if record.LastPracticedAt == nil || record.LastPracticedAt.Before(finishedAt) {
			practiced := finishedAt
			record.LastPracticedAt = &practiced
		}
		topicMastery[topicID] = record
		touched = append(touched, topicID)
	}

	return touched
}

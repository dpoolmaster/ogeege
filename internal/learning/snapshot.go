package learning

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/db"
)

// ProgressSnapshot — плоский снимок учебных фактов ученика за один учебный год.
//
// Структура не содержит указателей на entity других модулей: progress получает
// только идентификаторы и числа, поэтому типы таблиц learning не протекают в
// контракт потребителя.
type ProgressSnapshot struct {
	ExamYearID   uuid.UUID
	TopicMastery []TopicMasterySnapshot
	KimMastery   []KimMasterySnapshot
	Sessions     []SessionSnapshot
	Items        []ItemSnapshot
	MockResults  []MockResultSnapshot
	Plan         *PlanSnapshot
	Priorities   []TopicPrioritySnapshot
}

// TopicMasterySnapshot — освоение учебной единицы (темы).
type TopicMasterySnapshot struct {
	TopicID         uuid.UUID
	Mastery         float64
	Attempts        int
	Correct         int
	LastPracticedAt *time.Time
}

// KimMasterySnapshot — освоение номера КИМ.
type KimMasterySnapshot struct {
	KimNumberID     uuid.UUID
	Mastery         float64
	Attempts        int
	Correct         int
	LastPracticedAt *time.Time
}

// SessionSnapshot — завершённая сессия ученика.
type SessionSnapshot struct {
	SessionID       uuid.UUID
	ExamYearID      *uuid.UUID
	Kind            string
	Status          SessionStatus
	StartedAt       time.Time
	FinishedAt      *time.Time
	DurationSeconds int
	ScorePrimary    *float64
}

// ItemSnapshot — проверенный ответ на элемент сессии.
type ItemSnapshot struct {
	SessionID     uuid.UUID
	ItemID        uuid.UUID
	TaskID        uuid.UUID
	KimNumberID   uuid.UUID
	TopicID       *uuid.UUID
	MaxPoints     float64
	Status        AnswerStatus
	IsCorrect     *bool
	AwardedPoints float64
	CheckedAt     *time.Time
}

// MockResultSnapshot — результат завершённого пробника.
type MockResultSnapshot struct {
	SessionID    uuid.UUID
	ExamID       uuid.UUID
	FinishedAt   time.Time
	PrimaryScore float64
	MaxScore     float64
	TestScore    *int
	Grade        *int
	ResultStatus string
}

// PlanSnapshot — сводка активного плана подготовки.
type PlanSnapshot struct {
	PlanID        uuid.UUID
	ExamID        uuid.UUID
	ExamDate      time.Time
	TargetScore   int
	WeeklyMinutes int
	Version       int
	Weeks         int
	TotalItems    int
	DoneItems     int
}

// TopicPrioritySnapshot — приоритет повторения темы из BuildPriorities.
type TopicPrioritySnapshot struct {
	TopicID    uuid.UUID
	Title      string
	OrderIndex int
	Weight     float64
	Mastery    float64
	Attempts   int
	Priority   float64
}

// ProgressSnapshot возвращает снимок учебных фактов владельца за выбранный
// учебный год. Чтение идёт в одной транзакции по таблицам схемы learning,
// учитываются только итоговые статусы ответов.
func (s *Service) ProgressSnapshot(ctx context.Context, userID, examYearID uuid.UUID) (ProgressSnapshot, error) {
	snapshot := ProgressSnapshot{ExamYearID: examYearID}

	var topicMastery map[uuid.UUID]TopicMastery
	err := s.tx.WithTx(ctx, func(q db.Querier) error {
		sessions, err := s.repo.ListProgressSessions(ctx, q, userID, examYearID)
		if err != nil {
			return err
		}
		items, err := s.repo.ListProgressItems(ctx, q, userID, examYearID)
		if err != nil {
			return err
		}
		mocks, err := s.repo.ListProgressMockResults(ctx, q, userID, examYearID)
		if err != nil {
			return err
		}
		plan, err := s.repo.GetProgressPlan(ctx, q, userID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		topicRecords, kimRecords, err := s.loadMastery(ctx, q, userID)
		if err != nil {
			return err
		}

		snapshot.Sessions = sessions
		snapshot.Items = items
		snapshot.MockResults = mocks
		snapshot.Plan = plan
		topicMastery = topicRecords
		snapshot.TopicMastery = topicMasteryList(topicRecords)
		snapshot.KimMastery = kimMasteryList(kimRecords)

		return nil
	})
	if err != nil {
		return ProgressSnapshot{}, err
	}

	priorities, err := s.snapshotPriorities(ctx, examYearID, topicMastery)
	if err != nil {
		return ProgressSnapshot{}, err
	}
	snapshot.Priorities = priorities

	return snapshot, nil
}

// snapshotPriorities рассчитывает приоритеты тем через существующий
// BuildPriorities, чтобы не дублировать формулу в progress.
func (s *Service) snapshotPriorities(ctx context.Context, examYearID uuid.UUID, mastery map[uuid.UUID]TopicMastery) ([]TopicPrioritySnapshot, error) {
	year, err := s.content.GetExamYear(ctx, examYearID)
	if err != nil {
		return nil, ErrInsufficientContent
	}
	topics, err := s.listAllTopics(ctx, year.ExamID)
	if err != nil {
		return nil, err
	}
	kims, err := s.content.ListKimNumbers(ctx, content.KimNumberFilter{ExamYearID: &examYearID, Limit: contentPageLimit})
	if err != nil {
		return nil, err
	}
	links, err := s.content.ListKimTopicsByExamYear(ctx, examYearID)
	if err != nil {
		return nil, err
	}
	unitIDs, err := s.content.ListLearningUnits(ctx, examYearID, unitKinds())
	if err != nil {
		return nil, err
	}
	units := make(map[uuid.UUID]bool, len(unitIDs))
	for _, unitID := range unitIDs {
		units[unitID] = true
	}

	weights := ComputeTopicWeights(topics, kims, links)
	priorities := BuildPriorities(topics, units, weights, mastery, s.clock.Now())

	result := make([]TopicPrioritySnapshot, 0, len(priorities))
	for _, priority := range priorities {
		result = append(result, TopicPrioritySnapshot(priority))
	}

	return result, nil
}

func topicMasteryList(records map[uuid.UUID]TopicMastery) []TopicMasterySnapshot {
	result := make([]TopicMasterySnapshot, 0, len(records))
	for _, record := range records {
		result = append(result, TopicMasterySnapshot{
			TopicID:         record.TopicID,
			Mastery:         record.Mastery,
			Attempts:        record.Attempts,
			Correct:         record.Correct,
			LastPracticedAt: record.LastPracticedAt,
		})
	}

	return result
}

func kimMasteryList(records map[uuid.UUID]KimMastery) []KimMasterySnapshot {
	result := make([]KimMasterySnapshot, 0, len(records))
	for _, record := range records {
		result = append(result, KimMasterySnapshot{
			KimNumberID:     record.KimNumberID,
			Mastery:         record.Mastery,
			Attempts:        record.Attempts,
			Correct:         record.Correct,
			LastPracticedAt: record.LastPracticedAt,
		})
	}

	return result
}

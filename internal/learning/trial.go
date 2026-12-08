package learning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/billing"
	"oge-ege/internal/content"
	"oge-ege/internal/grading"
	"oge-ege/internal/shared/db"
)

// TrialStartData описывает экран старта пробника.
type TrialStartData struct {
	Available       bool
	Reason          string
	HasActive       bool
	ActiveSessionID uuid.UUID
	ActiveDeadline  *time.Time
	Year            int
	VariantTitle    string
	DurationMinutes int
	TaskCount       int
	History         []TrialHistoryItem
}

const trialHistoryLimit = 20

// TrialStartData собирает состояние экрана старта пробника.
func (s *Service) TrialStartData(ctx context.Context, userID uuid.UUID, examCode string) (TrialStartData, error) {
	data := TrialStartData{}
	history, err := s.trialHistory(ctx, userID)
	if err != nil {
		return TrialStartData{}, err
	}
	data.History = history

	exam, err := s.resolveExam(ctx, userID, examCode)
	if err != nil {
		return data, err
	}

	active, err := s.repo.GetInProgressSession(ctx, s.db, userID, exam.ID, SessionKindMock)
	if err == nil {
		expired, err := s.completeIfExpired(ctx, active)
		if err != nil {
			return TrialStartData{}, err
		}
		if !expired {
			data.HasActive = true
			data.ActiveSessionID = active.ID
			data.ActiveDeadline = active.DeadlineAt
		}
	} else if !errors.Is(err, ErrNotFound) {
		return TrialStartData{}, err
	}

	if !data.HasActive {
		limitReached, err := s.trialLimitReached(ctx, userID, exam.ID)
		if err != nil {
			return TrialStartData{}, err
		}
		if limitReached {
			data.Reason = "Бесплатный пробник трека уже использован. Оформите подписку, чтобы проходить пробники без ограничений."

			return data, nil
		}
	}

	year, err := s.resolveExamYear(ctx, userID, exam.ID)
	if err != nil {
		data.Reason = "Для выбранного учебного года нет опубликованного контента. Попробуйте позже."

		return data, nil
	}

	variant, err := s.resolveTrialVariant(ctx, exam.ID, year)
	if errors.Is(err, ErrTrialUnavailable) {
		data.Reason = "Для выбранного учебного года нет полного опубликованного пробника. Попробуйте позже."

		return data, nil
	}
	if err != nil {
		return TrialStartData{}, err
	}
	if _, err := s.trialScales(ctx, year.ID); errors.Is(err, ErrScaleUnavailable) {
		data.Reason = "Для учебного года не задана шкала перевода баллов. Пробник недоступен."

		return data, nil
	} else if err != nil {
		return TrialStartData{}, err
	}

	data.Available = true
	data.Year = year.Year
	data.VariantTitle = variant.Title
	data.DurationMinutes = variant.DurationMinutes
	data.TaskCount = len(variant.Tasks)

	return data, nil
}

// StartTrial создаёт или возобновляет сессию пробника.
func (s *Service) StartTrial(ctx context.Context, userID uuid.UUID, examCode string) (*Session, error) {
	exam, err := s.resolveExam(ctx, userID, examCode)
	if err != nil {
		return nil, err
	}

	active, err := s.repo.GetInProgressSession(ctx, s.db, userID, exam.ID, SessionKindMock)
	if err == nil {
		expired, err := s.completeIfExpired(ctx, active)
		if err != nil {
			return nil, err
		}
		if !expired {
			return active, nil
		}

		return active, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	limitReached, err := s.trialLimitReached(ctx, userID, exam.ID)
	if err != nil {
		return nil, err
	}
	if limitReached {
		return nil, ErrTrialLimitExceeded
	}

	year, err := s.resolveExamYear(ctx, userID, exam.ID)
	if err != nil {
		return nil, ErrTrialUnavailable
	}
	variant, err := s.resolveTrialVariant(ctx, exam.ID, year)
	if err != nil {
		return nil, err
	}
	if _, err := s.trialScales(ctx, year.ID); err != nil {
		return nil, err
	}

	yearID := year.ID
	kims, err := s.content.ListKimNumbers(ctx, content.KimNumberFilter{ExamYearID: &yearID, Limit: contentPageLimit})
	if err != nil {
		return nil, err
	}
	kimByID := make(map[uuid.UUID]content.KimNumber, len(kims))
	for _, kim := range kims {
		kimByID[kim.ID] = kim
	}

	now := s.clock.Now()
	deadline := now.Add(time.Duration(variant.DurationMinutes) * time.Minute)
	variantID := variant.ID
	session := &Session{
		UserID:     userID,
		ExamID:     exam.ID,
		ExamYearID: &yearID,
		Kind:       SessionKindMock,
		VariantID:  &variantID,
		Status:     SessionInProgress,
		StartedAt:  now,
		DeadlineAt: &deadline,
		CreatedAt:  now,
	}
	session.ID, err = newID()
	if err != nil {
		return nil, err
	}

	items := make([]SessionItem, 0, len(variant.Tasks))
	for index, position := range variant.Tasks {
		task, err := s.content.GetTask(ctx, position.TaskID)
		if err != nil {
			return nil, fmt.Errorf("прочитать задание пробника: %w", err)
		}
		kim, ok := kimByID[task.KimNumberID]
		if !ok {
			return nil, ErrTrialUnavailable
		}
		attachments, err := s.content.ListTaskAttachments(ctx, task.ID)
		if err != nil {
			return nil, err
		}
		options, err := s.content.ListTaskOptions(ctx, task.ID)
		if err != nil {
			return nil, err
		}
		var rubric *content.Rubric
		if grading.RequiresReview(snapshotDifficultyKind(task.AnswerSpec)) {
			rubric, err = s.content.GetActiveRubric(ctx, task.KimNumberID, year.ID)
			if err != nil && !errors.Is(err, content.ErrNotFound) {
				return nil, err
			}
		}
		snapshot := buildTaskSnapshot(*task, kim, attachments, options, rubric)
		snapshot.MaxPoints = float64(position.Points)
		raw, err := json.Marshal(snapshot)
		if err != nil {
			return nil, fmt.Errorf("собрать снимок задания: %w", err)
		}

		itemID, err := newID()
		if err != nil {
			return nil, err
		}
		items = append(items, SessionItem{
			ID:           itemID,
			SessionID:    session.ID,
			Position:     index + 1,
			TaskID:       task.ID,
			TaskSnapshot: raw,
			MaxPoints:    float64(position.Points),
			Status:       SessionItemPending,
		})
	}

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.CreateSession(ctx, q, session); err != nil {
			return err
		}

		return s.repo.CreateSessionItems(ctx, q, items)
	}); err != nil {
		return nil, err
	}

	return session, nil
}

// SaveTrialAnswer сохраняет ответ пробника без проверки.
func (s *Service) SaveTrialAnswer(ctx context.Context, userID, sessionID, itemID uuid.UUID, raw string) (AnswerResult, error) {
	session, err := s.repo.GetSessionByUser(ctx, s.db, sessionID, userID)
	if err != nil {
		return AnswerResult{}, err
	}
	if session.Kind != SessionKindMock {
		return AnswerResult{}, ErrNotFound
	}
	expired, err := s.completeIfExpired(ctx, session)
	if err != nil {
		return AnswerResult{}, err
	}
	if expired {
		return AnswerResult{}, ErrTrialExpired
	}
	if session.Status == SessionCompleted {
		return AnswerResult{}, ErrSessionCompleted
	}

	item, err := s.repo.GetSessionItem(ctx, s.db, sessionID, itemID)
	if err != nil {
		return AnswerResult{}, err
	}
	var snapshot TaskSnapshot
	if err := json.Unmarshal(item.TaskSnapshot, &snapshot); err != nil {
		return AnswerResult{}, fmt.Errorf("разобрать снимок задания: %w", err)
	}

	status := AnswerSubmitted
	if grading.RequiresReview(snapshotDifficultyKind(snapshot.AnswerSpec)) {
		canReview, err := s.canUseFeature(ctx, userID, session.ExamID, billing.FeatureExtendedReview)
		if err != nil {
			return AnswerResult{}, err
		}
		if canReview {
			status = AnswerPending
		} else {
			status = AnswerLocked
		}
	}
	now := s.clock.Now()
	answer := &Answer{
		SessionItemID:    item.ID,
		RawAnswer:        strings.TrimSpace(raw),
		NormalizedAnswer: "",
		Status:           status,
		AwardedPoints:    0,
		CheckKind:        snapshotDifficultyKind(snapshot.AnswerSpec),
		CreatedAt:        now,
	}
	answer.ID, err = newID()
	if err != nil {
		return AnswerResult{}, err
	}

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.UpsertAnswer(ctx, q, answer); err != nil {
			return err
		}

		return s.repo.MarkSessionItemAnswered(ctx, q, item.ID)
	}); err != nil {
		return AnswerResult{}, err
	}

	return AnswerResult{NextHref: s.nextItemHref(ctx, sessionID, session.Kind, item.Position)}, nil
}

// CompleteExpiredTrials завершает пробники с истёкшим дедлайном.
func (s *Service) CompleteExpiredTrials(ctx context.Context) (int, error) {
	sessions, err := s.repo.ListExpiredMockSessions(ctx, s.db, s.clock.Now(), 100)
	if err != nil {
		return 0, err
	}

	completed := 0
	for i := range sessions {
		session := sessions[i]
		if _, err := s.completeSession(ctx, &session); err != nil {
			s.logger.Error("не удалось завершить пробник по дедлайну", "session_id", session.ID, "error", err)
			continue
		}
		completed++
	}

	return completed, nil
}

func (s *Service) completeIfExpired(ctx context.Context, session *Session) (bool, error) {
	if session.Kind != SessionKindMock || session.DeadlineAt == nil {
		return false, nil
	}
	if s.clock.Now().Before(*session.DeadlineAt) {
		return false, nil
	}
	if _, err := s.completeSession(ctx, session); err != nil {
		return false, err
	}

	return true, nil
}

func (s *Service) resolveTrialVariant(ctx context.Context, examID uuid.UUID, year *content.ExamYear) (*content.Variant, error) {
	yearID := year.ID
	kims, err := s.content.ListKimNumbers(ctx, content.KimNumberFilter{ExamYearID: &yearID, Limit: contentPageLimit})
	if err != nil {
		return nil, err
	}
	if len(kims) == 0 {
		return nil, ErrTrialUnavailable
	}

	status := content.StatusPublished
	kind := content.VariantMock
	variants, err := s.content.ListVariants(ctx, content.VariantFilter{
		ExamYearID: &yearID, Status: &status, Kind: &kind, Limit: contentPageLimit,
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(variants, func(i, j int) bool {
		if !variants[i].CreatedAt.Equal(variants[j].CreatedAt) {
			return variants[i].CreatedAt.After(variants[j].CreatedAt)
		}

		return variants[i].ID.String() > variants[j].ID.String()
	})

	for i := range variants {
		variant, err := s.content.GetVariant(ctx, variants[i].ID)
		if err != nil {
			continue
		}
		complete, err := s.isCompleteMock(ctx, variant, year, kims)
		if err != nil {
			return nil, err
		}
		if complete {
			return variant, nil
		}
	}

	return nil, ErrTrialUnavailable
}

func (s *Service) isCompleteMock(ctx context.Context, variant *content.Variant, year *content.ExamYear, kims []content.KimNumber) (bool, error) {
	if variant.DurationMinutes <= 0 || len(variant.Tasks) != len(kims) {
		return false, nil
	}
	kimByID := make(map[uuid.UUID]content.KimNumber, len(kims))
	for _, kim := range kims {
		kimByID[kim.ID] = kim
	}

	seen := make(map[uuid.UUID]struct{}, len(variant.Tasks))
	for _, position := range variant.Tasks {
		task, err := s.content.GetTask(ctx, position.TaskID)
		if err != nil {
			return false, nil
		}
		if task.Status != content.StatusPublished || task.ExamYearID != year.ID {
			return false, nil
		}
		kim, ok := kimByID[task.KimNumberID]
		if !ok || position.Points != kim.MaxPrimaryScore {
			return false, nil
		}
		if _, duplicate := seen[task.KimNumberID]; duplicate {
			return false, nil
		}
		seen[task.KimNumberID] = struct{}{}
	}

	return len(seen) == len(kims), nil
}

func (s *Service) trialScales(ctx context.Context, examYearID uuid.UUID) ([]content.ScoreScale, error) {
	scales, err := s.content.ListScoreScales(ctx, examYearID)
	if err != nil {
		return nil, err
	}
	if len(scales) == 0 {
		return nil, ErrScaleUnavailable
	}

	return scales, nil
}

func (s *Service) applyScale(ctx context.Context, session *Session, items []SessionItem, result *SessionResult) error {
	if session.VariantID == nil {
		return ErrScaleUnavailable
	}
	variant, err := s.content.GetVariant(ctx, *session.VariantID)
	if err != nil {
		return ErrScaleUnavailable
	}
	scales, err := s.trialScales(ctx, variant.ExamYearID)
	if err != nil {
		return err
	}
	if result.PrimaryScore != math.Trunc(result.PrimaryScore) {
		return invalid("primary_score", "первичный балл пробника должен быть целым")
	}

	primary := int(result.PrimaryScore)
	var applied *content.ScoreScale
	for i := range scales {
		if scales[i].PrimaryScore == primary {
			applied = &scales[i]
			break
		}
	}
	if applied == nil {
		return ErrScaleUnavailable
	}

	snapshot := ScaleSnapshot{
		ExamYearID:   variant.ExamYearID,
		PrimaryScore: applied.PrimaryScore,
		TestScore:    applied.TestScore,
		Grade:        applied.Grade,
		MinThreshold: applied.MinThreshold,
		Rows:         make([]ScaleRow, 0, len(scales)),
	}
	for _, scale := range scales {
		snapshot.Rows = append(snapshot.Rows, ScaleRow{
			PrimaryScore: scale.PrimaryScore, TestScore: scale.TestScore, Grade: scale.Grade,
		})
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("собрать снимок шкалы: %w", err)
	}

	testScore := applied.TestScore
	result.TestScore = &testScore
	if applied.Grade != nil {
		grade := *applied.Grade
		result.Grade = &grade
	} else {
		result.Grade = nil
	}
	result.ScaleSnapshot = raw
	if hasExtendedItems(items) {
		result.Status = ResultPendingReview
	} else {
		result.Status = ResultFinal
	}

	return nil
}

// applySavedScale переводит первичный балл по сохранённому снимку шкалы.
// Возвращает false, если снимок не содержит полной шкалы.
func applySavedScale(result *SessionResult, raw json.RawMessage) bool {
	var snapshot ScaleSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil || len(snapshot.Rows) == 0 {
		return false
	}
	if result.PrimaryScore != math.Trunc(result.PrimaryScore) {
		return false
	}
	primary := int(result.PrimaryScore)
	var applied *ScaleRow
	for i := range snapshot.Rows {
		if snapshot.Rows[i].PrimaryScore == primary {
			applied = &snapshot.Rows[i]
			break
		}
	}
	if applied == nil {
		return false
	}

	testScore := applied.TestScore
	result.TestScore = &testScore
	if applied.Grade != nil {
		grade := *applied.Grade
		result.Grade = &grade
	} else {
		result.Grade = nil
	}
	snapshot.PrimaryScore = primary
	snapshot.TestScore = applied.TestScore
	snapshot.Grade = applied.Grade
	updated, err := json.Marshal(snapshot)
	if err != nil {
		return false
	}
	result.ScaleSnapshot = updated

	return true
}

func hasExtendedItems(items []SessionItem) bool {
	for _, item := range items {
		var snapshot TaskSnapshot
		if err := json.Unmarshal(item.TaskSnapshot, &snapshot); err != nil {
			continue
		}
		if grading.RequiresReview(snapshotDifficultyKind(snapshot.AnswerSpec)) {
			return true
		}
	}

	return false
}

func ensureExtendedAnswers(items []SessionItem, answers map[uuid.UUID]Answer, now time.Time) (map[uuid.UUID]Answer, error) {
	for _, item := range items {
		if _, ok := answers[item.ID]; ok {
			continue
		}
		var snapshot TaskSnapshot
		if err := json.Unmarshal(item.TaskSnapshot, &snapshot); err != nil {
			continue
		}
		if !grading.RequiresReview(snapshotDifficultyKind(snapshot.AnswerSpec)) {
			continue
		}
		id, err := newID()
		if err != nil {
			return nil, err
		}
		answers[item.ID] = Answer{
			ID:               id,
			SessionItemID:    item.ID,
			RawAnswer:        "",
			NormalizedAnswer: "",
			Status:           AnswerPending,
			AwardedPoints:    0,
			CheckKind:        string(content.AnswerTypeExtended),
			CreatedAt:        now,
		}
	}

	return answers, nil
}

func checkTrialAnswers(items []SessionItem, answers map[uuid.UUID]Answer, now time.Time) (map[uuid.UUID]Answer, error) {
	result := make(map[uuid.UUID]Answer, len(answers))
	for _, item := range items {
		answer, ok := answers[item.ID]
		if !ok {
			continue
		}
		if answer.Status != AnswerSubmitted {
			result[item.ID] = answer
			continue
		}

		var snapshot TaskSnapshot
		if err := json.Unmarshal(item.TaskSnapshot, &snapshot); err != nil {
			return nil, fmt.Errorf("разобрать снимок задания: %w", err)
		}
		checked, awarded, err := evaluateAnswer(snapshot, answer.RawAnswer)
		if err != nil {
			answer.Status = AnswerPending
			answer.IsCorrect = nil
			answer.AwardedPoints = 0
			answer.CheckedAt = nil
			result[item.ID] = answer
			continue
		}
		correct := checked.Correct
		answer.Status = AnswerChecked
		answer.NormalizedAnswer = checked.NormalizedAnswer
		answer.IsCorrect = &correct
		answer.AwardedPoints = awarded
		checkedAt := now
		answer.CheckedAt = &checkedAt
		result[item.ID] = answer
	}

	return result, nil
}

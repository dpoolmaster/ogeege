package learning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/content"
	"oge-ege/internal/grading"
	"oge-ege/internal/review"
	"oge-ege/internal/shared/db"
)

// ProcessPendingExtended проверяет ожидающие ответы части 2 и применяет результат.
func (s *Service) ProcessPendingExtended(ctx context.Context) (int, error) {
	if s.review == nil {
		return 0, nil
	}

	processed := 0
	for {
		var batch []PendingExtendedAnswer
		err := s.tx.WithTx(ctx, func(q db.Querier) error {
			items, err := s.repo.ListPendingExtendedAnswers(ctx, q, 20)
			if err != nil {
				return err
			}
			batch = items
			for i := range batch {
				if err := s.processPendingAnswer(ctx, q, &batch[i]); err != nil {
					return err
				}
			}

			return nil
		})
		if err != nil {
			return processed, err
		}
		processed += len(batch)
		if len(batch) == 0 {
			return processed, nil
		}
	}
}

func (s *Service) processPendingAnswer(ctx context.Context, q db.Querier, pending *PendingExtendedAnswer) error {
	var snapshot TaskSnapshot
	if err := json.Unmarshal(pending.Item.TaskSnapshot, &snapshot); err != nil {
		return fmt.Errorf("разобрать снимок задания части 2: %w", err)
	}
	if !grading.RequiresReview(snapshotDifficultyKind(snapshot.AnswerSpec)) {
		return nil
	}

	now := s.clock.Now()
	if s.ai == nil {
		return s.enqueueReview(ctx, q, pending, review.KindAIUnavailable, nil, now)
	}
	if strings.TrimSpace(snapshot.ReferenceSolutionMD) == "" || len(snapshot.Rubric) == 0 || !snapshot.AutoCheckable {
		return s.enqueueReview(ctx, q, pending, review.KindNoReference, nil, now)
	}

	result, err := s.ai.CheckExtended(ctx, ai.ExtendedCheckInput{
		UserID:              pending.Session.UserID,
		AnswerID:            pending.Answer.ID,
		Subject:             s.subjectForExam(ctx, pending.Session.ExamID),
		AnswerKind:          string(content.AnswerTypeExtended),
		StatementMD:         snapshot.StatementMD,
		ReferenceSolutionMD: snapshot.ReferenceSolutionMD,
		Answer:              pending.Answer.RawAnswer,
		MaxPoints:           pending.Item.MaxPoints,
		Criteria:            rubricCriteria(snapshot.Rubric),
	})
	if err != nil {
		return s.enqueueReview(ctx, q, pending, review.KindAIUnavailable, nil, now)
	}
	if result.Degraded {
		return s.enqueueReview(ctx, q, pending, degradeKind(result.DegradeReason), nil, now)
	}

	if result.NeedsHuman || result.Verdict == "unclear" || result.Confidence < s.aiHuman {
		kind := review.KindLowConfidence
		if result.Verdict == "unclear" {
			kind = review.KindUnclear
		}
		return s.enqueueReview(ctx, q, pending, kind, result, now)
	}

	previousStatus := pending.Answer.Status
	correct := result.AwardedPoints >= pending.Item.MaxPoints
	pending.Answer.AwardedPoints = result.AwardedPoints
	pending.Answer.IsCorrect = &correct
	pending.Answer.Criteria = criterionAwards(result.Criteria)
	pending.Answer.ReviewComment = result.Comment
	pending.Answer.Recommendations = result.Recommendations
	pending.Answer.Status = AnswerAIChecked
	pending.Answer.CheckedAt = &now
	if err := s.repo.UpsertAnswer(ctx, q, &pending.Answer); err != nil {
		return err
	}
	if err := s.applyAnswerProgress(ctx, q, pending.Session.UserID, &pending.Session, pending.Item, pending.Answer, previousStatus, now); err != nil {
		return err
	}
	auditShare := s.auditShare
	if result.Confidence < s.aiAutoApprove {
		auditShare = math.Min(1, auditShare*2)
	}
	if s.shouldAudit(auditShare) {
		if err := s.enqueueReview(ctx, q, pending, review.KindAudit, result, now); err != nil {
			return err
		}
	}

	return s.recalculateTrialResult(ctx, q, pending.Session.ID)
}

func (s *Service) enqueueReview(ctx context.Context, q db.Querier, pending *PendingExtendedAnswer, kind review.Kind, result *ai.ExtendedCheckResult, now time.Time) error {
	var snapshot TaskSnapshot
	_ = json.Unmarshal(pending.Item.TaskSnapshot, &snapshot)

	snapshotPayload, err := json.Marshal(map[string]any{
		"position":              pending.Item.Position,
		"statement_md":          snapshot.StatementMD,
		"answer":                pending.Answer.RawAnswer,
		"reference_solution_md": snapshot.ReferenceSolutionMD,
		"rubric":                snapshot.Rubric,
		"max_points":            pending.Item.MaxPoints,
	})
	if err != nil {
		return fmt.Errorf("собрать снимок работы: %w", err)
	}
	draft := json.RawMessage(`{}`)
	if result != nil {
		raw, err := json.Marshal(result)
		if err != nil {
			return fmt.Errorf("собрать черновик AI: %w", err)
		}
		draft = raw
	}

	if _, _, err := s.review.Enqueue(ctx, review.EnqueueInput{
		Kind: kind, RefID: pending.Answer.ID, Snapshot: snapshotPayload, AIDraft: draft,
		MaxPoints: pending.Item.MaxPoints,
	}); err != nil {
		return err
	}

	if kind != review.KindAudit {
		pending.Answer.Status = AnswerInReview
		if err := s.repo.UpsertAnswer(ctx, q, &pending.Answer); err != nil {
			return err
		}

		return s.recalculateTrialResult(ctx, q, pending.Session.ID)
	}

	return nil
}

// ApplyDecision применяет решение методиста к ответу и результату сессии.
func (s *Service) ApplyDecision(ctx context.Context, answerID uuid.UUID, points float64, comment string, criteria []CriterionAward) error {
	return s.tx.WithTx(ctx, func(q db.Querier) error {
		return s.ApplyDecisionTx(ctx, q, answerID, points, comment, criteria)
	})
}

// ApplyDecisionTx применяет решение методиста в переданной транзакции.
func (s *Service) ApplyDecisionTx(ctx context.Context, q db.Querier, answerID uuid.UUID, points float64, comment string, criteria []CriterionAward) error {
	if err := s.repo.LockAnswer(ctx, q, answerID); err != nil {
		return err
	}
	answer, err := s.repo.GetAnswer(ctx, q, answerID)
	if err != nil {
		return err
	}
	item, err := s.repo.GetSessionItemByID(ctx, q, answer.SessionItemID)
	if err != nil {
		return err
	}
	session, err := s.repo.GetSession(ctx, q, item.SessionID)
	if err != nil {
		return err
	}
	if points < 0 || points > item.MaxPoints {
		return fmt.Errorf("балл должен быть от 0 до %g", item.MaxPoints)
	}
	var snapshot TaskSnapshot
	_ = json.Unmarshal(item.TaskSnapshot, &snapshot)
	criteria, err = validateDecisionCriteria(criteria, points, snapshot.Rubric)
	if err != nil {
		return err
	}
	now := s.clock.Now()
	previousStatus := answer.Status
	correct := points >= item.MaxPoints
	answer.AwardedPoints = points
	answer.IsCorrect = &correct
	answer.Status = AnswerReviewed
	answer.ReviewComment = comment
	answer.ReviewedAt = &now
	answer.Criteria = criteria
	if answer.CheckedAt == nil {
		answer.CheckedAt = &now
	}
	if err := s.repo.UpsertAnswer(ctx, q, answer); err != nil {
		return err
	}
	if err := s.applyAnswerProgress(ctx, q, session.UserID, session, *item, *answer, previousStatus, now); err != nil {
		return err
	}

	return s.recalculateTrialResult(ctx, q, item.SessionID)
}

// validateDecisionCriteria проверяет разбивку по критериям решения методиста.
// Пустая разбивка допустима: тогда балл применяется без критериев.
func validateDecisionCriteria(criteria []CriterionAward, points float64, rubric []RubricCriterionSnapshot) ([]CriterionAward, error) {
	if len(criteria) == 0 {
		return nil, nil
	}
	maxByCode := make(map[string]float64, len(rubric))
	for _, criterion := range rubric {
		maxByCode[criterion.Code] = criterion.MaxPoints
	}
	sum := 0.0
	seen := make(map[string]struct{}, len(criteria))
	for _, criterion := range criteria {
		if _, duplicate := seen[criterion.Code]; duplicate {
			return nil, fmt.Errorf("%w: критерий %q повторяется", ErrInvalidCriteria, criterion.Code)
		}
		seen[criterion.Code] = struct{}{}
		if criterion.Points < 0 {
			return nil, fmt.Errorf("%w: балл критерия %q отрицательный", ErrInvalidCriteria, criterion.Code)
		}
		if maxPoints, ok := maxByCode[criterion.Code]; ok && criterion.Points > maxPoints {
			return nil, fmt.Errorf("%w: балл критерия %q выше максимума %g", ErrInvalidCriteria, criterion.Code, maxPoints)
		}
		sum += criterion.Points
	}
	if math.Abs(sum-points) > 0.001 {
		return nil, fmt.Errorf("%w: сумма критериев %g не равна итоговому баллу %g", ErrInvalidCriteria, sum, points)
	}

	return criteria, nil
}

// SubmitAppeal подаёт апелляцию ученика на проверенный развёрнутый ответ.
func (s *Service) SubmitAppeal(ctx context.Context, userID, sessionID, itemID uuid.UUID, comment string) (*review.Appeal, error) {
	if s.review == nil {
		return nil, ErrAnswerNotReviewed
	}
	session, err := s.repo.GetSessionByUser(ctx, s.db, sessionID, userID)
	if err != nil {
		return nil, err
	}
	if (session.Kind != SessionKindMock && session.Kind != SessionKindPractice) || session.Status != SessionCompleted {
		return nil, ErrNotFound
	}
	item, err := s.repo.GetSessionItem(ctx, s.db, sessionID, itemID)
	if err != nil {
		return nil, err
	}
	answer, err := s.repo.GetAnswerByItem(ctx, s.db, item.ID)
	if err != nil {
		return nil, err
	}
	if answer.Status != AnswerAIChecked && answer.Status != AnswerReviewed {
		return nil, ErrAnswerNotReviewed
	}
	reviewedAt := answer.ReviewedAt
	if reviewedAt == nil {
		reviewedAt = answer.CheckedAt
	}
	if reviewedAt == nil || s.clock.Now().Sub(*reviewedAt) > appealWindow {
		return nil, ErrAppealWindowClosed
	}

	var snapshot TaskSnapshot
	if err := json.Unmarshal(item.TaskSnapshot, &snapshot); err != nil {
		return nil, fmt.Errorf("разобрать снимок задания: %w", err)
	}
	snapshotPayload, err := json.Marshal(map[string]any{
		"position":              item.Position,
		"statement_md":          snapshot.StatementMD,
		"answer":                answer.RawAnswer,
		"reference_solution_md": snapshot.ReferenceSolutionMD,
		"rubric":                snapshot.Rubric,
		"max_points":            item.MaxPoints,
	})
	if err != nil {
		return nil, fmt.Errorf("собрать снимок апелляции: %w", err)
	}

	appeal, _, err := s.review.EnqueueAppeal(ctx, review.AppealInput{
		AnswerID: answer.ID, UserID: userID, Comment: comment,
		Snapshot: snapshotPayload, MaxPoints: item.MaxPoints,
	})
	if errors.Is(err, review.ErrConflict) {
		return nil, ErrAppealExists
	}
	if err != nil {
		return nil, err
	}

	return appeal, nil
}

// ReviewByID возвращает работу очереди, если ответ принадлежит ученику.
func (s *Service) ReviewByID(ctx context.Context, userID, reviewID uuid.UUID) (*review.QueueItem, error) {
	if s.review == nil {
		return nil, ErrNotFound
	}
	item, err := s.review.Get(ctx, reviewID)
	if err != nil {
		return nil, ErrNotFound
	}
	answer, err := s.repo.GetAnswer(ctx, s.db, item.RefID)
	if err != nil {
		return nil, ErrNotFound
	}
	sessionItem, err := s.repo.GetSessionItemByID(ctx, s.db, answer.SessionItemID)
	if err != nil {
		return nil, ErrNotFound
	}
	if _, err := s.repo.GetSessionByUser(ctx, s.db, sessionItem.SessionID, userID); err != nil {
		return nil, ErrNotFound
	}

	return item, nil
}

func (s *Service) recalculateTrialResult(ctx context.Context, q db.Querier, sessionID uuid.UUID) error {
	session, err := s.repo.GetSession(ctx, q, sessionID)
	if err != nil {
		return err
	}
	items, err := s.repo.ListSessionItems(ctx, q, sessionID)
	if err != nil {
		return err
	}
	answers, err := s.repo.ListAnswers(ctx, q, sessionID)
	if err != nil {
		return err
	}
	answerByItem := make(map[uuid.UUID]Answer, len(answers))
	for _, answer := range answers {
		answerByItem[answer.SessionItemID] = answer
	}

	previousStatus := ResultStatus("")
	existing, err := s.repo.GetSessionResult(ctx, q, sessionID)
	switch {
	case err == nil:
		previousStatus = existing.Status
	case errors.Is(err, ErrNotFound):
	default:
		return err
	}

	pending := hasPendingExtendedAnswers(items, answerByItem)
	locked := hasLockedExtendedAnswers(items, answerByItem)
	result, payload := buildResult(sessionID, items, answerByItem)
	if pending {
		result.Status = ResultPendingReview
	}
	if locked {
		result.Status = ResultPartial
	}
	if session.Kind == SessionKindMock {
		if pending {
			result.Status = ResultPendingReview
		} else {
			applied := false
			if existing, err := s.repo.GetSessionResult(ctx, q, sessionID); err == nil {
				applied = applySavedScale(result, existing.ScaleSnapshot)
			} else if !errors.Is(err, ErrNotFound) {
				return err
			}
			if !applied {
				if err := s.applyScale(ctx, session, items, result); err != nil {
					return err
				}
			}
			result.Status = ResultFinal
		}
	}
	result.Breakdown = payload
	if err := s.repo.UpdateSessionScore(ctx, q, sessionID, result.PrimaryScore); err != nil {
		return err
	}
	if err := s.repo.UpsertSessionResult(ctx, q, result); err != nil {
		return err
	}

	if shouldNotifyReviewResult(previousStatus, result.Status) {
		if err := s.notifyReviewResult(ctx, q, session); err != nil {
			return err
		}
	}

	return nil
}

func (s *Service) shouldAudit(share float64) bool {
	if share <= 0 {
		return false
	}

	return rand.Float64() < share
}

func (s *Service) subjectForExam(ctx context.Context, examID uuid.UUID) string {
	exam, err := s.content.GetExam(ctx, examID)
	if err != nil {
		return ""
	}

	return exam.Subject
}

func rubricCriteria(criteria []RubricCriterionSnapshot) []ai.RubricCriterion {
	result := make([]ai.RubricCriterion, 0, len(criteria))
	for _, criterion := range criteria {
		result = append(result, ai.RubricCriterion{
			Code: criterion.Code, Description: criterion.Description, MaxPoints: criterion.MaxPoints,
		})
	}

	return result
}

func criterionAwards(criteria []ai.CriterionScore) []CriterionAward {
	result := make([]CriterionAward, 0, len(criteria))
	for _, criterion := range criteria {
		result = append(result, CriterionAward{Code: criterion.Code, Points: criterion.Points})
	}

	return result
}

func degradeKind(reason ai.DegradeReason) review.Kind {
	switch reason {
	case ai.DegradeBudget:
		return review.KindBudget
	case ai.DegradeNoReference, ai.DegradeTemplate:
		return review.KindNoReference
	default:
		return review.KindAIUnavailable
	}
}

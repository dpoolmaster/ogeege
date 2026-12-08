package learning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/grading"
)

// trialHistory собирает историю завершённых пробников ученика.
func (s *Service) trialHistory(ctx context.Context, userID uuid.UUID) ([]TrialHistoryItem, error) {
	rows, err := s.repo.ListCompletedMockSessions(ctx, s.db, userID, trialHistoryLimit)
	if err != nil {
		return nil, err
	}

	titles := make(map[uuid.UUID]string, len(rows))
	items := make([]TrialHistoryItem, 0, len(rows))
	for _, row := range rows {
		title, ok := titles[row.ExamID]
		if !ok {
			exam, err := s.content.GetExam(ctx, row.ExamID)
			if err != nil {
				return nil, fmt.Errorf("прочитать трек пробника: %w", err)
			}
			title = exam.Title
			titles[row.ExamID] = title
		}
		items = append(items, TrialHistoryItem{
			SessionID:    row.SessionID,
			FinishedAt:   row.FinishedAt,
			ExamTitle:    title,
			PrimaryScore: row.PrimaryScore,
			MaxScore:     row.MaxScore,
			TestScore:    row.TestScore,
			Grade:        row.Grade,
			Status:       ResultStatus(row.ResultStatus),
		})
	}

	return items, nil
}

type trialReviewPlan struct {
	data    TrialReviewData
	tasks   []content.Task
	active  *Session
	pending map[int]struct{}
}

// planTrialReview делит проверенные ошибки пробника на доступные и недоступные.
func (s *Service) planTrialReview(ctx context.Context, userID uuid.UUID, session *Session, structure *examStructure) (trialReviewPlan, error) {
	plan := trialReviewPlan{pending: map[int]struct{}{}}

	active, err := s.repo.GetInProgressSession(ctx, s.db, userID, session.ExamID, SessionKindReview)
	if err == nil {
		plan.active = active
		plan.data.HasActive = true
		plan.data.ActiveSessionID = active.ID
	} else if !errors.Is(err, ErrNotFound) {
		return trialReviewPlan{}, err
	}

	items, err := s.repo.ListSessionItems(ctx, s.db, session.ID)
	if err != nil {
		return trialReviewPlan{}, err
	}
	answers, err := s.repo.ListAnswers(ctx, s.db, session.ID)
	if err != nil {
		return trialReviewPlan{}, err
	}
	answerByItem := make(map[uuid.UUID]Answer, len(answers))
	for _, answer := range answers {
		answerByItem[answer.SessionItemID] = answer
	}
	deferred := make(map[uuid.UUID]struct{}, len(items))
	for _, item := range items {
		var snapshot TaskSnapshot
		if err := json.Unmarshal(item.TaskSnapshot, &snapshot); err != nil {
			continue
		}
		if !grading.RequiresReview(snapshotDifficultyKind(snapshot.AnswerSpec)) {
			continue
		}
		deferred[item.TaskID] = struct{}{}
		if answer, ok := answerByItem[item.ID]; ok && (answer.Status == AnswerPending || answer.Status == AnswerInReview) {
			plan.pending[item.Position] = struct{}{}
		}
	}
	plan.data.PendingCount = len(plan.pending)

	taskIDs, err := s.repo.ListIncorrectTaskIDsForSession(ctx, s.db, session.ID)
	if err != nil {
		return trialReviewPlan{}, err
	}

	for _, taskID := range taskIDs {
		if _, ok := deferred[taskID]; ok {
			continue
		}
		plan.data.ErrorCount++
		task, err := s.content.GetTask(ctx, taskID)
		if err != nil {
			if errors.Is(err, content.ErrNotFound) {
				plan.data.UnavailableCount++
				continue
			}

			return trialReviewPlan{}, err
		}
		if task.Status != content.StatusPublished || !task.IsPublic || task.ExamYearID != structure.Year.ID {
			plan.data.UnavailableCount++
			continue
		}
		if !answerSpecSupports(task.AnswerSpec) {
			plan.data.UnavailableCount++
			continue
		}
		plan.tasks = append(plan.tasks, *task)
	}

	plan.data.Available = plan.data.HasActive || len(plan.tasks) > 0
	if !plan.data.Available {
		if plan.data.ErrorCount == 0 {
			plan.data.Reason = "В этом пробнике нет проверенных ошибок части 1 для разбора."
		} else {
			plan.data.Reason = "Все ошибки этого пробника стали недоступны в банке заданий."
		}
	}

	return plan, nil
}

// StartTrialReview создаёт или возобновляет разбор ошибок завершённого пробника.
func (s *Service) StartTrialReview(ctx context.Context, userID, sessionID uuid.UUID) (*Session, error) {
	session, err := s.repo.GetSessionByUser(ctx, s.db, sessionID, userID)
	if err != nil {
		return nil, err
	}
	if session.Kind != SessionKindMock || session.Status != SessionCompleted {
		return nil, ErrNotFound
	}

	year, err := s.sessionExamYear(ctx, session)
	if err != nil {
		return nil, err
	}
	structure, err := s.loadStructure(ctx, session.ExamID, year)
	if err != nil {
		return nil, err
	}
	plan, err := s.planTrialReview(ctx, userID, session, structure)
	if err != nil {
		return nil, err
	}
	if plan.active != nil {
		return plan.active, nil
	}
	if len(plan.tasks) == 0 {
		return nil, ErrNoReviewTasks
	}

	tasks := plan.tasks
	if len(tasks) > defaultPracticeSize {
		tasks = tasks[:defaultPracticeSize]
	}

	return s.createSessionFromTasks(ctx, userID, session.ExamID, SessionKindReview, tasks, structure, nil)
}

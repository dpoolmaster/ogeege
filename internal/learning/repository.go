package learning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"oge-ege/internal/shared/db"
)

// Repository описывает доступ к таблицам схемы learning.
type Repository interface {
	CreatePlan(ctx context.Context, q db.Querier, plan *Plan) error
	GetActivePlan(ctx context.Context, q db.Querier, userID uuid.UUID) (*Plan, error)
	ListActivePlans(ctx context.Context, q db.Querier, limit int) ([]Plan, error)
	SupersedeActivePlans(ctx context.Context, q db.Querier, userID uuid.UUID, now time.Time) error
	UpdatePlanLastReplanned(ctx context.Context, q db.Querier, planID uuid.UUID, now time.Time) error
	CountPendingPlanItems(ctx context.Context, q db.Querier, userID uuid.UUID, weekStart time.Time, dayOfWeek int) (int, error)

	CreateWeeks(ctx context.Context, q db.Querier, weeks []Week) error
	ListWeeks(ctx context.Context, q db.Querier, planID uuid.UUID) ([]Week, error)
	CreateItems(ctx context.Context, q db.Querier, items []PlanItem) error
	ListItemsByPlan(ctx context.Context, q db.Querier, planID uuid.UUID) ([]PlanItem, error)
	MarkItemDone(ctx context.Context, q db.Querier, itemID, userID uuid.UUID) error

	CreateSession(ctx context.Context, q db.Querier, session *Session) error
	CreateSessionItems(ctx context.Context, q db.Querier, items []SessionItem) error
	GetSession(ctx context.Context, q db.Querier, id uuid.UUID) (*Session, error)
	GetSessionByUser(ctx context.Context, q db.Querier, id, userID uuid.UUID) (*Session, error)
	GetInProgressSession(ctx context.Context, q db.Querier, userID, examID uuid.UUID, kind string) (*Session, error)
	GetPlanItemForUser(ctx context.Context, q db.Querier, itemID, userID uuid.UUID) (*PlanItem, uuid.UUID, error)
	ListDueTopicIDs(ctx context.Context, q db.Querier, userID uuid.UUID, now time.Time) ([]uuid.UUID, error)
	ListIncorrectTaskIDs(ctx context.Context, q db.Querier, userID uuid.UUID) ([]uuid.UUID, error)
	ListIncorrectTaskIDsForSession(ctx context.Context, q db.Querier, sessionID uuid.UUID) ([]uuid.UUID, error)
	ListCompletedMockSessions(ctx context.Context, q db.Querier, userID uuid.UUID, limit int) ([]TrialHistoryRow, error)
	ListSessionsByUser(ctx context.Context, q db.Querier, userID uuid.UUID, limit int) ([]SessionSummary, error)
	ListSessionItems(ctx context.Context, q db.Querier, sessionID uuid.UUID) ([]SessionItem, error)
	GetSessionItem(ctx context.Context, q db.Querier, sessionID, itemID uuid.UUID) (*SessionItem, error)
	ListAnswers(ctx context.Context, q db.Querier, sessionID uuid.UUID) ([]Answer, error)
	GetAnswer(ctx context.Context, q db.Querier, id uuid.UUID) (*Answer, error)
	GetAnswerByItem(ctx context.Context, q db.Querier, itemID uuid.UUID) (*Answer, error)
	GetSessionItemByID(ctx context.Context, q db.Querier, id uuid.UUID) (*SessionItem, error)
	UpsertAnswer(ctx context.Context, q db.Querier, answer *Answer) error
	LockAnswer(ctx context.Context, q db.Querier, answerID uuid.UUID) error
	MarkSessionItemAnswered(ctx context.Context, q db.Querier, itemID uuid.UUID) error
	CompleteSession(ctx context.Context, q db.Querier, sessionID uuid.UUID, now time.Time, score float64) (bool, error)
	UpdateSessionScore(ctx context.Context, q db.Querier, sessionID uuid.UUID, score float64) error
	ListExpiredMockSessions(ctx context.Context, q db.Querier, now time.Time, limit int) ([]Session, error)
	ListPendingExtendedAnswers(ctx context.Context, q db.Querier, limit int) ([]PendingExtendedAnswer, error)

	UpsertTopicMastery(ctx context.Context, q db.Querier, mastery *TopicMastery) error
	ListTopicMastery(ctx context.Context, q db.Querier, userID uuid.UUID) ([]TopicMastery, error)
	UpsertKimMastery(ctx context.Context, q db.Querier, mastery *KimMastery) error
	ListKimMastery(ctx context.Context, q db.Querier, userID uuid.UUID) ([]KimMastery, error)
	LockUserProgress(ctx context.Context, q db.Querier, userID uuid.UUID) error

	ListProgressSessions(ctx context.Context, q db.Querier, userID, examYearID uuid.UUID) ([]SessionSnapshot, error)
	ListProgressItems(ctx context.Context, q db.Querier, userID, examYearID uuid.UUID) ([]ItemSnapshot, error)
	ListProgressMockResults(ctx context.Context, q db.Querier, userID, examYearID uuid.UUID) ([]MockResultSnapshot, error)
	GetProgressPlan(ctx context.Context, q db.Querier, userID uuid.UUID) (*PlanSnapshot, error)

	UpsertSessionResult(ctx context.Context, q db.Querier, result *SessionResult) error
	GetSessionResult(ctx context.Context, q db.Querier, sessionID uuid.UUID) (*SessionResult, error)
	HasCompletedDiagnostic(ctx context.Context, q db.Querier, userID, examID uuid.UUID) (bool, error)

	CountTaskSessionItems(ctx context.Context, q db.Querier, taskID uuid.UUID) (int, error)
	CountSessionItemsWithImage(ctx context.Context, q db.Querier, key string) (int, error)
	CountVariantSessions(ctx context.Context, q db.Querier, variantID uuid.UUID) (int, error)
	CountTopicMasteryByTopic(ctx context.Context, q db.Querier, topicID uuid.UUID) (int, error)
	CountTopicPlanItems(ctx context.Context, q db.Querier, topicID uuid.UUID) (int, error)
	CountKimMasteryByKimNumber(ctx context.Context, q db.Querier, kimNumberID uuid.UUID) (int, error)
	CountKimPlanItems(ctx context.Context, q db.Querier, kimNumberID uuid.UUID) (int, error)
	CountExamYearSessions(ctx context.Context, q db.Querier, examYearID uuid.UUID) (int, error)
	CountExamSessions(ctx context.Context, q db.Querier, examID uuid.UUID) (int, error)
	CountSessions(ctx context.Context, q db.Querier, from, to time.Time) (int, error)
	CountExamPlans(ctx context.Context, q db.Querier, examID uuid.UUID) (int, error)
	CountTrialSessions(ctx context.Context, q db.Querier, userID, examID uuid.UUID) (int, error)
	UnlockLockedAnswers(ctx context.Context, q db.Querier, userID, examID uuid.UUID) ([]uuid.UUID, error)
}

// PgRepository реализует Repository поверх PostgreSQL.
type PgRepository struct{}

// NewPgRepository создаёт репозиторий learning.
func NewPgRepository() *PgRepository {
	return &PgRepository{}
}

const planColumns = `
    id,
    user_id,
    exam_id,
    exam_date,
    target_score,
    weekly_minutes,
    status,
    version,
    last_replanned_at,
    created_at,
    updated_at
`

const createPlanQuery = `
INSERT INTO learning.study_plans (
    id, user_id, exam_id, exam_date, target_score, weekly_minutes, status, version,
    last_replanned_at, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10)
`

const getActivePlanQuery = `
SELECT ` + planColumns + `
FROM learning.study_plans
WHERE user_id = $1 AND status = 'active'
`

const listActivePlansQuery = `
SELECT ` + planColumns + `
FROM learning.study_plans
WHERE status = 'active'
ORDER BY created_at
LIMIT $1
`

const countPendingPlanItemsQuery = `
SELECT count(*)::int
FROM learning.plan_items pi
JOIN learning.plan_weeks pw ON pw.id = pi.week_id
JOIN learning.study_plans sp ON sp.id = pw.plan_id
WHERE sp.user_id = $1
  AND sp.status = 'active'
  AND pw.week_start = $2
  AND pi.day_of_week = $3
  AND pi.status = 'pending'
`

const supersedeActivePlansQuery = `
UPDATE learning.study_plans
SET status = 'superseded', updated_at = $2
WHERE user_id = $1 AND status = 'active'
`

const updatePlanLastReplannedQuery = `
UPDATE learning.study_plans
SET last_replanned_at = $2, updated_at = $2
WHERE id = $1
`

const createWeekQuery = `
INSERT INTO learning.plan_weeks (id, plan_id, week_start, phase, goals_json)
VALUES ($1, $2, $3, $4, $5::jsonb)
`

const listWeeksQuery = `
SELECT id, plan_id, week_start, phase, goals_json
FROM learning.plan_weeks
WHERE plan_id = $1
ORDER BY week_start
`

const createItemQuery = `
INSERT INTO learning.plan_items (id, week_id, day_of_week, kind, topic_id, kim_number_id, task_count, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
`

const listItemsByPlanQuery = `
SELECT pi.id, pi.week_id, pi.day_of_week, pi.kind, pi.topic_id, pi.kim_number_id, pi.task_count, pi.status
FROM learning.plan_items pi
JOIN learning.plan_weeks pw ON pw.id = pi.week_id
WHERE pw.plan_id = $1
ORDER BY pw.week_start, pi.day_of_week
`

const markItemDoneQuery = `
UPDATE learning.plan_items pi
SET status = 'done'
FROM learning.plan_weeks pw
JOIN learning.study_plans sp ON sp.id = pw.plan_id
WHERE pi.week_id = pw.id AND pi.id = $1 AND sp.user_id = $2
`

const sessionColumns = `
    id,
    user_id,
    exam_id,
    exam_year_id,
    kind,
    variant_id,
    status,
    started_at,
    deadline_at,
    finished_at,
    score_primary::float8,
    plan_item_id,
    created_at
`

const createSessionQuery = `
INSERT INTO learning.sessions (
    id, user_id, exam_id, exam_year_id, kind, variant_id, status, started_at, deadline_at, finished_at,
    score_primary, plan_item_id, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
`

const getSessionQuery = `
SELECT ` + sessionColumns + `
FROM learning.sessions
WHERE id = $1
`

const getSessionByUserQuery = `
SELECT ` + sessionColumns + `
FROM learning.sessions
WHERE id = $1 AND user_id = $2
`

const getInProgressSessionQuery = `
SELECT ` + sessionColumns + `
FROM learning.sessions
WHERE user_id = $1 AND exam_id = $2 AND kind = $3 AND status = 'in_progress'
ORDER BY created_at DESC
LIMIT 1
`

const getPlanItemForUserQuery = `
SELECT pi.id, pi.week_id, pi.day_of_week, pi.kind, pi.topic_id, pi.kim_number_id, pi.task_count, pi.status,
       sp.exam_id
FROM learning.plan_items pi
JOIN learning.plan_weeks pw ON pw.id = pi.week_id
JOIN learning.study_plans sp ON sp.id = pw.plan_id
WHERE pi.id = $1 AND sp.user_id = $2 AND sp.status = 'active'
`

const listDueTopicIDsQuery = `
SELECT topic_id
FROM learning.topic_mastery
WHERE user_id = $1 AND next_review_at IS NOT NULL AND next_review_at <= $2
ORDER BY next_review_at
`

const listIncorrectTaskIDsQuery = `
SELECT DISTINCT si.task_id
FROM learning.answers a
JOIN learning.session_items si ON si.id = a.session_item_id
JOIN learning.sessions s ON s.id = si.session_id
WHERE s.user_id = $1 AND a.is_correct = false
ORDER BY si.task_id
`

const listIncorrectTaskIDsForSessionQuery = `
SELECT si.task_id
FROM learning.answers a
JOIN learning.session_items si ON si.id = a.session_item_id
WHERE si.session_id = $1
  AND a.status = 'checked'
  AND a.is_correct = false
ORDER BY si.position
`

const listCompletedMockSessionsQuery = `
SELECT
    s.id,
    s.exam_id,
    s.finished_at,
    COALESCE(r.primary_score, s.score_primary, 0)::float8,
    COALESCE(r.max_score, 0)::float8,
    r.test_score,
    r.grade,
    COALESCE(r.status, 'final')
FROM learning.sessions s
LEFT JOIN learning.session_results r ON r.session_id = s.id
WHERE s.user_id = $1
  AND s.kind = 'mock'
  AND s.status = 'completed'
  AND s.finished_at IS NOT NULL
ORDER BY s.finished_at DESC, s.id DESC
LIMIT $2
`

const listSessionsByUserQuery = `
SELECT id, kind, status, started_at, finished_at, score_primary::float8, created_at
FROM learning.sessions
WHERE user_id = $1
ORDER BY created_at DESC, id DESC
LIMIT $2
`

const createSessionItemQuery = `
INSERT INTO learning.session_items (id, session_id, position, task_id, task_snapshot, max_points, status)
VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7)
`

const listSessionItemsQuery = `
SELECT id, session_id, position, task_id, task_snapshot, max_points::float8, status
FROM learning.session_items
WHERE session_id = $1
ORDER BY position
`

const getSessionItemQuery = `
SELECT id, session_id, position, task_id, task_snapshot, max_points::float8, status
FROM learning.session_items
WHERE session_id = $1 AND id = $2
`

const answerColumns = `
    a.id, a.session_item_id, a.raw_answer, a.normalized_answer, a.status, a.is_correct,
    a.awarded_points::float8, a.check_kind, a.checked_at, a.criteria_json, a.review_comment,
    a.recommendations, a.reviewed_at, a.created_at
`

const listAnswersQuery = `
SELECT ` + answerColumns + `
FROM learning.answers a
JOIN learning.session_items si ON si.id = a.session_item_id
WHERE si.session_id = $1
ORDER BY si.position
`

const getAnswerQuery = `
SELECT ` + answerColumns + `
FROM learning.answers a
WHERE a.id = $1
`

const getAnswerByItemQuery = `
SELECT ` + answerColumns + `
FROM learning.answers a
WHERE a.session_item_id = $1
`

const getSessionItemByIDQuery = `
SELECT id, session_id, position, task_id, task_snapshot, max_points::float8, status
FROM learning.session_items
WHERE id = $1
`

const upsertAnswerQuery = `
INSERT INTO learning.answers (
    id, session_item_id, raw_answer, normalized_answer, status, is_correct, awarded_points,
    check_kind, checked_at, criteria_json, review_comment, recommendations, reviewed_at, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb, $11, $12, $13, $14)
ON CONFLICT (session_item_id) DO UPDATE SET
    raw_answer = EXCLUDED.raw_answer,
    normalized_answer = EXCLUDED.normalized_answer,
    status = EXCLUDED.status,
    is_correct = EXCLUDED.is_correct,
    awarded_points = EXCLUDED.awarded_points,
    check_kind = EXCLUDED.check_kind,
    checked_at = EXCLUDED.checked_at,
    criteria_json = EXCLUDED.criteria_json,
    review_comment = EXCLUDED.review_comment,
    recommendations = EXCLUDED.recommendations,
    reviewed_at = EXCLUDED.reviewed_at
`

const markSessionItemAnsweredQuery = `
UPDATE learning.session_items
SET status = 'answered'
WHERE id = $1
`

const lockAnswerQuery = `
SELECT id FROM learning.answers WHERE id = $1 FOR UPDATE
`

const completeSessionQuery = `
UPDATE learning.sessions
SET status = 'completed', finished_at = $2, score_primary = $3
WHERE id = $1 AND status = 'in_progress'
`

const updateSessionScoreQuery = `
UPDATE learning.sessions
SET score_primary = $2
WHERE id = $1
`

const listPendingExtendedAnswersQuery = `
SELECT
    a.id, a.session_item_id, a.raw_answer, a.normalized_answer, a.status, a.is_correct,
    a.awarded_points::float8, a.check_kind, a.checked_at, a.criteria_json, a.review_comment,
    a.recommendations, a.reviewed_at, a.created_at,
    si.id, si.session_id, si.position, si.task_id, si.task_snapshot, si.max_points::float8, si.status,
    s.id, s.user_id, s.exam_id, s.exam_year_id, s.kind, s.variant_id, s.status, s.started_at, s.deadline_at,
    s.finished_at, s.score_primary::float8, s.plan_item_id, s.created_at
FROM learning.answers a
JOIN learning.session_items si ON si.id = a.session_item_id
JOIN learning.sessions s ON s.id = si.session_id
WHERE a.status = 'pending'
  AND s.kind IN ('mock', 'practice', 'review')
  AND s.status = 'completed'
ORDER BY a.created_at
LIMIT $1
FOR UPDATE OF a SKIP LOCKED
`

const listExpiredMockSessionsQuery = `
SELECT ` + sessionColumns + `
FROM learning.sessions
WHERE status = 'in_progress' AND kind = 'mock'
  AND deadline_at IS NOT NULL AND deadline_at <= $1
ORDER BY deadline_at
LIMIT $2
`

const upsertTopicMasteryQuery = `
INSERT INTO learning.topic_mastery (
    user_id, topic_id, mastery, attempts, correct, interval_days, ease,
    last_practiced_at, next_review_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (user_id, topic_id) DO UPDATE SET
    mastery = EXCLUDED.mastery,
    attempts = EXCLUDED.attempts,
    correct = EXCLUDED.correct,
    interval_days = EXCLUDED.interval_days,
    ease = EXCLUDED.ease,
    last_practiced_at = EXCLUDED.last_practiced_at,
    next_review_at = EXCLUDED.next_review_at
`

const listTopicMasteryQuery = `
SELECT user_id, topic_id, mastery::float8, attempts, correct, interval_days, ease::float8,
       last_practiced_at, next_review_at
FROM learning.topic_mastery
WHERE user_id = $1
ORDER BY topic_id
`

const upsertKimMasteryQuery = `
INSERT INTO learning.kim_mastery (user_id, kim_number_id, mastery, attempts, correct, last_practiced_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (user_id, kim_number_id) DO UPDATE SET
    mastery = EXCLUDED.mastery,
    attempts = EXCLUDED.attempts,
    correct = EXCLUDED.correct,
    last_practiced_at = EXCLUDED.last_practiced_at
`

const listKimMasteryQuery = `
SELECT user_id, kim_number_id, mastery::float8, attempts, correct, last_practiced_at
FROM learning.kim_mastery
WHERE user_id = $1
ORDER BY kim_number_id
`

// lockUserProgressQuery сериализует обновление освоения и интервалов ученика
// между параллельными проверками и завершением разных сессий.
const lockUserProgressQuery = `
SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))
`

const upsertSessionResultQuery = `
INSERT INTO learning.session_results (
    session_id, primary_score, max_score, test_score, grade, status, scale_snapshot, breakdown_json
) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb)
ON CONFLICT (session_id) DO UPDATE SET
    primary_score = EXCLUDED.primary_score,
    max_score = EXCLUDED.max_score,
    test_score = EXCLUDED.test_score,
    grade = EXCLUDED.grade,
    status = EXCLUDED.status,
    scale_snapshot = EXCLUDED.scale_snapshot,
    breakdown_json = EXCLUDED.breakdown_json
`

const getSessionResultQuery = `
SELECT session_id, primary_score::float8, max_score::float8, test_score, grade,
       status, scale_snapshot, breakdown_json
FROM learning.session_results
WHERE session_id = $1
`

const hasCompletedDiagnosticQuery = `
SELECT EXISTS (
    SELECT 1 FROM learning.sessions
    WHERE user_id = $1 AND exam_id = $2 AND kind = 'diagnostic' AND status = 'completed'
)
`

const countTaskSessionItemsQuery = `
SELECT count(*)::int
FROM learning.session_items
WHERE task_id = $1
`

const countSessionItemsWithImageQuery = `
SELECT count(*)::int
FROM learning.session_items
WHERE position($1 in task_snapshot::text) > 0
`

const countVariantSessionsQuery = `
SELECT count(*)::int
FROM learning.sessions
WHERE variant_id = $1
`

const countTopicMasteryQuery = `
SELECT count(*)::int
FROM learning.topic_mastery
WHERE topic_id = $1
`

const countTopicPlanItemsQuery = `
SELECT count(*)::int
FROM learning.plan_items
WHERE topic_id = $1
`

const countKimMasteryQuery = `
SELECT count(*)::int
FROM learning.kim_mastery
WHERE kim_number_id = $1
`

const countKimPlanItemsQuery = `
SELECT count(*)::int
FROM learning.plan_items
WHERE kim_number_id = $1
`

const countExamYearSessionsQuery = `
SELECT count(*)::int
FROM learning.sessions
WHERE exam_year_id = $1
`

const countExamSessionsQuery = `
SELECT count(*)::int
FROM learning.sessions
WHERE exam_id = $1
`

const countExamPlansQuery = `
SELECT count(*)::int
FROM learning.study_plans
WHERE exam_id = $1
`

// listProgressSessionsQuery выбирает сессии выбранного учебного года: как
// завершённые, так и текущие, чтобы статистика дня учитывала активность сразу.
const listProgressSessionsQuery = `
SELECT id, exam_year_id, kind, status, started_at, finished_at, score_primary::float8
FROM learning.sessions
WHERE user_id = $1 AND exam_year_id = $2 AND status IN ('completed', 'in_progress')
ORDER BY started_at, id
`

// listProgressItemsQuery выбирает проверенные ответы выбранного учебного года.
// Учитываются только итоговые статусы: submitted, pending и in_review не входят.
// Один ответ на элемент гарантирован уникальным ключом learning.answers.
const listProgressItemsQuery = `
SELECT
    si.session_id,
    si.id,
    si.task_id,
    (si.task_snapshot->>'kim_number_id')::uuid,
    NULLIF(si.task_snapshot->>'topic_id', '')::uuid,
    si.max_points::float8,
    a.status,
    a.is_correct,
    a.awarded_points::float8,
    a.checked_at
FROM learning.session_items si
JOIN learning.sessions s ON s.id = si.session_id
JOIN learning.answers a ON a.session_item_id = si.id
WHERE s.user_id = $1
  AND s.exam_year_id = $2
  AND a.status IN ('checked', 'ai_checked', 'reviewed')
ORDER BY si.session_id, si.position
`

// listProgressMockResultsQuery выбирает результаты пробников выбранного года.
const listProgressMockResultsQuery = `
SELECT
    s.id,
    s.exam_id,
    s.finished_at,
    COALESCE(r.primary_score, s.score_primary, 0)::float8,
    COALESCE(r.max_score, 0)::float8,
    r.test_score,
    r.grade,
    COALESCE(r.status, 'final')
FROM learning.sessions s
LEFT JOIN learning.session_results r ON r.session_id = s.id
WHERE s.user_id = $1
  AND s.exam_year_id = $2
  AND s.kind = 'mock'
  AND s.status = 'completed'
  AND s.finished_at IS NOT NULL
ORDER BY s.finished_at DESC, s.id DESC
`

// getProgressPlanQuery возвращает активный план и счётчики его выполнения.
const getProgressPlanQuery = `
SELECT
    sp.id,
    sp.exam_id,
    sp.exam_date,
    sp.target_score,
    sp.weekly_minutes,
    sp.version,
    (SELECT count(*) FROM learning.plan_weeks pw WHERE pw.plan_id = sp.id)::int,
    (SELECT count(*)
       FROM learning.plan_items pi
       JOIN learning.plan_weeks pw ON pw.id = pi.week_id
      WHERE pw.plan_id = sp.id)::int,
    (SELECT count(*)
       FROM learning.plan_items pi
       JOIN learning.plan_weeks pw ON pw.id = pi.week_id
      WHERE pw.plan_id = sp.id AND pi.status = 'done')::int
FROM learning.study_plans sp
WHERE sp.user_id = $1 AND sp.status = 'active'
`

// CreatePlan сохраняет версию плана.
func (r *PgRepository) CreatePlan(ctx context.Context, q db.Querier, plan *Plan) error {
	if _, err := q.Exec(ctx, createPlanQuery,
		plan.ID, plan.UserID, plan.ExamID, plan.ExamDate, plan.TargetScore, plan.WeeklyMinutes,
		string(plan.Status), plan.Version, plan.LastReplannedAt, plan.CreatedAt,
	); err != nil {
		return wrapWriteError("создать учебный план", err)
	}

	return nil
}

// GetActivePlan возвращает активный план ученика.
func (r *PgRepository) GetActivePlan(ctx context.Context, q db.Querier, userID uuid.UUID) (*Plan, error) {
	return scanPlan(q.QueryRow(ctx, getActivePlanQuery, userID))
}

const countSessionsQuery = `
SELECT count(*)::int
FROM learning.sessions
WHERE created_at >= $1 AND created_at < $2
`

// CountSessions считает учебные сессии за период.
func (r *PgRepository) CountSessions(ctx context.Context, q db.Querier, from, to time.Time) (int, error) {
	var count int
	if err := q.QueryRow(ctx, countSessionsQuery, from, to).Scan(&count); err != nil {
		return 0, fmt.Errorf("посчитать сессии за период: %w", err)
	}

	return count, nil
}

// ListActivePlans возвращает активные планы пачкой для фоновой обработки.
func (r *PgRepository) ListActivePlans(ctx context.Context, q db.Querier, limit int) ([]Plan, error) {
	rows, err := q.Query(ctx, listActivePlansQuery, limit)
	if err != nil {
		return nil, fmt.Errorf("выбрать активные планы: %w", err)
	}
	defer rows.Close()

	var plans []Plan
	for rows.Next() {
		plan, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		plans = append(plans, *plan)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать активные планы: %w", err)
	}

	return plans, nil
}

// CountPendingPlanItems считает невыполненные пункты на дату плана.
func (r *PgRepository) CountPendingPlanItems(ctx context.Context, q db.Querier, userID uuid.UUID, weekStart time.Time, dayOfWeek int) (int, error) {
	var count int
	if err := q.QueryRow(ctx, countPendingPlanItemsQuery, userID, weekStart, dayOfWeek).Scan(&count); err != nil {
		return 0, fmt.Errorf("посчитать невыполненные пункты плана: %w", err)
	}

	return count, nil
}

// SupersedeActivePlans переводит активные планы в историю.
func (r *PgRepository) SupersedeActivePlans(ctx context.Context, q db.Querier, userID uuid.UUID, now time.Time) error {
	if _, err := q.Exec(ctx, supersedeActivePlansQuery, userID, now); err != nil {
		return fmt.Errorf("обновить активный план: %w", err)
	}

	return nil
}

// UpdatePlanLastReplanned обновляет время пересчёта.
func (r *PgRepository) UpdatePlanLastReplanned(ctx context.Context, q db.Querier, planID uuid.UUID, now time.Time) error {
	if _, err := q.Exec(ctx, updatePlanLastReplannedQuery, planID, now); err != nil {
		return fmt.Errorf("обновить время пересчёта: %w", err)
	}

	return nil
}

// CreateWeeks сохраняет недели плана.
func (r *PgRepository) CreateWeeks(ctx context.Context, q db.Querier, weeks []Week) error {
	for _, week := range weeks {
		goals := week.Goals
		if len(goals) == 0 {
			goals = json.RawMessage(`{}`)
		}
		if _, err := q.Exec(ctx, createWeekQuery, week.ID, week.PlanID, week.WeekStart, string(week.Phase), []byte(goals)); err != nil {
			return wrapWriteError("создать неделю плана", err)
		}
	}

	return nil
}

// ListWeeks возвращает недели плана.
func (r *PgRepository) ListWeeks(ctx context.Context, q db.Querier, planID uuid.UUID) ([]Week, error) {
	rows, err := q.Query(ctx, listWeeksQuery, planID)
	if err != nil {
		return nil, fmt.Errorf("выбрать недели плана: %w", err)
	}
	defer rows.Close()

	var weeks []Week
	for rows.Next() {
		var (
			week  Week
			goals []byte
		)
		if err := rows.Scan(&week.ID, &week.PlanID, &week.WeekStart, &week.Phase, &goals); err != nil {
			return nil, fmt.Errorf("прочитать неделю плана: %w", err)
		}
		week.Goals = goals
		weeks = append(weeks, week)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать недели плана: %w", err)
	}

	return weeks, nil
}

// CreateItems сохраняет пункты плана.
func (r *PgRepository) CreateItems(ctx context.Context, q db.Querier, items []PlanItem) error {
	for _, item := range items {
		if _, err := q.Exec(ctx, createItemQuery,
			item.ID, item.WeekID, item.DayOfWeek, string(item.Kind), item.TopicID,
			item.KimNumberID, item.TaskCount, string(item.Status),
		); err != nil {
			return wrapWriteError("создать пункт плана", err)
		}
	}

	return nil
}

// ListItemsByPlan возвращает пункты плана.
func (r *PgRepository) ListItemsByPlan(ctx context.Context, q db.Querier, planID uuid.UUID) ([]PlanItem, error) {
	rows, err := q.Query(ctx, listItemsByPlanQuery, planID)
	if err != nil {
		return nil, fmt.Errorf("выбрать пункты плана: %w", err)
	}
	defer rows.Close()

	var items []PlanItem
	for rows.Next() {
		var item PlanItem
		if err := rows.Scan(
			&item.ID, &item.WeekID, &item.DayOfWeek, &item.Kind, &item.TopicID,
			&item.KimNumberID, &item.TaskCount, &item.Status,
		); err != nil {
			return nil, fmt.Errorf("прочитать пункт плана: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать пункты плана: %w", err)
	}

	return items, nil
}

// MarkItemDone отмечает пункт выполненным с проверкой владельца.
func (r *PgRepository) MarkItemDone(ctx context.Context, q db.Querier, itemID, userID uuid.UUID) error {
	tag, err := q.Exec(ctx, markItemDoneQuery, itemID, userID)
	if err != nil {
		return fmt.Errorf("отметить пункт выполненным: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}

// CreateSession сохраняет сессию.
func (r *PgRepository) CreateSession(ctx context.Context, q db.Querier, session *Session) error {
	if _, err := q.Exec(ctx, createSessionQuery,
		session.ID, session.UserID, session.ExamID, session.ExamYearID, session.Kind, session.VariantID,
		string(session.Status), session.StartedAt, session.DeadlineAt, session.FinishedAt,
		session.ScorePrimary, session.PlanItemID, session.CreatedAt,
	); err != nil {
		return wrapWriteError("создать сессию", err)
	}

	return nil
}

// CreateSessionItems сохраняет задания сессии.
func (r *PgRepository) CreateSessionItems(ctx context.Context, q db.Querier, items []SessionItem) error {
	for _, item := range items {
		if _, err := q.Exec(ctx, createSessionItemQuery,
			item.ID, item.SessionID, item.Position, item.TaskID, []byte(item.TaskSnapshot),
			item.MaxPoints, string(item.Status),
		); err != nil {
			return wrapWriteError("создать задание сессии", err)
		}
	}

	return nil
}

// GetSession возвращает сессию.
func (r *PgRepository) GetSession(ctx context.Context, q db.Querier, id uuid.UUID) (*Session, error) {
	return scanSession(q.QueryRow(ctx, getSessionQuery, id))
}

// GetSessionByUser возвращает сессию владельца.
func (r *PgRepository) GetSessionByUser(ctx context.Context, q db.Querier, id, userID uuid.UUID) (*Session, error) {
	return scanSession(q.QueryRow(ctx, getSessionByUserQuery, id, userID))
}

// GetInProgressSession возвращает незавершённую сессию ученика.
func (r *PgRepository) GetInProgressSession(ctx context.Context, q db.Querier, userID, examID uuid.UUID, kind string) (*Session, error) {
	return scanSession(q.QueryRow(ctx, getInProgressSessionQuery, userID, examID, kind))
}

// GetPlanItemForUser возвращает пункт плана владельца и идентификатор трека.
func (r *PgRepository) GetPlanItemForUser(ctx context.Context, q db.Querier, itemID, userID uuid.UUID) (*PlanItem, uuid.UUID, error) {
	var (
		item   PlanItem
		examID uuid.UUID
	)
	err := q.QueryRow(ctx, getPlanItemForUserQuery, itemID, userID).Scan(
		&item.ID, &item.WeekID, &item.DayOfWeek, &item.Kind, &item.TopicID,
		&item.KimNumberID, &item.TaskCount, &item.Status, &examID,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, uuid.Nil, ErrNotFound
	}
	if err != nil {
		return nil, uuid.Nil, fmt.Errorf("прочитать пункт плана: %w", err)
	}

	return &item, examID, nil
}

// ListDueTopicIDs возвращает темы с наступившим сроком повторения.
func (r *PgRepository) ListDueTopicIDs(ctx context.Context, q db.Querier, userID uuid.UUID, now time.Time) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, listDueTopicIDsQuery, userID, now)
	if err != nil {
		return nil, fmt.Errorf("выбрать темы для повторения: %w", err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("прочитать тему для повторения: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать темы для повторения: %w", err)
	}

	return ids, nil
}

// ListIncorrectTaskIDs возвращает ранее неверно решённые задания ученика.
func (r *PgRepository) ListIncorrectTaskIDs(ctx context.Context, q db.Querier, userID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, listIncorrectTaskIDsQuery, userID)
	if err != nil {
		return nil, fmt.Errorf("выбрать неверно решённые задания: %w", err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("прочитать неверно решённое задание: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать неверно решённые задания: %w", err)
	}

	return ids, nil
}

// ListIncorrectTaskIDsForSession возвращает проверенные неверные задания сессии.
func (r *PgRepository) ListIncorrectTaskIDsForSession(ctx context.Context, q db.Querier, sessionID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, listIncorrectTaskIDsForSessionQuery, sessionID)
	if err != nil {
		return nil, fmt.Errorf("выбрать ошибки пробника: %w", err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("прочитать ошибку пробника: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать ошибки пробника: %w", err)
	}

	return ids, nil
}

// ListCompletedMockSessions возвращает завершённые пробники ученика с результатами.
func (r *PgRepository) ListCompletedMockSessions(ctx context.Context, q db.Querier, userID uuid.UUID, limit int) ([]TrialHistoryRow, error) {
	rows, err := q.Query(ctx, listCompletedMockSessionsQuery, userID, normalizeBatchLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("выбрать историю пробников: %w", err)
	}
	defer rows.Close()

	var items []TrialHistoryRow
	for rows.Next() {
		var item TrialHistoryRow
		if err := rows.Scan(
			&item.SessionID, &item.ExamID, &item.FinishedAt, &item.PrimaryScore, &item.MaxScore,
			&item.TestScore, &item.Grade, &item.ResultStatus,
		); err != nil {
			return nil, fmt.Errorf("прочитать пробник из истории: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать историю пробников: %w", err)
	}

	return items, nil
}

// ListSessionsByUser возвращает последние сессии ученика.
func (r *PgRepository) ListSessionsByUser(ctx context.Context, q db.Querier, userID uuid.UUID, limit int) ([]SessionSummary, error) {
	rows, err := q.Query(ctx, listSessionsByUserQuery, userID, normalizeBatchLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("выбрать сессии ученика: %w", err)
	}
	defer rows.Close()

	var items []SessionSummary
	for rows.Next() {
		var item SessionSummary
		if err := rows.Scan(
			&item.ID, &item.Kind, &item.Status, &item.StartedAt, &item.FinishedAt,
			&item.ScorePrimary, &item.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("прочитать сессию ученика: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать сессии ученика: %w", err)
	}

	return items, nil
}

// ListSessionItems возвращает задания сессии.
func (r *PgRepository) ListSessionItems(ctx context.Context, q db.Querier, sessionID uuid.UUID) ([]SessionItem, error) {
	rows, err := q.Query(ctx, listSessionItemsQuery, sessionID)
	if err != nil {
		return nil, fmt.Errorf("выбрать задания сессии: %w", err)
	}
	defer rows.Close()

	var items []SessionItem
	for rows.Next() {
		var (
			item     SessionItem
			snapshot []byte
		)
		if err := rows.Scan(&item.ID, &item.SessionID, &item.Position, &item.TaskID, &snapshot, &item.MaxPoints, &item.Status); err != nil {
			return nil, fmt.Errorf("прочитать задание сессии: %w", err)
		}
		item.TaskSnapshot = snapshot
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать задания сессии: %w", err)
	}

	return items, nil
}

// GetSessionItem возвращает задание сессии.
func (r *PgRepository) GetSessionItem(ctx context.Context, q db.Querier, sessionID, itemID uuid.UUID) (*SessionItem, error) {
	var (
		item     SessionItem
		snapshot []byte
	)
	err := q.QueryRow(ctx, getSessionItemQuery, sessionID, itemID).Scan(
		&item.ID, &item.SessionID, &item.Position, &item.TaskID, &snapshot, &item.MaxPoints, &item.Status,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать задание сессии: %w", err)
	}
	item.TaskSnapshot = snapshot

	return &item, nil
}

// ListAnswers возвращает ответы сессии.
func (r *PgRepository) ListAnswers(ctx context.Context, q db.Querier, sessionID uuid.UUID) ([]Answer, error) {
	rows, err := q.Query(ctx, listAnswersQuery, sessionID)
	if err != nil {
		return nil, fmt.Errorf("выбрать ответы сессии: %w", err)
	}
	defer rows.Close()

	var answers []Answer
	for rows.Next() {
		answer, err := scanAnswer(rows)
		if err != nil {
			return nil, err
		}
		answers = append(answers, *answer)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать ответы сессии: %w", err)
	}

	return answers, nil
}

// GetAnswer возвращает ответ по идентификатору.
func (r *PgRepository) GetAnswer(ctx context.Context, q db.Querier, id uuid.UUID) (*Answer, error) {
	return scanAnswer(q.QueryRow(ctx, getAnswerQuery, id))
}

// GetAnswerByItem возвращает ответ на элемент сессии.
func (r *PgRepository) GetAnswerByItem(ctx context.Context, q db.Querier, itemID uuid.UUID) (*Answer, error) {
	return scanAnswer(q.QueryRow(ctx, getAnswerByItemQuery, itemID))
}

// GetSessionItemByID возвращает элемент сессии по идентификатору.
func (r *PgRepository) GetSessionItemByID(ctx context.Context, q db.Querier, id uuid.UUID) (*SessionItem, error) {
	var item SessionItem
	err := q.QueryRow(ctx, getSessionItemByIDQuery, id).Scan(
		&item.ID, &item.SessionID, &item.Position, &item.TaskID, &item.TaskSnapshot,
		&item.MaxPoints, &item.Status,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать элемент сессии: %w", err)
	}

	return &item, nil
}

// UpsertAnswer сохраняет или обновляет ответ.
func (r *PgRepository) UpsertAnswer(ctx context.Context, q db.Querier, answer *Answer) error {
	criteria, err := json.Marshal(answer.Criteria)
	if err != nil {
		return fmt.Errorf("собрать критерии ответа: %w", err)
	}
	if _, err := q.Exec(ctx, upsertAnswerQuery,
		answer.ID, answer.SessionItemID, answer.RawAnswer, answer.NormalizedAnswer, string(answer.Status),
		answer.IsCorrect, answer.AwardedPoints, answer.CheckKind, answer.CheckedAt, string(criteria),
		answer.ReviewComment, answer.Recommendations, answer.ReviewedAt, answer.CreatedAt,
	); err != nil {
		return wrapWriteError("сохранить ответ", err)
	}

	return nil
}

// LockAnswer блокирует ответ до конца транзакции, чтобы параллельные
// решения по одному ответу применялись последовательно.
func (r *PgRepository) LockAnswer(ctx context.Context, q db.Querier, answerID uuid.UUID) error {
	if _, err := q.Exec(ctx, lockAnswerQuery, answerID); err != nil {
		return fmt.Errorf("заблокировать ответ: %w", err)
	}

	return nil
}

// MarkSessionItemAnswered отмечает задание отвеченным.
func (r *PgRepository) MarkSessionItemAnswered(ctx context.Context, q db.Querier, itemID uuid.UUID) error {
	if _, err := q.Exec(ctx, markSessionItemAnsweredQuery, itemID); err != nil {
		return fmt.Errorf("обновить статус задания сессии: %w", err)
	}

	return nil
}

// CompleteSession завершает незавершённую сессию и сообщает, изменена ли она.
func (r *PgRepository) CompleteSession(ctx context.Context, q db.Querier, sessionID uuid.UUID, now time.Time, score float64) (bool, error) {
	tag, err := q.Exec(ctx, completeSessionQuery, sessionID, now, score)
	if err != nil {
		return false, fmt.Errorf("завершить сессию: %w", err)
	}

	return tag.RowsAffected() > 0, nil
}

// UpdateSessionScore обновляет первичный балл завершённой сессии.
func (r *PgRepository) UpdateSessionScore(ctx context.Context, q db.Querier, sessionID uuid.UUID, score float64) error {
	if _, err := q.Exec(ctx, updateSessionScoreQuery, sessionID, score); err != nil {
		return fmt.Errorf("обновить балл сессии: %w", err)
	}

	return nil
}

// ListPendingExtendedAnswers возвращает ожидающие проверки ответы части 2.
func (r *PgRepository) ListPendingExtendedAnswers(ctx context.Context, q db.Querier, limit int) ([]PendingExtendedAnswer, error) {
	rows, err := q.Query(ctx, listPendingExtendedAnswersQuery, normalizeBatchLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("выбрать ответы части 2 для проверки: %w", err)
	}
	defer rows.Close()

	var items []PendingExtendedAnswer
	for rows.Next() {
		var (
			item     PendingExtendedAnswer
			criteria []byte
		)
		if err := rows.Scan(
			&item.Answer.ID, &item.Answer.SessionItemID, &item.Answer.RawAnswer, &item.Answer.NormalizedAnswer,
			&item.Answer.Status, &item.Answer.IsCorrect, &item.Answer.AwardedPoints, &item.Answer.CheckKind,
			&item.Answer.CheckedAt, &criteria, &item.Answer.ReviewComment, &item.Answer.Recommendations,
			&item.Answer.ReviewedAt, &item.Answer.CreatedAt,
			&item.Item.ID, &item.Item.SessionID, &item.Item.Position, &item.Item.TaskID, &item.Item.TaskSnapshot,
			&item.Item.MaxPoints, &item.Item.Status,
			&item.Session.ID, &item.Session.UserID, &item.Session.ExamID, &item.Session.ExamYearID, &item.Session.Kind, &item.Session.VariantID,
			&item.Session.Status, &item.Session.StartedAt, &item.Session.DeadlineAt, &item.Session.FinishedAt,
			&item.Session.ScorePrimary, &item.Session.PlanItemID, &item.Session.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("прочитать ответ части 2: %w", err)
		}
		if len(criteria) > 0 {
			if err := json.Unmarshal(criteria, &item.Answer.Criteria); err != nil {
				return nil, fmt.Errorf("разобрать критерии ответа: %w", err)
			}
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать ответы части 2: %w", err)
	}

	return items, nil
}

// ListExpiredMockSessions возвращает пробники с истёкшим дедлайном.
func (r *PgRepository) ListExpiredMockSessions(ctx context.Context, q db.Querier, now time.Time, limit int) ([]Session, error) {
	rows, err := q.Query(ctx, listExpiredMockSessionsQuery, now, normalizeBatchLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("выбрать истёкшие пробники: %w", err)
	}
	defer rows.Close()

	var sessions []Session
	for rows.Next() {
		session, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, *session)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать истёкшие пробники: %w", err)
	}

	return sessions, nil
}

// UpsertTopicMastery сохраняет освоение темы.
func (r *PgRepository) UpsertTopicMastery(ctx context.Context, q db.Querier, mastery *TopicMastery) error {
	if _, err := q.Exec(ctx, upsertTopicMasteryQuery,
		mastery.UserID, mastery.TopicID, mastery.Mastery, mastery.Attempts, mastery.Correct,
		mastery.IntervalDays, mastery.Ease, mastery.LastPracticedAt, mastery.NextReviewAt,
	); err != nil {
		return wrapWriteError("сохранить освоение темы", err)
	}

	return nil
}

// ListTopicMastery возвращает освоение тем ученика.
func (r *PgRepository) ListTopicMastery(ctx context.Context, q db.Querier, userID uuid.UUID) ([]TopicMastery, error) {
	rows, err := q.Query(ctx, listTopicMasteryQuery, userID)
	if err != nil {
		return nil, fmt.Errorf("выбрать освоение тем: %w", err)
	}
	defer rows.Close()

	var items []TopicMastery
	for rows.Next() {
		var item TopicMastery
		if err := rows.Scan(
			&item.UserID, &item.TopicID, &item.Mastery, &item.Attempts, &item.Correct,
			&item.IntervalDays, &item.Ease, &item.LastPracticedAt, &item.NextReviewAt,
		); err != nil {
			return nil, fmt.Errorf("прочитать освоение темы: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать освоение тем: %w", err)
	}

	return items, nil
}

// UpsertKimMastery сохраняет освоение номера КИМ.
func (r *PgRepository) UpsertKimMastery(ctx context.Context, q db.Querier, mastery *KimMastery) error {
	if _, err := q.Exec(ctx, upsertKimMasteryQuery,
		mastery.UserID, mastery.KimNumberID, mastery.Mastery, mastery.Attempts, mastery.Correct,
		mastery.LastPracticedAt,
	); err != nil {
		return wrapWriteError("сохранить освоение номера КИМ", err)
	}

	return nil
}

// ListKimMastery возвращает освоение номеров КИМ ученика.
func (r *PgRepository) ListKimMastery(ctx context.Context, q db.Querier, userID uuid.UUID) ([]KimMastery, error) {
	rows, err := q.Query(ctx, listKimMasteryQuery, userID)
	if err != nil {
		return nil, fmt.Errorf("выбрать освоение номеров КИМ: %w", err)
	}
	defer rows.Close()

	var items []KimMastery
	for rows.Next() {
		var item KimMastery
		if err := rows.Scan(
			&item.UserID, &item.KimNumberID, &item.Mastery, &item.Attempts, &item.Correct,
			&item.LastPracticedAt,
		); err != nil {
			return nil, fmt.Errorf("прочитать освоение номера КИМ: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать освоение номеров КИМ: %w", err)
	}

	return items, nil
}

// LockUserProgress сериализует обновление освоения и интервалов ученика.
func (r *PgRepository) LockUserProgress(ctx context.Context, q db.Querier, userID uuid.UUID) error {
	if _, err := q.Exec(ctx, lockUserProgressQuery, userID); err != nil {
		return fmt.Errorf("заблокировать прогресс ученика: %w", err)
	}

	return nil
}

// UpsertSessionResult сохраняет результат сессии.
func (r *PgRepository) UpsertSessionResult(ctx context.Context, q db.Querier, result *SessionResult) error {
	breakdown := result.Breakdown
	if len(breakdown) == 0 {
		breakdown = json.RawMessage(`{}`)
	}
	scale := result.ScaleSnapshot
	if len(scale) == 0 {
		scale = json.RawMessage(`{}`)
	}
	status := result.Status
	if status == "" {
		status = ResultFinal
	}
	if _, err := q.Exec(ctx, upsertSessionResultQuery,
		result.SessionID, result.PrimaryScore, result.MaxScore, result.TestScore, result.Grade,
		string(status), []byte(scale), []byte(breakdown),
	); err != nil {
		return wrapWriteError("сохранить результат сессии", err)
	}

	return nil
}

// GetSessionResult возвращает результат сессии.
func (r *PgRepository) GetSessionResult(ctx context.Context, q db.Querier, sessionID uuid.UUID) (*SessionResult, error) {
	var (
		result    SessionResult
		scale     []byte
		breakdown []byte
	)
	err := q.QueryRow(ctx, getSessionResultQuery, sessionID).Scan(
		&result.SessionID, &result.PrimaryScore, &result.MaxScore, &result.TestScore,
		&result.Grade, &result.Status, &scale, &breakdown,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать результат сессии: %w", err)
	}
	result.ScaleSnapshot = scale
	result.Breakdown = breakdown

	return &result, nil
}

// HasCompletedDiagnostic сообщает, есть ли у ученика завершённая диагностика.
func (r *PgRepository) HasCompletedDiagnostic(ctx context.Context, q db.Querier, userID, examID uuid.UUID) (bool, error) {
	var exists bool
	if err := q.QueryRow(ctx, hasCompletedDiagnosticQuery, userID, examID).Scan(&exists); err != nil {
		return false, fmt.Errorf("проверить завершённую диагностику: %w", err)
	}

	return exists, nil
}

// CountTaskSessionItems считает элементы сессий с заданием.
func (r *PgRepository) CountTaskSessionItems(ctx context.Context, q db.Querier, taskID uuid.UUID) (int, error) {
	return countInt(ctx, q, "посчитать использование задания в сессиях", countTaskSessionItemsQuery, taskID)
}

// CountSessionItemsWithImage считает снимки сессий со ссылкой на изображение.
func (r *PgRepository) CountSessionItemsWithImage(ctx context.Context, q db.Querier, key string) (int, error) {
	var count int
	if err := q.QueryRow(ctx, countSessionItemsWithImageQuery, key).Scan(&count); err != nil {
		return 0, fmt.Errorf("посчитать снимки сессий с изображением: %w", err)
	}

	return count, nil
}

// CountVariantSessions считает сессии с вариантом.
func (r *PgRepository) CountVariantSessions(ctx context.Context, q db.Querier, variantID uuid.UUID) (int, error) {
	return countInt(ctx, q, "посчитать использование варианта в сессиях", countVariantSessionsQuery, variantID)
}

// CountTopicMasteryByTopic считает записи освоения темы.
func (r *PgRepository) CountTopicMasteryByTopic(ctx context.Context, q db.Querier, topicID uuid.UUID) (int, error) {
	return countInt(ctx, q, "посчитать освоение темы", countTopicMasteryQuery, topicID)
}

// CountTopicPlanItems считает пункты плана по теме.
func (r *PgRepository) CountTopicPlanItems(ctx context.Context, q db.Querier, topicID uuid.UUID) (int, error) {
	return countInt(ctx, q, "посчитать пункты плана по теме", countTopicPlanItemsQuery, topicID)
}

// CountKimMasteryByKimNumber считает записи освоения номера КИМ.
func (r *PgRepository) CountKimMasteryByKimNumber(ctx context.Context, q db.Querier, kimNumberID uuid.UUID) (int, error) {
	return countInt(ctx, q, "посчитать освоение номера КИМ", countKimMasteryQuery, kimNumberID)
}

// CountKimPlanItems считает пункты плана по номеру КИМ.
func (r *PgRepository) CountKimPlanItems(ctx context.Context, q db.Querier, kimNumberID uuid.UUID) (int, error) {
	return countInt(ctx, q, "посчитать пункты плана по номеру КИМ", countKimPlanItemsQuery, kimNumberID)
}

// CountExamYearSessions считает сессии учебного года.
func (r *PgRepository) CountExamYearSessions(ctx context.Context, q db.Querier, examYearID uuid.UUID) (int, error) {
	return countInt(ctx, q, "посчитать сессии учебного года", countExamYearSessionsQuery, examYearID)
}

// CountExamSessions считает сессии трека.
func (r *PgRepository) CountExamSessions(ctx context.Context, q db.Querier, examID uuid.UUID) (int, error) {
	return countInt(ctx, q, "посчитать сессии трека", countExamSessionsQuery, examID)
}

// CountExamPlans считает учебные планы трека.
func (r *PgRepository) CountExamPlans(ctx context.Context, q db.Querier, examID uuid.UUID) (int, error) {
	return countInt(ctx, q, "посчитать учебные планы трека", countExamPlansQuery, examID)
}

const countTrialSessionsQuery = `
SELECT count(*)::int
FROM learning.sessions
WHERE user_id = $1 AND exam_id = $2 AND kind = 'mock' AND status IN ('in_progress', 'completed')
`

// CountTrialSessions считает текущие и завершённые пробники трека.
func (r *PgRepository) CountTrialSessions(ctx context.Context, q db.Querier, userID, examID uuid.UUID) (int, error) {
	var count int
	if err := q.QueryRow(ctx, countTrialSessionsQuery, userID, examID).Scan(&count); err != nil {
		return 0, fmt.Errorf("посчитать пробники трека: %w", err)
	}

	return count, nil
}

const unlockLockedAnswersQuery = `
UPDATE learning.answers a
SET status = 'pending'
FROM learning.session_items si
JOIN learning.sessions s ON s.id = si.session_id
WHERE a.session_item_id = si.id
  AND s.user_id = $1
  AND s.exam_id = $2
  AND a.status = 'locked'
RETURNING si.session_id
`

// UnlockLockedAnswers переводит заблокированные ответы части 2 в ожидание проверки
// и возвращает затронутые сессии.
func (r *PgRepository) UnlockLockedAnswers(ctx context.Context, q db.Querier, userID, examID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, unlockLockedAnswersQuery, userID, examID)
	if err != nil {
		return nil, fmt.Errorf("разблокировать ответы части 2: %w", err)
	}
	defer rows.Close()

	sessionIDs := make([]uuid.UUID, 0)
	for rows.Next() {
		var sessionID uuid.UUID
		if err := rows.Scan(&sessionID); err != nil {
			return nil, fmt.Errorf("прочитать сессию разблокированного ответа: %w", err)
		}
		sessionIDs = append(sessionIDs, sessionID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать разблокированные ответы: %w", err)
	}

	return sessionIDs, nil
}

// ListProgressSessions возвращает завершённые сессии учебного года владельца.
func (r *PgRepository) ListProgressSessions(ctx context.Context, q db.Querier, userID, examYearID uuid.UUID) ([]SessionSnapshot, error) {
	rows, err := q.Query(ctx, listProgressSessionsQuery, userID, examYearID)
	if err != nil {
		return nil, fmt.Errorf("выбрать сессии для прогресса: %w", err)
	}
	defer rows.Close()

	var items []SessionSnapshot
	for rows.Next() {
		var (
			item       SessionSnapshot
			examYearID *uuid.UUID
		)
		if err := rows.Scan(
			&item.SessionID, &examYearID, &item.Kind, &item.Status,
			&item.StartedAt, &item.FinishedAt, &item.ScorePrimary,
		); err != nil {
			return nil, fmt.Errorf("прочитать сессию для прогресса: %w", err)
		}
		item.ExamYearID = examYearID
		if item.FinishedAt != nil {
			item.DurationSeconds = int(item.FinishedAt.Sub(item.StartedAt).Seconds())
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать сессии для прогресса: %w", err)
	}

	return items, nil
}

// ListProgressItems возвращает проверенные ответы учебного года владельца.
func (r *PgRepository) ListProgressItems(ctx context.Context, q db.Querier, userID, examYearID uuid.UUID) ([]ItemSnapshot, error) {
	rows, err := q.Query(ctx, listProgressItemsQuery, userID, examYearID)
	if err != nil {
		return nil, fmt.Errorf("выбрать ответы для прогресса: %w", err)
	}
	defer rows.Close()

	var items []ItemSnapshot
	for rows.Next() {
		var item ItemSnapshot
		if err := rows.Scan(
			&item.SessionID, &item.ItemID, &item.TaskID, &item.KimNumberID, &item.TopicID,
			&item.MaxPoints, &item.Status, &item.IsCorrect, &item.AwardedPoints, &item.CheckedAt,
		); err != nil {
			return nil, fmt.Errorf("прочитать ответ для прогресса: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать ответы для прогресса: %w", err)
	}

	return items, nil
}

// ListProgressMockResults возвращает результаты пробников учебного года.
func (r *PgRepository) ListProgressMockResults(ctx context.Context, q db.Querier, userID, examYearID uuid.UUID) ([]MockResultSnapshot, error) {
	rows, err := q.Query(ctx, listProgressMockResultsQuery, userID, examYearID)
	if err != nil {
		return nil, fmt.Errorf("выбрать результаты пробников: %w", err)
	}
	defer rows.Close()

	var items []MockResultSnapshot
	for rows.Next() {
		var item MockResultSnapshot
		if err := rows.Scan(
			&item.SessionID, &item.ExamID, &item.FinishedAt, &item.PrimaryScore, &item.MaxScore,
			&item.TestScore, &item.Grade, &item.ResultStatus,
		); err != nil {
			return nil, fmt.Errorf("прочитать результат пробника: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать результаты пробников: %w", err)
	}

	return items, nil
}

// GetProgressPlan возвращает сводку активного плана владельца.
func (r *PgRepository) GetProgressPlan(ctx context.Context, q db.Querier, userID uuid.UUID) (*PlanSnapshot, error) {
	var plan PlanSnapshot
	err := q.QueryRow(ctx, getProgressPlanQuery, userID).Scan(
		&plan.PlanID, &plan.ExamID, &plan.ExamDate, &plan.TargetScore, &plan.WeeklyMinutes,
		&plan.Version, &plan.Weeks, &plan.TotalItems, &plan.DoneItems,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать активный план: %w", err)
	}

	return &plan, nil
}

func countInt(ctx context.Context, q db.Querier, action, query string, id uuid.UUID) (int, error) {
	var count int
	if err := q.QueryRow(ctx, query, id).Scan(&count); err != nil {
		return 0, fmt.Errorf("%s: %w", action, err)
	}

	return count, nil
}

func scanAnswer(row rowScanner) (*Answer, error) {
	var (
		answer   Answer
		criteria []byte
	)
	err := row.Scan(
		&answer.ID, &answer.SessionItemID, &answer.RawAnswer, &answer.NormalizedAnswer,
		&answer.Status, &answer.IsCorrect, &answer.AwardedPoints, &answer.CheckKind,
		&answer.CheckedAt, &criteria, &answer.ReviewComment, &answer.Recommendations,
		&answer.ReviewedAt, &answer.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать ответ: %w", err)
	}
	if len(criteria) > 0 {
		if err := json.Unmarshal(criteria, &answer.Criteria); err != nil {
			return nil, fmt.Errorf("разобрать критерии ответа: %w", err)
		}
	}

	return &answer, nil
}

func scanPlan(row rowScanner) (*Plan, error) {
	var plan Plan
	err := row.Scan(
		&plan.ID, &plan.UserID, &plan.ExamID, &plan.ExamDate, &plan.TargetScore,
		&plan.WeeklyMinutes, &plan.Status, &plan.Version, &plan.LastReplannedAt,
		&plan.CreatedAt, &plan.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать учебный план: %w", err)
	}

	return &plan, nil
}

func scanSession(row rowScanner) (*Session, error) {
	var session Session
	err := row.Scan(
		&session.ID, &session.UserID, &session.ExamID, &session.ExamYearID, &session.Kind, &session.VariantID,
		&session.Status, &session.StartedAt, &session.DeadlineAt, &session.FinishedAt,
		&session.ScorePrimary, &session.PlanItemID, &session.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать сессию: %w", err)
	}

	return &session, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func normalizeBatchLimit(limit int) int {
	const (
		defaultLimit = 50
		maxLimit     = 500
	)

	if limit <= 0 {
		return defaultLimit
	}
	if limit > maxLimit {
		return maxLimit
	}

	return limit
}

func wrapWriteError(action string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fmt.Errorf("%s: %w", action, ErrConflict)
	}

	return fmt.Errorf("%s: %w", action, err)
}

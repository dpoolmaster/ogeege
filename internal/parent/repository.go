package parent

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"oge-ege/internal/shared/db"
)

// Repository описывает доступ к таблицам схемы parent.
type Repository interface {
	ReplaceActiveInvite(ctx context.Context, q db.Querier, studentUserID uuid.UUID, email string, now time.Time) error
	CreateInvite(ctx context.Context, q db.Querier, invite *Invite) error
	GetInviteByHash(ctx context.Context, q db.Querier, tokenHash []byte) (*Invite, error)
	ConsumeInvite(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time) error

	GetLink(ctx context.Context, q db.Querier, id uuid.UUID) (*Link, error)
	GetActiveLink(ctx context.Context, q db.Querier, parentUserID, studentUserID uuid.UUID) (*Link, error)
	UpsertActiveLink(ctx context.Context, q db.Querier, link *Link) (*Link, error)
	ListActiveLinksByParent(ctx context.Context, q db.Querier, parentUserID uuid.UUID) ([]Link, error)
	RevokeLink(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time) error

	GetReportSettings(ctx context.Context, q db.Querier, linkID uuid.UUID) (*ReportSettings, error)
	UpsertReportSettings(ctx context.Context, q db.Querier, settings *ReportSettings) error
	ListReportCandidates(ctx context.Context, q db.Querier) ([]Link, error)

	InsertWeeklyReport(ctx context.Context, q db.Querier, report *WeeklyReport) (bool, error)
	RevokeLinksByUser(ctx context.Context, q db.Querier, userID uuid.UUID, now time.Time) error
	DeleteInvitesByUser(ctx context.Context, q db.Querier, userID uuid.UUID, email string) error
	DeleteReportsByUser(ctx context.Context, q db.Querier, userID uuid.UUID) error
}

// PgRepository реализует Repository поверх PostgreSQL.
type PgRepository struct{}

// NewPgRepository создаёт репозиторий parent.
func NewPgRepository() *PgRepository {
	return &PgRepository{}
}

const linkColumns = `
    id,
    parent_user_id,
    student_user_id,
    status,
    confirmed_at,
    revoked_at,
    created_at,
    updated_at
`

const linkColumnsQualified = `
    l.id,
    l.parent_user_id,
    l.student_user_id,
    l.status,
    l.confirmed_at,
    l.revoked_at,
    l.created_at,
    l.updated_at
`

const inviteColumns = `
    id,
    student_user_id,
    email,
    token_hash,
    status,
    expires_at,
    consumed_at,
    created_at,
    updated_at
`

const replaceActiveInviteQuery = `
UPDATE parent.invites
SET status = 'replaced', updated_at = $3
WHERE student_user_id = $1 AND email = $2 AND status = 'active'
`

const createInviteQuery = `
INSERT INTO parent.invites (
    id, student_user_id, email, token_hash, status, expires_at, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
`

const getInviteByHashQuery = `
SELECT ` + inviteColumns + `
FROM parent.invites
WHERE token_hash = $1
`

const consumeInviteQuery = `
UPDATE parent.invites
SET status = 'consumed', consumed_at = $2, updated_at = $2
WHERE id = $1 AND status = 'active'
`

const getLinkQuery = `
SELECT ` + linkColumns + `
FROM parent.links
WHERE id = $1
`

const getActiveLinkQuery = `
SELECT ` + linkColumns + `
FROM parent.links
WHERE parent_user_id = $1 AND student_user_id = $2 AND status = 'active'
`

const upsertActiveLinkQuery = `
INSERT INTO parent.links (
    id, parent_user_id, student_user_id, status, confirmed_at, created_at, updated_at
) VALUES ($1, $2, $3, 'active', $4, $5, $5)
ON CONFLICT (parent_user_id, student_user_id) WHERE status = 'active' DO NOTHING
RETURNING ` + linkColumns

const listActiveLinksByParentQuery = `
SELECT ` + linkColumns + `
FROM parent.links
WHERE parent_user_id = $1 AND status = 'active'
ORDER BY created_at, id
`

const revokeLinkQuery = `
UPDATE parent.links
SET status = 'revoked', revoked_at = $2, updated_at = $2
WHERE id = $1 AND status = 'active'
`

const getReportSettingsQuery = `
SELECT id, link_id, parent_user_id, weekly_email, created_at, updated_at
FROM parent.report_settings
WHERE link_id = $1
`

const upsertReportSettingsQuery = `
INSERT INTO parent.report_settings (id, link_id, parent_user_id, weekly_email, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $5)
ON CONFLICT (link_id) DO UPDATE SET
    weekly_email = EXCLUDED.weekly_email,
    updated_at = EXCLUDED.updated_at
`

const listReportCandidatesQuery = `
SELECT ` + linkColumnsQualified + `
FROM parent.links l
LEFT JOIN parent.report_settings rs ON rs.link_id = l.id
WHERE l.status = 'active' AND COALESCE(rs.weekly_email, true) = true
ORDER BY l.created_at, l.id
`

const insertWeeklyReportQuery = `
INSERT INTO parent.weekly_reports (id, parent_user_id, student_user_id, week_start, report_json, created_at)
VALUES ($1, $2, $3, $4, $5::jsonb, now())
ON CONFLICT (parent_user_id, student_user_id, week_start) DO NOTHING
RETURNING id
`

const revokeLinksByUserQuery = `
UPDATE parent.links
SET status = 'revoked', revoked_at = $2, updated_at = $2
WHERE (parent_user_id = $1 OR student_user_id = $1) AND status = 'active'
`

const deleteInvitesByUserQuery = `
DELETE FROM parent.invites
WHERE student_user_id = $1 OR ($2 <> '' AND email = $2)
`

const deleteReportsByUserQuery = `
DELETE FROM parent.weekly_reports
WHERE parent_user_id = $1 OR student_user_id = $1
`

// ReplaceActiveInvite заменяет действующее приглашение на ту же пару.
func (r *PgRepository) ReplaceActiveInvite(ctx context.Context, q db.Querier, studentUserID uuid.UUID, email string, now time.Time) error {
	if _, err := q.Exec(ctx, replaceActiveInviteQuery, studentUserID, email, now); err != nil {
		return fmt.Errorf("заменить действующее приглашение: %w", err)
	}

	return nil
}

// CreateInvite сохраняет приглашение.
func (r *PgRepository) CreateInvite(ctx context.Context, q db.Querier, invite *Invite) error {
	if _, err := q.Exec(ctx, createInviteQuery,
		invite.ID, invite.StudentUserID, invite.Email, invite.TokenHash,
		string(invite.Status), invite.ExpiresAt, invite.CreatedAt,
	); err != nil {
		return fmt.Errorf("сохранить приглашение: %w", err)
	}

	return nil
}

// GetInviteByHash возвращает приглашение по хешу токена.
func (r *PgRepository) GetInviteByHash(ctx context.Context, q db.Querier, tokenHash []byte) (*Invite, error) {
	var invite Invite
	err := q.QueryRow(ctx, getInviteByHashQuery, tokenHash).Scan(
		&invite.ID, &invite.StudentUserID, &invite.Email, &invite.TokenHash,
		&invite.Status, &invite.ExpiresAt, &invite.ConsumedAt, &invite.CreatedAt, &invite.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать приглашение: %w", err)
	}

	return &invite, nil
}

// ConsumeInvite помечает приглашение использованным.
func (r *PgRepository) ConsumeInvite(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time) error {
	tag, err := q.Exec(ctx, consumeInviteQuery, id, now)
	if err != nil {
		return fmt.Errorf("использовать приглашение: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrInviteUsed
	}

	return nil
}

// GetLink возвращает привязку по идентификатору.
func (r *PgRepository) GetLink(ctx context.Context, q db.Querier, id uuid.UUID) (*Link, error) {
	return scanLink(q.QueryRow(ctx, getLinkQuery, id))
}

// GetActiveLink возвращает активную привязку пары.
func (r *PgRepository) GetActiveLink(ctx context.Context, q db.Querier, parentUserID, studentUserID uuid.UUID) (*Link, error) {
	return scanLink(q.QueryRow(ctx, getActiveLinkQuery, parentUserID, studentUserID))
}

// UpsertActiveLink создаёт активную привязку или возвращает существующую.
func (r *PgRepository) UpsertActiveLink(ctx context.Context, q db.Querier, link *Link) (*Link, error) {
	confirmedAt := link.ConfirmedAt
	if confirmedAt == nil {
		now := time.Now().UTC()
		confirmedAt = &now
	}
	created, err := scanLink(q.QueryRow(ctx, upsertActiveLinkQuery,
		link.ID, link.ParentUserID, link.StudentUserID, confirmedAt, time.Now().UTC(),
	))
	if err == nil {
		return created, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	existing, getErr := r.GetActiveLink(ctx, q, link.ParentUserID, link.StudentUserID)
	if getErr != nil {
		return nil, getErr
	}

	return existing, nil
}

// ListActiveLinksByParent возвращает активные привязки родителя.
func (r *PgRepository) ListActiveLinksByParent(ctx context.Context, q db.Querier, parentUserID uuid.UUID) ([]Link, error) {
	rows, err := q.Query(ctx, listActiveLinksByParentQuery, parentUserID)
	if err != nil {
		return nil, fmt.Errorf("выбрать привязки родителя: %w", err)
	}
	defer rows.Close()

	var links []Link
	for rows.Next() {
		link, err := scanLink(rows)
		if err != nil {
			return nil, err
		}
		links = append(links, *link)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать привязки родителя: %w", err)
	}

	return links, nil
}

// RevokeLink отзывает привязку.
func (r *PgRepository) RevokeLink(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time) error {
	if _, err := q.Exec(ctx, revokeLinkQuery, id, now); err != nil {
		return fmt.Errorf("отозвать привязку: %w", err)
	}

	return nil
}

// GetReportSettings возвращает настройки отчётов по привязке.
func (r *PgRepository) GetReportSettings(ctx context.Context, q db.Querier, linkID uuid.UUID) (*ReportSettings, error) {
	var settings ReportSettings
	err := q.QueryRow(ctx, getReportSettingsQuery, linkID).Scan(
		&settings.ID, &settings.LinkID, &settings.ParentUserID, &settings.WeeklyEmail,
		&settings.CreatedAt, &settings.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать настройки отчётов: %w", err)
	}

	return &settings, nil
}

// UpsertReportSettings сохраняет настройки отчётов.
func (r *PgRepository) UpsertReportSettings(ctx context.Context, q db.Querier, settings *ReportSettings) error {
	if _, err := q.Exec(ctx, upsertReportSettingsQuery,
		settings.ID, settings.LinkID, settings.ParentUserID, settings.WeeklyEmail, settings.UpdatedAt,
	); err != nil {
		return fmt.Errorf("сохранить настройки отчётов: %w", err)
	}

	return nil
}

// ListReportCandidates возвращает активные привязки с включёнными отчётами.
func (r *PgRepository) ListReportCandidates(ctx context.Context, q db.Querier) ([]Link, error) {
	rows, err := q.Query(ctx, listReportCandidatesQuery)
	if err != nil {
		return nil, fmt.Errorf("выбрать получателей отчёта: %w", err)
	}
	defer rows.Close()

	var links []Link
	for rows.Next() {
		link, err := scanLink(rows)
		if err != nil {
			return nil, err
		}
		links = append(links, *link)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать получателей отчёта: %w", err)
	}

	return links, nil
}

// InsertWeeklyReport сохраняет отчёт; повторный запуск не создаёт дубликат.
func (r *PgRepository) InsertWeeklyReport(ctx context.Context, q db.Querier, report *WeeklyReport) (bool, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, insertWeeklyReportQuery,
		report.ID, report.ParentUserID, report.StudentUserID, report.WeekStart, string(report.Report),
	).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("сохранить недельный отчёт родителю: %w", err)
	}

	return true, nil
}

// RevokeLinksByUser отзывает все привязки пользователя.
func (r *PgRepository) RevokeLinksByUser(ctx context.Context, q db.Querier, userID uuid.UUID, now time.Time) error {
	if _, err := q.Exec(ctx, revokeLinksByUserQuery, userID, now); err != nil {
		return fmt.Errorf("отозвать привязки пользователя: %w", err)
	}

	return nil
}

// DeleteInvitesByUser удаляет приглашения ученика и адресованные email.
func (r *PgRepository) DeleteInvitesByUser(ctx context.Context, q db.Querier, userID uuid.UUID, email string) error {
	if _, err := q.Exec(ctx, deleteInvitesByUserQuery, userID, email); err != nil {
		return fmt.Errorf("удалить приглашения пользователя: %w", err)
	}

	return nil
}

// DeleteReportsByUser удаляет сохранённые отчёты пользователя.
func (r *PgRepository) DeleteReportsByUser(ctx context.Context, q db.Querier, userID uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteReportsByUserQuery, userID); err != nil {
		return fmt.Errorf("удалить отчёты пользователя: %w", err)
	}

	return nil
}

type linkScanner interface {
	Scan(dest ...any) error
}

func scanLink(row linkScanner) (*Link, error) {
	var link Link
	err := row.Scan(
		&link.ID, &link.ParentUserID, &link.StudentUserID, &link.Status,
		&link.ConfirmedAt, &link.RevokedAt, &link.CreatedAt, &link.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать привязку: %w", err)
	}

	return &link, nil
}

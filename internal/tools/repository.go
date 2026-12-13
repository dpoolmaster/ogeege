package tools

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"oge-ege/internal/shared/db"
)

const insertDrawingQuery = `
INSERT INTO tools.drawings (
    id,
    storage_key,
    task_text,
    source_mp,
    svg_size,
    created_by,
    created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7)
`

const getDrawingQuery = `
SELECT
    id,
    storage_key,
    task_text,
    source_mp,
    svg_size,
    created_by,
    created_at
FROM tools.drawings
WHERE id = $1
`

const getDrawingByKeyQuery = `
SELECT
    id,
    storage_key,
    task_text,
    source_mp,
    svg_size,
    created_by,
    created_at
FROM tools.drawings
WHERE storage_key = $1
`

const deleteDrawingQuery = `
DELETE FROM tools.drawings
WHERE id = $1
`

// clearDrawingAuthorQuery отвязывает рисунки от обезличенной учётной записи.
// created_by — логическая ссылка без Foreign Key, поэтому обнуление выполняет
// сервис при удалении аккаунта.
const clearDrawingAuthorQuery = `
UPDATE tools.drawings
SET created_by = NULL
WHERE created_by = $1
`

// DrawingRepository описывает хранилище сведений о рисунках.
type DrawingRepository interface {
	CreateDrawing(ctx context.Context, q db.Querier, drawing *Drawing) error
	GetDrawing(ctx context.Context, q db.Querier, id uuid.UUID) (*Drawing, error)
	GetDrawingByKey(ctx context.Context, q db.Querier, storageKey string) (*Drawing, error)
	DeleteDrawing(ctx context.Context, q db.Querier, id uuid.UUID) error
	ClearDrawingAuthor(ctx context.Context, q db.Querier, userID uuid.UUID) error
}

// PgDrawingRepository работает с PostgreSQL.
type PgDrawingRepository struct{}

// NewPgDrawingRepository создаёт репозиторий рисунков.
func NewPgDrawingRepository() *PgDrawingRepository {
	return &PgDrawingRepository{}
}

// CreateDrawing сохраняет сведения о рисунке.
func (r *PgDrawingRepository) CreateDrawing(ctx context.Context, q db.Querier, drawing *Drawing) error {
	_, err := q.Exec(
		ctx,
		insertDrawingQuery,
		drawing.ID,
		drawing.StorageKey,
		drawing.TaskText,
		drawing.SourceMP,
		drawing.SVGSize,
		drawing.CreatedBy,
		drawing.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("сохранить рисунок: %w", err)
	}

	return nil
}

// GetDrawing возвращает рисунок по идентификатору.
func (r *PgDrawingRepository) GetDrawing(ctx context.Context, q db.Querier, id uuid.UUID) (*Drawing, error) {
	drawing, err := scanDrawing(q.QueryRow(ctx, getDrawingQuery, id))
	if err != nil {
		return nil, fmt.Errorf("прочитать рисунок: %w", err)
	}

	return drawing, nil
}

// GetDrawingByKey возвращает рисунок по ключу хранилища.
func (r *PgDrawingRepository) GetDrawingByKey(ctx context.Context, q db.Querier, storageKey string) (*Drawing, error) {
	drawing, err := scanDrawing(q.QueryRow(ctx, getDrawingByKeyQuery, storageKey))
	if err != nil {
		return nil, fmt.Errorf("прочитать рисунок по ключу: %w", err)
	}

	return drawing, nil
}

// DeleteDrawing удаляет запись о рисунке; отсутствие записи не считается ошибкой.
func (r *PgDrawingRepository) DeleteDrawing(ctx context.Context, q db.Querier, id uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteDrawingQuery, id); err != nil {
		return fmt.Errorf("удалить рисунок: %w", err)
	}

	return nil
}

// ClearDrawingAuthor обнуляет автора рисунков обезличенной учётной записи.
func (r *PgDrawingRepository) ClearDrawingAuthor(ctx context.Context, q db.Querier, userID uuid.UUID) error {
	if _, err := q.Exec(ctx, clearDrawingAuthorQuery, userID); err != nil {
		return fmt.Errorf("отвязать автора рисунков: %w", err)
	}

	return nil
}

func scanDrawing(row pgx.Row) (*Drawing, error) {
	var drawing Drawing
	err := row.Scan(
		&drawing.ID,
		&drawing.StorageKey,
		&drawing.TaskText,
		&drawing.SourceMP,
		&drawing.SVGSize,
		&drawing.CreatedBy,
		&drawing.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	return &drawing, nil
}

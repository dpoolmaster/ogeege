package tools

import (
	"context"
	"encoding/json"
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
    kind,
    caption,
    source,
    source_mp,
    svg_size,
    created_by,
    created_at,
    scene
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
`

const getDrawingQuery = `
SELECT
    id,
    storage_key,
    task_text,
    kind,
    caption,
    source,
    source_mp,
    svg_size,
    created_by,
    created_at,
    scene
FROM tools.drawings
WHERE id = $1
`

const getDrawingByKeyQuery = `
SELECT
    id,
    storage_key,
    task_text,
    kind,
    caption,
    source,
    source_mp,
    svg_size,
    created_by,
    created_at,
    scene
FROM tools.drawings
WHERE storage_key = $1
`

const deleteDrawingQuery = `
DELETE FROM tools.drawings
WHERE id = $1
`

const listDrawingsPageQuery = `
SELECT
    id,
    storage_key,
    task_text,
    kind,
    caption,
    source,
    source_mp,
    svg_size,
    created_by,
    created_at
FROM tools.drawings
ORDER BY created_at DESC, id DESC
LIMIT $1 OFFSET $2
`

const listDrawingsPageBySourceQuery = `
SELECT
    id,
    storage_key,
    task_text,
    kind,
    caption,
    source,
    source_mp,
    svg_size,
    created_by,
    created_at
FROM tools.drawings
WHERE source = $3
ORDER BY created_at DESC, id DESC
LIMIT $1 OFFSET $2
`

const countDrawingsQuery = `
SELECT COUNT(*)
FROM tools.drawings
`

const countDrawingsBySourceQuery = `
SELECT COUNT(*)
FROM tools.drawings
WHERE source = $1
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
	ListDrawingsPage(ctx context.Context, q db.Querier, source string, limit, offset int) ([]Drawing, error)
	CountDrawings(ctx context.Context, q db.Querier, source string) (int, error)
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
	scene, err := encodeScene(drawing.Scene)
	if err != nil {
		return fmt.Errorf("сохранить рисунок: %w", err)
	}
	_, err = q.Exec(
		ctx,
		insertDrawingQuery,
		drawing.ID,
		drawing.StorageKey,
		drawing.TaskText,
		drawing.Kind,
		drawing.Caption,
		drawing.Source,
		drawing.SourceMP,
		drawing.SVGSize,
		drawing.CreatedBy,
		drawing.CreatedAt,
		scene,
	)
	if err != nil {
		return fmt.Errorf("сохранить рисунок: %w", err)
	}

	return nil
}

// GetDrawing возвращает рисунок по идентификатору вместе со сценой.
func (r *PgDrawingRepository) GetDrawing(ctx context.Context, q db.Querier, id uuid.UUID) (*Drawing, error) {
	drawing, err := scanDrawingWithScene(q.QueryRow(ctx, getDrawingQuery, id))
	if err != nil {
		return nil, fmt.Errorf("прочитать рисунок: %w", err)
	}

	return drawing, nil
}

// GetDrawingByKey возвращает рисунок по ключу хранилища вместе со сценой.
func (r *PgDrawingRepository) GetDrawingByKey(ctx context.Context, q db.Querier, storageKey string) (*Drawing, error) {
	drawing, err := scanDrawingWithScene(q.QueryRow(ctx, getDrawingByKeyQuery, storageKey))
	if err != nil {
		return nil, fmt.Errorf("прочитать рисунок по ключу: %w", err)
	}

	return drawing, nil
}

// ListDrawingsPage возвращает страницу рисунков от новых к старым.
func (r *PgDrawingRepository) ListDrawingsPage(ctx context.Context, q db.Querier, source string, limit, offset int) ([]Drawing, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if source == "" {
		rows, err = q.Query(ctx, listDrawingsPageQuery, limit, offset)
	} else {
		rows, err = q.Query(ctx, listDrawingsPageBySourceQuery, limit, offset, source)
	}
	if err != nil {
		return nil, fmt.Errorf("выбрать страницу рисунков: %w", err)
	}
	defer rows.Close()

	var drawings []Drawing
	for rows.Next() {
		drawing, err := scanDrawing(rows)
		if err != nil {
			return nil, fmt.Errorf("прочитать страницу рисунков: %w", err)
		}
		drawings = append(drawings, *drawing)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать страницу рисунков: %w", err)
	}

	return drawings, nil
}

// CountDrawings возвращает число сохранённых рисунков, при необходимости
// только указанного источника.
func (r *PgDrawingRepository) CountDrawings(ctx context.Context, q db.Querier, source string) (int, error) {
	var (
		total int
		err   error
	)
	if source == "" {
		err = q.QueryRow(ctx, countDrawingsQuery).Scan(&total)
	} else {
		err = q.QueryRow(ctx, countDrawingsBySourceQuery, source).Scan(&total)
	}
	if err != nil {
		return 0, fmt.Errorf("посчитать рисунки: %w", err)
	}

	return total, nil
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
		&drawing.Kind,
		&drawing.Caption,
		&drawing.Source,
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

func scanDrawingWithScene(row pgx.Row) (*Drawing, error) {
	var (
		drawing   Drawing
		sceneJSON []byte
	)
	err := row.Scan(
		&drawing.ID,
		&drawing.StorageKey,
		&drawing.TaskText,
		&drawing.Kind,
		&drawing.Caption,
		&drawing.Source,
		&drawing.SourceMP,
		&drawing.SVGSize,
		&drawing.CreatedBy,
		&drawing.CreatedAt,
		&sceneJSON,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if len(sceneJSON) > 0 {
		var scene Scene
		if err := json.Unmarshal(sceneJSON, &scene); err != nil {
			return nil, fmt.Errorf("разобрать сцену рисунка: %w", err)
		}
		drawing.Scene = &scene
	}

	return &drawing, nil
}

func encodeScene(scene *Scene) (any, error) {
	if scene == nil {
		return nil, nil
	}
	data, err := json.Marshal(scene)
	if err != nil {
		return nil, fmt.Errorf("сериализовать сцену рисунка: %w", err)
	}

	return string(data), nil
}

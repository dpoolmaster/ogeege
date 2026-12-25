// Package tools реализует служебные инструменты администратора: раздел
// «Инструменты» с вкладками и генерацию рисунков к учебным материалам.
package tools

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Виды иллюстраций, поддерживаемые инструментом рисунков.
const (
	KindGeometry = "geometry"
	KindChart    = "chart"
	KindGraph    = "graph"
	KindScheme   = "scheme"
)

// Источники рисунков: ручной инструмент, генерация для теории и рисунок
// от руки из редактора.
const (
	SourceTask   = "task"
	SourceTheory = "theory"
	SourceManual = "manual"
)

// Значения по умолчанию для ручного сценария вкладки «Рисунки».
const (
	DefaultKind    = KindGeometry
	DefaultCaption = "Рисунок к задаче"
	DefaultSource  = SourceTask
)

var (
	// ErrNotFound возвращается, когда рисунок отсутствует в базе данных.
	ErrNotFound = errors.New("рисунок не найден")
	// ErrInvalid возвращается при некорректных входных данных или ключе.
	ErrInvalid = errors.New("некорректные данные")
	// ErrConflict возвращается, когда рисунок ещё используется в контенте.
	ErrConflict = errors.New("рисунок используется")
	// ErrRender возвращается, когда MetaPost не построил рисунок.
	ErrRender = errors.New("не удалось построить рисунок")
	// ErrRenderAborted возвращается, когда сборка рисунка прервана таймаутом
	// или отменой контекста: такие ошибки не повторяются автоматически.
	ErrRenderAborted = errors.New("сборка рисунка прервана")
	// ErrStorage возвращается при ошибке объектного хранилища.
	ErrStorage = errors.New("ошибка объектного хранилища")
	// ErrAIUnavailable возвращается, когда модель отключена или недоступна.
	ErrAIUnavailable = errors.New("модель недоступна")
	// ErrAITimeout возвращается, когда модель не ответила за отведённое время.
	ErrAITimeout = errors.New("истёк таймаут модели")
	// ErrAIBudget возвращается при исчерпанном суточном бюджете AI.
	ErrAIBudget = errors.New("исчерпан бюджет AI")
)

// IllustrationKind описывает вид иллюстрации и его встроенный промпт.
type IllustrationKind struct {
	Code       string
	PromptPath string
}

var illustrationKinds = []IllustrationKind{
	{Code: KindGeometry, PromptPath: "prompts/geometric_picture.md"},
	{Code: KindChart, PromptPath: "prompts/illustration-chart.md"},
	{Code: KindGraph, PromptPath: "prompts/illustration-graph.md"},
	{Code: KindScheme, PromptPath: "prompts/illustration-scheme.md"},
}

// ValidIllustrationKind сообщает, входит ли вид в фиксированный набор.
func ValidIllustrationKind(kind string) bool {
	_, ok := illustrationPrompt(kind)
	return ok
}

// IllustrationKindCodes возвращает допустимые виды иллюстраций.
func IllustrationKindCodes() []string {
	codes := make([]string, 0, len(illustrationKinds))
	for _, kind := range illustrationKinds {
		codes = append(codes, kind.Code)
	}

	return codes
}

func illustrationPrompt(kind string) (string, bool) {
	for _, item := range illustrationKinds {
		if item.Code == kind {
			return item.PromptPath, true
		}
	}

	return "", false
}

// ValidSource сообщает, входит ли источник в allowlist task/theory/manual.
func ValidSource(source string) bool {
	return source == SourceTask || source == SourceTheory || source == SourceManual
}

// validGenerateSource ограничивает источники AI-генерации: ручной рисунок
// создаётся только сценарием CreateManualDrawing, а не моделью.
func validGenerateSource(source string) bool {
	return source == SourceTask || source == SourceTheory
}

// Reference описывает место, где ещё используется рисунок.
type Reference struct {
	Kind  string
	Field string
	Count int
}

// ReferenceChecker сообщает места, где используется рисунок.
// Интерфейс объявлен потребителем (tools); реализацию предоставляет content
// через адаптер, собранный в cmd/server/main.go.
type ReferenceChecker interface {
	DrawingReferences(ctx context.Context, url string) ([]Reference, error)
}

// DrawingUsage описывает одно место использования рисунка в материале
// контента: версию теории, задание или старую версию задания.
type DrawingUsage struct {
	Kind    string
	ID      uuid.UUID
	Title   string
	Version int
	Status  string
	Fields  []string
}

// DrawingUsageLister возвращает детальные сведения об использовании рисунков
// пачкой по списку адресов /drawings/<uuid>.svg.
// Интерфейс объявлен потребителем (tools); реализацию предоставляет content
// через адаптер, собранный в cmd/server/main.go.
type DrawingUsageLister interface {
	DrawingUsages(ctx context.Context, urls []string) (map[string][]DrawingUsage, error)
}

// DrawingSessionUsageChecker сообщает, сколько снимков сессий обучения
// ссылаются на рисунок. Интерфейс объявлен потребителем (tools); реализацию
// предоставляет learning.
type DrawingSessionUsageChecker interface {
	DrawingUsage(ctx context.Context, url string) (int, error)
}

// ReferenceConflictError возвращает конфликт удаления с перечнем связанных данных.
type ReferenceConflictError struct {
	References []Reference
}

// Error возвращает безопасное сообщение для пользователя.
func (e *ReferenceConflictError) Error() string {
	return "Нельзя удалить рисунок: на него ещё ссылаются другие данные"
}

// Is сохраняет совместимость с errors.Is(err, ErrConflict).
func (e *ReferenceConflictError) Is(target error) bool {
	return target == ErrConflict
}

// Drawing описывает сохранённый рисунок.
//
// CreatedBy — логическая ссылка на пользователя без Foreign Key: проверку
// существования пользователя выполняет модуль auth.
type Drawing struct {
	ID           uuid.UUID
	StorageKey   string
	TaskText     string
	Kind         string
	Caption      string
	Source       string
	SourceMP     string
	SVGSize      int64
	CreatedBy    *uuid.UUID
	CreatedAt    time.Time
	Scene        *Scene
	Usage        []DrawingUsage
	SessionUsage int
}

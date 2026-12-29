// Package admin реализует административный API, аудит и управление пользователями.
package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/storage"
)

// PlatformMetrics содержит показатели платформы без персональных данных.
type PlatformMetrics struct {
	Users         int
	Sessions      int
	PendingReview int
	AICost        float64
	From          time.Time
	To            time.Time
}

// ErrForbidden возвращается при недостаточных правах.
var ErrForbidden = errors.New("недостаточно прав")

// ErrIllustrationFailed возвращается, когда инструмент не смог создать рисунок.
var ErrIllustrationFailed = errors.New("не удалось сгенерировать иллюстрацию")

// ErrDrawingNotFound возвращается, когда рисунок для подтверждения не найден.
var ErrDrawingNotFound = errors.New("рисунок не найден")

// ErrDrawingTooLarge возвращается, когда SVG рисунка превышает допустимый размер.
var ErrDrawingTooLarge = errors.New("рисунок слишком большой")

// ErrDrawingUnavailable возвращается, когда содержимое рисунка не удалось прочитать.
var ErrDrawingUnavailable = errors.New("не удалось прочитать рисунок")

// MaxDrawingSVGBytes — предел размера читаемого SVG рисунка.
const MaxDrawingSVGBytes int64 = storage.MaxImageBytes

// ErrNoTopicCandidates возвращается, когда у номера КИМ задания нет связанных подтем.
var ErrNoTopicCandidates = errors.New("у номера КИМ нет связанных подтем")

// ErrInvalidTopicSuggestion возвращается, когда модель предложила недопустимую тему.
var ErrInvalidTopicSuggestion = errors.New("модель предложила недопустимую тему")

// ErrEmptyTopicCatalog возвращается, когда в рубрикаторе трека нет тем для определения.
var ErrEmptyTopicCatalog = errors.New("в рубрикаторе трека нет тем для определения")

// ErrNoCompatibleTopics возвращается, когда в рубрикаторе нет тем, связанных с
// номерами КИМ выбранного типа ответа.
var ErrNoCompatibleTopics = errors.New("в рубрикаторе трека нет тем для выбранного типа ответа КИМ")

// ErrInvalidKimSuggestion возвращается, когда модель предложила номер КИМ вне списка кандидатов.
var ErrInvalidKimSuggestion = errors.New("модель предложила недопустимый номер КИМ")

// ErrTopicNotLinkedToKim возвращается, когда после всех попыток выбранная тема не связана с КИМ.
var ErrTopicNotLinkedToKim = errors.New("тема не связана с выбранным номером КИМ")

// TaskTopicSuggestion — предложенная моделью тема задания.
type TaskTopicSuggestion struct {
	TaskID  uuid.UUID
	TopicID uuid.UUID
	Code    string
	Title   string
	Model   string
}

// TaskTopicFormInput содержит данные формы задания для определения темы.
// KimNumberID — уже выбранный в форме номер КИМ; по его типу ответа
// определяется ожидаемый тип, а сам номер сохраняется, если ветки ФОП не
// дали совместимого номера. AnswerKind — вид проверки ответа из формы,
// который задаёт тип ответа, когда номер КИМ ещё не выбран.
type TaskTopicFormInput struct {
	ExamYearID          uuid.UUID
	KimNumberID         *uuid.UUID
	AnswerKind          string
	StatementMD         string
	Options             []string
	AnswerDisplay       string
	ReferenceSolutionMD string
}

// TaskTopicFormSuggestion — тема, предложенная моделью по форме задания.
type TaskTopicFormSuggestion struct {
	TopicID     uuid.UUID
	Code        string
	Title       string
	Model       string
	KimNumberID *uuid.UUID
	KimNumber   int
}

// Источники рисунков, которые передаются инструменту рисунков.
const (
	IllustrationSourceTheory = "theory"
	IllustrationSourceTask   = "task"
)

// IllustrationInput описывает запрос генерации иллюстрации.
type IllustrationInput struct {
	Kind    string
	Brief   string
	Caption string
	Source  string
}

// TaskSolutionFormInput содержит текущие данные формы задания для генерации
// эталонного решения без сохранения задания.
type TaskSolutionFormInput struct {
	ExamYearID    uuid.UUID
	KimNumberID   uuid.UUID
	TopicID       *uuid.UUID
	Difficulty    content.Difficulty
	StatementMD   string
	AnswerSpec    json.RawMessage
	AnswerDisplay string
	Options       []content.TaskOptionInput
}

// TaskSolutionResult — сгенерированное эталонное решение задания.
type TaskSolutionResult struct {
	Answer          string
	Content         string
	Model           string
	TemplateID      uuid.UUID
	TemplateVersion int
}

// TaskSolutionIllustrationInput содержит данные маркера иллюстрации решения.
type TaskSolutionIllustrationInput struct {
	Kind    string
	Caption string
	Brief   string
}

// TaskSolutionIllustrationConfirmResult — текст решения после подтверждения
// иллюстрации без сохранения задания.
type TaskSolutionIllustrationConfirmResult struct {
	ContentMD string
}

// IllustrationResult — созданный или сохранённый рисунок инструмента.
type IllustrationResult struct {
	DrawingID uuid.UUID
	URL       string
	Kind      string
	Caption   string
	Brief     string
	Source    string
}

// IllustrationGenerator генерирует рисунок по виду, описанию и подписи.
// Интерфейс объявлен потребителем (admin); реализацию предоставляет tools
// через адаптер, собранный в cmd/server/main.go.
type IllustrationGenerator interface {
	GenerateIllustration(ctx context.Context, in IllustrationInput, userID uuid.UUID) (*IllustrationResult, error)
}

// SVGRasterizer растеризует SVG-рисунок в PNG.
// Интерфейс объявлен потребителем (admin); реализацию предоставляет tools
// через адаптер, собранный в cmd/server/main.go.
type SVGRasterizer interface {
	Rasterize(ctx context.Context, svg []byte) ([]byte, error)
}

// DrawingLibrary предоставляет доступ к сохранённым рисункам инструмента.
// Интерфейс объявлен потребителем (admin); реализацию предоставляет tools
// через адаптер, собранный в cmd/server/main.go.
type DrawingLibrary interface {
	GetDrawing(ctx context.Context, id uuid.UUID) (*IllustrationResult, error)
	DeleteDrawing(ctx context.Context, id uuid.UUID) error
	OpenDrawing(ctx context.Context, id uuid.UUID) (io.ReadCloser, error)
}

// TheoryIllustrationResult описывает созданный рисунок для превью.
type TheoryIllustrationResult struct {
	DrawingID uuid.UUID
	URL       string
	Kind      string
	Caption   string
}

// TheoryIllustrationConfirmResult описывает черновик после подтверждения
// иллюстрации.
type TheoryIllustrationConfirmResult struct {
	Theory        *content.Theory
	ContentMD     string
	Illustrations []content.TheoryIllustration
	Remaining     int
}

// Actor — автор административного действия.
type Actor struct {
	ID   uuid.UUID
	Role auth.Role
	IP   string
}

// TaskChange — запись истории изменений задания с подставленным email автора.
type TaskChange struct {
	ID         uuid.UUID
	CreatedAt  time.Time
	Action     string
	ActorID    uuid.UUID
	ActorRole  string
	ActorEmail string
	Changes    []content.TaskChangeField
}

// AuditEntry — запись журнала аудита.
type AuditEntry struct {
	ID        uuid.UUID
	ActorID   uuid.UUID
	ActorRole string
	Action    string
	Entity    string
	EntityID  *uuid.UUID
	Before    json.RawMessage
	After     json.RawMessage
	IP        string
	CreatedAt time.Time
}

// AuditFilter — фильтр журнала аудита.
type AuditFilter struct {
	Cursor  uuid.UUID
	Limit   int
	ActorID *uuid.UUID
	Action  string
	Entity  string
	From    *time.Time
	To      *time.Time
}

// UserSummary — безопасное представление пользователя для админки.
type UserSummary struct {
	ID        uuid.UUID
	Email     string
	Role      auth.Role
	Status    auth.Status
	CreatedAt time.Time
	UpdatedAt time.Time
}

// TheoryBatchStatus — общий статус пакетной генерации теории подтем.
type TheoryBatchStatus string

const (
	TheoryBatchRunning             TheoryBatchStatus = "running"
	TheoryBatchCompleted           TheoryBatchStatus = "completed"
	TheoryBatchCompletedWithErrors TheoryBatchStatus = "completed_with_errors"
	TheoryBatchFailed              TheoryBatchStatus = "failed"
)

// TheoryBatchItemStatus — статус обработки одной подтемы в пакете.
type TheoryBatchItemStatus string

const (
	TheoryBatchItemPending TheoryBatchItemStatus = "pending"
	TheoryBatchItemRunning TheoryBatchItemStatus = "running"
	TheoryBatchItemDone    TheoryBatchItemStatus = "done"
	TheoryBatchItemSkipped TheoryBatchItemStatus = "skipped"
	TheoryBatchItemError   TheoryBatchItemStatus = "error"
)

// SubtopicTheoryState — подтема крупной темы с признаком наличия теории.
type SubtopicTheoryState struct {
	TopicID    uuid.UUID
	Title      string
	Code       string
	OrderIndex int
	HasTheory  bool
}

// SubtopicsTheorySummary — сводка по подтемам крупной темы.
type SubtopicsTheorySummary struct {
	Total         int
	WithTheory    int
	WithoutTheory int
}

// TheoryBatchCounts — счётчики прогресса пакетной генерации.
type TheoryBatchCounts struct {
	Total   int
	Pending int
	Running int
	Done    int
	Skipped int
	Errors  int
}

// TheoryBatchItem — состояние обработки подтемы в пакетном запуске.
type TheoryBatchItem struct {
	TopicID    uuid.UUID
	Title      string
	Code       string
	OrderIndex int
	Status     TheoryBatchItemStatus
	Error      string
	VersionID  *uuid.UUID
}

// TheoryBatchRun — текущий или последний пакетный запуск генерации теории.
type TheoryBatchRun struct {
	Status    TheoryBatchStatus
	Error     string
	StartedAt time.Time
	UpdatedAt time.Time
	Counts    TheoryBatchCounts
	Items     []TheoryBatchItem
}

// SubtopicsTheoryStatusView — состояние пакетной генерации теории подтем.
type SubtopicsTheoryStatusView struct {
	TopicID   uuid.UUID
	Subtopics []SubtopicTheoryState
	Summary   SubtopicsTheorySummary
	Run       *TheoryBatchRun
}

// TaskAIFillStatus — статус фонового пакетного AI-заполнения заданий.
type TaskAIFillStatus string

const (
	TaskAIFillRunning   TaskAIFillStatus = "running"
	TaskAIFillCompleted TaskAIFillStatus = "completed"
	TaskAIFillAborted   TaskAIFillStatus = "aborted"
	TaskAIFillFailed    TaskAIFillStatus = "failed"
)

// TaskAIFillCounts — счётчики прогресса пакетного AI-заполнения.
type TaskAIFillCounts struct {
	Total     int
	Processed int
	Succeeded int
	Failed    int
	Skipped   int
}

// TaskAIFillCurrentTask — задание, обрабатываемое в данный момент.
type TaskAIFillCurrentTask struct {
	TaskID    uuid.UUID
	Statement string
}

// TaskAIFillLogEntry — запись журнала пакетного AI-заполнения.
type TaskAIFillLogEntry struct {
	Seq       int64
	At        time.Time
	Kind      string
	TaskID    *uuid.UUID
	TaskLabel string
	Message   string
}

// TaskAIFillRun — состояние текущего или последнего пакетного запуска.
type TaskAIFillRun struct {
	Status     TaskAIFillStatus
	Error      string
	Limit      int
	StartedAt  time.Time
	UpdatedAt  time.Time
	FinishedAt *time.Time
	Counts     TaskAIFillCounts
	Current    *TaskAIFillCurrentTask
}

// TaskAIFillStatusView — снимок состояния и новые записи журнала.
type TaskAIFillStatusView struct {
	Run     *TaskAIFillRun
	Log     []TaskAIFillLogEntry
	LastSeq int64
}

// NewUserSummary создаёт безопасное представление пользователя.
func NewUserSummary(user *auth.User) UserSummary {
	return UserSummary{
		ID:        user.ID,
		Email:     user.Email,
		Role:      user.Role,
		Status:    user.Status,
		CreatedAt: user.CreatedAt,
		UpdatedAt: user.UpdatedAt,
	}
}

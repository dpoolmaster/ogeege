package content

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// ImportJobKind — вид работы импорта.
type ImportJobKind string

const (
	ImportKindFipiScan    ImportJobKind = "fipi_scan"
	ImportKindSdamgiaSync ImportJobKind = "sdamgia_sync"
)

// Valid сообщает, известен ли вид работы.
func (k ImportJobKind) Valid() bool {
	return k == ImportKindFipiScan || k == ImportKindSdamgiaSync
}

// ImportBank — открытый банк ФИПИ, из которого берутся задания.
type ImportBank string

const (
	ImportBankEGE ImportBank = "ege"
	ImportBankOGE ImportBank = "oge"
)

// Valid сообщает, известен ли банк.
func (b ImportBank) Valid() bool {
	return b == ImportBankEGE || b == ImportBankOGE
}

// ImportJobStatus — состояние работы импорта.
type ImportJobStatus string

const (
	ImportJobPending   ImportJobStatus = "pending"
	ImportJobRunning   ImportJobStatus = "running"
	ImportJobPaused    ImportJobStatus = "paused"
	ImportJobCompleted ImportJobStatus = "completed"
	ImportJobFailed    ImportJobStatus = "failed"
	ImportJobCancelled ImportJobStatus = "cancelled"
)

// Valid сообщает, известно ли состояние работы.
func (s ImportJobStatus) Valid() bool {
	switch s {
	case ImportJobPending, ImportJobRunning, ImportJobPaused,
		ImportJobCompleted, ImportJobFailed, ImportJobCancelled:
		return true
	default:
		return false
	}
}

// Active сообщает, занимает ли работа слот единственной активной работы.
func (s ImportJobStatus) Active() bool {
	return s == ImportJobPending || s == ImportJobRunning || s == ImportJobPaused
}

// ImportItemStatus — стадия обработки элемента импорта.
type ImportItemStatus string

const (
	ImportItemPending        ImportItemStatus = "pending"
	ImportItemFetched        ImportItemStatus = "fetched"
	ImportItemParsed         ImportItemStatus = "parsed"
	ImportItemMapped         ImportItemStatus = "mapped"
	ImportItemAwaitingAnswer ImportItemStatus = "awaiting_answer"
	ImportItemVerified       ImportItemStatus = "verified"
	ImportItemNeedsReview    ImportItemStatus = "needs_review"
	ImportItemImported       ImportItemStatus = "imported"
	ImportItemDuplicate      ImportItemStatus = "duplicate"
	ImportItemFailed         ImportItemStatus = "failed"
)

// Valid сообщает, известен ли статус элемента.
func (s ImportItemStatus) Valid() bool {
	switch s {
	case ImportItemPending, ImportItemFetched, ImportItemParsed, ImportItemMapped,
		ImportItemAwaitingAnswer, ImportItemVerified, ImportItemNeedsReview,
		ImportItemImported, ImportItemDuplicate, ImportItemFailed:
		return true
	default:
		return false
	}
}

// ExternalMatchStatus — состояние привязки внешнего снимка.
type ExternalMatchStatus string

const (
	ExternalMatchProposed ExternalMatchStatus = "proposed"
	ExternalMatchAccepted ExternalMatchStatus = "accepted"
	ExternalMatchRejected ExternalMatchStatus = "rejected"
)

// Valid сообщает, известно ли состояние привязки.
func (s ExternalMatchStatus) Valid() bool {
	return s == ExternalMatchProposed || s == ExternalMatchAccepted || s == ExternalMatchRejected
}

// ExternalMatchMethod — способ сопоставления снимка.
type ExternalMatchMethod string

const (
	ExternalMatchTextShingle ExternalMatchMethod = "text_shingle"
	ExternalMatchImagePHash  ExternalMatchMethod = "image_phash"
	ExternalMatchManual      ExternalMatchMethod = "manual"
)

// Valid сообщает, известен ли способ сопоставления.
func (m ExternalMatchMethod) Valid() bool {
	return m == ExternalMatchTextShingle || m == ExternalMatchImagePHash || m == ExternalMatchManual
}

// ImportJobSettings — настройки работы импорта, задаваемые данными.
type ImportJobSettings struct {
	PageSize          int        `json:"page_size"`
	DelayMS           int        `json:"delay_ms"`
	MaxAttempts       int        `json:"max_attempts"`
	MaxItemsPerDay    int        `json:"max_items_per_day"`
	Concurrency       int        `json:"concurrency"`
	UseExternalAnswer bool       `json:"use_external_answer"`
	SourceBank        ImportBank `json:"source_bank"`
	ProjectGUID       string     `json:"project_guid"`
	ListURL           string     `json:"list_url"`
	SdamgiaURL        string     `json:"sdamgia_url"`
	KesCodes          []string   `json:"kes_codes"`
	PageFrom          int        `json:"page_from"`
	PageTo            int        `json:"page_to"`
}

// ImportPreset — сохранённые настройки источника для трека.
type ImportPreset struct {
	ExamID      uuid.UUID
	SourceBank  ImportBank
	ProjectGUID string
	ListURL     string
	SdamgiaURL  string
	UpdatedAt   time.Time
}

// ImportCursor — позиция возобновления работы.
type ImportCursor struct {
	Page       int    `json:"page"`
	LastID     string `json:"last_id"`
	LastNumber int    `json:"last_number"`
}

// ImportJob — работа импорта.
type ImportJob struct {
	ID             uuid.UUID
	Kind           ImportJobKind
	ExamYearID     uuid.UUID
	Status         ImportJobStatus
	Settings       ImportJobSettings
	Cursor         ImportCursor
	Total          int
	Processed      int
	Verified       int
	NeedsReview    int
	Failed         int
	DailyProcessed int
	DailyDate      *time.Time
	LimitReached   bool
	LastError      string
	CreatedBy      *uuid.UUID
	StartedAt      *time.Time
	FinishedAt     *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// ImportJobCounterDelta — изменение счётчиков работы импорта.
type ImportJobCounterDelta struct {
	Processed   int
	Verified    int
	NeedsReview int
	Failed      int
}

// ImportImage — изображение условия из источника.
type ImportImage struct {
	URL string `json:"url"`
	Alt string `json:"alt"`
}

// ImportOption — вариант ответа из источника.
type ImportOption struct {
	Label     string `json:"label"`
	ContentMD string `json:"content_md"`
}

// ImportQueueItem — элемент очереди импорта.
type ImportQueueItem struct {
	ID              uuid.UUID
	JobID           uuid.UUID
	ExamYearID      uuid.UUID
	Source          string
	ExternalID      string
	ExternalGUID    string
	SourceURL       string
	Status          ImportItemStatus
	AnswerType      string
	KesCodes        []string
	KimNumberID     *uuid.UUID
	TopicID         *uuid.UUID
	Difficulty      Difficulty
	MaxPrimaryScore float64
	StatementMD     string
	StatementRaw    string
	Images          []ImportImage
	Options         []ImportOption
	AnswerCandidate string
	AnswerDisplay   string
	AnswerVerified  bool
	AIAttempts      int
	SolveAttempts   int
	ContentHash     []byte
	ImagePHash      string
	TaskID          *uuid.UUID
	Incomplete      bool
	Error           string
	ReviewReason    string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ImportItemMappingInput содержит ручную правку сопоставления элемента
// импорта: тип ответа, номер КИМ и тему.
type ImportItemMappingInput struct {
	AnswerType  string
	KimNumberID uuid.UUID
	TopicID     *uuid.UUID
}

// ExternalTask — снимок задания внешнего источника решений.
type ExternalTask struct {
	ID          uuid.UUID
	Source      string
	ExternalID  string
	URL         string
	StatementMD string
	AnswerText  string
	SolutionMD  string
	ContentHash []byte
	ImagePHash  string
	FetchedAt   time.Time
}

// ExternalTaskMatch — привязка снимка к элементу импорта.
type ExternalTaskMatch struct {
	ID             uuid.UUID
	ExternalTaskID uuid.UUID
	ImportItemID   uuid.UUID
	Score          float64
	Method         ExternalMatchMethod
	Status         ExternalMatchStatus
	DecidedBy      *uuid.UUID
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// ExamYearCloneReport — итог переноса заданий в новый учебный год.
type ExamYearCloneReport struct {
	SourceYearID      uuid.UUID
	TargetYearID      uuid.UUID
	TasksCopied       int
	TasksSkipped      int
	RubricsCopied     int
	ScoreScalesCopied int
	AttachmentsCopied int
	MissingNumbers    []int
	Warnings          []string
}

// ImportJobInput содержит данные новой работы.
type ImportJobInput struct {
	Kind       ImportJobKind
	ExamYearID uuid.UUID
	Settings   ImportJobSettings
	CreatedBy  *uuid.UUID
}

// ImportJobFilter — фильтр списка работ.
type ImportJobFilter struct {
	Cursor     uuid.UUID
	Limit      int
	Status     *ImportJobStatus
	Kind       *ImportJobKind
	ExamYearID *uuid.UUID
	Unfinished bool
}

// ImportItemCursor — позиция курсора списка элементов по последнему изменению.
type ImportItemCursor struct {
	UpdatedAt time.Time
	ID        uuid.UUID
}

// ImportItemFilter — фильтр списка элементов.
type ImportItemFilter struct {
	JobID         uuid.UUID
	Cursor        *ImportItemCursor
	Limit         int
	Status        *ImportItemStatus
	Source        string
	MinMatchScore *float64
	Incomplete    bool
}

// ImportItemUpdate содержит изменяемые поля элемента.
type ImportItemUpdate struct {
	Status          *ImportItemStatus
	KimNumberID     *uuid.UUID
	TopicID         *uuid.UUID
	Difficulty      *Difficulty
	MaxPrimaryScore *float64
	StatementMD     *string
	StatementRaw    *string
	Images          *[]ImportImage
	Options         *[]ImportOption
	AnswerType      *string
	AnswerCandidate *string
	AnswerDisplay   *string
	AnswerVerified  *bool
	AIAttempts      *int
	SolveAttempts   *int
	ContentHash     []byte
	ImagePHash      string
	TaskID          *uuid.UUID
	Error           *string
	ReviewReason    *string
}

// MarshalSettings сериализует настройки работы.
func MarshalSettings(settings ImportJobSettings) ([]byte, error) {
	return json.Marshal(settings)
}

// UnmarshalSettings разбирает настройки работы.
func UnmarshalSettings(raw []byte) (ImportJobSettings, error) {
	var settings ImportJobSettings
	if len(raw) == 0 {
		return settings, nil
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return ImportJobSettings{}, err
	}

	return settings, nil
}

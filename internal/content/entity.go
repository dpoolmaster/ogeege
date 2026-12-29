// Package content реализует учебный контент: треки, структуру КИМ, темы,
// теорию, банк заданий, варианты, рубрики и шкалы перевода.
package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// SubjectOption — допустимый предмет трека: код и отображаемое название.
type SubjectOption struct {
	Code  string
	Title string
}

var subjects = []SubjectOption{
	{Code: "math", Title: "Математика"},
	{Code: "physics", Title: "Физика"},
	{Code: "russian", Title: "Русский язык"},
	{Code: "informatics", Title: "Информатика"},
}

// Subjects возвращает допустимые предметы в порядке отображения.
func Subjects() []SubjectOption {
	result := make([]SubjectOption, len(subjects))
	copy(result, subjects)

	return result
}

// ValidSubject сообщает, входит ли код предмета в список допустимых.
func ValidSubject(code string) bool {
	for _, subject := range subjects {
		if subject.Code == code {
			return true
		}
	}

	return false
}

// Status — статус публикации сущности контента.
type Status string

const (
	StatusDraft     Status = "draft"
	StatusPublished Status = "published"
	StatusArchived  Status = "archived"
)

// Valid сообщает, известен ли статус.
func (s Status) Valid() bool {
	switch s {
	case StatusDraft, StatusPublished, StatusArchived:
		return true
	default:
		return false
	}
}

// AnswerType — тип ответа задания.
type AnswerType string

const (
	AnswerTypeShort    AnswerType = "short"
	AnswerTypeExtended AnswerType = "extended"
)

// Valid сообщает, известен ли тип ответа.
func (a AnswerType) Valid() bool {
	return a == AnswerTypeShort || a == AnswerTypeExtended
}

// Difficulty — сложность задания.
type Difficulty string

const (
	DifficultyEasy   Difficulty = "easy"
	DifficultyMedium Difficulty = "medium"
	DifficultyHard   Difficulty = "hard"
)

// Valid сообщает, известна ли сложность.
func (d Difficulty) Valid() bool {
	switch d {
	case DifficultyEasy, DifficultyMedium, DifficultyHard:
		return true
	default:
		return false
	}
}

// VariantKind — назначение варианта.
type VariantKind string

const (
	VariantDiagnostic VariantKind = "diagnostic"
	VariantPractice   VariantKind = "practice"
	VariantMock       VariantKind = "mock"
)

// Valid сообщает, известно ли назначение варианта.
func (k VariantKind) Valid() bool {
	switch k {
	case VariantDiagnostic, VariantPractice, VariantMock:
		return true
	default:
		return false
	}
}

// NodeType — тип узла рубрикатора тем.
type NodeType string

// Допустимые типы узлов рубрикатора.
const (
	NodeSection  NodeType = "section"
	NodeTopic    NodeType = "topic"
	NodeSubtopic NodeType = "subtopic"
)

// Valid сообщает, известен ли тип узла.
func (n NodeType) Valid() bool {
	switch n {
	case NodeSection, NodeTopic, NodeSubtopic:
		return true
	default:
		return false
	}
}

// Exam — учебный трек.
type Exam struct {
	ID                 uuid.UUID
	Code               string
	Title              string
	Subject            string
	Status             Status
	SubtopicPromptFile string
	TheoryPromptFile   string
	TargetGrade        *int
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// ExamYear — учебный год трека.
type ExamYear struct {
	ID              uuid.UUID
	ExamID          uuid.UUID
	Year            int
	DurationMinutes int
	Status          Status
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// AcademicYearLabel возвращает подпись учебного года «<год−1>/<год>».
// Год экзамена хранится в Year, а подпись вычисляется и не хранится отдельно.
func (y ExamYear) AcademicYearLabel() string {
	return fmt.Sprintf("%d/%d", y.Year-1, y.Year)
}

// KimNumber — номер КИМ в структуре варианта.
type KimNumber struct {
	ID              uuid.UUID
	ExamYearID      uuid.UUID
	Number          int
	Part            int
	AnswerType      AnswerType
	MaxPrimaryScore int
	Title           string
	Description     string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Topic — тема трека.
type Topic struct {
	ID                            uuid.UUID
	ExamID                        uuid.UUID
	ParentID                      *uuid.UUID
	Code                          string
	Title                         string
	OrderIndex                    int
	NodeType                      NodeType
	Description                   string
	TargetGrade                   *int
	IntroducedInGrade             *int
	RecommendedGrades             []int
	Content                       json.RawMessage
	LearningOutcomes              json.RawMessage
	OgeSignificance               json.RawMessage
	OgeRelevance                  json.RawMessage
	MethodologicalRecommendations json.RawMessage
	HasTheory                     bool
	CreatedAt                     time.Time
	UpdatedAt                     time.Time
}

// KimTopic — связь номера КИМ с темой.
type KimTopic struct {
	KimNumberID uuid.UUID
	TopicID     uuid.UUID
	Weight      float64
}

// TopicKimNumber — номер КИМ учебного года, связанный с темой.
type TopicKimNumber struct {
	KimNumberID uuid.UUID
	Number      int
	AnswerType  AnswerType
	Description string
}

// TopicFopBranchNode — узел ветки ФОП от целевого элемента содержания.
type TopicFopBranchNode struct {
	ContentCode   string
	FopDocumentID uuid.UUID
	Depth         int
	NodeType      string
	Code          string
	Text          string
}

// TopicFopBranch — ветка ФОП от целевого элемента содержания и связанные с ней КИМ.
type TopicFopBranch struct {
	ContentCode string
	KimNumbers  []TopicKimNumber
	Nodes       []TopicFopBranchNode
}

// TheoryState — состояние действующей теории темы для связанного кода КИМ.
type TheoryState string

const (
	TheoryStatePublished          TheoryState = "published"
	TheoryStatePublishedWithDraft TheoryState = "published_with_draft"
	TheoryStateEmpty              TheoryState = "empty"
	TheoryStateUnpublished        TheoryState = "unpublished"
	TheoryStateMissing            TheoryState = "missing"
)

// KimTopicCode — код темы, связанной с номером КИМ.
type KimTopicCode struct {
	KimNumberID uuid.UUID
	TopicID     uuid.UUID
	Code        string
	TheoryState TheoryState
}

// KimFopTopicsResult — результат привязки тем номера КИМ по разметке ФОП.
type KimFopTopicsResult struct {
	Added    int
	Existing int
}

// KimFopCode — код элемента содержания ФОП, связанный с номером КИМ.
// Hierarchy содержит путь от корня документа до связанного кода и его подпункты.
type KimFopCode struct {
	KimNumberID uuid.UUID
	Code        string
	Title       string
	Hierarchy   []KimFopHierarchyNode
}

// KimTopicLink — связь листового узла ФОП с темой трека и состоянием её теории.
type KimTopicLink struct {
	TopicID     uuid.UUID
	Code        string
	TheoryState TheoryState
}

// KimFopHierarchyNode — узел иерархии ФОП для связанного кода.
// Depth отсчитывается от корня документа (0 — корень), IsTarget отмечает сам код.
// IsLeaf отмечает узел без дочерних узлов в той же редакции ФОП, TopicLinks
// содержит связи разметки только для листовых узлов.
type KimFopHierarchyNode struct {
	ID         uuid.UUID
	NodeType   FopNodeType
	Code       string
	Heading    string
	Title      string
	Text       string
	Caption    string
	Depth      int
	IsTarget   bool
	IsLeaf     bool
	TopicLinks []KimTopicLink
}

// Theory — версия теоретического материала темы.
type Theory struct {
	ID        uuid.UUID
	TopicID   uuid.UUID
	ContentMD string
	Version   int
	Status    Status
	UpdatedBy *uuid.UUID
	CreatedAt time.Time
	UpdatedAt time.Time
}

// TheoryAncestor — предок темы в иерархии (раздел или крупная тема).
type TheoryAncestor struct {
	ID       uuid.UUID
	Title    string
	NodeType NodeType
}

// PublishedTheory — действующая опубликованная теория темы для ученика.
type PublishedTheory struct {
	Theory    Theory
	Topic     Topic
	Ancestors []TheoryAncestor
}

// TheoryTopic — тема трека с признаком наличия опубликованной теории.
type TheoryTopic struct {
	Topic                    Topic
	HasPublishedTheory       bool
	PublishedTheoryUpdatedAt *time.Time
}

// TheoryCatalogEntry — учебная единица каталога опубликованной теории.
type TheoryCatalogEntry struct {
	TopicID     uuid.UUID
	TopicTitle  string
	TopicCode   string
	NodeType    NodeType
	Ancestors   []TheoryAncestor
	KimNumberID *uuid.UUID
	KimNumber   int
	KimWeight   float64
	// UpdatedAt — дата обновления действующей опубликованной версии теории.
	UpdatedAt time.Time
}

// TheoryCatalogGroup — группа каталога по номеру КИМ.
// KimNumberID == nil обозначает группу тем без связи с номером КИМ.
type TheoryCatalogGroup struct {
	KimNumberID *uuid.UUID
	KimNumber   int
	Entries     []TheoryCatalogEntry
}

// Task — активная версия задания.
type Task struct {
	ID                  uuid.UUID
	ExamYearID          uuid.UUID
	KimNumberID         uuid.UUID
	TopicID             *uuid.UUID
	KesElementID        *uuid.UUID
	Difficulty          Difficulty
	StatementMD         string
	StatementRaw        string
	AnswerSpec          json.RawMessage
	AnswerDisplay       string
	ReferenceSolutionMD string
	Source              string
	SourceRef           string
	ExternalID          string
	ExternalURL         string
	HasPublishedRubric  bool
	TopicIsSubtopic     bool
	HasKimSubtopics     bool
	Status              Status
	IsPublic            bool
	ContentHash         []byte
	Version             int
	CreatedBy           *uuid.UUID
	CreatedAt           time.Time
	UpdatedAt           time.Time
	Options             []TaskOption

	AIFillErrorStep    string
	AIFillErrorMessage string
	AIFillFailedAt     *time.Time
	KimChangedAt       *time.Time
	PreviousKimNumber  *int
}

// TaskOption — вариант ответа задания.
type TaskOption struct {
	ID        uuid.UUID
	TaskID    uuid.UUID
	Position  int
	ContentMD string
	IsCorrect bool
}

// TaskChangeAction — действие, зафиксированное в журнале изменений задания.
type TaskChangeAction string

const (
	TaskChangeUpdate        TaskChangeAction = "update"
	TaskChangeTopicAccept   TaskChangeAction = "topic_accept"
	TaskChangeTopicReassign TaskChangeAction = "topic_reassign"
	TaskChangePublish       TaskChangeAction = "publish"
	TaskChangeArchive       TaskChangeAction = "archive"
	TaskChangeDraft         TaskChangeAction = "draft"
	TaskChangeAIFill        TaskChangeAction = "ai_fill"
)

// TaskChangeActor — автор изменения задания.
type TaskChangeActor struct {
	ID   uuid.UUID
	Role string
}

// TaskChangeField — изменившееся поле задания в человекочитаемом виде.
type TaskChangeField struct {
	Field  string `json:"field"`
	Label  string `json:"label"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// TaskChange — запись журнала изменений задания.
type TaskChange struct {
	ID        uuid.UUID
	TaskID    uuid.UUID
	ActorID   uuid.UUID
	ActorRole string
	Action    TaskChangeAction
	Changes   []TaskChangeField
	CreatedAt time.Time
}

// TaskChangeCursor — позиция keyset-пагинации журнала изменений задания.
type TaskChangeCursor struct {
	CreatedAt time.Time
	ID        uuid.UUID
}

// TaskVersion — сохранённая версия задания.
type TaskVersion struct {
	ID                  uuid.UUID
	TaskID              uuid.UUID
	Version             int
	StatementMD         string
	StatementRaw        string
	AnswerSpec          json.RawMessage
	AnswerDisplay       string
	ReferenceSolutionMD string
	Difficulty          Difficulty
	KimNumberID         uuid.UUID
	TopicID             *uuid.UUID
	Source              string
	SourceRef           string
	CreatedBy           *uuid.UUID
	CreatedAt           time.Time
}

// TaskTopicCandidate — подтема трека, связанная с номером КИМ задания.
type TaskTopicCandidate struct {
	ID            uuid.UUID
	Code          string
	Title         string
	NodeType      NodeType
	ParentContext string
}

// TaskTopicData содержит данные задания и каталог кандидатов для определения темы.
type TaskTopicData struct {
	Task       Task
	Exam       Exam
	ExamYear   ExamYear
	KimNumber  KimNumber
	Candidates []TaskTopicCandidate
}

// TaskTopicFormData содержит трек, учебный год и рубрикатор тем для
// определения темы по данным формы задания без номера КИМ.
// CompatibleTopicIDs — множество листовых тем, связанных с номерами КИМ
// выбранного учебного года и ожидаемого типа ответа.
type TaskTopicFormData struct {
	Exam               Exam
	ExamYear           ExamYear
	Topics             []Topic
	CompatibleTopicIDs map[uuid.UUID]struct{}
}

// TaskAttachment — изображение задания.
type TaskAttachment struct {
	ID         uuid.UUID
	TaskID     uuid.UUID
	Kind       string
	StorageKey string
	URL        string
	Alt        string
	CreatedAt  time.Time
}

// Variant — вариант заданий.
type Variant struct {
	ID              uuid.UUID
	ExamYearID      uuid.UUID
	Title           string
	Kind            VariantKind
	DurationMinutes int
	Status          Status
	CreatedAt       time.Time
	UpdatedAt       time.Time
	Tasks           []VariantTask
}

// VariantTask — позиция задания в варианте.
type VariantTask struct {
	ID        uuid.UUID
	VariantID uuid.UUID
	Position  int
	TaskID    uuid.UUID
	Points    int
}

// RubricCriterion — критерий оценивания части 2.
type RubricCriterion struct {
	Code        string `json:"code"`
	Description string `json:"description"`
	MaxPoints   int    `json:"max_points"`
}

// RubricCriteria — набор критериев рубрики.
type RubricCriteria []RubricCriterion

// Rubric — версия рубрики части 2.
type Rubric struct {
	ID          uuid.UUID
	KimNumberID uuid.UUID
	ExamYearID  uuid.UUID
	Version     int
	Criteria    RubricCriteria
	Status      Status
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ScoreScale — запись шкалы перевода баллов.
type ScoreScale struct {
	ID           uuid.UUID
	ExamYearID   uuid.UUID
	PrimaryScore int
	TestScore    int
	Grade        *int
	MinThreshold *int
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ExamInput содержит данные трека.
type ExamInput struct {
	Code               string
	Title              string
	Subject            string
	SubtopicPromptFile string
	TheoryPromptFile   string
	TargetGrade        *int
}

// ExamYearInput содержит данные учебного года.
type ExamYearInput struct {
	ExamID          uuid.UUID
	Year            int
	DurationMinutes int
}

// KimNumberInput содержит данные номера КИМ.
type KimNumberInput struct {
	ExamYearID      uuid.UUID
	Number          int
	Part            int
	AnswerType      AnswerType
	MaxPrimaryScore int
	Title           string
	Description     string
}

// TopicInput содержит данные темы.
type TopicInput struct {
	ExamID                        uuid.UUID
	ParentID                      *uuid.UUID
	Code                          string
	Title                         string
	OrderIndex                    int
	Description                   string
	TargetGrade                   *int
	IntroducedInGrade             *int
	RecommendedGrades             []int
	Content                       json.RawMessage
	LearningOutcomes              json.RawMessage
	OgeSignificance               json.RawMessage
	OgeRelevance                  json.RawMessage
	MethodologicalRecommendations json.RawMessage
}

// SubtopicInput содержит данные подтемы для массовой замены.
type SubtopicInput struct {
	Code                          string
	Title                         string
	OrderIndex                    int
	Description                   string
	TargetGrade                   *int
	IntroducedInGrade             *int
	RecommendedGrades             []int
	Content                       json.RawMessage
	LearningOutcomes              json.RawMessage
	OgeSignificance               json.RawMessage
	OgeRelevance                  json.RawMessage
	MethodologicalRecommendations json.RawMessage
}

// SubtopicReplacement описывает результат массовой замены подтем.
type SubtopicReplacement struct {
	Created          int
	Updated          int
	Deleted          int
	ReleasedKimLinks int
	ReleasedKesLinks int
}

// KimTopicTransferInput описывает перенос связей номера КИМ с крупной темы
// на её подтемы.
type KimTopicTransferInput struct {
	TopicID     uuid.UUID
	KimNumberID uuid.UUID
	Weights     map[uuid.UUID]float64
}

// ReassignTasksInput описывает массовое переназначение темы заданий.
type ReassignTasksInput struct {
	Filter        TaskFilter
	TargetTopicID uuid.UUID
}

// ReassignTasksResult — результат массового переназначения заданий.
type ReassignTasksResult struct {
	Updated  int
	Skipped  int
	Rejected []ReassignTaskRejection
}

// ReassignTaskRejection — задание, которое не удалось переназначить.
type ReassignTaskRejection struct {
	TaskID uuid.UUID
	Reason string
}

// ReleasedLinks возвращает общее число освобождённых привязок.
func (r SubtopicReplacement) ReleasedLinks() int {
	return r.ReleasedKimLinks + r.ReleasedKesLinks
}

// KimTopicInput содержит связь темы с номером КИМ.
type KimTopicInput struct {
	TopicID uuid.UUID
	Weight  float64
}

// TheoryInput содержит новую версию теории.
type TheoryInput struct {
	TopicID   uuid.UUID
	ContentMD string
	UpdatedBy *uuid.UUID
}

// TaskInput содержит данные задания.
type TaskInput struct {
	ExamYearID          uuid.UUID
	KimNumberID         uuid.UUID
	TopicID             *uuid.UUID
	KesElementID        *uuid.UUID
	Difficulty          Difficulty
	StatementMD         string
	StatementRaw        string
	AnswerSpec          json.RawMessage
	AnswerDisplay       string
	ReferenceSolutionMD string
	Source              string
	SourceRef           string
	CreatedBy           *uuid.UUID
	Options             []TaskOptionInput
}

// TaskOptionInput содержит данные варианта ответа.
type TaskOptionInput struct {
	ID        uuid.UUID
	Position  int
	ContentMD string
	IsCorrect bool
}

// TaskAttachmentInput содержит данные изображения задания.
type TaskAttachmentInput struct {
	Kind       string
	StorageKey string
	URL        string
	Alt        string
}

// VariantTaskInput содержит позицию ручного варианта.
type VariantTaskInput struct {
	TaskID uuid.UUID
	Points int
}

// VariantInput содержит данные ручного варианта.
type VariantInput struct {
	ExamYearID      uuid.UUID
	Title           string
	Kind            VariantKind
	DurationMinutes int
	Tasks           []VariantTaskInput
}

// GenerationRule описывает правило отбора заданий для генерации варианта.
type GenerationRule struct {
	KimNumberID uuid.UUID
	Count       int
	Difficulty  *Difficulty
	TopicID     *uuid.UUID
}

// GenerateVariantInput содержит данные генерации варианта.
type GenerateVariantInput struct {
	ExamYearID      uuid.UUID
	Title           string
	Kind            VariantKind
	DurationMinutes int
	Rules           []GenerationRule
}

// FullMockVariantInput содержит данные генерации полного пробника.
type FullMockVariantInput struct {
	ExamYearID uuid.UUID
	Title      string
}

// RubricInput содержит новую версию рубрики.
type RubricInput struct {
	KimNumberID uuid.UUID
	ExamYearID  uuid.UUID
	Criteria    RubricCriteria
}

// ScoreScaleEntry содержит строку шкалы перевода.
type ScoreScaleEntry struct {
	PrimaryScore int
	TestScore    int
	Grade        *int
	MinThreshold *int
}

// ScoreScaleInput содержит шкалу перевода учебного года.
type ScoreScaleInput struct {
	ExamYearID uuid.UUID
	Entries    []ScoreScaleEntry
}

// ImportItem — элемент импорта задания.
type ImportItem struct {
	ExamYearID          uuid.UUID
	KimNumberID         uuid.UUID
	TopicID             *uuid.UUID
	KesElementID        *uuid.UUID
	Difficulty          Difficulty
	StatementMD         string
	StatementRaw        string
	AnswerSpec          json.RawMessage
	AnswerDisplay       string
	ReferenceSolutionMD string
	Source              string
	SourceRef           string
	CreatedBy           *uuid.UUID
	Options             []TaskOptionInput
}

// ImportCreated описывает созданное задание.
type ImportCreated struct {
	Index  int
	TaskID uuid.UUID
}

// ImportSkipped описывает пропущенный дубликат.
type ImportSkipped struct {
	Index  int
	TaskID uuid.UUID
	Reason string
}

// ImportRejected описывает отклонённый элемент.
type ImportRejected struct {
	Index  int
	Reason string
}

// ImportReport — отчёт импорта.
type ImportReport struct {
	Created  []ImportCreated
	Skipped  []ImportSkipped
	Rejected []ImportRejected
}

// ExamFilter — фильтр списка треков.
type ExamFilter struct {
	Cursor uuid.UUID
	Limit  int
	Status *Status
	Query  string
}

// ExamYearFilter — фильтр списка учебных годов.
type ExamYearFilter struct {
	Cursor uuid.UUID
	Limit  int
	ExamID *uuid.UUID
	Status *Status
}

// KimNumberFilter — фильтр списка номеров КИМ.
type KimNumberFilter struct {
	Cursor     uuid.UUID
	Limit      int
	ExamYearID *uuid.UUID
}

// TopicFilter — фильтр списка тем.
type TopicFilter struct {
	Cursor   uuid.UUID
	Limit    int
	ExamID   *uuid.UUID
	ParentID *uuid.UUID
	Code     string
}

// TaskFilter — фильтр списка заданий.
type TaskFilter struct {
	Cursor               uuid.UUID
	Limit                int
	Page                 int
	PageSize             int
	TaskID               *uuid.UUID
	ExamID               *uuid.UUID
	ExamYearID           *uuid.UUID
	KimNumberID          *uuid.UUID
	TopicID              *uuid.UUID
	TopicIDs             []uuid.UUID
	Status               *Status
	Query                string
	Kinds                []string
	ExcludePublishedMock bool
	Incomplete           bool
}

// VariantFilter — фильтр списка вариантов.
type VariantFilter struct {
	Cursor     uuid.UUID
	Limit      int
	ExamYearID *uuid.UUID
	Status     *Status
	Kind       *VariantKind
}

// RubricFilter — фильтр списка рубрик.
type RubricFilter struct {
	Cursor      uuid.UUID
	Limit       int
	KimNumberID *uuid.UUID
	ExamYearID  *uuid.UUID
	Status      *Status
}

// Ошибки модуля content.
var (
	ErrNotFound     = errors.New("объект контента не найден")
	ErrConflict     = errors.New("конфликт данных")
	ErrUnavailable  = errors.New("трек недоступен")
	ErrInsufficient = errors.New("недостаточно заданий для генерации варианта")
)

// Виды связанных объектов, которые могут мешать удалению.
const (
	RelatedTasks           = "tasks"
	RelatedTaskOptions     = "task_options"
	RelatedTaskVersions    = "task_versions"
	RelatedTaskAttachments = "task_attachments"
	RelatedImportJobs      = "import_jobs"
	RelatedImportItems     = "import_items"
	RelatedTopics          = "topics"
	RelatedTheory          = "theory"
	RelatedVariants        = "variants"
	RelatedSessions        = "sessions"
	RelatedSessionItems    = "session_items"
	RelatedPlans           = "study_plans"
	RelatedPlanItems       = "plan_items"
	RelatedTopicMastery    = "topic_mastery"
	RelatedKimMastery      = "kim_mastery"
	RelatedStudyGoals      = "study_goals"
	RelatedForecasts       = "forecasts"
	RelatedBillingPlans    = "billing_plans"
	RelatedSubscriptions   = "subscriptions"
)

// DeleteTarget — тип объекта, для которого ищутся связанные данные.
type DeleteTarget string

// Поддерживаемые типы удаляемых объектов.
const (
	DeleteTargetExam      DeleteTarget = "exam"
	DeleteTargetExamYear  DeleteTarget = "exam_year"
	DeleteTargetKimNumber DeleteTarget = "kim_number"
	DeleteTargetTopic     DeleteTarget = "topic"
	DeleteTargetTask      DeleteTarget = "task"
	DeleteTargetVariant   DeleteTarget = "variant"
)

// Usage — счётчики использования сущности контента в других модулях.
// Реализации UsageChecker заполняют только относящиеся к сущности поля.
type Usage struct {
	Sessions            int
	SessionItems        int
	Plans               int
	PlanItems           int
	TopicMastery        int
	KimMastery          int
	StudyGoals          int
	Forecasts           int
	BillingPlans        int
	ActiveSubscriptions int
}

// ImageReference описывает место, где ещё используется изображение.
type ImageReference struct {
	Kind  string
	Field string
	Count int
}

// Поля материалов контента, в которых может встречаться адрес рисунка.
const (
	DrawingFieldTheoryContent     = "content_md"
	DrawingFieldStatement         = "statement_md"
	DrawingFieldReferenceSolution = "reference_solution_md"
	DrawingFieldOptionContent     = "option_content_md"
)

// DrawingUsage описывает одно место использования рисунка в материале
// контента: версию теории или задание (включая старые версии задания).
// Fields содержит дедуплицированные поля материала, где встречается рисунок.
type DrawingUsage struct {
	Kind    string
	ID      uuid.UUID
	Title   string
	Version int
	Status  Status
	Fields  []string
}

// ImageUsageChecker сообщает, сколько снимков сессий ссылаются на изображение.
// Интерфейс объявлен потребителем (content); реализуется learning.
type ImageUsageChecker interface {
	ImageUsage(ctx context.Context, key string) (int, error)
}

// DrawingUsageChecker сообщает, сколько снимков сессий ссылаются на рисунок.
// Интерфейс объявлен потребителем (content); реализуется learning.
type DrawingUsageChecker interface {
	DrawingUsage(ctx context.Context, url string) (int, error)
}

// UsageChecker сообщает, используется ли сущность контента в других модулях.
// Интерфейс объявлен потребителем (content); реализуется learning и profile.
type UsageChecker interface {
	TaskUsage(ctx context.Context, taskID uuid.UUID) (Usage, error)
	VariantUsage(ctx context.Context, variantID uuid.UUID) (Usage, error)
	TopicUsage(ctx context.Context, topicID uuid.UUID) (Usage, error)
	KimNumberUsage(ctx context.Context, kimNumberID uuid.UUID) (Usage, error)
	ExamYearUsage(ctx context.Context, examYearID uuid.UUID) (Usage, error)
	ExamUsage(ctx context.Context, examID uuid.UUID) (Usage, error)
}

// GoalUsageChecker сообщает об использовании трека в учебных целях.
// Реализуется модулем profile.
type GoalUsageChecker interface {
	ExamUsage(ctx context.Context, examID uuid.UUID) (Usage, error)
}

// ForecastUsageChecker сообщает о прогнозах балла по треку.
// Интерфейс объявлен потребителем (content); реализуется progress.
type ForecastUsageChecker interface {
	ExamForecastUsage(ctx context.Context, examID uuid.UUID) (int, error)
}

// BillingUsage описывает тарифы и действующие подписки трека.
type BillingUsage struct {
	Plans               int
	ActiveSubscriptions int
}

// BillingUsageChecker сообщает об использовании трека в биллинге.
// Интерфейс объявлен потребителем (content); реализуется billing.
type BillingUsageChecker interface {
	ExamBillingUsage(ctx context.Context, examID uuid.UUID) (BillingUsage, error)
}

// RelatedObject описывает связанные данные, мешающие удалению.
type RelatedObject struct {
	Kind   string
	Filter string
	ID     uuid.UUID
	Count  int
}

// DeleteConflictError сообщает, что удаление невозможно из-за связанных данных.
type DeleteConflictError struct {
	Message string
	Related []RelatedObject
}

// Error возвращает текст ошибки.
func (e *DeleteConflictError) Error() string {
	return e.Message
}

// Is сохраняет совместимость с errors.Is(err, ErrConflict).
func (e *DeleteConflictError) Is(target error) bool {
	return target == ErrConflict
}

// CodeConflictError сообщает, что код занят другой темой трека.
//
// Это конфликт данных, но поле указывает на конкретный элемент набора, чтобы
// интерфейс подсветил его, а не всю форму.
type CodeConflictError struct {
	Field   string
	Message string
}

// Error возвращает текст ошибки.
func (e *CodeConflictError) Error() string {
	return e.Message
}

// Is сохраняет совместимость с errors.Is(err, ErrConflict).
func (e *CodeConflictError) Is(target error) bool {
	return target == ErrConflict
}

// ValidationError описывает ошибку проверки поля.
type ValidationError struct {
	Field   string
	Message string
}

// Error возвращает текст ошибки.
func (e *ValidationError) Error() string {
	if e.Field == "" {
		return e.Message
	}

	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

func invalid(field, message string) error {
	return &ValidationError{Field: field, Message: message}
}

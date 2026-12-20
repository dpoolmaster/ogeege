package content

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// FopNodeType — тип узла дерева главы ФОП.
type FopNodeType string

// Допустимые типы узлов ФОП.
const (
	FopNodeChapter   FopNodeType = "chapter"
	FopNodeSection   FopNodeType = "section"
	FopNodeParagraph FopNodeType = "paragraph"
	FopNodeTable     FopNodeType = "table"
)

// Valid сообщает, известен ли тип узла ФОП.
func (t FopNodeType) Valid() bool {
	switch t {
	case FopNodeChapter, FopNodeSection, FopNodeParagraph, FopNodeTable:
		return true
	default:
		return false
	}
}

// FopParagraphKind — вид абзаца ФОП.
type FopParagraphKind string

// Допустимые виды абзаца ФОП.
const (
	FopParagraphBody          FopParagraphKind = "body"
	FopParagraphAmendmentNote FopParagraphKind = "amendment_note"
)

// Valid сообщает, известен ли вид абзаца.
func (k FopParagraphKind) Valid() bool {
	return k == FopParagraphBody || k == FopParagraphAmendmentNote
}

// FopRowType — тип строки таблицы ФОП.
type FopRowType string

// Допустимые типы строк таблицы.
const (
	FopRowGroup FopRowType = "group"
	FopRowItem  FopRowType = "item"
)

// Valid сообщает, известен ли тип строки таблицы.
func (t FopRowType) Valid() bool {
	return t == FopRowGroup || t == FopRowItem
}

// FopColumn — упорядоченный заголовок колонки таблицы ФОП.
type FopColumn struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// FopDocument — редакция документа ФОП.
type FopDocument struct {
	ID           uuid.UUID
	OrderNumber  string
	OrderDate    time.Time
	RevisionDate time.Time
	SourceFile   string
	SourceTitle  string
	TotalPages   int
	GeneratedAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// FopNode — узел дерева главы ФОП.
type FopNode struct {
	ID             uuid.UUID
	DocumentID     uuid.UUID
	ParentID       *uuid.UUID
	NodeType       FopNodeType
	SourceID       string
	Code           string
	CodeOccurrence *int
	OrderIndex     int
	Heading        string
	Title          string
	Text           string
	Kind           FopParagraphKind
	Caption        string
	Columns        []FopColumn
	PageStart      int
	PageEnd        int
	SourceHash     []byte
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// FopTableRow — нормализованная строка таблицы ФОП.
type FopTableRow struct {
	ID          uuid.UUID
	TableNodeID uuid.UUID
	ParentRowID *uuid.UUID
	SourceID    string
	RowType     FopRowType
	Code        string
	Text        string
	Extra       json.RawMessage
	OrderIndex  int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// FopChapter — корневой узел главы в документе.
type FopChapter struct {
	NodeID     uuid.UUID
	DocumentID uuid.UUID
	Code       string
	Title      string
	Heading    string
	SourceID   string
	PageStart  int
	PageEnd    int
	SourceHash []byte
	UpdatedAt  time.Time
}

// FopChapterTree — сохранённая глава с деревом узлов и строками таблиц.
type FopChapterTree struct {
	Document *FopDocument
	Chapter  *FopChapter
	Nodes    []FopNode
	Rows     []FopTableRow
}

// FopDocumentMeta — метаданные документа из JSON-файла главы.
type FopDocumentMeta struct {
	OrderNumber  string
	OrderDate    time.Time
	RevisionDate time.Time
	SourceFile   string
	SourceTitle  string
	TotalPages   int
	GeneratedAt  *time.Time
	ChapterCode  string
	ChapterTitle string
}

// FopParsedNode — нормализованный узел главы из JSON-файла.
type FopParsedNode struct {
	SourceID       string
	ParentSourceID string
	NodeType       FopNodeType
	Code           string
	CodeOccurrence *int
	OrderIndex     int
	Heading        string
	Title          string
	Text           string
	Kind           FopParagraphKind
	Caption        string
	Columns        []FopColumn
	PageStart      int
	PageEnd        int
}

// FopParsedRow — нормализованная строка таблицы из JSON-файла.
type FopParsedRow struct {
	SourceID          string
	TableSourceID     string
	ParentRowSourceID string
	RowType           FopRowType
	Code              string
	Text              string
	Extra             json.RawMessage
	OrderIndex        int
}

// FopParsedChapter — проверенная глава, готовая к предпросмотру и импорту.
type FopParsedChapter struct {
	Meta  FopDocumentMeta
	Nodes []FopParsedNode
	Rows  []FopParsedRow
	Hash  []byte
}

// FopDiffItem описывает добавленный, удалённый или изменённый узел либо строку.
type FopDiffItem struct {
	SourceID string   `json:"source_id"`
	Kind     string   `json:"kind"`
	Code     string   `json:"code"`
	Title    string   `json:"title"`
	Changes  []string `json:"changes,omitempty"`
}

// FopDiff — различия между сохранённой главой и новым файлом.
type FopDiff struct {
	AddedNodes   []FopDiffItem `json:"added_nodes"`
	RemovedNodes []FopDiffItem `json:"removed_nodes"`
	ChangedNodes []FopDiffItem `json:"changed_nodes"`
	AddedRows    []FopDiffItem `json:"added_rows"`
	RemovedRows  []FopDiffItem `json:"removed_rows"`
	ChangedRows  []FopDiffItem `json:"changed_rows"`
}

// Empty сообщает, что различий нет.
func (d FopDiff) Empty() bool {
	return len(d.AddedNodes) == 0 && len(d.RemovedNodes) == 0 && len(d.ChangedNodes) == 0 &&
		len(d.AddedRows) == 0 && len(d.RemovedRows) == 0 && len(d.ChangedRows) == 0
}

// FopImportPreview — предпросмотр импорта главы без записи в базу.
type FopImportPreview struct {
	SourceHash           []byte
	Meta                 FopDocumentMeta
	NodeCount            int
	RowCount             int
	DocumentID           *uuid.UUID
	DocumentExists       bool
	ChapterExists        bool
	Unchanged            bool
	RequiresConfirmation bool
	Diff                 FopDiff
}

// FopImportResult — результат применения импорта главы.
type FopImportResult struct {
	DocumentID      uuid.UUID
	ChapterNodeID   uuid.UUID
	ChapterCode     string
	SourceHash      []byte
	CreatedDocument bool
	CreatedChapter  bool
	Replaced        bool
	Unchanged       bool
	Nodes           int
	Rows            int
}

// FopNodePatch — набор изменяемых полей узла ФОП по именам JSON-полей.
type FopNodePatch struct {
	Fields map[string]json.RawMessage
}

// FopTableRowPatch — набор изменяемых полей строки таблицы ФОП.
type FopTableRowPatch struct {
	Fields map[string]json.RawMessage
}

package content

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrKesConfig возвращается, когда для трека не настроен источник кодификатора.
	ErrKesConfig = errors.New("кодификатор не настроен")
	// ErrKesSource возвращается при ошибке загрузки или разбора источника кодификатора.
	ErrKesSource = errors.New("источник кодификатора недоступен")
	// ErrKesSnapshotMissing возвращается, когда для учебного года нет сохранённого снимка.
	ErrKesSnapshotMissing = errors.New("снимок КЭС для выбранного года не импортирован")
)

// KesNode — узел дерева кодификатора КЭС из источника.
type KesNode struct {
	Code            string
	Title           string
	Level           string
	StudyClass      string
	InPreviousYears *bool
	Included        bool
	Children        []KesNode
}

// KesSnapshot — нормализованное дерево кодификатора, полученное из источника.
type KesSnapshot struct {
	Source    string
	SourceURL string
	FetchedAt time.Time
	Nodes     []KesNode
}

// KesFlatNode — элемент дерева кодификатора с кодом родителя.
type KesFlatNode struct {
	Code            string
	ParentCode      string
	Title           string
	Level           string
	StudyClass      string
	InPreviousYears *bool
	Included        bool
	OrderIndex      int
}

// Flatten возвращает элементы дерева в порядке обхода «родитель раньше ребёнка».
func (s KesSnapshot) Flatten() []KesFlatNode {
	var result []KesFlatNode
	var visit func(nodes []KesNode, parentCode string)
	visit = func(nodes []KesNode, parentCode string) {
		for _, node := range nodes {
			result = append(result, KesFlatNode{
				Code:            node.Code,
				ParentCode:      parentCode,
				Title:           node.Title,
				Level:           node.Level,
				StudyClass:      node.StudyClass,
				InPreviousYears: node.InPreviousYears,
				Included:        node.Included,
				OrderIndex:      len(result),
			})
			visit(node.Children, node.Code)
		}
	}
	visit(s.Nodes, "")

	return result
}

// Hash считает хеш нормализованного дерева для защиты предпросмотра.
func (s KesSnapshot) Hash() []byte {
	var builder strings.Builder
	for _, node := range s.Flatten() {
		inPreviousYears := "-"
		if node.InPreviousYears != nil {
			inPreviousYears = fmt.Sprintf("%t", *node.InPreviousYears)
		}
		fmt.Fprintf(&builder, "%s\t%s\t%s\t%s\t%s\t%s\t%t\n",
			node.ParentCode, node.Code, node.Title, node.Level, node.StudyClass, inPreviousYears, node.Included,
		)
	}
	sum := sha256.Sum256([]byte(builder.String()))

	return sum[:]
}

// KesCodifier — шапка снимка кодификатора учебного года.
type KesCodifier struct {
	ID         uuid.UUID
	ExamYearID uuid.UUID
	Source     string
	SourceURL  string
	SourceHash []byte
	FetchedAt  time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// KesElement — элемент дерева кодификатора учебного года.
type KesElement struct {
	ID              uuid.UUID
	CodifierID      uuid.UUID
	ParentID        *uuid.UUID
	Code            string
	Title           string
	OrderIndex      int
	Level           string
	StudyClass      string
	InPreviousYears *bool
	Included        bool
	RemovedAt       *time.Time
	TopicID         *uuid.UUID
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// KesDiffItem описывает добавленный, удалённый или переименованный элемент.
type KesDiffItem struct {
	Code          string
	Title         string
	PreviousTitle string
}

// KesDiff — различия между сохранённым снимком и деревом источника.
type KesDiff struct {
	Added   []KesDiffItem
	Removed []KesDiffItem
	Renamed []KesDiffItem
}

// Empty сообщает, что различий нет.
func (d KesDiff) Empty() bool {
	return len(d.Added) == 0 && len(d.Removed) == 0 && len(d.Renamed) == 0
}

// KesBindingSuggestion — предложенная привязка элемента к теме по совпадению кода.
type KesBindingSuggestion struct {
	ElementCode  string
	ElementTitle string
	TopicID      uuid.UUID
	TopicCode    string
	TopicTitle   string
}

// KesImportPreview — предпросмотр импорта снимка без записи в базу.
type KesImportPreview struct {
	Source       string
	SourceURL    string
	SourceHash   []byte
	FetchedAt    time.Time
	ElementCount int
	Diff         KesDiff
	Suggestions  []KesBindingSuggestion
}

// KesImportResult — результат применения снимка.
type KesImportResult struct {
	SourceHash []byte
	Added      int
	Updated    int
	Removed    int
}

// KesSnapshotView — сохранённый снимок года с элементами и названиями тем.
type KesSnapshotView struct {
	Codifier                *KesCodifier
	Elements                []KesElement
	TopicNames              map[uuid.UUID]string
	ImportAvailable         bool
	ImportUnavailableReason string
}

// DiffKes сравнивает сохранённые элементы снимка с деревом источника.
func DiffKes(existing []KesElement, snapshot KesSnapshot) KesDiff {
	current := make(map[string]KesElement, len(existing))
	for _, element := range existing {
		if element.RemovedAt != nil {
			continue
		}
		current[element.Code] = element
	}

	var diff KesDiff
	seen := make(map[string]struct{})
	for _, node := range snapshot.Flatten() {
		seen[node.Code] = struct{}{}
		old, ok := current[node.Code]
		if !ok {
			diff.Added = append(diff.Added, KesDiffItem{Code: node.Code, Title: node.Title})
			continue
		}
		if old.Title != node.Title {
			diff.Renamed = append(diff.Renamed, KesDiffItem{Code: node.Code, Title: node.Title, PreviousTitle: old.Title})
		}
	}
	for _, element := range existing {
		if element.RemovedAt != nil {
			continue
		}
		if _, ok := seen[element.Code]; ok {
			continue
		}
		diff.Removed = append(diff.Removed, KesDiffItem{Code: element.Code, Title: element.Title})
	}

	return diff
}

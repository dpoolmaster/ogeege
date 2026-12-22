package content

import (
	"github.com/google/uuid"
)

// KimContentElement — связь номера КИМ учебного года с кодом элемента
// содержания ФОП, зафиксированная в конкретной редакции ФОП.
type KimContentElement struct {
	ID            uuid.UUID
	ExamYearID    uuid.UUID
	KimNumber     int
	FopDocumentID uuid.UUID
	ContentCode   string
}

// KimFopLinkPair — пара «номер КИМ — код элемента содержания ФОП».
// Index — позиция записи в исходном JSON-файле (с нуля).
type KimFopLinkPair struct {
	Index       int
	TaskNumber  int
	ContentCode string
}

// KimFopImportError описывает ошибку проверки снимка связей.
type KimFopImportError struct {
	Index   *int   `json:"index,omitempty"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

// KimFopParsedFile — результат строгого разбора JSON-файла снимка связей.
type KimFopParsedFile struct {
	Pairs  []KimFopLinkPair
	Hash   []byte
	Errors []KimFopImportError
}

// KimFopCodeOccurrence — сколько узлов с данным кодом есть в редакции ФОП.
type KimFopCodeOccurrence struct {
	Document FopDocument
	Code     string
	Count    int
}

// KimFopLinkRef — связанные учебный год и номер КИМ для кода ФОП.
type KimFopLinkRef struct {
	ContentCode string
	ExamYearID  uuid.UUID
	Year        int
	KimNumber   int
}

// KimFopLinksView — текущий снимок связей учебного года.
type KimFopLinksView struct {
	ExamYear    *ExamYear
	Links       []KimContentElement
	FopDocument *FopDocument
}

// KimFopLinksPreview — предпросмотр импорта снимка связей без записи в базу.
type KimFopLinksPreview struct {
	ExamYearID  uuid.UUID
	SourceHash  []byte
	FopDocument *FopDocument
	LinkCount   int
	Pairs       []KimFopLinkPair
	Added       []KimFopLinkPair
	Removed     []KimFopLinkPair
	Unchanged   bool
	Errors      []KimFopImportError
}

// KimFopLinksApplyResult — результат применения снимка связей.
type KimFopLinksApplyResult struct {
	ExamYearID  uuid.UUID
	SourceHash  []byte
	FopDocument *FopDocument
	LinkCount   int
	Added       []KimFopLinkPair
	Removed     []KimFopLinkPair
	Unchanged   bool
}

// FopLinkConflictError сообщает, что изменение или перезапись кода ФОП
// невозможно из-за связей с номерами КИМ.
type FopLinkConflictError struct {
	Field   string
	Message string
	Refs    []KimFopLinkRef
}

// Error возвращает текст ошибки.
func (e *FopLinkConflictError) Error() string {
	return e.Message
}

// Is сохраняет совместимость с errors.Is(err, ErrConflict).
func (e *FopLinkConflictError) Is(target error) bool {
	return target == ErrConflict
}

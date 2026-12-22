package content

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type kimFopTestRepo struct {
	Repository
	year         *ExamYear
	kimNumbers   []KimNumber
	existing     []KimContentElement
	occurrences  []KimFopCodeOccurrence
	documents    map[uuid.UUID]*FopDocument
	lockCalls    int
	replaceCalls int
	replaced     []KimContentElement
}

func (r *kimFopTestRepo) GetExamYear(_ context.Context, _ db.Querier, id uuid.UUID) (*ExamYear, error) {
	if r.year == nil || r.year.ID != id {
		return nil, ErrNotFound
	}
	copy := *r.year
	return &copy, nil
}

func (r *kimFopTestRepo) GetFopDocument(_ context.Context, _ db.Querier, id uuid.UUID) (*FopDocument, error) {
	document, ok := r.documents[id]
	if !ok {
		return nil, ErrNotFound
	}
	copy := *document
	return &copy, nil
}

func (r *kimFopTestRepo) ListKimContentElements(_ context.Context, _ db.Querier, examYearID uuid.UUID) ([]KimContentElement, error) {
	var result []KimContentElement
	for _, element := range r.existing {
		if element.ExamYearID == examYearID {
			result = append(result, element)
		}
	}
	return result, nil
}

func (r *kimFopTestRepo) ReplaceKimContentElements(_ context.Context, _ db.Querier, examYearID uuid.UUID, elements []KimContentElement) error {
	r.replaceCalls++
	var kept []KimContentElement
	for _, element := range r.existing {
		if element.ExamYearID != examYearID {
			kept = append(kept, element)
		}
	}
	r.existing = append(kept, elements...)
	r.replaced = append([]KimContentElement(nil), elements...)
	return nil
}

func (r *kimFopTestRepo) LockExamYear(_ context.Context, _ db.Querier, id uuid.UUID) error {
	r.lockCalls++
	if r.year == nil || r.year.ID != id {
		return ErrNotFound
	}
	return nil
}

func (r *kimFopTestRepo) ListKimNumbers(_ context.Context, _ db.Querier, filter KimNumberFilter) ([]KimNumber, error) {
	var result []KimNumber
	for _, number := range r.kimNumbers {
		if filter.ExamYearID != nil && number.ExamYearID != *filter.ExamYearID {
			continue
		}
		result = append(result, number)
	}
	return result, nil
}

func (r *kimFopTestRepo) ListFopCodeOccurrences(_ context.Context, _ db.Querier, codes []string) ([]KimFopCodeOccurrence, error) {
	wanted := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		wanted[code] = struct{}{}
	}
	var result []KimFopCodeOccurrence
	for _, occurrence := range r.occurrences {
		if _, ok := wanted[occurrence.Code]; ok {
			result = append(result, occurrence)
		}
	}
	return result, nil
}

func newKimFopFixture() (*kimFopTestRepo, uuid.UUID, *FopDocument) {
	examYearID := uuid.Must(uuid.NewV7())
	document := &FopDocument{
		ID: uuid.Must(uuid.NewV7()), OrderNumber: "370",
		OrderDate:    time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		RevisionDate: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC),
		SourceFile:   "fop.pdf", SourceTitle: "Приказ", TotalPages: 100,
		CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
	}
	repo := &kimFopTestRepo{
		year: &ExamYear{ID: examYearID, Year: 2027},
		kimNumbers: []KimNumber{
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: examYearID, Number: 1},
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: examYearID, Number: 2},
		},
		documents: map[uuid.UUID]*FopDocument{document.ID: document},
		occurrences: []KimFopCodeOccurrence{
			{Document: *document, Code: "146.4.2.1", Count: 1},
			{Document: *document, Code: "146.5.2.1", Count: 1},
		},
	}
	return repo, examYearID, document
}

func newKimFopService(repo *kimFopTestRepo) *Service {
	return NewService(repo, nil, fakeTx{}, clock.New(), nil, discardLogger())
}

func TestSelectFopDocumentForCodes(t *testing.T) {
	oldID := uuid.Must(uuid.NewV7())
	newID := uuid.Must(uuid.NewV7())
	oldDoc := FopDocument{
		ID: oldID, OrderNumber: "old",
		RevisionDate: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC),
		OrderDate:    time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		CreatedAt:    time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
	}
	newDoc := FopDocument{
		ID: newID, OrderNumber: "new",
		RevisionDate: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
		OrderDate:    time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		CreatedAt:    time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
	}

	tests := []struct {
		name           string
		codes          []string
		occurrences    []KimFopCodeOccurrence
		wantDoc        uuid.UUID
		wantMissing    []string
		wantAmbiguous  []string
		wantUnconverge []string
	}{
		{
			name:  "несколько редакций — выбирается самая свежая",
			codes: []string{"A", "B"},
			occurrences: []KimFopCodeOccurrence{
				{Document: oldDoc, Code: "A", Count: 1},
				{Document: oldDoc, Code: "B", Count: 1},
				{Document: newDoc, Code: "A", Count: 1},
				{Document: newDoc, Code: "B", Count: 1},
			},
			wantDoc: newID,
		},
		{
			name:  "новый документ с той же главой",
			codes: []string{"A"},
			occurrences: []KimFopCodeOccurrence{
				{Document: oldDoc, Code: "A", Count: 1},
				{Document: newDoc, Code: "A", Count: 1},
			},
			wantDoc: newID,
		},
		{
			name:  "свежая редакция с дублем кода уступает старой",
			codes: []string{"A", "B"},
			occurrences: []KimFopCodeOccurrence{
				{Document: oldDoc, Code: "A", Count: 1},
				{Document: oldDoc, Code: "B", Count: 1},
				{Document: newDoc, Code: "A", Count: 1},
				{Document: newDoc, Code: "B", Count: 2},
			},
			wantDoc: oldID,
		},
		{
			name:  "отсутствие кода",
			codes: []string{"A", "B"},
			occurrences: []KimFopCodeOccurrence{
				{Document: newDoc, Code: "A", Count: 1},
			},
			wantMissing: []string{"B"},
		},
		{
			name:  "дублирующийся код",
			codes: []string{"A", "B"},
			occurrences: []KimFopCodeOccurrence{
				{Document: newDoc, Code: "A", Count: 2},
				{Document: newDoc, Code: "B", Count: 1},
			},
			wantAmbiguous: []string{"A"},
		},
		{
			name:  "коды из разных редакций",
			codes: []string{"A", "B"},
			occurrences: []KimFopCodeOccurrence{
				{Document: oldDoc, Code: "A", Count: 1},
				{Document: newDoc, Code: "B", Count: 1},
			},
			wantUnconverge: []string{"A", "B"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			selection := selectFopDocumentForCodes(tt.codes, tt.occurrences)
			if tt.wantDoc != uuid.Nil {
				if selection.Document == nil || selection.Document.ID != tt.wantDoc {
					t.Fatalf("документ = %+v, ожидался %s", selection.Document, tt.wantDoc)
				}
				return
			}
			if selection.Document != nil {
				t.Fatalf("неожиданно выбран документ %s", selection.Document.ID)
			}
			if !equalStrings(selection.MissingCodes, tt.wantMissing) {
				t.Fatalf("отсутствующие = %v, ожидались %v", selection.MissingCodes, tt.wantMissing)
			}
			if !equalStrings(selection.AmbiguousCodes, tt.wantAmbiguous) {
				t.Fatalf("неоднозначные = %v, ожидались %v", selection.AmbiguousCodes, tt.wantAmbiguous)
			}
			if !equalStrings(selection.UnconvergedCodes, tt.wantUnconverge) {
				t.Fatalf("несходящиеся = %v, ожидались %v", selection.UnconvergedCodes, tt.wantUnconverge)
			}
		})
	}
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func TestPreviewKimFopLinksImport(t *testing.T) {
	data := []byte(`[
		{"task_number": 1, "content_code": "146.4.2.1"},
		{"task_number": 2, "content_code": "146.5.2.1"}
	]`)

	t.Run("корректный файл и различия", func(t *testing.T) {
		repo, examYearID, document := newKimFopFixture()
		repo.existing = []KimContentElement{{
			ID: uuid.Must(uuid.NewV7()), ExamYearID: examYearID, KimNumber: 1,
			FopDocumentID: document.ID, ContentCode: "146.4.2.1",
		}}
		service := newKimFopService(repo)

		preview, err := service.PreviewKimFopLinksImport(context.Background(), examYearID, "oge-2027-kim-content-codes.json", data)
		if err != nil {
			t.Fatalf("предпросмотр: %v", err)
		}
		if len(preview.Errors) != 0 {
			t.Fatalf("ошибки = %+v", preview.Errors)
		}
		if preview.FopDocument == nil || preview.FopDocument.ID != document.ID {
			t.Fatalf("редакция ФОП = %+v", preview.FopDocument)
		}
		if preview.LinkCount != 2 || len(preview.Added) != 1 || preview.Added[0].ContentCode != "146.5.2.1" {
			t.Fatalf("добавленные = %+v", preview.Added)
		}
		if len(preview.Removed) != 0 || preview.Unchanged {
			t.Fatalf("удалённые = %+v, unchanged = %v", preview.Removed, preview.Unchanged)
		}
		if len(repo.replaced) != 0 || repo.replaceCalls != 0 {
			t.Fatal("предпросмотр изменил связи")
		}
	})

	t.Run("идентичный снимок не показывает различий", func(t *testing.T) {
		repo, examYearID, document := newKimFopFixture()
		repo.existing = []KimContentElement{
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: examYearID, KimNumber: 1, FopDocumentID: document.ID, ContentCode: "146.4.2.1"},
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: examYearID, KimNumber: 2, FopDocumentID: document.ID, ContentCode: "146.5.2.1"},
		}
		service := newKimFopService(repo)

		preview, err := service.PreviewKimFopLinksImport(context.Background(), examYearID, "oge-2027-kim-content-codes.json", data)
		if err != nil {
			t.Fatalf("предпросмотр: %v", err)
		}
		if !preview.Unchanged || len(preview.Added) != 0 || len(preview.Removed) != 0 {
			t.Fatalf("предпросмотр = %+v", preview)
		}
	})

	t.Run("ошибки года, номера КИМ и кода ФОП", func(t *testing.T) {
		repo, examYearID, document := newKimFopFixture()
		repo.occurrences = []KimFopCodeOccurrence{{Document: *document, Code: "146.4.2.1", Count: 1}}
		service := newKimFopService(repo)

		bad := []byte(`[{"task_number": 99, "content_code": "146.4.2.1"}, {"task_number": 1, "content_code": "unknown"}]`)
		preview, err := service.PreviewKimFopLinksImport(context.Background(), examYearID, "oge-2028-codes.json", bad)
		if err != nil {
			t.Fatalf("предпросмотр: %v", err)
		}
		if preview.FopDocument != nil {
			t.Fatalf("редакция ФОП не должна выбираться: %+v", preview.FopDocument)
		}
		if len(preview.Errors) < 3 {
			t.Fatalf("ожидалось несколько ошибок: %+v", preview.Errors)
		}
		var text strings.Builder
		for _, issue := range preview.Errors {
			text.WriteString(issue.Message)
			text.WriteByte('\n')
		}
		for _, fragment := range []string{"не совпадает с выбранным учебным годом", "номер КИМ 99 отсутствует", `код "unknown" не найден`} {
			if !strings.Contains(text.String(), fragment) {
				t.Fatalf("в ошибках нет %q: %s", fragment, text.String())
			}
		}
	})

	t.Run("дублирующийся код ФОП", func(t *testing.T) {
		repo, examYearID, document := newKimFopFixture()
		repo.occurrences = []KimFopCodeOccurrence{
			{Document: *document, Code: "146.4.2.1", Count: 1},
			{Document: *document, Code: "146.5.2.1", Count: 2},
		}
		service := newKimFopService(repo)
		preview, err := service.PreviewKimFopLinksImport(context.Background(), examYearID, "oge-2027-codes.json", data)
		if err != nil {
			t.Fatalf("предпросмотр: %v", err)
		}
		if preview.FopDocument != nil || len(preview.Errors) != 1 || !strings.Contains(preview.Errors[0].Message, "неоднозначен") {
			t.Fatalf("предпросмотр = %+v", preview)
		}
	})
}

func TestApplyKimFopLinksImport(t *testing.T) {
	data := []byte(`[
		{"task_number": 1, "content_code": "146.4.2.1"},
		{"task_number": 2, "content_code": "146.5.2.1"}
	]`)
	hash := hashBytes(data)

	t.Run("замена снимка учебного года", func(t *testing.T) {
		repo, examYearID, document := newKimFopFixture()
		repo.existing = []KimContentElement{{
			ID: uuid.Must(uuid.NewV7()), ExamYearID: examYearID, KimNumber: 2,
			FopDocumentID: document.ID, ContentCode: "old.code",
		}}
		service := newKimFopService(repo)

		result, err := service.ApplyKimFopLinksImport(context.Background(), examYearID, "oge-2027-codes.json", data, hash, document.ID)
		if err != nil {
			t.Fatalf("применить: %v", err)
		}
		if repo.lockCalls != 1 || repo.replaceCalls != 1 {
			t.Fatalf("вызовы блокировки/замены = %d/%d", repo.lockCalls, repo.replaceCalls)
		}
		if result.Unchanged || result.LinkCount != 2 || len(result.Added) != 2 || len(result.Removed) != 1 {
			t.Fatalf("результат = %+v", result)
		}
		if len(repo.replaced) != 2 {
			t.Fatalf("сохранённые связи = %+v", repo.replaced)
		}
		for _, element := range repo.replaced {
			if element.ExamYearID != examYearID || element.FopDocumentID != document.ID || element.ID == uuid.Nil {
				t.Fatalf("некорректная связь = %+v", element)
			}
		}
	})

	t.Run("идентичный снимок не изменяет данные", func(t *testing.T) {
		repo, examYearID, document := newKimFopFixture()
		repo.existing = []KimContentElement{
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: examYearID, KimNumber: 1, FopDocumentID: document.ID, ContentCode: "146.4.2.1"},
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: examYearID, KimNumber: 2, FopDocumentID: document.ID, ContentCode: "146.5.2.1"},
		}
		before := append([]KimContentElement(nil), repo.existing...)
		service := newKimFopService(repo)

		result, err := service.ApplyKimFopLinksImport(context.Background(), examYearID, "oge-2027-codes.json", data, hash, document.ID)
		if err != nil {
			t.Fatalf("применить: %v", err)
		}
		if !result.Unchanged || repo.replaceCalls != 0 {
			t.Fatalf("результат = %+v, замен = %d", result, repo.replaceCalls)
		}
		if len(repo.existing) != len(before) || repo.existing[0].ID != before[0].ID {
			t.Fatal("идентичный снимок изменил связи")
		}
	})

	t.Run("конфликт хеша файла", func(t *testing.T) {
		repo, examYearID, document := newKimFopFixture()
		service := newKimFopService(repo)

		_, err := service.ApplyKimFopLinksImport(context.Background(), examYearID, "oge-2027-codes.json", data, []byte("bad"), document.ID)
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("ожидался конфликт, получено %v", err)
		}
		if repo.lockCalls != 0 || repo.replaceCalls != 0 {
			t.Fatal("конфликт хеша не должен запускать запись")
		}
	})

	t.Run("конфликт изменившейся редакции ФОП", func(t *testing.T) {
		repo, examYearID, document := newKimFopFixture()
		service := newKimFopService(repo)

		_, err := service.ApplyKimFopLinksImport(context.Background(), examYearID, "oge-2027-codes.json", data, hash, uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("ожидался конфликт, получено %v", err)
		}
		if repo.replaceCalls != 0 {
			t.Fatal("конфликт редакции не должен заменять связи")
		}
		if document.ID == uuid.Nil {
			t.Fatal("документ фикстуры отсутствует")
		}
	})

	t.Run("ошибка повторной проверки", func(t *testing.T) {
		repo, examYearID, document := newKimFopFixture()
		repo.kimNumbers = repo.kimNumbers[:1]
		service := newKimFopService(repo)

		_, err := service.ApplyKimFopLinksImport(context.Background(), examYearID, "oge-2027-codes.json", data, hash, document.ID)
		var validationErr *ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "task_number" {
			t.Fatalf("ожидалась ошибка валидации номера КИМ, получено %v", err)
		}
		if repo.replaceCalls != 0 {
			t.Fatal("ошибка валидации не должна заменять связи")
		}
	})
}

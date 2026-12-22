package content

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

// ListKimFopCodes возвращает коды ФОП с расшифровкой, связанные с номерами КИМ.
func (s *Service) ListKimFopCodes(ctx context.Context, examYearID *uuid.UUID) ([]KimFopCode, error) {
	return s.repo.ListKimFopCodes(ctx, s.db, examYearID)
}

// GetKimFopLinks возвращает текущие связи учебного года и зафиксированную редакцию ФОП.
func (s *Service) GetKimFopLinks(ctx context.Context, examYearID uuid.UUID) (*KimFopLinksView, error) {
	year, err := s.repo.GetExamYear(ctx, s.db, examYearID)
	if err != nil {
		return nil, err
	}
	links, err := s.repo.ListKimContentElements(ctx, s.db, examYearID)
	if err != nil {
		return nil, err
	}
	view := &KimFopLinksView{ExamYear: year, Links: links}
	if len(links) > 0 {
		document, err := s.repo.GetFopDocument(ctx, s.db, links[0].FopDocumentID)
		if err != nil {
			return nil, err
		}
		view.FopDocument = document
	}

	return view, nil
}

// PreviewKimFopLinksImport проверяет файл снимка связей и возвращает предпросмотр
// без записи в базу. Ошибки валидации возвращаются в предпросмотре.
func (s *Service) PreviewKimFopLinksImport(ctx context.Context, examYearID uuid.UUID, filename string, data []byte) (*KimFopLinksPreview, error) {
	year, err := s.repo.GetExamYear(ctx, s.db, examYearID)
	if err != nil {
		return nil, err
	}
	existing, err := s.repo.ListKimContentElements(ctx, s.db, examYearID)
	if err != nil {
		return nil, err
	}

	return s.buildKimFopLinksPreview(ctx, s.db, year, existing, filename, data)
}

// ApplyKimFopLinksImport атомарно заменяет снимок связей учебного года после
// сверки хеша файла и выбранной в предпросмотре редакции ФОП.
func (s *Service) ApplyKimFopLinksImport(ctx context.Context, examYearID uuid.UUID, filename string, data, expectedHash []byte, expectedDocumentID uuid.UUID) (*KimFopLinksApplyResult, error) {
	if len(expectedHash) == 0 || !bytes.Equal(hashBytes(data), expectedHash) {
		return nil, fmt.Errorf("файл связей изменился: повторите предпросмотр: %w", ErrConflict)
	}
	if expectedDocumentID == uuid.Nil {
		return nil, invalid("fop_document_id", "не выбрана редакция ФОП")
	}

	var result *KimFopLinksApplyResult
	err := s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.LockExamYear(ctx, q, examYearID); err != nil {
			return err
		}
		year, err := s.repo.GetExamYear(ctx, q, examYearID)
		if err != nil {
			return err
		}
		existing, err := s.repo.ListKimContentElements(ctx, q, examYearID)
		if err != nil {
			return err
		}
		preview, err := s.buildKimFopLinksPreview(ctx, q, year, existing, filename, data)
		if err != nil {
			return err
		}
		if preview.FopDocument != nil && preview.FopDocument.ID != expectedDocumentID {
			return fmt.Errorf("выбранная редакция ФОП изменилась: повторите предпросмотр: %w", ErrConflict)
		}
		if len(preview.Errors) > 0 {
			return kimFopIssuesError(preview.Errors)
		}
		if preview.FopDocument == nil || preview.FopDocument.ID != expectedDocumentID {
			return invalid("fop_document_id", "не выбрана редакция ФОП")
		}

		result = &KimFopLinksApplyResult{
			ExamYearID:  examYearID,
			SourceHash:  preview.SourceHash,
			FopDocument: preview.FopDocument,
			LinkCount:   len(preview.Pairs),
			Added:       preview.Added,
			Removed:     preview.Removed,
			Unchanged:   preview.Unchanged,
		}
		if preview.Unchanged {
			return nil
		}

		elements := make([]KimContentElement, 0, len(preview.Pairs))
		for _, pair := range preview.Pairs {
			id, err := ids.New()
			if err != nil {
				return err
			}
			elements = append(elements, KimContentElement{
				ID:            id,
				ExamYearID:    examYearID,
				KimNumber:     pair.TaskNumber,
				FopDocumentID: preview.FopDocument.ID,
				ContentCode:   pair.ContentCode,
			})
		}
		if err := s.repo.ReplaceKimContentElements(ctx, q, examYearID, elements); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return result, nil
}

func (s *Service) buildKimFopLinksPreview(ctx context.Context, q db.Querier, year *ExamYear, existing []KimContentElement, filename string, data []byte) (*KimFopLinksPreview, error) {
	parsed := ParseKimFopLinksFile(data)
	preview := &KimFopLinksPreview{
		ExamYearID: year.ID,
		SourceHash: parsed.Hash,
		Pairs:      parsed.Pairs,
		LinkCount:  len(parsed.Pairs),
		Errors:     append([]KimFopImportError(nil), parsed.Errors...),
	}

	if _, err := ValidateExamYearFilename(filename, year.Year); err != nil {
		preview.Errors = append(preview.Errors, kimFopIssueFromError(err))
	}

	kimNumbers, err := s.listKimNumbersForYear(ctx, q, year.ID)
	if err != nil {
		return nil, err
	}
	knownNumbers := make(map[int]struct{}, len(kimNumbers))
	for _, number := range kimNumbers {
		knownNumbers[number.Number] = struct{}{}
	}
	reportedUnknown := make(map[int]struct{})
	for _, pair := range parsed.Pairs {
		if _, ok := knownNumbers[pair.TaskNumber]; ok {
			continue
		}
		if _, reported := reportedUnknown[pair.TaskNumber]; reported {
			continue
		}
		reportedUnknown[pair.TaskNumber] = struct{}{}
		index := pair.Index
		preview.Errors = append(preview.Errors, KimFopImportError{
			Index:   &index,
			Field:   "task_number",
			Message: fmt.Sprintf("номер КИМ %d отсутствует в выбранном учебном году", pair.TaskNumber),
		})
	}

	if len(parsed.Pairs) > 0 {
		codes := uniqueSortedCodes(parsed.Pairs)
		occurrences, err := s.repo.ListFopCodeOccurrences(ctx, q, codes)
		if err != nil {
			return nil, err
		}
		selection := selectFopDocumentForCodes(codes, occurrences)
		preview.FopDocument = selection.Document
		firstIndexByCode := make(map[string]int, len(codes))
		for _, pair := range parsed.Pairs {
			if _, ok := firstIndexByCode[pair.ContentCode]; !ok {
				firstIndexByCode[pair.ContentCode] = pair.Index
			}
		}
		for _, code := range selection.MissingCodes {
			index := firstIndexByCode[code]
			preview.Errors = append(preview.Errors, KimFopImportError{
				Index:   &index,
				Field:   "content_code",
				Message: fmt.Sprintf("код %q не найден ни в одной редакции ФОП", code),
			})
		}
		for _, code := range selection.AmbiguousCodes {
			index := firstIndexByCode[code]
			preview.Errors = append(preview.Errors, KimFopImportError{
				Index:   &index,
				Field:   "content_code",
				Message: fmt.Sprintf("код %q неоднозначен: в редакции ФОП несколько узлов с этим кодом", code),
			})
		}
		if len(selection.UnconvergedCodes) > 0 {
			preview.Errors = append(preview.Errors, KimFopImportError{
				Field:   "content_code",
				Message: fmt.Sprintf("коды %s не сходятся в одной редакции ФОП", strings.Join(selection.UnconvergedCodes, ", ")),
			})
		}
	}

	diff := diffKimFopPairs(parsed.Pairs, existing)
	preview.Added = diff.Added
	preview.Removed = diff.Removed
	sameDocument := preview.FopDocument != nil && len(existing) > 0
	if sameDocument {
		for _, element := range existing {
			if element.FopDocumentID != preview.FopDocument.ID {
				sameDocument = false
				break
			}
		}
	}
	preview.Unchanged = len(preview.Errors) == 0 && preview.FopDocument != nil &&
		len(diff.Added) == 0 && len(diff.Removed) == 0 && sameDocument

	return preview, nil
}

func kimFopIssueFromError(err error) KimFopImportError {
	var validationErr *ValidationError
	if errors.As(err, &validationErr) {
		return KimFopImportError{Field: validationErr.Field, Message: validationErr.Message}
	}

	return KimFopImportError{Field: "file", Message: err.Error()}
}

func kimFopIssuesError(issues []KimFopImportError) error {
	if len(issues) == 0 {
		return invalid("file", "файл связей не прошёл проверку")
	}
	messages := make([]string, 0, len(issues))
	for _, issue := range issues {
		messages = append(messages, issue.Message)
	}
	field := issues[0].Field
	if field == "" {
		field = "file"
	}
	if len(messages) == 1 {
		return invalid(field, messages[0])
	}

	return invalid(field, strings.Join(messages, "; "))
}

func uniqueSortedCodes(pairs []KimFopLinkPair) []string {
	set := make(map[string]struct{}, len(pairs))
	for _, pair := range pairs {
		set[pair.ContentCode] = struct{}{}
	}
	codes := make([]string, 0, len(set))
	for code := range set {
		codes = append(codes, code)
	}
	sort.Strings(codes)

	return codes
}

type fopRevisionSelection struct {
	Document         *FopDocument
	MissingCodes     []string
	AmbiguousCodes   []string
	UnconvergedCodes []string
}

func selectFopDocumentForCodes(codes []string, occurrences []KimFopCodeOccurrence) fopRevisionSelection {
	uniqueCodes := append([]string(nil), codes...)
	sort.Strings(uniqueCodes)
	uniqueCodes = compactSortedStrings(uniqueCodes)
	if len(uniqueCodes) == 0 {
		return fopRevisionSelection{}
	}

	countsByCode := make(map[string]map[uuid.UUID]int, len(uniqueCodes))
	documents := make(map[uuid.UUID]*FopDocument)
	for _, occurrence := range occurrences {
		if _, ok := documents[occurrence.Document.ID]; !ok {
			document := occurrence.Document
			documents[document.ID] = &document
		}
		counts := countsByCode[occurrence.Code]
		if counts == nil {
			counts = make(map[uuid.UUID]int)
			countsByCode[occurrence.Code] = counts
		}
		counts[occurrence.Document.ID] += occurrence.Count
	}

	var best *FopDocument
	for documentID, document := range documents {
		allUnique := true
		for _, code := range uniqueCodes {
			if countsByCode[code][documentID] != 1 {
				allUnique = false
				break
			}
		}
		if !allUnique {
			continue
		}
		if best == nil || fopDocumentNewer(*document, *best) {
			copy := *document
			best = &copy
		}
	}
	if best != nil {
		return fopRevisionSelection{Document: best}
	}

	var (
		missing   []string
		ambiguous []string
	)
	for _, code := range uniqueCodes {
		counts := countsByCode[code]
		if len(counts) == 0 {
			missing = append(missing, code)
			continue
		}
		hasSingle := false
		for _, count := range counts {
			if count == 1 {
				hasSingle = true
				break
			}
		}
		if !hasSingle {
			ambiguous = append(ambiguous, code)
		}
	}
	if len(missing) > 0 {
		return fopRevisionSelection{MissingCodes: missing, AmbiguousCodes: ambiguous}
	}
	if len(ambiguous) > 0 {
		return fopRevisionSelection{AmbiguousCodes: ambiguous}
	}

	return fopRevisionSelection{UnconvergedCodes: uniqueCodes}
}

func compactSortedStrings(values []string) []string {
	if len(values) == 0 {
		return values
	}
	result := values[:1]
	for _, value := range values[1:] {
		if value != result[len(result)-1] {
			result = append(result, value)
		}
	}

	return result
}

func fopDocumentNewer(left, right FopDocument) bool {
	if !left.RevisionDate.Equal(right.RevisionDate) {
		return left.RevisionDate.After(right.RevisionDate)
	}
	if !left.OrderDate.Equal(right.OrderDate) {
		return left.OrderDate.After(right.OrderDate)
	}
	if !left.CreatedAt.Equal(right.CreatedAt) {
		return left.CreatedAt.After(right.CreatedAt)
	}

	return bytes.Compare(left.ID[:], right.ID[:]) > 0
}

type kimFopPairDiff struct {
	Added   []KimFopLinkPair
	Removed []KimFopLinkPair
}

func diffKimFopPairs(pairs []KimFopLinkPair, existing []KimContentElement) kimFopPairDiff {
	current := make(map[kimFopPairKey]struct{}, len(existing))
	for _, element := range existing {
		current[kimFopPairKey{taskNumber: element.KimNumber, contentCode: element.ContentCode}] = struct{}{}
	}
	incoming := make(map[kimFopPairKey]struct{}, len(pairs))
	for _, pair := range pairs {
		incoming[kimFopPairKey{taskNumber: pair.TaskNumber, contentCode: pair.ContentCode}] = struct{}{}
	}

	var diff kimFopPairDiff
	for _, pair := range pairs {
		if _, ok := current[kimFopPairKey{taskNumber: pair.TaskNumber, contentCode: pair.ContentCode}]; ok {
			continue
		}
		diff.Added = append(diff.Added, KimFopLinkPair{TaskNumber: pair.TaskNumber, ContentCode: pair.ContentCode})
	}
	for _, element := range existing {
		if _, ok := incoming[kimFopPairKey{taskNumber: element.KimNumber, contentCode: element.ContentCode}]; ok {
			continue
		}
		diff.Removed = append(diff.Removed, KimFopLinkPair{TaskNumber: element.KimNumber, ContentCode: element.ContentCode})
	}
	sortKimFopPairs(diff.Added)
	sortKimFopPairs(diff.Removed)

	return diff
}

func sortKimFopPairs(pairs []KimFopLinkPair) {
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].TaskNumber != pairs[j].TaskNumber {
			return pairs[i].TaskNumber < pairs[j].TaskNumber
		}
		return pairs[i].ContentCode < pairs[j].ContentCode
	})
}

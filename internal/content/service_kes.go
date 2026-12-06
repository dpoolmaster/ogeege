package content

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

// KesTreeLoader загружает дерево кодификатора из внешнего источника.
type KesTreeLoader interface {
	Load(ctx context.Context, examYearID uuid.UUID) (*KesSnapshot, error)
}

// SetKesLoader подключает загрузчик кодификатора.
func (s *Service) SetKesLoader(loader KesTreeLoader) {
	s.kesLoader = loader
}

// GetKesElementByYearCode возвращает актуальный элемент снимка года по коду.
func (s *Service) GetKesElementByYearCode(ctx context.Context, examYearID uuid.UUID, code string) (*KesElement, error) {
	return s.repo.GetKesElementByYearCode(ctx, s.db, examYearID, code)
}

// GetKesSnapshot возвращает сохранённый снимок учебного года.
func (s *Service) GetKesSnapshot(ctx context.Context, examYearID uuid.UUID) (*KesSnapshotView, error) {
	year, err := s.repo.GetExamYear(ctx, s.db, examYearID)
	if err != nil {
		return nil, err
	}
	view := &KesSnapshotView{}
	preset, err := s.repo.GetImportPreset(ctx, s.db, year.ExamID)
	switch {
	case err == nil && strings.TrimSpace(preset.ProjectGUID) != "":
		view.ImportAvailable = true
	case errors.Is(err, ErrNotFound):
		view.ImportUnavailableReason = "У трека не задан проект банка в настройках импорта"
	case err != nil:
		return nil, err
	default:
		view.ImportUnavailableReason = "У трека не задан проект банка в настройках импорта"
	}

	codifier, err := s.repo.GetKesCodifierByExamYear(ctx, s.db, examYearID)
	if errors.Is(err, ErrNotFound) {
		return view, nil
	}
	if err != nil {
		return nil, err
	}
	elements, err := s.repo.ListKesElements(ctx, s.db, codifier.ID, false)
	if err != nil {
		return nil, err
	}
	topics, err := s.listAllTopics(ctx, s.db, year.ExamID)
	if err != nil {
		return nil, err
	}
	names := make(map[uuid.UUID]string, len(topics))
	for _, topic := range topics {
		names[topic.ID] = topic.Title
	}
	view.Codifier = codifier
	view.Elements = elements
	view.TopicNames = names

	return view, nil
}

// PreviewKesImport загружает дерево источника и считает различия без записи в базу.
func (s *Service) PreviewKesImport(ctx context.Context, examYearID uuid.UUID) (*KesImportPreview, error) {
	if s.kesLoader == nil {
		return nil, errors.New("загрузчик кодификатора не настроен")
	}
	snapshot, err := s.kesLoader.Load(ctx, examYearID)
	if err != nil {
		return nil, err
	}
	snapshot.FetchedAt = s.clock.Now()
	year, err := s.repo.GetExamYear(ctx, s.db, examYearID)
	if err != nil {
		return nil, err
	}
	existing, err := s.repo.ListKesElementsByExamYear(ctx, s.db, examYearID)
	if err != nil {
		return nil, err
	}
	topics, err := s.listAllTopics(ctx, s.db, year.ExamID)
	if err != nil {
		return nil, err
	}

	return &KesImportPreview{
		Source:       snapshot.Source,
		SourceURL:    snapshot.SourceURL,
		SourceHash:   snapshot.Hash(),
		FetchedAt:    snapshot.FetchedAt,
		ElementCount: len(snapshot.Flatten()),
		Diff:         DiffKes(existing, *snapshot),
		Suggestions:  suggestKesBindings(existing, snapshot, topics),
	}, nil
}

// ApplyKesImport применяет дерево источника к снимку года.
func (s *Service) ApplyKesImport(ctx context.Context, examYearID uuid.UUID, sourceHash []byte) (*KesImportResult, error) {
	if s.kesLoader == nil {
		return nil, errors.New("загрузчик кодификатора не настроен")
	}
	snapshot, err := s.kesLoader.Load(ctx, examYearID)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	snapshot.FetchedAt = now
	hash := snapshot.Hash()
	if !bytes.Equal(hash, sourceHash) {
		return nil, fmt.Errorf("снимок источника изменился: повторите предпросмотр: %w", ErrConflict)
	}

	var result *KesImportResult
	err = s.tx.WithTx(ctx, func(q db.Querier) error {
		codifier, err := s.repo.GetKesCodifierByExamYear(ctx, q, examYearID)
		switch {
		case errors.Is(err, ErrNotFound):
			id, idErr := ids.New()
			if idErr != nil {
				return idErr
			}
			codifier = &KesCodifier{
				ID:         id,
				ExamYearID: examYearID,
				CreatedAt:  now,
			}
			codifier.Source = snapshot.Source
			codifier.SourceURL = snapshot.SourceURL
			codifier.SourceHash = hash
			codifier.FetchedAt = snapshot.FetchedAt
			codifier.UpdatedAt = now
			if err := s.repo.CreateKesCodifier(ctx, q, codifier); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			codifier.Source = snapshot.Source
			codifier.SourceURL = snapshot.SourceURL
			codifier.SourceHash = hash
			codifier.FetchedAt = snapshot.FetchedAt
			codifier.UpdatedAt = now
			if err := s.repo.UpdateKesCodifier(ctx, q, codifier); err != nil {
				return err
			}
		}

		existing, err := s.repo.ListKesElements(ctx, q, codifier.ID, true)
		if err != nil {
			return err
		}
		elements, added, removed, err := buildKesElements(codifier.ID, snapshot, existing, now)
		if err != nil {
			return err
		}
		if err := s.repo.UpsertKesElements(ctx, q, elements); err != nil {
			return err
		}
		keep := make([]string, 0, len(elements))
		for _, element := range elements {
			keep = append(keep, element.Code)
		}
		if err := s.repo.MarkKesElementsRemoved(ctx, q, codifier.ID, keep, now); err != nil {
			return err
		}
		result = &KesImportResult{
			SourceHash: hash,
			Added:      added,
			Updated:    len(elements) - added,
			Removed:    removed,
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return result, nil
}

// BindKesElementTopic заменяет привязку элемента снимка к теме.
func (s *Service) BindKesElementTopic(ctx context.Context, elementID uuid.UUID, topicID *uuid.UUID) (*KesElement, error) {
	element, err := s.repo.GetKesElement(ctx, s.db, elementID)
	if err != nil {
		return nil, err
	}
	codifier, err := s.repo.GetKesCodifier(ctx, s.db, element.CodifierID)
	if err != nil {
		return nil, err
	}
	year, err := s.repo.GetExamYear(ctx, s.db, codifier.ExamYearID)
	if err != nil {
		return nil, err
	}
	if topicID != nil {
		topic, err := s.repo.GetTopic(ctx, s.db, *topicID)
		if err != nil {
			return nil, invalid("topic_id", "тема не найдена")
		}
		if topic.ExamID != year.ExamID {
			return nil, invalid("topic_id", "тема принадлежит другому треку")
		}
	}
	now := s.clock.Now()
	if err := s.repo.SetKesElementTopic(ctx, s.db, elementID, topicID, now); err != nil {
		return nil, err
	}
	element.TopicID = topicID
	element.UpdatedAt = now

	return element, nil
}

// PreviewKesTopicGeneration строит план генерации тем по сохранённому снимку года.
func (s *Service) PreviewKesTopicGeneration(ctx context.Context, examYearID uuid.UUID) (*KesTopicGenerationPreview, error) {
	year, err := s.repo.GetExamYear(ctx, s.db, examYearID)
	if err != nil {
		return nil, err
	}
	codifier, err := s.repo.GetKesCodifierByExamYear(ctx, s.db, examYearID)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrKesSnapshotMissing
	}
	if err != nil {
		return nil, err
	}
	elements, err := s.repo.ListKesElements(ctx, s.db, codifier.ID, false)
	if err != nil {
		return nil, err
	}
	topics, err := s.listAllTopics(ctx, s.db, year.ExamID)
	if err != nil {
		return nil, err
	}
	plan := PlanKesTopicGeneration(elements, topics)

	return &KesTopicGenerationPreview{
		Create:       plan.Create,
		Skipped:      plan.Skipped,
		BindingCount: len(plan.Bindings),
	}, nil
}

// ApplyKesTopicGeneration создаёт недостающие темы и привязывает элементы снимка одной транзакцией.
func (s *Service) ApplyKesTopicGeneration(ctx context.Context, examYearID uuid.UUID) (*KesTopicGenerationResult, error) {
	year, err := s.repo.GetExamYear(ctx, s.db, examYearID)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()

	var result *KesTopicGenerationResult
	err = s.tx.WithTx(ctx, func(q db.Querier) error {
		codifier, err := s.repo.GetKesCodifierByExamYear(ctx, q, examYearID)
		if errors.Is(err, ErrNotFound) {
			return ErrKesSnapshotMissing
		}
		if err != nil {
			return err
		}
		elements, err := s.repo.ListKesElements(ctx, q, codifier.ID, false)
		if err != nil {
			return err
		}
		topics, err := s.listAllTopics(ctx, q, year.ExamID)
		if err != nil {
			return err
		}
		plan := PlanKesTopicGeneration(elements, topics)

		topicIDs := make(map[string]uuid.UUID, len(topics)+len(plan.Create))
		for _, topic := range topics {
			code := strings.TrimSpace(topic.Code)
			if code == "" {
				continue
			}
			if _, ok := topicIDs[code]; !ok {
				topicIDs[code] = topic.ID
			}
		}

		created := 0
		for _, creation := range plan.Create {
			id, err := ids.New()
			if err != nil {
				return err
			}
			topic := &Topic{
				ID:         id,
				ExamID:     year.ExamID,
				Code:       creation.Code,
				Title:      creation.Title,
				OrderIndex: creation.OrderIndex,
				CreatedAt:  now,
				UpdatedAt:  now,
			}
			if parentID, ok := topicIDs[creation.ParentCode]; ok && creation.ParentCode != "" {
				topic.ParentID = &parentID
			}
			// Генерация КЭС создаёт только верхние уровни рубрикатора:
			// корень — раздел, узел с родителем — крупная тема.
			if topic.ParentID == nil {
				topic.NodeType = NodeSection
			} else {
				topic.NodeType = NodeTopic
			}
			if err := s.repo.CreateTopic(ctx, q, topic); err != nil {
				return err
			}
			topicIDs[creation.Code] = id
			created++
		}

		bound := 0
		for _, binding := range plan.Bindings {
			topicID, ok := topicIDs[binding.Code]
			if !ok {
				continue
			}
			if err := s.repo.SetKesElementTopic(ctx, q, binding.ElementID, &topicID, now); err != nil {
				return err
			}
			bound++
		}

		result = &KesTopicGenerationResult{Created: created, Bound: bound, Skipped: len(plan.Skipped)}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return result, nil
}

func buildKesElements(codifierID uuid.UUID, snapshot *KesSnapshot, existing []KesElement, now time.Time) ([]KesElement, int, int, error) {
	existingByCode := make(map[string]KesElement, len(existing))
	current := make(map[string]struct{}, len(existing))
	for _, element := range existing {
		existingByCode[element.Code] = element
		if element.RemovedAt == nil {
			current[element.Code] = struct{}{}
		}
	}

	flat := snapshot.Flatten()
	idsByCode := make(map[string]uuid.UUID, len(flat))
	added := 0
	for _, node := range flat {
		if element, ok := existingByCode[node.Code]; ok {
			idsByCode[node.Code] = element.ID
			if _, ok := current[node.Code]; !ok {
				added++
			}
			continue
		}
		id, err := ids.New()
		if err != nil {
			return nil, 0, 0, err
		}
		idsByCode[node.Code] = id
		added++
	}

	elements := make([]KesElement, 0, len(flat))
	for _, node := range flat {
		element := KesElement{
			ID:              idsByCode[node.Code],
			CodifierID:      codifierID,
			Code:            node.Code,
			Title:           node.Title,
			OrderIndex:      node.OrderIndex,
			Level:           node.Level,
			StudyClass:      node.StudyClass,
			InPreviousYears: node.InPreviousYears,
			Included:        node.Included,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if old, ok := existingByCode[node.Code]; ok {
			element.CreatedAt = old.CreatedAt
		}
		if node.ParentCode != "" {
			if parentID, ok := idsByCode[node.ParentCode]; ok {
				element.ParentID = &parentID
			}
		}
		elements = append(elements, element)
	}

	seen := make(map[string]struct{}, len(flat))
	for _, node := range flat {
		seen[node.Code] = struct{}{}
	}
	removed := 0
	for code := range current {
		if _, ok := seen[code]; !ok {
			removed++
		}
	}

	return elements, added, removed, nil
}

func suggestKesBindings(existing []KesElement, snapshot *KesSnapshot, topics []Topic) []KesBindingSuggestion {
	bound := make(map[string]struct{}, len(existing))
	for _, element := range existing {
		if element.RemovedAt != nil || element.TopicID == nil {
			continue
		}
		bound[element.Code] = struct{}{}
	}
	byCode := make(map[string]Topic, len(topics))
	for _, topic := range topics {
		code := strings.TrimSpace(topic.Code)
		if code == "" {
			continue
		}
		if _, ok := byCode[code]; !ok {
			byCode[code] = topic
		}
	}

	var suggestions []KesBindingSuggestion
	for _, node := range snapshot.Flatten() {
		if _, ok := bound[node.Code]; ok {
			continue
		}
		topic, ok := byCode[strings.TrimSpace(node.Code)]
		if !ok {
			continue
		}
		suggestions = append(suggestions, KesBindingSuggestion{
			ElementCode:  node.Code,
			ElementTitle: node.Title,
			TopicID:      topic.ID,
			TopicCode:    topic.Code,
			TopicTitle:   topic.Title,
		})
	}

	return suggestions
}

func (s *Service) resolveKesElementID(ctx context.Context, examYearID uuid.UUID, codes []string) (*uuid.UUID, error) {
	for _, code := range codes {
		element, err := s.repo.GetKesElementByYearCode(ctx, s.db, examYearID, code)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		id := element.ID

		return &id, nil
	}

	return nil, nil
}

func (s *Service) listAllTopics(ctx context.Context, q db.Querier, examID uuid.UUID) ([]Topic, error) {
	var (
		result []Topic
		cursor uuid.UUID
	)
	for {
		page, err := s.repo.ListTopics(ctx, q, TopicFilter{ExamID: &examID, Cursor: cursor, Limit: 200})
		if err != nil {
			return nil, fmt.Errorf("прочитать темы трека: %w", err)
		}
		result = append(result, page...)
		if len(page) < 200 {
			break
		}
		cursor = page[len(page)-1].ID
	}

	return result, nil
}

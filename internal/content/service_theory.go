package content

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

// CreateTheoryVersion создаёт новую версию теории темы.
func (s *Service) CreateTheoryVersion(ctx context.Context, in TheoryInput) (*Theory, error) {
	if _, err := s.repo.GetTopic(ctx, s.db, in.TopicID); err != nil {
		return nil, invalid("topic_id", "тема не найдена")
	}

	content, err := required("content_md", in.ContentMD)
	if err != nil {
		return nil, err
	}
	content = NormalizeIllustrations(content)
	if err := ValidateTheoryContent(content); err != nil {
		return nil, err
	}

	latest, err := s.repo.GetLatestTheoryVersion(ctx, s.db, in.TopicID)
	if err != nil {
		return nil, err
	}

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	theory := &Theory{
		ID:        id,
		TopicID:   in.TopicID,
		ContentMD: content,
		Version:   latest + 1,
		Status:    StatusDraft,
		UpdatedBy: in.UpdatedBy,
		CreatedAt: now,
		UpdatedAt: now,
	}

	if err := s.repo.CreateTheory(ctx, s.db, theory); err != nil {
		return nil, err
	}

	return theory, nil
}

// UpdateTheory изменяет текст черновой версии теории.
func (s *Service) UpdateTheory(ctx context.Context, id uuid.UUID, in TheoryInput) (*Theory, error) {
	theory, err := s.repo.GetTheory(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if theory.Status != StatusDraft {
		return nil, fmt.Errorf("изменить опубликованную версию теории: %w", ErrConflict)
	}

	content, err := required("content_md", in.ContentMD)
	if err != nil {
		return nil, err
	}
	content = NormalizeIllustrations(content)
	if err := ValidateTheoryContent(content); err != nil {
		return nil, err
	}

	theory.ContentMD = content
	theory.UpdatedBy = in.UpdatedBy
	theory.UpdatedAt = s.clock.Now()

	if err := s.repo.UpdateTheory(ctx, s.db, theory); err != nil {
		return nil, err
	}

	return theory, nil
}

// DeleteTheoryVersion удаляет черновую или архивную версию теории.
func (s *Service) DeleteTheoryVersion(ctx context.Context, id uuid.UUID) error {
	theory, err := s.repo.GetTheory(ctx, s.db, id)
	if err != nil {
		return err
	}
	if theory.Status == StatusPublished {
		return fmt.Errorf("удалить опубликованную версию теории: %w", ErrConflict)
	}

	return s.repo.DeleteTheory(ctx, s.db, id)
}

// PublishTheory публикует версию теории.
func (s *Service) PublishTheory(ctx context.Context, id uuid.UUID) (*Theory, error) {
	theory, err := s.repo.GetTheory(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if markers := ParseIllustrations(theory.ContentMD); len(markers) > 0 {
		return nil, invalid("content_md", fmt.Sprintf("в тексте осталось нерешённых иллюстраций: %d", len(markers)))
	}
	if err := ValidateTheoryContent(theory.ContentMD); err != nil {
		return nil, err
	}

	now := s.clock.Now()
	if err := s.repo.SetTheoryStatus(ctx, s.db, id, StatusPublished, now); err != nil {
		return nil, err
	}
	theory.Status = StatusPublished
	theory.UpdatedAt = now

	return theory, nil
}

// GetTheory возвращает версию теории.
func (s *Service) GetTheory(ctx context.Context, id uuid.UUID) (*Theory, error) {
	return s.repo.GetTheory(ctx, s.db, id)
}

// GetActiveTheory возвращает действующую теорию темы.
func (s *Service) GetActiveTheory(ctx context.Context, topicID uuid.UUID) (*Theory, error) {
	theory, err := s.repo.GetActiveTheory(ctx, s.db, topicID)
	if err != nil {
		return nil, fmt.Errorf("действующая теория темы: %w", err)
	}

	return theory, nil
}

// ListTheoryVersions возвращает историю версий теории.
func (s *Service) ListTheoryVersions(ctx context.Context, topicID uuid.UUID) ([]Theory, error) {
	return s.repo.ListTheoryVersions(ctx, s.db, topicID)
}

// GetPublishedTheory возвращает действующую опубликованную теорию темы
// опубликованного трека вместе с предками темы.
func (s *Service) GetPublishedTheory(ctx context.Context, topicID uuid.UUID) (*PublishedTheory, error) {
	topic, err := s.repo.GetPublishedTheoryTopic(ctx, s.db, topicID)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("найти тему опубликованной теории: %w", err)
	}

	return s.publishedTheoryForTopic(ctx, topic)
}

// GetPublishedTheoryByTopicCode возвращает действующую опубликованную теорию
// темы опубликованного трека по коду темы.
func (s *Service) GetPublishedTheoryByTopicCode(ctx context.Context, examID uuid.UUID, topicCode string) (*PublishedTheory, error) {
	topic, err := s.repo.GetPublishedTheoryTopicByCode(ctx, s.db, examID, topicCode)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("найти тему опубликованной теории по коду: %w", err)
	}

	return s.publishedTheoryForTopic(ctx, topic)
}

func (s *Service) publishedTheoryForTopic(ctx context.Context, topic *Topic) (*PublishedTheory, error) {
	theory, err := s.repo.GetActiveTheory(ctx, s.db, topic.ID)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("действующая опубликованная теория темы: %w", err)
	}
	if theory.Status != StatusPublished {
		return nil, ErrNotFound
	}

	ancestors, err := s.repo.ListTopicAncestors(ctx, s.db, topic.ID)
	if err != nil {
		return nil, err
	}

	return &PublishedTheory{
		Theory:    *theory,
		Topic:     *topic,
		Ancestors: theoryAncestors(ancestors),
	}, nil
}

// ListPublishedTheory возвращает каталог опубликованной теории трека для учебного года,
// сгруппированный по номерам КИМ.
func (s *Service) ListPublishedTheory(ctx context.Context, examID, examYearID uuid.UUID) ([]TheoryCatalogGroup, error) {
	topics, err := s.repo.ListTheoryTopics(ctx, s.db, examID)
	if err != nil {
		return nil, err
	}
	if len(topics) == 0 {
		return nil, nil
	}

	byID := make(map[uuid.UUID]Topic, len(topics))
	for _, item := range topics {
		byID[item.Topic.ID] = item.Topic
	}

	entries := make([]TheoryCatalogEntry, 0, len(topics))
	for _, item := range topics {
		if !item.HasPublishedTheory {
			continue
		}
		entry := TheoryCatalogEntry{
			TopicID:    item.Topic.ID,
			TopicTitle: item.Topic.Title,
			TopicCode:  item.Topic.Code,
			NodeType:   item.Topic.NodeType,
			Ancestors:  theoryAncestors(theoryChain(item.Topic, byID)),
		}
		if item.PublishedTheoryUpdatedAt != nil {
			entry.UpdatedAt = *item.PublishedTheoryUpdatedAt
		}
		entries = append(entries, entry)
	}
	if len(entries) == 0 {
		return nil, nil
	}

	sort.SliceStable(entries, func(i, j int) bool {
		left := topicOrderPath(byID[entries[i].TopicID], byID)
		right := topicOrderPath(byID[entries[j].TopicID], byID)
		for index := 0; index < len(left) && index < len(right); index++ {
			if left[index] != right[index] {
				return left[index] < right[index]
			}
		}
		if len(left) != len(right) {
			return len(left) < len(right)
		}
		if entries[i].TopicTitle != entries[j].TopicTitle {
			return entries[i].TopicTitle < entries[j].TopicTitle
		}

		return entries[i].TopicID.String() < entries[j].TopicID.String()
	})

	var kims []KimNumber
	var links []KimTopic
	if examYearID != uuid.Nil {
		kims, err = s.listKimNumbersForYear(ctx, s.db, examYearID)
		if err != nil {
			return nil, err
		}
		links, err = s.repo.ListKimTopicsByExamYear(ctx, s.db, examYearID)
		if err != nil {
			return nil, err
		}
	}

	return GroupTheoryCatalog(entries, links, kims), nil
}

// TopicsWithPublishedTheory возвращает множество тем трека с опубликованной действующей теорией.
func (s *Service) TopicsWithPublishedTheory(ctx context.Context, examID uuid.UUID) (map[uuid.UUID]bool, error) {
	ids, err := s.repo.ListPublishedTheoryTopicIDs(ctx, s.db, examID)
	if err != nil {
		return nil, err
	}
	result := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		result[id] = true
	}

	return result, nil
}

// GroupTheoryCatalog выбирает теме основной номер КИМ по максимальному весу
// (при равенстве — с меньшим номером) и группирует темы по номерам КИМ.
// Темы без связи с номером КИМ попадают в отдельную группу в конце каталога.
func GroupTheoryCatalog(entries []TheoryCatalogEntry, links []KimTopic, kims []KimNumber) []TheoryCatalogGroup {
	kimByID := make(map[uuid.UUID]KimNumber, len(kims))
	for _, kim := range kims {
		kimByID[kim.ID] = kim
	}
	linksByTopic := make(map[uuid.UUID][]KimTopic)
	for _, link := range links {
		if _, ok := kimByID[link.KimNumberID]; !ok {
			continue
		}
		linksByTopic[link.TopicID] = append(linksByTopic[link.TopicID], link)
	}

	grouped := make(map[uuid.UUID]*TheoryCatalogGroup)
	var withoutKim []TheoryCatalogEntry
	for _, entry := range entries {
		link, kim, ok := selectPrimaryKim(linksByTopic[entry.TopicID], kimByID)
		if !ok {
			entry.KimNumberID = nil
			entry.KimNumber = 0
			entry.KimWeight = 0
			withoutKim = append(withoutKim, entry)
			continue
		}
		kimID := link.KimNumberID
		entry.KimNumberID = &kimID
		entry.KimNumber = kim.Number
		entry.KimWeight = link.Weight
		group, exists := grouped[kimID]
		if !exists {
			group = &TheoryCatalogGroup{KimNumberID: &kimID, KimNumber: kim.Number}
			grouped[kimID] = group
		}
		group.Entries = append(group.Entries, entry)
	}

	groups := make([]TheoryCatalogGroup, 0, len(grouped)+1)
	for _, group := range grouped {
		groups = append(groups, *group)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return groups[i].KimNumber < groups[j].KimNumber
	})
	if len(withoutKim) > 0 {
		groups = append(groups, TheoryCatalogGroup{Entries: withoutKim})
	}

	return groups
}

func selectPrimaryKim(links []KimTopic, kims map[uuid.UUID]KimNumber) (KimTopic, KimNumber, bool) {
	var (
		best       KimTopic
		bestKim    KimNumber
		bestNumber int
		found      bool
	)
	for _, link := range links {
		kim, ok := kims[link.KimNumberID]
		if !ok {
			continue
		}
		if !found || link.Weight > best.Weight || (link.Weight == best.Weight && kim.Number < bestNumber) {
			best = link
			bestKim = kim
			bestNumber = kim.Number
			found = true
		}
	}

	return best, bestKim, found
}

func (s *Service) listKimNumbersForYear(ctx context.Context, q db.Querier, examYearID uuid.UUID) ([]KimNumber, error) {
	const limit = 200
	var result []KimNumber
	cursor := uuid.Nil
	for {
		page, err := s.repo.ListKimNumbers(ctx, q, KimNumberFilter{
			Cursor: cursor, ExamYearID: &examYearID, Limit: limit,
		})
		if err != nil {
			return nil, err
		}
		result = append(result, page...)
		if len(page) < limit {
			return result, nil
		}
		cursor = page[len(page)-1].ID
	}
}

func theoryAncestors(topics []Topic) []TheoryAncestor {
	result := make([]TheoryAncestor, 0, len(topics))
	for _, topic := range topics {
		result = append(result, TheoryAncestor{ID: topic.ID, Title: topic.Title, NodeType: topic.NodeType})
	}

	return result
}

func theoryChain(topic Topic, byID map[uuid.UUID]Topic) []Topic {
	var path []Topic
	current := topic
	for {
		path = append(path, current)
		if current.ParentID == nil {
			break
		}
		parent, ok := byID[*current.ParentID]
		if !ok {
			break
		}
		current = parent
	}
	for left, right := 0, len(path)-1; left < right; left, right = left+1, right-1 {
		path[left], path[right] = path[right], path[left]
	}
	if len(path) > 0 {
		path = path[:len(path)-1]
	}

	return path
}

func topicOrderPath(topic Topic, byID map[uuid.UUID]Topic) []int {
	path := theoryChain(topic, byID)
	path = append(path, topic)
	order := make([]int, 0, len(path))
	for _, item := range path {
		order = append(order, item.OrderIndex)
	}

	return order
}

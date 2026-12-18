package learning

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/profile"
	"oge-ege/internal/shared/render/ui"
)

// TheoryAncestor — предок темы в иерархии (раздел или крупная тема).
type TheoryAncestor struct {
	ID       uuid.UUID
	Title    string
	NodeType string
}

// TheoryMaterial — действующая опубликованная теория темы для читалки.
type TheoryMaterial struct {
	TopicID     uuid.UUID
	TopicTitle  string
	TopicExamID uuid.UUID
	ContentMD   string
	Version     int
	Ancestors   []TheoryAncestor
}

// TheoryCatalogEntry — тема в каталоге опубликованной теории.
type TheoryCatalogEntry struct {
	TopicID     uuid.UUID
	TopicTitle  string
	TopicCode   string
	NodeType    string
	Ancestors   []TheoryAncestor
	KimNumberID *uuid.UUID
	KimNumber   int
}

// TheoryGroup — группа каталога по номеру КИМ.
// KimNumberID == nil обозначает темы без связи с номером КИМ.
type TheoryGroup struct {
	KimNumberID *uuid.UUID
	KimNumber   int
	Entries     []TheoryCatalogEntry
}

// TheoryProvider предоставляет опубликованную теорию из модуля content.
// Интерфейс объявлен потребителем (learning).
type TheoryProvider interface {
	GetPublishedTheory(ctx context.Context, topicID uuid.UUID) (*TheoryMaterial, error)
	ListPublishedTheory(ctx context.Context, examID, examYearID uuid.UUID) ([]TheoryGroup, error)
	TopicsWithPublishedTheory(ctx context.Context, examID uuid.UUID) (map[uuid.UUID]bool, error)
}

// TheoryExamOption — опубликованный трек для переключателя каталога.
type TheoryExamOption struct {
	Code  string
	Title string
}

// TheoryCatalogItemView — тема в каталоге теории.
type TheoryCatalogItemView struct {
	TopicID   uuid.UUID
	Title     string
	Hierarchy []string
	KimNumber int
}

// TheoryCatalogGroupView — группа тем каталога по номеру КИМ.
type TheoryCatalogGroupView struct {
	Title string
	Items []TheoryCatalogItemView
}

// TheoryCatalogView описывает экран каталога опубликованной теории.
type TheoryCatalogView struct {
	Exams             []TheoryExamOption
	SelectedExamCode  string
	SelectedExamTitle string
	Groups            []TheoryCatalogGroupView
	Empty             bool
	EmptyReason       string
	Loading           bool
	Error             string
}

// TheoryNeighborView — соседняя тема для перехода в читалке.
type TheoryNeighborView struct {
	TopicID uuid.UUID
	Title   string
}

// TheoryReaderView описывает экран читалки теории.
type TheoryReaderView struct {
	Loading      bool
	Error        string
	Available    bool
	TopicID      uuid.UUID
	TopicTitle   string
	ContentMD    string
	Version      int
	Breadcrumbs  []ui.Crumb
	Prev         *TheoryNeighborView
	Next         *TheoryNeighborView
	PracticeHref string
	PlanItemID   *uuid.UUID
	PlanItemDone bool
}

// TheoryCatalog собирает каталог опубликованной теории выбранного трека.
func (s *Service) TheoryCatalog(ctx context.Context, userID uuid.UUID, examCode string) (TheoryCatalogView, error) {
	exams, err := s.content.ListPublishedExams(ctx)
	if err != nil {
		return TheoryCatalogView{}, err
	}
	view := TheoryCatalogView{Exams: make([]TheoryExamOption, 0, len(exams))}
	for _, exam := range exams {
		view.Exams = append(view.Exams, TheoryExamOption{Code: exam.Code, Title: exam.Title})
	}
	if len(exams) == 0 {
		view.Empty = true
		view.EmptyReason = "В опубликованных треках пока нет теории."

		return view, nil
	}

	selected, ok, err := s.selectTheoryExam(ctx, userID, exams, examCode)
	if err != nil {
		return TheoryCatalogView{}, err
	}
	if !ok {
		selected = exams[0]
	}
	view.SelectedExamCode = selected.Code
	view.SelectedExamTitle = selected.Title

	year, err := s.resolveExamYear(ctx, userID, selected.ID)
	if errors.Is(err, ErrInsufficientContent) {
		view.Empty = true
		view.EmptyReason = "В выбранном треке пока нет опубликованной теории."

		return view, nil
	}
	if err != nil {
		return TheoryCatalogView{}, err
	}
	if s.theory == nil {
		view.Empty = true
		view.EmptyReason = "В выбранном треке пока нет опубликованной теории."

		return view, nil
	}

	groups, err := s.theory.ListPublishedTheory(ctx, selected.ID, year.ID)
	if err != nil {
		return TheoryCatalogView{}, fmt.Errorf("каталог опубликованной теории: %w", err)
	}
	for _, group := range groups {
		if len(group.Entries) == 0 {
			continue
		}
		groupView := TheoryCatalogGroupView{
			Title: "Другие темы",
			Items: make([]TheoryCatalogItemView, 0, len(group.Entries)),
		}
		if group.KimNumberID != nil {
			groupView.Title = fmt.Sprintf("Номер КИМ %d", group.KimNumber)
		}
		for _, entry := range group.Entries {
			hierarchy := make([]string, 0, len(entry.Ancestors))
			for _, ancestor := range entry.Ancestors {
				if strings.TrimSpace(ancestor.Title) != "" {
					hierarchy = append(hierarchy, ancestor.Title)
				}
			}
			groupView.Items = append(groupView.Items, TheoryCatalogItemView{
				TopicID:   entry.TopicID,
				Title:     entry.TopicTitle,
				Hierarchy: hierarchy,
				KimNumber: entry.KimNumber,
			})
		}
		view.Groups = append(view.Groups, groupView)
	}
	if len(view.Groups) == 0 {
		view.Empty = true
		view.EmptyReason = "В выбранном треке пока нет опубликованной теории."
	}

	return view, nil
}

func (s *Service) selectTheoryExam(ctx context.Context, userID uuid.UUID, exams []content.Exam, examCode string) (content.Exam, bool, error) {
	requested := strings.TrimSpace(examCode)
	if requested != "" {
		for _, exam := range exams {
			if exam.Code == requested {
				return exam, true, nil
			}
		}
	}
	if s.goals != nil {
		goal, err := s.goals.GetCurrentGoal(ctx, userID)
		if err != nil && !errors.Is(err, profile.ErrNotFound) {
			return content.Exam{}, false, err
		}
		if err == nil && goal != nil {
			for _, exam := range exams {
				if exam.ID == goal.ExamID {
					return exam, true, nil
				}
			}
		}
	}

	return content.Exam{}, false, nil
}

// TheoryReader собирает данные читалки темы и соседние темы каталога.
func (s *Service) TheoryReader(ctx context.Context, userID, topicID uuid.UUID, planItemID *uuid.UUID) (TheoryReaderView, error) {
	view := TheoryReaderView{
		TopicID:      topicID,
		PracticeHref: "/app/practice?topic=" + topicID.String(),
	}

	if planItemID != nil && *planItemID != uuid.Nil {
		item, _, err := s.repo.GetPlanItemForUser(ctx, s.db, *planItemID, userID)
		if err == nil && item.Kind == KindTheory {
			id := item.ID
			view.PlanItemID = &id
			view.PlanItemDone = item.Status == ItemDone
		} else if err != nil && !errors.Is(err, ErrNotFound) {
			return TheoryReaderView{}, err
		}
	}

	if s.theory == nil {
		return view, nil
	}

	material, err := s.theory.GetPublishedTheory(ctx, topicID)
	if errors.Is(err, ErrNotFound) {
		return view, nil
	}
	if err != nil {
		return TheoryReaderView{}, fmt.Errorf("получить опубликованную теорию: %w", err)
	}

	view.Available = true
	view.TopicTitle = material.TopicTitle
	view.ContentMD = material.ContentMD
	view.Version = material.Version
	view.Breadcrumbs = []ui.Crumb{
		{Title: "Кабинет", Path: "/app"},
		{Title: "Теория", Path: "/app/theory"},
	}
	for _, ancestor := range material.Ancestors {
		if strings.TrimSpace(ancestor.Title) == "" {
			continue
		}
		view.Breadcrumbs = append(view.Breadcrumbs, ui.Crumb{Title: ancestor.Title, Path: "/app/theory"})
	}
	view.Breadcrumbs = append(view.Breadcrumbs, ui.Crumb{
		Title: material.TopicTitle,
		Path:  "/app/theory/" + topicID.String(),
	})

	year, err := s.resolveExamYear(ctx, userID, material.TopicExamID)
	if errors.Is(err, ErrInsufficientContent) {
		return view, nil
	}
	if err != nil {
		return TheoryReaderView{}, err
	}
	groups, err := s.theory.ListPublishedTheory(ctx, material.TopicExamID, year.ID)
	if err != nil {
		return TheoryReaderView{}, fmt.Errorf("каталог для переходов по теории: %w", err)
	}
	entries := flattenTheoryGroups(groups)
	for index, entry := range entries {
		if entry.TopicID != topicID {
			continue
		}
		if index > 0 {
			view.Prev = &TheoryNeighborView{TopicID: entries[index-1].TopicID, Title: entries[index-1].TopicTitle}
		}
		if index+1 < len(entries) {
			view.Next = &TheoryNeighborView{TopicID: entries[index+1].TopicID, Title: entries[index+1].TopicTitle}
		}
		break
	}

	return view, nil
}

// CompleteTheoryItem идемпотентно отмечает пункт плана вида theory выполненным.
func (s *Service) CompleteTheoryItem(ctx context.Context, userID, itemID uuid.UUID) error {
	item, _, err := s.repo.GetPlanItemForUser(ctx, s.db, itemID, userID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("найти пункт плана: %w", err)
	}
	if item.Kind != KindTheory {
		return ErrNotTheoryItem
	}
	if item.Status == ItemDone {
		return nil
	}

	return s.repo.MarkItemDone(ctx, s.db, itemID, userID)
}

func flattenTheoryGroups(groups []TheoryGroup) []TheoryCatalogEntry {
	var entries []TheoryCatalogEntry
	for _, group := range groups {
		entries = append(entries, group.Entries...)
	}

	return entries
}

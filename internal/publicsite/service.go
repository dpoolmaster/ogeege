package publicsite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/grading"
	"oge-ege/internal/notify"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
	"oge-ege/internal/shared/markdown"
)

// ContentProvider — чтение опубликованного контента, которое объявляет publicsite.
type ContentProvider interface {
	GetExamByCode(ctx context.Context, code string) (*content.Exam, error)
	GetLatestPublishedExamYear(ctx context.Context, examID uuid.UUID) (*content.ExamYear, error)
	GetExamYear(ctx context.Context, id uuid.UUID) (*content.ExamYear, error)
	ListKimNumbers(ctx context.Context, filter content.KimNumberFilter) ([]content.KimNumber, error)
	GetKimNumber(ctx context.Context, id uuid.UUID) (*content.KimNumber, error)
	GetKimNumberByNumber(ctx context.Context, examYearID uuid.UUID, number int) (*content.KimNumber, error)
	ListTopics(ctx context.Context, filter content.TopicFilter) ([]content.Topic, error)
	ListTopicSubtreeIDs(ctx context.Context, topicID uuid.UUID) ([]uuid.UUID, error)
	GetTopic(ctx context.Context, id uuid.UUID) (*content.Topic, error)
	ListPublicTasks(ctx context.Context, filter content.TaskFilter) ([]content.Task, error)
	ListDemoTasks(ctx context.Context, examYearID uuid.UUID, limit int) ([]content.Task, error)
	GetTask(ctx context.Context, id uuid.UUID) (*content.Task, error)
	ListTaskAttachments(ctx context.Context, taskID uuid.UUID) ([]content.TaskAttachment, error)
	ListPublishedExams(ctx context.Context) ([]content.Exam, error)
	GetPublishedTheoryByTopicCode(ctx context.Context, examID uuid.UUID, topicCode string) (*content.PublishedTheory, error)
	ListPublishedTheory(ctx context.Context, examID, examYearID uuid.UUID) ([]content.TheoryCatalogGroup, error)
	TopicsWithPublishedTheory(ctx context.Context, examID uuid.UUID) (map[uuid.UUID]bool, error)
}

// RecipientProvider возвращает email активных администраторов.
type RecipientProvider interface {
	ListActiveAdminEmails(ctx context.Context) ([]string, error)
}

// Notifier ставит письмо в outbox.
type Notifier interface {
	Enqueue(ctx context.Context, q db.Querier, msg notify.Message) error
}

// TxManager выполняет функцию в транзакции.
type TxManager interface {
	WithTx(ctx context.Context, fn func(q db.Querier) error) error
}

// Service содержит сценарии публичного контура.
type Service struct {
	repo       Repository
	db         db.Querier
	tx         TxManager
	clock      clock.Clock
	content    ContentProvider
	recipients RecipientProvider
	notifier   Notifier
	logger     *slog.Logger
}

// NewService создаёт сервис publicsite.
func NewService(
	repo Repository,
	database db.Querier,
	tx TxManager,
	clk clock.Clock,
	contentProvider ContentProvider,
	recipients RecipientProvider,
	notifier Notifier,
	logger *slog.Logger,
) *Service {
	return &Service{
		repo:       repo,
		db:         database,
		tx:         tx,
		clock:      clk,
		content:    contentProvider,
		recipients: recipients,
		notifier:   notifier,
		logger:     logger,
	}
}

// SEOMetadata содержит метаданные публичной страницы.
type SEOMetadata struct {
	Title         string
	Description   string
	OGTitle       string
	OGDescription string
	OGImage       string
	Canonical     string
	NoIndex       bool
}

// Breadcrumb — элемент хлебных крошек.
type Breadcrumb struct {
	Title string
	Path  string
}

// Viewer — вошедший пользователь для шапки публичных страниц.
type Viewer struct {
	SignedIn bool
	Label    string
}

// HomePage — данные главной страницы.
type HomePage struct {
	Brand  string
	Viewer Viewer
	Exams  []content.Exam
	SEO    SEOMetadata
}

// LandingPage — данные лендинга трека.
type LandingPage struct {
	Brand              string
	Viewer             Viewer
	Exam               content.Exam
	Year               *content.ExamYear
	KimNumbers         []content.KimNumber
	Topics             []content.Topic
	Task               *content.Task
	TaskHTML           string
	HasPublishedTheory bool
	TheoryCatalogPath  string
	SEO                SEOMetadata
}

// TheoryExamOption — опубликованный трек для переключателя каталога теории.
type TheoryExamOption struct {
	Code  string
	Title string
}

// TheoryCatalogItemView — тема в публичном каталоге теории.
type TheoryCatalogItemView struct {
	TopicID   uuid.UUID
	TopicCode string
	Title     string
	Hierarchy []string
	KimNumber int
}

// TheoryCatalogGroupView — группа публичного каталога по номеру КИМ.
type TheoryCatalogGroupView struct {
	Title string
	Items []TheoryCatalogItemView
}

// TheoryCatalogPage — данные публичного каталога теории.
type TheoryCatalogPage struct {
	Brand       string
	Viewer      Viewer
	Exams       []TheoryExamOption
	Exam        content.Exam
	Year        *content.ExamYear
	Groups      []TheoryCatalogGroupView
	Empty       bool
	BankHref    string
	Breadcrumbs []Breadcrumb
	SEO         SEOMetadata
}

// TheoryTOCItem — пункт оглавления публичной читалки.
type TheoryTOCItem struct {
	ID    string
	Title string
	Level int
}

// TheoryNeighborView — соседняя тема для перехода в публичной читалке.
type TheoryNeighborView struct {
	TopicID   uuid.UUID
	TopicCode string
	Title     string
	Href      string
}

// TheoryReaderPage — данные публичной читалки теории.
type TheoryReaderPage struct {
	Brand        string
	Viewer       Viewer
	Exam         content.Exam
	Topic        content.Topic
	ContentHTML  string
	TOC          []TheoryTOCItem
	Breadcrumbs  []Breadcrumb
	Prev         *TheoryNeighborView
	Next         *TheoryNeighborView
	PracticeHref string
	SEO          SEOMetadata
}

// BankFilter — фильтр публичного банка.
type BankFilter struct {
	ExamCode  string
	KimNumber int
	TopicID   *uuid.UUID
	Cursor    uuid.UUID
	Limit     int
}

// BankPage — данные страницы банка.
type BankPage struct {
	Brand      string
	Viewer     Viewer
	Exams      []content.Exam
	Exam       *content.Exam
	Year       *content.ExamYear
	Tasks      []content.Task
	KimNumbers []content.KimNumber
	Topics     []content.Topic
	// FilterTopics — дерево трека для фильтра «Тема»; пусто, пока трек не выбран.
	FilterTopics []content.Topic
	NextCursor   uuid.UUID
	HasNext      bool
	Filter       BankFilter
	SEO          SEOMetadata
}

// TaskPage — данные карточки задания.
type TaskPage struct {
	Brand         string
	Viewer        Viewer
	Task          content.Task
	StatementHTML string
	Topic         *content.Topic
	Attachments   []content.TaskAttachment
	Result        *CheckResult
	AnswerError   string
	SEO           SEOMetadata
}

// CheckResult — результат проверки ответа.
type CheckResult struct {
	Correct               bool
	Reason                grading.Reason
	CorrectAnswer         string
	Explanation           string
	ReferenceSolutionHTML string
}

// DemoStart — данные запуска демо-диагностики.
type DemoStart struct {
	Year  content.ExamYear
	Tasks []content.Task
}

// DemoStep — состояние одного шага демо-диагностики.
type DemoStep struct {
	Step     int
	Total    int
	Year     *content.ExamYear
	Task     content.Task
	TaskHTML string
	TaskIDs  []uuid.UUID
	Answers  map[uuid.UUID]string
	Filled   int
}

// TopicResult — разбивка результата демо по теме.
type TopicResult struct {
	Title   string
	Total   int
	Correct int
}

// DemoResult — результат демо-диагностики.
type DemoResult struct {
	Total   int
	Correct int
	Topics  []TopicResult
}

// ArticleView — данные страницы статьи.
type ArticleView struct {
	Brand       string
	Viewer      Viewer
	Article     Article
	ContentHTML string
	SEO         SEOMetadata
	Breadcrumbs []Breadcrumb
}

// SitemapEntry — адрес для sitemap.
type SitemapEntry struct {
	Loc     string
	LastMod time.Time
}

// Home возвращает данные главной страницы.
func (s *Service) Home(ctx context.Context) (*HomePage, error) {
	exams, err := s.content.ListPublishedExams(ctx)
	if err != nil {
		return nil, err
	}

	return &HomePage{
		Exams: exams,
		SEO:   s.seoFor(ctx, "/", "Подготовка к ОГЭ и ЕГЭ", "Публичный банк заданий, демо-диагностика и разборы."),
	}, nil
}

// Landing собирает лендинг опубликованного трека.
func (s *Service) Landing(ctx context.Context, code string) (*LandingPage, error) {
	exam, err := s.publishedExam(ctx, code)
	if err != nil {
		return nil, err
	}

	var year *content.ExamYear
	latest, err := s.content.GetLatestPublishedExamYear(ctx, exam.ID)
	if err == nil {
		year = latest
	} else if !errors.Is(err, content.ErrNotFound) {
		return nil, err
	}

	page := &LandingPage{Exam: *exam, Year: year}
	if year != nil {
		page.KimNumbers, err = s.content.ListKimNumbers(ctx, content.KimNumberFilter{
			ExamYearID: &year.ID,
			Limit:      200,
		})
		if err != nil {
			return nil, err
		}
	}

	topics, err := s.listAllTopics(ctx, exam.ID)
	if err != nil {
		return nil, err
	}
	page.Topics = landingTopics(topics)

	task, err := s.landingTask(ctx, exam.ID, page.KimNumbers)
	if err != nil {
		return nil, err
	}
	if task != nil {
		page.Task = task
		page.TaskHTML, err = markdown.Render(task.StatementMD)
		if err != nil {
			return nil, fmt.Errorf("отрендерить задание лендинга: %w", err)
		}
		page.TaskHTML = sanitizeTaskImagesHTML(page.TaskHTML, "Изображение к заданию")
	}

	hasTheory, err := s.content.TopicsWithPublishedTheory(ctx, exam.ID)
	if err != nil {
		return nil, err
	}
	page.HasPublishedTheory = len(hasTheory) > 0
	if page.HasPublishedTheory {
		page.TheoryCatalogPath = "/theory/" + exam.Code
	}
	page.SEO = s.seoFor(ctx, "/tracks/"+exam.Code, exam.Title, "Подготовка к экзамену: структура, темы и демо-диагностика.")

	return page, nil
}

const topicPageLimit = 200

// listAllTopics читает дерево тем трека по курсору, чтобы список не обрывался
// на одной странице API.
func (s *Service) listAllTopics(ctx context.Context, examID uuid.UUID) ([]content.Topic, error) {
	var (
		result []content.Topic
		cursor uuid.UUID
	)
	for {
		page, err := s.content.ListTopics(ctx, content.TopicFilter{
			ExamID: &examID,
			Cursor: cursor,
			Limit:  topicPageLimit,
		})
		if err != nil {
			return nil, err
		}
		result = append(result, page...)
		if len(page) < topicPageLimit {
			return result, nil
		}
		cursor = page[len(page)-1].ID
	}
}

// landingTopics оставляет разделы и крупные темы, не перечисляя подтемы.
func landingTopics(topics []content.Topic) []content.Topic {
	result := make([]content.Topic, 0, len(topics))
	for _, topic := range topics {
		if topic.NodeType == content.NodeSubtopic {
			continue
		}
		result = append(result, topic)
	}

	return orderTopicTree(result)
}

// orderTopicTree выстраивает темы в порядке дерева: раздел, его крупные темы
// и подтемы, внутри уровня — по order_index и коду.
func orderTopicTree(topics []content.Topic) []content.Topic {
	byID := make(map[uuid.UUID]content.Topic, len(topics))
	for _, topic := range topics {
		byID[topic.ID] = topic
	}
	children := make(map[uuid.UUID][]content.Topic, len(topics))
	roots := make([]content.Topic, 0, len(topics))
	for _, topic := range topics {
		if topic.ParentID != nil {
			if _, ok := byID[*topic.ParentID]; ok {
				children[*topic.ParentID] = append(children[*topic.ParentID], topic)
				continue
			}
		}
		roots = append(roots, topic)
	}

	sortTopics := func(list []content.Topic) {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].OrderIndex != list[j].OrderIndex {
				return list[i].OrderIndex < list[j].OrderIndex
			}

			return list[i].Code < list[j].Code
		})
	}

	result := make([]content.Topic, 0, len(topics))
	var visit func(topic content.Topic)
	visit = func(topic content.Topic) {
		result = append(result, topic)
		nested := children[topic.ID]
		sortTopics(nested)
		for _, child := range nested {
			visit(child)
		}
	}
	sortTopics(roots)
	for _, root := range roots {
		visit(root)
	}

	return result
}

// hasTopic сообщает, входит ли тема в загруженное дерево трека.
func hasTopic(topics []content.Topic, id uuid.UUID) bool {
	for _, topic := range topics {
		if topic.ID == id {
			return true
		}
	}

	return false
}

// topicOptionLabel добавляет отступ по уровню дерева.
func topicOptionLabel(topic content.Topic) string {
	prefix := ""
	switch topic.NodeType {
	case content.NodeTopic:
		prefix = "— "
	case content.NodeSubtopic:
		prefix = "—— "
	}

	return prefix + topic.Code + ". " + topic.Title
}

// landingTask выбирает первое опубликованное задание трека с автоматической проверкой.
func (s *Service) landingTask(ctx context.Context, examID uuid.UUID, kimNumbers []content.KimNumber) (*content.Task, error) {
	tasks, err := s.content.ListPublicTasks(ctx, content.TaskFilter{
		ExamID:               &examID,
		Kinds:                supportedKinds(),
		ExcludePublishedMock: true,
		Limit:                200,
	})
	if err != nil {
		return nil, err
	}

	numbers := make(map[uuid.UUID]int, len(kimNumbers))
	for _, kim := range kimNumbers {
		numbers[kim.ID] = kim.Number
	}

	candidates := make([]content.Task, 0, len(tasks))
	for _, task := range tasks {
		if task.Status != content.StatusPublished || !task.IsPublic {
			continue
		}
		kind, err := answerKind(task.AnswerSpec)
		if err != nil || !grading.SupportsPublic(kind) {
			continue
		}
		if _, ok := numbers[task.KimNumberID]; !ok {
			kim, err := s.content.GetKimNumber(ctx, task.KimNumberID)
			if err == nil {
				numbers[kim.ID] = kim.Number
			} else if !errors.Is(err, content.ErrNotFound) {
				return nil, err
			} else {
				numbers[task.KimNumberID] = math.MaxInt
			}
		}
		candidates = append(candidates, task)
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := numbers[candidates[i].KimNumberID], numbers[candidates[j].KimNumberID]
		if left != right {
			return left < right
		}

		return candidates[i].ID.String() < candidates[j].ID.String()
	})

	return &candidates[0], nil
}

// TheoryCatalog собирает публичный каталог опубликованной теории трека.
func (s *Service) TheoryCatalog(ctx context.Context, examCode string) (*TheoryCatalogPage, error) {
	exam, err := s.publishedExam(ctx, examCode)
	if err != nil {
		return nil, err
	}

	exams, err := s.content.ListPublishedExams(ctx)
	if err != nil {
		return nil, err
	}
	page := &TheoryCatalogPage{
		Exam:  *exam,
		Exams: make([]TheoryExamOption, 0, len(exams)),
		Breadcrumbs: []Breadcrumb{
			{Title: "Главная", Path: "/"},
			{Title: exam.Title, Path: "/tracks/" + exam.Code},
			{Title: "Теория", Path: "/theory/" + exam.Code},
		},
	}
	for _, item := range exams {
		page.Exams = append(page.Exams, TheoryExamOption{Code: item.Code, Title: item.Title})
	}

	var year *content.ExamYear
	latest, err := s.content.GetLatestPublishedExamYear(ctx, exam.ID)
	if err == nil {
		year = latest
	} else if !errors.Is(err, content.ErrNotFound) {
		return nil, err
	}
	page.Year = year

	yearID := uuid.Nil
	if year != nil {
		yearID = year.ID
	}
	groups, err := s.content.ListPublishedTheory(ctx, exam.ID, yearID)
	if err != nil {
		return nil, err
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
			groupView.Title = "Номер КИМ " + intString(group.KimNumber)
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
				TopicCode: entry.TopicCode,
				Title:     entry.TopicTitle,
				Hierarchy: hierarchy,
				KimNumber: entry.KimNumber,
			})
		}
		page.Groups = append(page.Groups, groupView)
	}
	if len(page.Groups) == 0 {
		page.Empty = true
	}
	page.BankHref = "/bank?exam=" + url.QueryEscape(exam.Code)

	path := "/theory/" + exam.Code
	page.SEO = s.seoFor(ctx, path, "Теория: "+exam.Title,
		"Опубликованная теория по темам и номерам КИМ: "+exam.Title+".")
	if page.Empty {
		page.SEO.NoIndex = true
	}

	return page, nil
}

// TheoryReader собирает публичную читалку опубликованной теории по коду темы.
func (s *Service) TheoryReader(ctx context.Context, examCode, topicCode string) (*TheoryReaderPage, error) {
	exam, err := s.publishedExam(ctx, examCode)
	if err != nil {
		return nil, err
	}

	published, err := s.content.GetPublishedTheoryByTopicCode(ctx, exam.ID, strings.TrimSpace(topicCode))
	if errors.Is(err, content.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	document, err := markdown.RenderDocument(published.Theory.ContentMD)
	if err != nil {
		return nil, fmt.Errorf("отрендерить публичную теорию: %w", err)
	}
	toc := make([]TheoryTOCItem, 0, len(document.Headings))
	for _, heading := range document.Headings {
		toc = append(toc, TheoryTOCItem{ID: heading.ID, Title: heading.Title, Level: heading.Level})
	}

	path := "/theory/" + exam.Code + "/" + published.Topic.Code
	description := strings.TrimSpace(published.Topic.Description)
	if description == "" {
		description = plainExcerpt(published.Theory.ContentMD, 160)
	}
	if description == "" {
		description = "Теория по теме «" + published.Topic.Title + "» для трека " + exam.Title + "."
	}
	seo := s.seoFor(ctx, path, published.Topic.Title+" — "+exam.Title, description)
	seo.Canonical = path

	breadcrumbs := []Breadcrumb{
		{Title: "Главная", Path: "/"},
		{Title: exam.Title, Path: "/tracks/" + exam.Code},
		{Title: "Теория", Path: "/theory/" + exam.Code},
	}
	for _, ancestor := range published.Ancestors {
		if strings.TrimSpace(ancestor.Title) == "" {
			continue
		}
		breadcrumbs = append(breadcrumbs, Breadcrumb{Title: ancestor.Title, Path: "/theory/" + exam.Code})
	}
	breadcrumbs = append(breadcrumbs, Breadcrumb{Title: published.Topic.Title, Path: path})

	prev, next, err := s.theoryNeighbors(ctx, exam, published.Topic.ID)
	if err != nil {
		return nil, err
	}

	return &TheoryReaderPage{
		Exam:         *exam,
		Topic:        published.Topic,
		ContentHTML:  document.HTML,
		TOC:          toc,
		Breadcrumbs:  breadcrumbs,
		Prev:         prev,
		Next:         next,
		PracticeHref: "/bank?exam=" + url.QueryEscape(exam.Code) + "&topic=" + published.Topic.ID.String(),
		SEO:          seo,
	}, nil
}

func (s *Service) theoryNeighbors(ctx context.Context, exam *content.Exam, topicID uuid.UUID) (*TheoryNeighborView, *TheoryNeighborView, error) {
	var yearID uuid.UUID
	year, err := s.content.GetLatestPublishedExamYear(ctx, exam.ID)
	if err == nil {
		yearID = year.ID
	} else if !errors.Is(err, content.ErrNotFound) {
		return nil, nil, err
	}

	groups, err := s.content.ListPublishedTheory(ctx, exam.ID, yearID)
	if err != nil {
		return nil, nil, err
	}

	var entries []content.TheoryCatalogEntry
	for _, group := range groups {
		entries = append(entries, group.Entries...)
	}

	var prev, next *TheoryNeighborView
	for index, entry := range entries {
		if entry.TopicID != topicID {
			continue
		}
		if index > 0 {
			prev = theoryNeighbor(exam.Code, entries[index-1])
		}
		if index+1 < len(entries) {
			next = theoryNeighbor(exam.Code, entries[index+1])
		}
		break
	}

	return prev, next, nil
}

func theoryNeighbor(examCode string, entry content.TheoryCatalogEntry) *TheoryNeighborView {
	return &TheoryNeighborView{
		TopicID:   entry.TopicID,
		TopicCode: entry.TopicCode,
		Title:     entry.TopicTitle,
		Href:      "/theory/" + examCode + "/" + entry.TopicCode,
	}
}

// Bank возвращает страницу публичного банка заданий.
func (s *Service) Bank(ctx context.Context, filter BankFilter) (*BankPage, error) {
	limit := normalizeLimit(filter.Limit)
	page := &BankPage{Filter: filter}
	emptyKim := false

	exams, err := s.content.ListPublishedExams(ctx)
	if err != nil {
		return nil, err
	}
	page.Exams = exams

	taskFilter := content.TaskFilter{
		Cursor: filter.Cursor,
		Limit:  limit,
		Kinds:  supportedKinds(),
	}

	if strings.TrimSpace(filter.ExamCode) != "" {
		exam, err := s.publishedExam(ctx, filter.ExamCode)
		if err != nil {
			return nil, err
		}
		page.Exam = exam
		taskFilter.ExamID = &exam.ID

		year, err := s.content.GetLatestPublishedExamYear(ctx, exam.ID)
		if err == nil {
			page.Year = year
		} else if !errors.Is(err, content.ErrNotFound) {
			return nil, err
		}

		if page.Year != nil {
			page.KimNumbers, err = s.content.ListKimNumbers(ctx, content.KimNumberFilter{
				ExamYearID: &page.Year.ID,
				Limit:      200,
			})
			if err != nil {
				return nil, err
			}
		}

		page.Topics, err = s.listAllTopics(ctx, exam.ID)
		if err != nil {
			return nil, err
		}
		page.FilterTopics = orderTopicTree(page.Topics)

		// Тема из прежнего трека не должна обнулять выдачу после смены фильтра.
		if filter.TopicID != nil && !hasTopic(page.Topics, *filter.TopicID) {
			filter.TopicID = nil
			page.Filter.TopicID = nil
		}

		if filter.KimNumber > 0 && page.Year != nil {
			kim, err := s.content.GetKimNumberByNumber(ctx, page.Year.ID, filter.KimNumber)
			switch {
			case errors.Is(err, content.ErrNotFound):
				// Неизвестный номер КИМ сохраняем в фильтре и показываем
				// пустое состояние, а не отдаём 404 посреди страницы.
				emptyKim = true
			case err != nil:
				return nil, err
			default:
				taskFilter.KimNumberID = &kim.ID
			}
		}
	}

	if filter.TopicID != nil {
		subtree, err := s.content.ListTopicSubtreeIDs(ctx, *filter.TopicID)
		if err != nil {
			return nil, err
		}
		if len(subtree) == 0 {
			return nil, ErrNotFound
		}
		taskFilter.TopicIDs = subtree
	}

	if !emptyKim {
		tasks, err := s.content.ListPublicTasks(ctx, taskFilter)
		if err != nil {
			return nil, err
		}
		page.Tasks = tasks
		if len(tasks) == limit {
			page.NextCursor = tasks[len(tasks)-1].ID
			page.HasNext = true
		}
		if err := s.resolveTaskRefs(ctx, page); err != nil {
			return nil, err
		}
	}

	title := "Открытый банк заданий"
	if page.Exam != nil {
		title = "Банк заданий: " + page.Exam.Title
	}
	page.SEO = s.seoFor(ctx, "/bank", title, "Открытый банк заданий с автоматической проверкой ответа.")

	return page, nil
}

// resolveTaskRefs дополняет номера КИМ и темы заданиями без фильтра по треку.
func (s *Service) resolveTaskRefs(ctx context.Context, page *BankPage) error {
	knownKim := make(map[uuid.UUID]bool, len(page.KimNumbers))
	for _, kim := range page.KimNumbers {
		knownKim[kim.ID] = true
	}
	knownTopic := make(map[uuid.UUID]bool, len(page.Topics))
	knownTopicTitle := make(map[string]bool, len(page.Topics))
	for _, topic := range page.Topics {
		knownTopic[topic.ID] = true
		knownTopicTitle[topic.Title] = true
	}

	for _, task := range page.Tasks {
		if !knownKim[task.KimNumberID] {
			knownKim[task.KimNumberID] = true
			kim, err := s.content.GetKimNumber(ctx, task.KimNumberID)
			if err != nil {
				if !errors.Is(err, content.ErrNotFound) {
					return err
				}
			} else {
				page.KimNumbers = append(page.KimNumbers, *kim)
			}
		}
		if task.TopicID != nil && !knownTopic[*task.TopicID] {
			knownTopic[*task.TopicID] = true
			topic, err := s.content.GetTopic(ctx, *task.TopicID)
			if err != nil {
				if !errors.Is(err, content.ErrNotFound) {
					return err
				}
			} else if !knownTopicTitle[topic.Title] {
				knownTopicTitle[topic.Title] = true
				page.Topics = append(page.Topics, *topic)
			}
		}
	}

	return nil
}

// Task возвращает карточку опубликованного публичного задания.
func (s *Service) Task(ctx context.Context, taskID uuid.UUID) (*TaskPage, error) {
	task, err := s.publicTask(ctx, taskID)
	if err != nil {
		return nil, err
	}

	statementHTML, err := markdown.Render(task.StatementMD)
	if err != nil {
		return nil, err
	}
	page := &TaskPage{Task: *task}
	page.Attachments, err = s.content.ListTaskAttachments(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	if task.TopicID != nil {
		topic, err := s.content.GetTopic(ctx, *task.TopicID)
		if err == nil {
			page.Topic = topic
		} else if !errors.Is(err, content.ErrNotFound) {
			return nil, err
		}
	}
	page.StatementHTML = sanitizeTaskImagesHTML(statementHTML, taskImageFallback(page.Topic))
	page.SEO = s.seoFor(ctx, "/bank/"+task.ID.String(), "Задание банка", "Задание открытого банка с проверкой ответа.")

	return page, nil
}

// CheckTask проверяет ответ на задание банка без сохранения результата.
func (s *Service) CheckTask(ctx context.Context, taskID uuid.UUID, answer string) (*CheckResult, error) {
	if strings.TrimSpace(answer) == "" {
		return nil, ErrEmptyAnswer
	}

	task, err := s.publicTask(ctx, taskID)
	if err != nil {
		return nil, err
	}

	kind, err := answerKind(task.AnswerSpec)
	if err != nil {
		return nil, ErrUnsupported
	}
	if !grading.SupportsPublic(kind) {
		return nil, ErrUnsupported
	}

	result, err := grading.Check(task.AnswerSpec, answer)
	if err != nil {
		return nil, fmt.Errorf("проверить ответ: %w", err)
	}

	explanation := "Правильный ответ: " + task.AnswerDisplay
	topicTitle := ""
	if task.TopicID != nil {
		if topic, err := s.content.GetTopic(ctx, *task.TopicID); err == nil {
			explanation += ". Тема: " + topic.Title
			topicTitle = topic.Title
		}
	}
	referenceHTML := ""
	if strings.TrimSpace(task.ReferenceSolutionMD) != "" {
		rendered, err := markdown.Render(task.ReferenceSolutionMD)
		if err != nil {
			return nil, fmt.Errorf("отрендерить эталонное решение: %w", err)
		}
		fallback := "Изображение к эталонному решению"
		if strings.TrimSpace(topicTitle) != "" {
			fallback = "Изображение к эталонному решению по теме «" + strings.TrimSpace(topicTitle) + "»"
		}
		referenceHTML = sanitizeTaskImagesHTML(rendered, fallback)
	}

	return &CheckResult{
		Correct:               result.Correct,
		Reason:                result.Reason,
		CorrectAnswer:         task.AnswerDisplay,
		Explanation:           explanation,
		ReferenceSolutionHTML: referenceHTML,
	}, nil
}

// StartDemo запускает демо-диагностику по опубликованному треку.
func (s *Service) StartDemo(ctx context.Context, examCode string) (*DemoStart, error) {
	exam, err := s.publishedExam(ctx, examCode)
	if err != nil {
		return nil, err
	}

	year, err := s.content.GetLatestPublishedExamYear(ctx, exam.ID)
	if err != nil {
		if errors.Is(err, content.ErrNotFound) {
			return nil, ErrInsufficient
		}
		return nil, err
	}

	tasks, err := s.content.ListDemoTasks(ctx, year.ID, 7)
	if err != nil {
		if errors.Is(err, content.ErrInsufficient) {
			return nil, ErrInsufficient
		}
		return nil, err
	}

	return &DemoStart{
		Year:  *year,
		Tasks: tasks,
	}, nil
}

// DemoStep возвращает состояние одного шага демо-диагностики.
// Ответы вне подписанного токена отбрасываются, шаг ограничивается диапазоном.
func (s *Service) DemoStep(ctx context.Context, payload *DemoPayload, answers map[uuid.UUID]string, step int) (*DemoStep, error) {
	if payload == nil || len(payload.TaskIDs) == 0 {
		return nil, ErrInvalidSession
	}

	total := len(payload.TaskIDs)
	if step < 1 {
		step = 1
	}
	if step > total {
		step = total
	}

	filtered := make(map[uuid.UUID]string, total)
	filled := 0
	for _, taskID := range payload.TaskIDs {
		value := strings.TrimSpace(answers[taskID])
		filtered[taskID] = value
		if value != "" {
			filled++
		}
	}

	task, err := s.publicTask(ctx, payload.TaskIDs[step-1])
	if err != nil {
		return nil, ErrInvalidSession
	}
	taskHTML, err := markdown.Render(task.StatementMD)
	if err != nil {
		return nil, fmt.Errorf("отрендерить задание демо: %w", err)
	}
	taskHTML = sanitizeTaskImagesHTML(taskHTML, "Изображение к заданию")

	year, err := s.content.GetExamYear(ctx, payload.ExamYearID)
	if err != nil {
		year = nil
	}

	return &DemoStep{
		Step:     step,
		Total:    total,
		Year:     year,
		Task:     *task,
		TaskHTML: taskHTML,
		TaskIDs:  append([]uuid.UUID(nil), payload.TaskIDs...),
		Answers:  filtered,
		Filled:   filled,
	}, nil
}

// CheckDemo проверяет ответы демо-диагностики по подписанной сессии.
func (s *Service) CheckDemo(ctx context.Context, payload *DemoPayload, answers map[uuid.UUID]string) (*DemoResult, error) {
	if payload == nil || len(payload.TaskIDs) == 0 {
		return nil, ErrInvalidSession
	}

	result := &DemoResult{Total: len(payload.TaskIDs)}
	byTopic := make(map[string]*TopicResult)
	order := make([]string, 0)

	for _, taskID := range payload.TaskIDs {
		task, err := s.publicTask(ctx, taskID)
		if err != nil {
			return nil, ErrInvalidSession
		}

		kind, err := answerKind(task.AnswerSpec)
		if err != nil || !grading.SupportsPublic(kind) {
			return nil, ErrInvalidSession
		}

		checked, err := grading.Check(task.AnswerSpec, answers[taskID])
		if err != nil {
			return nil, ErrInvalidSession
		}

		title := "Без темы"
		if task.TopicID != nil {
			if topic, err := s.content.GetTopic(ctx, *task.TopicID); err == nil {
				title = topic.Title
			}
		}

		item, ok := byTopic[title]
		if !ok {
			item = &TopicResult{Title: title}
			byTopic[title] = item
			order = append(order, title)
		}
		item.Total++
		if checked.Correct {
			item.Correct++
			result.Correct++
		}
	}

	for _, title := range order {
		result.Topics = append(result.Topics, *byTopic[title])
	}

	return result, nil
}

// Articles возвращает опубликованные статьи.
func (s *Service) Articles(ctx context.Context, cursor *time.Time, limit int) ([]Article, error) {
	return s.repo.ListPublishedArticles(ctx, s.db, cursor, normalizeLimit(limit))
}

// Article возвращает опубликованную статью по slug.
func (s *Service) Article(ctx context.Context, slug string) (*ArticleView, error) {
	article, err := s.repo.GetArticleBySlug(ctx, s.db, strings.TrimSpace(slug))
	if err != nil {
		return nil, err
	}
	if article.Status != ArticlePublished || article.PublishedAt == nil {
		return nil, ErrNotFound
	}

	html, err := markdown.Render(article.ContentMD)
	if err != nil {
		return nil, err
	}

	path := "/articles/" + article.Slug
	seo := SEOMetadata{
		Title:         article.Title,
		Description:   article.Excerpt,
		OGTitle:       article.Title,
		OGDescription: article.Excerpt,
		Canonical:     path,
	}
	if page, err := s.repo.GetSEOPageByPath(ctx, s.db, path); err == nil {
		seo = mergeSEO(seo, page)
	}

	return &ArticleView{
		Article:     *article,
		ContentHTML: html,
		SEO:         seo,
		Breadcrumbs: []Breadcrumb{
			{Title: "Главная", Path: "/"},
			{Title: "Статьи", Path: "/articles"},
			{Title: article.Title, Path: path},
		},
	}, nil
}

// SubmitLead валидирует и сохраняет заявку, затем ставит уведомления администраторам.
func (s *Service) SubmitLead(ctx context.Context, in LeadInput) error {
	if strings.TrimSpace(in.Website) != "" {
		return nil
	}

	name := strings.TrimSpace(in.Name)
	if len([]rune(name)) < 2 || len([]rune(name)) > 100 {
		return invalid("name", "имя должно быть от 2 до 100 символов")
	}
	contact := strings.TrimSpace(in.Contact)
	if !validContact(contact) {
		return invalid("contact", "укажите корректный email или телефон")
	}
	comment := strings.TrimSpace(in.Comment)
	if len([]rune(comment)) > 2000 {
		return invalid("comment", "комментарий не должен превышать 2000 символов")
	}
	source := strings.TrimSpace(in.Source)
	if len([]rune(source)) > 100 {
		return invalid("source", "источник не должен превышать 100 символов")
	}

	id, err := ids.New()
	if err != nil {
		return err
	}
	lead := &Lead{
		ID:        id,
		Name:      name,
		Contact:   contact,
		Comment:   comment,
		Source:    source,
		Status:    LeadNew,
		CreatedAt: s.clock.Now(),
	}

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		return s.repo.CreateLead(ctx, q, lead)
	}); err != nil {
		return err
	}

	s.notifyAdmins(ctx, lead)

	return nil
}

func (s *Service) notifyAdmins(ctx context.Context, lead *Lead) {
	recipients, err := s.recipients.ListActiveAdminEmails(ctx)
	if err != nil {
		s.logger.Error("не удалось получить получателей уведомления о заявке", "lead_id", lead.ID, "error", err)
		return
	}
	if len(recipients) == 0 {
		s.logger.Warn("нет активных администраторов для уведомления о заявке", "lead_id", lead.ID)
		return
	}

	for _, recipient := range recipients {
		msg := notify.Message{
			Channel:   notify.ChannelEmail,
			Recipient: recipient,
			Template:  notify.TemplateCodeLeadNotification,
			Payload: map[string]any{
				"name":    lead.Name,
				"contact": lead.Contact,
				"comment": lead.Comment,
				"source":  lead.Source,
			},
			DedupKey: fmt.Sprintf("lead:%s:%s", lead.ID, recipient),
		}
		if err := s.notifier.Enqueue(ctx, s.db, msg); err != nil {
			s.logger.Error("не удалось поставить уведомление о заявке", "lead_id", lead.ID, "error", err)
		}
	}
}

// Sitemap собирает канонические публичные адреса.
func (s *Service) Sitemap(ctx context.Context) ([]SitemapEntry, error) {
	seen := make(map[string]struct{})
	var entries []SitemapEntry
	add := func(loc string, lastMod time.Time) {
		loc = strings.TrimSpace(loc)
		if loc == "" || !strings.HasPrefix(loc, "/") || strings.HasPrefix(loc, "//") {
			return
		}
		if _, ok := seen[loc]; ok {
			return
		}
		seen[loc] = struct{}{}
		entries = append(entries, SitemapEntry{Loc: loc, LastMod: lastMod})
	}

	exams, err := s.content.ListPublishedExams(ctx)
	if err != nil {
		return nil, err
	}
	for _, exam := range exams {
		add("/tracks/"+exam.Code, exam.UpdatedAt)

		var yearID uuid.UUID
		year, err := s.content.GetLatestPublishedExamYear(ctx, exam.ID)
		if err == nil {
			yearID = year.ID
		} else if !errors.Is(err, content.ErrNotFound) {
			return nil, err
		}
		groups, err := s.content.ListPublishedTheory(ctx, exam.ID, yearID)
		if err != nil {
			return nil, err
		}

		var entries []content.TheoryCatalogEntry
		for _, group := range groups {
			entries = append(entries, group.Entries...)
		}
		if len(entries) == 0 {
			continue
		}

		var lastMod time.Time
		for _, entry := range entries {
			if entry.UpdatedAt.After(lastMod) {
				lastMod = entry.UpdatedAt
			}
		}
		add("/theory/"+exam.Code, lastMod)
		for _, entry := range entries {
			add("/theory/"+exam.Code+"/"+entry.TopicCode, entry.UpdatedAt)
		}
	}

	pages, err := s.repo.ListSEOPages(ctx, s.db)
	if err != nil {
		return nil, err
	}
	for _, page := range pages {
		path := page.CanonicalPath
		if path == "" {
			path = page.Path
		}
		add(path, page.UpdatedAt)
	}

	cursor := (*time.Time)(nil)
	for {
		articles, err := s.repo.ListPublishedArticles(ctx, s.db, cursor, 50)
		if err != nil {
			return nil, err
		}
		for _, article := range articles {
			lastMod := article.UpdatedAt
			if article.PublishedAt != nil {
				lastMod = *article.PublishedAt
			}
			add("/articles/"+article.Slug, lastMod)
		}
		if len(articles) < 50 {
			break
		}
		last := articles[len(articles)-1]
		if last.PublishedAt == nil {
			break
		}
		cursor = last.PublishedAt
	}

	return entries, nil
}

// ResolveRedirect возвращает безопасный SEO-редирект.
func (s *Service) ResolveRedirect(ctx context.Context, path string) (*Redirect, error) {
	redirect, err := s.repo.GetRedirectByFromPath(ctx, s.db, path)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(redirect.ToPath, "/") || strings.HasPrefix(redirect.ToPath, "//") {
		return nil, ErrInvalidRedirect
	}
	switch redirect.StatusCode {
	case 301, 302, 307, 308:
	default:
		redirect.StatusCode = 301
	}

	return redirect, nil
}

// UpsertArticle сохраняет статью для seed.
func (s *Service) UpsertArticle(ctx context.Context, in ArticleInput) (*Article, error) {
	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		return nil, invalid("slug", "slug обязателен")
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, invalid("title", "заголовок обязателен")
	}
	if strings.TrimSpace(in.ContentMD) == "" {
		return nil, invalid("content_md", "содержимое обязательно")
	}

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	article := &Article{
		ID:          id,
		Slug:        slug,
		Title:       title,
		Excerpt:     strings.TrimSpace(in.Excerpt),
		ContentMD:   in.ContentMD,
		Status:      in.Status,
		PublishedAt: in.PublishedAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if article.Status == "" {
		article.Status = ArticleDraft
	}
	if article.Status == ArticlePublished && article.PublishedAt == nil {
		article.PublishedAt = &now
	}

	if err := s.repo.UpsertArticle(ctx, s.db, article); err != nil {
		return nil, err
	}

	return article, nil
}

// UpsertSEOPage сохраняет метаданные страницы для seed.
func (s *Service) UpsertSEOPage(ctx context.Context, in SEOPageInput) error {
	if !strings.HasPrefix(in.Path, "/") || strings.HasPrefix(in.Path, "//") {
		return invalid("path", "путь должен начинаться с /")
	}
	if strings.TrimSpace(in.Title) == "" {
		return invalid("title", "заголовок обязателен")
	}
	id, err := ids.New()
	if err != nil {
		return err
	}
	now := s.clock.Now()

	return s.repo.UpsertSEOPage(ctx, s.db, &SEOPage{
		ID:            id,
		Path:          in.Path,
		Title:         strings.TrimSpace(in.Title),
		Description:   strings.TrimSpace(in.Description),
		OGTitle:       strings.TrimSpace(in.OGTitle),
		OGDescription: strings.TrimSpace(in.OGDescription),
		OGImage:       strings.TrimSpace(in.OGImage),
		CanonicalPath: strings.TrimSpace(in.CanonicalPath),
		NoIndex:       in.NoIndex,
		CreatedAt:     now,
		UpdatedAt:     now,
	})
}

// UpsertRedirect сохраняет SEO-редирект для seed.
func (s *Service) UpsertRedirect(ctx context.Context, in RedirectInput) error {
	if !strings.HasPrefix(in.FromPath, "/") || strings.HasPrefix(in.FromPath, "//") {
		return invalid("from_path", "исходный путь должен начинаться с /")
	}
	if !strings.HasPrefix(in.ToPath, "/") || strings.HasPrefix(in.ToPath, "//") {
		return invalid("to_path", "целевой путь должен начинаться с / и не с //")
	}
	status := in.StatusCode
	if status == 0 {
		status = 301
	}
	switch status {
	case 301, 302, 307, 308:
	default:
		return invalid("status_code", "неподдерживаемый код перенаправления")
	}
	id, err := ids.New()
	if err != nil {
		return err
	}

	return s.repo.UpsertRedirect(ctx, s.db, &Redirect{
		ID:         id,
		FromPath:   in.FromPath,
		ToPath:     in.ToPath,
		StatusCode: status,
		CreatedAt:  s.clock.Now(),
	})
}

func (s *Service) publishedExam(ctx context.Context, code string) (*content.Exam, error) {
	exam, err := s.content.GetExamByCode(ctx, strings.TrimSpace(code))
	if err != nil {
		if errors.Is(err, content.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if exam.Status != content.StatusPublished {
		return nil, ErrNotFound
	}

	return exam, nil
}

func (s *Service) publicTask(ctx context.Context, taskID uuid.UUID) (*content.Task, error) {
	task, err := s.content.GetTask(ctx, taskID)
	if err != nil {
		if errors.Is(err, content.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if task.Status != content.StatusPublished || !task.IsPublic {
		return nil, ErrNotFound
	}
	kind, err := answerKind(task.AnswerSpec)
	if err != nil || !grading.SupportsPublic(kind) {
		return nil, ErrUnsupported
	}

	return task, nil
}

func (s *Service) seoFor(ctx context.Context, path, title, description string) SEOMetadata {
	seo := SEOMetadata{
		Title:         title,
		Description:   description,
		OGTitle:       title,
		OGDescription: description,
		Canonical:     path,
	}
	page, err := s.repo.GetSEOPageByPath(ctx, s.db, path)
	if err != nil {
		return seo
	}

	return mergeSEO(seo, page)
}

func mergeSEO(base SEOMetadata, page *SEOPage) SEOMetadata {
	if page.Title != "" {
		base.Title = page.Title
	}
	if page.Description != "" {
		base.Description = page.Description
	}
	if page.OGTitle != "" {
		base.OGTitle = page.OGTitle
	} else {
		base.OGTitle = base.Title
	}
	if page.OGDescription != "" {
		base.OGDescription = page.OGDescription
	} else {
		base.OGDescription = base.Description
	}
	if page.OGImage != "" {
		base.OGImage = page.OGImage
	}
	if page.CanonicalPath != "" {
		base.Canonical = page.CanonicalPath
	} else if base.Canonical == "" {
		base.Canonical = page.Path
	}
	base.NoIndex = base.NoIndex || page.NoIndex

	return base
}

func supportedKinds() []string {
	return grading.PublicKinds()
}

func answerKind(spec json.RawMessage) (string, error) {
	var payload struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(spec, &payload); err != nil {
		return "", err
	}
	if payload.Kind == "" {
		return "", errors.New("пустой kind")
	}

	return payload.Kind, nil
}

func intString(value int) string {
	return strconv.Itoa(value)
}

// optionalInt не выводит ноль в поле фильтра: пустое значение не попадает в адрес.
func optionalInt(value int) string {
	if value <= 0 {
		return ""
	}

	return strconv.Itoa(value)
}

func validContact(contact string) bool {
	if len([]rune(contact)) < 3 || len([]rune(contact)) > 200 {
		return false
	}
	if strings.Contains(contact, "@") {
		parts := strings.Split(contact, "@")
		return len(parts) == 2 && parts[0] != "" && strings.Contains(parts[1], ".") && !strings.HasPrefix(parts[1], ".") && !strings.HasSuffix(parts[1], ".")
	}

	digits := 0
	for _, r := range contact {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '+', r == '-', r == ' ', r == '(', r == ')':
		default:
			return false
		}
	}

	return digits >= 10
}

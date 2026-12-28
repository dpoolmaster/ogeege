package fipi

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
)

// ImportStore описывает операции очереди импорта, нужные конвейеру.
type ImportStore interface {
	GetImportJob(ctx context.Context, id uuid.UUID) (*content.ImportJob, error)
	SaveImportJob(ctx context.Context, job *content.ImportJob) error
	SetImportJobStatus(ctx context.Context, id uuid.UUID, status content.ImportJobStatus, lastError string) error
	NextImportBatch(ctx context.Context, jobID uuid.UUID, limit int) ([]content.ImportQueueItem, error)
	AddImportItems(ctx context.Context, jobID uuid.UUID, items []content.ImportQueueItem) ([]content.ImportQueueItem, error)
	SaveImportItem(ctx context.Context, item *content.ImportQueueItem, next content.ImportItemStatus) error
	RecordProcessedItem(ctx context.Context, job *content.ImportJob, status content.ImportItemStatus) error
	DailyLimitReached(ctx context.Context, job *content.ImportJob) (bool, string)
	PauseImportJobForLimit(ctx context.Context, id uuid.UUID, reason string) (*content.ImportJob, error)
	MaterializeImportItem(ctx context.Context, itemID uuid.UUID, actor *uuid.UUID) (*content.Task, error)
	FindDuplicateTask(ctx context.Context, examYearID uuid.UUID, statementMD string, options []content.ImportOption) (*content.Task, error)
	UpsertExternalTask(ctx context.Context, task *content.ExternalTask) (*content.ExternalTask, error)
	CreateExternalMatch(ctx context.Context, match *content.ExternalTaskMatch) (*content.ExternalTaskMatch, error)
	AcceptedExternalAnswer(ctx context.Context, itemID uuid.UUID) (string, bool, error)
	EnsureKimTopic(ctx context.Context, kimNumberID, topicID uuid.UUID, weight float64) error
}

// TaskLister возвращает страницу списка заданий.
type TaskLister interface {
	List(ctx context.Context, job *content.ImportJob) ([]ListEntry, bool, error)
}

// TaskFetcher загружает и разбирает страницу задания.
type TaskFetcher interface {
	Fetch(ctx context.Context, rawURL string) (*ParsedTask, error)
}

// ExternalSource ищет снимки решений по условию.
type ExternalSource interface {
	Find(ctx context.Context, statementMD string) ([]content.ExternalTask, error)
}

// PositionResolver определяет номер задания варианта по тексту условия.
type PositionResolver interface {
	Resolve(ctx context.Context, statementMD string, kesCodes []string) (int, bool, error)
}

// PipelineOptions содержит зависимости конвейера.
type PipelineOptions struct {
	Store           ImportStore
	Lister          TaskLister
	Fetcher         TaskFetcher
	Matcher         *Matcher
	Strategy        *Strategy
	Source          AnswerSource
	External        ExternalSource
	ExternalMatcher *ExternalMatcher
	Positions       PositionResolver
	Images          ImagePersister
	Clock           clock.Clock
	Logger          *slog.Logger
}

// Pipeline выполняет обработку очереди импорта.
type Pipeline struct {
	store           ImportStore
	lister          TaskLister
	fetcher         TaskFetcher
	matcher         *Matcher
	strategy        *Strategy
	source          AnswerSource
	external        ExternalSource
	externalMatcher *ExternalMatcher
	positions       PositionResolver
	images          ImagePersister
	clock           clock.Clock
	logger          *slog.Logger
}

// NewPipeline создаёт конвейер.
func NewPipeline(opts PipelineOptions) *Pipeline {
	if opts.Clock == nil {
		opts.Clock = clock.New()
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(discardWriter{}, nil))
	}

	return &Pipeline{
		store:           opts.Store,
		lister:          opts.Lister,
		fetcher:         opts.Fetcher,
		matcher:         opts.Matcher,
		strategy:        opts.Strategy,
		source:          opts.Source,
		external:        opts.External,
		externalMatcher: opts.ExternalMatcher,
		positions:       opts.Positions,
		images:          opts.Images,
		clock:           opts.Clock,
		logger:          opts.Logger,
	}
}

// Run обрабатывает работу до завершения, паузы или отмены.
func (p *Pipeline) Run(ctx context.Context, jobID uuid.UUID) error {
	job, err := p.store.GetImportJob(ctx, jobID)
	if err != nil {
		return fmt.Errorf("прочитать работу импорта: %w", err)
	}
	if job.Status != content.ImportJobRunning {
		return nil
	}

	p.logger.Info("импорт: работа запущена", "job", job.ID, "page_from", job.Settings.PageFrom, "page_to", job.Settings.PageTo, "total", job.Total, "processed", job.Processed)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		if reached, reason := p.store.DailyLimitReached(ctx, job); reached {
			p.logger.Info("импорт: работа приостановлена", "job", job.ID, "reason", reason)
			_, err := p.store.PauseImportJobForLimit(ctx, job.ID, reason)
			return err
		}

		items, err := p.store.NextImportBatch(ctx, job.ID, job.Settings.PageSize)
		if err != nil {
			return fmt.Errorf("получить пачку импорта: %w", err)
		}

		if len(items) == 0 {
			done, err := p.fillBatch(ctx, job)
			if err != nil {
				return err
			}
			if done {
				return nil
			}
			continue
		}

		for index := range items {
			if err := p.processItem(ctx, job, items[index]); err != nil {
				return err
			}
			current, err := p.store.GetImportJob(ctx, job.ID)
			if err != nil {
				return err
			}
			if current.Status != content.ImportJobRunning {
				p.logger.Info("импорт: работа остановлена", "job", job.ID, "status", current.Status)
				return nil
			}
			job = current
			p.logger.Info("импорт: элемент обработан",
				"job", job.ID,
				"item", items[index].ExternalID,
				"processed", job.Processed,
				"total", job.Total,
				"verified", job.Verified,
				"needs_review", job.NeedsReview,
				"failed", job.Failed,
			)
		}
	}
}

func (p *Pipeline) fillBatch(ctx context.Context, job *content.ImportJob) (bool, error) {
	if job.Settings.PageTo > 0 && job.Cursor.Page >= job.Settings.PageTo {
		if err := p.store.SetImportJobStatus(ctx, job.ID, content.ImportJobCompleted, ""); err != nil {
			return false, err
		}
		p.logger.Info("импорт: работа завершена", "job", job.ID, "total", job.Total, "processed", job.Processed, "reason", "достигнута последняя страница")

		return true, nil
	}

	entries, exhausted, err := p.lister.List(ctx, job)
	if err != nil {
		return false, fmt.Errorf("получить список заданий: %w", err)
	}

	job.Cursor.Page++
	if len(entries) > 0 {
		items := make([]content.ImportQueueItem, 0, len(entries))
		for _, entry := range entries {
			items = append(items, content.ImportQueueItem{
				Source:          "fipi",
				ExternalID:      entry.ExternalID,
				ExternalGUID:    entry.GUID,
				SourceURL:       entry.URL,
				Status:          content.ImportItemPending,
				KesCodes:        entry.KESCodes,
				AnswerType:      entry.AnswerType,
				MaxPrimaryScore: 0,
			})
		}
		created, err := p.store.AddImportItems(ctx, job.ID, items)
		if err != nil {
			return false, err
		}
		job.Total += len(created)
		if len(entries) > 0 {
			job.Cursor.LastID = entries[len(entries)-1].ExternalID
		}
		p.logger.Info("импорт: добавлена страница", "job", job.ID, "page", job.Cursor.Page, "found", len(entries), "added", len(created), "total", job.Total)
	}
	if err := p.store.SaveImportJob(ctx, job); err != nil {
		return false, err
	}

	if exhausted && len(entries) == 0 {
		if err := p.store.SetImportJobStatus(ctx, job.ID, content.ImportJobCompleted, ""); err != nil {
			return false, err
		}
		p.logger.Info("импорт: работа завершена", "job", job.ID, "total", job.Total, "processed", job.Processed, "reason", "источник исчерпан")

		return true, nil
	}

	return false, nil
}

// match сначала определяет номер КИМ по связям тем, а при их отсутствии —
// по номеру задания из внешнего банка решений (sdamgia).
func (p *Pipeline) match(ctx context.Context, job *content.ImportJob, item content.ImportQueueItem) (MatchResult, error) {
	result, err := p.matcher.Match(ctx, job.ExamYearID, item.KesCodes, item.Difficulty, item.AnswerType)
	if err != nil || result.Matched() || p.positions == nil {
		return result, err
	}

	number, found, err := p.positions.Resolve(ctx, item.StatementMD, item.KesCodes)
	if err != nil {
		p.logger.Warn("импорт: не удалось определить номер задания во внешнем банке", "item", item.ExternalID, "error", err)
		return withMatchNote(result, "поиск в банке решений завершился ошибкой"), nil
	}
	if !found {
		return withMatchNote(result, "банк решений не определил номер задания"), nil
	}

	resolved, err := p.matcher.MatchWithNumber(ctx, job.ExamYearID, item.KesCodes, item.Difficulty, number, item.AnswerType)
	if err != nil {
		return result, err
	}
	if resolved.Matched() {
		return resolved, nil
	}
	if resolved.Reason != "" {
		return resolved, nil
	}

	return withMatchNote(result, "банк решений не определил номер задания"), nil
}

// withMatchNote дополняет причину ручной проверки сведениями о поиске во
// внешнем банке решений, чтобы было видно, что номер пытались определить.
func withMatchNote(result MatchResult, note string) MatchResult {
	if result.Reason == "" {
		result.Reason = note

		return result
	}
	result.Reason += "; " + note

	return result
}

func (p *Pipeline) processItem(ctx context.Context, job *content.ImportJob, item content.ImportQueueItem) error {
	parsed, err := p.fetcher.Fetch(ctx, item.SourceURL)
	if err != nil {
		return p.failItem(ctx, job, item, err)
	}

	for _, image := range parsed.Images {
		if strings.TrimSpace(image.Alt) == "" {
			return p.failItem(ctx, job, item, fmt.Errorf("описание изображения (alt) обязательно для %s", image.URL))
		}
	}

	if p.images != nil && len(parsed.Images) > 0 {
		pageURL := firstNonEmpty(parsed.URL, item.SourceURL)
		stored, err := p.images.Persist(ctx, pageURL, parsed.Images)
		if err != nil {
			return p.failItem(ctx, job, item, fmt.Errorf("сохранить изображения: %w", err))
		}
		parsed.StatementMD = replaceImageURLs(parsed.StatementMD, parsed.Images, stored)
		for index := range parsed.Options {
			parsed.Options[index].ContentMD = replaceImageURLs(parsed.Options[index].ContentMD, parsed.Images, stored)
		}
		parsed.Images = stored
	}

	item.ExternalGUID = firstNonEmpty(parsed.GUID, item.ExternalGUID)
	item.ExternalID = firstNonEmpty(item.ExternalID, parsed.ExternalID)
	item.SourceURL = firstNonEmpty(parsed.URL, item.SourceURL)
	item.StatementMD = parsed.StatementMD
	item.StatementRaw = parsed.StatementRaw
	item.Images = parsed.Images
	item.Options = parsed.Options
	item.AnswerType = firstNonEmpty(parsed.AnswerType, item.AnswerType)
	item.KesCodes = parsed.KESCodes
	item.Difficulty = parsed.Difficulty
	item.ContentHash = content.ImportContentHash(parsed.StatementMD, parsed.Options)
	item.UpdatedAt = p.clock.Now()

	// Свежий элемент переводим в «разобран», чтобы сопоставление шло из
	// допустимого состояния parsed → mapped. Элементы, вернувшиеся на
	// досопоставление (mapped), уже прошли этот шаг.
	if item.Status == content.ImportItemPending {
		if err := p.store.SaveImportItem(ctx, &item, content.ImportItemParsed); err != nil {
			return err
		}
	}

	duplicate, err := p.store.FindDuplicateTask(ctx, job.ExamYearID, item.StatementMD, item.Options)
	if err != nil {
		return p.failItem(ctx, job, item, err)
	}
	if duplicate != nil {
		item.TaskID = &duplicate.ID
		item.ReviewReason = "условие уже есть в банке"
		if err := p.store.SaveImportItem(ctx, &item, content.ImportItemDuplicate); err != nil {
			return err
		}
		return p.store.RecordProcessedItem(ctx, job, content.ImportItemDuplicate)
	}

	mapping, err := p.match(ctx, job, item)
	if err != nil {
		return p.failItem(ctx, job, item, err)
	}
	if !mapping.Matched() {
		item.ReviewReason = mapping.Reason
		if err := p.store.SaveImportItem(ctx, &item, content.ImportItemNeedsReview); err != nil {
			return err
		}
		return p.store.RecordProcessedItem(ctx, job, content.ImportItemNeedsReview)
	}
	item.KimNumberID = mapping.KimNumberID
	item.TopicID = mapping.TopicID
	item.Difficulty = mapping.Difficulty
	item.MaxPrimaryScore = mapping.MaxPrimaryScore
	if mapping.KimNumberID != nil && mapping.TopicID != nil && p.positions != nil {
		if err := p.store.EnsureKimTopic(ctx, *mapping.KimNumberID, *mapping.TopicID, 1); err != nil {
			return p.failItem(ctx, job, item, err)
		}
	}
	if err := p.store.SaveImportItem(ctx, &item, content.ImportItemMapped); err != nil {
		return err
	}

	p.crossCheck(ctx, item)

	if item.AnswerType == string(content.AnswerTypeExtended) {
		if _, err := p.store.MaterializeImportItem(ctx, item.ID, job.CreatedBy); err != nil {
			return p.failItem(ctx, job, item, err)
		}
		return p.store.RecordProcessedItem(ctx, job, content.ImportItemVerified)
	}

	if job.Settings.UseExternalAnswer {
		if confirmed := p.tryExternalAnswer(ctx, item); confirmed {
			return p.store.RecordProcessedItem(ctx, job, content.ImportItemVerified)
		}
	}

	result, err := p.strategy.Determine(ctx, item)
	if err != nil {
		return p.failItem(ctx, job, item, err)
	}
	if result.Pause {
		p.logger.Info("импорт: работа приостановлена", "job", job.ID, "reason", result.PauseReason)
		_, err := p.store.PauseImportJobForLimit(ctx, job.ID, result.PauseReason)
		return err
	}
	item.AIAttempts += result.AIAttempts
	item.SolveAttempts += result.SolveAttempts

	if !result.Verified {
		item.ReviewReason = result.Reason
		if err := p.store.SaveImportItem(ctx, &item, content.ImportItemNeedsReview); err != nil {
			return err
		}
		return p.store.RecordProcessedItem(ctx, job, content.ImportItemNeedsReview)
	}

	item.AnswerCandidate = result.Answer
	item.AnswerDisplay = result.Answer
	item.AnswerVerified = true
	if err := p.store.SaveImportItem(ctx, &item, content.ImportItemVerified); err != nil {
		return err
	}
	if _, err := p.store.MaterializeImportItem(ctx, item.ID, job.CreatedBy); err != nil {
		return p.failItem(ctx, job, item, err)
	}

	return p.store.RecordProcessedItem(ctx, job, content.ImportItemVerified)
}

func (p *Pipeline) tryExternalAnswer(ctx context.Context, item content.ImportQueueItem) bool {
	if p.source == nil {
		return false
	}
	answer, ok, err := p.store.AcceptedExternalAnswer(ctx, item.ID)
	if err != nil || !ok {
		return false
	}
	verdict, err := p.source.Verify(ctx, item.SourceURL, answer)
	if err != nil || verdict != VerdictCorrect {
		return false
	}
	item.AnswerCandidate = answer
	item.AnswerDisplay = answer
	item.AnswerVerified = true
	if err := p.store.SaveImportItem(ctx, &item, content.ImportItemVerified); err != nil {
		return false
	}
	_, err = p.store.MaterializeImportItem(ctx, item.ID, nil)

	return err == nil
}

func (p *Pipeline) crossCheck(ctx context.Context, item content.ImportQueueItem) {
	if p.external == nil || p.externalMatcher == nil {
		return
	}
	snapshots, err := p.external.Find(ctx, item.StatementMD)
	if err != nil {
		p.logger.Warn("внешний источник решений недоступен", "error", err)
		return
	}
	for index := range snapshots {
		saved, err := p.store.UpsertExternalTask(ctx, &snapshots[index])
		if err != nil {
			p.logger.Warn("не удалось сохранить снимок решения", "error", err)
			continue
		}
		match, ok := p.externalMatcher.Propose(item, *saved)
		if !ok {
			continue
		}
		if _, err := p.store.CreateExternalMatch(ctx, &match); err != nil {
			p.logger.Warn("не удалось сохранить привязку снимка", "error", err)
		}
	}
}

func (p *Pipeline) failItem(ctx context.Context, job *content.ImportJob, item content.ImportQueueItem, cause error) error {
	p.logger.Warn("элемент импорта не обработан", "item", item.ExternalID, "error", cause)
	item.Error = cause.Error()
	item.ReviewReason = cause.Error()
	item.UpdatedAt = p.clock.Now()
	if err := p.store.SaveImportItem(ctx, &item, content.ImportItemFailed); err != nil {
		return err
	}

	return p.store.RecordProcessedItem(ctx, job, content.ImportItemFailed)
}

// HTTPLister загружает страницы списка заданий источника.
type HTTPLister struct {
	client  *Client
	baseURL string
}

// NewHTTPLister создаёт загрузчик списка.
func NewHTTPLister(client *Client, baseURL string) *HTTPLister {
	return &HTTPLister{client: client, baseURL: baseURL}
}

// List загружает очередную страницу списка.
func (l *HTTPLister) List(ctx context.Context, job *content.ImportJob) ([]ListEntry, bool, error) {
	var (
		raw []byte
		err error
	)
	if job.Settings.ListURL == "" && len(job.Settings.KesCodes) > 0 {
		raw, err = l.client.PostForm(ctx, bankQuestionsURL(l.baseURL), bankListForm(job))
	} else {
		raw, err = l.client.Get(ctx, listURL(l.baseURL, job))
	}
	if err != nil {
		return nil, false, err
	}
	entries, err := ParseList(l.baseURL, raw)
	if err != nil {
		return nil, false, err
	}
	if count, ok := extractQuestionCount(raw); ok {
		pageSize := bankPageSize(job.Settings.PageSize)
		totalPages := (count + pageSize - 1) / pageSize
		if job.Cursor.Page >= totalPages {
			return nil, true, nil
		}
	}

	return entries, len(entries) == 0, nil
}

// bankMaxPageSize ограничивает размер страницы банка: ФИПИ отдаёт не больше
// 100 заданий на страницу и при большем значении молча теряет часть списка.
const bankMaxPageSize = 100

// bankPageSize возвращает размер страницы, который реально отдаст банк.
func bankPageSize(size int) int {
	switch {
	case size <= 0:
		return 50
	case size > bankMaxPageSize:
		return bankMaxPageSize
	default:
		return size
	}
}

func bankListForm(job *content.ImportJob) url.Values {
	values := url.Values{}
	values.Set("search", "1")
	values.Set("proj", job.Settings.ProjectGUID)
	values.Set("page", strconv.Itoa(job.Cursor.Page))
	values.Set("pagesize", strconv.Itoa(bankPageSize(job.Settings.PageSize)))
	values.Set("theme", strings.Join(job.Settings.KesCodes, ","))

	return values
}

// BankBaseURL выбирает адрес открытого банка по настройке работы.
func BankBaseURL(bank content.ImportBank, egeURL, ogeURL string) string {
	if bank == content.ImportBankOGE && ogeURL != "" {
		return ogeURL
	}

	return egeURL
}

// listURL собирает адрес очередной страницы списка. Параметр page в банке
// ФИПИ нумеруется с нуля, поэтому в шаблон подставляется значение курсора.
func listURL(baseURL string, job *content.ImportJob) string {
	raw := job.Settings.ListURL
	if raw == "" {
		raw = bankQuestionsURL(baseURL)
	}
	hasPage := strings.Contains(raw, "{page}")
	hasProject := strings.Contains(raw, "{project}")
	hasKES := strings.Contains(raw, "{kes}")
	page := strconv.Itoa(job.Cursor.Page)
	raw = strings.NewReplacer(
		"{project}", job.Settings.ProjectGUID,
		"{page}", page,
		"{kes}", strings.Join(job.Settings.KesCodes, ","),
	).Replace(raw)

	parsed, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	query := parsed.Query()
	// Банк хранит поиск по qid в сессии (PHPSESSID) и без явного режима
	// списка отдаёт результат последнего поиска задания вместо страницы.
	query.Set("search", "1")
	if !hasPage {
		query.Set("page", page)
	}
	if !hasProject && job.Settings.ProjectGUID != "" {
		query.Set("proj", job.Settings.ProjectGUID)
	}
	if !hasKES && len(job.Settings.KesCodes) > 0 {
		query.Set("theme", strings.Join(job.Settings.KesCodes, ","))
	}
	if job.Settings.PageSize > 0 {
		query.Set("pagesize", strconv.Itoa(bankPageSize(job.Settings.PageSize)))
	}
	parsed.RawQuery = query.Encode()

	return parsed.String()
}

// HTTPFetcher загружает и разбирает страницу задания.
type HTTPFetcher struct {
	client  *Client
	baseURL string
}

// NewHTTPFetcher создаёт загрузчик задания.
func NewHTTPFetcher(client *Client, baseURL string) *HTTPFetcher {
	return &HTTPFetcher{client: client, baseURL: baseURL}
}

// Fetch загружает страницу задания.
func (f *HTTPFetcher) Fetch(ctx context.Context, rawURL string) (*ParsedTask, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("разобрать ссылку задания: %w", err)
	}
	query := parsed.Query()
	if qid := query.Get("qid"); qid != "" && query.Get("proj") != "" {
		form := url.Values{}
		form.Set("search", "1")
		form.Set("pagesize", "10")
		form.Set("proj", query.Get("proj"))
		form.Set("qid", qid)
		raw, err := f.client.PostForm(ctx, bankQuestionsURL(f.baseURL), form)
		if err != nil {
			return nil, err
		}
		if token := extractCSRFToken(raw); token != "" {
			f.client.SetCSRFToken(token)
		}
		if doc, err := parseDocument(raw); err != nil || bankQBlock(doc) == nil {
			return nil, fmt.Errorf("источник не вернул задание %s", qid)
		}

		return ParseTask(f.baseURL, rawURL, raw)
	}

	raw, err := f.client.Get(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	if token := extractCSRFToken(raw); token != "" {
		f.client.SetCSRFToken(token)
	}

	return ParseTask(f.baseURL, rawURL, raw)
}

// SdamgiaSource ищет задания внешнего источника решений.
type SdamgiaSource struct {
	client  *Client
	baseURL string
	limit   int
}

// NewSdamgiaSource создаёт источник внешних решений.
func NewSdamgiaSource(client *Client, baseURL string, limit int) *SdamgiaSource {
	if limit <= 0 {
		limit = 3
	}

	return &SdamgiaSource{client: client, baseURL: strings.TrimRight(baseURL, "/"), limit: limit}
}

// Find ищет снимки решений по условию.
func (s *SdamgiaSource) Find(ctx context.Context, statementMD string) ([]content.ExternalTask, error) {
	searchURL := s.baseURL + "/search?search=" + url.QueryEscape(statementMD)
	raw, err := s.client.Get(ctx, searchURL)
	if err != nil {
		return nil, err
	}
	doc, err := parseDocument(raw)
	if err != nil {
		return nil, err
	}

	var links []string
	seen := make(map[string]struct{})
	walk(doc, func(node *html.Node) {
		if len(links) >= s.limit || node.Type != html.ElementNode || node.Data != "a" {
			return
		}
		href := attrValue(node, "href")
		if !strings.Contains(href, "problem?id=") {
			return
		}
		resolved := resolveURL(s.baseURL, href)
		if _, ok := seen[resolved]; ok {
			return
		}
		seen[resolved] = struct{}{}
		links = append(links, resolved)
	})

	var tasks []content.ExternalTask
	for _, link := range links {
		page, err := s.client.Get(ctx, link)
		if err != nil {
			return nil, err
		}
		task, err := ParseExternal(s.baseURL, link, page)
		if err != nil {
			continue
		}
		tasks = append(tasks, *task)
	}

	return tasks, nil
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}

	return ""
}

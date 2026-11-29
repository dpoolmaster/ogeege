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
	FindDuplicateTask(ctx context.Context, examYearID uuid.UUID, statementMD string) (*content.Task, error)
	UpsertExternalTask(ctx context.Context, task *content.ExternalTask) (*content.ExternalTask, error)
	CreateExternalMatch(ctx context.Context, match *content.ExternalTaskMatch) (*content.ExternalTaskMatch, error)
	AcceptedExternalAnswer(ctx context.Context, itemID uuid.UUID) (string, bool, error)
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

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		if reached, reason := p.store.DailyLimitReached(ctx, job); reached {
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
				return nil
			}
			job = current
		}
	}
}

func (p *Pipeline) fillBatch(ctx context.Context, job *content.ImportJob) (bool, error) {
	if job.Settings.PageTo > 0 && job.Cursor.Page >= job.Settings.PageTo {
		if err := p.store.SetImportJobStatus(ctx, job.ID, content.ImportJobCompleted, ""); err != nil {
			return false, err
		}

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
	}
	if err := p.store.SaveImportJob(ctx, job); err != nil {
		return false, err
	}

	if exhausted && len(entries) == 0 {
		if err := p.store.SetImportJobStatus(ctx, job.ID, content.ImportJobCompleted, ""); err != nil {
			return false, err
		}
		return true, nil
	}

	return false, nil
}

func (p *Pipeline) processItem(ctx context.Context, job *content.ImportJob, item content.ImportQueueItem) error {
	parsed, err := p.fetcher.Fetch(ctx, item.SourceURL)
	if err != nil {
		return p.failItem(ctx, job, item, err)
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
	item.ContentHash = content.ContentHash(parsed.StatementMD)
	item.UpdatedAt = p.clock.Now()

	duplicate, err := p.store.FindDuplicateTask(ctx, job.ExamYearID, item.StatementMD)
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

	mapping, err := p.matcher.Match(ctx, job.ExamYearID, item.KesCodes, item.Difficulty)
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
	raw, err := l.client.Get(ctx, listURL(l.baseURL, job))
	if err != nil {
		return nil, false, err
	}
	entries, err := ParseList(l.baseURL, raw)
	if err != nil {
		return nil, false, err
	}

	return entries, len(entries) == 0, nil
}

// BankBaseURL выбирает адрес открытого банка по настройке работы.
func BankBaseURL(bank content.ImportBank, egeURL, ogeURL string) string {
	if bank == content.ImportBankOGE && ogeURL != "" {
		return ogeURL
	}

	return egeURL
}

func listURL(baseURL string, job *content.ImportJob) string {
	page := job.Cursor.Page + 1
	if job.Settings.ListURL != "" {
		replacer := strings.NewReplacer(
			"{project}", url.QueryEscape(job.Settings.ProjectGUID),
			"{page}", strconv.Itoa(page),
			"{kes}", url.QueryEscape(strings.Join(job.Settings.KesCodes, ",")),
		)
		return replacer.Replace(job.Settings.ListURL)
	}

	return fmt.Sprintf("%s/bank/index.php?proj=%s&page=%d", strings.TrimRight(baseURL, "/"), url.QueryEscape(job.Settings.ProjectGUID), page)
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
	raw, err := f.client.Get(ctx, rawURL)
	if err != nil {
		return nil, err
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

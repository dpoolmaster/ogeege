package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/learning"
	"oge-ege/internal/review"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
	"oge-ege/internal/shared/storage"
)

// TxManager выполняет функцию в транзакции.
type TxManager interface {
	WithTx(ctx context.Context, fn func(q db.Querier) error) error
}

// ContentAdmin описывает административные операции над контентом.
type ContentAdmin interface {
	ListExams(ctx context.Context, filter content.ExamFilter) ([]content.Exam, error)
	GetExam(ctx context.Context, id uuid.UUID) (*content.Exam, error)
	CreateExam(ctx context.Context, in content.ExamInput) (*content.Exam, error)
	UpdateExam(ctx context.Context, id uuid.UUID, in content.ExamInput) (*content.Exam, error)
	PublishExam(ctx context.Context, id uuid.UUID) (*content.Exam, error)
	DeleteExam(ctx context.Context, id uuid.UUID) error

	ListExamYears(ctx context.Context, filter content.ExamYearFilter) ([]content.ExamYear, error)
	GetExamYear(ctx context.Context, id uuid.UUID) (*content.ExamYear, error)
	CreateExamYear(ctx context.Context, in content.ExamYearInput) (*content.ExamYear, error)
	UpdateExamYear(ctx context.Context, id uuid.UUID, in content.ExamYearInput) (*content.ExamYear, error)
	PublishExamYear(ctx context.Context, id uuid.UUID) (*content.ExamYear, error)
	DeleteExamYear(ctx context.Context, id uuid.UUID) error

	ListKimNumbers(ctx context.Context, filter content.KimNumberFilter) ([]content.KimNumber, error)
	GetKimNumber(ctx context.Context, id uuid.UUID) (*content.KimNumber, error)
	CreateKimNumber(ctx context.Context, in content.KimNumberInput) (*content.KimNumber, error)
	UpdateKimNumber(ctx context.Context, id uuid.UUID, in content.KimNumberInput) (*content.KimNumber, error)
	UpdateKimNumberDescription(ctx context.Context, id uuid.UUID, description string) (*content.KimNumber, error)
	DeleteKimNumber(ctx context.Context, id uuid.UUID) error
	ListKimTopics(ctx context.Context, kimNumberID uuid.UUID) ([]content.KimTopic, error)
	ListKimTopicCodes(ctx context.Context, examYearID *uuid.UUID) ([]content.KimTopicCode, error)
	ListKimFopCodes(ctx context.Context, examYearID *uuid.UUID) ([]content.KimFopCode, error)
	SetKimTopics(ctx context.Context, kimNumberID uuid.UUID, topics []content.KimTopicInput) ([]content.KimTopic, error)
	AttachKimTopicsFromFop(ctx context.Context, kimNumberID uuid.UUID) (content.KimFopTopicsResult, error)
	TransferKimTopicsToSubtopics(ctx context.Context, in content.KimTopicTransferInput) ([]content.KimTopic, error)

	ListTopics(ctx context.Context, filter content.TopicFilter) ([]content.Topic, error)
	ListSubtopics(ctx context.Context, topicID uuid.UUID) ([]content.Topic, error)
	GetTopic(ctx context.Context, id uuid.UUID) (*content.Topic, error)
	CreateTopic(ctx context.Context, in content.TopicInput) (*content.Topic, error)
	UpdateTopic(ctx context.Context, id uuid.UUID, in content.TopicInput) (*content.Topic, error)
	DeleteTopic(ctx context.Context, id uuid.UUID) error
	BuildSubtopicPrompt(ctx context.Context, topicID uuid.UUID) (*content.SubtopicPrompt, error)
	ReplaceSubtopicsFromText(ctx context.Context, topicID uuid.UUID, raw string) (*content.SubtopicReplacement, error)
	BuildTheoryPrompt(ctx context.Context, topicID uuid.UUID) (*content.TheoryPrompt, error)

	ListTheoryVersions(ctx context.Context, topicID uuid.UUID) ([]content.Theory, error)
	GetTheory(ctx context.Context, id uuid.UUID) (*content.Theory, error)
	GetActiveTheory(ctx context.Context, topicID uuid.UUID) (*content.Theory, error)
	CreateTheoryVersion(ctx context.Context, in content.TheoryInput) (*content.Theory, error)
	UpdateTheory(ctx context.Context, id uuid.UUID, in content.TheoryInput) (*content.Theory, error)
	DeleteTheoryVersion(ctx context.Context, id uuid.UUID) error
	PublishTheory(ctx context.Context, id uuid.UUID) (*content.Theory, error)

	ListTasks(ctx context.Context, filter content.TaskFilter) ([]content.Task, error)
	ListTasksPage(ctx context.Context, filter content.TaskFilter) ([]content.Task, int, error)
	CountTasks(ctx context.Context, filter content.TaskFilter) (int, error)
	GetTask(ctx context.Context, id uuid.UUID) (*content.Task, error)
	CreateTask(ctx context.Context, in content.TaskInput) (*content.Task, error)
	UpdateTask(ctx context.Context, id uuid.UUID, in content.TaskInput, actor *content.TaskChangeActor) (*content.Task, error)
	GetTaskTopicData(ctx context.Context, taskID uuid.UUID) (*content.TaskTopicData, error)
	GetTaskTopicFormData(ctx context.Context, examYearID uuid.UUID, answerType content.AnswerType) (*content.TaskTopicFormData, error)
	BuildTaskSolutionContext(ctx context.Context, in content.TaskSolutionInput) (*content.TaskSolutionContext, error)
	GetActiveRubric(ctx context.Context, kimNumberID, examYearID uuid.UUID) (*content.Rubric, error)
	ListTopicFopBranches(ctx context.Context, examYearID, topicID uuid.UUID) ([]content.TopicFopBranch, error)
	IsTopicLinkedToKim(ctx context.Context, kimNumberID, topicID uuid.UUID) (bool, error)
	SetTaskTopic(ctx context.Context, taskID, topicID uuid.UUID, actor *content.TaskChangeActor) (*content.Task, error)
	ReassignTasksTopic(ctx context.Context, in content.ReassignTasksInput, actor *content.TaskChangeActor) (*content.ReassignTasksResult, error)
	PublishTask(ctx context.Context, id uuid.UUID, actor *content.TaskChangeActor) (*content.Task, error)
	ArchiveTask(ctx context.Context, id uuid.UUID, actor *content.TaskChangeActor) (*content.Task, error)
	DraftTask(ctx context.Context, id uuid.UUID, actor *content.TaskChangeActor) (*content.Task, error)
	DeleteTask(ctx context.Context, id uuid.UUID) error
	ImportTasks(ctx context.Context, items []content.ImportItem) (*content.ImportReport, error)
	ListTaskVersions(ctx context.Context, taskID uuid.UUID) ([]content.TaskVersion, error)
	ListTaskChanges(ctx context.Context, taskID uuid.UUID, cursor *content.TaskChangeCursor, limit int) ([]content.TaskChange, error)
	TaskAIFillStats(ctx context.Context, filter content.TaskFilter) (content.TaskAIFillStats, error)
	ListTaskAIFillCandidates(ctx context.Context, filter content.TaskFilter, limit int) ([]content.Task, error)
	ApplyTaskAIFillStep(ctx context.Context, taskID uuid.UUID, expectedUpdatedAt time.Time, patch content.TaskAIFillStepPatch, actor *content.TaskChangeActor) (*content.TaskAIFillStepResult, error)
	CompleteTaskAIFill(ctx context.Context, taskID uuid.UUID) error
	MarkTaskAIFillError(ctx context.Context, taskID uuid.UUID, step, message string) error
	MarkTaskAIFillKimChange(ctx context.Context, taskID uuid.UUID, previousKimNumber int) error
	ListTaskAttachments(ctx context.Context, taskID uuid.UUID) ([]content.TaskAttachment, error)
	AddTaskAttachment(ctx context.Context, taskID uuid.UUID, in content.TaskAttachmentInput) (*content.TaskAttachment, error)
	ImageReferences(ctx context.Context, key string) ([]content.ImageReference, error)

	ListVariants(ctx context.Context, filter content.VariantFilter) ([]content.Variant, error)
	GetVariant(ctx context.Context, id uuid.UUID) (*content.Variant, error)
	CreateVariant(ctx context.Context, in content.VariantInput) (*content.Variant, error)
	GenerateVariant(ctx context.Context, in content.GenerateVariantInput) (*content.Variant, error)
	GenerateFullMockVariant(ctx context.Context, in content.FullMockVariantInput) (*content.Variant, error)
	PublishVariant(ctx context.Context, id uuid.UUID) (*content.Variant, error)
	DraftVariant(ctx context.Context, id uuid.UUID) (*content.Variant, error)
	DeleteVariant(ctx context.Context, id uuid.UUID) error

	ListRubrics(ctx context.Context, filter content.RubricFilter) ([]content.Rubric, error)
	GetRubric(ctx context.Context, id uuid.UUID) (*content.Rubric, error)
	CreateRubric(ctx context.Context, in content.RubricInput) (*content.Rubric, error)
	UpdateRubric(ctx context.Context, id uuid.UUID, criteria content.RubricCriteria) (*content.Rubric, error)
	PublishRubric(ctx context.Context, id uuid.UUID) (*content.Rubric, error)

	ListScoreScales(ctx context.Context, examYearID uuid.UUID) ([]content.ScoreScale, error)
	ReplaceScoreScales(ctx context.Context, in content.ScoreScaleInput) ([]content.ScoreScale, error)

	CreateImportJob(ctx context.Context, in content.ImportJobInput) (*content.ImportJob, error)
	CloneExamYear(ctx context.Context, sourceYearID, targetYearID uuid.UUID, actor *uuid.UUID) (*content.ExamYearCloneReport, error)
	GetImportPreset(ctx context.Context, examYearID uuid.UUID) (*content.ImportPreset, error)
	GetImportJob(ctx context.Context, id uuid.UUID) (*content.ImportJob, error)
	ListImportJobs(ctx context.Context, filter content.ImportJobFilter) ([]content.ImportJob, error)
	StartImportJob(ctx context.Context, id uuid.UUID) (*content.ImportJob, error)
	PauseImportJob(ctx context.Context, id uuid.UUID) (*content.ImportJob, error)
	ResumeImportJob(ctx context.Context, id uuid.UUID) (*content.ImportJob, error)
	CancelImportJob(ctx context.Context, id uuid.UUID) (*content.ImportJob, error)
	DeleteImportJob(ctx context.Context, id uuid.UUID) error
	ListImportItems(ctx context.Context, filter content.ImportItemFilter) ([]content.ImportQueueItem, error)
	GetImportItem(ctx context.Context, id uuid.UUID) (*content.ImportQueueItem, error)
	RetryImportItem(ctx context.Context, id uuid.UUID) (*content.ImportQueueItem, error)
	UpdateImportItemMapping(ctx context.Context, id uuid.UUID, in content.ImportItemMappingInput) (*content.ImportQueueItem, error)
	ConfirmImportItemAnswer(ctx context.Context, itemID uuid.UUID, answer string, actor *uuid.UUID) (*content.ImportQueueItem, error)
	CreateTaskDraftFromImportItem(ctx context.Context, itemID uuid.UUID, actor *uuid.UUID) (*content.ImportQueueItem, error)
	ImportItemCounts(ctx context.Context, jobID uuid.UUID) (map[content.ImportItemStatus]int, error)
	ImportReviewReport(ctx context.Context, jobID uuid.UUID) ([]content.ImportReasonCount, error)
	ListExternalMatches(ctx context.Context, itemID uuid.UUID) ([]content.ExternalTaskMatch, error)
	GetExternalTask(ctx context.Context, id uuid.UUID) (*content.ExternalTask, error)
	DecideExternalMatch(ctx context.Context, id uuid.UUID, decision content.ExternalMatchStatus, decidedBy *uuid.UUID) (*content.ExternalTaskMatch, error)

	GetKesSnapshot(ctx context.Context, examYearID uuid.UUID) (*content.KesSnapshotView, error)
	PreviewKesImport(ctx context.Context, examYearID uuid.UUID) (*content.KesImportPreview, error)
	ApplyKesImport(ctx context.Context, examYearID uuid.UUID, sourceHash []byte) (*content.KesImportResult, error)
	PreviewKesTopicGeneration(ctx context.Context, examYearID uuid.UUID) (*content.KesTopicGenerationPreview, error)
	ApplyKesTopicGeneration(ctx context.Context, examYearID uuid.UUID) (*content.KesTopicGenerationResult, error)
	BindKesElementTopic(ctx context.Context, elementID uuid.UUID, topicID *uuid.UUID) (*content.KesElement, error)

	ListFopDocuments(ctx context.Context) ([]content.FopDocument, error)
	ListFopChapters(ctx context.Context, documentID uuid.UUID) ([]content.FopChapter, error)
	GetFopChapterTree(ctx context.Context, documentID uuid.UUID, chapterCode string) (*content.FopChapterTree, error)
	PreviewFopImport(ctx context.Context, filename string, data []byte) (*content.FopImportPreview, error)
	ApplyFopImport(ctx context.Context, filename string, data, expectedHash []byte, confirmOverwrite bool) (*content.FopImportResult, error)
	UpdateFopNode(ctx context.Context, id uuid.UUID, patch content.FopNodePatch) (*content.FopNode, error)
	UpdateFopTableRow(ctx context.Context, id uuid.UUID, patch content.FopTableRowPatch) (*content.FopTableRow, error)

	GetKimFopLinks(ctx context.Context, examYearID uuid.UUID) (*content.KimFopLinksView, error)
	PreviewKimFopLinksImport(ctx context.Context, examYearID uuid.UUID, filename string, data []byte) (*content.KimFopLinksPreview, error)
	ApplyKimFopLinksImport(ctx context.Context, examYearID uuid.UUID, filename string, data, expectedHash []byte, expectedDocumentID uuid.UUID) (*content.KimFopLinksApplyResult, error)
}

// UserAdmin описывает административные операции над пользователями.
type UserAdmin interface {
	GetUser(ctx context.Context, id uuid.UUID) (*auth.User, error)
	SearchUsers(ctx context.Context, query string, cursor uuid.UUID, limit int) ([]auth.User, error)
	SetUserRole(ctx context.Context, id uuid.UUID, role auth.Role) (*auth.User, error)
	SetUserStatus(ctx context.Context, id uuid.UUID, status auth.Status) (*auth.User, error)
}

// AccountDeleter выполняет полный сценарий обезличивания учётной записи.
type AccountDeleter interface {
	DeleteAccount(ctx context.Context, userID uuid.UUID) error
}

// UserCounter считает учётные записи.
type UserCounter interface {
	CountUsers(ctx context.Context) (int, error)
}

// SessionCounter считает учебные сессии за период.
type SessionCounter interface {
	CountSessions(ctx context.Context, from, to time.Time) (int, error)
}

// PendingCounter считает работы в очереди ручной проверки.
type PendingCounter interface {
	CountPending(ctx context.Context) (int, error)
}

// AIUsageCounter считает стоимость AI за период.
type AIUsageCounter interface {
	UsageTotal(ctx context.Context, from, to time.Time) (float64, error)
}

// PromptAdmin описывает управление шаблонами промптов.
type PromptAdmin interface {
	ListTemplates(ctx context.Context, filter ai.TemplateFilter) ([]ai.Template, error)
	GetTemplate(ctx context.Context, id uuid.UUID) (*ai.Template, error)
	CreateTemplateVersion(ctx context.Context, in ai.TemplateInput) (*ai.Template, error)
	ActivateTemplate(ctx context.Context, id uuid.UUID) (*ai.Template, error)
	TestTemplate(ctx context.Context, id uuid.UUID, in ai.TestTemplateInput) (*ai.ExtendedCheckResult, error)
	ListRequests(ctx context.Context, filter ai.RequestFilter) ([]ai.Request, error)
	CountRequests(ctx context.Context, filter ai.RequestFilter) (int, error)
	UsageHistory(ctx context.Context, filter ai.UsageFilter) ([]ai.UsageDaily, error)
}

// ReviewAdmin описывает административную очередь ручной проверки.
type ReviewAdmin interface {
	List(ctx context.Context, filter review.ListFilter) ([]review.QueueItem, error)
	Get(ctx context.Context, id uuid.UUID) (*review.QueueItem, error)
	GetTx(ctx context.Context, q db.Querier, id uuid.UUID) (*review.QueueItem, error)
	Assign(ctx context.Context, id, reviewerID uuid.UUID) (*review.QueueItem, error)
	Return(ctx context.Context, id, reviewerID uuid.UUID) (*review.QueueItem, error)
	Decide(ctx context.Context, in review.DecideInput) (*review.Decision, error)
	DecideTx(ctx context.Context, q db.Querier, in review.DecideInput) (*review.Decision, error)
}

// LearningAdmin описывает применение решения методиста к учебному циклу.
type LearningAdmin interface {
	ApplyDecision(ctx context.Context, answerID uuid.UUID, points float64, comment string, criteria []learning.CriterionAward) error
	ApplyDecisionTx(ctx context.Context, q db.Querier, answerID uuid.UUID, points float64, comment string, criteria []learning.CriterionAward) error
}

// AICatalog описывает управление каталогом AI-провайдеров и моделей.
// Интерфейс объявлен потребителем (admin); реализацию предоставляет модуль ai.
type AICatalog interface {
	ListProviders(ctx context.Context) ([]ai.Provider, error)
	GetProvider(ctx context.Context, id uuid.UUID) (*ai.Provider, error)
	CreateProvider(ctx context.Context, in ai.ProviderInput) (*ai.Provider, error)
	UpdateProvider(ctx context.Context, id uuid.UUID, in ai.ProviderInput) (*ai.Provider, error)
	SetProviderStatus(ctx context.Context, id uuid.UUID, status ai.Status) (*ai.Provider, error)
	DeleteProvider(ctx context.Context, id uuid.UUID) error

	ListModels(ctx context.Context) ([]ai.Model, error)
	GetModel(ctx context.Context, id uuid.UUID) (*ai.Model, error)
	CreateModel(ctx context.Context, in ai.ModelInput) (*ai.Model, error)
	UpdateModel(ctx context.Context, id uuid.UUID, in ai.ModelInput) (*ai.Model, error)
	SetModelStatus(ctx context.Context, id uuid.UUID, status ai.Status) (*ai.Model, error)
	DeleteModel(ctx context.Context, id uuid.UUID) error

	ListModelRoutes(ctx context.Context) ([]ai.ModelRoute, error)
	SaveModelRoutes(ctx context.Context, routes []ai.ModelRoute) ([]ai.ModelRoute, error)
	ListOperationRoutes(ctx context.Context) ([]ai.OperationRoute, error)
	SetOperationRoute(ctx context.Context, operation string, role ai.RouteRole) (*ai.OperationRoute, error)
}

// TextGenerator описывает генерацию свободного текста по готовому промпту.
type TextGenerator interface {
	GenerateText(ctx context.Context, operation, prompt string, userID uuid.UUID) (*ai.GenerateTextResult, error)
}

// TaskTopicDeterminer описывает определение темы задания через AI.
type TaskTopicDeterminer interface {
	DetermineTaskTopic(ctx context.Context, in ai.DetermineTaskTopicInput) (*ai.DetermineTaskTopicResult, error)
	DetermineTaskTopicBranch(ctx context.Context, in ai.DetermineTaskTopicInput) (*ai.DetermineTaskTopicResult, error)
	DetermineTaskTopicSubtopic(ctx context.Context, in ai.DetermineTaskTopicInput) (*ai.DetermineTaskTopicResult, error)
	DetermineTaskKim(ctx context.Context, in ai.DetermineTaskKimInput) (*ai.DetermineTaskKimResult, error)
}

// TaskSolutionGenerator описывает генерацию эталонного решения через AI.
type TaskSolutionGenerator interface {
	GenerateTaskSolution(ctx context.Context, in ai.GenerateTaskSolutionInput) (*ai.GenerateTaskSolutionResult, error)
}

// SessionInspector описывает read-only просмотр учебных сессий для поддержки.
type SessionInspector interface {
	InspectSession(ctx context.Context, sessionID uuid.UUID) (*learning.SessionInspection, error)
	InspectSessionByAnswer(ctx context.Context, answerID uuid.UUID) (*learning.SessionInspection, error)
	ListUserSessions(ctx context.Context, userID uuid.UUID, limit int) ([]learning.SessionSummary, error)
}

// Service содержит сценарии администрирования и аудита.
type Service struct {
	content       ContentAdmin
	users         UserAdmin
	accounts      AccountDeleter
	prompts       PromptAdmin
	text          TextGenerator
	topicAI       TaskTopicDeterminer
	solutionAI    TaskSolutionGenerator
	catalog       AICatalog
	reviews       ReviewAdmin
	learning      LearningAdmin
	sessions      SessionInspector
	illustrations IllustrationGenerator
	drawings      DrawingLibrary
	rasterizer    SVGRasterizer
	store         storage.Store
	repo          Repository
	database      db.Querier
	tx            TxManager
	clock         clock.Clock
	logger        *slog.Logger

	userCounter    UserCounter
	sessionCounter SessionCounter
	pendingCounter PendingCounter
	aiUsage        AIUsageCounter

	theoryBatchMu sync.Mutex
	theoryBatches map[uuid.UUID]*theoryBatchRunState

	taskAIFillMu  sync.Mutex
	taskAIFillRun *taskAIFillRunState
}

// NewService создаёт сервис admin.
func NewService(contentAdmin ContentAdmin, users UserAdmin, repo Repository, database db.Querier, tx TxManager, clk clock.Clock, logger *slog.Logger) *Service {
	return &Service{
		content:       contentAdmin,
		users:         users,
		repo:          repo,
		database:      database,
		tx:            tx,
		clock:         clk,
		logger:        logger,
		theoryBatches: make(map[uuid.UUID]*theoryBatchRunState),
	}
}

// ConfigureIntegrations подключает промпты, очередь проверки и учебный цикл.
func (s *Service) ConfigureIntegrations(prompts PromptAdmin, reviews ReviewAdmin, learning LearningAdmin) {
	s.prompts = prompts
	s.reviews = reviews
	s.learning = learning
}

// SetSessionInspector подключает read-only просмотр учебных сессий.
func (s *Service) SetSessionInspector(inspector SessionInspector) {
	s.sessions = inspector
}

// SetTextGenerator подключает генерацию текста по готовому промпту.
func (s *Service) SetTextGenerator(generator TextGenerator) {
	s.text = generator
}

// SetTaskTopicDeterminer подключает определение темы задания через AI.
func (s *Service) SetTaskTopicDeterminer(determiner TaskTopicDeterminer) {
	s.topicAI = determiner
}

// SetTaskSolutionGenerator подключает генерацию эталонного решения задания.
func (s *Service) SetTaskSolutionGenerator(generator TaskSolutionGenerator) {
	s.solutionAI = generator
}

// SetAICatalog подключает управление каталогом AI-провайдеров и моделей.
func (s *Service) SetAICatalog(catalog AICatalog) {
	s.catalog = catalog
}

// SetIllustrationGenerator подключает генерацию иллюстраций теории.
func (s *Service) SetIllustrationGenerator(generator IllustrationGenerator) {
	s.illustrations = generator
}

// SetDrawingLibrary подключает библиотеку рисунков инструмента.
func (s *Service) SetDrawingLibrary(library DrawingLibrary) {
	s.drawings = library
}

// SetSVGRasterizer подключает растеризатор SVG-рисунков в PNG.
func (s *Service) SetSVGRasterizer(rasterizer SVGRasterizer) {
	s.rasterizer = rasterizer
}

// SetMetricsProviders подключает счётчики платформы для раздела метрик.
// aiUsage может быть nil, если AI отключён: стоимость тогда равна нулю.
func (s *Service) SetMetricsProviders(users UserCounter, sessions SessionCounter, pending PendingCounter, aiUsage AIUsageCounter) {
	s.userCounter = users
	s.sessionCounter = sessions
	s.pendingCounter = pending
	s.aiUsage = aiUsage
}

// Metrics собирает показатели платформы за период [from, to).
func (s *Service) Metrics(ctx context.Context, from, to time.Time) (*PlatformMetrics, error) {
	if s.userCounter == nil || s.sessionCounter == nil || s.pendingCounter == nil {
		return nil, errors.New("метрики платформы не настроены")
	}

	users, err := s.userCounter.CountUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("посчитать пользователей: %w", err)
	}
	sessions, err := s.sessionCounter.CountSessions(ctx, from, to)
	if err != nil {
		return nil, fmt.Errorf("посчитать сессии: %w", err)
	}
	pending, err := s.pendingCounter.CountPending(ctx)
	if err != nil {
		return nil, fmt.Errorf("посчитать очередь проверки: %w", err)
	}

	cost := 0.0
	if s.aiUsage != nil {
		cost, err = s.aiUsage.UsageTotal(ctx, from, to)
		if err != nil {
			return nil, fmt.Errorf("посчитать стоимость AI: %w", err)
		}
	}

	return &PlatformMetrics{
		Users:         users,
		Sessions:      sessions,
		PendingReview: pending,
		AICost:        cost,
		From:          from,
		To:            to,
	}, nil
}

// SetAccountDeleter подключает сценарий полного обезличивания учётной записи.
func (s *Service) SetAccountDeleter(deleter AccountDeleter) {
	s.accounts = deleter
}

// SetImageStore подключает объектное хранилище для удаления изображений.
func (s *Service) SetImageStore(store storage.Store) {
	s.store = store
}

// ListAudit возвращает журнал аудита.
func (s *Service) ListAudit(ctx context.Context, actor Actor, filter AuditFilter) ([]AuditEntry, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}

	return s.repo.ListAudit(ctx, s.database, filter)
}

// InspectSession возвращает сессию ученика для административного инспектора.
func (s *Service) InspectSession(ctx context.Context, actor Actor, sessionID uuid.UUID) (*learning.SessionInspection, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.sessions == nil {
		return nil, errors.New("инспектор сессий недоступен")
	}

	inspection, err := s.sessions.InspectSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if err := s.recordViewAudit(ctx, actor, sessionID); err != nil {
		return nil, err
	}

	return inspection, nil
}

// InspectReviewSession возвращает сессию, к которой относится работа review.
func (s *Service) InspectReviewSession(ctx context.Context, actor Actor, reviewID uuid.UUID) (*learning.SessionInspection, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.sessions == nil {
		return nil, errors.New("инспектор сессий недоступен")
	}
	item, err := s.reviews.Get(ctx, reviewID)
	if err != nil {
		return nil, err
	}

	inspection, err := s.sessions.InspectSessionByAnswer(ctx, item.RefID)
	if err != nil {
		return nil, err
	}
	if err := s.recordViewAudit(ctx, actor, inspection.Session.ID); err != nil {
		return nil, err
	}

	return inspection, nil
}

// ListUserSessions возвращает последние сессии ученика для администратора.
func (s *Service) ListUserSessions(ctx context.Context, actor Actor, userID uuid.UUID, limit int) ([]learning.SessionSummary, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	if s.sessions == nil {
		return nil, errors.New("инспектор сессий недоступен")
	}

	return s.sessions.ListUserSessions(ctx, userID, limit)
}

func (s *Service) recordViewAudit(ctx context.Context, actor Actor, sessionID uuid.UUID) error {
	id, err := ids.New()
	if err != nil {
		return fmt.Errorf("создать запись аудита: %w", err)
	}

	entry := &AuditEntry{
		ID:        id,
		ActorID:   actor.ID,
		ActorRole: string(actor.Role),
		Action:    "view_session",
		Entity:    "session",
		EntityID:  &sessionID,
		IP:        actor.IP,
		CreatedAt: s.clock.Now(),
	}
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		return s.repo.InsertAudit(ctx, q, entry)
	}); err != nil {
		s.logger.Error("не удалось записать аудит просмотра сессии", "error", err, "session_id", sessionID)
		return fmt.Errorf("записать аудит просмотра: %w", err)
	}

	return nil
}

// SearchUsers ищет пользователей.
func (s *Service) SearchUsers(ctx context.Context, actor Actor, query string, cursor uuid.UUID, limit int) ([]UserSummary, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}

	users, err := s.users.SearchUsers(ctx, query, cursor, limit)
	if err != nil {
		return nil, err
	}

	summaries := make([]UserSummary, 0, len(users))
	for i := range users {
		summaries = append(summaries, NewUserSummary(&users[i]))
	}

	return summaries, nil
}

// SetUserRole меняет роль пользователя.
func (s *Service) SetUserRole(ctx context.Context, actor Actor, id uuid.UUID, role auth.Role) (*UserSummary, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}

	before, err := s.users.GetUser(ctx, id)
	if err != nil {
		return nil, err
	}
	updated, err := s.users.SetUserRole(ctx, id, role)
	if err != nil {
		return nil, err
	}

	summary := NewUserSummary(updated)
	s.recordAudit(ctx, actor, "update_role", "user", &id, NewUserSummary(before), summary)

	return &summary, nil
}

// SetUserStatus меняет статус пользователя.
func (s *Service) SetUserStatus(ctx context.Context, actor Actor, id uuid.UUID, status auth.Status) (*UserSummary, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}

	before, err := s.users.GetUser(ctx, id)
	if err != nil {
		return nil, err
	}

	if status == auth.StatusAnonymized {
		if s.accounts == nil {
			return nil, errors.New("обезличивание учётной записи не настроено")
		}
		if err := s.accounts.DeleteAccount(ctx, id); err != nil {
			return nil, err
		}
		updated, err := s.users.GetUser(ctx, id)
		if err != nil {
			return nil, err
		}
		summary := NewUserSummary(updated)
		s.recordAudit(ctx, actor, "update_status", "user", &id, NewUserSummary(before), summary)

		return &summary, nil
	}

	updated, err := s.users.SetUserStatus(ctx, id, status)
	if err != nil {
		return nil, err
	}

	summary := NewUserSummary(updated)
	s.recordAudit(ctx, actor, "update_status", "user", &id, NewUserSummary(before), summary)

	return &summary, nil
}

// CreateExam создаёт трек и пишет аудит.
func (s *Service) CreateExam(ctx context.Context, actor Actor, in content.ExamInput) (*content.Exam, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	exam, err := s.content.CreateExam(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "create", "exam", &exam.ID, nil, exam)

	return exam, nil
}

// UpdateExam изменяет трек и пишет аудит.
func (s *Service) UpdateExam(ctx context.Context, actor Actor, id uuid.UUID, in content.ExamInput) (*content.Exam, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetExam(ctx, id)
	if err != nil {
		return nil, err
	}
	exam, err := s.content.UpdateExam(ctx, id, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update", "exam", &id, before, exam)

	return exam, nil
}

// PublishExam публикует трек и пишет аудит.
func (s *Service) PublishExam(ctx context.Context, actor Actor, id uuid.UUID) (*content.Exam, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetExam(ctx, id)
	if err != nil {
		return nil, err
	}
	exam, err := s.content.PublishExam(ctx, id)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "publish", "exam", &id, before, exam)

	return exam, nil
}

// DeleteExam удаляет трек и пишет аудит.
func (s *Service) DeleteExam(ctx context.Context, actor Actor, id uuid.UUID) error {
	if err := requireContent(actor); err != nil {
		return err
	}

	before, err := s.content.GetExam(ctx, id)
	if err != nil {
		return err
	}
	if err := s.content.DeleteExam(ctx, id); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "delete", "exam", &id, before, nil)

	return nil
}

// CreateExamYear создаёт учебный год и пишет аудит.
func (s *Service) CreateExamYear(ctx context.Context, actor Actor, in content.ExamYearInput) (*content.ExamYear, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	year, err := s.content.CreateExamYear(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "create", "exam_year", &year.ID, nil, year)

	return year, nil
}

// UpdateExamYear изменяет учебный год и пишет аудит.
func (s *Service) UpdateExamYear(ctx context.Context, actor Actor, id uuid.UUID, in content.ExamYearInput) (*content.ExamYear, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetExamYear(ctx, id)
	if err != nil {
		return nil, err
	}
	year, err := s.content.UpdateExamYear(ctx, id, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update", "exam_year", &id, before, year)

	return year, nil
}

// PublishExamYear публикует учебный год и пишет аудит.
func (s *Service) PublishExamYear(ctx context.Context, actor Actor, id uuid.UUID) (*content.ExamYear, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetExamYear(ctx, id)
	if err != nil {
		return nil, err
	}
	year, err := s.content.PublishExamYear(ctx, id)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "publish", "exam_year", &id, before, year)

	return year, nil
}

// DeleteExamYear удаляет учебный год и пишет аудит.
func (s *Service) DeleteExamYear(ctx context.Context, actor Actor, id uuid.UUID) error {
	if err := requireContent(actor); err != nil {
		return err
	}

	before, err := s.content.GetExamYear(ctx, id)
	if err != nil {
		return err
	}
	if err := s.content.DeleteExamYear(ctx, id); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "delete", "exam_year", &id, before, nil)

	return nil
}

// CreateKimNumber создаёт номер КИМ и пишет аудит.
func (s *Service) CreateKimNumber(ctx context.Context, actor Actor, in content.KimNumberInput) (*content.KimNumber, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	number, err := s.content.CreateKimNumber(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "create", "kim_number", &number.ID, nil, number)

	return number, nil
}

// UpdateKimNumber изменяет номер КИМ и пишет аудит.
func (s *Service) UpdateKimNumber(ctx context.Context, actor Actor, id uuid.UUID, in content.KimNumberInput) (*content.KimNumber, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetKimNumber(ctx, id)
	if err != nil {
		return nil, err
	}
	number, err := s.content.UpdateKimNumber(ctx, id, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update", "kim_number", &id, before, number)

	return number, nil
}

// UpdateKimNumberDescription изменяет только описание номера КИМ и пишет аудит.
func (s *Service) UpdateKimNumberDescription(ctx context.Context, actor Actor, id uuid.UUID, description string) (*content.KimNumber, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetKimNumber(ctx, id)
	if err != nil {
		return nil, err
	}
	number, err := s.content.UpdateKimNumberDescription(ctx, id, description)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update", "kim_number", &id, before, number)

	return number, nil
}

// DeleteKimNumber удаляет номер КИМ и пишет аудит.
func (s *Service) DeleteKimNumber(ctx context.Context, actor Actor, id uuid.UUID) error {
	if err := requireContent(actor); err != nil {
		return err
	}

	before, err := s.content.GetKimNumber(ctx, id)
	if err != nil {
		return err
	}
	if err := s.content.DeleteKimNumber(ctx, id); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "delete", "kim_number", &id, before, nil)

	return nil
}

// SetKimTopics заменяет связи тем и пишет аудит.
func (s *Service) SetKimTopics(ctx context.Context, actor Actor, kimNumberID uuid.UUID, topics []content.KimTopicInput) ([]content.KimTopic, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.ListKimTopics(ctx, kimNumberID)
	if err != nil {
		return nil, err
	}
	links, err := s.content.SetKimTopics(ctx, kimNumberID, topics)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "set_topics", "kim_number", &kimNumberID, before, links)

	return links, nil
}

// AttachKimTopicsFromFop добавляет связи тем по разметке ФОП и пишет аудит.
func (s *Service) AttachKimTopicsFromFop(ctx context.Context, actor Actor, kimNumberID uuid.UUID) (content.KimFopTopicsResult, []content.KimTopic, error) {
	if err := requireContent(actor); err != nil {
		return content.KimFopTopicsResult{}, nil, err
	}

	result, err := s.content.AttachKimTopicsFromFop(ctx, kimNumberID)
	if err != nil {
		return content.KimFopTopicsResult{}, nil, err
	}
	s.recordAudit(ctx, actor, "attach_kim_topics", "kim_number", &kimNumberID, nil,
		kimTopicsFromFopAudit{Added: result.Added, Existing: result.Existing})

	links, err := s.content.ListKimTopics(ctx, kimNumberID)
	if err != nil {
		return content.KimFopTopicsResult{}, nil, err
	}

	return result, links, nil
}

// kimTopicsFromFopAudit — результат привязки тем по ФОП для журнала аудита.
type kimTopicsFromFopAudit struct {
	Added    int `json:"added"`
	Existing int `json:"existing"`
}

// TransferKimTopicsToSubtopics переносит связи номера КИМ на подтемы и пишет аудит.
func (s *Service) TransferKimTopicsToSubtopics(ctx context.Context, actor Actor, in content.KimTopicTransferInput) ([]content.KimTopic, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.ListKimTopics(ctx, in.KimNumberID)
	if err != nil {
		return nil, err
	}
	links, err := s.content.TransferKimTopicsToSubtopics(ctx, in)
	if err != nil {
		return nil, err
	}
	topicID := in.TopicID
	s.recordAudit(ctx, actor, "transfer_kim_topics", "topic", &topicID, before, links)

	return links, nil
}

// CreateTopic создаёт тему и пишет аудит.
func (s *Service) CreateTopic(ctx context.Context, actor Actor, in content.TopicInput) (*content.Topic, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	topic, err := s.content.CreateTopic(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "create", "topic", &topic.ID, nil, topic)

	return topic, nil
}

// UpdateTopic изменяет тему и пишет аудит.
func (s *Service) UpdateTopic(ctx context.Context, actor Actor, id uuid.UUID, in content.TopicInput) (*content.Topic, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetTopic(ctx, id)
	if err != nil {
		return nil, err
	}
	topic, err := s.content.UpdateTopic(ctx, id, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update", "topic", &id, before, topic)

	return topic, nil
}

// DeleteTopic удаляет тему и пишет аудит.
func (s *Service) DeleteTopic(ctx context.Context, actor Actor, id uuid.UUID) error {
	if err := requireContent(actor); err != nil {
		return err
	}

	before, err := s.content.GetTopic(ctx, id)
	if err != nil {
		return err
	}
	if err := s.content.DeleteTopic(ctx, id); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "delete", "topic", &id, before, nil)

	return nil
}

// PrepareSubtopicPrompt собирает промпт генерации подтем и пишет аудит.
func (s *Service) PrepareSubtopicPrompt(ctx context.Context, actor Actor, topicID uuid.UUID) (*content.SubtopicPrompt, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	prompt, err := s.content.BuildSubtopicPrompt(ctx, topicID)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "prepare_subtopics_prompt", "topic", &topicID, nil, promptAudit{PromptFile: prompt.PromptFile})

	return prompt, nil
}

// GenerateSubtopics отправляет готовый промпт в модель и пишет аудит.
func (s *Service) GenerateSubtopics(ctx context.Context, actor Actor, topicID uuid.UUID) (*ai.GenerateTextResult, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.text == nil {
		return nil, errors.New("генерация текста не настроена")
	}

	prompt, err := s.content.BuildSubtopicPrompt(ctx, topicID)
	if err != nil {
		return nil, err
	}
	result, err := s.text.GenerateText(ctx, ai.TemplateGenerateSubtopics, prompt.Text, actor.ID)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "generate_subtopics", "topic", &topicID, nil, promptAudit{PromptFile: prompt.PromptFile, Model: result.Model})

	return result, nil
}

// ApplySubtopics разбирает ответ модели и заменяет подтемы темы одной транзакцией.
func (s *Service) ApplySubtopics(ctx context.Context, actor Actor, topicID uuid.UUID, raw string) (*content.SubtopicReplacement, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetTopic(ctx, topicID)
	if err != nil {
		return nil, err
	}
	replacement, err := s.content.ReplaceSubtopicsFromText(ctx, topicID, raw)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "replace_subtopics", "topic", &topicID, before, replacement)

	return replacement, nil
}

// promptAudit — краткая запись аудита подготовки и отправки промпта.
type promptAudit struct {
	PromptFile string `json:"prompt_file"`
	Model      string `json:"model,omitempty"`
}

// PrepareTheoryPrompt собирает промпт генерации теории и пишет аудит.
func (s *Service) PrepareTheoryPrompt(ctx context.Context, actor Actor, topicID uuid.UUID) (*content.TheoryPrompt, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	prompt, err := s.content.BuildTheoryPrompt(ctx, topicID)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "prepare_theory_prompt", "topic", &topicID, nil, promptAudit{PromptFile: prompt.PromptFile})

	return prompt, nil
}

// GenerateTheory отправляет готовый промпт теории в модель и пишет аудит.
func (s *Service) GenerateTheory(ctx context.Context, actor Actor, topicID uuid.UUID) (*ai.GenerateTextResult, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.text == nil {
		return nil, errors.New("генерация текста не настроена")
	}

	prompt, err := s.content.BuildTheoryPrompt(ctx, topicID)
	if err != nil {
		return nil, err
	}

	// Копия сохраняет исходный ответ модели нетронутым: в журнале AI уже
	// записан сырой ответ провайдера, а в интерфейс уходит нормализованный.
	return s.generateTheoryText(ctx, actor, topicID, prompt)
}

// CreateTheoryVersion создаёт версию теории и пишет аудит.
func (s *Service) CreateTheoryVersion(ctx context.Context, actor Actor, in content.TheoryInput) (*content.Theory, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	in.ContentMD = content.NormalizeIllustrations(in.ContentMD)
	theory, err := s.content.CreateTheoryVersion(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "create", "theory", &theory.ID, nil, theory)

	return theory, nil
}

// UpdateTheory изменяет черновую версию теории и пишет аудит.
func (s *Service) UpdateTheory(ctx context.Context, actor Actor, id uuid.UUID, in content.TheoryInput) (*content.Theory, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetTheory(ctx, id)
	if err != nil {
		return nil, err
	}
	in.ContentMD = content.NormalizeIllustrations(in.ContentMD)
	theory, err := s.content.UpdateTheory(ctx, id, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update", "theory", &id, before, theory)

	return theory, nil
}

// DeleteTheoryVersion удаляет черновую или архивную версию теории и пишет аудит.
func (s *Service) DeleteTheoryVersion(ctx context.Context, actor Actor, id uuid.UUID) error {
	if err := requireContent(actor); err != nil {
		return err
	}

	before, err := s.content.GetTheory(ctx, id)
	if err != nil {
		return err
	}
	if err := s.content.DeleteTheoryVersion(ctx, id); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "delete", "theory", &id, before, nil)

	return nil
}

// PublishTheory публикует теорию и пишет аудит.
func (s *Service) PublishTheory(ctx context.Context, actor Actor, id uuid.UUID) (*content.Theory, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	theory, err := s.content.PublishTheory(ctx, id)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "publish", "theory", &id, nil, theory)

	return theory, nil
}

// CreateTask создаёт задание и пишет аудит.
func (s *Service) CreateTask(ctx context.Context, actor Actor, in content.TaskInput) (*content.Task, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	task, err := s.content.CreateTask(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "create", "task", &task.ID, nil, task)

	return task, nil
}

// UpdateTask изменяет задание и пишет аудит.
func (s *Service) UpdateTask(ctx context.Context, actor Actor, id uuid.UUID, in content.TaskInput) (*content.Task, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetTask(ctx, id)
	if err != nil {
		return nil, err
	}
	task, err := s.content.UpdateTask(ctx, id, in, taskChangeActor(actor))
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update", "task", &id, before, task)

	return task, nil
}

// ReassignTasksTopic переназначает тему набора заданий и пишет аудит.
func (s *Service) ReassignTasksTopic(ctx context.Context, actor Actor, in content.ReassignTasksInput) (*content.ReassignTasksResult, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	result, err := s.content.ReassignTasksTopic(ctx, in, taskChangeActor(actor))
	if err != nil {
		return nil, err
	}
	target := in.TargetTopicID
	s.recordAudit(ctx, actor, "reassign_tasks", "topic", &target, in.Filter, result)

	return result, nil
}

// PublishTask публикует задание и пишет аудит.
func (s *Service) PublishTask(ctx context.Context, actor Actor, id uuid.UUID) (*content.Task, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetTask(ctx, id)
	if err != nil {
		return nil, err
	}
	task, err := s.content.PublishTask(ctx, id, taskChangeActor(actor))
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "publish", "task", &id, before, task)

	return task, nil
}

// ArchiveTask архивирует задание и пишет аудит.
func (s *Service) ArchiveTask(ctx context.Context, actor Actor, id uuid.UUID) (*content.Task, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetTask(ctx, id)
	if err != nil {
		return nil, err
	}
	task, err := s.content.ArchiveTask(ctx, id, taskChangeActor(actor))
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "archive", "task", &id, before, task)

	return task, nil
}

// DraftTask возвращает задание в черновик и пишет аудит.
func (s *Service) DraftTask(ctx context.Context, actor Actor, id uuid.UUID) (*content.Task, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetTask(ctx, id)
	if err != nil {
		return nil, err
	}
	task, err := s.content.DraftTask(ctx, id, taskChangeActor(actor))
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "draft", "task", &id, before, task)

	return task, nil
}

// ListTaskChanges возвращает историю изменений задания с email авторов.
func (s *Service) ListTaskChanges(ctx context.Context, actor Actor, taskID uuid.UUID, cursor *content.TaskChangeCursor, limit int) ([]TaskChange, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	changes, err := s.content.ListTaskChanges(ctx, taskID, cursor, limit)
	if err != nil {
		return nil, err
	}
	emails := make(map[uuid.UUID]string)
	result := make([]TaskChange, 0, len(changes))
	for _, change := range changes {
		email, ok := emails[change.ActorID]
		if !ok {
			email = s.taskChangeActorEmail(ctx, change.ActorID)
			emails[change.ActorID] = email
		}
		result = append(result, TaskChange{
			ID:         change.ID,
			CreatedAt:  change.CreatedAt,
			Action:     string(change.Action),
			ActorID:    change.ActorID,
			ActorRole:  change.ActorRole,
			ActorEmail: email,
			Changes:    change.Changes,
		})
	}

	return result, nil
}

func (s *Service) taskChangeActorEmail(ctx context.Context, id uuid.UUID) string {
	if s.users == nil {
		return ""
	}
	user, err := s.users.GetUser(ctx, id)
	if err != nil || user == nil || user.Status == auth.StatusAnonymized {
		return ""
	}

	return user.Email
}

// DeleteTask удаляет задание и пишет аудит.
func (s *Service) DeleteTask(ctx context.Context, actor Actor, id uuid.UUID) error {
	if err := requireContent(actor); err != nil {
		return err
	}

	before, err := s.content.GetTask(ctx, id)
	if err != nil {
		return err
	}
	if err := s.content.DeleteTask(ctx, id); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "delete", "task", &id, before, nil)

	return nil
}

// ImportTasks импортирует задания и пишет один аудит-отчёт.
func (s *Service) ImportTasks(ctx context.Context, actor Actor, items []content.ImportItem) (*content.ImportReport, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	report, err := s.content.ImportTasks(ctx, items)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "import", "task", nil, nil, report)

	return report, nil
}

// AddTaskAttachment сохраняет изображение задания и пишет аудит.
func (s *Service) AddTaskAttachment(ctx context.Context, actor Actor, taskID uuid.UUID, in content.TaskAttachmentInput) (*content.TaskAttachment, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	attachment, err := s.content.AddTaskAttachment(ctx, taskID, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "attach", "task", &taskID, nil, attachment)

	return attachment, nil
}

// DeleteTaskImage удаляет изображение задания, если на него больше нет ссылок.
func (s *Service) DeleteTaskImage(ctx context.Context, actor Actor, key string) error {
	if err := requireContent(actor); err != nil {
		return err
	}
	key = strings.TrimSpace(key)
	if !storage.ValidImageKey(key) {
		return &content.ValidationError{Field: "key", Message: "некорректный ключ изображения"}
	}
	if s.store == nil {
		return errors.New("хранилище изображений недоступно")
	}

	references, err := s.content.ImageReferences(ctx, key)
	if err != nil {
		return err
	}
	if len(references) > 0 {
		related := make([]content.RelatedObject, 0, len(references))
		for _, reference := range references {
			related = append(related, content.RelatedObject{
				Kind: reference.Kind, Filter: reference.Field, Count: reference.Count,
			})
		}
		return &content.DeleteConflictError{
			Message: "Нельзя удалить изображение: на него ещё ссылаются другие данные",
			Related: related,
		}
	}

	if err := s.store.Delete(ctx, key); err != nil {
		return fmt.Errorf("удалить изображение: %w", err)
	}
	s.recordAudit(ctx, actor, "delete_image", "task_image", nil, nil, map[string]string{"storage_key": key})

	return nil
}

// CreateVariant создаёт вариант и пишет аудит.
func (s *Service) CreateVariant(ctx context.Context, actor Actor, in content.VariantInput) (*content.Variant, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	variant, err := s.content.CreateVariant(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "create", "variant", &variant.ID, nil, variant)

	return variant, nil
}

// GenerateVariant генерирует вариант и пишет аудит.
func (s *Service) GenerateVariant(ctx context.Context, actor Actor, in content.GenerateVariantInput) (*content.Variant, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	variant, err := s.content.GenerateVariant(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "generate", "variant", &variant.ID, nil, variant)

	return variant, nil
}

// GenerateFullMockVariant собирает полный пробник и пишет аудит.
func (s *Service) GenerateFullMockVariant(ctx context.Context, actor Actor, in content.FullMockVariantInput) (*content.Variant, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	variant, err := s.content.GenerateFullMockVariant(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "generate_full", "variant", &variant.ID, nil, variant)

	return variant, nil
}

// PublishVariant публикует вариант и пишет аудит.
func (s *Service) PublishVariant(ctx context.Context, actor Actor, id uuid.UUID) (*content.Variant, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetVariant(ctx, id)
	if err != nil {
		return nil, err
	}
	variant, err := s.content.PublishVariant(ctx, id)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "publish", "variant", &id, before, variant)

	return variant, nil
}

// DraftVariant возвращает вариант в черновик и пишет аудит.
func (s *Service) DraftVariant(ctx context.Context, actor Actor, id uuid.UUID) (*content.Variant, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetVariant(ctx, id)
	if err != nil {
		return nil, err
	}
	variant, err := s.content.DraftVariant(ctx, id)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "draft", "variant", &id, before, variant)

	return variant, nil
}

// DeleteVariant удаляет вариант и пишет аудит.
func (s *Service) DeleteVariant(ctx context.Context, actor Actor, id uuid.UUID) error {
	if err := requireContent(actor); err != nil {
		return err
	}

	before, err := s.content.GetVariant(ctx, id)
	if err != nil {
		return err
	}
	if err := s.content.DeleteVariant(ctx, id); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "delete", "variant", &id, before, nil)

	return nil
}

// CreateRubric создаёт рубрику и пишет аудит.
func (s *Service) CreateRubric(ctx context.Context, actor Actor, in content.RubricInput) (*content.Rubric, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	rubric, err := s.content.CreateRubric(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "create", "rubric", &rubric.ID, nil, rubric)

	return rubric, nil
}

// UpdateRubric создаёт новую версию рубрики и пишет аудит.
func (s *Service) UpdateRubric(ctx context.Context, actor Actor, id uuid.UUID, criteria content.RubricCriteria) (*content.Rubric, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetRubric(ctx, id)
	if err != nil {
		return nil, err
	}
	rubric, err := s.content.UpdateRubric(ctx, id, criteria)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update", "rubric", &rubric.ID, before, rubric)

	return rubric, nil
}

// PublishRubric публикует рубрику и пишет аудит.
func (s *Service) PublishRubric(ctx context.Context, actor Actor, id uuid.UUID) (*content.Rubric, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.GetRubric(ctx, id)
	if err != nil {
		return nil, err
	}
	rubric, err := s.content.PublishRubric(ctx, id)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "publish", "rubric", &id, before, rubric)

	return rubric, nil
}

// ReplaceScoreScales сохраняет шкалу и пишет аудит.
func (s *Service) ReplaceScoreScales(ctx context.Context, actor Actor, in content.ScoreScaleInput) ([]content.ScoreScale, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	before, err := s.content.ListScoreScales(ctx, in.ExamYearID)
	if err != nil {
		return nil, err
	}
	scales, err := s.content.ReplaceScoreScales(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "replace", "score_scale", &in.ExamYearID, before, scales)

	return scales, nil
}

// ListPrompts возвращает шаблоны промптов.
func (s *Service) ListPrompts(ctx context.Context, actor Actor, filter ai.TemplateFilter) ([]ai.Template, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.prompts == nil {
		return nil, errors.New("AI не подключён")
	}

	return s.prompts.ListTemplates(ctx, filter)
}

// GetPrompt возвращает шаблон промпта.
func (s *Service) GetPrompt(ctx context.Context, actor Actor, id uuid.UUID) (*ai.Template, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.prompts == nil {
		return nil, errors.New("AI не подключён")
	}

	return s.prompts.GetTemplate(ctx, id)
}

// CreatePromptVersion создаёт черновик новой версии шаблона и пишет аудит.
func (s *Service) CreatePromptVersion(ctx context.Context, actor Actor, in ai.TemplateInput) (*ai.Template, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.prompts == nil {
		return nil, errors.New("AI не подключён")
	}
	in.Code = strings.TrimSpace(in.Code)
	in.CreatedBy = &actor.ID
	template, err := s.prompts.CreateTemplateVersion(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "create", "prompt", &template.ID, nil, template)

	return template, nil
}

// ActivatePrompt делает версию шаблона действующей и пишет аудит.
func (s *Service) ActivatePrompt(ctx context.Context, actor Actor, id uuid.UUID) (*ai.Template, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.prompts == nil {
		return nil, errors.New("AI не подключён")
	}
	before, err := s.prompts.GetTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	template, err := s.prompts.ActivateTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "activate", "prompt", &id, before, template)

	return template, nil
}

// TestPrompt запускает выбранную версию шаблона без изменения действующей.
func (s *Service) TestPrompt(ctx context.Context, actor Actor, id uuid.UUID, in ai.TestTemplateInput) (*ai.ExtendedCheckResult, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.prompts == nil {
		return nil, errors.New("AI не подключён")
	}

	return s.prompts.TestTemplate(ctx, id, in)
}

// ListReviews возвращает административную очередь проверки.
func (s *Service) ListReviews(ctx context.Context, actor Actor, filter review.ListFilter) ([]review.QueueItem, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.reviews == nil {
		return nil, errors.New("очередь проверки не подключена")
	}

	return s.reviews.List(ctx, filter)
}

// GetReview возвращает работу очереди.
func (s *Service) GetReview(ctx context.Context, actor Actor, id uuid.UUID) (*review.QueueItem, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.reviews == nil {
		return nil, errors.New("очередь проверки не подключена")
	}

	return s.reviews.Get(ctx, id)
}

// AssignReview закрепляет работу за методистом и пишет аудит.
func (s *Service) AssignReview(ctx context.Context, actor Actor, id uuid.UUID) (*review.QueueItem, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.reviews == nil {
		return nil, errors.New("очередь проверки не подключена")
	}
	item, err := s.reviews.Assign(ctx, id, actor.ID)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "assign", "review", &id, nil, item)

	return item, nil
}

// DecideReview применяет решение методиста к учебному циклу и пишет аудит.
func (s *Service) DecideReview(ctx context.Context, actor Actor, id uuid.UUID, points float64, comment string, criteria []learning.CriterionAward) (*review.Decision, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.reviews == nil || s.learning == nil {
		return nil, errors.New("очередь проверки не подключена")
	}

	var (
		item     *review.QueueItem
		decision *review.Decision
	)
	// Решение, закрытие очереди, апелляции и учебные результаты применяются
	// в одной транзакции: отклонённая операция не меняет ни балл, ни освоение.
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		found, err := s.reviews.GetTx(ctx, q, id)
		if err != nil {
			return err
		}
		item = found
		if err := s.learning.ApplyDecisionTx(ctx, q, item.RefID, points, comment, criteria); err != nil {
			return err
		}
		applied, err := s.reviews.DecideTx(ctx, q, review.DecideInput{
			QueueID: id, ReviewerID: actor.ID, AwardedPoints: points, Comment: comment,
		})
		if err != nil {
			return err
		}
		decision = applied

		return nil
	}); err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "decide", "review", &id, item, decision)

	return decision, nil
}

// ReturnReview возвращает работу на повторную проверку и пишет аудит.
func (s *Service) ReturnReview(ctx context.Context, actor Actor, id uuid.UUID) (*review.QueueItem, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.reviews == nil {
		return nil, errors.New("очередь проверки не подключена")
	}
	item, err := s.reviews.Return(ctx, id, actor.ID)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "return", "review", &id, nil, item)

	return item, nil
}

// GetKesSnapshot возвращает снимок кодификатора учебного года.
func (s *Service) GetKesSnapshot(ctx context.Context, actor Actor, examYearID uuid.UUID) (*content.KesSnapshotView, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	return s.content.GetKesSnapshot(ctx, examYearID)
}

// PreviewKesImport загружает снимок источника и пишет аудит попытки импорта.
func (s *Service) PreviewKesImport(ctx context.Context, actor Actor, examYearID uuid.UUID) (*content.KesImportPreview, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	preview, err := s.content.PreviewKesImport(ctx, examYearID)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "import", "kes_codifier", &examYearID, nil, preview)

	return preview, nil
}

// ApplyKesImport применяет снимок источника и пишет аудит.
func (s *Service) ApplyKesImport(ctx context.Context, actor Actor, examYearID uuid.UUID, sourceHash []byte) (*content.KesImportResult, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	result, err := s.content.ApplyKesImport(ctx, examYearID, sourceHash)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "apply", "kes_codifier", &examYearID, nil, result)

	return result, nil
}

// PreviewKesTopicGeneration строит предпросмотр генерации тем и пишет аудит.
func (s *Service) PreviewKesTopicGeneration(ctx context.Context, actor Actor, examYearID uuid.UUID) (*content.KesTopicGenerationPreview, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	preview, err := s.content.PreviewKesTopicGeneration(ctx, examYearID)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "generate_topics", "kes_codifier", &examYearID, nil, preview)

	return preview, nil
}

// ApplyKesTopicGeneration создаёт темы из снимка и пишет аудит.
func (s *Service) ApplyKesTopicGeneration(ctx context.Context, actor Actor, examYearID uuid.UUID) (*content.KesTopicGenerationResult, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	result, err := s.content.ApplyKesTopicGeneration(ctx, examYearID)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "generate_topics", "kes_codifier", &examYearID, nil, result)

	return result, nil
}

// BindKesElementTopic меняет привязку элемента снимка к теме и пишет аудит.
func (s *Service) BindKesElementTopic(ctx context.Context, actor Actor, elementID uuid.UUID, topicID *uuid.UUID) (*content.KesElement, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	element, err := s.content.BindKesElementTopic(ctx, elementID, topicID)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "bind_topic", "kes_codifier", &elementID, nil, element)

	return element, nil
}

// ListFopDocuments возвращает редакции документов ФОП.
func (s *Service) ListFopDocuments(ctx context.Context, actor Actor) ([]content.FopDocument, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	return s.content.ListFopDocuments(ctx)
}

// ListFopChapters возвращает главы документа ФОП.
func (s *Service) ListFopChapters(ctx context.Context, actor Actor, documentID uuid.UUID) ([]content.FopChapter, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	return s.content.ListFopChapters(ctx, documentID)
}

// GetFopChapterTree возвращает дерево главы ФОП.
func (s *Service) GetFopChapterTree(ctx context.Context, actor Actor, documentID uuid.UUID, chapterCode string) (*content.FopChapterTree, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	return s.content.GetFopChapterTree(ctx, documentID, chapterCode)
}

// PreviewFopImport проверяет файл главы и пишет аудит попытки импорта.
func (s *Service) PreviewFopImport(ctx context.Context, actor Actor, filename string, data []byte) (*content.FopImportPreview, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	preview, err := s.content.PreviewFopImport(ctx, filename, data)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "import", "fop_chapter", preview.DocumentID, nil, preview)

	return preview, nil
}

// ApplyFopImport применяет файл главы и пишет аудит с результатом.
func (s *Service) ApplyFopImport(ctx context.Context, actor Actor, filename string, data, expectedHash []byte, confirmOverwrite bool) (*content.FopImportResult, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	result, err := s.content.ApplyFopImport(ctx, filename, data, expectedHash, confirmOverwrite)
	if err != nil {
		return nil, err
	}
	entityID := result.DocumentID
	s.recordAudit(ctx, actor, "apply", "fop_chapter", &entityID, nil, result)

	return result, nil
}

// UpdateFopNode изменяет допустимые поля узла ФОП и пишет аудит.
func (s *Service) UpdateFopNode(ctx context.Context, actor Actor, id uuid.UUID, patch content.FopNodePatch) (*content.FopNode, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	node, err := s.content.UpdateFopNode(ctx, id, patch)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update", "fop_node", &id, nil, node)

	return node, nil
}

// UpdateFopTableRow изменяет допустимые поля строки таблицы ФОП и пишет аудит.
func (s *Service) UpdateFopTableRow(ctx context.Context, actor Actor, id uuid.UUID, patch content.FopTableRowPatch) (*content.FopTableRow, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	row, err := s.content.UpdateFopTableRow(ctx, id, patch)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update", "fop_row", &id, nil, row)

	return row, nil
}

// kimFopLinksAuditResult — результат попытки предпросмотра или применения связей
// для журнала аудита.
type kimFopLinksAuditResult struct {
	ExamYearID       uuid.UUID  `json:"exam_year_id"`
	Success          bool       `json:"success"`
	Error            string     `json:"error,omitempty"`
	FopDocumentID    *uuid.UUID `json:"fop_document_id,omitempty"`
	LinkCount        int        `json:"link_count"`
	Added            int        `json:"added"`
	Removed          int        `json:"removed"`
	Unchanged        bool       `json:"unchanged"`
	ValidationErrors int        `json:"validation_errors"`
}

// GetKimFopLinks возвращает связи номеров КИМ с кодами ФОП за учебный год.
func (s *Service) GetKimFopLinks(ctx context.Context, actor Actor, examYearID uuid.UUID) (*content.KimFopLinksView, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	return s.content.GetKimFopLinks(ctx, examYearID)
}

// PreviewKimFopLinksImport проверяет файл связей и пишет аудит попытки.
func (s *Service) PreviewKimFopLinksImport(ctx context.Context, actor Actor, examYearID uuid.UUID, filename string, data []byte) (*content.KimFopLinksPreview, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	preview, err := s.content.PreviewKimFopLinksImport(ctx, examYearID, filename, data)
	if err != nil {
		s.recordAudit(ctx, actor, "preview", "kim_fop_links", &examYearID, nil,
			kimFopLinksAuditResult{ExamYearID: examYearID, Success: false, Error: err.Error()})
		return nil, err
	}
	var documentID *uuid.UUID
	if preview.FopDocument != nil {
		id := preview.FopDocument.ID
		documentID = &id
	}
	s.recordAudit(ctx, actor, "preview", "kim_fop_links", &examYearID, nil, kimFopLinksAuditResult{
		ExamYearID: examYearID, Success: true, FopDocumentID: documentID,
		LinkCount: preview.LinkCount, Added: len(preview.Added), Removed: len(preview.Removed),
		Unchanged: preview.Unchanged, ValidationErrors: len(preview.Errors),
	})

	return preview, nil
}

// ApplyKimFopLinksImport применяет снимок связей и пишет аудит попытки.
func (s *Service) ApplyKimFopLinksImport(ctx context.Context, actor Actor, examYearID uuid.UUID, filename string, data, expectedHash []byte, expectedDocumentID uuid.UUID) (*content.KimFopLinksApplyResult, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	result, err := s.content.ApplyKimFopLinksImport(ctx, examYearID, filename, data, expectedHash, expectedDocumentID)
	if err != nil {
		s.recordAudit(ctx, actor, "apply", "kim_fop_links", &examYearID, nil,
			kimFopLinksAuditResult{ExamYearID: examYearID, Success: false, Error: err.Error()})
		return nil, err
	}
	var documentID *uuid.UUID
	if result.FopDocument != nil {
		id := result.FopDocument.ID
		documentID = &id
	}
	s.recordAudit(ctx, actor, "apply", "kim_fop_links", &examYearID, nil, kimFopLinksAuditResult{
		ExamYearID: examYearID, Success: true, FopDocumentID: documentID,
		LinkCount: result.LinkCount, Added: len(result.Added), Removed: len(result.Removed),
		Unchanged: result.Unchanged,
	})

	return result, nil
}

func (s *Service) recordAudit(ctx context.Context, actor Actor, action, entity string, entityID *uuid.UUID, before, after any) {
	if err := s.RecordAudit(ctx, actor, action, entity, entityID, before, after); err != nil {
		s.logger.Error("не удалось записать аудит", "error", err, "action", action, "entity", entity)
	}
}

// RecordAudit записывает запись аудита и возвращает ошибку; экспортирован для других модулей.
func (s *Service) RecordAudit(ctx context.Context, actor Actor, action, entity string, entityID *uuid.UUID, before, after any) error {
	id, err := ids.New()
	if err != nil {
		return fmt.Errorf("сгенерировать идентификатор записи аудита: %w", err)
	}

	entry := &AuditEntry{
		ID:        id,
		ActorID:   actor.ID,
		ActorRole: string(actor.Role),
		Action:    action,
		Entity:    entity,
		EntityID:  entityID,
		IP:        actor.IP,
		CreatedAt: s.clock.Now(),
	}
	if before != nil {
		entry.Before = mustJSON(before, s.logger)
	}
	if after != nil {
		entry.After = mustJSON(after, s.logger)
	}

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		return s.repo.InsertAudit(ctx, q, entry)
	}); err != nil {
		return fmt.Errorf("записать запись аудита: %w", err)
	}

	return nil
}

func taskChangeActor(actor Actor) *content.TaskChangeActor {
	return &content.TaskChangeActor{ID: actor.ID, Role: string(actor.Role)}
}

func requireContent(actor Actor) error {
	if actor.Role != auth.RoleMethodist && actor.Role != auth.RoleAdmin {
		return ErrForbidden
	}

	return nil
}

func requireAdmin(actor Actor) error {
	if actor.Role != auth.RoleAdmin {
		return ErrForbidden
	}

	return nil
}

func mustJSON(value any, logger *slog.Logger) json.RawMessage {
	data, err := json.Marshal(value)
	if err != nil {
		logger.Error("не удалось сериализовать аудит", "error", err)
		return nil
	}

	return data
}

// ImportJobDetail — карточка работы импорта со счётчиками и причинами.
type ImportJobDetail struct {
	Job     *content.ImportJob
	Counts  map[content.ImportItemStatus]int
	Reasons []content.ImportReasonCount
}

// ImportItemCard — карточка элемента импорта со снимками внешних решений.
type ImportItemCard struct {
	Item     *content.ImportQueueItem
	Matches  []content.ExternalTaskMatch
	External map[uuid.UUID]*content.ExternalTask
}

// CreateImportJob создаёт работу импорта.
func (s *Service) CreateImportJob(ctx context.Context, actor Actor, in content.ImportJobInput) (*content.ImportJob, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	in.CreatedBy = &actor.ID
	job, err := s.content.CreateImportJob(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "create", "import_job", &job.ID, nil, job)

	return job, nil
}

// CloneExamYear переносит задания прошлого года в новый.
func (s *Service) CloneExamYear(ctx context.Context, actor Actor, sourceYearID, targetYearID uuid.UUID) (*content.ExamYearCloneReport, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	report, err := s.content.CloneExamYear(ctx, sourceYearID, targetYearID, &actor.ID)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "clone", "exam_year", &targetYearID, nil, report)

	return report, nil
}

// GetImportPreset возвращает сохранённые настройки источника для трека.
func (s *Service) GetImportPreset(ctx context.Context, actor Actor, examYearID uuid.UUID) (*content.ImportPreset, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}

	return s.content.GetImportPreset(ctx, examYearID)
}

// ListImportJobs возвращает список работ импорта.
func (s *Service) ListImportJobs(ctx context.Context, actor Actor, filter content.ImportJobFilter) ([]content.ImportJob, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	return s.content.ListImportJobs(ctx, filter)
}

// GetImportJobDetail возвращает работу со счётчиками и причинами.
func (s *Service) GetImportJobDetail(ctx context.Context, actor Actor, id uuid.UUID) (*ImportJobDetail, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	job, err := s.content.GetImportJob(ctx, id)
	if err != nil {
		return nil, err
	}
	counts, err := s.content.ImportItemCounts(ctx, id)
	if err != nil {
		return nil, err
	}
	reasons, err := s.content.ImportReviewReport(ctx, id)
	if err != nil {
		return nil, err
	}

	return &ImportJobDetail{Job: job, Counts: counts, Reasons: reasons}, nil
}

// StartImportJob запускает работу импорта.
func (s *Service) StartImportJob(ctx context.Context, actor Actor, id uuid.UUID) (*content.ImportJob, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}

	return s.changeImportStatus(ctx, actor, id, "start", s.content.StartImportJob)
}

// PauseImportJob ставит работу на паузу.
func (s *Service) PauseImportJob(ctx context.Context, actor Actor, id uuid.UUID) (*content.ImportJob, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}

	return s.changeImportStatus(ctx, actor, id, "pause", s.content.PauseImportJob)
}

// ResumeImportJob возобновляет работу.
func (s *Service) ResumeImportJob(ctx context.Context, actor Actor, id uuid.UUID) (*content.ImportJob, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}

	return s.changeImportStatus(ctx, actor, id, "resume", s.content.ResumeImportJob)
}

// CancelImportJob отменяет работу.
func (s *Service) CancelImportJob(ctx context.Context, actor Actor, id uuid.UUID) (*content.ImportJob, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}

	return s.changeImportStatus(ctx, actor, id, "cancel", s.content.CancelImportJob)
}

// DeleteImportJob удаляет работу без прогресса и пишет аудит.
func (s *Service) DeleteImportJob(ctx context.Context, actor Actor, id uuid.UUID) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}

	before, err := s.content.GetImportJob(ctx, id)
	if err != nil {
		return err
	}
	if err := s.content.DeleteImportJob(ctx, id); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "delete", "import_job", &id, before, nil)

	return nil
}

func (s *Service) changeImportStatus(ctx context.Context, actor Actor, id uuid.UUID, action string, change func(context.Context, uuid.UUID) (*content.ImportJob, error)) (*content.ImportJob, error) {
	before, err := s.content.GetImportJob(ctx, id)
	if err != nil {
		return nil, err
	}
	job, err := change(ctx, id)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, action, "import_job", &id, before, job)

	return job, nil
}

// ListImportItems возвращает элементы работы.
func (s *Service) ListImportItems(ctx context.Context, actor Actor, filter content.ImportItemFilter) ([]content.ImportQueueItem, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	return s.content.ListImportItems(ctx, filter)
}

// GetImportItemCard возвращает элемент с привязками внешних решений.
func (s *Service) GetImportItemCard(ctx context.Context, actor Actor, id uuid.UUID) (*ImportItemCard, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	item, err := s.content.GetImportItem(ctx, id)
	if err != nil {
		return nil, err
	}
	matches, err := s.content.ListExternalMatches(ctx, id)
	if err != nil {
		return nil, err
	}
	external := make(map[uuid.UUID]*content.ExternalTask, len(matches))
	for _, match := range matches {
		if _, ok := external[match.ExternalTaskID]; ok {
			continue
		}
		task, err := s.content.GetExternalTask(ctx, match.ExternalTaskID)
		if err != nil {
			return nil, err
		}
		external[match.ExternalTaskID] = task
	}

	return &ImportItemCard{Item: item, Matches: matches, External: external}, nil
}

// RetryImportItem возвращает элемент импорта в очередь на повторную обработку.
func (s *Service) RetryImportItem(ctx context.Context, actor Actor, id uuid.UUID) (*content.ImportQueueItem, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	item, err := s.content.RetryImportItem(ctx, id)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "retry", "import_item", &id, nil, item)

	return item, nil
}

// UpdateImportItemMapping исправляет тип ответа, номер КИМ и тему элемента импорта.
func (s *Service) UpdateImportItemMapping(ctx context.Context, actor Actor, id uuid.UUID, in content.ImportItemMappingInput) (*content.ImportQueueItem, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	before, err := s.content.GetImportItem(ctx, id)
	if err != nil {
		return nil, err
	}
	item, err := s.content.UpdateImportItemMapping(ctx, id, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update_mapping", "import_item", &id, before, item)

	return item, nil
}

// ConfirmImportItemAnswer вручную подтверждает ответ элемента и создаёт задание.
func (s *Service) ConfirmImportItemAnswer(ctx context.Context, actor Actor, id uuid.UUID, answer string) (*content.ImportQueueItem, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	item, err := s.content.ConfirmImportItemAnswer(ctx, id, answer, &actor.ID)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "confirm_answer", "import_item", &id, nil, item)

	return item, nil
}

// CreateTaskDraftFromImportItem создаёт неполный черновик задания из элемента импорта.
func (s *Service) CreateTaskDraftFromImportItem(ctx context.Context, actor Actor, id uuid.UUID) (*content.ImportQueueItem, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	item, err := s.content.CreateTaskDraftFromImportItem(ctx, id, &actor.ID)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "create_draft", "import_item", &id, nil, item)

	return item, nil
}

// DecideImportMatch принимает или отклоняет привязку внешнего снимка.
func (s *Service) DecideImportMatch(ctx context.Context, actor Actor, id uuid.UUID, decision content.ExternalMatchStatus) (*content.ExternalTaskMatch, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	match, err := s.content.DecideExternalMatch(ctx, id, decision, &actor.ID)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "decide", "external_match", &id, nil, match)

	return match, nil
}

// ListAIRequests возвращает журнал обращений к AI-провайдеру и общее число записей.
func (s *Service) ListAIRequests(ctx context.Context, actor Actor, filter ai.RequestFilter) ([]ai.Request, int, error) {
	if err := requireContent(actor); err != nil {
		return nil, 0, err
	}
	if s.prompts == nil {
		return nil, 0, errors.New("AI не подключён")
	}
	items, err := s.prompts.ListRequests(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.prompts.CountRequests(ctx, filter)
	if err != nil {
		return nil, 0, err
	}

	return items, total, nil
}

// AIUsageHistory возвращает суточную статистику AI.
func (s *Service) AIUsageHistory(ctx context.Context, actor Actor, filter ai.UsageFilter) ([]ai.UsageDaily, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.prompts == nil {
		return nil, errors.New("AI не подключён")
	}

	return s.prompts.UsageHistory(ctx, filter)
}

package content

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"oge-ege/internal/grading"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
	"oge-ege/internal/shared/markdown"
	"oge-ege/internal/shared/storage"
)

// TxManager выполняет функцию в транзакции.
type TxManager interface {
	WithTx(ctx context.Context, fn func(q db.Querier) error) error
}

// Shuffler перемешивает срез заданий; подменяется в тестах.
type Shuffler interface {
	Shuffle(n int, swap func(i, j int))
}

type lockedShuffler struct {
	mu sync.Mutex
	r  *rand.Rand
}

func (s *lockedShuffler) Shuffle(n int, swap func(i, j int)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.r.Shuffle(n, swap)
}

// Service содержит сценарии модуля content.
type Service struct {
	repo          Repository
	db            db.Querier
	tx            TxManager
	clock         clock.Clock
	shuffler      Shuffler
	logger        *slog.Logger
	budget        AIBudget
	kesLoader     KesTreeLoader
	usage         UsageChecker
	goalUsage     GoalUsageChecker
	imageUsage    ImageUsageChecker
	drawingUsage  DrawingUsageChecker
	forecastUsage ForecastUsageChecker
	billingUsage  BillingUsageChecker
	imageStore    storage.Store
	imageClient   *http.Client
}

// NewService создаёт сервис content.
func NewService(repo Repository, database db.Querier, tx TxManager, clk clock.Clock, shuffler Shuffler, logger *slog.Logger) *Service {
	if shuffler == nil {
		shuffler = &lockedShuffler{r: rand.New(rand.NewSource(time.Now().UnixNano()))}
	}

	return &Service{
		repo:     repo,
		db:       database,
		tx:       tx,
		clock:    clk,
		shuffler: shuffler,
		logger:   logger,
	}
}

// CreateExam создаёт черновик трека.
func (s *Service) CreateExam(ctx context.Context, in ExamInput) (*Exam, error) {
	code, err := required("code", in.Code)
	if err != nil {
		return nil, err
	}
	title, err := required("title", in.Title)
	if err != nil {
		return nil, err
	}
	subject, err := required("subject", in.Subject)
	if err != nil {
		return nil, err
	}
	if !ValidSubject(subject) {
		return nil, invalid("subject", "неизвестный предмет")
	}
	promptFile, err := validatePromptFile("subtopic_prompt_file", in.SubtopicPromptFile)
	if err != nil {
		return nil, err
	}
	theoryPromptFile, err := validatePromptFile("theory_prompt_file", in.TheoryPromptFile)
	if err != nil {
		return nil, err
	}
	if err := validateGrade("", "target_grade", in.TargetGrade); err != nil {
		return nil, err
	}

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	exam := &Exam{
		ID:                 id,
		Code:               code,
		Title:              title,
		Subject:            subject,
		Status:             StatusDraft,
		SubtopicPromptFile: promptFile,
		TheoryPromptFile:   theoryPromptFile,
		TargetGrade:        in.TargetGrade,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	if err := s.repo.CreateExam(ctx, s.db, exam); err != nil {
		return nil, err
	}

	return exam, nil
}

// UpdateExam изменяет данные трека.
func (s *Service) UpdateExam(ctx context.Context, id uuid.UUID, in ExamInput) (*Exam, error) {
	code, err := required("code", in.Code)
	if err != nil {
		return nil, err
	}
	title, err := required("title", in.Title)
	if err != nil {
		return nil, err
	}
	subject, err := required("subject", in.Subject)
	if err != nil {
		return nil, err
	}
	if !ValidSubject(subject) {
		return nil, invalid("subject", "неизвестный предмет")
	}
	promptFile, err := validatePromptFile("subtopic_prompt_file", in.SubtopicPromptFile)
	if err != nil {
		return nil, err
	}
	theoryPromptFile, err := validatePromptFile("theory_prompt_file", in.TheoryPromptFile)
	if err != nil {
		return nil, err
	}
	if err := validateGrade("", "target_grade", in.TargetGrade); err != nil {
		return nil, err
	}

	exam, err := s.repo.GetExam(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	exam.Code = code
	exam.Title = title
	exam.Subject = subject
	exam.SubtopicPromptFile = promptFile
	exam.TheoryPromptFile = theoryPromptFile
	exam.TargetGrade = in.TargetGrade
	exam.UpdatedAt = s.clock.Now()

	if err := s.repo.UpdateExam(ctx, s.db, exam); err != nil {
		return nil, err
	}

	return exam, nil
}

// GetExam возвращает трек по идентификатору.
func (s *Service) GetExam(ctx context.Context, id uuid.UUID) (*Exam, error) {
	return s.repo.GetExam(ctx, s.db, id)
}

// GetExamByCode возвращает трек по коду.
func (s *Service) GetExamByCode(ctx context.Context, code string) (*Exam, error) {
	return s.repo.GetExamByCode(ctx, s.db, strings.TrimSpace(code))
}

// ListExams возвращает страницу треков.
func (s *Service) ListExams(ctx context.Context, filter ExamFilter) ([]Exam, error) {
	return s.repo.ListExams(ctx, s.db, filter)
}

// ListPublishedExams возвращает опубликованные треки.
func (s *Service) ListPublishedExams(ctx context.Context) ([]Exam, error) {
	return s.repo.ListPublishedExams(ctx, s.db)
}

// UnpublishExam снимает трек с публикации, если нет действующих подписок.
func (s *Service) UnpublishExam(ctx context.Context, id uuid.UUID) (*Exam, error) {
	exam, err := s.repo.GetExam(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if exam.Status == StatusPublished && s.billingUsage != nil {
		usage, err := s.billingUsage.ExamBillingUsage(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("проверить подписки трека: %w", err)
		}
		if usage.ActiveSubscriptions > 0 {
			return nil, &DeleteConflictError{
				Message: "Нельзя снять трек с публикации: есть действующие подписки",
				Related: []RelatedObject{{
					Kind: RelatedSubscriptions, Filter: "exam_id", ID: id, Count: usage.ActiveSubscriptions,
				}},
			}
		}
	}
	now := s.clock.Now()
	if err := s.repo.SetExamStatus(ctx, s.db, id, StatusDraft, now); err != nil {
		return nil, err
	}
	exam.Status = StatusDraft
	exam.UpdatedAt = now

	return exam, nil
}

// PublishExam публикует трек.
func (s *Service) PublishExam(ctx context.Context, id uuid.UUID) (*Exam, error) {
	exam, err := s.repo.GetExam(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	if err := s.repo.SetExamStatus(ctx, s.db, id, StatusPublished, now); err != nil {
		return nil, err
	}
	exam.Status = StatusPublished
	exam.UpdatedAt = now

	return exam, nil
}

// DeleteExam удаляет черновик трека.
func (s *Service) DeleteExam(ctx context.Context, id uuid.UUID) error {
	exam, err := s.repo.GetExam(ctx, s.db, id)
	if err != nil {
		return err
	}
	if exam.Status == StatusPublished {
		return &DeleteConflictError{Message: "Нельзя удалить опубликованный трек"}
	}

	blockers, err := s.deleteBlockers(ctx, DeleteTargetExam, id)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		return &DeleteConflictError{Message: "Нельзя удалить трек: есть связанные данные", Related: blockers}
	}

	return s.repo.DeleteExam(ctx, s.db, id)
}

// IsExamAvailable сообщает, существует ли трек и опубликован ли он.
func (s *Service) IsExamAvailable(ctx context.Context, id uuid.UUID) (bool, error) {
	exam, err := s.repo.GetExam(ctx, s.db, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	return exam.Status == StatusPublished, nil
}

// CreateExamYear создаёт черновик учебного года.
func (s *Service) CreateExamYear(ctx context.Context, in ExamYearInput) (*ExamYear, error) {
	if _, err := s.repo.GetExam(ctx, s.db, in.ExamID); err != nil {
		return nil, invalid("exam_id", "трек не найден")
	}
	if err := validateYear(in.Year); err != nil {
		return nil, err
	}
	if err := validateDuration(in.DurationMinutes); err != nil {
		return nil, err
	}

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	year := &ExamYear{
		ID:              id,
		ExamID:          in.ExamID,
		Year:            in.Year,
		DurationMinutes: in.DurationMinutes,
		Status:          StatusDraft,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	if err := s.repo.CreateExamYear(ctx, s.db, year); err != nil {
		return nil, err
	}

	return year, nil
}

// UpdateExamYear изменяет учебный год.
func (s *Service) UpdateExamYear(ctx context.Context, id uuid.UUID, in ExamYearInput) (*ExamYear, error) {
	if err := validateYear(in.Year); err != nil {
		return nil, err
	}
	if err := validateDuration(in.DurationMinutes); err != nil {
		return nil, err
	}

	year, err := s.repo.GetExamYear(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	year.Year = in.Year
	year.DurationMinutes = in.DurationMinutes
	year.UpdatedAt = s.clock.Now()

	if err := s.repo.UpdateExamYear(ctx, s.db, year); err != nil {
		return nil, err
	}

	return year, nil
}

// GetExamYear возвращает учебный год.
func (s *Service) GetExamYear(ctx context.Context, id uuid.UUID) (*ExamYear, error) {
	return s.repo.GetExamYear(ctx, s.db, id)
}

// GetExamYearByYear возвращает учебный год трека.
func (s *Service) GetExamYearByYear(ctx context.Context, examID uuid.UUID, year int) (*ExamYear, error) {
	return s.repo.GetExamYearByYear(ctx, s.db, examID, year)
}

// GetLatestPublishedExamYear возвращает последний опубликованный учебный год трека.
func (s *Service) GetLatestPublishedExamYear(ctx context.Context, examID uuid.UUID) (*ExamYear, error) {
	return s.repo.GetLatestPublishedExamYear(ctx, s.db, examID)
}

// ListExamYears возвращает страницу учебных годов.
func (s *Service) ListExamYears(ctx context.Context, filter ExamYearFilter) ([]ExamYear, error) {
	return s.repo.ListExamYears(ctx, s.db, filter)
}

// PublishExamYear публикует учебный год.
func (s *Service) PublishExamYear(ctx context.Context, id uuid.UUID) (*ExamYear, error) {
	year, err := s.repo.GetExamYear(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	if err := s.repo.SetExamYearStatus(ctx, s.db, id, StatusPublished, now); err != nil {
		return nil, err
	}
	year.Status = StatusPublished
	year.UpdatedAt = now

	return year, nil
}

// DeleteExamYear удаляет черновик учебного года.
func (s *Service) DeleteExamYear(ctx context.Context, id uuid.UUID) error {
	year, err := s.repo.GetExamYear(ctx, s.db, id)
	if err != nil {
		return err
	}
	if year.Status == StatusPublished {
		return &DeleteConflictError{Message: "Нельзя удалить опубликованный учебный год"}
	}

	blockers, err := s.deleteBlockers(ctx, DeleteTargetExamYear, id)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		return &DeleteConflictError{Message: "Нельзя удалить учебный год: есть связанные данные", Related: blockers}
	}

	return s.repo.DeleteExamYear(ctx, s.db, id)
}

const kimDescriptionMaxLength = 4000

func normalizeKimDescription(description string) (string, error) {
	value := strings.TrimSpace(description)
	if utf8.RuneCountInString(value) > kimDescriptionMaxLength {
		return "", invalid("description", "описание номера КИМ не должно быть длиннее 4000 символов")
	}

	return value, nil
}

// CreateKimNumber создаёт номер КИМ.
func (s *Service) CreateKimNumber(ctx context.Context, in KimNumberInput) (*KimNumber, error) {
	if _, err := s.repo.GetExamYear(ctx, s.db, in.ExamYearID); err != nil {
		return nil, invalid("exam_year_id", "учебный год не найден")
	}
	if in.Number <= 0 {
		return nil, invalid("number", "номер КИМ должен быть положительным")
	}
	if in.Part != 1 && in.Part != 2 {
		return nil, invalid("part", "часть должна быть 1 или 2")
	}
	if !in.AnswerType.Valid() {
		return nil, invalid("answer_type", "неизвестный тип ответа")
	}
	if in.MaxPrimaryScore < 0 {
		return nil, invalid("max_primary_score", "максимальный балл не может быть отрицательным")
	}
	description, err := normalizeKimDescription(in.Description)
	if err != nil {
		return nil, err
	}

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	number := &KimNumber{
		ID:              id,
		ExamYearID:      in.ExamYearID,
		Number:          in.Number,
		Part:            in.Part,
		AnswerType:      in.AnswerType,
		MaxPrimaryScore: in.MaxPrimaryScore,
		Title:           strings.TrimSpace(in.Title),
		Description:     description,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	if err := s.repo.CreateKimNumber(ctx, s.db, number); err != nil {
		return nil, err
	}

	return number, nil
}

// UpdateKimNumber изменяет номер КИМ.
func (s *Service) UpdateKimNumber(ctx context.Context, id uuid.UUID, in KimNumberInput) (*KimNumber, error) {
	if in.Number <= 0 {
		return nil, invalid("number", "номер КИМ должен быть положительным")
	}
	if in.Part != 1 && in.Part != 2 {
		return nil, invalid("part", "часть должна быть 1 или 2")
	}
	if !in.AnswerType.Valid() {
		return nil, invalid("answer_type", "неизвестный тип ответа")
	}
	if in.MaxPrimaryScore < 0 {
		return nil, invalid("max_primary_score", "максимальный балл не может быть отрицательным")
	}
	description, err := normalizeKimDescription(in.Description)
	if err != nil {
		return nil, err
	}

	number, err := s.repo.GetKimNumber(ctx, s.db, id)
	if err != nil {
		return nil, err
	}

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.LockKimNumber(ctx, q, id); err != nil {
			return err
		}
		current, err := s.repo.GetKimNumber(ctx, q, id)
		if err != nil {
			return err
		}
		if in.AnswerType != current.AnswerType {
			if err := s.checkKimAnswerTypeChange(ctx, q, id, in.AnswerType); err != nil {
				return err
			}
		}

		current.Number = in.Number
		current.Part = in.Part
		current.AnswerType = in.AnswerType
		current.MaxPrimaryScore = in.MaxPrimaryScore
		current.Title = strings.TrimSpace(in.Title)
		current.Description = description
		current.UpdatedAt = s.clock.Now()
		if err := s.repo.UpdateKimNumber(ctx, q, current); err != nil {
			return err
		}
		*number = *current

		return nil
	}); err != nil {
		return nil, err
	}

	return number, nil
}

// UpdateKimNumberDescription изменяет только описание номера КИМ и время
// обновления, не проверяя и не перезаписывая остальные поля номера.
func (s *Service) UpdateKimNumberDescription(ctx context.Context, id uuid.UUID, description string) (*KimNumber, error) {
	normalized, err := normalizeKimDescription(description)
	if err != nil {
		return nil, err
	}
	number, err := s.repo.GetKimNumber(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	if err := s.repo.UpdateKimNumberDescription(ctx, s.db, id, normalized, now); err != nil {
		return nil, err
	}
	number.Description = normalized
	number.UpdatedAt = now

	return number, nil
}

// checkKimAnswerTypeChange отклоняет смену типа ответа, если связанное
// задание, включая черновик, станет несовместимым с новым типом.
func (s *Service) checkKimAnswerTypeChange(ctx context.Context, q db.Querier, kimID uuid.UUID, next AnswerType) error {
	cursor := uuid.Nil
	for {
		page, err := s.repo.ListTasks(ctx, q, TaskFilter{Cursor: cursor, KimNumberID: &kimID, Limit: 200})
		if err != nil {
			return fmt.Errorf("прочитать задания номера КИМ: %w", err)
		}
		for _, task := range page {
			kind, err := answerSpecKind(task.AnswerSpec)
			if err != nil {
				return fmt.Errorf("прочитать тип проверки задания %s: %w", task.ID, err)
			}
			if !AnswerTypeCompatible(kind, next) {
				return invalid("answer_type", fmt.Sprintf(
					"нельзя изменить тип ответа номера КИМ: задание %s несовместимо с новым типом", task.ID,
				))
			}
		}
		if len(page) < 200 {
			return nil
		}
		cursor = page[len(page)-1].ID
	}
}

// GetKimNumber возвращает номер КИМ.
func (s *Service) GetKimNumber(ctx context.Context, id uuid.UUID) (*KimNumber, error) {
	return s.repo.GetKimNumber(ctx, s.db, id)
}

// GetKimNumberByNumber возвращает номер КИМ учебного года.
func (s *Service) GetKimNumberByNumber(ctx context.Context, examYearID uuid.UUID, number int) (*KimNumber, error) {
	return s.repo.GetKimNumberByNumber(ctx, s.db, examYearID, number)
}

// ListKimNumbers возвращает страницу номеров КИМ.
func (s *Service) ListKimNumbers(ctx context.Context, filter KimNumberFilter) ([]KimNumber, error) {
	return s.repo.ListKimNumbers(ctx, s.db, filter)
}

// DeleteKimNumber удаляет номер КИМ.
func (s *Service) DeleteKimNumber(ctx context.Context, id uuid.UUID) error {
	blockers, err := s.deleteBlockers(ctx, DeleteTargetKimNumber, id)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		return &DeleteConflictError{Message: "Нельзя удалить номер КИМ: есть связанные данные", Related: blockers}
	}

	return s.repo.DeleteKimNumber(ctx, s.db, id)
}

// CreateTopic создаёт тему.
func (s *Service) CreateTopic(ctx context.Context, in TopicInput) (*Topic, error) {
	exam, err := s.repo.GetExam(ctx, s.db, in.ExamID)
	if err != nil {
		return nil, invalid("exam_id", "трек не найден")
	}
	code, err := required("code", in.Code)
	if err != nil {
		return nil, err
	}
	title, err := required("title", in.Title)
	if err != nil {
		return nil, err
	}
	if in.OrderIndex < 0 {
		return nil, invalid("order_index", "порядок не может быть отрицательным")
	}
	parent, err := s.parentTopic(ctx, exam.ID, in.ParentID)
	if err != nil {
		return nil, err
	}
	nodeType, err := childNodeType(parent)
	if err != nil {
		return nil, err
	}
	metadata := metadataFromTopicInput(in)
	if err := metadata.validate(""); err != nil {
		return nil, err
	}

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	topic := &Topic{
		ID:                            id,
		ExamID:                        in.ExamID,
		ParentID:                      in.ParentID,
		Code:                          code,
		Title:                         title,
		OrderIndex:                    in.OrderIndex,
		NodeType:                      nodeType,
		Description:                   metadata.Description,
		TargetGrade:                   metadata.TargetGrade,
		IntroducedInGrade:             metadata.IntroducedInGrade,
		RecommendedGrades:             metadata.RecommendedGrades,
		Content:                       metadata.Content,
		LearningOutcomes:              metadata.LearningOutcomes,
		OgeSignificance:               metadata.OgeSignificance,
		OgeRelevance:                  metadata.OgeRelevance,
		MethodologicalRecommendations: metadata.MethodologicalRecommendations,
		CreatedAt:                     now,
		UpdatedAt:                     now,
	}

	if err := s.repo.CreateTopic(ctx, s.db, topic); err != nil {
		return nil, err
	}

	return topic, nil
}

// UpdateTopic изменяет тему.
func (s *Service) UpdateTopic(ctx context.Context, id uuid.UUID, in TopicInput) (*Topic, error) {
	topic, err := s.repo.GetTopic(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	code, err := required("code", in.Code)
	if err != nil {
		return nil, err
	}
	title, err := required("title", in.Title)
	if err != nil {
		return nil, err
	}
	if in.OrderIndex < 0 {
		return nil, invalid("order_index", "порядок не может быть отрицательным")
	}
	if in.ParentID != nil && *in.ParentID == id {
		return nil, invalid("parent_id", "тема не может быть родителем самой себя")
	}
	parent, err := s.parentTopic(ctx, topic.ExamID, in.ParentID)
	if err != nil {
		return nil, err
	}
	nodeType, err := childNodeType(parent)
	if err != nil {
		return nil, err
	}
	if in.ParentID != nil {
		inside, err := s.repo.IsTopicDescendant(ctx, s.db, id, *in.ParentID)
		if err != nil {
			return nil, err
		}
		if inside {
			return nil, invalid("parent_id", "нельзя переместить тему внутрь её собственного поддерева")
		}
	}
	depth := nodeDepth(nodeType)
	subtreeDepth, err := s.repo.TopicSubtreeMaxDepth(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if depth+subtreeDepth > 2 {
		return nil, invalid("parent_id", "иерархия тем ограничена тремя уровнями")
	}
	metadata := metadataFromTopicInput(in)
	if err := metadata.validate(""); err != nil {
		return nil, err
	}

	topic.ParentID = in.ParentID
	topic.Code = code
	topic.Title = title
	topic.OrderIndex = in.OrderIndex
	topic.NodeType = nodeType
	topic.Description = metadata.Description
	topic.TargetGrade = metadata.TargetGrade
	topic.IntroducedInGrade = metadata.IntroducedInGrade
	topic.RecommendedGrades = metadata.RecommendedGrades
	topic.Content = metadata.Content
	topic.LearningOutcomes = metadata.LearningOutcomes
	topic.OgeSignificance = metadata.OgeSignificance
	topic.OgeRelevance = metadata.OgeRelevance
	topic.MethodologicalRecommendations = metadata.MethodologicalRecommendations
	topic.UpdatedAt = s.clock.Now()

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.UpdateTopic(ctx, q, topic); err != nil {
			return err
		}

		return s.repo.RecomputeTopicSubtreeTypes(ctx, q, id, depth)
	}); err != nil {
		return nil, err
	}

	return topic, nil
}

// GetTopic возвращает тему.
func (s *Service) GetTopic(ctx context.Context, id uuid.UUID) (*Topic, error) {
	return s.repo.GetTopic(ctx, s.db, id)
}

// GetTopicByCode возвращает тему трека по коду.
func (s *Service) GetTopicByCode(ctx context.Context, examID uuid.UUID, code string) (*Topic, error) {
	return s.repo.GetTopicByCode(ctx, s.db, examID, strings.TrimSpace(code))
}

// ListTopics возвращает страницу тем.
func (s *Service) ListTopics(ctx context.Context, filter TopicFilter) ([]Topic, error) {
	return s.repo.ListTopics(ctx, s.db, filter)
}

// ListLearningUnits возвращает темы учебного года с опубликованными проверяемыми заданиями.
func (s *Service) ListLearningUnits(ctx context.Context, examYearID uuid.UUID, kinds []string) ([]uuid.UUID, error) {
	return s.repo.ListLearningUnits(ctx, s.db, examYearID, kinds)
}

// ListTopicSubtreeIDs возвращает идентификаторы темы и всех её потомков.
func (s *Service) ListTopicSubtreeIDs(ctx context.Context, topicID uuid.UUID) ([]uuid.UUID, error) {
	return s.repo.ListTopicSubtreeIDs(ctx, s.db, topicID)
}

// DeleteTopic удаляет тему, если от неё не зависят дочерние темы, задания и теория.
func (s *Service) DeleteTopic(ctx context.Context, id uuid.UUID) error {
	topic, err := s.repo.GetTopic(ctx, s.db, id)
	if err != nil {
		return err
	}

	blockers, err := s.deleteBlockers(ctx, DeleteTargetTopic, id)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		return &DeleteConflictError{
			Message: fmt.Sprintf("Нельзя удалить тему %q: есть связанные данные", topic.Code),
			Related: blockers,
		}
	}

	return s.repo.DeleteTopic(ctx, s.db, id)
}

// SetKimTopics заменяет связи номера КИМ с темами.
func (s *Service) SetKimTopics(ctx context.Context, kimNumberID uuid.UUID, topics []KimTopicInput) ([]KimTopic, error) {
	number, err := s.repo.GetKimNumber(ctx, s.db, kimNumberID)
	if err != nil {
		return nil, err
	}
	year, err := s.repo.GetExamYear(ctx, s.db, number.ExamYearID)
	if err != nil {
		return nil, err
	}

	seen := make(map[uuid.UUID]struct{}, len(topics))
	links := make([]KimTopic, 0, len(topics))
	for _, item := range topics {
		if item.Weight < 0 {
			return nil, invalid("weight", "вес темы не может быть отрицательным")
		}
		if _, ok := seen[item.TopicID]; ok {
			return nil, invalid("topic_id", "тема указана повторно")
		}
		seen[item.TopicID] = struct{}{}

		topic, err := s.repo.GetTopic(ctx, s.db, item.TopicID)
		if err != nil {
			return nil, invalid("topic_id", "тема не найдена")
		}
		if topic.ExamID != year.ExamID {
			return nil, invalid("topic_id", "тема принадлежит другому треку")
		}
		if topic.NodeType == NodeSection {
			return nil, invalid("topic_id", "раздел не может быть связан с номером КИМ")
		}

		links = append(links, KimTopic{KimNumberID: kimNumberID, TopicID: item.TopicID, Weight: item.Weight})
	}

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		return s.repo.ReplaceKimTopics(ctx, q, kimNumberID, links)
	}); err != nil {
		return nil, err
	}

	return links, nil
}

// EnsureKimTopic создаёт связь темы с номером КИМ, если её ещё нет.
// Повторный вызов не меняет уже заданный вес.
func (s *Service) EnsureKimTopic(ctx context.Context, kimNumberID, topicID uuid.UUID, weight float64) error {
	if weight < 0 {
		return invalid("weight", "вес темы не может быть отрицательным")
	}
	number, err := s.repo.GetKimNumber(ctx, s.db, kimNumberID)
	if err != nil {
		return err
	}
	year, err := s.repo.GetExamYear(ctx, s.db, number.ExamYearID)
	if err != nil {
		return err
	}
	topic, err := s.repo.GetTopic(ctx, s.db, topicID)
	if err != nil {
		return err
	}
	if topic.ExamID != year.ExamID {
		return invalid("topic_id", "тема принадлежит другому треку")
	}
	if topic.NodeType == NodeSection {
		return invalid("topic_id", "раздел не может быть связан с номером КИМ")
	}

	return s.repo.EnsureKimTopic(ctx, s.db, kimNumberID, topicID, weight)
}

// AttachKimTopicsFromFop добавляет номеру КИМ отсутствующие темы, выведенные
// из связей с ФОП и разметки абзацев. Существующие связи и веса не меняются.
func (s *Service) AttachKimTopicsFromFop(ctx context.Context, kimNumberID uuid.UUID) (KimFopTopicsResult, error) {
	if _, err := s.repo.GetKimNumber(ctx, s.db, kimNumberID); err != nil {
		return KimFopTopicsResult{}, err
	}

	return s.repo.AttachKimTopicsFromFop(ctx, s.db, kimNumberID)
}

// ListKimTopics возвращает связи номера КИМ с темами.
func (s *Service) ListKimTopics(ctx context.Context, kimNumberID uuid.UUID) ([]KimTopic, error) {
	return s.repo.ListKimTopics(ctx, s.db, kimNumberID)
}

// ListKimTopicsByExamYear возвращает все связи тем учебного года одним запросом.
func (s *Service) ListKimTopicsByExamYear(ctx context.Context, examYearID uuid.UUID) ([]KimTopic, error) {
	return s.repo.ListKimTopicsByExamYear(ctx, s.db, examYearID)
}

// ListTopicFopBranches собирает ветки ФОП от целевых элементов содержания,
// связанных с темой, и указывает для каждой ветки номера КИМ учебного года,
// в которые она входит.
func (s *Service) ListTopicFopBranches(ctx context.Context, examYearID, topicID uuid.UUID) ([]TopicFopBranch, error) {
	nodes, err := s.repo.ListTopicFopBranchNodes(ctx, s.db, examYearID, topicID)
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return []TopicFopBranch{}, nil
	}
	elements, err := s.repo.ListKimContentElements(ctx, s.db, examYearID)
	if err != nil {
		return nil, err
	}
	numbers, err := s.repo.ListKimNumbers(ctx, s.db, KimNumberFilter{ExamYearID: &examYearID, Limit: 200})
	if err != nil {
		return nil, err
	}
	kimByNumber := make(map[int]TopicKimNumber, len(numbers))
	for _, number := range numbers {
		kimByNumber[number.Number] = TopicKimNumber{
			KimNumberID: number.ID,
			Number:      number.Number,
			AnswerType:  number.AnswerType,
			Description: number.Description,
		}
	}
	type branchKey struct {
		documentID  uuid.UUID
		contentCode string
	}
	linksByBranch := make(map[branchKey]map[int]TopicKimNumber)
	for _, element := range elements {
		key := branchKey{documentID: element.FopDocumentID, contentCode: element.ContentCode}
		if linksByBranch[key] == nil {
			linksByBranch[key] = make(map[int]TopicKimNumber)
		}
		if kim, ok := kimByNumber[element.KimNumber]; ok {
			linksByBranch[key][element.KimNumber] = kim
		}
	}

	branches := make([]TopicFopBranch, 0)
	indexByKey := make(map[branchKey]int)
	for _, node := range nodes {
		key := branchKey{documentID: node.FopDocumentID, contentCode: node.ContentCode}
		index, ok := indexByKey[key]
		if !ok {
			index = len(branches)
			indexByKey[key] = index
			branches = append(branches, TopicFopBranch{
				ContentCode: node.ContentCode,
				Nodes:       make([]TopicFopBranchNode, 0),
			})
		}
		branches[index].Nodes = append(branches[index].Nodes, node)
	}

	result := make([]TopicFopBranch, 0, len(branches))
	for _, branch := range branches {
		key := branchKey{documentID: branch.Nodes[0].FopDocumentID, contentCode: branch.ContentCode}
		links := linksByBranch[key]
		if len(links) == 0 {
			continue
		}
		numbers := make([]TopicKimNumber, 0, len(links))
		for _, link := range links {
			numbers = append(numbers, link)
		}
		sort.Slice(numbers, func(i, j int) bool { return numbers[i].Number < numbers[j].Number })
		branch.KimNumbers = numbers
		result = append(result, branch)
	}

	return result, nil
}

// IsTopicLinkedToKim сообщает, связана ли тема с номером КИМ напрямую.
func (s *Service) IsTopicLinkedToKim(ctx context.Context, kimNumberID, topicID uuid.UUID) (bool, error) {
	_, err := s.repo.GetKimTopic(ctx, s.db, kimNumberID, topicID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("проверить связь темы с номером КИМ: %w", err)
	}

	return true, nil
}

// ListKimTopicCodes возвращает коды тем, связанных с номерами КИМ; пустой год означает все годы.
func (s *Service) ListKimTopicCodes(ctx context.Context, examYearID *uuid.UUID) ([]KimTopicCode, error) {
	return s.repo.ListKimTopicCodes(ctx, s.db, examYearID)
}

// parentTopic возвращает родительскую тему, проверив её принадлежность треку.
func (s *Service) parentTopic(ctx context.Context, examID uuid.UUID, parentID *uuid.UUID) (*Topic, error) {
	if parentID == nil {
		return nil, nil
	}

	parent, err := s.repo.GetTopic(ctx, s.db, *parentID)
	if err != nil {
		return nil, invalid("parent_id", "родительская тема не найдена")
	}
	if parent.ExamID != examID {
		return nil, invalid("parent_id", "родительская тема принадлежит другому треку")
	}

	return parent, nil
}

func required(field, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", invalid(field, "поле обязательно")
	}

	return value, nil
}

func validateYear(year int) error {
	if year < 2000 || year > 2100 {
		return invalid("year", "учебный год должен быть в диапазоне 2000–2100")
	}

	return nil
}

func validateDuration(minutes int) error {
	if minutes <= 0 {
		return invalid("duration_minutes", "длительность должна быть положительной")
	}

	return nil
}

// NormalizeStatement нормализует условие задания для расчёта хеша.
func NormalizeStatement(statement string) string {
	statement = strings.ReplaceAll(statement, "\r\n", "\n")
	statement = strings.ReplaceAll(statement, "\r", "\n")

	return strings.Join(strings.Fields(statement), " ")
}

// ContentHash рассчитывает SHA-256 от нормализованного условия.
func ContentHash(statement string) []byte {
	return contentHash(statement, nil)
}

// TaskContentHash рассчитывает хеш задания по условию и вариантам ответа.
// Варианты входят в ключ, чтобы задания с одинаковым условием, но разными
// вариантами выбора считались разными.
func TaskContentHash(statement string, options []TaskOptionInput) []byte {
	ordered := append([]TaskOptionInput(nil), options...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Position < ordered[j].Position
	})
	contents := make([]string, 0, len(ordered))
	for _, option := range ordered {
		contents = append(contents, option.ContentMD)
	}

	return contentHash(statement, contents)
}

// ImportContentHash рассчитывает хеш элемента импорта по условию и вариантам.
// Порядок вариантов источника сохраняется: он совпадает с порядком,
// который получит задание при материализации.
func ImportContentHash(statement string, options []ImportOption) []byte {
	contents := make([]string, 0, len(options))
	for _, option := range options {
		contents = append(contents, option.ContentMD)
	}

	return contentHash(statement, contents)
}

func contentHash(statement string, options []string) []byte {
	parts := make([]string, 0, len(options)+1)
	parts = append(parts, NormalizeStatement(statement))
	for _, option := range options {
		parts = append(parts, NormalizeStatement(option))
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))

	return sum[:]
}

func validateAnswerSpec(spec []byte) error {
	if len(spec) == 0 {
		return invalid("answer_spec", "правила проверки обязательны")
	}
	if err := grading.Validate(json.RawMessage(spec)); err != nil {
		if errors.Is(err, grading.ErrUnknownKind) {
			return invalid("answer_spec", "неизвестный тип правил проверки")
		}
		if errors.Is(err, grading.ErrInvalidSpec) {
			return invalid("answer_spec", err.Error())
		}
		return invalid("answer_spec", "правила проверки должны быть корректным JSON")
	}

	return nil
}

func validateLaTeX(source string) error {
	if err := markdown.ValidateFormulas(source); err != nil {
		return invalid("statement_md", err.Error())
	}

	return nil
}

// ValidateTheoryContent проверяет разметку формул LaTeX в тексте теории
// по строгим правилам: формулы допускаются только в $...$ и $$...$$.
func ValidateTheoryContent(source string) error {
	if err := markdown.ValidateTheoryFormulas(source); err != nil {
		return invalid("statement_md", err.Error())
	}

	return nil
}

func validateReferenceSolution(source string) error {
	if strings.TrimSpace(source) == "" {
		return nil
	}
	if err := markdown.ValidateFormulas(source); err != nil {
		return invalid("reference_solution_md", err.Error())
	}

	return nil
}

// ValidateReferenceSolution проверяет разметку формул эталонного решения по
// тем же правилам, что и сохранение задания.
func ValidateReferenceSolution(source string) error {
	return validateReferenceSolution(source)
}

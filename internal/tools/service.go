package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
	"oge-ege/internal/shared/markdown"
	"oge-ege/internal/shared/storage"
	"oge-ege/prompts"
)

const (
	// promptPlaceholder — плейсхолдер описания в шаблонах промптов.
	promptPlaceholder = "{{task_text}}"
	// drawingPrefix — префикс ключей рисунков в объектном хранилище.
	drawingPrefix = "drawings/"
	// maxTaskText ограничивает описание: длинный текст не улучшает
	// рисунок, но раздувает промпт и журнал AI.
	maxTaskText = 4000
	// SVGContentType — тип содержимого сохранённого рисунка.
	SVGContentType = "image/svg+xml"
	// MarkdownPrefix — подпись ручного рисунка в коде для вставки в Markdown.
	MarkdownPrefix = "![" + DefaultCaption + "]"
	// DefaultPageSize — размер страницы списка рисунков по умолчанию.
	DefaultPageSize = 20
	// MaxPageSize — предел размера страницы списка рисунков.
	MaxPageSize = 100
	// retryPromptSuffix дополняет промпт при единственной повторной попытке
	// после ошибки содержимого ответа модели.
	retryPromptSuffix = "\n\nПредыдущий ответ не подошёл: %s\nИсправь ошибку и верни исправленный код MetaPost целиком, без пояснений."
)

// contentError помечает ошибку содержимого ответа модели: такую ошибку
// разрешено повторить один раз с текстом ошибки в промпте. Системные ошибки
// AI, хранилища, входных данных и таймауты этой обёрткой не являются.
type contentError struct {
	err error
}

func (e *contentError) Error() string { return e.err.Error() }

func (e *contentError) Unwrap() error { return e.err }

// TextGenerator описывает генерацию свободного текста по готовому промпту.
// Интерфейс объявляет потребитель, реализацию предоставляет модуль ai.
type TextGenerator interface {
	GenerateText(ctx context.Context, operation, prompt string, userID uuid.UUID) (*ai.GenerateTextResult, error)
}

// ObjectStore описывает операции объектного хранилища, нужные инструменту.
// Интерфейс объявляет потребитель, реализацию предоставляет storage.Store.
type ObjectStore interface {
	Put(ctx context.Context, key, contentType string, r io.Reader, size int64) error
	Get(ctx context.Context, key string) (io.ReadCloser, string, error)
	Delete(ctx context.Context, key string) error
}

// PromptLoader читает встроенный файл промпта.
type PromptLoader func(path string) ([]byte, error)

// Options содержит зависимости сервиса инструмента рисунков.
type Options struct {
	Repository   DrawingRepository
	DB           db.Querier
	Store        ObjectStore
	AI           TextGenerator
	Renderer     Renderer
	Clock        clock.Clock
	Prompts      PromptLoader
	References   ReferenceChecker
	Usages       DrawingUsageLister
	SessionUsage DrawingSessionUsageChecker
	Logger       *slog.Logger
}

// Service содержит сценарии инструмента рисунков.
type Service struct {
	repo         DrawingRepository
	db           db.Querier
	store        ObjectStore
	ai           TextGenerator
	renderer     Renderer
	clock        clock.Clock
	prompts      PromptLoader
	references   ReferenceChecker
	usages       DrawingUsageLister
	sessionUsage DrawingSessionUsageChecker
	logger       *slog.Logger
}

// NewService создаёт сервис инструмента рисунков.
func NewService(opts Options) *Service {
	loader := opts.Prompts
	if loader == nil {
		loader = prompts.Resolve
	}

	return &Service{
		repo:         opts.Repository,
		db:           opts.DB,
		store:        opts.Store,
		ai:           opts.AI,
		renderer:     opts.Renderer,
		clock:        opts.Clock,
		prompts:      loader,
		references:   opts.References,
		usages:       opts.Usages,
		sessionUsage: opts.SessionUsage,
		logger:       opts.Logger,
	}
}

// DrawingResult описывает готовый рисунок для интерфейса администратора.
type DrawingResult struct {
	ID           uuid.UUID
	URL          string
	Markdown     string
	Brief        string
	Kind         string
	Caption      string
	Source       string
	Scene        *Scene
	Usage        []DrawingUsage
	SessionUsage int
}

// GenerateInput описывает структурированный запрос генерации рисунка.
type GenerateInput struct {
	Kind    string
	Brief   string
	Caption string
	Source  string
}

// Generate превращает условие задачи в сохранённый SVG-рисунок с
// параметрами ручного сценария по умолчанию.
func (s *Service) Generate(ctx context.Context, taskText string, userID uuid.UUID) (*DrawingResult, error) {
	taskText = strings.TrimSpace(taskText)
	if taskText == "" {
		return nil, fmt.Errorf("%w: заполните условие задачи", ErrInvalid)
	}
	if len([]rune(taskText)) > maxTaskText {
		return nil, fmt.Errorf("%w: условие задачи длиннее %d символов", ErrInvalid, maxTaskText)
	}

	return s.GenerateDrawing(ctx, GenerateInput{
		Kind:    DefaultKind,
		Brief:   taskText,
		Caption: DefaultCaption,
		Source:  DefaultSource,
	}, userID)
}

// GenerateDrawing превращает структурированный запрос в сохранённый SVG-рисунок.
//
// Сценарий синхронный: модель получает подставленный промпт, ответ очищается
// от markdown-ограждений, mpost строит SVG во временном каталоге, результат
// проходит allowlist-очистку и только после этого попадает в хранилище.
func (s *Service) GenerateDrawing(ctx context.Context, in GenerateInput, userID uuid.UUID) (*DrawingResult, error) {
	kind := strings.TrimSpace(in.Kind)
	promptPath, ok := illustrationPrompt(kind)
	if !ok {
		return nil, fmt.Errorf("%w: неизвестный вид иллюстрации, допустимые: %s", ErrInvalid, strings.Join(IllustrationKindCodes(), ", "))
	}

	brief := strings.TrimSpace(in.Brief)
	if brief == "" {
		return nil, fmt.Errorf("%w: заполните описание иллюстрации", ErrInvalid)
	}
	if len([]rune(brief)) > maxTaskText {
		return nil, fmt.Errorf("%w: описание иллюстрации длиннее %d символов", ErrInvalid, maxTaskText)
	}

	caption := markdown.NormalizeImageAlt(in.Caption)
	if caption == "" {
		return nil, fmt.Errorf("%w: заполните подпись рисунка", ErrInvalid)
	}

	source := strings.TrimSpace(in.Source)
	if !validGenerateSource(source) {
		return nil, fmt.Errorf("%w: неизвестный источник рисунка, допустимые: %s, %s", ErrInvalid, SourceTask, SourceTheory)
	}

	if s.ai == nil {
		return nil, fmt.Errorf("%w: генерация недоступна", ErrAIUnavailable)
	}
	if s.store == nil || s.renderer == nil {
		return nil, errors.New("инструмент рисунков не настроен")
	}

	template, err := s.prompts(promptPath)
	if err != nil {
		return nil, fmt.Errorf("прочитать промпт рисунка: %w", err)
	}
	promptText := strings.ReplaceAll(string(template), promptPlaceholder, brief)

	sourceMP, svg, err := s.generateAttempt(ctx, promptText, userID)
	var contentErr *contentError
	if err != nil && errors.As(err, &contentErr) && ctx.Err() == nil {
		retryPrompt := promptText + fmt.Sprintf(retryPromptSuffix, contentErr.Error())
		sourceMP, svg, err = s.generateAttempt(ctx, retryPrompt, userID)
	}
	if err != nil {
		return nil, err
	}

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	key := DrawingKey(id)

	if err := s.store.Put(ctx, key, SVGContentType, bytes.NewReader(svg), int64(len(svg))); err != nil {
		s.logError("сохранить рисунок в хранилище", err)
		return nil, fmt.Errorf("%w: не удалось сохранить рисунок", ErrStorage)
	}

	author := userID
	drawing := &Drawing{
		ID:         id,
		StorageKey: key,
		TaskText:   brief,
		Kind:       kind,
		Caption:    caption,
		Source:     source,
		SourceMP:   sourceMP,
		SVGSize:    int64(len(svg)),
		CreatedBy:  &author,
		CreatedAt:  s.clock.Now(),
	}
	if err := s.repo.CreateDrawing(ctx, s.db, drawing); err != nil {
		// Компенсирующее удаление: без записи в базе объект никто не найдёт,
		// поэтому он удаляется, чтобы не копить сирот в бакете.
		if deleteErr := s.store.Delete(ctx, key); deleteErr != nil {
			s.logError("удалить осиротевший рисунок", deleteErr)
		}
		s.logError("сохранить сведения о рисунке", err)
		return nil, fmt.Errorf("сохранить сведения о рисунке: %w", err)
	}

	return resultFor(id, kind, caption, brief, source), nil
}

// generateAttempt выполняет один запрос к модели и полный конвейер рисунка
// без сохранения. Ошибки содержимого помечаются contentError, чтобы
// GenerateDrawing мог повторить попытку; ошибки AI и прерванная сборка
// возвращаются как есть.
func (s *Service) generateAttempt(ctx context.Context, promptText string, userID uuid.UUID) (string, []byte, error) {
	generated, err := s.ai.GenerateText(ctx, ai.TemplateGenerateIllustration, promptText, userID)
	if err != nil {
		return "", nil, mapAIError(err)
	}

	sourceMP, err := CleanMetaPostSource(generated.Content)
	if err != nil {
		return "", nil, &contentError{err: err}
	}
	sourceMP = NormalizeMetaPost(sourceMP)
	if err := ValidateMetaPostStrings(sourceMP); err != nil {
		return "", nil, &contentError{err: err}
	}

	raw, err := s.renderer.Render(ctx, sourceMP)
	if err != nil {
		if errors.Is(err, ErrRender) && !errors.Is(err, ErrRenderAborted) {
			return "", nil, &contentError{err: err}
		}
		return "", nil, err
	}

	svg, err := SanitizeSVG(raw)
	if err != nil {
		return "", nil, &contentError{err: err}
	}

	return sourceMP, svg, nil
}

// ManualDrawingInput описывает запрос ручного рисунка из редактора.
type ManualDrawingInput struct {
	SVG     []byte
	Caption string
	Scene   json.RawMessage
	Kind    string
}

// CreateManualDrawing сохраняет SVG, нарисованный от руки в редакторе.
//
// Клиент присылает готовый SVG и необязательную сцену с видом рисунка;
// сервер очищает SVG по allowlist, проверяет сцену и размер, сохраняет
// объект под ключом drawings/<uuid>.svg и запись с источником manual.
// Подпись нормализуется и может оставаться пустой. Старый клиент без сцены
// и вида продолжает работать: вид по умолчанию geometry.
func (s *Service) CreateManualDrawing(ctx context.Context, input ManualDrawingInput, userID uuid.UUID) (*DrawingResult, error) {
	kind := strings.TrimSpace(input.Kind)
	if kind == "" {
		kind = DefaultKind
	}
	if !ValidIllustrationKind(kind) {
		return nil, &FieldError{
			Field:   "kind",
			Message: "неизвестный вид иллюстрации, допустимые: " + strings.Join(IllustrationKindCodes(), ", "),
		}
	}

	scene, err := ParseScene(input.Scene)
	if err != nil {
		return nil, err
	}

	svg := input.SVG
	if len(svg) == 0 {
		return nil, &FieldError{Field: "svg", Message: "введите SVG рисунка"}
	}
	if int64(len(svg)) > storage.MaxImageBytes {
		return nil, &FieldError{Field: "svg", Message: fmt.Sprintf("размер SVG превышает %d байт", storage.MaxImageBytes)}
	}
	if s.store == nil || s.repo == nil {
		return nil, errors.New("инструмент рисунков не настроен")
	}

	sanitized, err := SanitizeSVG(svg)
	if err != nil {
		return nil, err
	}
	if !hasGraphicElements(sanitized) {
		return nil, &FieldError{Field: "svg", Message: "рисунок не содержит графических элементов"}
	}

	caption := markdown.NormalizeImageAlt(input.Caption)

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	key := DrawingKey(id)

	if err := s.store.Put(ctx, key, SVGContentType, bytes.NewReader(sanitized), int64(len(sanitized))); err != nil {
		s.logError("сохранить ручной рисунок в хранилище", err)
		return nil, fmt.Errorf("%w: не удалось сохранить рисунок", ErrStorage)
	}

	author := userID
	drawing := &Drawing{
		ID:         id,
		StorageKey: key,
		Kind:       kind,
		Caption:    caption,
		Source:     SourceManual,
		SVGSize:    int64(len(sanitized)),
		CreatedBy:  &author,
		CreatedAt:  s.clock.Now(),
		Scene:      scene,
	}
	if err := s.repo.CreateDrawing(ctx, s.db, drawing); err != nil {
		// Компенсирующее удаление: без записи в базе объект никто не найдёт,
		// поэтому он удаляется, чтобы не копить сирот в бакете.
		if deleteErr := s.store.Delete(ctx, key); deleteErr != nil {
			s.logError("удалить осиротевший ручной рисунок", deleteErr)
		}
		s.logError("сохранить сведения о ручном рисунке", err)
		return nil, fmt.Errorf("сохранить сведения о ручном рисунке: %w", err)
	}

	return resultFor(id, kind, caption, "", SourceManual), nil
}

// GetDrawing возвращает сохранённый рисунок по идентификатору вместе с
// публичным адресом для вставки в текст.
func (s *Service) GetDrawing(ctx context.Context, id uuid.UUID) (*DrawingResult, error) {
	if id == uuid.Nil {
		return nil, fmt.Errorf("%w: некорректный идентификатор рисунка", ErrInvalid)
	}
	if s.repo == nil {
		return nil, errors.New("инструмент рисунков не настроен")
	}

	drawing, err := s.repo.GetDrawing(ctx, s.db, id)
	if err != nil {
		return nil, fmt.Errorf("прочитать рисунок: %w", err)
	}

	result := resultFor(drawing.ID, drawing.Kind, drawing.Caption, drawing.TaskText, drawing.Source)
	result.Scene = drawing.Scene

	usage, sessionUsage, err := s.drawingUsage(ctx, result.URL)
	if err != nil {
		return nil, err
	}
	result.Usage = usage
	result.SessionUsage = sessionUsage

	return result, nil
}

// Delete удаляет рисунок по идентификатору из адреса запроса.
//
// Строка проверяется как UUID и превращается в ключ хранилища по строгому
// формату drawings/<uuid>.svg: клиентский ввод в ключ не попадает. Объект
// удаляется до записи, поэтому повторный вызов после частичного сбоя не
// оставляет ни файла, ни строки в базе; отсутствие объекта или записи
// ошибкой не считается.
func (s *Service) Delete(ctx context.Context, rawID string) error {
	id, err := uuid.Parse(strings.TrimSpace(rawID))
	if err != nil {
		return fmt.Errorf("%w: некорректный идентификатор рисунка", ErrInvalid)
	}
	key := DrawingKey(id)
	if !ValidDrawingKey(key) {
		return fmt.Errorf("%w: некорректный ключ рисунка", ErrInvalid)
	}
	if s.store == nil {
		return errors.New("инструмент рисунков не настроен")
	}

	if s.references != nil {
		references, err := s.references.DrawingReferences(ctx, DrawingURL(id))
		if err != nil {
			return fmt.Errorf("проверить ссылки на рисунок: %w", err)
		}
		if len(references) > 0 {
			return &ReferenceConflictError{References: references}
		}
	}

	if err := s.store.Delete(ctx, key); err != nil {
		s.logError("удалить рисунок из хранилища", err)
		return fmt.Errorf("%w: не удалось удалить рисунок", ErrStorage)
	}
	if err := s.repo.DeleteDrawing(ctx, s.db, id); err != nil {
		return fmt.Errorf("удалить сведения о рисунке: %w", err)
	}

	return nil
}

// OpenDrawing открывает объект рисунка для публичной выдачи.
//
// Принимается только имя вида `<uuid>.svg`: остальные значения отклоняются
// до обращения к хранилищу, поэтому перебрать чужие ключи через маршрут
// нельзя.
func (s *Service) OpenDrawing(ctx context.Context, file string) (io.ReadCloser, error) {
	key := drawingPrefix + file
	if !ValidDrawingKey(key) {
		return nil, fmt.Errorf("%w: некорректный ключ рисунка", ErrInvalid)
	}
	if s.store == nil {
		return nil, errors.New("инструмент рисунков не настроен")
	}

	object, _, err := s.store.Get(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("%w: рисунок не найден", ErrNotFound)
	}

	return object, nil
}

// DrawingPage описывает страницу списка рисунков для админки.
//
// Total считает все рисунки: список нужен, чтобы найти и удалить
// сгенерированное ранее, поэтому пагинация постраничная, а не курсорная.
type DrawingPage struct {
	Items    []Drawing
	Total    int
	Page     int
	PageSize int
}

// ListDrawings возвращает страницу рисунков от новых к старым.
//
// Номер страницы приводится к значению не меньше первой, размер — к
// допустимому. Пустой source означает все источники; остальные значения
// проверяются по allowlist task/theory/manual. Запрошенная страница за
// пределами данных возвращает пустой список и фактическое число рисунков, а
// не ошибку.
func (s *Service) ListDrawings(ctx context.Context, page, pageSize int, source string) (*DrawingPage, error) {
	source = strings.TrimSpace(source)
	if source != "" && !ValidSource(source) {
		return nil, fmt.Errorf("%w: неизвестный источник рисунков, допустимые: %s, %s, %s", ErrInvalid, SourceTask, SourceTheory, SourceManual)
	}

	page = normalizePage(page)
	pageSize = NormalizePageSize(pageSize)

	items, err := s.repo.ListDrawingsPage(ctx, s.db, source, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, err
	}
	total, err := s.repo.CountDrawings(ctx, s.db, source)
	if err != nil {
		return nil, err
	}

	if err := s.attachDrawingsUsage(ctx, items); err != nil {
		return nil, err
	}

	return &DrawingPage{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// attachDrawingsUsage загружает использование страницы одним батч-запросом к
// контенту и счётчики снимков сессий по каждому рисунку.
func (s *Service) attachDrawingsUsage(ctx context.Context, items []Drawing) error {
	if len(items) == 0 {
		return nil
	}

	urls := make([]string, len(items))
	for index := range items {
		urls[index] = DrawingURL(items[index].ID)
	}

	var usages map[string][]DrawingUsage
	if s.usages != nil {
		loaded, err := s.usages.DrawingUsages(ctx, urls)
		if err != nil {
			return fmt.Errorf("получить использование рисунков: %w", err)
		}
		usages = loaded
	}

	for index := range items {
		url := urls[index]
		items[index].Usage = nonNilUsage(usages[url])
		if s.sessionUsage == nil {
			continue
		}
		count, err := s.sessionUsage.DrawingUsage(ctx, url)
		if err != nil {
			return fmt.Errorf("проверить рисунок в снимках сессий: %w", err)
		}
		items[index].SessionUsage = count
	}

	return nil
}

func (s *Service) drawingUsage(ctx context.Context, url string) ([]DrawingUsage, int, error) {
	usage := []DrawingUsage{}
	if s.usages != nil {
		usages, err := s.usages.DrawingUsages(ctx, []string{url})
		if err != nil {
			return nil, 0, fmt.Errorf("получить использование рисунка: %w", err)
		}
		usage = nonNilUsage(usages[url])
	}

	sessionUsage := 0
	if s.sessionUsage != nil {
		count, err := s.sessionUsage.DrawingUsage(ctx, url)
		if err != nil {
			return nil, 0, fmt.Errorf("проверить рисунок в снимках сессий: %w", err)
		}
		sessionUsage = count
	}

	return usage, sessionUsage, nil
}

func nonNilUsage(items []DrawingUsage) []DrawingUsage {
	if items == nil {
		return []DrawingUsage{}
	}

	return items
}

// NormalizePageSize приводит размер страницы списка рисунков к допустимому.
//
// Allowlist, а не clamp: размер страницы приходит из адреса, и произвольное
// число не должно превращаться в тяжёлую выборку.
func NormalizePageSize(size int) int {
	switch size {
	case 10, 20, 50, 100:
		return size
	default:
		return DefaultPageSize
	}
}

// normalizePage ограничивает номер страницы снизу.
func normalizePage(page int) int {
	if page < 1 {
		return 1
	}

	return page
}

// DrawingKey формирует ключ объекта по идентификатору рисунка.
func DrawingKey(id uuid.UUID) string {
	return drawingPrefix + id.String() + ".svg"
}

// ValidDrawingKey сообщает, соответствует ли ключ формату drawings/<uuid>.svg.
//
// Проверка строгая: расширение только .svg, UUID обязателен, клиентский ввод
// в ключе не допускается, вложенные сегменты запрещены.
func ValidDrawingKey(key string) bool {
	name, ok := strings.CutPrefix(key, drawingPrefix)
	if !ok || name == "" || strings.Contains(name, "/") {
		return false
	}
	if !strings.HasSuffix(name, ".svg") {
		return false
	}

	_, err := uuid.Parse(strings.TrimSuffix(name, ".svg"))

	return err == nil
}

// DrawingURL возвращает публичный адрес рисунка.
func DrawingURL(id uuid.UUID) string {
	return "/" + DrawingKey(id)
}

// DrawingMarkdown возвращает код для вставки ручного рисунка в текст.
func DrawingMarkdown(id uuid.UUID) string {
	return DrawingMarkdownFor(id, DefaultCaption)
}

// DrawingMarkdownFor возвращает Markdown-изображение с экранированной
// подписью; пустая подпись даёт пустой alt-текст.
func DrawingMarkdownFor(id uuid.UUID, caption string) string {
	caption = markdown.NormalizeImageAlt(caption)
	return "![" + markdown.EscapeImageAlt(caption) + "](" + DrawingURL(id) + ")"
}

func resultFor(id uuid.UUID, kind, caption, brief, source string) *DrawingResult {
	return &DrawingResult{
		ID:       id,
		URL:      DrawingURL(id),
		Markdown: DrawingMarkdownFor(id, caption),
		Brief:    brief,
		Kind:     kind,
		Caption:  caption,
		Source:   source,
	}
}

// logError пишет внутреннюю причину в журнал, не раскрывая её пользователю.
func (s *Service) logError(action string, err error) {
	if s.logger != nil {
		s.logger.Error(action, "error", err)
	}
}

// ErasePII отвязывает рисунки от обезличенной учётной записи.
//
// created_by — логическая ссылка без Foreign Key, поэтому обнуление выполняет
// сервис при удалении аккаунта; сами рисунки остаются, так как на них могут
// ссылаться условия заданий. Условие задачи и код MetaPost персональных
// данных не содержат.
func (s *Service) ErasePII(ctx context.Context, userID uuid.UUID) error {
	return s.repo.ClearDrawingAuthor(ctx, s.db, userID)
}

// mapAIError переводит ошибки модуля ai в понятные причины для страницы.
func mapAIError(err error) error {
	switch {
	case errors.Is(err, ai.ErrDisabled):
		return fmt.Errorf("%w: AI отключён в настройках сервера", ErrAIUnavailable)
	case errors.Is(err, ai.ErrNotConfigured):
		return fmt.Errorf("%w: AI не настроен: назначьте активную модель роли standard", ErrAIUnavailable)
	case errors.Is(err, ai.ErrBudgetExhausted):
		return fmt.Errorf("%w: исчерпан суточный бюджет AI", ErrAIBudget)
	case errors.Is(err, ai.ErrTimeout):
		return fmt.Errorf("%w: модель не ответила за отведённое время", ErrAITimeout)
	default:
		return fmt.Errorf("%w: модель недоступна", ErrAIUnavailable)
	}
}

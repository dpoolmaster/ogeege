package admin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/storage"
)

type taskSolutionAudit struct {
	Success         bool       `json:"success"`
	ExamYearID      uuid.UUID  `json:"exam_year_id"`
	KimNumberID     uuid.UUID  `json:"kim_number_id"`
	TopicID         *uuid.UUID `json:"topic_id,omitempty"`
	Difficulty      string     `json:"difficulty,omitempty"`
	AnswerKind      string     `json:"answer_kind,omitempty"`
	Images          int        `json:"images,omitempty"`
	Retries         int        `json:"retries,omitempty"`
	Model           string     `json:"model,omitempty"`
	TemplateID      *uuid.UUID `json:"template_id,omitempty"`
	TemplateVersion int        `json:"template_version,omitempty"`
	Error           string     `json:"error,omitempty"`
}

type taskSolutionIllustrationAudit struct {
	Success           bool       `json:"success"`
	Kind              string     `json:"kind"`
	DrawingID         *uuid.UUID `json:"drawing_id,omitempty"`
	ReplacedDrawingID *uuid.UUID `json:"replaced_drawing_id,omitempty"`
	Error             string     `json:"error,omitempty"`
}

// GenerateTaskSolution генерирует эталонное решение по текущим данным формы
// задания, нормализует разметку и при ошибке проверки формул выполняет не
// более одного автоповтора. Задание не изменяется.
func (s *Service) GenerateTaskSolution(
	ctx context.Context, actor Actor, in TaskSolutionFormInput,
) (result *TaskSolutionResult, err error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	audit := taskSolutionAudit{
		ExamYearID:  in.ExamYearID,
		KimNumberID: in.KimNumberID,
		TopicID:     in.TopicID,
		Difficulty:  string(in.Difficulty),
	}
	defer func() {
		if err != nil {
			audit.Success = false
			audit.Error = err.Error()
		} else {
			audit.Success = true
		}
		s.recordAudit(ctx, actor, "generate_task_solution", "task", nil, nil, audit)
	}()

	if s.solutionAI == nil {
		return nil, errors.New("генерация решения не настроена")
	}

	data, err := s.content.BuildTaskSolutionContext(ctx, content.TaskSolutionInput{
		ExamYearID:    in.ExamYearID,
		KimNumberID:   in.KimNumberID,
		TopicID:       in.TopicID,
		Difficulty:    in.Difficulty,
		StatementMD:   in.StatementMD,
		AnswerSpec:    in.AnswerSpec,
		AnswerDisplay: in.AnswerDisplay,
		Options:       in.Options,
	})
	if err != nil {
		return nil, err
	}
	audit.AnswerKind = data.AnswerKind

	aiImages := make([]ai.GenerateTaskSolutionImage, 0, len(data.Images))
	var totalImageBytes int64
	for _, image := range data.Images {
		converted, err := s.loadTaskSolutionImage(ctx, image, &totalImageBytes)
		if err != nil {
			return nil, err
		}
		aiImages = append(aiImages, converted)
	}

	aiInput := ai.GenerateTaskSolutionInput{
		UserID:         actor.ID,
		Subject:        data.ExamSubject,
		AnswerKind:     data.AnswerType,
		TrackTitle:     data.TrackTitle,
		SubjectTitle:   data.SubjectTitle,
		ExamYear:       data.ExamYear,
		Grade:          data.Grade,
		TopicPath:      data.TopicPath,
		KimNumber:      data.KimNumber,
		KimTitle:       data.KimTitle,
		KimDescription: data.KimDescription,
		KimPart:        data.KimPart,
		KimAnswerType:  data.KimAnswerType,
		Difficulty:     data.Difficulty,
		StatementMD:    data.StatementMD,
		Options:        data.Options,
		Images:         aiImages,
		AnswerDisplay:  data.AnswerDisplay,
		AnswerRules:    data.AnswerRules,
	}

	generated, err := s.solutionAI.GenerateTaskSolution(ctx, aiInput)
	if err != nil {
		return nil, err
	}
	audit.Images = len(aiImages)
	s.applyTaskSolutionAudit(&audit, generated)
	normalized := content.NormalizeMarkup(generated.Content)
	validationErr := content.ValidateReferenceSolution(normalized)
	if validationErr == nil {
		return &TaskSolutionResult{
			Answer:          generated.Answer,
			Content:         normalized,
			Model:           generated.Model,
			TemplateID:      generated.TemplateID,
			TemplateVersion: generated.TemplateVersion,
		}, nil
	}

	audit.Retries = 1
	aiInput.Correction = validationErr.Error()
	retry, retryErr := s.solutionAI.GenerateTaskSolution(ctx, aiInput)
	if retryErr != nil {
		return nil, retryErr
	}
	s.applyTaskSolutionAudit(&audit, retry)
	normalized = content.NormalizeMarkup(retry.Content)
	if err := content.ValidateReferenceSolution(normalized); err != nil {
		return nil, err
	}

	return &TaskSolutionResult{
		Answer:          retry.Answer,
		Content:         normalized,
		Model:           retry.Model,
		TemplateID:      retry.TemplateID,
		TemplateVersion: retry.TemplateVersion,
	}, nil
}

func (s *Service) loadTaskSolutionImage(
	ctx context.Context, image content.TaskSolutionImage, totalBytes *int64,
) (ai.GenerateTaskSolutionImage, error) {
	var (
		data      []byte
		mediaType string
	)
	switch image.Kind {
	case content.TaskSolutionImageMedia:
		if s.store == nil {
			return ai.GenerateTaskSolutionImage{}, taskSolutionImageError(image, "объектное хранилище не настроено")
		}
		reader, _, err := s.store.Get(ctx, image.StorageKey)
		if err != nil {
			return ai.GenerateTaskSolutionImage{}, taskSolutionImageError(image, "не удалось прочитать файл изображения из хранилища")
		}
		data, err = io.ReadAll(io.LimitReader(reader, storage.MaxImageBytes+1))
		_ = reader.Close()
		if err != nil {
			return ai.GenerateTaskSolutionImage{}, taskSolutionImageError(image, "не удалось прочитать файл изображения из хранилища")
		}
		if int64(len(data)) > storage.MaxImageBytes {
			return ai.GenerateTaskSolutionImage{}, taskSolutionImageError(image, fmt.Sprintf(
				"размер изображения превышает %d МиБ", storage.MaxImageBytes>>20,
			))
		}
		mediaType, err = storage.DetectImageType(data)
		if err != nil {
			return ai.GenerateTaskSolutionImage{}, taskSolutionImageError(image, "формат изображения не поддерживается: допустимы PNG, JPEG, GIF и WebP")
		}
	case content.TaskSolutionImageDrawing:
		if s.drawings == nil {
			return ai.GenerateTaskSolutionImage{}, taskSolutionImageError(image, "библиотека рисунков не настроена")
		}
		if s.rasterizer == nil {
			return ai.GenerateTaskSolutionImage{}, taskSolutionImageError(image, "растеризация SVG не настроена")
		}
		svg, err := readDrawingSVG(ctx, s.drawings, image.DrawingID)
		if err != nil {
			message := "не удалось получить SVG-рисунок"
			switch {
			case errors.Is(err, ErrDrawingNotFound):
				message = "рисунок не найден"
			case errors.Is(err, ErrDrawingTooLarge):
				message = fmt.Sprintf("размер SVG превышает %d МиБ", MaxDrawingSVGBytes>>20)
			}
			return ai.GenerateTaskSolutionImage{}, taskSolutionImageError(image, message)
		}
		data, err = s.rasterizer.Rasterize(ctx, svg)
		if err != nil {
			if s.logger != nil {
				s.logger.Warn("не удалось растеризовать SVG-рисунок", "error", err, "number", image.Number)
			}
			return ai.GenerateTaskSolutionImage{}, taskSolutionImageError(image, "не удалось растеризовать SVG-рисунок в PNG")
		}
		mediaType = "image/png"
	default:
		return ai.GenerateTaskSolutionImage{}, taskSolutionImageError(image, "неизвестный вид изображения")
	}

	*totalBytes += int64(len(data))
	if err := content.ValidateTaskSolutionImagesTotalSize(*totalBytes, image.Field); err != nil {
		return ai.GenerateTaskSolutionImage{}, err
	}

	return ai.GenerateTaskSolutionImage{
		Placement: image.Placement,
		Source:    image.URL,
		MediaType: mediaType,
		Data:      data,
	}, nil
}

func taskSolutionImageError(image content.TaskSolutionImage, message string) error {
	return &content.ValidationError{
		Field:   image.Field,
		Message: fmt.Sprintf("рисунок %d (%s): %s", image.Number, image.URL, message),
	}
}

func (s *Service) applyTaskSolutionAudit(audit *taskSolutionAudit, generated *ai.GenerateTaskSolutionResult) {
	if generated == nil {
		return
	}
	audit.Model = generated.Model
	if generated.TemplateID != uuid.Nil {
		templateID := generated.TemplateID
		audit.TemplateID = &templateID
	}
	audit.TemplateVersion = generated.TemplateVersion
}

// GenerateTaskSolutionIllustration создаёт рисунок для маркера решения с
// источником task, не изменяя текст решения. Предыдущий неподтверждённый
// рисунок удаляется best-effort после успешной генерации.
func (s *Service) GenerateTaskSolutionIllustration(
	ctx context.Context, actor Actor, in TaskSolutionIllustrationInput, replaceDrawingID *uuid.UUID,
) (result *TheoryIllustrationResult, err error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	in.Kind = strings.TrimSpace(in.Kind)
	in.Caption = strings.TrimSpace(in.Caption)
	in.Brief = strings.TrimSpace(in.Brief)
	audit := taskSolutionIllustrationAudit{Kind: in.Kind}
	if replaceDrawingID != nil {
		audit.ReplacedDrawingID = replaceDrawingID
	}
	defer func() {
		if err != nil {
			audit.Success = false
			audit.Error = err.Error()
		} else {
			audit.Success = true
		}
		s.recordAudit(ctx, actor, "generate_task_solution_illustration", "task", nil, nil, audit)
	}()

	if in.Kind == "" || in.Caption == "" || in.Brief == "" {
		return nil, &content.ValidationError{
			Field: "illustration", Message: "у иллюстрации не заполнены вид, подпись или описание",
		}
	}
	if s.illustrations == nil {
		return nil, errors.New("генерация иллюстраций не настроена")
	}

	generated, err := s.illustrations.GenerateIllustration(ctx, IllustrationInput{
		Kind: in.Kind, Caption: in.Caption, Brief: in.Brief, Source: IllustrationSourceTask,
	}, actor.ID)
	if err != nil {
		return nil, err
	}
	if generated == nil || strings.TrimSpace(generated.URL) == "" {
		return nil, fmt.Errorf("%w: инструмент рисунков не вернул адрес", ErrIllustrationFailed)
	}
	drawingID := generated.DrawingID
	audit.DrawingID = &drawingID
	if replaceDrawingID != nil && *replaceDrawingID != generated.DrawingID {
		s.deletePreviousDrawing(ctx, *replaceDrawingID)
	}

	return &TheoryIllustrationResult{
		DrawingID: generated.DrawingID,
		URL:       generated.URL,
		Kind:      in.Kind,
		Caption:   in.Caption,
	}, nil
}

// ConfirmTaskSolutionIllustration заменяет маркер или ссылку на рисунок в
// переданном тексте решения и возвращает обновлённый текст без сохранения
// задания. При замене вставленного рисунка прежний рисунок удаляется
// best-effort после успешной замены.
func (s *Service) ConfirmTaskSolutionIllustration(
	ctx context.Context, actor Actor, contentMD string, index *int, sourceDrawingID *uuid.UUID, drawingID uuid.UUID,
) (*TaskSolutionIllustrationConfirmResult, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.drawings == nil {
		return nil, errors.New("библиотека рисунков не настроена")
	}
	if index == nil && sourceDrawingID == nil {
		return nil, &content.ValidationError{
			Field: "index", Message: "укажите индекс маркера иллюстрации или исходный рисунок",
		}
	}
	if index != nil && sourceDrawingID != nil {
		return nil, &content.ValidationError{
			Field: "index", Message: "укажите либо индекс маркера, либо исходный рисунок",
		}
	}

	drawing, err := s.drawings.GetDrawing(ctx, drawingID)
	if err != nil {
		return nil, err
	}
	if drawing == nil || strings.TrimSpace(drawing.URL) == "" {
		return nil, fmt.Errorf("%w: инструмент рисунков не вернул адрес", ErrIllustrationFailed)
	}

	if sourceDrawingID != nil {
		if *sourceDrawingID == uuid.Nil {
			return nil, &content.ValidationError{Field: "drawing_id", Message: "некорректный идентификатор рисунка"}
		}
		oldURL := content.DrawingImageURL(*sourceDrawingID)
		if !content.HasDrawingImage(contentMD, oldURL) {
			return nil, &content.ValidationError{Field: "drawing_id", Message: "рисунок не найден в тексте решения"}
		}
		caption := content.EscapeIllustrationCaption(drawing.Caption)
		newContent, replaced := content.ReplaceDrawingImage(contentMD, oldURL, "!["+caption+"]("+drawing.URL+")")
		if !replaced {
			return nil, &content.ValidationError{Field: "drawing_id", Message: "рисунок не найден в тексте решения"}
		}
		if *sourceDrawingID != drawingID {
			s.deletePreviousDrawing(ctx, *sourceDrawingID)
		}

		return &TaskSolutionIllustrationConfirmResult{ContentMD: newContent}, nil
	}

	markers := content.ParseIllustrations(contentMD)
	if *index < 0 || *index >= len(markers) {
		return nil, &content.ValidationError{Field: "index", Message: "маркер иллюстрации не найден"}
	}
	marker := markers[*index]
	if !marker.Complete() {
		return nil, &content.ValidationError{
			Field: "illustration", Message: "у маркера иллюстрации не заполнены вид, подпись или описание",
		}
	}
	newContent, _, replaced := content.ReplaceIllustrationMarker(
		contentMD, *index, content.IllustrationImageMarkdown(marker.Caption, drawing.URL),
	)
	if !replaced {
		return nil, &content.ValidationError{Field: "index", Message: "маркер иллюстрации не найден"}
	}

	return &TaskSolutionIllustrationConfirmResult{ContentMD: newContent}, nil
}

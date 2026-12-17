package admin

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

type theoryIllustrationAudit struct {
	TopicID           uuid.UUID  `json:"topic_id"`
	Version           int        `json:"version"`
	Kind              string     `json:"kind"`
	DrawingID         uuid.UUID  `json:"drawing_id"`
	ReplacedDrawingID *uuid.UUID `json:"replaced_drawing_id,omitempty"`
}

// GenerateTheoryIllustration генерирует превью иллюстрации для черновой версии
// теории по индексу маркера и не изменяет текст черновика.
//
// Если передан replaceDrawingID, после успешной генерации предыдущий
// неподтверждённый рисунок удаляется best-effort через библиотеку рисунков:
// ошибка удаления не отменяет успешную генерацию.
func (s *Service) GenerateTheoryIllustration(
	ctx context.Context, actor Actor, id uuid.UUID, index int, replaceDrawingID *uuid.UUID,
) (*TheoryIllustrationResult, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.illustrations == nil {
		return nil, errors.New("генерация иллюстраций не настроена")
	}

	theory, err := s.content.GetTheory(ctx, id)
	if err != nil {
		return nil, err
	}
	if theory.Status != content.StatusDraft {
		return nil, fmt.Errorf("генерировать иллюстрацию можно только у черновика: %w", content.ErrConflict)
	}

	markers := content.ParseIllustrations(theory.ContentMD)
	if index < 0 || index >= len(markers) {
		return nil, &content.ValidationError{Field: "index", Message: "маркер иллюстрации не найден"}
	}
	marker := markers[index]
	if !marker.Complete() {
		return nil, &content.ValidationError{
			Field: "illustration", Message: "у маркера иллюстрации не заполнены вид, подпись или описание",
		}
	}

	generated, err := s.illustrations.GenerateIllustration(ctx, IllustrationInput{
		Kind: marker.Kind, Brief: marker.Brief, Caption: marker.Caption,
	}, actor.ID)
	if err != nil {
		return nil, err
	}
	if generated == nil || strings.TrimSpace(generated.URL) == "" {
		return nil, fmt.Errorf("%w: инструмент рисунков не вернул адрес", ErrIllustrationFailed)
	}

	audit := theoryIllustrationAudit{
		TopicID: theory.TopicID, Version: theory.Version, Kind: marker.Kind, DrawingID: generated.DrawingID,
	}
	if replaceDrawingID != nil && *replaceDrawingID != generated.DrawingID {
		audit.ReplacedDrawingID = replaceDrawingID
		s.deletePreviousDrawing(ctx, *replaceDrawingID)
	}

	s.recordAudit(ctx, actor, "generate_theory_illustration", "theory", &id, nil, audit)

	return &TheoryIllustrationResult{
		DrawingID: generated.DrawingID,
		URL:       generated.URL,
		Kind:      marker.Kind,
		Caption:   marker.Caption,
	}, nil
}

// deletePreviousDrawing удаляет предыдущий неподтверждённый рисунок
// best-effort: ошибка только логируется и не влияет на результат генерации.
func (s *Service) deletePreviousDrawing(ctx context.Context, drawingID uuid.UUID) {
	if s.drawings == nil {
		return
	}
	if err := s.drawings.DeleteDrawing(ctx, drawingID); err != nil {
		if s.logger != nil {
			s.logger.Error("не удалось удалить предыдущий неподтверждённый рисунок", "error", err, "drawing_id", drawingID)
		}
	}
}

// ConfirmTheoryIllustration заменяет маркер черновика на Markdown-изображение
// с адресом сохранённого рисунка и сохраняет черновик.
func (s *Service) ConfirmTheoryIllustration(
	ctx context.Context, actor Actor, id uuid.UUID, index int, drawingID uuid.UUID,
) (*TheoryIllustrationConfirmResult, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.drawings == nil {
		return nil, errors.New("библиотека рисунков не настроена")
	}

	theory, err := s.content.GetTheory(ctx, id)
	if err != nil {
		return nil, err
	}
	if theory.Status != content.StatusDraft {
		return nil, fmt.Errorf("подтвердить иллюстрацию можно только у черновика: %w", content.ErrConflict)
	}

	markers := content.ParseIllustrations(theory.ContentMD)
	if index < 0 || index >= len(markers) {
		return nil, &content.ValidationError{Field: "index", Message: "маркер иллюстрации не найден"}
	}
	marker := markers[index]
	if !marker.Complete() {
		return nil, &content.ValidationError{
			Field: "illustration", Message: "у маркера иллюстрации не заполнены вид, подпись или описание",
		}
	}

	drawing, err := s.drawings.GetDrawing(ctx, drawingID)
	if err != nil {
		return nil, err
	}
	if drawing == nil || strings.TrimSpace(drawing.URL) == "" {
		return nil, fmt.Errorf("%w: инструмент рисунков не вернул адрес", ErrIllustrationFailed)
	}

	caption := content.EscapeIllustrationCaption(marker.Caption)
	// Подпись остаётся в alt-тексте изображения для доступности и дублируется
	// отдельной строкой под рисунком: Markdown сам по себе не выводит alt
	// визуально, а методист и ученик должны видеть подпись из маркера.
	imageMarkdown := "![" + caption + "](" + drawing.URL + ")\n\n*" + caption + "*"
	newContent := theory.ContentMD[:marker.Start] + imageMarkdown + theory.ContentMD[marker.End:]

	updatedBy := actor.ID
	updated, err := s.content.UpdateTheory(ctx, id, content.TheoryInput{
		ContentMD: newContent, UpdatedBy: &updatedBy,
	})
	if err != nil {
		return nil, fmt.Errorf("сохранить иллюстрацию в черновике: %w", err)
	}

	remaining := content.ParseIllustrations(updated.ContentMD)

	return &TheoryIllustrationConfirmResult{
		Theory: updated, ContentMD: updated.ContentMD, Illustrations: remaining, Remaining: len(remaining),
	}, nil
}

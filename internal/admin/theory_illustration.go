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
	TopicID   uuid.UUID `json:"topic_id"`
	Version   int       `json:"version"`
	Kind      string    `json:"kind"`
	DrawingID uuid.UUID `json:"drawing_id"`
}

// GenerateTheoryIllustration генерирует одну иллюстрацию для черновой версии
// теории по индексу маркера и заменяет маркер на Markdown-изображение.
func (s *Service) GenerateTheoryIllustration(ctx context.Context, actor Actor, id uuid.UUID, index int) (*TheoryIllustrationResult, error) {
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

	imageMarkdown := "![" + content.EscapeIllustrationCaption(marker.Caption) + "](" + generated.URL + ")"
	newContent := theory.ContentMD[:marker.Start] + imageMarkdown + theory.ContentMD[marker.End:]

	updatedBy := actor.ID
	updated, err := s.content.UpdateTheory(ctx, id, content.TheoryInput{
		ContentMD: newContent, UpdatedBy: &updatedBy,
	})
	if err != nil {
		return nil, fmt.Errorf("сохранить иллюстрацию в черновике: %w", err)
	}

	s.recordAudit(ctx, actor, "generate_theory_illustration", "theory", &id, nil, theoryIllustrationAudit{
		TopicID: theory.TopicID, Version: theory.Version, Kind: marker.Kind, DrawingID: generated.DrawingID,
	})

	remaining := content.ParseIllustrations(updated.ContentMD)

	return &TheoryIllustrationResult{
		Theory: updated, ContentMD: updated.ContentMD, Illustrations: remaining, Remaining: len(remaining),
	}, nil
}

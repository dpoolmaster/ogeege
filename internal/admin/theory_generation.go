package admin

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/markdown"
)

const theoryRetryInstruction = "\n\n### Исправление разметки формул\n\n" +
	"Предыдущий ответ не прошёл проверку разметки формул: %s.\n" +
	"Верни исправленный текст теории целиком без служебных пояснений. " +
	"Оформляй формулы только в $...$ и $$...$$; квадратные скобки используй только внутри формул, " +
	"не используй \\(...\\), \\[...\\] и сырые окружения вне формул."

// normalizeTheoryText нормализует разметку иллюстраций и LaTeX в ответе модели.
func normalizeTheoryText(source string) string {
	return content.NormalizeIllustrations(markdown.NormalizeLaTeX(source))
}

// generateTheoryText отправляет промпт теории в модель, нормализует ответ и
// проверяет разметку формул. При ошибке проверки формул выполняется ровно
// один автоповтор с исходным промптом и текстом ошибки.
func (s *Service) generateTheoryText(ctx context.Context, actor Actor, topicID uuid.UUID, prompt *content.TheoryPrompt) (*ai.GenerateTextResult, error) {
	if s.text == nil {
		return nil, errors.New("генерация текста не настроена")
	}

	result, normalized, err := s.generateTheoryAttempt(ctx, actor, topicID, prompt, prompt.Text)
	if err != nil {
		return nil, err
	}
	validationErr := content.ValidateTheoryContent(normalized)
	if validationErr == nil {
		return theoryTextResult(result, normalized), nil
	}

	retryPrompt := buildTheoryRetryPrompt(prompt.Text, validationErr)
	retryResult, retryNormalized, retryErr := s.generateTheoryAttempt(ctx, actor, topicID, prompt, retryPrompt)
	if retryErr != nil {
		return nil, retryErr
	}
	if err := content.ValidateTheoryContent(retryNormalized); err != nil {
		return nil, err
	}

	return theoryTextResult(retryResult, retryNormalized), nil
}

func (s *Service) generateTheoryAttempt(ctx context.Context, actor Actor, topicID uuid.UUID, prompt *content.TheoryPrompt, promptText string) (*ai.GenerateTextResult, string, error) {
	result, err := s.text.GenerateText(ctx, ai.TemplateGenerateTheory, promptText, actor.ID)
	if err != nil {
		return nil, "", err
	}
	if result == nil {
		return nil, "", errors.New("модель вернула пустой ответ")
	}
	normalized := normalizeTheoryText(result.Content)
	s.recordAudit(ctx, actor, "generate_theory", "topic", &topicID, nil, promptAudit{
		PromptFile: prompt.PromptFile, Model: result.Model,
	})

	return result, normalized, nil
}

func theoryTextResult(source *ai.GenerateTextResult, text string) *ai.GenerateTextResult {
	copied := *source
	copied.Content = text

	return &copied
}

func buildTheoryRetryPrompt(original string, validationErr error) string {
	return strings.TrimSpace(original) + fmt.Sprintf(theoryRetryInstruction, validationErr.Error())
}

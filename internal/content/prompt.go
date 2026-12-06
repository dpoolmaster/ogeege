package content

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	topicdocs "oge-ege/docs"
	"oge-ege/prompts"
)

// ErrSubtopicGenerationUnavailable сообщает, что у трека не задан файл промпта
// и генерация подтем недоступна.
var ErrSubtopicGenerationUnavailable = errors.New("генерация подтем не настроена для трека")

// SubtopicPrompt — собранный промпт генерации подтем темы.
type SubtopicPrompt struct {
	TopicID    uuid.UUID
	ExamID     uuid.UUID
	PromptFile string
	Text       string
}

// BuildSubtopicPrompt собирает промпт генерации подтем из файла трека и
// встроенной спецификации полей рубрикатора.
//
// Текст читается при каждом вызове: правка файла промпта не требует миграций.
// Подставляются названия раздела и крупной темы, а спецификация заменяет
// соответствующую подстановку в файле промпта.
func (s *Service) BuildSubtopicPrompt(ctx context.Context, topicID uuid.UUID) (*SubtopicPrompt, error) {
	topic, err := s.repo.GetTopic(ctx, s.db, topicID)
	if err != nil {
		return nil, err
	}
	if topic.NodeType != NodeTopic {
		return nil, invalid("topic_id", "промпт доступен только для крупной темы")
	}

	exam, err := s.repo.GetExam(ctx, s.db, topic.ExamID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(exam.SubtopicPromptFile) == "" {
		return nil, ErrSubtopicGenerationUnavailable
	}

	raw, err := prompts.Resolve(exam.SubtopicPromptFile)
	if err != nil {
		return nil, invalid("subtopic_prompt_file", fmt.Sprintf("файл промпта трека недоступен: %v", err))
	}

	themeName := topic.Title
	if topic.ParentID != nil {
		parent, err := s.repo.GetTopic(ctx, s.db, *topic.ParentID)
		if err != nil {
			return nil, err
		}
		themeName = parent.Title
	}

	text := buildSubtopicPromptText(string(raw), themeName, topic.Title, topic.Code)

	return &SubtopicPrompt{
		TopicID:    topic.ID,
		ExamID:     topic.ExamID,
		PromptFile: exam.SubtopicPromptFile,
		Text:       text,
	}, nil
}

// buildSubtopicPromptText подставляет названия раздела и темы, код темы, а
// также спецификацию полей рубрикатора вместо подстановки в файле промпта.
func buildSubtopicPromptText(source, themeName, subthemeName, topicCode string) string {
	text := strings.NewReplacer(
		"{{theme_name}}", themeName,
		"{{subtheme_name}}", subthemeName,
		"{{topic_code}}", topicCode,
		"{{spec_dop_fields}}", strings.TrimSpace(string(topicdocs.TopicFieldsSpec)),
	).Replace(source)

	return strings.TrimSpace(text)
}

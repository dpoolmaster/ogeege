package content

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

// subtopicsRepo — тестовый репозиторий для проверки типа узла и замены подтем.
type subtopicsRepo struct {
	Repository
	exam      *Exam
	topics    map[uuid.UUID]*Topic
	byCode    map[string]*Topic
	blockers  map[uuid.UUID][]RelatedObject
	created   []Topic
	deleted   []uuid.UUID
	kimLinks  int
	kesLinks  int
	subtree   int
	descend   bool
	recompute bool
}

func newSubtopicsRepo() *subtopicsRepo {
	return &subtopicsRepo{
		topics:   make(map[uuid.UUID]*Topic),
		byCode:   make(map[string]*Topic),
		blockers: make(map[uuid.UUID][]RelatedObject),
	}
}

func (r *subtopicsRepo) addTopic(topic *Topic) {
	r.topics[topic.ID] = topic
	r.byCode[topic.Code] = topic
}

func (r *subtopicsRepo) GetExam(_ context.Context, _ db.Querier, id uuid.UUID) (*Exam, error) {
	if r.exam == nil || r.exam.ID != id {
		return nil, ErrNotFound
	}

	return r.exam, nil
}

func (r *subtopicsRepo) GetTopic(_ context.Context, _ db.Querier, id uuid.UUID) (*Topic, error) {
	topic, ok := r.topics[id]
	if !ok {
		return nil, ErrNotFound
	}

	return topic, nil
}

func (r *subtopicsRepo) CreateTopic(_ context.Context, _ db.Querier, topic *Topic) error {
	r.created = append(r.created, *topic)
	r.addTopic(topic)

	return nil
}

func (r *subtopicsRepo) UpdateTopic(_ context.Context, _ db.Querier, topic *Topic) error {
	r.addTopic(topic)

	return nil
}

func (r *subtopicsRepo) ListTopics(_ context.Context, _ db.Querier, filter TopicFilter) ([]Topic, error) {
	var result []Topic
	for _, topic := range r.topics {
		if filter.ExamID != nil && topic.ExamID != *filter.ExamID {
			continue
		}
		result = append(result, *topic)
	}

	return result, nil
}

func (r *subtopicsRepo) ListSubtopics(_ context.Context, _ db.Querier, parentID uuid.UUID) ([]Topic, error) {
	var result []Topic
	for _, topic := range r.topics {
		if topic.ParentID != nil && *topic.ParentID == parentID {
			result = append(result, *topic)
		}
	}

	return result, nil
}

func (r *subtopicsRepo) DeleteSubtopics(_ context.Context, _ db.Querier, parentID uuid.UUID) error {
	for id, topic := range r.topics {
		if topic.ParentID != nil && *topic.ParentID == parentID {
			r.deleted = append(r.deleted, id)
			delete(r.topics, id)
		}
	}

	return nil
}

func (r *subtopicsRepo) CreateTopics(ctx context.Context, q db.Querier, topics []Topic) error {
	for i := range topics {
		if err := r.CreateTopic(ctx, q, &topics[i]); err != nil {
			return err
		}
	}

	return nil
}

func (r *subtopicsRepo) TopicSubtreeMaxDepth(_ context.Context, _ db.Querier, _ uuid.UUID) (int, error) {
	return r.subtree, nil
}

func (r *subtopicsRepo) RecomputeTopicSubtreeTypes(_ context.Context, _ db.Querier, _ uuid.UUID, _ int) error {
	r.recompute = true

	return nil
}

func (r *subtopicsRepo) IsTopicDescendant(_ context.Context, _ db.Querier, _, _ uuid.UUID) (bool, error) {
	return r.descend, nil
}

func (r *subtopicsRepo) CountTopicReferences(_ context.Context, _ db.Querier, _ []uuid.UUID) (int, int, error) {
	return r.kimLinks, r.kesLinks, nil
}

func (r *subtopicsRepo) ListDeleteBlockers(_ context.Context, _ db.Querier, _ DeleteTarget, id uuid.UUID) ([]RelatedObject, error) {
	return r.blockers[id], nil
}

func (r *subtopicsRepo) DeleteTopic(_ context.Context, _ db.Querier, id uuid.UUID) error {
	delete(r.topics, id)

	return nil
}

func TestListSubtopicsReturnsDirectChildren(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	childID := uuid.Must(uuid.NewV7())
	otherID := uuid.Must(uuid.NewV7())
	repo := newSubtopicsRepo()
	repo.addTopic(&Topic{ID: topicID, Code: "fractions", NodeType: NodeTopic})
	repo.addTopic(&Topic{ID: childID, ParentID: &topicID, Code: "fractions/common", NodeType: NodeSubtopic})
	repo.addTopic(&Topic{ID: otherID, Code: "other", NodeType: NodeTopic})
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	subtopics, err := service.ListSubtopics(context.Background(), topicID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(subtopics) != 1 || subtopics[0].ID != childID {
		t.Fatalf("подтемы = %+v, ожидалась одна подтема %s", subtopics, childID)
	}
}

func TestCreateTopicDerivesNodeType(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	subtopicID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		parent   *uuid.UUID
		existing *Topic
		want     NodeType
	}{
		{name: "раздел", want: NodeSection},
		{name: "крупная тема", parent: &sectionID, existing: &Topic{ID: sectionID, ExamID: examID, NodeType: NodeSection}, want: NodeTopic},
		{name: "подтема", parent: &topicID, existing: &Topic{ID: topicID, ExamID: examID, NodeType: NodeTopic}, want: NodeSubtopic},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newSubtopicsRepo()
			repo.exam = &Exam{ID: examID, Code: "oge_math"}
			if tt.existing != nil {
				repo.addTopic(tt.existing)
			}
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

			topic, err := service.CreateTopic(context.Background(), TopicInput{
				ExamID: examID, ParentID: tt.parent, Code: "t", Title: "Тема", OrderIndex: 1,
			})
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if topic.NodeType != tt.want {
				t.Fatalf("тип узла = %q, ожидалось %q", topic.NodeType, tt.want)
			}
		})
	}

	t.Run("четвёртый уровень запрещён", func(t *testing.T) {
		repo := newSubtopicsRepo()
		repo.exam = &Exam{ID: examID, Code: "oge_math"}
		repo.addTopic(&Topic{ID: subtopicID, ExamID: examID, NodeType: NodeSubtopic})
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		_, err := service.CreateTopic(context.Background(), TopicInput{
			ExamID: examID, ParentID: &subtopicID, Code: "t", Title: "Тема", OrderIndex: 1,
		})
		var validationErr *ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "parent_id" {
			t.Fatalf("ошибка = %v, ожидалась ошибка валидации parent_id", err)
		}
	})
}

func TestUpdateTopicRecomputesSubtree(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())

	t.Run("перемещение поддерева", func(t *testing.T) {
		repo := newSubtopicsRepo()
		repo.addTopic(&Topic{ID: sectionID, ExamID: examID, Code: "section", NodeType: NodeSection})
		repo.addTopic(&Topic{ID: topicID, ExamID: examID, Code: "topic", NodeType: NodeSection})
		repo.subtree = 0
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		topic, err := service.UpdateTopic(context.Background(), topicID, TopicInput{
			Code: "topic", Title: "Тема", OrderIndex: 1, ParentID: &sectionID,
		})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if topic.NodeType != NodeTopic {
			t.Fatalf("тип узла = %q, ожидалось %q", topic.NodeType, NodeTopic)
		}
		if !repo.recompute {
			t.Fatal("ожидался пересчёт типов поддерева")
		}
	})

	t.Run("перемещение внутрь своего поддерева запрещено", func(t *testing.T) {
		repo := newSubtopicsRepo()
		repo.addTopic(&Topic{ID: sectionID, ExamID: examID, Code: "section", NodeType: NodeSection})
		repo.addTopic(&Topic{ID: topicID, ExamID: examID, Code: "topic", NodeType: NodeSection})
		repo.descend = true
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		_, err := service.UpdateTopic(context.Background(), topicID, TopicInput{
			Code: "topic", Title: "Тема", OrderIndex: 1, ParentID: &sectionID,
		})
		var validationErr *ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "parent_id" {
			t.Fatalf("ошибка = %v, ожидалась ошибка валидации parent_id", err)
		}
	})

	t.Run("перемещение глубже третьего уровня запрещено", func(t *testing.T) {
		repo := newSubtopicsRepo()
		repo.addTopic(&Topic{ID: sectionID, ExamID: examID, Code: "section", NodeType: NodeSection})
		repo.addTopic(&Topic{ID: topicID, ExamID: examID, Code: "topic", NodeType: NodeSection})
		repo.subtree = 2
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		_, err := service.UpdateTopic(context.Background(), topicID, TopicInput{
			Code: "topic", Title: "Тема", OrderIndex: 1, ParentID: &sectionID,
		})
		var validationErr *ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "parent_id" {
			t.Fatalf("ошибка = %v, ожидалась ошибка валидации parent_id", err)
		}
	})
}

func TestReplaceSubtopics(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	oldID := uuid.Must(uuid.NewV7())

	setup := func() *subtopicsRepo {
		repo := newSubtopicsRepo()
		repo.addTopic(&Topic{ID: topicID, ExamID: examID, Code: "numbers", Title: "Числа", NodeType: NodeTopic})
		repo.addTopic(&Topic{ID: oldID, ExamID: examID, ParentID: &topicID, Code: "old", Title: "Старая", NodeType: NodeSubtopic})

		return repo
	}

	validItems := []SubtopicInput{
		{Code: "a", Title: "Первая", OrderIndex: 1},
		{Code: "b", Title: "Вторая", OrderIndex: 2},
	}

	t.Run("замена подтем без зависимостей", func(t *testing.T) {
		repo := setup()
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		result, err := service.ReplaceSubtopics(context.Background(), topicID, validItems)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if result.Created != 2 {
			t.Fatalf("создано = %d, ожидалось 2", result.Created)
		}
		for _, topic := range repo.created {
			if topic.NodeType != NodeSubtopic {
				t.Fatalf("тип = %q, ожидался subtopic", topic.NodeType)
			}
			if topic.ParentID == nil || *topic.ParentID != topicID {
				t.Fatalf("родитель = %v, ожидалась тема", topic.ParentID)
			}
		}
		if _, ok := repo.topics[oldID]; ok {
			t.Fatal("старая подтема не удалена")
		}
	})

	t.Run("подтема с заданиями", func(t *testing.T) {
		repo := setup()
		repo.blockers[oldID] = []RelatedObject{{Kind: RelatedTasks, Filter: "topic_id", ID: oldID, Count: 1}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		_, err := service.ReplaceSubtopics(context.Background(), topicID, validItems)
		var conflict *DeleteConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("ошибка = %v, ожидался конфликт", err)
		}
		if len(repo.created) != 0 || len(repo.deleted) != 0 {
			t.Fatal("при блокере изменения недопустимы")
		}
	})

	t.Run("ошибка в наборе", func(t *testing.T) {
		tests := []struct {
			name  string
			items []SubtopicInput
		}{
			{name: "пустой набор", items: nil},
			{name: "пустой код", items: []SubtopicInput{{Code: " ", Title: "Т", OrderIndex: 1}}},
			{name: "дубликат кода", items: []SubtopicInput{{Code: "a", Title: "Т", OrderIndex: 1}, {Code: "a", Title: "У", OrderIndex: 2}}},
			{name: "повтор порядка", items: []SubtopicInput{{Code: "a", Title: "Т", OrderIndex: 1}, {Code: "b", Title: "У", OrderIndex: 1}}},
			{name: "отрицательный порядок", items: []SubtopicInput{{Code: "a", Title: "Т", OrderIndex: -1}}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				repo := setup()
				service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

				_, err := service.ReplaceSubtopics(context.Background(), topicID, tt.items)
				var validationErr *ValidationError
				if !errors.As(err, &validationErr) {
					t.Fatalf("ошибка = %v, ожидалась ошибка валидации", err)
				}
				if len(repo.deleted) != 0 {
					t.Fatal("при ошибке набора ничего не должно удаляться")
				}
			})
		}
	})

	t.Run("код занят другой темой трека", func(t *testing.T) {
		repo := setup()
		repo.addTopic(&Topic{ID: uuid.Must(uuid.NewV7()), ExamID: examID, Code: "a", Title: "Другая", NodeType: NodeTopic})
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		_, err := service.ReplaceSubtopics(context.Background(), topicID, validItems)
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("ошибка = %v, ожидался конфликт", err)
		}
		var codeConflict *CodeConflictError
		if !errors.As(err, &codeConflict) {
			t.Fatalf("ошибка = %v, ожидался CodeConflictError", err)
		}
		if codeConflict.Field != "items[0].code" {
			t.Fatalf("поле ошибки = %q, ожидалось items[0].code", codeConflict.Field)
		}
		if len(repo.deleted) != 0 {
			t.Fatal("до удаления подтем код должен быть проверен")
		}
	})

	t.Run("освобождение привязок", func(t *testing.T) {
		repo := setup()
		repo.kimLinks = 3
		repo.kesLinks = 2
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		result, err := service.ReplaceSubtopics(context.Background(), topicID, validItems)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if result.ReleasedKimLinks != 3 || result.ReleasedKesLinks != 2 || result.ReleasedLinks() != 5 {
			t.Fatalf("освобождено = %+v", result)
		}
	})

	t.Run("подтемы только у крупной темы", func(t *testing.T) {
		repo := setup()
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		_, err := service.ReplaceSubtopics(context.Background(), oldID, validItems)
		var validationErr *ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "topic_id" {
			t.Fatalf("ошибка = %v, ожидалась ошибка валидации topic_id", err)
		}
	})
}

func TestParseSubtopics(t *testing.T) {
	t.Run("массив без служебных полей", func(t *testing.T) {
		raw := "```json\n[{\"id\":\"x\",\"exam_id\":\"y\",\"parent_id\":\"z\",\"node_type\":\"subtopic\",\"code\":\"a\",\"title\":\"Тема\",\"order_index\":1,\"recommended_grades\":[5,9],\"content\":{\"concepts\":[\"понятие\"]}}]\n```"
		items, err := ParseSubtopics(raw)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(items) != 1 || items[0].Code != "a" || items[0].OrderIndex != 1 {
			t.Fatalf("разбор = %+v", items)
		}
		if string(items[0].Content) == "" {
			t.Fatal("ожидалось содержимое поля content")
		}
	})

	t.Run("пустой ответ", func(t *testing.T) {
		if _, err := ParseSubtopics("  "); err == nil {
			t.Fatal("ожидалась ошибка")
		}
	})

	t.Run("не массив", func(t *testing.T) {
		if _, err := ParseSubtopics(`{"code":"a"}`); err == nil {
			t.Fatal("ожидалась ошибка")
		}
	})

	t.Run("элемент не объект", func(t *testing.T) {
		_, err := ParseSubtopics(`[{"code":"a"}, "строка"]`)
		var validationErr *ValidationError
		if !errors.As(err, &validationErr) {
			t.Fatalf("ошибка = %v, ожидалась ошибка валидации", err)
		}
		if validationErr.Field != "items[1]" {
			t.Fatalf("поле ошибки = %q, ожидалось items[1]", validationErr.Field)
		}
	})
}

func TestTopicMetadataValidation(t *testing.T) {
	grade := func(value int) *int { return &value }

	tests := []struct {
		name  string
		input TopicInput
		field string
	}{
		{
			name:  "недопустимая значимость",
			input: TopicInput{Content: json.RawMessage(`{"concepts":[]}`), OgeSignificance: json.RawMessage(`{"importance":"critical"}`)},
			field: "oge_significance.importance",
		},
		{
			name:  "дубликаты классов",
			input: TopicInput{RecommendedGrades: []int{5, 5}},
			field: "recommended_grades",
		},
		{
			name:  "классы не по возрастанию",
			input: TopicInput{RecommendedGrades: []int{9, 5}},
			field: "recommended_grades",
		},
		{
			name:  "класс вне диапазона",
			input: TopicInput{TargetGrade: grade(12)},
			field: "target_grade",
		},
		{
			name:  "неизвестный ключ",
			input: TopicInput{Content: json.RawMessage(`{"unknown":[]}`)},
			field: "content.unknown",
		},
		{
			name:  "неверный тип значения",
			input: TopicInput{LearningOutcomes: json.RawMessage(`{"knowledge":"строка"}`)},
			field: "learning_outcomes.knowledge",
		},
		{
			name:  "не объект",
			input: TopicInput{MethodologicalRecommendations: json.RawMessage(`[]`)},
			field: "methodological_recommendations",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			metadata := metadataFromTopicInput(tt.input)
			err := metadata.validate("")
			var validationErr *ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("ошибка = %v, ожидалась ошибка валидации", err)
			}
			if validationErr.Field != tt.field {
				t.Fatalf("поле = %q, ожидалось %q", validationErr.Field, tt.field)
			}
		})
	}

	t.Run("корректные значения", func(t *testing.T) {
		metadata := metadataFromTopicInput(TopicInput{
			TargetGrade:                   grade(9),
			IntroducedInGrade:             grade(5),
			RecommendedGrades:             []int{5, 6, 9},
			Content:                       json.RawMessage(`{"concepts":["a"],"skills":[],"knowledge":[],"boundaries":[]}`),
			LearningOutcomes:              json.RawMessage(`{"knowledge":[],"skills":[],"competencies":[]}`),
			OgeSignificance:               json.RawMessage(`{"importance":"high","description":"d","exam_usage":[],"prerequisite":true}`),
			OgeRelevance:                  json.RawMessage(`{"relevance":"low","description":"d","related_content":[],"application":[]}`),
			MethodologicalRecommendations: json.RawMessage(`{"recommended_sequence":[],"teaching_approach":[],"common_difficulties":[],"revision_focus":[]}`),
		})
		if err := metadata.validate(""); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
	})
}

func TestValidateSubtopicPromptFile(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    string
		wantErr bool
	}{
		{name: "пустой", value: "", want: ""},
		{name: "корректный", value: "prompts/themes-oge-math-rubriks-generator.md", want: "prompts/themes-oge-math-rubriks-generator.md"},
		{name: "абсолютный", value: "/etc/passwd.md", wantErr: true},
		{name: "выход вверх", value: "prompts/../docs/x.md", wantErr: true},
		{name: "вне prompts", value: "docs/spec.md", wantErr: true},
		{name: "не md", value: "prompts/x.txt", wantErr: true},
		{name: "обратные слэши", value: "prompts\\x.md", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := validatePromptFile("subtopic_prompt_file", tt.value)
			if tt.wantErr {
				if err == nil {
					t.Fatal("ожидалась ошибка")
				}

				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if got != tt.want {
				t.Fatalf("путь = %q, ожидалось %q", got, tt.want)
			}
		})
	}
}

func TestBuildSubtopicPromptText(t *testing.T) {
	text := buildSubtopicPromptText("Раздел {{theme_name}}, тема {{subtheme_name}}, код {{topic_code}}.\n{{spec_dop_fields}}", "Числа", "Дроби", "1.2")
	if text == "" {
		t.Fatal("ожидался непустой промпт")
	}
	for _, want := range []string{"Раздел Числа, тема Дроби, код 1.2", "Спецификация дополнительных полей рубрикатора"} {
		if !contains(text, want) {
			t.Fatalf("в промпте нет %q", want)
		}
	}
	if contains(text, "{{") {
		t.Fatal("в промпте остались подстановки")
	}
}

func TestBuildSubtopicPromptWithoutExamFile(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	repo := newSubtopicsRepo()
	repo.exam = &Exam{ID: examID, Code: "oge_math"}
	repo.addTopic(&Topic{ID: topicID, ExamID: examID, Code: "numbers", Title: "Числа", NodeType: NodeTopic})
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	_, err := service.BuildSubtopicPrompt(context.Background(), topicID)
	if !errors.Is(err, ErrSubtopicGenerationUnavailable) {
		t.Fatalf("ошибка = %v, ожидалась ErrSubtopicGenerationUnavailable", err)
	}
}

func TestBuildSubtopicPromptSubstitutesNames(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	repo := newSubtopicsRepo()
	repo.exam = &Exam{ID: examID, Code: "oge_math", SubtopicPromptFile: "prompts/themes-oge-math-rubriks-generator.md"}
	repo.addTopic(&Topic{ID: sectionID, ExamID: examID, Code: "numbers", Title: "Числа и вычисления", NodeType: NodeSection})
	repo.addTopic(&Topic{ID: topicID, ExamID: examID, ParentID: &sectionID, Code: "fractions", Title: "Дроби", NodeType: NodeTopic})
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	prompt, err := service.BuildSubtopicPrompt(context.Background(), topicID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !contains(prompt.Text, "Числа и вычисления") || !contains(prompt.Text, "Дроби") {
		t.Fatal("ожидалась подстановка названий раздела и темы")
	}
	if contains(prompt.Text, "{{theme_name}}") || contains(prompt.Text, "{{subtheme_name}}") || contains(prompt.Text, "{{topic_code}}") {
		t.Fatal("в промпте остались подстановки")
	}
}

func contains(haystack, needle string) bool {
	return strings.Contains(haystack, needle)
}

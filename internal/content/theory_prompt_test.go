package content

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func newTheoryService(t *testing.T, repo Repository) *Service {
	t.Helper()

	return NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
}

func intPtr(value int) *int {
	return &value
}

func addTheoryHierarchy(repo *subtopicsRepo, examID uuid.UUID) (sectionID, topicID, subtopicID uuid.UUID) {
	sectionID = uuid.Must(uuid.NewV7())
	topicID = uuid.Must(uuid.NewV7())
	subtopicID = uuid.Must(uuid.NewV7())
	repo.addTopic(&Topic{
		ID: sectionID, ExamID: examID, Code: "numbers", Title: "Числа и вычисления",
		NodeType: NodeSection, OrderIndex: 1,
	})
	repo.addTopic(&Topic{
		ID: topicID, ExamID: examID, ParentID: &sectionID, Code: "fractions", Title: "Дроби",
		NodeType: NodeTopic, OrderIndex: 1,
	})
	repo.addTopic(&Topic{
		ID: subtopicID, ExamID: examID, ParentID: &topicID, Code: "fractions.common", Title: "Обыкновенные дроби",
		NodeType: NodeSubtopic, OrderIndex: 1,
	})

	return sectionID, topicID, subtopicID
}

func TestBuildTheoryPromptForSubtopic(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	repo := newSubtopicsRepo()
	repo.exam = &Exam{ID: examID, Code: "oge_math", Title: "ОГЭ по математике", TheoryPromptFile: "prompts/theory-generator.md"}
	_, _, subtopicID := addTheoryHierarchy(repo, examID)
	subtopic := repo.topics[subtopicID]
	subtopic.Description = "Понятие обыкновенной дроби."
	subtopic.TargetGrade = intPtr(9)
	subtopic.Content = []byte(`{"concepts":["числитель","знаменатель"],"skills":["сравнивать дроби"]}`)
	subtopic.OgeSignificance = []byte(`{"importance":"high","prerequisite":true}`)
	subtopic.RecommendedGrades = []int{5, 6, 9}

	prompt, err := newTheoryService(t, repo).BuildTheoryPrompt(context.Background(), subtopicID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if prompt.PromptFile != "prompts/theory-generator.md" {
		t.Fatalf("файл промпта = %q", prompt.PromptFile)
	}
	for _, want := range []string{
		"ОГЭ по математике",
		"9",
		"Числа и вычисления > Дроби > Обыкновенные дроби",
		"fractions.common",
		"Понятие обыкновенной дроби.",
		"числитель",
		"сравнивать дроби",
		"высокая",
		"Необходимая предпосылка:** да",
		"Рекомендуемые классы: 5, 6, 9",
	} {
		if !strings.Contains(prompt.Text, want) {
			t.Fatalf("в промпте нет %q:\n%s", want, prompt.Text)
		}
	}
	if strings.Contains(prompt.Text, "{{") || strings.Contains(prompt.Text, "}}") {
		t.Fatal("в промпте остались плейсхолдеры")
	}
}

func TestBuildTheoryPromptForTopic(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	repo := newSubtopicsRepo()
	repo.exam = &Exam{ID: examID, Title: "ОГЭ", TheoryPromptFile: "prompts/theory-generator.md", TargetGrade: intPtr(9)}
	_, topicID, _ := addTheoryHierarchy(repo, examID)
	topic := repo.topics[topicID]
	topic.LearningOutcomes = []byte(`{"knowledge":["свойства дробей"],"skills":["приводить к знаменателю"],"competencies":["самопроверка"]}`)
	topic.IntroducedInGrade = intPtr(5)

	prompt, err := newTheoryService(t, repo).BuildTheoryPrompt(context.Background(), topicID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	for _, want := range []string{
		"Числа и вычисления > Дроби",
		"Ожидаемые результаты",
		"свойства дробей",
		"приводить к знаменателю",
		"самопроверка",
		"Класс введения: 5",
	} {
		if !strings.Contains(prompt.Text, want) {
			t.Fatalf("в промпте нет %q:\n%s", want, prompt.Text)
		}
	}
	if strings.Contains(prompt.Text, "fractions.common") {
		t.Fatal("в промпт крупной темы попал код подтемы")
	}
}

func TestBuildTheoryPromptGradeSources(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name         string
		nodeGrade    *int
		parentGrade  *int
		examGrade    *int
		wantGrade    string
		wantFieldErr bool
	}{
		{name: "класс узла", nodeGrade: intPtr(7), parentGrade: intPtr(8), examGrade: intPtr(9), wantGrade: "7"},
		{name: "класс предка", parentGrade: intPtr(8), examGrade: intPtr(9), wantGrade: "8"},
		{name: "класс трека", examGrade: intPtr(11), wantGrade: "11"},
		{name: "класс не задан", wantFieldErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newSubtopicsRepo()
			repo.exam = &Exam{
				ID: examID, Code: "oge_math", Title: "Трек",
				TheoryPromptFile: "prompts/theory-generator.md", TargetGrade: tt.examGrade,
			}
			_, topicID, subtopicID := addTheoryHierarchy(repo, examID)
			repo.topics[topicID].TargetGrade = tt.parentGrade
			repo.topics[subtopicID].TargetGrade = tt.nodeGrade

			prompt, err := newTheoryService(t, repo).BuildTheoryPrompt(context.Background(), subtopicID)
			if tt.wantFieldErr {
				var validationErr *ValidationError
				if !errors.As(err, &validationErr) {
					t.Fatalf("ошибка = %v, ожидалась ValidationError", err)
				}
				if validationErr.Field != "target_grade" {
					t.Fatalf("поле ошибки = %q, ожидалось target_grade", validationErr.Field)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if !strings.Contains(prompt.Text, "ученика "+tt.wantGrade+" класса") {
				t.Fatalf("в промпте не указан класс %s", tt.wantGrade)
			}
		})
	}
}

func TestBuildTheoryPromptRejectsSection(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	repo := newSubtopicsRepo()
	repo.exam = &Exam{ID: examID, Title: "Трек", TheoryPromptFile: "prompts/theory-generator.md", TargetGrade: intPtr(9)}
	sectionID, _, _ := addTheoryHierarchy(repo, examID)

	_, err := newTheoryService(t, repo).BuildTheoryPrompt(context.Background(), sectionID)
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("ошибка = %v, ожидалась ValidationError", err)
	}
	if validationErr.Field != "topic_id" {
		t.Fatalf("поле ошибки = %q", validationErr.Field)
	}
}

func TestBuildTheoryPromptWithoutPromptFile(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	repo := newSubtopicsRepo()
	repo.exam = &Exam{ID: examID, Title: "Трек", TargetGrade: intPtr(9)}
	_, _, subtopicID := addTheoryHierarchy(repo, examID)

	_, err := newTheoryService(t, repo).BuildTheoryPrompt(context.Background(), subtopicID)
	if !errors.Is(err, ErrTheoryGenerationUnavailable) {
		t.Fatalf("ошибка = %v, ожидалась ErrTheoryGenerationUnavailable", err)
	}
}

func TestBuildTheoryPromptUnavailableFile(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	repo := newSubtopicsRepo()
	repo.exam = &Exam{ID: examID, Title: "Трек", TheoryPromptFile: "prompts/missing.md", TargetGrade: intPtr(9)}
	_, _, subtopicID := addTheoryHierarchy(repo, examID)

	_, err := newTheoryService(t, repo).BuildTheoryPrompt(context.Background(), subtopicID)
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("ошибка = %v, ожидалась ValidationError", err)
	}
	if validationErr.Field != "theory_prompt_file" {
		t.Fatalf("поле ошибки = %q", validationErr.Field)
	}
}

func TestBuildTheoryPromptSinglePassSubstitution(t *testing.T) {
	text := buildTheoryPromptText(
		"{{exam_title}}|{{grade}}|{{topic_path}}|{{topic_code}}|{{topic_context}}",
		"Экзамен {{grade}}", 9, "Раздел {{exam_title}}", "{{exam_title}}", "Контекст {{topic_code}}",
	)
	want := "Экзамен {{grade}}|9|Раздел {{exam_title}}|{{exam_title}}|Контекст {{topic_code}}"
	if text != want {
		t.Fatalf("текст = %q, ожидалось %q", text, want)
	}
}

func TestFormatTopicContext(t *testing.T) {
	tests := []struct {
		name    string
		topic   Topic
		want    []string
		notWant []string
		wantErr string
	}{
		{
			name:  "пустые поля",
			topic: Topic{},
			want:  []string{"Дополнительные сведения о теме не заполнены."},
		},
		{
			name: "пустые вложенные значения пропускаются",
			topic: Topic{
				Description:       "   ",
				Content:           []byte(`{"concepts":[],"skills":null,"knowledge":["правило"]}`),
				LearningOutcomes:  []byte(`{}`),
				OgeSignificance:   []byte(`{"importance":"medium","description":"","prerequisite":false}`),
				OgeRelevance:      []byte(`{"applicable":[],"application":["решение задач"]}`),
				RecommendedGrades: []int{5, 9},
				IntroducedInGrade: intPtr(5),
			},
			want: []string{
				"**Знания:**", "правило", "**Значимость:** средняя",
				"**Необходимая предпосылка:** нет", "**Области применения:**", "решение задач",
				"Класс введения: 5", "Рекомендуемые классы: 5, 9",
			},
			notWant: []string{"Понятия", "Навыки", "Ожидаемые результаты"},
		},
		{
			name: "перечисления, списки и неизвестные ключи",
			topic: Topic{
				Description:                   "Краткое описание",
				Content:                       []byte(`{"concepts":["дробь","числитель"],"extra_key":{"nested":1}}`),
				OgeSignificance:               []byte(`{"importance":"low","description":"Нужно для задач","exam_usage":["задание 1"],"prerequisite":true}`),
				OgeRelevance:                  []byte(`{"relevance":"high","related_content":["проценты"],"application":["практика"]}`),
				MethodologicalRecommendations: []byte(`{"teaching_approach":["наглядность"],"common_difficulties":["знаменатель"]}`),
			},
			want: []string{
				"Описание:", "Краткое описание",
				"**Понятия:**", "- дробь", "- числитель",
				"**extra_key:** {\"nested\":1}",
				"**Значимость:** вспомогательная",
				"**Обоснование:** Нужно для задач",
				"**Применение на экзамене:**", "- задание 1",
				"**Необходимая предпосылка:** да",
				"**Релевантность:** высокая",
				"**Связанное содержание:**", "- проценты",
				"**Области применения:**", "- практика",
				"**Методические подходы:**", "- наглядность",
				"**Типичные трудности:**", "- знаменатель",
			},
			notWant: []string{"{{", "null", "[]"},
		},
		{
			name:    "некорректный JSON",
			topic:   Topic{Content: []byte(`{"concepts":`)},
			wantErr: "content",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := formatTopicContext(&tt.topic)
			if tt.wantErr != "" {
				var validationErr *ValidationError
				if !errors.As(err, &validationErr) {
					t.Fatalf("ошибка = %v, ожидалась ValidationError", err)
				}
				if validationErr.Field != tt.wantErr {
					t.Fatalf("поле ошибки = %q, ожидалось %q", validationErr.Field, tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("текст ошибки не содержит поле: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Fatalf("в контексте нет %q:\n%s", want, got)
				}
			}
			for _, notWant := range tt.notWant {
				if strings.Contains(got, notWant) {
					t.Fatalf("в контексте не должно быть %q:\n%s", notWant, got)
				}
			}
		})
	}
}

func TestFormatTopicContextKeepsUnknownKeys(t *testing.T) {
	topic := Topic{Content: []byte(`{"concepts":["дробь"],"extra_key":"значение","empty_key":null}`)}
	got, err := formatTopicContext(&topic)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !strings.Contains(got, "**extra_key:** \"значение\"") {
		t.Fatalf("неизвестный ключ потерян:\n%s", got)
	}
	if strings.Contains(got, "empty_key") {
		t.Fatalf("пустой неизвестный ключ не должен выводиться:\n%s", got)
	}
}

type theoryExamRepo struct {
	Repository
	exam    *Exam
	created *Exam
	updated *Exam
}

func (r *theoryExamRepo) CreateExam(_ context.Context, _ db.Querier, exam *Exam) error {
	r.created = exam
	return nil
}

func (r *theoryExamRepo) UpdateExam(_ context.Context, _ db.Querier, exam *Exam) error {
	r.updated = exam
	return nil
}

func (r *theoryExamRepo) GetExam(_ context.Context, _ db.Querier, id uuid.UUID) (*Exam, error) {
	if r.exam == nil || r.exam.ID != id {
		return nil, ErrNotFound
	}
	return r.exam, nil
}

func TestCreateExamValidatesTheoryFields(t *testing.T) {
	tests := []struct {
		name  string
		input ExamInput
		field string
	}{
		{
			name:  "путь вне prompts",
			input: ExamInput{Code: "e", Title: "Трек", Subject: "math", TheoryPromptFile: "docs/theory.md"},
			field: "theory_prompt_file",
		},
		{
			name:  "путь не md",
			input: ExamInput{Code: "e", Title: "Трек", Subject: "math", TheoryPromptFile: "prompts/theory.txt"},
			field: "theory_prompt_file",
		},
		{
			name:  "класс слишком мал",
			input: ExamInput{Code: "e", Title: "Трек", Subject: "math", TargetGrade: intPtr(0)},
			field: "target_grade",
		},
		{
			name:  "класс слишком велик",
			input: ExamInput{Code: "e", Title: "Трек", Subject: "math", TargetGrade: intPtr(12)},
			field: "target_grade",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &theoryExamRepo{}
			_, err := newTheoryService(t, repo).CreateExam(context.Background(), tt.input)
			var validationErr *ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("ошибка = %v, ожидалась ValidationError", err)
			}
			if validationErr.Field != tt.field {
				t.Fatalf("поле ошибки = %q, ожидалось %q", validationErr.Field, tt.field)
			}
		})
	}
}

func TestCreateAndUpdateExamStoreTheoryFields(t *testing.T) {
	service := newTheoryService(t, &theoryExamRepo{})
	exam, err := service.CreateExam(context.Background(), ExamInput{
		Code: "oge_math", Title: "ОГЭ", Subject: "math",
		TheoryPromptFile: "prompts/theory-generator.md", TargetGrade: intPtr(9),
	})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if exam.TheoryPromptFile != "prompts/theory-generator.md" || exam.TargetGrade == nil || *exam.TargetGrade != 9 {
		t.Fatalf("поля трека = %+v", exam)
	}

	examID := uuid.Must(uuid.NewV7())
	repo := &theoryExamRepo{exam: &Exam{ID: examID, Code: "oge_math", Title: "ОГЭ", Subject: "math"}}
	service = newTheoryService(t, repo)
	updated, err := service.UpdateExam(context.Background(), examID, ExamInput{
		Code: "oge_math", Title: "ОГЭ обновлён", Subject: "math",
		TheoryPromptFile: "prompts/theory-generator.md", TargetGrade: intPtr(11),
	})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if updated.TheoryPromptFile != "prompts/theory-generator.md" || updated.TargetGrade == nil || *updated.TargetGrade != 11 {
		t.Fatalf("поля трека = %+v", updated)
	}
	if repo.updated == nil {
		t.Fatal("изменения не сохранены")
	}
}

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

type taskSolutionRepo struct {
	Repository
	year   *ExamYear
	exam   *Exam
	kim    *KimNumber
	topics map[uuid.UUID]*Topic
	rubric *Rubric
}

func newTaskSolutionRepo() *taskSolutionRepo {
	return &taskSolutionRepo{topics: make(map[uuid.UUID]*Topic)}
}

func (r *taskSolutionRepo) GetExamYear(_ context.Context, _ db.Querier, id uuid.UUID) (*ExamYear, error) {
	if r.year == nil || r.year.ID != id {
		return nil, ErrNotFound
	}
	return r.year, nil
}

func (r *taskSolutionRepo) GetExam(_ context.Context, _ db.Querier, id uuid.UUID) (*Exam, error) {
	if r.exam == nil || r.exam.ID != id {
		return nil, ErrNotFound
	}
	return r.exam, nil
}

func (r *taskSolutionRepo) GetKimNumber(_ context.Context, _ db.Querier, id uuid.UUID) (*KimNumber, error) {
	if r.kim == nil || r.kim.ID != id {
		return nil, ErrNotFound
	}
	return r.kim, nil
}

func (r *taskSolutionRepo) GetTopic(_ context.Context, _ db.Querier, id uuid.UUID) (*Topic, error) {
	topic, ok := r.topics[id]
	if !ok {
		return nil, ErrNotFound
	}
	copied := *topic
	return &copied, nil
}

func (r *taskSolutionRepo) GetActiveRubric(_ context.Context, _ db.Querier, kimNumberID, examYearID uuid.UUID) (*Rubric, error) {
	if r.rubric == nil || r.rubric.KimNumberID != kimNumberID || r.rubric.ExamYearID != examYearID {
		return nil, ErrNotFound
	}
	copied := *r.rubric
	return &copied, nil
}

type taskSolutionFixture struct {
	repo        *taskSolutionRepo
	service     *Service
	examID      uuid.UUID
	yearID      uuid.UUID
	kimID       uuid.UUID
	sectionID   uuid.UUID
	topicID     uuid.UUID
	subtopicID  uuid.UUID
	optionOneID uuid.UUID
	optionTwoID uuid.UUID
}

func newTaskSolutionFixture() *taskSolutionFixture {
	f := &taskSolutionFixture{
		repo:        newTaskSolutionRepo(),
		examID:      uuid.Must(uuid.NewV7()),
		yearID:      uuid.Must(uuid.NewV7()),
		kimID:       uuid.Must(uuid.NewV7()),
		sectionID:   uuid.Must(uuid.NewV7()),
		topicID:     uuid.Must(uuid.NewV7()),
		subtopicID:  uuid.Must(uuid.NewV7()),
		optionOneID: uuid.Must(uuid.NewV7()),
		optionTwoID: uuid.Must(uuid.NewV7()),
	}
	grade := 9
	f.repo.exam = &Exam{ID: f.examID, Code: "oge_math", Title: "ОГЭ математика", Subject: "math"}
	f.repo.year = &ExamYear{ID: f.yearID, ExamID: f.examID, Year: 2026}
	f.repo.kim = &KimNumber{
		ID: f.kimID, ExamYearID: f.yearID, Number: 19, Part: 2,
		AnswerType: AnswerTypeExtended, MaxPrimaryScore: 2, Title: "Задание 19",
		Description: "Проверяет умение решать квадратные уравнения.",
	}
	f.repo.topics[f.sectionID] = &Topic{
		ID: f.sectionID, ExamID: f.examID, Code: "2", Title: "Алгебра", NodeType: NodeSection,
	}
	f.repo.topics[f.topicID] = &Topic{
		ID: f.topicID, ExamID: f.examID, ParentID: &f.sectionID, Code: "2.1", Title: "Уравнения",
		NodeType: NodeTopic, TargetGrade: &grade,
	}
	f.repo.topics[f.subtopicID] = &Topic{
		ID: f.subtopicID, ExamID: f.examID, ParentID: &f.topicID, Code: "2.1.3", Title: "Квадратные уравнения",
		NodeType: NodeSubtopic,
	}
	f.service = NewService(f.repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	return f
}

func (f *taskSolutionFixture) input() TaskSolutionInput {
	return TaskSolutionInput{
		ExamYearID:    f.yearID,
		KimNumberID:   f.kimID,
		TopicID:       &f.subtopicID,
		Difficulty:    DifficultyMedium,
		StatementMD:   "Решите уравнение $x^2 - 5x + 6 = 0$.",
		AnswerSpec:    json.RawMessage(`{"kind":"extended"}`),
		AnswerDisplay: "2; 3",
	}
}

func TestBuildTaskSolutionContextSuccess(t *testing.T) {
	f := newTaskSolutionFixture()
	f.repo.rubric = &Rubric{
		ID: uuid.Must(uuid.NewV7()), KimNumberID: f.kimID, ExamYearID: f.yearID, Version: 2,
		Criteria: RubricCriteria{
			{Code: "C1", Description: "Верное решение", MaxPoints: 1},
			{Code: "C2", Description: "Верный ответ", MaxPoints: 1},
		},
	}
	in := f.input()
	in.AnswerDisplay = "2 и 3"

	result, err := f.service.BuildTaskSolutionContext(context.Background(), in)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if result.ExamSubject != "math" || result.AnswerType != "extended" || result.AnswerKind != "extended" {
		t.Fatalf("служебные поля = %+v", result)
	}
	if result.TrackTitle != "ОГЭ математика" || result.SubjectTitle != "Математика" {
		t.Fatalf("трек и предмет = %q / %q", result.TrackTitle, result.SubjectTitle)
	}
	if result.ExamYear != "2025/2026" || result.Grade != "9" {
		t.Fatalf("год и класс = %q / %q", result.ExamYear, result.Grade)
	}
	if result.TopicPath != "Алгебра > Уравнения > Квадратные уравнения" {
		t.Fatalf("путь тем = %q", result.TopicPath)
	}
	if result.KimNumber != 19 || result.KimTitle != "Задание 19" ||
		result.KimDescription != "Проверяет умение решать квадратные уравнения." || result.KimPart != 2 ||
		result.KimAnswerType != "развёрнутый ответ" || result.Difficulty != "среднее" {
		t.Fatalf("параметры КИМ = %+v", result)
	}
	if result.StatementMD != "Решите уравнение $x^2 - 5x + 6 = 0$." || result.AnswerDisplay != "2 и 3" {
		t.Fatalf("данные задания = %+v", result)
	}
	for _, fragment := range []string{"C1", "C2", "Верное решение", "Верный ответ", "максимум 1"} {
		if !strings.Contains(result.AnswerRules, fragment) {
			t.Fatalf("в правилах нет %q: %s", fragment, result.AnswerRules)
		}
	}
	for _, code := range []string{"oge_math", "2.1.3", "2.1"} {
		if strings.Contains(result.TopicPath, code) || strings.Contains(result.TrackTitle, code) ||
			strings.Contains(result.SubjectTitle, code) {
			t.Fatalf("в контекст попал код %q: %+v", code, result)
		}
	}
}

func TestBuildTaskSolutionContextWithoutDescription(t *testing.T) {
	f := newTaskSolutionFixture()
	f.repo.kim.Description = "   "

	result, err := f.service.BuildTaskSolutionContext(context.Background(), f.input())
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if result.KimDescription != "" {
		t.Fatalf("описание = %q, ожидалась пустая строка", result.KimDescription)
	}
}

func TestBuildTaskSolutionContextErrors(t *testing.T) {
	tests := []struct {
		name   string
		field  string
		mutate func(*taskSolutionFixture, *TaskSolutionInput)
	}{
		{
			name:  "тема не выбрана",
			field: "topic_id",
			mutate: func(_ *taskSolutionFixture, in *TaskSolutionInput) {
				in.TopicID = nil
			},
		},
		{
			name:  "тема-раздел",
			field: "topic_id",
			mutate: func(f *taskSolutionFixture, in *TaskSolutionInput) {
				in.TopicID = &f.sectionID
			},
		},
		{
			name:  "чужой трек",
			field: "topic_id",
			mutate: func(f *taskSolutionFixture, in *TaskSolutionInput) {
				foreignExam := uuid.Must(uuid.NewV7())
				foreignTopic := uuid.Must(uuid.NewV7())
				f.repo.topics[foreignTopic] = &Topic{
					ID: foreignTopic, ExamID: foreignExam, Title: "Чужая тема", NodeType: NodeSubtopic,
				}
				in.TopicID = &foreignTopic
			},
		},
		{
			name:  "несогласованный КИМ",
			field: "kim_number_id",
			mutate: func(f *taskSolutionFixture, in *TaskSolutionInput) {
				otherYear := uuid.Must(uuid.NewV7())
				f.repo.kim.ExamYearID = otherYear
			},
		},
		{
			name:  "пустое условие",
			field: "statement_md",
			mutate: func(_ *taskSolutionFixture, in *TaskSolutionInput) {
				in.StatementMD = "   "
			},
		},
		{
			name:  "неизвестная тема",
			field: "topic_id",
			mutate: func(_ *taskSolutionFixture, in *TaskSolutionInput) {
				missing := uuid.Must(uuid.NewV7())
				in.TopicID = &missing
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newTaskSolutionFixture()
			in := f.input()
			tt.mutate(f, &in)
			_, err := f.service.BuildTaskSolutionContext(context.Background(), in)
			var validation *ValidationError
			if !errors.As(err, &validation) || validation.Field != tt.field {
				t.Fatalf("ошибка = %v, ожидалось ValidationError поля %s", err, tt.field)
			}
		})
	}
}

func TestBuildTaskSolutionContextAllowsMissingRules(t *testing.T) {
	tests := []struct {
		name          string
		spec          string
		wantKind      string
		wantRulesPart string
	}{
		{
			name:          "правила не заданы",
			spec:          `{}`,
			wantKind:      "",
			wantRulesPart: "Правила проверки ответа не заданы",
		},
		{
			name:          "тип выбран, допустимые ответы пусты",
			spec:          `{"kind":"number"}`,
			wantKind:      "number",
			wantRulesPart: "Допустимые ответы: не заданы",
		},
		{
			name:          "выбор без правильного варианта",
			spec:          `{"kind":"choice"}`,
			wantKind:      "choice",
			wantRulesPart: "правильные варианты не заданы",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := taskSolutionShortFixture()
			in := f.input()
			in.AnswerSpec = json.RawMessage(tt.spec)
			in.Options = []TaskOptionInput{
				{ID: f.optionOneID, Position: 1, ContentMD: "Первый вариант"},
				{ID: f.optionTwoID, Position: 2, ContentMD: "Второй вариант"},
			}
			result, err := f.service.BuildTaskSolutionContext(context.Background(), in)
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if result.AnswerKind != tt.wantKind {
				t.Fatalf("тип проверки = %q, ожидалось %q", result.AnswerKind, tt.wantKind)
			}
			if !strings.Contains(result.AnswerRules, tt.wantRulesPart) {
				t.Fatalf("в правилах нет %q: %s", tt.wantRulesPart, result.AnswerRules)
			}
		})
	}
}

func TestBuildTaskSolutionContextGradeFallback(t *testing.T) {
	f := newTaskSolutionFixture()
	f.repo.topics[f.topicID].TargetGrade = nil
	f.repo.exam.TargetGrade = nil

	result, err := f.service.BuildTaskSolutionContext(context.Background(), f.input())
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if result.Grade != "не указан" {
		t.Fatalf("класс = %q, ожидалось «не указан»", result.Grade)
	}
}

func TestBuildTaskSolutionContextGradeInheritance(t *testing.T) {
	tests := []struct {
		name       string
		topicGrade *int
		subGrade   *int
		examGrade  *int
		want       string
	}{
		{name: "подтема", subGrade: intPtr(11), topicGrade: intPtr(9), examGrade: intPtr(10), want: "11"},
		{name: "крупная тема", topicGrade: intPtr(9), examGrade: intPtr(10), want: "9"},
		{name: "трек", examGrade: intPtr(10), want: "10"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newTaskSolutionFixture()
			f.repo.topics[f.subtopicID].TargetGrade = tt.subGrade
			f.repo.topics[f.topicID].TargetGrade = tt.topicGrade
			f.repo.exam.TargetGrade = tt.examGrade
			result, err := f.service.BuildTaskSolutionContext(context.Background(), f.input())
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if result.Grade != tt.want {
				t.Fatalf("класс = %q, ожидалось %q", result.Grade, tt.want)
			}
		})
	}
}

func taskSolutionShortFixture() *taskSolutionFixture {
	f := newTaskSolutionFixture()
	f.repo.kim.AnswerType = AnswerTypeShort
	f.repo.kim.Number = 6
	f.repo.kim.Part = 1
	f.repo.kim.Title = "Задание 6"
	return f
}

func TestFormatTaskAnswerRulesKinds(t *testing.T) {
	t.Run("number", func(t *testing.T) {
		f := taskSolutionShortFixture()
		in := f.input()
		in.AnswerSpec = json.RawMessage(`{"kind":"number","accepted":["12","1/2"],"units":["см","м"],"tolerance":{"type":"absolute","value":0.01}}`)
		result, err := f.service.BuildTaskSolutionContext(context.Background(), in)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		for _, want := range []string{"12", "1/2", "см", "м", "абсолютный", "0.01"} {
			if !strings.Contains(result.AnswerRules, want) {
				t.Fatalf("нет %q: %s", want, result.AnswerRules)
			}
		}
	})

	t.Run("text", func(t *testing.T) {
		f := taskSolutionShortFixture()
		in := f.input()
		in.AnswerSpec = json.RawMessage(`{"kind":"text","accepted":["Москва","Москва-сити"],"case_sensitive":true,"ignore_yo":true,"ignore_hyphen":true}`)
		result, err := f.service.BuildTaskSolutionContext(context.Background(), in)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		for _, want := range []string{"Москва", "Москва-сити", "Учитывать регистр: да", "«ё» и «е»: да", "дефис и пробел: да"} {
			if !strings.Contains(result.AnswerRules, want) {
				t.Fatalf("нет %q: %s", want, result.AnswerRules)
			}
		}
	})

	t.Run("digits", func(t *testing.T) {
		f := taskSolutionShortFixture()
		in := f.input()
		in.AnswerSpec = json.RawMessage(`{"kind":"digits","accepted":["1324"],"length":4,"order_matters":false}`)
		result, err := f.service.BuildTaskSolutionContext(context.Background(), in)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		for _, want := range []string{"1324", "Длина последовательности: 4", "Порядок цифр важен: нет"} {
			if !strings.Contains(result.AnswerRules, want) {
				t.Fatalf("нет %q: %s", want, result.AnswerRules)
			}
		}
	})

	t.Run("interval", func(t *testing.T) {
		f := taskSolutionShortFixture()
		in := f.input()
		in.AnswerSpec = json.RawMessage(`{"kind":"interval","accepted":["[-3;2]","(-3;2)"]}`)
		result, err := f.service.BuildTaskSolutionContext(context.Background(), in)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		for _, want := range []string{"[-3;2]", "(-3;2)", "промежуток"} {
			if !strings.Contains(result.AnswerRules, want) {
				t.Fatalf("нет %q: %s", want, result.AnswerRules)
			}
		}
	})

	t.Run("choice без UUID", func(t *testing.T) {
		f := taskSolutionShortFixture()
		in := f.input()
		in.AnswerSpec = json.RawMessage(`{"kind":"choice","option_ids":["` + f.optionOneID.String() + `"]}`)
		in.Options = []TaskOptionInput{
			{ID: f.optionTwoID, Position: 2, ContentMD: "Второй вариант", IsCorrect: false},
			{ID: f.optionOneID, Position: 1, ContentMD: "Первый вариант", IsCorrect: true},
		}
		result, err := f.service.BuildTaskSolutionContext(context.Background(), in)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if !strings.Contains(result.AnswerRules, "Первый вариант") {
			t.Fatalf("нет правильного варианта: %s", result.AnswerRules)
		}
		if strings.Contains(result.AnswerRules, "Второй вариант") {
			t.Fatalf("неправильный вариант попал в правила: %s", result.AnswerRules)
		}
		if strings.Contains(result.AnswerRules, f.optionOneID.String()) || strings.Contains(result.AnswerRules, f.optionTwoID.String()) {
			t.Fatalf("в правилах есть UUID варианта: %s", result.AnswerRules)
		}
		if len(result.Options) != 2 || result.Options[0] != "Первый вариант" || result.Options[1] != "Второй вариант" {
			t.Fatalf("варианты = %+v", result.Options)
		}
	})

	t.Run("extended без рубрики", func(t *testing.T) {
		f := newTaskSolutionFixture()
		result, err := f.service.BuildTaskSolutionContext(context.Background(), f.input())
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if !strings.Contains(result.AnswerRules, "Опубликованная рубрика") {
			t.Fatalf("нет явной фразы об отсутствии рубрики: %s", result.AnswerRules)
		}
	})
}

func TestBuildTaskSolutionContextImages(t *testing.T) {
	t.Run("изображения условия и вариантов", func(t *testing.T) {
		f := taskSolutionShortFixture()
		mediaURL := "/media/tasks/" + uuid.Must(uuid.NewV7()).String() + "/" + uuid.Must(uuid.NewV7()).String() + ".png"
		drawingURL := "/drawings/" + uuid.Must(uuid.NewV7()).String() + ".svg"
		in := f.input()
		in.StatementMD = "Найдите площадь ![Чертёж](" + drawingURL + ")."
		in.AnswerSpec = json.RawMessage(`{"kind":"choice","option_ids":["` + f.optionOneID.String() + `"]}`)
		in.Options = []TaskOptionInput{
			{ID: f.optionTwoID, Position: 2, ContentMD: "Второй ![Фото](" + mediaURL + ")"},
			{ID: f.optionOneID, Position: 1, ContentMD: "Первый вариант", IsCorrect: true},
		}

		result, err := f.service.BuildTaskSolutionContext(context.Background(), in)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if result.StatementMD != "Найдите площадь [рисунок 1]." {
			t.Fatalf("условие = %q", result.StatementMD)
		}
		if len(result.Options) != 2 || result.Options[1] != "Второй [рисунок 2]" {
			t.Fatalf("варианты = %+v", result.Options)
		}
		if len(result.Images) != 2 {
			t.Fatalf("изображений = %d", len(result.Images))
		}
		if result.Images[0].Placement != "условие" || result.Images[0].Caption != "Чертёж" ||
			result.Images[1].Placement != "вариант ответа 2" || result.Images[1].Caption != "Фото" {
			t.Fatalf("изображения = %+v", result.Images)
		}
		if strings.Contains(result.StatementMD, "/drawings/") || strings.Contains(strings.Join(result.Options, " "), "/media/") {
			t.Fatalf("сырые адреса остались в тексте: %q, %+v", result.StatementMD, result.Options)
		}
	})

	t.Run("без изображений", func(t *testing.T) {
		f := taskSolutionShortFixture()
		in := f.input()
		in.AnswerSpec = json.RawMessage(`{"kind":"number","accepted":["12"]}`)
		result, err := f.service.BuildTaskSolutionContext(context.Background(), in)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(result.Images) != 0 {
			t.Fatalf("изображения = %+v", result.Images)
		}
	})

	t.Run("ошибка внешнего адреса", func(t *testing.T) {
		f := taskSolutionShortFixture()
		in := f.input()
		in.AnswerSpec = json.RawMessage(`{"kind":"number","accepted":["12"]}`)
		in.StatementMD = "Условие ![Схема](https://example.com/scheme.png)"
		_, err := f.service.BuildTaskSolutionContext(context.Background(), in)
		var validation *ValidationError
		if !errors.As(err, &validation) || validation.Field != "statement_md" {
			t.Fatalf("ошибка = %v, ожидалось ValidationError statement_md", err)
		}
	})
}

func TestTaskAnswerRulesHaveNoRawJSON(t *testing.T) {
	f := taskSolutionShortFixture()
	in := f.input()
	in.AnswerSpec = json.RawMessage(`{"kind":"number","accepted":["12"],"units":["см"],"tolerance":{"type":"relative","value":0.1}}`)
	result, err := f.service.BuildTaskSolutionContext(context.Background(), in)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	for _, forbidden := range []string{`{"kind"`, `"accepted"`, `"option_ids"`, `"tolerance"`} {
		if strings.Contains(result.AnswerRules, forbidden) {
			t.Fatalf("в правилах остался сырой JSON %q: %s", forbidden, result.AnswerRules)
		}
	}
}

func TestReplaceIllustrationMarkerAndImageMarkdown(t *testing.T) {
	markdown := "До\n\n```illustration\nkind: geometry\ncaption: Высота [CH]\nbrief: Треугольник ABC\n```\n\nПосле"
	replacement := IllustrationImageMarkdown("Высота [CH]", "/drawings/01900000-0000-7000-8000-000000000001.svg")
	updated, marker, ok := ReplaceIllustrationMarker(markdown, 0, replacement)
	if !ok {
		t.Fatal("маркер не найден")
	}
	if marker.Kind != "geometry" || marker.Caption != "Высота [CH]" {
		t.Fatalf("маркер = %+v", marker)
	}
	want := "До\n\n![Высота \\[CH\\]](/drawings/01900000-0000-7000-8000-000000000001.svg)\n\n*Высота \\[CH\\]*\n\nПосле"
	if updated != want {
		t.Fatalf("результат = %q, ожидалось %q", updated, want)
	}
	if _, _, ok := ReplaceIllustrationMarker(markdown, 5, replacement); ok {
		t.Fatal("неверный индекс не должен находиться")
	}
}

func TestNormalizeMarkupAndValidateReferenceSolution(t *testing.T) {
	source := "Текст и $50%$."
	normalized := NormalizeMarkup(source)
	if !strings.Contains(normalized, `$50\%$`) {
		t.Fatalf("LaTeX не нормализован: %q", normalized)
	}
	if err := ValidateReferenceSolution(`Формула $x^2$`); err != nil {
		t.Fatalf("корректная разметка отклонена: %v", err)
	}
	if err := ValidateReferenceSolution(`Формула $x^{2$`); err == nil {
		t.Fatal("несбалансированная формула принята")
	}
}

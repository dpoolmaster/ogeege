// Package seed создаёт стартовый учебный контент.
package seed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/ids"
)

type trackSpec struct {
	code            string
	title           string
	durationMinutes int
	part1Count      int
	lastNumber      int
	scoreMode       string
	sourceBank      content.ImportBank
	projectGUID     string
}

const (
	scoreModeGrade = "grade"
	scoreModeTest  = "test"
)

var tracks = []trackSpec{
	{
		code: "oge_math", title: "ОГЭ математика", durationMinutes: 235, part1Count: 19, lastNumber: 25,
		scoreMode: scoreModeGrade, sourceBank: content.ImportBankOGE, projectGUID: "DE0E276E497AB3784C3FC4CC20248DC0",
	},
	{
		code: "ege_math_profile", title: "ЕГЭ математика (профиль)", durationMinutes: 235, part1Count: 11, lastNumber: 18,
		scoreMode: scoreModeTest, sourceBank: content.ImportBankEGE, projectGUID: "AC437B34557F88EA4115D2F374B0A07B",
	},
	{
		code: "ege_math_base", title: "ЕГЭ математика (база)", durationMinutes: 180, part1Count: 21, lastNumber: 21,
		scoreMode: scoreModeGrade, sourceBank: content.ImportBankEGE, projectGUID: "E040A72A1A3DABA14C90C97E0B6EE7DC",
	},
}

// Options управляет составом стартового контента.
type Options struct {
	// SkipContent отключает создание тем, теории, заданий и демонстрационного пробника.
	SkipContent bool
}

// Run создаёт демонстрационный контент; повторный запуск не создаёт дубликатов.
func Run(ctx context.Context, service *content.Service, logger *slog.Logger, opts Options) error {
	year := examYearForDate(time.Now())

	for _, spec := range tracks {
		if err := seedTrack(ctx, service, logger, spec, year, opts); err != nil {
			return fmt.Errorf("заполнить трек %s: %w", spec.code, err)
		}
	}

	return nil
}

// examYearForDate возвращает календарный год экзамена по сентябрьской границе.
func examYearForDate(now time.Time) int {
	if now.Month() >= time.September {
		return now.Year() + 1
	}

	return now.Year()
}

func seedTrack(ctx context.Context, service *content.Service, logger *slog.Logger, spec trackSpec, year int, opts Options) error {
	exam, err := service.GetExamByCode(ctx, spec.code)
	if errors.Is(err, content.ErrNotFound) {
		exam, err = service.CreateExam(ctx, content.ExamInput{
			Code: spec.code, Title: spec.title, Subject: "math",
		})
		if err != nil {
			return fmt.Errorf("создать трек: %w", err)
		}
	} else if err != nil {
		return err
	}

	if exam.Status != content.StatusPublished {
		if _, err := service.PublishExam(ctx, exam.ID); err != nil {
			return fmt.Errorf("опубликовать трек: %w", err)
		}
	}

	if err := service.EnsureImportPreset(ctx, exam.ID, spec.sourceBank, spec.projectGUID); err != nil {
		return fmt.Errorf("задать настройки импорта: %w", err)
	}

	examYear, err := service.GetExamYearByYear(ctx, exam.ID, year)
	if errors.Is(err, content.ErrNotFound) {
		examYear, err = service.CreateExamYear(ctx, content.ExamYearInput{
			ExamID: exam.ID, Year: year, DurationMinutes: spec.durationMinutes,
		})
		if err != nil {
			return fmt.Errorf("создать учебный год: %w", err)
		}
	} else if err != nil {
		return err
	}
	if examYear.Status != content.StatusPublished {
		if _, err := service.PublishExamYear(ctx, examYear.ID); err != nil {
			return fmt.Errorf("опубликовать учебный год: %w", err)
		}
	}

	kimNumbers, err := ensureKimNumbers(ctx, service, examYear.ID, spec)
	if err != nil {
		return err
	}

	if err := ensureRubrics(ctx, service, examYear.ID, kimNumbers); err != nil {
		return err
	}

	if err := ensureScoreScale(ctx, service, examYear, kimNumbers, spec.scoreMode); err != nil {
		return err
	}

	if opts.SkipContent {
		logger.Info("структура трека подготовлена без контента", "code", spec.code, "year", year, "kim_numbers", len(kimNumbers))

		return nil
	}

	// Демонстрационное дерево создаётся только для пустого трека. Если у трека
	// уже есть структура (например, дерево кодификатора), второе дерево с теми
	// же названиями создавать нельзя: темы-дубли разводят задания и фильтры.
	existing, err := service.ListTopics(ctx, content.TopicFilter{ExamID: &exam.ID, Limit: 1})
	if err != nil {
		return fmt.Errorf("прочитать темы трека: %w", err)
	}

	var demoTopic *content.Topic
	if len(existing) == 0 {
		parent, err := ensureTopic(ctx, service, exam.ID, nil, "algebra", "Алгебра", 1)
		if err != nil {
			return err
		}
		child, err := ensureTopic(ctx, service, exam.ID, &parent.ID, "numbers", "Числа и вычисления", 1)
		if err != nil {
			return err
		}
		demoTopic = &child

		for _, topic := range []content.Topic{parent, child} {
			if err := ensureTheory(ctx, service, topic); err != nil {
				return err
			}
		}
	}

	topicsByKim, err := kimTopics(ctx, service, kimNumbers)
	if err != nil {
		return err
	}

	if demoTopic != nil {
		if err := linkDemoTopic(ctx, service, kimNumbers, topicsByKim, *demoTopic); err != nil {
			return err
		}
	}

	published, err := ensureTasks(ctx, service, spec.code, examYear.ID, kimNumbers, topicsByKim)
	if err != nil {
		return err
	}

	if len(published) > 0 {
		if err := ensureVariant(ctx, service, examYear, kimNumbers); err != nil {
			if !errors.Is(err, content.ErrInsufficient) {
				return err
			}
			logger.Info("демонстрационный пробник не создан: не хватает опубликованных заданий", "code", spec.code)
		}
	}

	logger.Info("контент трека подготовлен", "code", spec.code, "year", year, "kim_numbers", len(kimNumbers), "tasks", len(published))

	return nil
}

// linkDemoTopic связывает номера КИМ без темы с демонстрационной темой и
// добавляет их в карту тем, чтобы для них создались демонстрационные задания.
func linkDemoTopic(
	ctx context.Context, service *content.Service, kimNumbers []content.KimNumber,
	topicsByKim map[uuid.UUID]uuid.UUID, demoTopic content.Topic,
) error {
	for _, kim := range kimNumbers {
		if _, ok := topicsByKim[kim.ID]; ok {
			continue
		}
		if _, err := service.SetKimTopics(ctx, kim.ID, []content.KimTopicInput{{TopicID: demoTopic.ID, Weight: 1}}); err != nil {
			return fmt.Errorf("связать номер КИМ %d с демонстрационной темой: %w", kim.Number, err)
		}
		topicsByKim[kim.ID] = demoTopic.ID
	}

	return nil
}

// kimTopics возвращает по теме для демонстрационного задания каждого номера КИМ.
// Связи тем с номерами КИМ настраивает методист в админке, seed их только читает:
// демонстрационное задание получает номер КИМ, у которого связь уже есть.
func kimTopics(ctx context.Context, service *content.Service, kimNumbers []content.KimNumber) (map[uuid.UUID]uuid.UUID, error) {
	topics := make(map[uuid.UUID]uuid.UUID, len(kimNumbers))
	for _, kim := range kimNumbers {
		links, err := service.ListKimTopics(ctx, kim.ID)
		if err != nil {
			return nil, fmt.Errorf("прочитать темы номера КИМ %d: %w", kim.Number, err)
		}
		if topicID, ok := demoTaskTopic(links); ok {
			topics[kim.ID] = topicID
		}
	}

	return topics, nil
}

// demoTaskTopic выбирает тему демонстрационного задания: первую связанную тему.
// Если связей нет, демонстрационное задание для номера КИМ не создаётся.
func demoTaskTopic(links []content.KimTopic) (uuid.UUID, bool) {
	if len(links) == 0 {
		return uuid.Nil, false
	}

	return links[0].TopicID, true
}

func ensureTopic(ctx context.Context, service *content.Service, examID uuid.UUID, parentID *uuid.UUID, code, title string, order int) (content.Topic, error) {
	topic, err := service.GetTopicByCode(ctx, examID, code)
	if err == nil {
		return *topic, nil
	}
	if !errors.Is(err, content.ErrNotFound) {
		return content.Topic{}, err
	}

	created, err := service.CreateTopic(ctx, content.TopicInput{
		ExamID: examID, ParentID: parentID, Code: code, Title: title, OrderIndex: order,
	})
	if err != nil {
		return content.Topic{}, fmt.Errorf("создать тему %s: %w", code, err)
	}

	return *created, nil
}

func ensureKimNumbers(ctx context.Context, service *content.Service, examYearID uuid.UUID, spec trackSpec) ([]content.KimNumber, error) {
	numbers := make([]content.KimNumber, 0, spec.lastNumber)
	for number := 1; number <= spec.lastNumber; number++ {
		part := 1
		answerType := content.AnswerTypeShort
		maxScore := 1
		if number > spec.part1Count {
			part = 2
			answerType = content.AnswerTypeExtended
			maxScore = 2
		}

		kim, err := service.GetKimNumberByNumber(ctx, examYearID, number)
		if errors.Is(err, content.ErrNotFound) {
			kim, err = service.CreateKimNumber(ctx, content.KimNumberInput{
				ExamYearID: examYearID, Number: number, Part: part,
				AnswerType: answerType, MaxPrimaryScore: maxScore,
				Title: fmt.Sprintf("Задание %d", number),
			})
			if err != nil {
				return nil, fmt.Errorf("создать номер КИМ %d: %w", number, err)
			}
		} else if err != nil {
			return nil, err
		}
		numbers = append(numbers, *kim)
	}

	return numbers, nil
}

// ensureTheory создаёт демонстрационную заглушку черновиком: публикация
// теории в MVP является редакционным допуском в публичный контур и поиск.
func ensureTheory(ctx context.Context, service *content.Service, topic content.Topic) error {
	versions, err := service.ListTheoryVersions(ctx, topic.ID)
	if err != nil {
		return err
	}
	if len(versions) > 0 {
		return nil
	}

	body := fmt.Sprintf("## %s\n\nБазовый теоретический материал по теме. Формула: $a^2 + b^2 = c^2$.\n", topic.Title)
	if _, err := service.CreateTheoryVersion(ctx, content.TheoryInput{TopicID: topic.ID, ContentMD: body}); err != nil {
		return fmt.Errorf("создать черновик теории темы %s: %w", topic.Code, err)
	}

	return nil
}

func ensureTasks(ctx context.Context, service *content.Service, code string, examYearID uuid.UUID, kimNumbers []content.KimNumber, topicsByKim map[uuid.UUID]uuid.UUID) ([]content.Task, error) {
	published := make([]content.Task, 0, len(kimNumbers))
	for _, kim := range kimNumbers {
		topicID, ok := topicsByKim[kim.ID]
		if !ok {
			continue
		}
		statement := fmt.Sprintf("Демонстрационное задание трека %s №%d. Вычислите $%d + %d$.", code, kim.Number, kim.Number, kim.Number)
		hash := content.ContentHash(statement)
		reference := referenceSolution(kim)

		task, err := service.GetTaskByHashInYear(ctx, examYearID, hash)
		if errors.Is(err, content.ErrNotFound) {
			task, err = service.CreateTask(ctx, content.TaskInput{
				ExamYearID: examYearID, KimNumberID: kim.ID, TopicID: &topicID,
				Difficulty: content.DifficultyEasy, StatementMD: statement,
				AnswerSpec: answerSpec(kim.AnswerType), AnswerDisplay: "1",
				ReferenceSolutionMD: reference,
				Source:              "seed", SourceRef: "https://fipi.ru",
			})
			if err != nil {
				if errors.Is(err, content.ErrConflict) {
					continue
				}
				return nil, fmt.Errorf("создать задание №%d: %w", kim.Number, err)
			}
		} else if err != nil {
			return nil, err
		}

		if task.Status != content.StatusPublished {
			task, err = service.PublishTask(ctx, task.ID, nil)
			if err != nil {
				return nil, fmt.Errorf("опубликовать задание №%d: %w", kim.Number, err)
			}
		}
		if reference != "" && task.ReferenceSolutionMD == "" {
			task, err = service.UpdateTask(ctx, task.ID, taskInput(*task, reference), nil)
			if err != nil {
				return nil, fmt.Errorf("добавить эталон заданию №%d: %w", kim.Number, err)
			}
		}
		published = append(published, *task)
	}

	if len(kimNumbers) > 0 {
		if topicID, ok := topicsByKim[kimNumbers[0].ID]; ok {
			choice, err := ensureChoiceTask(ctx, service, examYearID, kimNumbers[0], topicID)
			if err != nil {
				return nil, err
			}
			published = append(published, *choice)
		}
	}

	return published, nil
}

func ensureChoiceTask(ctx context.Context, service *content.Service, examYearID uuid.UUID, kim content.KimNumber, topicID uuid.UUID) (*content.Task, error) {
	const statement = "Демонстрационное задание с выбором ответа. Выберите верное равенство."
	optionContents := []content.TaskOptionInput{
		{Position: 1, ContentMD: "1 + 1 = 2", IsCorrect: true},
		{Position: 2, ContentMD: "1 + 1 = 3"},
		{Position: 3, ContentMD: "1 + 1 = 4"},
	}

	hash := content.TaskContentHash(statement, optionContents)
	task, err := service.GetTaskByHashInYear(ctx, examYearID, hash)
	if errors.Is(err, content.ErrNotFound) {
		optionA, err := ids.New()
		if err != nil {
			return nil, err
		}
		optionB, err := ids.New()
		if err != nil {
			return nil, err
		}
		optionC, err := ids.New()
		if err != nil {
			return nil, err
		}

		task, err = service.CreateTask(ctx, content.TaskInput{
			ExamYearID: examYearID, KimNumberID: kim.ID, TopicID: &topicID,
			Difficulty: content.DifficultyEasy, StatementMD: statement,
			AnswerSpec:    json.RawMessage(`{"kind":"choice","option_ids":["` + optionA.String() + `"]}`),
			AnswerDisplay: "1 + 1 = 2",
			Source:        "seed", SourceRef: "https://fipi.ru",
			Options: []content.TaskOptionInput{
				{ID: optionA, Position: 1, ContentMD: "1 + 1 = 2", IsCorrect: true},
				{ID: optionB, Position: 2, ContentMD: "1 + 1 = 3"},
				{ID: optionC, Position: 3, ContentMD: "1 + 1 = 4"},
			},
		})
		if err != nil {
			return nil, fmt.Errorf("создать задание с выбором ответа: %w", err)
		}
	} else if err != nil {
		return nil, err
	}

	if task.Status != content.StatusPublished {
		task, err = service.PublishTask(ctx, task.ID, nil)
		if err != nil {
			return nil, fmt.Errorf("опубликовать задание с выбором ответа: %w", err)
		}
	}

	return task, nil
}

func referenceSolution(kim content.KimNumber) string {
	if kim.AnswerType != content.AnswerTypeExtended {
		return fmt.Sprintf("## Эталонное решение\n\nПравильный ответ: $1$. Задание №%d.", kim.Number)
	}

	return fmt.Sprintf("## Эталонное решение\n\nСумма чисел: $%d + %d = %d$.\n", kim.Number, kim.Number, kim.Number*2)
}

func taskInput(task content.Task, reference string) content.TaskInput {
	options := make([]content.TaskOptionInput, 0, len(task.Options))
	for _, option := range task.Options {
		options = append(options, content.TaskOptionInput{
			ID: option.ID, Position: option.Position, ContentMD: option.ContentMD, IsCorrect: option.IsCorrect,
		})
	}

	return content.TaskInput{
		ExamYearID: task.ExamYearID, KimNumberID: task.KimNumberID, TopicID: task.TopicID,
		Difficulty: task.Difficulty, StatementMD: task.StatementMD, AnswerSpec: task.AnswerSpec,
		AnswerDisplay: task.AnswerDisplay, ReferenceSolutionMD: reference, Source: task.Source,
		SourceRef: task.SourceRef, CreatedBy: task.CreatedBy, Options: options,
	}
}

func answerSpec(answerType content.AnswerType) json.RawMessage {
	if answerType == content.AnswerTypeExtended {
		return json.RawMessage(`{"kind":"extended"}`)
	}

	return json.RawMessage(`{"kind":"number","accepted":["1"]}`)
}

func ensureRubrics(ctx context.Context, service *content.Service, examYearID uuid.UUID, kimNumbers []content.KimNumber) error {
	for _, kim := range kimNumbers {
		if kim.Part != 2 {
			continue
		}

		_, err := service.GetActiveRubric(ctx, kim.ID, examYearID)
		if err == nil {
			continue
		}
		if !errors.Is(err, content.ErrNotFound) {
			return err
		}

		rubric, err := service.CreateRubric(ctx, content.RubricInput{
			KimNumberID: kim.ID, ExamYearID: examYearID,
			Criteria: content.RubricCriteria{{
				Code: "C1", Description: "Обоснованное решение", MaxPoints: kim.MaxPrimaryScore,
			}},
		})
		if err != nil {
			return fmt.Errorf("создать рубрику №%d: %w", kim.Number, err)
		}
		if _, err := service.PublishRubric(ctx, rubric.ID); err != nil {
			return fmt.Errorf("опубликовать рубрику №%d: %w", kim.Number, err)
		}
	}

	return nil
}

func ensureVariant(ctx context.Context, service *content.Service, examYear *content.ExamYear, kimNumbers []content.KimNumber) error {
	full, err := hasFullPublishedMock(ctx, service, examYear, kimNumbers)
	if err != nil {
		return err
	}
	if full {
		return nil
	}

	variant, err := service.GenerateFullMockVariant(ctx, content.FullMockVariantInput{
		ExamYearID: examYear.ID, Title: "Демонстрационный пробник",
	})
	if err != nil {
		return fmt.Errorf("создать полный пробник: %w", err)
	}
	if _, err := service.PublishVariant(ctx, variant.ID); err != nil {
		return fmt.Errorf("опубликовать пробник: %w", err)
	}

	return nil
}

func hasFullPublishedMock(ctx context.Context, service *content.Service, examYear *content.ExamYear, kimNumbers []content.KimNumber) (bool, error) {
	yearID := examYear.ID
	published := content.StatusPublished
	kind := content.VariantMock
	variants, err := service.ListVariants(ctx, content.VariantFilter{
		ExamYearID: &yearID, Status: &published, Kind: &kind, Limit: 200,
	})
	if err != nil {
		return false, err
	}

	for _, variant := range variants {
		detailed, err := service.GetVariant(ctx, variant.ID)
		if err != nil {
			return false, err
		}
		ok, err := isFullMock(ctx, service, detailed, examYear, kimNumbers)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}

	return false, nil
}

func isFullMock(ctx context.Context, service *content.Service, variant *content.Variant, examYear *content.ExamYear, kimNumbers []content.KimNumber) (bool, error) {
	if variant.Kind != content.VariantMock || variant.DurationMinutes != examYear.DurationMinutes {
		return false, nil
	}
	if len(variant.Tasks) != len(kimNumbers) {
		return false, nil
	}

	pointsByKim := make(map[uuid.UUID]int, len(variant.Tasks))
	for _, position := range variant.Tasks {
		task, err := service.GetTask(ctx, position.TaskID)
		if err != nil {
			return false, err
		}
		if task.Status != content.StatusPublished {
			return false, nil
		}
		pointsByKim[task.KimNumberID] = position.Points
	}
	for _, kim := range kimNumbers {
		points, ok := pointsByKim[kim.ID]
		if !ok || points != kim.MaxPrimaryScore {
			return false, nil
		}
	}

	return true, nil
}

func ensureScoreScale(ctx context.Context, service *content.Service, examYear *content.ExamYear, kimNumbers []content.KimNumber, scoreMode string) error {
	scales, err := service.ListScoreScales(ctx, examYear.ID)
	if err != nil {
		return err
	}
	if len(scales) > 0 {
		return nil
	}

	maxPrimary := 0
	for _, kim := range kimNumbers {
		maxPrimary += kim.MaxPrimaryScore
	}

	entries := make([]content.ScoreScaleEntry, 0, maxPrimary+1)
	for primary := 0; primary <= maxPrimary; primary++ {
		testScore := primary
		var grade *int
		if scoreMode == scoreModeTest {
			testScore = primary * 4
			if testScore > 100 {
				testScore = 100
			}
		} else {
			value := gradeFor(primary, maxPrimary)
			grade = &value
		}
		entries = append(entries, content.ScoreScaleEntry{
			PrimaryScore: primary, TestScore: testScore, Grade: grade,
		})
	}

	if _, err := service.ReplaceScoreScales(ctx, content.ScoreScaleInput{
		ExamYearID: examYear.ID, Entries: entries,
	}); err != nil {
		return fmt.Errorf("сохранить шкалу перевода: %w", err)
	}

	return nil
}

func gradeFor(primary, maxPrimary int) int {
	if maxPrimary == 0 {
		return 2
	}

	ratio := float64(primary) / float64(maxPrimary)
	switch {
	case ratio < 0.3:
		return 2
	case ratio < 0.5:
		return 3
	case ratio < 0.7:
		return 4
	default:
		return 5
	}
}

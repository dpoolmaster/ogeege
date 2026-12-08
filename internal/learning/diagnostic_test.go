package learning

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/profile"
	"oge-ege/internal/shared/clock"
)

func TestBuildDiagnosticSampleCoversKimNumbers(t *testing.T) {
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	kim1 := content.KimNumber{ID: uuid.New(), Number: 1}
	kim2 := content.KimNumber{ID: uuid.New(), Number: 2}
	tasks := []content.Task{
		{ID: uuid.New(), KimNumberID: kim2.ID, Difficulty: content.DifficultyHard, CreatedAt: now},
		{ID: uuid.New(), KimNumberID: kim1.ID, Difficulty: content.DifficultyMedium, CreatedAt: now},
		{ID: uuid.New(), KimNumberID: kim1.ID, Difficulty: content.DifficultyEasy, CreatedAt: now.Add(time.Hour)},
	}

	sample, duration, err := BuildDiagnosticSample([]content.KimNumber{kim2, kim1}, tasks)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(sample) != 2 {
		t.Fatalf("заданий в выборке = %d, ожидалось 2", len(sample))
	}
	if sample[0].KimNumberID != kim1.ID || sample[1].KimNumberID != kim2.ID {
		t.Fatal("выборка должна быть упорядочена по номеру КИМ")
	}
	if sample[0].Difficulty != content.DifficultyEasy {
		t.Fatalf("для номера 1 выбрано задание сложности %q", sample[0].Difficulty)
	}
	if duration != 4 {
		t.Fatalf("длительность = %d, ожидалось 4", duration)
	}
}

func TestBuildDiagnosticSampleInsufficient(t *testing.T) {
	kim1 := content.KimNumber{ID: uuid.New(), Number: 1}
	kim2 := content.KimNumber{ID: uuid.New(), Number: 2}
	tasks := []content.Task{{ID: uuid.New(), KimNumberID: kim1.ID, Difficulty: content.DifficultyEasy}}

	if _, _, err := BuildDiagnosticSample([]content.KimNumber{kim1, kim2}, tasks); !errors.Is(err, ErrInsufficientContent) {
		t.Fatalf("ожидалась ошибка нехватки контента, получено %v", err)
	}
}

func TestBuildDiagnosticSampleKeepsCoverageOverDuration(t *testing.T) {
	numbers := make([]content.KimNumber, 0, 20)
	tasks := make([]content.Task, 0, 20)
	for index := 1; index <= 20; index++ {
		kim := content.KimNumber{ID: uuid.New(), Number: index}
		numbers = append(numbers, kim)
		tasks = append(tasks, content.Task{ID: uuid.New(), KimNumberID: kim.ID, Difficulty: content.DifficultyHard})
	}

	sample, duration, err := BuildDiagnosticSample(numbers, tasks)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(sample) != len(numbers) {
		t.Fatalf("покрытие потеряно: %d из %d", len(sample), len(numbers))
	}
	if duration != 60 {
		t.Fatalf("длительность = %d, ожидалось 60", duration)
	}
}

func TestBuildSampleSkipsExtendedNumbers(t *testing.T) {
	fixture := newExamYearFixture()
	extendedKim := content.KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: fixture.year2027.ID, Number: 2, Part: 2,
		AnswerType: content.AnswerTypeExtended, MaxPrimaryScore: 2,
	}
	extendedTask := content.Task{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: fixture.year2027.ID, KimNumberID: extendedKim.ID,
		TopicID: &fixture.topic.ID, Difficulty: content.DifficultyMedium, StatementMD: "Часть 2",
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`), Status: content.StatusPublished, IsPublic: true, Version: 1,
	}
	fixture.provider.kims = append(fixture.provider.kims, extendedKim)
	fixture.provider.tasks = append(fixture.provider.tasks, extendedTask)
	service := fixture.newService(nil)

	sample, _, err := service.buildSample(context.Background(), fixture.exam.ID, &fixture.year2027)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(sample) != 1 || sample[0].KimNumberID != fixture.kim.ID {
		t.Fatalf("выборка = %+v, ожидалось только задание короткого номера", sample)
	}
}

func TestBuildSampleRejectsYearWithoutShortNumbers(t *testing.T) {
	fixture := newExamYearFixture()
	extendedKim := content.KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: fixture.year2027.ID, Number: 1, Part: 2,
		AnswerType: content.AnswerTypeExtended, MaxPrimaryScore: 2,
	}
	extendedTask := content.Task{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: fixture.year2027.ID, KimNumberID: extendedKim.ID,
		TopicID: &fixture.topic.ID, Difficulty: content.DifficultyMedium, StatementMD: "Часть 2",
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`), Status: content.StatusPublished, IsPublic: true, Version: 1,
	}
	fixture.provider.kims = []content.KimNumber{extendedKim}
	fixture.provider.tasks = []content.Task{extendedTask}
	service := fixture.newService(nil)

	if _, _, err := service.buildSample(context.Background(), fixture.exam.ID, &fixture.year2027); !errors.Is(err, ErrNoShortNumbers) {
		t.Fatalf("ожидалась ошибка отсутствия коротких номеров, получено %v", err)
	}
}

func TestPrepareDiagnosticUnavailableWithoutShortTasks(t *testing.T) {
	fixture := newExamYearFixture()
	fixture.provider.tasks = nil
	service := fixture.newService(&trialRepo{})

	data, err := service.PrepareDiagnostic(context.Background(), fixture.userID, "")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if data.Available {
		t.Fatal("без заданий на короткие номера диагностика не должна запускаться")
	}
	if data.Reason == "" {
		t.Fatal("ученик должен видеть причину недоступности диагностики")
	}
}

func TestPrepareDiagnosticAvailableForTracksWithPart2(t *testing.T) {
	tracks := []struct {
		code       string
		part1Count int
		lastNumber int
	}{
		{code: "oge_math", part1Count: 19, lastNumber: 25},
		{code: "ege_math_profile", part1Count: 11, lastNumber: 18},
	}

	for _, track := range tracks {
		t.Run(track.code, func(t *testing.T) {
			exam := content.Exam{ID: uuid.Must(uuid.NewV7()), Code: track.code, Status: content.StatusPublished}
			year := content.ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, Status: content.StatusPublished}
			topic := content.Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Title: "Тема"}

			kims := make([]content.KimNumber, 0, track.lastNumber)
			tasks := make([]content.Task, 0, track.lastNumber)
			for number := 1; number <= track.lastNumber; number++ {
				kim := content.KimNumber{
					ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: number, Part: 1,
					AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 1,
				}
				spec := json.RawMessage(`{"kind":"number","accepted":["1"]}`)
				if number > track.part1Count {
					kim.Part = 2
					kim.AnswerType = content.AnswerTypeExtended
					kim.MaxPrimaryScore = 2
					spec = json.RawMessage(`{"kind":"extended"}`)
				}
				kims = append(kims, kim)
				tasks = append(tasks, content.Task{
					ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
					Difficulty: content.DifficultyEasy, StatementMD: "Задание", AnswerSpec: spec,
					Status: content.StatusPublished, IsPublic: true, Version: 1,
				})
			}

			provider := &fakeContentProvider{
				exam: exam, year: year, topics: []content.Topic{topic}, kims: kims, tasks: tasks,
			}
			goals := &fakeGoalProvider{goal: &profile.StudyGoal{
				ExamID: exam.ID, ExamDate: time.Date(year.Year, time.June, 1, 0, 0, 0, 0, time.UTC),
			}}
			service := NewService(&trialRepo{}, nil, fakeTx{}, clock.New(), goals, provider, nil, testLogger())

			data, err := service.PrepareDiagnostic(context.Background(), uuid.Must(uuid.NewV7()), "")
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if !data.Available {
				t.Fatalf("диагностика недоступна: %s", data.Reason)
			}
			if data.TaskCount != track.part1Count {
				t.Fatalf("заданий = %d, ожидалось %d по коротким номерам", data.TaskCount, track.part1Count)
			}
		})
	}
}

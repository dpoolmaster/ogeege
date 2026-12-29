package content

import (
	"context"
	"errors"
	"math/rand"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type fakeVariantRepo struct {
	Repository
	year       ExamYear
	numbers    []KimNumber
	candidates map[uuid.UUID][]Task
	created    []*Variant
	filter     VariantFilter
}

func (f *fakeVariantRepo) GetExamYear(_ context.Context, _ db.Querier, id uuid.UUID) (*ExamYear, error) {
	if f.year.ID != id {
		return nil, ErrNotFound
	}

	return &f.year, nil
}

func (f *fakeVariantRepo) ListKimNumbers(_ context.Context, _ db.Querier, _ KimNumberFilter) ([]KimNumber, error) {
	return f.numbers, nil
}

func (f *fakeVariantRepo) ListCandidateTasks(_ context.Context, _ db.Querier, _, kimNumberID uuid.UUID, _ *Difficulty, _ *uuid.UUID) ([]Task, error) {
	return f.candidates[kimNumberID], nil
}

func (f *fakeVariantRepo) CreateVariant(_ context.Context, _ db.Querier, variant *Variant) error {
	f.created = append(f.created, variant)

	return nil
}

func (f *fakeVariantRepo) ListVariants(_ context.Context, _ db.Querier, filter VariantFilter) ([]Variant, error) {
	f.filter = filter

	return nil, nil
}

type fakeVariantTx struct{}

func (fakeVariantTx) WithTx(_ context.Context, fn func(q db.Querier) error) error {
	return fn(nil)
}

func newVariantService(repo Repository) *Service {
	return NewService(repo, nil, fakeVariantTx{}, clock.New(), rand.New(rand.NewSource(1)), discardLogger())
}

func TestGenerateFullMockVariant(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	kim1 := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 1, Part: 1, MaxPrimaryScore: 1}
	kim2 := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 2, Part: 1, MaxPrimaryScore: 2}
	kim3 := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 3, Part: 2, MaxPrimaryScore: 4}
	repo := &fakeVariantRepo{
		year:    ExamYear{ID: yearID, Year: 2027, DurationMinutes: 180, Status: StatusPublished},
		numbers: []KimNumber{kim3, kim1, kim2},
		candidates: map[uuid.UUID][]Task{
			kim1.ID: {{ID: uuid.Must(uuid.NewV7())}},
			kim2.ID: {{ID: uuid.Must(uuid.NewV7())}},
			kim3.ID: {{ID: uuid.Must(uuid.NewV7())}},
		},
	}

	variant, err := newVariantService(repo).GenerateFullMockVariant(context.Background(), FullMockVariantInput{
		ExamYearID: yearID, Title: "  Полный пробник  ",
	})
	if err != nil {
		t.Fatalf("сгенерировать полный пробник: %v", err)
	}
	if variant.Kind != VariantMock || variant.DurationMinutes != 180 || variant.Title != "Полный пробник" {
		t.Fatalf("заголовок варианта = %+v", variant)
	}
	if len(variant.Tasks) != 3 {
		t.Fatalf("позиций = %d", len(variant.Tasks))
	}
	wantPoints := []int{1, 2, 4}
	for index, position := range variant.Tasks {
		if position.Position != index+1 {
			t.Fatalf("порядок позиций = %+v", variant.Tasks)
		}
		if position.Points != wantPoints[index] {
			t.Fatalf("баллы позиции %d = %d", position.Position, position.Points)
		}
	}
	if len(repo.created) != 1 {
		t.Fatalf("сохранено вариантов = %d", len(repo.created))
	}
}

func TestGenerateFullMockVariantMissingTask(t *testing.T) {
	yearID := uuid.Must(uuid.NewV7())
	kim1 := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 1, MaxPrimaryScore: 1}
	kim2 := KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 2, MaxPrimaryScore: 2}
	repo := &fakeVariantRepo{
		year:    ExamYear{ID: yearID, DurationMinutes: 180},
		numbers: []KimNumber{kim1, kim2},
		candidates: map[uuid.UUID][]Task{
			kim1.ID: {{ID: uuid.Must(uuid.NewV7())}},
		},
	}

	_, err := newVariantService(repo).GenerateFullMockVariant(context.Background(), FullMockVariantInput{
		ExamYearID: yearID, Title: "Неполный",
	})
	if !errors.Is(err, ErrInsufficient) {
		t.Fatalf("ожидалась ошибка нехватки заданий, получено %v", err)
	}
	if len(repo.created) != 0 {
		t.Fatalf("частичный вариант сохранён: %d", len(repo.created))
	}
}

func TestListVariantsPassesKindFilter(t *testing.T) {
	repo := &fakeVariantRepo{}
	kind := VariantMock

	if _, err := newVariantService(repo).ListVariants(context.Background(), VariantFilter{Kind: &kind}); err != nil {
		t.Fatalf("список вариантов: %v", err)
	}
	if repo.filter.Kind == nil || *repo.filter.Kind != VariantMock {
		t.Fatalf("фильтр по назначению не передан: %+v", repo.filter)
	}
}

func TestVariantKindFilterIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("начать транзакцию: %v", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	service := NewService(NewPgRepository(), tx, txOnly{tx: tx}, clock.New(), rand.New(rand.NewSource(1)), discardLogger())
	exam := createExam(t, ctx, service, "it_kind_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	kim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	topic := createNestedTopic(t, ctx, service, exam.ID, "kind", "Назначение")
	if _, err := service.SetKimTopics(ctx, kim.ID, []KimTopicInput{{TopicID: topic.ID, Weight: 1}}); err != nil {
		t.Fatalf("связать тему: %v", err)
	}
	task := createTask(t, ctx, service, year.ID, kim.ID, topic.ID, "Задание назначения")
	if _, err := service.PublishTask(ctx, task.ID, nil); err != nil {
		t.Fatalf("опубликовать задание: %v", err)
	}

	for _, kind := range []VariantKind{VariantDiagnostic, VariantPractice, VariantMock} {
		if _, err := service.CreateVariant(ctx, VariantInput{
			ExamYearID: year.ID, Title: string(kind), Kind: kind, DurationMinutes: 30,
			Tasks: []VariantTaskInput{{TaskID: task.ID, Points: 1}},
		}); err != nil {
			t.Fatalf("создать вариант %s: %v", kind, err)
		}
	}

	mock := VariantMock
	variants, err := service.ListVariants(ctx, VariantFilter{ExamYearID: &year.ID, Kind: &mock})
	if err != nil {
		t.Fatalf("список вариантов: %v", err)
	}
	if len(variants) != 1 || variants[0].Kind != VariantMock {
		t.Fatalf("выборка по назначению = %+v", variants)
	}
}

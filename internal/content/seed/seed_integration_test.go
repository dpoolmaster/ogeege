package seed

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/rand"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"oge-ege/internal/content"
	"oge-ege/internal/publicsite"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type txOnly struct {
	tx pgx.Tx
}

func (m txOnly) WithTx(_ context.Context, fn func(q db.Querier) error) error {
	return fn(m.tx)
}

func TestEnsureVariantIntegration(t *testing.T) {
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

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := content.NewService(content.NewPgRepository(), tx, txOnly{tx: tx}, clock.New(), rand.New(rand.NewSource(1)), logger)

	exam, err := service.CreateExam(ctx, content.ExamInput{
		Code: "seed_it_" + uuid.Must(uuid.NewV7()).String(), Title: "Seed", Subject: "math",
	})
	if err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	if _, err := service.PublishExam(ctx, exam.ID); err != nil {
		t.Fatalf("опубликовать трек: %v", err)
	}
	year, err := service.CreateExamYear(ctx, content.ExamYearInput{ExamID: exam.ID, Year: 2027, DurationMinutes: 180})
	if err != nil {
		t.Fatalf("создать учебный год: %v", err)
	}
	if _, err := service.PublishExamYear(ctx, year.ID); err != nil {
		t.Fatalf("опубликовать учебный год: %v", err)
	}
	section, err := service.CreateTopic(ctx, content.TopicInput{ExamID: exam.ID, Code: "t-section", Title: "Раздел", OrderIndex: 1})
	if err != nil {
		t.Fatalf("создать раздел: %v", err)
	}
	topic, err := service.CreateTopic(ctx, content.TopicInput{ExamID: exam.ID, ParentID: &section.ID, Code: "t", Title: "Тема", OrderIndex: 1})
	if err != nil {
		t.Fatalf("создать тему: %v", err)
	}

	kims := make([]content.KimNumber, 0, 3)
	var firstTaskID uuid.UUID
	for number := 1; number <= 3; number++ {
		kim, err := service.CreateKimNumber(ctx, content.KimNumberInput{
			ExamYearID: year.ID, Number: number, Part: 1,
			AnswerType: content.AnswerTypeShort, MaxPrimaryScore: number,
		})
		if err != nil {
			t.Fatalf("создать номер КИМ: %v", err)
		}
		if _, err := service.SetKimTopics(ctx, kim.ID, []content.KimTopicInput{{TopicID: topic.ID, Weight: 1}}); err != nil {
			t.Fatalf("связать тему: %v", err)
		}
		task, err := service.CreateTask(ctx, content.TaskInput{
			ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
			Difficulty:  content.DifficultyEasy,
			StatementMD: "Задание " + uuid.Must(uuid.NewV7()).String(),
			AnswerSpec:  json.RawMessage(`{"kind":"number","accepted":["1"]}`), Source: "seed",
		})
		if err != nil {
			t.Fatalf("создать задание: %v", err)
		}
		if _, err := service.PublishTask(ctx, task.ID, nil); err != nil {
			t.Fatalf("опубликовать задание: %v", err)
		}
		if firstTaskID == uuid.Nil {
			firstTaskID = task.ID
		}
		kims = append(kims, *kim)
	}

	incomplete, err := service.CreateVariant(ctx, content.VariantInput{
		ExamYearID: year.ID, Title: "Неполный", Kind: content.VariantMock, DurationMinutes: 60,
		Tasks: []content.VariantTaskInput{{TaskID: firstTaskID, Points: 1}},
	})
	if err != nil {
		t.Fatalf("создать неполный вариант: %v", err)
	}
	if _, err := service.PublishVariant(ctx, incomplete.ID); err != nil {
		t.Fatalf("опубликовать неполный вариант: %v", err)
	}

	if err := ensureVariant(ctx, service, year, kims); err != nil {
		t.Fatalf("создать полный пробник: %v", err)
	}
	if err := ensureVariant(ctx, service, year, kims); err != nil {
		t.Fatalf("повторный запуск seed: %v", err)
	}

	published := content.StatusPublished
	kind := content.VariantMock
	variants, err := service.ListVariants(ctx, content.VariantFilter{ExamYearID: &year.ID, Status: &published, Kind: &kind})
	if err != nil {
		t.Fatalf("список вариантов: %v", err)
	}

	full := 0
	incompleteFound := false
	for _, variant := range variants {
		if variant.ID == incomplete.ID {
			incompleteFound = true
		}
		detailed, err := service.GetVariant(ctx, variant.ID)
		if err != nil {
			t.Fatalf("получить вариант: %v", err)
		}
		if len(detailed.Tasks) == len(kims) && detailed.DurationMinutes == year.DurationMinutes {
			full++
		}
	}
	if !incompleteFound {
		t.Fatal("старый неполный вариант удалён")
	}
	if full != 1 {
		t.Fatalf("полных опубликованных пробников = %d", full)
	}
}

func TestSeedTrackSkipContentIntegration(t *testing.T) {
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

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := content.NewService(content.NewPgRepository(), tx, txOnly{tx: tx}, clock.New(), rand.New(rand.NewSource(1)), logger)

	spec := trackSpec{
		code: "seed_skip_" + uuid.Must(uuid.NewV7()).String(), title: "Seed skip",
		durationMinutes: 120, part1Count: 1, lastNumber: 2, scoreMode: scoreModeGrade,
		sourceBank: content.ImportBankOGE, projectGUID: "seed-test",
	}
	if err := seedTrack(ctx, service, logger, spec, 2031, Options{SkipContent: true}); err != nil {
		t.Fatalf("seedTrack без контента: %v", err)
	}

	exam, err := service.GetExamByCode(ctx, spec.code)
	if err != nil {
		t.Fatalf("получить трек: %v", err)
	}
	if exam.Status != content.StatusPublished {
		t.Fatalf("статус трека = %q", exam.Status)
	}

	year, err := service.GetExamYearByYear(ctx, exam.ID, 2031)
	if err != nil {
		t.Fatalf("получить учебный год: %v", err)
	}

	kims, err := service.ListKimNumbers(ctx, content.KimNumberFilter{ExamYearID: &year.ID, Limit: 100})
	if err != nil {
		t.Fatalf("список номеров КИМ: %v", err)
	}
	if len(kims) != spec.lastNumber {
		t.Fatalf("номеров КИМ = %d, ожидалось %d", len(kims), spec.lastNumber)
	}

	if _, err := service.GetTopicByCode(ctx, exam.ID, "algebra"); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("тема создана при SkipContent: %v", err)
	}

	tasks, err := service.ListTasks(ctx, content.TaskFilter{ExamYearID: &year.ID, Limit: 100})
	if err != nil {
		t.Fatalf("список заданий: %v", err)
	}
	if len(tasks) != 0 {
		t.Fatalf("заданий создано при SkipContent = %d", len(tasks))
	}

	scales, err := service.ListScoreScales(ctx, year.ID)
	if err != nil {
		t.Fatalf("список шкал: %v", err)
	}
	if len(scales) == 0 {
		t.Fatal("шкала перевода не создана")
	}

	variants, err := service.ListVariants(ctx, content.VariantFilter{ExamYearID: &year.ID, Limit: 100})
	if err != nil {
		t.Fatalf("список вариантов: %v", err)
	}
	if len(variants) != 0 {
		t.Fatalf("демонстрационный пробник создан при SkipContent = %d", len(variants))
	}
}

func TestSeedTheoryDraftNotPublicIntegration(t *testing.T) {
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

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	clk := clock.New()
	service := content.NewService(content.NewPgRepository(), tx, txOnly{tx: tx}, clk, rand.New(rand.NewSource(1)), logger)

	code := "seed_theory_" + uuid.Must(uuid.NewV7()).String()
	spec := trackSpec{
		code: code, title: "Seed theory", durationMinutes: 120, part1Count: 1, lastNumber: 1,
		scoreMode: scoreModeGrade, sourceBank: content.ImportBankOGE, projectGUID: "seed-test",
	}
	if err := seedTrack(ctx, service, logger, spec, 2033, Options{}); err != nil {
		t.Fatalf("seedTrack: %v", err)
	}

	exam, err := service.GetExamByCode(ctx, code)
	if err != nil {
		t.Fatalf("получить трек: %v", err)
	}
	topic, err := service.GetTopicByCode(ctx, exam.ID, "numbers")
	if err != nil {
		t.Fatalf("получить демонстрационную тему: %v", err)
	}
	versions, err := service.ListTheoryVersions(ctx, topic.ID)
	if err != nil || len(versions) != 1 {
		t.Fatalf("версии заглушки теории: %v, %d", err, len(versions))
	}
	if versions[0].Status != content.StatusDraft {
		t.Fatalf("статус заглушки = %q, ожидался draft", versions[0].Status)
	}

	year, err := service.GetExamYearByYear(ctx, exam.ID, 2033)
	if err != nil {
		t.Fatalf("получить учебный год: %v", err)
	}
	groups, err := service.ListPublishedTheory(ctx, exam.ID, year.ID)
	if err != nil {
		t.Fatalf("каталог опубликованной теории: %v", err)
	}
	if len(groups) != 0 {
		t.Fatalf("черновая заглушка попала в публичный каталог: %+v", groups)
	}

	publicService := publicsite.NewService(publicsite.NewPgRepository(), tx, txOnly{tx: tx}, clk, service, nil, nil, logger)
	catalog, err := publicService.TheoryCatalog(ctx, code)
	if err != nil {
		t.Fatalf("публичный каталог: %v", err)
	}
	if !catalog.Empty {
		t.Fatalf("публичный каталог не пуст после сидирования: %+v", catalog.Groups)
	}
	if _, err := publicService.TheoryReader(ctx, code, topic.Code); !errors.Is(err, publicsite.ErrNotFound) {
		t.Fatalf("черновая заглушка доступна в читалке: %v", err)
	}
	entries, err := publicService.Sitemap(ctx)
	if err != nil {
		t.Fatalf("sitemap: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Loc, "/theory/"+code) {
			t.Fatalf("черновая заглушка попала в sitemap: %s", entry.Loc)
		}
	}
}

func TestSeedTrackNodeTypesIntegration(t *testing.T) {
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

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := content.NewService(content.NewPgRepository(), tx, txOnly{tx: tx}, clock.New(), rand.New(rand.NewSource(1)), logger)

	code := "seed_nodes_" + uuid.Must(uuid.NewV7()).String()
	spec := trackSpec{
		code: code, title: "Seed nodes", durationMinutes: 120, part1Count: 1, lastNumber: 2,
		scoreMode: scoreModeGrade, sourceBank: content.ImportBankOGE, projectGUID: "seed-test",
	}
	if err := seedTrack(ctx, service, logger, spec, 2032, Options{}); err != nil {
		t.Fatalf("seedTrack: %v", err)
	}

	exam, err := service.GetExamByCode(ctx, code)
	if err != nil {
		t.Fatalf("получить трек: %v", err)
	}
	algebra, err := service.GetTopicByCode(ctx, exam.ID, "algebra")
	if err != nil {
		t.Fatalf("получить раздел: %v", err)
	}
	numbers, err := service.GetTopicByCode(ctx, exam.ID, "numbers")
	if err != nil {
		t.Fatalf("получить тему: %v", err)
	}
	if algebra.NodeType != content.NodeSection {
		t.Fatalf("тип algebra = %q, ожидался section", algebra.NodeType)
	}
	if numbers.NodeType != content.NodeTopic {
		t.Fatalf("тип numbers = %q, ожидался topic", numbers.NodeType)
	}
	if numbers.ParentID == nil || *numbers.ParentID != algebra.ID {
		t.Fatalf("родитель numbers = %v", numbers.ParentID)
	}
}

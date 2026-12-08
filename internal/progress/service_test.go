package progress

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/content"
	"oge-ege/internal/learning"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func progressTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type statsRepo struct {
	Repository
	existing   []DailyStat
	replaced   []DailyStat
	replaceErr error
	forecast   *ScoreForecast
}

func (r *statsRepo) ListDailyStats(context.Context, db.Querier, uuid.UUID, uuid.UUID) ([]DailyStat, error) {
	return r.existing, nil
}

func (r *statsRepo) ReplaceDailyStats(_ context.Context, _ db.Querier, _ uuid.UUID, _ uuid.UUID, stats []DailyStat) error {
	if r.replaceErr != nil {
		return r.replaceErr
	}
	r.replaced = stats

	return nil
}

func (r *statsRepo) UpsertForecast(_ context.Context, _ db.Querier, forecast *ScoreForecast) error {
	r.forecast = forecast

	return nil
}

type statsTx struct {
	err error
}

func (t statsTx) WithTx(_ context.Context, fn func(q db.Querier) error) error {
	if t.err != nil {
		return t.err
	}

	return fn(nil)
}

type fixedAI struct {
	text string
}

func (f fixedAI) ForecastComment(context.Context, ai.ForecastCommentInput) (string, error) {
	return f.text, nil
}

func snapshotFixture() learning.ProgressSnapshot {
	sessionID := uuid.New()
	finished := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	correct := true

	return learning.ProgressSnapshot{
		Sessions: []learning.SessionSnapshot{{
			SessionID: sessionID, Status: learning.SessionCompleted,
			StartedAt: finished.Add(-20 * time.Minute), FinishedAt: &finished,
		}},
		Items: []learning.ItemSnapshot{{
			SessionID: sessionID, IsCorrect: &correct, AwardedPoints: 1,
		}},
	}
}

func TestRefreshDailyStatsIdempotent(t *testing.T) {
	repo := &statsRepo{}
	service := &Service{repo: repo, tx: statsTx{}, clock: clock.New(), logger: progressTestLogger()}
	now := time.Date(2026, 1, 10, 15, 0, 0, 0, time.UTC)
	userID := uuid.New()
	yearID := uuid.New()

	first, err := service.refreshDailyStats(context.Background(), userID, yearID, snapshotFixture(), time.UTC, now)
	if err != nil {
		t.Fatalf("первый пересчёт: %v", err)
	}
	second, err := service.refreshDailyStats(context.Background(), userID, yearID, snapshotFixture(), time.UTC, now)
	if err != nil {
		t.Fatalf("второй пересчёт: %v", err)
	}

	if len(first) != 1 || first[0].Tasks != 1 {
		t.Fatalf("статистика = %+v", first)
	}
	if first[0].Tasks != second[0].Tasks || first[0].Sessions != second[0].Sessions {
		t.Fatalf("повторный пересчёт изменил счётчики: %+v / %+v", first, second)
	}
	if len(repo.replaced) != 1 {
		t.Fatalf("перезаписано строк = %d, ожидалась одна", len(repo.replaced))
	}
}

func TestRefreshDailyStatsWriteFailureKeepsPrevious(t *testing.T) {
	existing := []DailyStat{{Date: time.Date(2026, 1, 9, 0, 0, 0, 0, time.UTC), Tasks: 4, Correct: 2, Sessions: 1}}
	repo := &statsRepo{existing: existing, replaceErr: errors.New("write failed")}
	service := &Service{repo: repo, tx: statsTx{err: errors.New("tx failed")}, clock: clock.New(), logger: progressTestLogger()}

	stats, err := service.refreshDailyStats(context.Background(), uuid.New(), uuid.New(), snapshotFixture(), time.UTC, time.Now().UTC())
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(stats) != 1 || stats[0].Tasks != 4 {
		t.Fatalf("должна вернуться прежняя статистика: %+v", stats)
	}
}

func TestBuildForecastCommentDoesNotChangeNumbers(t *testing.T) {
	yearID := uuid.New()
	examID := uuid.New()
	kimID := uuid.New()
	userID := uuid.New()
	repo := &statsRepo{}
	service := &Service{
		repo: repo, tx: statsTx{}, clock: clock.New(),
		ai:     fixedAI{text: "Произвольный текст, который не влияет на числа."},
		logger: progressTestLogger(),
	}
	kims := []content.KimNumber{{ID: kimID, Number: 1, MaxPrimaryScore: 2}}
	scales := []content.ScoreScale{{PrimaryScore: 0, TestScore: 0}, {PrimaryScore: 2, TestScore: 10}}
	snapshot := learning.ProgressSnapshot{
		KimMastery: []learning.KimMasterySnapshot{{KimNumberID: kimID, Mastery: 0.5, Attempts: 3}},
	}
	year := &content.ExamYear{ID: yearID, ExamID: examID}
	exam := &content.Exam{ID: examID, Subject: "math"}

	view, err := service.buildForecast(context.Background(), userID, year, exam, snapshot, kims, scales)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	mathResult := computeForecastMath(kims, snapshot.KimMastery)
	if view.ExpectedPrimary != mathResult.ExpectedPrimary || view.IntervalLow != mathResult.IntervalLow {
		t.Fatalf("комментарий изменил числа: %+v", view)
	}
	if view.Comment != "Произвольный текст, который не влияет на числа." {
		t.Fatalf("комментарий = %q", view.Comment)
	}
	if repo.forecast == nil || repo.forecast.ExpectedPrimary != mathResult.ExpectedPrimary {
		t.Fatalf("сохранённый прогноз неверен: %+v", repo.forecast)
	}
}

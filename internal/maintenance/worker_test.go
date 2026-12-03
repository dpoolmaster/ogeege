package maintenance

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeWorkerService struct {
	mu           sync.Mutex
	ensureCalls  int
	dueCalls     int
	claimCalls   int
	pending      []*BackupRun
	runDump      func(ctx context.Context, runID uuid.UUID, kind BackupKind) (DumpResult, error)
	completed    []uuid.UUID
	failed       []uuid.UUID
	interrupted  int
	completeErr  error
	failErr      error
	interruptErr error
}

func (s *fakeWorkerService) EnsureCatchUp(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureCalls++
	return nil
}

func (s *fakeWorkerService) RunDue(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dueCalls++
	return nil
}

func (s *fakeWorkerService) ClaimPending(context.Context) (*BackupRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claimCalls++
	if len(s.pending) == 0 {
		return nil, nil
	}
	run := s.pending[0]
	s.pending = s.pending[1:]
	return run, nil
}

func (s *fakeWorkerService) RunDump(ctx context.Context, runID uuid.UUID, kind BackupKind) (DumpResult, error) {
	s.mu.Lock()
	runDump := s.runDump
	s.mu.Unlock()
	return runDump(ctx, runID, kind)
}

func (s *fakeWorkerService) CompleteRun(_ context.Context, runID uuid.UUID, _ BackupKind, _ DumpResult) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.completed = append(s.completed, runID)
	return s.completeErr
}

func (s *fakeWorkerService) FailRun(_ context.Context, runID uuid.UUID, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed = append(s.failed, runID)
	return s.failErr
}

func (s *fakeWorkerService) MarkInterrupted(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.interrupted++
	return s.interruptErr
}

func (s *fakeWorkerService) snapshot() (int, int, int, int, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ensureCalls, s.dueCalls, len(s.completed), len(s.failed), s.interrupted, s.claimCalls
}

func TestWorkerProcessesPendingRun(t *testing.T) {
	run := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusPending}
	service := &fakeWorkerService{
		pending: []*BackupRun{run},
		runDump: func(context.Context, uuid.UUID, BackupKind) (DumpResult, error) {
			return DumpResult{FileName: "backup.dump", SizeBytes: 10}, nil
		},
	}
	worker := NewWorker(service, 5*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		worker.Run(ctx)
		close(done)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		ensureCalls, dueCalls, completed, failed, _, _ := service.snapshot()
		if ensureCalls == 1 && dueCalls >= 1 && completed == 1 && failed == 0 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			<-done
			t.Fatalf("воркер не обработал запуск: ensure=%d due=%d completed=%d failed=%d", ensureCalls, dueCalls, completed, failed)
		}
		time.Sleep(5 * time.Millisecond)
	}

	cancel()
	<-done

	ensureCalls, _, _, _, interrupted, _ := service.snapshot()
	if ensureCalls != 1 {
		t.Fatalf("EnsureCatchUp вызван %d раз", ensureCalls)
	}
	if interrupted != 1 {
		t.Fatalf("MarkInterrupted вызван %d раз", interrupted)
	}
}

func TestWorkerMarksInterruptedOnCancellation(t *testing.T) {
	run := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusPending}
	started := make(chan struct{})
	service := &fakeWorkerService{
		pending: []*BackupRun{run},
		runDump: func(ctx context.Context, _ uuid.UUID, _ BackupKind) (DumpResult, error) {
			close(started)
			<-ctx.Done()
			return DumpResult{}, ctx.Err()
		},
	}
	worker := NewWorker(service, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		worker.Run(ctx)
		close(done)
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		cancel()
		<-done
		t.Fatal("дамп не начался")
	}
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("воркер не остановился")
	}

	_, _, _, failed, interrupted, _ := service.snapshot()
	if interrupted != 1 {
		t.Fatalf("MarkInterrupted вызван %d раз", interrupted)
	}
	if failed != 0 {
		t.Fatal("прерывание помечено ошибкой")
	}
}

func TestWorkerMarksFailedRun(t *testing.T) {
	run := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusPending}
	service := &fakeWorkerService{
		pending: []*BackupRun{run},
		runDump: func(context.Context, uuid.UUID, BackupKind) (DumpResult, error) {
			return DumpResult{}, errors.New("pg_dump упал")
		},
	}
	worker := NewWorker(service, 5*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		worker.Run(ctx)
		close(done)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		_, _, _, failed, _, _ := service.snapshot()
		if failed == 1 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			<-done
			t.Fatal("ошибка запуска не обработана")
		}
		time.Sleep(5 * time.Millisecond)
	}

	cancel()
	<-done
}

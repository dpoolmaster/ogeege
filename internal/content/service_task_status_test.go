package content

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type taskStatusRepo struct {
	Repository
	task     *Task
	status   Status
	public   bool
	updated  bool
	blockers []RelatedObject
}

func (r *taskStatusRepo) GetTask(_ context.Context, _ db.Querier, id uuid.UUID) (*Task, error) {
	if r.task == nil || r.task.ID != id {
		return nil, ErrNotFound
	}
	return r.task, nil
}

func (r *taskStatusRepo) SetTaskStatus(_ context.Context, _ db.Querier, _ uuid.UUID, status Status, isPublic bool, _ time.Time) error {
	r.status = status
	r.public = isPublic
	r.updated = true
	return nil
}

func (r *taskStatusRepo) ListDeleteBlockers(_ context.Context, _ db.Querier, _ DeleteTarget, _ uuid.UUID) ([]RelatedObject, error) {
	return r.blockers, nil
}

func (r *taskStatusRepo) DeleteTaskAIFillMarks(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func TestDraftTask(t *testing.T) {
	tests := []struct {
		name       string
		status     Status
		wantStatus Status
		wantPublic bool
		wantUpdate bool
	}{
		{name: "опубликованное задание", status: StatusPublished, wantStatus: StatusDraft, wantPublic: false, wantUpdate: true},
		{name: "архивное задание", status: StatusArchived, wantStatus: StatusDraft, wantPublic: false, wantUpdate: true},
		{name: "уже черновик", status: StatusDraft, wantStatus: StatusDraft, wantPublic: false, wantUpdate: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id := uuid.Must(uuid.NewV7())
			repo := &taskStatusRepo{task: &Task{ID: id, Status: tt.status, IsPublic: tt.status == StatusPublished}}
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

			task, err := service.DraftTask(context.Background(), id, nil)
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if task.Status != tt.wantStatus {
				t.Fatalf("статус задания = %q, ожидалось %q", task.Status, tt.wantStatus)
			}
			if task.IsPublic != tt.wantPublic {
				t.Fatalf("is_public = %v, ожидалось %v", task.IsPublic, tt.wantPublic)
			}
			if repo.updated != tt.wantUpdate {
				t.Fatalf("запись статуса = %v, ожидалось %v", repo.updated, tt.wantUpdate)
			}
		})
	}
}

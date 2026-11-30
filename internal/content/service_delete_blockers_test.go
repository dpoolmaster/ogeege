package content

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type deleteBlockersRepo struct {
	Repository
	exam     *Exam
	year     *ExamYear
	task     *Task
	blockers []RelatedObject
	target   DeleteTarget
	deleted  bool
}

func (r *deleteBlockersRepo) GetTask(_ context.Context, _ db.Querier, id uuid.UUID) (*Task, error) {
	if r.task == nil || r.task.ID != id {
		return nil, ErrNotFound
	}
	return r.task, nil
}

func (r *deleteBlockersRepo) DeleteTask(_ context.Context, _ db.Querier, _ uuid.UUID) error {
	r.deleted = true
	return nil
}

func (r *deleteBlockersRepo) GetExam(_ context.Context, _ db.Querier, id uuid.UUID) (*Exam, error) {
	if r.exam == nil || r.exam.ID != id {
		return nil, ErrNotFound
	}
	return r.exam, nil
}

func (r *deleteBlockersRepo) GetExamYear(_ context.Context, _ db.Querier, id uuid.UUID) (*ExamYear, error) {
	if r.year == nil || r.year.ID != id {
		return nil, ErrNotFound
	}
	return r.year, nil
}

func (r *deleteBlockersRepo) ListDeleteBlockers(_ context.Context, _ db.Querier, target DeleteTarget, _ uuid.UUID) ([]RelatedObject, error) {
	r.target = target
	return r.blockers, nil
}

func (r *deleteBlockersRepo) DeleteExam(_ context.Context, _ db.Querier, _ uuid.UUID) error {
	r.deleted = true
	return nil
}

func (r *deleteBlockersRepo) DeleteExamYear(_ context.Context, _ db.Querier, _ uuid.UUID) error {
	r.deleted = true
	return nil
}

func (r *deleteBlockersRepo) DeleteKimNumber(_ context.Context, _ db.Querier, _ uuid.UUID) error {
	r.deleted = true
	return nil
}

func TestDeleteBlockers(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())
	related := []RelatedObject{{Kind: RelatedTasks, Filter: "exam_year_id", ID: yearID, Count: 2}}

	tests := []struct {
		name       string
		repo       deleteBlockersRepo
		delete     func(*Service) error
		wantTarget DeleteTarget
		wantDelete bool
		wantErr    error
	}{
		{
			name:       "трек с заданиями",
			repo:       deleteBlockersRepo{exam: &Exam{ID: examID, Status: StatusDraft}, blockers: related},
			delete:     func(s *Service) error { return s.DeleteExam(context.Background(), examID) },
			wantTarget: DeleteTargetExam,
		},
		{
			name:       "трек без связей",
			repo:       deleteBlockersRepo{exam: &Exam{ID: examID, Status: StatusDraft}},
			delete:     func(s *Service) error { return s.DeleteExam(context.Background(), examID) },
			wantTarget: DeleteTargetExam,
			wantDelete: true,
		},
		{
			name:    "опубликованный трек",
			repo:    deleteBlockersRepo{exam: &Exam{ID: examID, Status: StatusPublished}},
			delete:  func(s *Service) error { return s.DeleteExam(context.Background(), examID) },
			wantErr: ErrConflict,
		},
		{
			name:       "учебный год с заданиями",
			repo:       deleteBlockersRepo{year: &ExamYear{ID: yearID, Status: StatusDraft}, blockers: related},
			delete:     func(s *Service) error { return s.DeleteExamYear(context.Background(), yearID) },
			wantTarget: DeleteTargetExamYear,
		},
		{
			name:       "учебный год без связей",
			repo:       deleteBlockersRepo{year: &ExamYear{ID: yearID, Status: StatusDraft}},
			delete:     func(s *Service) error { return s.DeleteExamYear(context.Background(), yearID) },
			wantTarget: DeleteTargetExamYear,
			wantDelete: true,
		},
		{
			name:    "опубликованный учебный год",
			repo:    deleteBlockersRepo{year: &ExamYear{ID: yearID, Status: StatusPublished}},
			delete:  func(s *Service) error { return s.DeleteExamYear(context.Background(), yearID) },
			wantErr: ErrConflict,
		},
		{
			name:       "номер КИМ с заданиями",
			repo:       deleteBlockersRepo{blockers: []RelatedObject{{Kind: RelatedTasks, Filter: "kim_number_id", ID: kimID, Count: 1}}},
			delete:     func(s *Service) error { return s.DeleteKimNumber(context.Background(), kimID) },
			wantTarget: DeleteTargetKimNumber,
		},
		{
			name:       "номер КИМ без связей",
			repo:       deleteBlockersRepo{},
			delete:     func(s *Service) error { return s.DeleteKimNumber(context.Background(), kimID) },
			wantTarget: DeleteTargetKimNumber,
			wantDelete: true,
		},
		{
			name:       "черновик задания без вариантов",
			repo:       deleteBlockersRepo{task: &Task{ID: taskID, Status: StatusDraft}},
			delete:     func(s *Service) error { return s.DeleteTask(context.Background(), taskID) },
			wantTarget: DeleteTargetTask,
			wantDelete: true,
		},
		{
			name: "черновик задания в варианте",
			repo: deleteBlockersRepo{
				task:     &Task{ID: taskID, Status: StatusDraft},
				blockers: []RelatedObject{{Kind: RelatedVariants, Filter: "task_id", ID: taskID, Count: 1}},
			},
			delete:     func(s *Service) error { return s.DeleteTask(context.Background(), taskID) },
			wantTarget: DeleteTargetTask,
		},
		{
			name:    "опубликованное задание",
			repo:    deleteBlockersRepo{task: &Task{ID: taskID, Status: StatusPublished}},
			delete:  func(s *Service) error { return s.DeleteTask(context.Background(), taskID) },
			wantErr: ErrConflict,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := tt.repo
			service := NewService(&repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
			err := tt.delete(service)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ошибка = %v, ожидалось %v", err, tt.wantErr)
				}
			} else if len(repo.blockers) > 0 {
				var conflict *DeleteConflictError
				if !errors.As(err, &conflict) {
					t.Fatalf("ошибка = %v, ожидался конфликт со связанными данными", err)
				}
				if len(conflict.Related) != len(repo.blockers) {
					t.Fatalf("связанные данные = %+v", conflict.Related)
				}
			} else if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}

			if tt.wantTarget != "" && repo.target != tt.wantTarget {
				t.Fatalf("тип объекта = %q, ожидалось %q", repo.target, tt.wantTarget)
			}
			if repo.deleted != tt.wantDelete {
				t.Fatalf("удаление = %v, ожидалось %v", repo.deleted, tt.wantDelete)
			}
		})
	}
}

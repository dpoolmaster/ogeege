package content

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type fakeBillingUsage struct {
	usage BillingUsage
	err   error
}

func (f *fakeBillingUsage) ExamBillingUsage(context.Context, uuid.UUID) (BillingUsage, error) {
	return f.usage, f.err
}

type billingExamRepo struct {
	Repository
	exam         *Exam
	statusChange *Status
}

func (r *billingExamRepo) GetExam(_ context.Context, _ db.Querier, id uuid.UUID) (*Exam, error) {
	if r.exam == nil || r.exam.ID != id {
		return nil, ErrNotFound
	}

	return r.exam, nil
}

func (r *billingExamRepo) SetExamStatus(_ context.Context, _ db.Querier, _ uuid.UUID, status Status, _ time.Time) error {
	r.statusChange = &status

	return nil
}

func TestDeleteExamWithBillingPlans(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())

	t.Run("тарифы блокируют удаление", func(t *testing.T) {
		repo := &deleteBlockersRepo{exam: &Exam{ID: examID, Status: StatusDraft}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{}, nil)
		service.SetBillingUsageChecker(&fakeBillingUsage{usage: BillingUsage{Plans: 2}})

		err := service.DeleteExam(context.Background(), examID)
		assertConflictKinds(t, err, map[string]int{RelatedBillingPlans: 2})
		if repo.deleted {
			t.Fatal("трек удалён, хотя есть тарифы")
		}
	})

	t.Run("без тарифов удаление разрешено", func(t *testing.T) {
		repo := &deleteBlockersRepo{exam: &Exam{ID: examID, Status: StatusDraft}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{}, nil)
		service.SetBillingUsageChecker(&fakeBillingUsage{})

		if err := service.DeleteExam(context.Background(), examID); err != nil {
			t.Fatalf("удаление: %v", err)
		}
		if !repo.deleted {
			t.Fatal("трек не удалён")
		}
	})
}

func TestUnpublishExamWithActiveSubscriptions(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())

	t.Run("действующие подписки блокируют снятие", func(t *testing.T) {
		repo := &billingExamRepo{exam: &Exam{ID: examID, Status: StatusPublished}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetBillingUsageChecker(&fakeBillingUsage{usage: BillingUsage{ActiveSubscriptions: 1}})

		_, err := service.UnpublishExam(context.Background(), examID)
		assertConflictKinds(t, err, map[string]int{RelatedSubscriptions: 1})
		if repo.statusChange != nil {
			t.Fatal("статус трека не должен меняться при конфликте")
		}
	})

	t.Run("без подписок снятие разрешено", func(t *testing.T) {
		repo := &billingExamRepo{exam: &Exam{ID: examID, Status: StatusPublished}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetBillingUsageChecker(&fakeBillingUsage{})

		if _, err := service.UnpublishExam(context.Background(), examID); err != nil {
			t.Fatalf("снятие: %v", err)
		}
		if repo.statusChange == nil || *repo.statusChange != StatusDraft {
			t.Fatal("трек должен перейти в черновик")
		}
	})
}

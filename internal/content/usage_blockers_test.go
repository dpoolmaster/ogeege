package content

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type fakeUsage struct {
	task    Usage
	variant Usage
	topic   Usage
	kim     Usage
	year    Usage
	exam    Usage
	err     error
}

func (f *fakeUsage) TaskUsage(context.Context, uuid.UUID) (Usage, error)      { return f.task, f.err }
func (f *fakeUsage) VariantUsage(context.Context, uuid.UUID) (Usage, error)   { return f.variant, f.err }
func (f *fakeUsage) TopicUsage(context.Context, uuid.UUID) (Usage, error)     { return f.topic, f.err }
func (f *fakeUsage) KimNumberUsage(context.Context, uuid.UUID) (Usage, error) { return f.kim, f.err }
func (f *fakeUsage) ExamYearUsage(context.Context, uuid.UUID) (Usage, error)  { return f.year, f.err }
func (f *fakeUsage) ExamUsage(context.Context, uuid.UUID) (Usage, error)      { return f.exam, f.err }

type fakeGoalUsage struct {
	usage Usage
}

func (f *fakeGoalUsage) ExamUsage(context.Context, uuid.UUID) (Usage, error) { return f.usage, nil }

type fakeForecastUsage struct {
	count int
	err   error
}

func (f *fakeForecastUsage) ExamForecastUsage(context.Context, uuid.UUID) (int, error) {
	return f.count, f.err
}

func assertConflictKinds(t *testing.T, err error, want map[string]int) {
	t.Helper()
	var conflict *DeleteConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("ожидался конфликт, получено %v", err)
	}
	got := make(map[string]int, len(conflict.Related))
	for _, item := range conflict.Related {
		got[item.Kind] = item.Count
	}
	for kind, count := range want {
		if got[kind] != count {
			t.Fatalf("вид %q = %d, ожидалось %d (все: %+v)", kind, got[kind], count, conflict.Related)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("связанные данные = %+v, ожидались виды %v", conflict.Related, want)
	}
}

func TestDeleteBlockersMergeUsage(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())
	variantID := uuid.Must(uuid.NewV7())

	t.Run("трек: собственные и внешние связи", func(t *testing.T) {
		repo := &deleteBlockersRepo{
			exam:     &Exam{ID: examID, Status: StatusDraft},
			blockers: []RelatedObject{{Kind: RelatedTasks, Filter: "exam_year_id", ID: yearID, Count: 2}},
		}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{exam: Usage{Sessions: 3, Plans: 1}}, &fakeGoalUsage{usage: Usage{StudyGoals: 4}})

		err := service.DeleteExam(context.Background(), examID)
		assertConflictKinds(t, err, map[string]int{
			RelatedTasks: 2, RelatedSessions: 3, RelatedPlans: 1, RelatedStudyGoals: 4,
		})
	})

	t.Run("учебный год: использование в сессиях", func(t *testing.T) {
		repo := &deleteBlockersRepo{year: &ExamYear{ID: yearID, Status: StatusDraft}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{year: Usage{Sessions: 5}}, nil)

		err := service.DeleteExamYear(context.Background(), yearID)
		assertConflictKinds(t, err, map[string]int{RelatedSessions: 5})
	})

	t.Run("номер КИМ: освоение и пункты плана", func(t *testing.T) {
		repo := &deleteBlockersRepo{}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{kim: Usage{KimMastery: 2, PlanItems: 3}}, nil)

		err := service.DeleteKimNumber(context.Background(), kimID)
		assertConflictKinds(t, err, map[string]int{RelatedKimMastery: 2, RelatedPlanItems: 3})
	})

	t.Run("тема: собственные и внешние связи", func(t *testing.T) {
		repo := &deleteTopicRepo{topic: &Topic{ID: topicID, Code: "1"}, children: []Topic{{ID: uuid.Must(uuid.NewV7())}}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{topic: Usage{TopicMastery: 1, PlanItems: 2}}, nil)

		err := service.DeleteTopic(context.Background(), topicID)
		assertConflictKinds(t, err, map[string]int{RelatedTopics: 1, RelatedTopicMastery: 1, RelatedPlanItems: 2})
	})

	t.Run("задание: вариант и сессии", func(t *testing.T) {
		repo := &deleteBlockersRepo{
			task:     &Task{ID: taskID, Status: StatusDraft},
			blockers: []RelatedObject{{Kind: RelatedVariants, Filter: "task_id", ID: taskID, Count: 1}},
		}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{task: Usage{SessionItems: 4}}, nil)

		err := service.DeleteTask(context.Background(), taskID)
		assertConflictKinds(t, err, map[string]int{RelatedVariants: 1, RelatedSessionItems: 4})
	})

	t.Run("вариант: сессии", func(t *testing.T) {
		repo := &variantDeleteRepo{variant: &Variant{ID: variantID, Status: StatusDraft}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{variant: Usage{Sessions: 2}}, nil)

		err := service.DeleteVariant(context.Background(), variantID)
		assertConflictKinds(t, err, map[string]int{RelatedSessions: 2})
		if repo.deleted {
			t.Fatal("вариант удалён, хотя используется")
		}
	})

	t.Run("неиспользуемое задание удаляется", func(t *testing.T) {
		repo := &deleteBlockersRepo{task: &Task{ID: taskID, Status: StatusDraft}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{}, nil)

		if err := service.DeleteTask(context.Background(), taskID); err != nil {
			t.Fatalf("удаление: %v", err)
		}
		if !repo.deleted {
			t.Fatal("задание не удалено")
		}
	})
}

func TestDeleteExamWithForecasts(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())

	t.Run("прогнозы блокируют удаление", func(t *testing.T) {
		repo := &deleteBlockersRepo{exam: &Exam{ID: examID, Status: StatusDraft}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{}, nil)
		service.SetForecastUsageChecker(&fakeForecastUsage{count: 2})

		err := service.DeleteExam(context.Background(), examID)
		assertConflictKinds(t, err, map[string]int{RelatedForecasts: 2})
		if repo.deleted {
			t.Fatal("трек удалён, хотя есть прогнозы")
		}
	})

	t.Run("без прогнозов удаление разрешено", func(t *testing.T) {
		repo := &deleteBlockersRepo{exam: &Exam{ID: examID, Status: StatusDraft}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{}, nil)
		service.SetForecastUsageChecker(&fakeForecastUsage{count: 0})

		if err := service.DeleteExam(context.Background(), examID); err != nil {
			t.Fatalf("удаление: %v", err)
		}
		if !repo.deleted {
			t.Fatal("трек не удалён")
		}
	})
}

package learning

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type usageRepo struct {
	Repository
	sessionItems map[uuid.UUID]int
	variantSess  map[uuid.UUID]int
	topicMastery map[uuid.UUID]int
	topicPlan    map[uuid.UUID]int
	kimMastery   map[uuid.UUID]int
	kimPlan      map[uuid.UUID]int
	yearSessions map[uuid.UUID]int
	examSessions map[uuid.UUID]int
	examPlans    map[uuid.UUID]int
}

func (r *usageRepo) CountTaskSessionItems(_ context.Context, _ db.Querier, id uuid.UUID) (int, error) {
	return r.sessionItems[id], nil
}
func (r *usageRepo) CountVariantSessions(_ context.Context, _ db.Querier, id uuid.UUID) (int, error) {
	return r.variantSess[id], nil
}
func (r *usageRepo) CountTopicMasteryByTopic(_ context.Context, _ db.Querier, id uuid.UUID) (int, error) {
	return r.topicMastery[id], nil
}
func (r *usageRepo) CountTopicPlanItems(_ context.Context, _ db.Querier, id uuid.UUID) (int, error) {
	return r.topicPlan[id], nil
}
func (r *usageRepo) CountKimMasteryByKimNumber(_ context.Context, _ db.Querier, id uuid.UUID) (int, error) {
	return r.kimMastery[id], nil
}
func (r *usageRepo) CountKimPlanItems(_ context.Context, _ db.Querier, id uuid.UUID) (int, error) {
	return r.kimPlan[id], nil
}
func (r *usageRepo) CountExamYearSessions(_ context.Context, _ db.Querier, id uuid.UUID) (int, error) {
	return r.yearSessions[id], nil
}
func (r *usageRepo) CountExamSessions(_ context.Context, _ db.Querier, id uuid.UUID) (int, error) {
	return r.examSessions[id], nil
}
func (r *usageRepo) CountExamPlans(_ context.Context, _ db.Querier, id uuid.UUID) (int, error) {
	return r.examPlans[id], nil
}

func TestContentUsage(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	repo := &usageRepo{
		sessionItems: map[uuid.UUID]int{id: 2},
		variantSess:  map[uuid.UUID]int{id: 3},
		topicMastery: map[uuid.UUID]int{id: 4},
		topicPlan:    map[uuid.UUID]int{id: 5},
		kimMastery:   map[uuid.UUID]int{id: 6},
		kimPlan:      map[uuid.UUID]int{id: 7},
		yearSessions: map[uuid.UUID]int{id: 8},
		examSessions: map[uuid.UUID]int{id: 9},
		examPlans:    map[uuid.UUID]int{id: 10},
	}
	service := NewService(repo, nil, fakeTx{}, clock.New(), nil, nil, nil, testLogger())

	tests := []struct {
		name   string
		target content.DeleteTarget
		want   content.Usage
	}{
		{name: "задание", target: content.DeleteTargetTask, want: content.Usage{SessionItems: 2}},
		{name: "вариант", target: content.DeleteTargetVariant, want: content.Usage{Sessions: 3}},
		{name: "тема", target: content.DeleteTargetTopic, want: content.Usage{TopicMastery: 4, PlanItems: 5}},
		{name: "номер КИМ", target: content.DeleteTargetKimNumber, want: content.Usage{KimMastery: 6, PlanItems: 7}},
		{name: "учебный год", target: content.DeleteTargetExamYear, want: content.Usage{Sessions: 8}},
		{name: "трек", target: content.DeleteTargetExam, want: content.Usage{Sessions: 9, Plans: 10}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				usage content.Usage
				err   error
			)
			switch tt.target {
			case content.DeleteTargetTask:
				usage, err = service.TaskUsage(context.Background(), id)
			case content.DeleteTargetVariant:
				usage, err = service.VariantUsage(context.Background(), id)
			case content.DeleteTargetTopic:
				usage, err = service.TopicUsage(context.Background(), id)
			case content.DeleteTargetKimNumber:
				usage, err = service.KimNumberUsage(context.Background(), id)
			case content.DeleteTargetExamYear:
				usage, err = service.ExamYearUsage(context.Background(), id)
			case content.DeleteTargetExam:
				usage, err = service.ExamUsage(context.Background(), id)
			}
			if err != nil {
				t.Fatalf("ошибка: %v", err)
			}
			if usage != tt.want {
				t.Fatalf("использование = %+v, ожидалось %+v", usage, tt.want)
			}
		})
	}
}

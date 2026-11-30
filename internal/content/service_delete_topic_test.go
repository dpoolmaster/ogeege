package content

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type deleteTopicRepo struct {
	Repository
	topic    *Topic
	children []Topic
	tasks    []Task
	theory   []Theory
	deleted  bool
}

func (r *deleteTopicRepo) GetTopic(_ context.Context, _ db.Querier, id uuid.UUID) (*Topic, error) {
	if r.topic == nil || r.topic.ID != id {
		return nil, ErrNotFound
	}
	return r.topic, nil
}

func (r *deleteTopicRepo) ListDeleteBlockers(_ context.Context, _ db.Querier, target DeleteTarget, id uuid.UUID) ([]RelatedObject, error) {
	if target != DeleteTargetTopic {
		return nil, nil
	}
	var result []RelatedObject
	if len(r.children) > 0 {
		result = append(result, RelatedObject{Kind: RelatedTopics, Filter: "exam_id", ID: r.topic.ExamID, Count: len(r.children)})
	}
	if len(r.tasks) > 0 {
		result = append(result, RelatedObject{Kind: RelatedTasks, Filter: "topic_id", ID: id, Count: len(r.tasks)})
	}
	if len(r.theory) > 0 {
		result = append(result, RelatedObject{Kind: RelatedTheory, Filter: "topic_id", ID: id, Count: len(r.theory)})
	}
	return result, nil
}

func (r *deleteTopicRepo) DeleteTopic(_ context.Context, _ db.Querier, _ uuid.UUID) error {
	r.deleted = true
	return nil
}

func TestDeleteTopic(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		repo       deleteTopicRepo
		wantErr    error
		wantDelete bool
	}{
		{
			name:       "нет зависимостей",
			repo:       deleteTopicRepo{topic: &Topic{ID: topicID, Code: "1"}},
			wantDelete: true,
		},
		{
			name: "есть дочерние темы",
			repo: deleteTopicRepo{
				topic:    &Topic{ID: topicID, Code: "1"},
				children: []Topic{{ID: uuid.Must(uuid.NewV7()), ParentID: &topicID}},
			},
			wantErr: ErrConflict,
		},
		{
			name: "есть задания",
			repo: deleteTopicRepo{
				topic: &Topic{ID: topicID, Code: "1"},
				tasks: []Task{{ID: uuid.Must(uuid.NewV7()), TopicID: &topicID}},
			},
			wantErr: ErrConflict,
		},
		{
			name: "есть теория",
			repo: deleteTopicRepo{
				topic:  &Topic{ID: topicID, Code: "1"},
				theory: []Theory{{ID: uuid.Must(uuid.NewV7()), TopicID: topicID}},
			},
			wantErr: ErrConflict,
		},
		{
			name:    "тема не найдена",
			repo:    deleteTopicRepo{},
			wantErr: ErrNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := tt.repo
			service := NewService(&repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
			err := service.DeleteTopic(context.Background(), topicID)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ошибка = %v, ожидалось %v", err, tt.wantErr)
				}
			} else if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if repo.deleted != tt.wantDelete {
				t.Fatalf("удаление = %v, ожидалось %v", repo.deleted, tt.wantDelete)
			}
		})
	}
}

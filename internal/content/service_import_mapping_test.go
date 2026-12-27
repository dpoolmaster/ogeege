package content

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type mappingTestRepo struct {
	*importTestRepo
	kims        map[uuid.UUID]*KimNumber
	topics      map[uuid.UUID]*Topic
	ensured     []KimTopic
	updateCalls int
}

func (r *mappingTestRepo) GetKimNumber(_ context.Context, _ db.Querier, id uuid.UUID) (*KimNumber, error) {
	kim, ok := r.kims[id]
	if !ok {
		return nil, ErrNotFound
	}

	return kim, nil
}

func (r *mappingTestRepo) GetTopic(_ context.Context, _ db.Querier, id uuid.UUID) (*Topic, error) {
	topic, ok := r.topics[id]
	if !ok {
		return nil, ErrNotFound
	}

	return topic, nil
}

func (r *mappingTestRepo) EnsureKimTopic(_ context.Context, _ db.Querier, kimNumberID, topicID uuid.UUID, weight float64) error {
	r.ensured = append(r.ensured, KimTopic{KimNumberID: kimNumberID, TopicID: topicID, Weight: weight})
	return nil
}

func (r *mappingTestRepo) UpdateImportItem(ctx context.Context, q db.Querier, item *ImportQueueItem) error {
	r.updateCalls++
	return r.importTestRepo.UpdateImportItem(ctx, q, item)
}

func TestUpdateImportItemMapping(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	otherExamID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	otherYearID := uuid.Must(uuid.NewV7())
	shortKimID := uuid.Must(uuid.NewV7())
	extendedKimID := uuid.Must(uuid.NewV7())
	otherKimID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	sectionTopicID := uuid.Must(uuid.NewV7())
	otherExamTopicID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	newRepo := func() *mappingTestRepo {
		base := newImportTestRepo()
		base.years[yearID] = &ExamYear{ID: yearID, ExamID: examID}
		base.years[otherYearID] = &ExamYear{ID: otherYearID, ExamID: otherExamID}
		base.items = []ImportQueueItem{{
			ID: itemID, JobID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Source: "fipi",
			ExternalID: "item", Status: ImportItemNeedsReview, AnswerType: string(AnswerTypeShort),
			KimNumberID: &shortKimID, TopicID: &topicID, Difficulty: DifficultyEasy,
			StatementMD: "Условие", CreatedAt: now, UpdatedAt: now,
		}}

		return &mappingTestRepo{
			importTestRepo: base,
			kims: map[uuid.UUID]*KimNumber{
				shortKimID:    {ID: shortKimID, ExamYearID: yearID, Number: 1, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1},
				extendedKimID: {ID: extendedKimID, ExamYearID: yearID, Number: 20, Part: 2, AnswerType: AnswerTypeExtended, MaxPrimaryScore: 2},
				otherKimID:    {ID: otherKimID, ExamYearID: otherYearID, Number: 1, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1},
			},
			topics: map[uuid.UUID]*Topic{
				topicID:          {ID: topicID, ExamID: examID, Code: "1.1", Title: "Тема", NodeType: NodeTopic},
				sectionTopicID:   {ID: sectionTopicID, ExamID: examID, Code: "1", Title: "Раздел", NodeType: NodeSection},
				otherExamTopicID: {ID: otherExamTopicID, ExamID: otherExamID, Code: "2.1", Title: "Чужая тема", NodeType: NodeTopic},
			},
		}
	}

	tests := []struct {
		name           string
		mutateItem     func(*ImportQueueItem)
		mutateInput    func(*ImportItemMappingInput)
		wantField      string
		wantAnswerType string
		wantKimID      *uuid.UUID
		wantScore      float64
		wantEnsured    bool
	}{
		{
			name: "исправление типа и номера КИМ",
			mutateInput: func(in *ImportItemMappingInput) {
				in.AnswerType = string(AnswerTypeExtended)
				in.KimNumberID = extendedKimID
			},
			wantAnswerType: string(AnswerTypeExtended),
			wantKimID:      &extendedKimID,
			wantScore:      2,
			wantEnsured:    true,
		},
		{
			name: "выбор совместим с кратким номером",
			mutateInput: func(in *ImportItemMappingInput) {
				in.AnswerType = "choice"
			},
			wantAnswerType: "choice",
			wantKimID:      &shortKimID,
			wantScore:      1,
			wantEnsured:    true,
		},
		{
			name: "подтверждённый элемент без задания можно исправить",
			mutateItem: func(item *ImportQueueItem) {
				item.Status = ImportItemVerified
			},
			mutateInput: func(in *ImportItemMappingInput) {
				in.AnswerType = string(AnswerTypeExtended)
				in.KimNumberID = extendedKimID
			},
			wantAnswerType: string(AnswerTypeExtended),
			wantKimID:      &extendedKimID,
			wantScore:      2,
			wantEnsured:    true,
		},
		{
			name: "рассогласование типа ответа",
			mutateInput: func(in *ImportItemMappingInput) {
				in.AnswerType = string(AnswerTypeExtended)
			},
			wantField: "answer_type",
		},
		{
			name: "неизвестный тип ответа",
			mutateInput: func(in *ImportItemMappingInput) {
				in.AnswerType = "unknown"
			},
			wantField: "answer_type",
		},
		{
			name: "номер КИМ другого года",
			mutateInput: func(in *ImportItemMappingInput) {
				in.KimNumberID = otherKimID
			},
			wantField: "kim_number_id",
		},
		{
			name: "тема обязательна",
			mutateInput: func(in *ImportItemMappingInput) {
				in.TopicID = nil
			},
			wantField: "topic_id",
		},
		{
			name: "тема другого трека",
			mutateInput: func(in *ImportItemMappingInput) {
				in.TopicID = &otherExamTopicID
			},
			wantField: "topic_id",
		},
		{
			name: "раздел нельзя выбрать темой",
			mutateInput: func(in *ImportItemMappingInput) {
				in.TopicID = &sectionTopicID
			},
			wantField: "topic_id",
		},
		{
			name: "элемент с заданием не редактируется",
			mutateItem: func(item *ImportQueueItem) {
				item.TaskID = &taskID
			},
			wantField: "mapping",
		},
		{
			name: "недопустимый статус",
			mutateItem: func(item *ImportQueueItem) {
				item.Status = ImportItemFailed
			},
			wantField: "status",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newRepo()
			if tt.mutateItem != nil {
				tt.mutateItem(&repo.items[0])
			}
			input := ImportItemMappingInput{
				AnswerType:  string(AnswerTypeShort),
				KimNumberID: shortKimID,
				TopicID:     &topicID,
			}
			if tt.mutateInput != nil {
				tt.mutateInput(&input)
			}
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

			item, err := service.UpdateImportItemMapping(context.Background(), itemID, input)
			if tt.wantField != "" {
				var validationErr *ValidationError
				if !errors.As(err, &validationErr) || validationErr.Field != tt.wantField {
					t.Fatalf("ошибка = %v, ожидалось поле %s", err, tt.wantField)
				}
				if repo.updateCalls != 0 || len(repo.ensured) != 0 {
					t.Fatalf("при ошибке не должно быть записи: update=%d ensured=%+v", repo.updateCalls, repo.ensured)
				}
				if repo.items[0].AnswerType != string(AnswerTypeShort) || repo.items[0].KimNumberID == nil || *repo.items[0].KimNumberID != shortKimID {
					t.Fatalf("элемент изменён при ошибке: %+v", repo.items[0])
				}
				return
			}
			if err != nil {
				t.Fatalf("исправить сопоставление: %v", err)
			}
			if item.AnswerType != tt.wantAnswerType {
				t.Fatalf("тип ответа = %q, ожидался %q", item.AnswerType, tt.wantAnswerType)
			}
			if item.KimNumberID == nil || *item.KimNumberID != *tt.wantKimID {
				t.Fatalf("номер КИМ = %v, ожидался %s", item.KimNumberID, *tt.wantKimID)
			}
			if item.TopicID == nil || *item.TopicID != topicID {
				t.Fatalf("тема = %v, ожидалась %s", item.TopicID, topicID)
			}
			if item.MaxPrimaryScore != tt.wantScore {
				t.Fatalf("максимальный балл = %v, ожидался %v", item.MaxPrimaryScore, tt.wantScore)
			}
			if repo.updateCalls != 1 {
				t.Fatalf("записей элемента = %d, ожидалась 1", repo.updateCalls)
			}
			if tt.wantEnsured {
				if len(repo.ensured) != 1 || repo.ensured[0].KimNumberID != *tt.wantKimID || repo.ensured[0].TopicID != topicID || repo.ensured[0].Weight != 1 {
					t.Fatalf("созданные связи = %+v", repo.ensured)
				}
			}
		})
	}
}

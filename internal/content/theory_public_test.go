package content

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type theoryPublicRepo struct {
	Repository
	topic          *Topic
	examPublished  bool
	theory         *Theory
	ancestors      []Topic
	catalogTopics  []TheoryTopic
	kims           []KimNumber
	links          []KimTopic
	publishedTopic []uuid.UUID
}

func (r *theoryPublicRepo) GetPublishedTheoryTopic(_ context.Context, _ db.Querier, topicID uuid.UUID) (*Topic, error) {
	if r.topic == nil || r.topic.ID != topicID || !r.examPublished {
		return nil, ErrNotFound
	}

	return r.topic, nil
}

func (r *theoryPublicRepo) GetPublishedTheoryTopicByCode(_ context.Context, _ db.Querier, examID uuid.UUID, code string) (*Topic, error) {
	if r.topic == nil || r.topic.ExamID != examID || r.topic.Code != code || !r.examPublished {
		return nil, ErrNotFound
	}

	return r.topic, nil
}

func (r *theoryPublicRepo) GetActiveTheory(_ context.Context, _ db.Querier, topicID uuid.UUID) (*Theory, error) {
	if r.theory == nil || r.theory.TopicID != topicID || r.theory.Status != StatusPublished {
		return nil, ErrNotFound
	}

	return r.theory, nil
}

func (r *theoryPublicRepo) ListTopicAncestors(_ context.Context, _ db.Querier, _ uuid.UUID) ([]Topic, error) {
	return r.ancestors, nil
}

func (r *theoryPublicRepo) ListTheoryTopics(_ context.Context, _ db.Querier, _ uuid.UUID) ([]TheoryTopic, error) {
	if !r.examPublished {
		return nil, nil
	}

	return r.catalogTopics, nil
}

func (r *theoryPublicRepo) ListKimNumbers(_ context.Context, _ db.Querier, _ KimNumberFilter) ([]KimNumber, error) {
	return r.kims, nil
}

func (r *theoryPublicRepo) ListKimTopicsByExamYear(_ context.Context, _ db.Querier, _ uuid.UUID) ([]KimTopic, error) {
	return r.links, nil
}

func (r *theoryPublicRepo) ListPublishedTheoryTopicIDs(_ context.Context, _ db.Querier, _ uuid.UUID) ([]uuid.UUID, error) {
	return r.publishedTopic, nil
}

func TestGetPublishedTheory(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	topic := &Topic{ID: topicID, ExamID: uuid.Must(uuid.NewV7()), Title: "Квадратные уравнения", NodeType: NodeSubtopic}
	theory := &Theory{ID: uuid.Must(uuid.NewV7()), TopicID: topicID, ContentMD: "## Формула\n\n$D=b^2-4ac$", Version: 2, Status: StatusPublished}

	tests := []struct {
		name          string
		repo          *theoryPublicRepo
		wantErr       bool
		wantAncestors int
		wantContent   string
	}{
		{
			name: "опубликованная теория",
			repo: &theoryPublicRepo{
				topic: topic, examPublished: true, theory: theory,
				ancestors: []Topic{{ID: sectionID, Title: "Алгебра", NodeType: NodeSection}},
			},
			wantAncestors: 1,
			wantContent:   theory.ContentMD,
		},
		{
			name: "опубликованная теория с иллюстрацией",
			repo: &theoryPublicRepo{
				topic: topic, examPublished: true,
				theory: &Theory{
					ID: uuid.Must(uuid.NewV7()), TopicID: topicID, Version: 1, Status: StatusPublished,
					ContentMD: "## График\n\n![График параболы](/drawings/01930000-0000-7000-8000-000000000001.svg)",
				},
			},
			wantContent: "/drawings/01930000-0000-7000-8000-000000000001.svg",
		},
		{
			name:    "только черновик",
			repo:    &theoryPublicRepo{topic: topic, examPublished: true, theory: &Theory{ID: uuid.Must(uuid.NewV7()), TopicID: topicID, Status: StatusDraft}},
			wantErr: true,
		},
		{
			name:    "архивная версия",
			repo:    &theoryPublicRepo{topic: topic, examPublished: true, theory: &Theory{ID: uuid.Must(uuid.NewV7()), TopicID: topicID, Status: StatusArchived}},
			wantErr: true,
		},
		{
			name:    "неопубликованный трек",
			repo:    &theoryPublicRepo{topic: topic, examPublished: false, theory: theory},
			wantErr: true,
		},
		{
			name:    "нет темы",
			repo:    &theoryPublicRepo{examPublished: true, theory: theory},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := NewService(tt.repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
			got, err := service.GetPublishedTheory(context.Background(), topicID)
			if tt.wantErr {
				if !errors.Is(err, ErrNotFound) {
					t.Fatalf("ошибка = %v, ожидалась ErrNotFound", err)
				}
				if got != nil {
					t.Fatalf("материал не должен возвращаться: %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if got.Topic.ID != topicID {
				t.Fatalf("материал = %+v", got)
			}
			if tt.wantContent != "" && !strings.Contains(got.Theory.ContentMD, tt.wantContent) {
				t.Fatalf("содержимое теории = %q, ожидалось вхождение %q", got.Theory.ContentMD, tt.wantContent)
			}
			if len(got.Ancestors) != tt.wantAncestors {
				t.Fatalf("предков = %d, ожидалось %d", len(got.Ancestors), tt.wantAncestors)
			}
		})
	}
}

func TestGetPublishedTheoryByTopicCode(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	topic := &Topic{ID: topicID, ExamID: examID, Code: "fractions", Title: "Дроби", NodeType: NodeTopic}
	theory := &Theory{ID: uuid.Must(uuid.NewV7()), TopicID: topicID, ContentMD: "## Дроби", Version: 1, Status: StatusPublished}

	tests := []struct {
		name         string
		repo         *theoryPublicRepo
		examID       uuid.UUID
		code         string
		wantErr      bool
		wantTopicID  uuid.UUID
		wantAncestor int
	}{
		{
			name: "опубликованная теория",
			repo: &theoryPublicRepo{
				topic: topic, examPublished: true, theory: theory,
				ancestors: []Topic{{ID: uuid.Must(uuid.NewV7()), Title: "Алгебра", NodeType: NodeSection}},
			},
			examID: examID, code: "fractions",
			wantTopicID: topicID, wantAncestor: 1,
		},
		{
			name:    "только черновик",
			repo:    &theoryPublicRepo{topic: topic, examPublished: true, theory: &Theory{ID: uuid.Must(uuid.NewV7()), TopicID: topicID, Status: StatusDraft}},
			examID:  examID,
			code:    "fractions",
			wantErr: true,
		},
		{
			name:    "архивная версия",
			repo:    &theoryPublicRepo{topic: topic, examPublished: true, theory: &Theory{ID: uuid.Must(uuid.NewV7()), TopicID: topicID, Status: StatusArchived}},
			examID:  examID,
			code:    "fractions",
			wantErr: true,
		},
		{
			name:    "неизвестный код",
			repo:    &theoryPublicRepo{topic: topic, examPublished: true, theory: theory},
			examID:  examID,
			code:    "unknown",
			wantErr: true,
		},
		{
			name:    "неопубликованный трек",
			repo:    &theoryPublicRepo{topic: topic, examPublished: false, theory: theory},
			examID:  examID,
			code:    "fractions",
			wantErr: true,
		},
		{
			name:    "тема другого трека",
			repo:    &theoryPublicRepo{topic: topic, examPublished: true, theory: theory},
			examID:  uuid.Must(uuid.NewV7()),
			code:    "fractions",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := NewService(tt.repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
			got, err := service.GetPublishedTheoryByTopicCode(context.Background(), tt.examID, tt.code)
			if tt.wantErr {
				if !errors.Is(err, ErrNotFound) {
					t.Fatalf("ошибка = %v, ожидалась ErrNotFound", err)
				}
				if got != nil {
					t.Fatalf("материал не должен возвращаться: %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if got.Topic.ID != tt.wantTopicID || got.Theory.ContentMD != theory.ContentMD {
				t.Fatalf("материал = %+v", got)
			}
			if len(got.Ancestors) != tt.wantAncestor {
				t.Fatalf("предков = %d, ожидалось %d", len(got.Ancestors), tt.wantAncestor)
			}
		})
	}
}

func TestListPublishedTheoryCatalog(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	draftID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())

	section := Topic{ID: sectionID, Title: "Алгебра", OrderIndex: 1, NodeType: NodeSection}
	topic := Topic{ID: topicID, ParentID: &sectionID, Title: "Дроби", OrderIndex: 2, NodeType: NodeSubtopic}
	draft := Topic{ID: draftID, ParentID: &sectionID, Title: "Черновик", OrderIndex: 3, NodeType: NodeSubtopic}

	updatedAt := fixedClock{}.Now()
	t.Run("темы с опубликованной теорией и иерархией", func(t *testing.T) {
		repo := &theoryPublicRepo{
			examPublished: true,
			catalogTopics: []TheoryTopic{
				{Topic: section, HasPublishedTheory: false},
				{Topic: topic, HasPublishedTheory: true, PublishedTheoryUpdatedAt: &updatedAt},
				{Topic: draft, HasPublishedTheory: false},
			},
			kims:  []KimNumber{{ID: kimID, Number: 5}},
			links: []KimTopic{{KimNumberID: kimID, TopicID: topicID, Weight: 2}},
		}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		groups, err := service.ListPublishedTheory(context.Background(), examID, yearID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(groups) != 1 || len(groups[0].Entries) != 1 {
			t.Fatalf("каталог = %+v", groups)
		}
		entry := groups[0].Entries[0]
		if entry.TopicID != topicID || entry.KimNumber != 5 {
			t.Fatalf("запись каталога = %+v", entry)
		}
		if !entry.UpdatedAt.Equal(updatedAt) {
			t.Fatalf("дата обновления = %v, ожидалась %v", entry.UpdatedAt, updatedAt)
		}
		if len(entry.Ancestors) != 1 || entry.Ancestors[0].Title != "Алгебра" {
			t.Fatalf("иерархия = %+v", entry.Ancestors)
		}
	})

	t.Run("без учебного года темы без связи с КИМ", func(t *testing.T) {
		repo := &theoryPublicRepo{
			examPublished: true,
			catalogTopics: []TheoryTopic{
				{Topic: topic, HasPublishedTheory: true, PublishedTheoryUpdatedAt: &updatedAt},
			},
			kims:  []KimNumber{{ID: kimID, Number: 5}},
			links: []KimTopic{{KimNumberID: kimID, TopicID: topicID, Weight: 2}},
		}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		groups, err := service.ListPublishedTheory(context.Background(), examID, uuid.Nil)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(groups) != 1 || groups[0].KimNumberID != nil || len(groups[0].Entries) != 1 {
			t.Fatalf("без года все темы должны быть в группе без КИМ: %+v", groups)
		}
	})

	t.Run("пустой каталог", func(t *testing.T) {
		repo := &theoryPublicRepo{examPublished: true}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		groups, err := service.ListPublishedTheory(context.Background(), examID, yearID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(groups) != 0 {
			t.Fatalf("каталог должен быть пустым: %+v", groups)
		}
	})

	t.Run("неопубликованный трек", func(t *testing.T) {
		repo := &theoryPublicRepo{examPublished: false}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		groups, err := service.ListPublishedTheory(context.Background(), examID, yearID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(groups) != 0 {
			t.Fatalf("каталог неопубликованного трека должен быть пустым: %+v", groups)
		}
	})
}

func TestGroupTheoryCatalog(t *testing.T) {
	kim1 := uuid.Must(uuid.NewV7())
	kim2 := uuid.Must(uuid.NewV7())
	kim3 := uuid.Must(uuid.NewV7())
	topicA := uuid.Must(uuid.NewV7())
	topicB := uuid.Must(uuid.NewV7())
	topicC := uuid.Must(uuid.NewV7())
	kims := []KimNumber{
		{ID: kim1, Number: 1},
		{ID: kim2, Number: 2},
		{ID: kim3, Number: 5},
	}
	entries := []TheoryCatalogEntry{
		{TopicID: topicA, TopicTitle: "По макс. весу"},
		{TopicID: topicB, TopicTitle: "Равные веса"},
		{TopicID: topicC, TopicTitle: "Без КИМ"},
	}
	links := []KimTopic{
		{KimNumberID: kim1, TopicID: topicA, Weight: 1},
		{KimNumberID: kim3, TopicID: topicA, Weight: 3},
		{KimNumberID: kim1, TopicID: topicB, Weight: 2},
		{KimNumberID: kim2, TopicID: topicB, Weight: 2},
	}

	groups := GroupTheoryCatalog(entries, links, kims)
	if len(groups) != 3 {
		t.Fatalf("групп = %d, ожидалось 3: %+v", len(groups), groups)
	}
	if groups[0].KimNumber != 1 || len(groups[0].Entries) != 1 || groups[0].Entries[0].TopicID != topicB {
		t.Fatalf("группа КИМ 1 = %+v, тема с равными весами должна попасть в меньший номер", groups[0])
	}
	if groups[1].KimNumber != 5 || len(groups[1].Entries) != 1 || groups[1].Entries[0].TopicID != topicA {
		t.Fatalf("группа КИМ 5 = %+v, тема должна попасть по максимальному весу", groups[1])
	}
	if groups[2].KimNumberID != nil || len(groups[2].Entries) != 1 || groups[2].Entries[0].TopicID != topicC {
		t.Fatalf("группа без КИМ = %+v, должна быть последней", groups[2])
	}

	onlyNoKim := GroupTheoryCatalog([]TheoryCatalogEntry{entries[2]}, links, kims)
	if len(onlyNoKim) != 1 || onlyNoKim[0].KimNumberID != nil {
		t.Fatalf("группа без КИМ = %+v", onlyNoKim)
	}
}

func TestTopicsWithPublishedTheory(t *testing.T) {
	published := uuid.Must(uuid.NewV7())
	repo := &theoryPublicRepo{publishedTopic: []uuid.UUID{published}}
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	got, err := service.TopicsWithPublishedTheory(context.Background(), uuid.Must(uuid.NewV7()))
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !got[published] {
		t.Fatal("тема с опубликованной теорией должна присутствовать")
	}
	if len(got) != 1 {
		t.Fatalf("множество тем = %v", got)
	}
}

package content

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func TestSubtopicRepositoryIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	repo := NewPgRepository()
	now := time.Now().UTC()
	exam := &Exam{
		ID: uuid.Must(uuid.NewV7()), Code: "subtopics_it_" + uuid.Must(uuid.NewV7()).String(),
		Title: "Тест", Subject: "math", Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	year := &ExamYear{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2026,
		DurationMinutes: 235, Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	kim := &KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 1, Part: 1,
		AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, CreatedAt: now, UpdatedAt: now,
	}
	section := &Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "section", Title: "Раздел",
		OrderIndex: 1, NodeType: NodeSection, CreatedAt: now, UpdatedAt: now,
	}
	topic := &Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, ParentID: &section.ID, Code: "topic", Title: "Тема",
		OrderIndex: 1, NodeType: NodeTopic, CreatedAt: now, UpdatedAt: now,
	}
	codifier := &KesCodifier{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Source: "bank",
		SourceURL: "https://ege.fipi.ru/bank/index.php?proj=test", SourceHash: []byte("hash"),
		FetchedAt: now, CreatedAt: now, UpdatedAt: now,
	}
	t.Cleanup(func() {
		background := context.Background()
		_, _ = pool.Exec(background, `DELETE FROM content.kes_elements WHERE codifier_id = $1`, codifier.ID)
		_, _ = pool.Exec(background, `DELETE FROM content.kes_codifiers WHERE exam_year_id = $1`, year.ID)
		_, _ = pool.Exec(background, `DELETE FROM content.kim_topics WHERE kim_number_id = $1`, kim.ID)
		_, _ = pool.Exec(background, `DELETE FROM content.topics WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(background, `DELETE FROM content.kim_numbers WHERE exam_year_id = $1`, year.ID)
		_, _ = pool.Exec(background, `DELETE FROM content.exam_years WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(background, `DELETE FROM content.exams WHERE id = $1`, exam.ID)
	})

	for _, statement := range []struct {
		name string
		run  func() error
	}{
		{name: "трек", run: func() error { return repo.CreateExam(ctx, pool, exam) }},
		{name: "год", run: func() error { return repo.CreateExamYear(ctx, pool, year) }},
		{name: "номер КИМ", run: func() error { return repo.CreateKimNumber(ctx, pool, kim) }},
		{name: "раздел", run: func() error { return repo.CreateTopic(ctx, pool, section) }},
		{name: "тема", run: func() error { return repo.CreateTopic(ctx, pool, topic) }},
		{name: "кодификатор", run: func() error { return repo.CreateKesCodifier(ctx, pool, codifier) }},
	} {
		if err := statement.run(); err != nil {
			t.Fatalf("создать %s: %v", statement.name, err)
		}
	}

	t.Run("вставка набора и выборка", func(t *testing.T) {
		items := []Topic{
			{
				ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, ParentID: &topic.ID, Code: "a",
				Title: "Первая", OrderIndex: 1, NodeType: NodeSubtopic, CreatedAt: now, UpdatedAt: now,
			},
			{
				ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, ParentID: &topic.ID, Code: "b",
				Title: "Вторая", OrderIndex: 2, NodeType: NodeSubtopic, CreatedAt: now, UpdatedAt: now,
			},
		}
		if err := repo.CreateTopics(ctx, pool, items); err != nil {
			t.Fatalf("вставить подтемы: %v", err)
		}

		subtopics, err := repo.ListSubtopics(ctx, pool, topic.ID)
		if err != nil {
			t.Fatalf("выбрать подтемы: %v", err)
		}
		if len(subtopics) != 2 || subtopics[0].Code != "a" || subtopics[1].Code != "b" {
			t.Fatalf("подтемы = %+v", subtopics)
		}
		for _, subtopic := range subtopics {
			if subtopic.NodeType != NodeSubtopic {
				t.Fatalf("тип подтемы %s = %q", subtopic.Code, subtopic.NodeType)
			}
		}
	})

	t.Run("удаление подтем", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `DELETE FROM content.kim_topics WHERE kim_number_id = $1`, kim.ID); err != nil {
			t.Fatalf("очистить привязки КИМ: %v", err)
		}
		subtopics, err := repo.ListSubtopics(ctx, pool, topic.ID)
		if err != nil {
			t.Fatalf("выбрать подтемы: %v", err)
		}
		if _, err := pool.Exec(ctx,
			`INSERT INTO content.kim_topics (kim_number_id, topic_id, weight) VALUES ($1, $2, 1)`,
			kim.ID, subtopics[0].ID,
		); err != nil {
			t.Fatalf("привязать подтему к КИМ: %v", err)
		}
		if err := repo.SetKesElementTopic(ctx, pool, mustKesElement(t, ctx, repo, pool, codifier, now), &subtopics[1].ID, now); err != nil {
			t.Fatalf("привязать подтему к КЭС: %v", err)
		}

		ids := []uuid.UUID{subtopics[0].ID, subtopics[1].ID}
		kimLinks, kesLinks, err := repo.CountTopicReferences(ctx, pool, ids)
		if err != nil {
			t.Fatalf("посчитать привязки: %v", err)
		}
		if kimLinks != 1 || kesLinks != 1 {
			t.Fatalf("привязки = %d/%d", kimLinks, kesLinks)
		}

		if err := repo.DeleteSubtopics(ctx, pool, topic.ID); err != nil {
			t.Fatalf("удалить подтемы: %v", err)
		}
		remaining, err := repo.ListSubtopics(ctx, pool, topic.ID)
		if err != nil {
			t.Fatalf("выбрать подтемы после удаления: %v", err)
		}
		if len(remaining) != 0 {
			t.Fatalf("подтемы не удалены: %+v", remaining)
		}

		kimLinks, kesLinks, err = repo.CountTopicReferences(ctx, pool, ids)
		if err != nil {
			t.Fatalf("посчитать привязки после удаления: %v", err)
		}
		if kimLinks != 0 || kesLinks != 0 {
			t.Fatalf("привязки после удаления = %d/%d", kimLinks, kesLinks)
		}
	})

	t.Run("глубина и пересчёт типов", func(t *testing.T) {
		depth, err := repo.TopicSubtreeMaxDepth(ctx, pool, topic.ID)
		if err != nil {
			t.Fatalf("посчитать глубину: %v", err)
		}
		if depth != 0 {
			t.Fatalf("глубина = %d", depth)
		}

		descendant, err := repo.IsTopicDescendant(ctx, pool, topic.ID, section.ID)
		if err != nil {
			t.Fatalf("проверить вложенность: %v", err)
		}
		if descendant {
			t.Fatal("родитель не может быть потомком")
		}

		if err := repo.RecomputeTopicSubtreeTypes(ctx, pool, topic.ID, 1); err != nil {
			t.Fatalf("пересчитать типы: %v", err)
		}
		stored, err := repo.GetTopic(ctx, pool, topic.ID)
		if err != nil {
			t.Fatalf("прочитать тему: %v", err)
		}
		if stored.NodeType != NodeTopic {
			t.Fatalf("тип темы = %q", stored.NodeType)
		}
	})
}

// mustKesElement создаёт элемент кодификатора и возвращает его идентификатор.
func mustKesElement(t *testing.T, ctx context.Context, repo *PgRepository, q db.Querier, codifier *KesCodifier, now time.Time) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	if err := repo.UpsertKesElements(ctx, q, []KesElement{{
		ID: id, CodifierID: codifier.ID, Code: "1", Title: "Элемент", OrderIndex: 0,
		Included: true, CreatedAt: now, UpdatedAt: now,
	}}); err != nil {
		t.Fatalf("создать элемент КЭС: %v", err)
	}

	return id
}

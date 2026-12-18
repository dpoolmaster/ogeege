package learning

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/profile"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type theoryContent struct {
	fakeContentProvider
	published []content.Exam
}

func (f *theoryContent) ListPublishedExams(context.Context) ([]content.Exam, error) {
	return f.published, nil
}

type fakeTheoryProvider struct {
	materials   map[uuid.UUID]TheoryMaterial
	materialErr map[uuid.UUID]error
	groups      []TheoryGroup
	available   map[uuid.UUID]bool
	listExamID  uuid.UUID
	listYearID  uuid.UUID
}

func (f *fakeTheoryProvider) GetPublishedTheory(_ context.Context, topicID uuid.UUID) (*TheoryMaterial, error) {
	if err := f.materialErr[topicID]; err != nil {
		return nil, err
	}
	material, ok := f.materials[topicID]
	if !ok {
		return nil, ErrNotFound
	}

	return &material, nil
}

func (f *fakeTheoryProvider) ListPublishedTheory(_ context.Context, examID, examYearID uuid.UUID) ([]TheoryGroup, error) {
	f.listExamID = examID
	f.listYearID = examYearID

	return f.groups, nil
}

func (f *fakeTheoryProvider) TopicsWithPublishedTheory(_ context.Context, _ uuid.UUID) (map[uuid.UUID]bool, error) {
	return f.available, nil
}

type theoryRepo struct {
	Repository
	items      map[uuid.UUID]PlanItem
	itemExamID uuid.UUID
	marked     []uuid.UUID
}

func (r *theoryRepo) GetPlanItemForUser(_ context.Context, _ db.Querier, itemID, _ uuid.UUID) (*PlanItem, uuid.UUID, error) {
	item, ok := r.items[itemID]
	if !ok {
		return nil, uuid.Nil, ErrNotFound
	}

	return &item, r.itemExamID, nil
}

func (r *theoryRepo) MarkItemDone(_ context.Context, _ db.Querier, itemID, _ uuid.UUID) error {
	r.marked = append(r.marked, itemID)
	item := r.items[itemID]
	item.Status = ItemDone
	r.items[itemID] = item

	return nil
}

func theoryTestService(contentProvider ContentProvider, theoryProvider TheoryProvider, repo Repository, goals GoalProvider) *Service {
	service := NewService(repo, nil, fakeTx{}, clock.New(), goals, contentProvider, nil, testLogger())
	service.SetTheoryProvider(theoryProvider)

	return service
}

func TestTheoryCatalogSelection(t *testing.T) {
	examA := content.Exam{ID: uuid.Must(uuid.NewV7()), Code: "track_a", Title: "Трек А", Status: content.StatusPublished}
	examB := content.Exam{ID: uuid.Must(uuid.NewV7()), Code: "track_b", Title: "Трек Б", Status: content.StatusPublished}
	year := content.ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: examA.ID, Year: 2027, Status: content.StatusPublished}
	topicID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())

	provider := &fakeTheoryProvider{
		materials: map[uuid.UUID]TheoryMaterial{
			topicID: {TopicID: topicID, TopicTitle: "Дроби", TopicExamID: examA.ID, ContentMD: "## Дроби", Version: 1},
		},
		groups: []TheoryGroup{{
			KimNumberID: &kimID, KimNumber: 3,
			Entries: []TheoryCatalogEntry{{
				TopicID: topicID, TopicTitle: "Дроби", KimNumberID: &kimID, KimNumber: 3,
				Ancestors: []TheoryAncestor{{ID: sectionID, Title: "Алгебра", NodeType: string(content.NodeSection)}},
			}},
		}}}
	contentProvider := &theoryContent{
		fakeContentProvider: fakeContentProvider{exam: examA, year: year},
		published:           []content.Exam{examA, examB},
	}

	t.Run("трек цели", func(t *testing.T) {
		goals := &fakeGoalProvider{goal: &profile.StudyGoal{ExamID: examB.ID}}
		service := theoryTestService(contentProvider, provider, nil, goals)
		view, err := service.TheoryCatalog(context.Background(), uuid.New(), "")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if view.SelectedExamCode != examB.Code {
			t.Fatalf("выбран трек %q, ожидался %q", view.SelectedExamCode, examB.Code)
		}
		if len(view.Exams) != 2 || len(view.Groups) != 1 || len(view.Groups[0].Items) != 1 {
			t.Fatalf("каталог = %+v", view)
		}
		if view.Groups[0].Title != "Номер КИМ 3" || view.Groups[0].Items[0].Hierarchy[0] != "Алгебра" {
			t.Fatalf("группа = %+v", view.Groups[0])
		}
		if provider.listYearID != year.ID {
			t.Fatalf("учебный год = %s, ожидался %s", provider.listYearID, year.ID)
		}
	})

	t.Run("без учебной цели выбирается опубликованный трек по умолчанию", func(t *testing.T) {
		service := theoryTestService(contentProvider, provider, nil, &fakeGoalProvider{})
		view, err := service.TheoryCatalog(context.Background(), uuid.New(), "")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if view.SelectedExamCode != examA.Code {
			t.Fatalf("выбран трек %q, ожидался первый опубликованный", view.SelectedExamCode)
		}
	})

	t.Run("переключатель трека", func(t *testing.T) {
		service := theoryTestService(contentProvider, provider, nil, &fakeGoalProvider{goal: &profile.StudyGoal{ExamID: examA.ID}})
		view, err := service.TheoryCatalog(context.Background(), uuid.New(), examB.Code)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if view.SelectedExamCode != examB.Code {
			t.Fatalf("выбран трек %q, ожидался %q", view.SelectedExamCode, examB.Code)
		}
	})

	t.Run("пустой каталог", func(t *testing.T) {
		emptyProvider := &fakeTheoryProvider{}
		service := theoryTestService(contentProvider, emptyProvider, nil, &fakeGoalProvider{})
		view, err := service.TheoryCatalog(context.Background(), uuid.New(), "")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if !view.Empty || view.EmptyReason == "" {
			t.Fatalf("ожидалось пустое состояние: %+v", view)
		}
	})

	t.Run("доступен без подписки", func(t *testing.T) {
		service := theoryTestService(contentProvider, provider, nil, &fakeGoalProvider{})
		service.SetEntitlements(&fakeEntitlements{features: map[string]bool{}})
		userID := uuid.New()
		view, err := service.TheoryCatalog(context.Background(), userID, "")
		if err != nil {
			t.Fatalf("каталог не должен зависеть от подписки: %v", err)
		}
		if view.Empty {
			t.Fatalf("каталог должен быть доступен без подписки: %+v", view)
		}
		reader, err := service.TheoryReader(context.Background(), userID, topicID, nil)
		if err != nil || !reader.Available {
			t.Fatalf("читалка должна быть доступна без подписки: %+v, ошибка %v", reader, err)
		}
	})

	t.Run("доступен при исчерпанном суточном лимите", func(t *testing.T) {
		service := theoryTestService(contentProvider, provider, nil, &fakeGoalProvider{})
		service.SetEntitlements(&fakeEntitlements{
			features: map[string]bool{},
			used:     map[string]int{"practice_check": 1000},
		})
		userID := uuid.New()
		view, err := service.TheoryCatalog(context.Background(), userID, "")
		if err != nil {
			t.Fatalf("каталог не должен зависеть от лимитов: %v", err)
		}
		if view.Empty {
			t.Fatalf("каталог должен быть доступен при исчерпанном лимите: %+v", view)
		}
		reader, err := service.TheoryReader(context.Background(), userID, topicID, nil)
		if err != nil || !reader.Available {
			t.Fatalf("читалка должна быть доступна при исчерпанном лимите: %+v, ошибка %v", reader, err)
		}
	})
}

func TestTheoryReader(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	nextID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	planItemID := uuid.Must(uuid.NewV7())
	userID := uuid.Must(uuid.NewV7())

	provider := &fakeTheoryProvider{
		materials: map[uuid.UUID]TheoryMaterial{
			topicID: {
				TopicID: topicID, TopicTitle: "Квадратные уравнения", TopicExamID: examID,
				ContentMD: "## Формула\n\n$x^2$", Version: 2,
				Ancestors: []TheoryAncestor{{ID: sectionID, Title: "Алгебра", NodeType: string(content.NodeSection)}},
			},
		},
		groups: []TheoryGroup{{
			Entries: []TheoryCatalogEntry{
				{TopicID: uuid.Must(uuid.NewV7()), TopicTitle: "Предыдущая"},
				{TopicID: topicID, TopicTitle: "Квадратные уравнения"},
				{TopicID: nextID, TopicTitle: "Следующая"},
			},
		}},
	}
	contentProvider := &fakeContentProvider{
		exam: content.Exam{ID: examID, Code: "track", Title: "Трек", Status: content.StatusPublished},
		year: content.ExamYear{ID: yearID, ExamID: examID, Year: 2027, Status: content.StatusPublished},
	}
	repo := &theoryRepo{
		items:      map[uuid.UUID]PlanItem{planItemID: {ID: planItemID, Kind: KindTheory, TopicID: &topicID, Status: ItemPending}},
		itemExamID: examID,
	}
	service := theoryTestService(contentProvider, provider, repo, &fakeGoalProvider{goal: &profile.StudyGoal{ExamID: examID}})

	view, err := service.TheoryReader(context.Background(), userID, topicID, &planItemID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !view.Available || view.TopicTitle != "Квадратные уравнения" || view.ContentMD == "" {
		t.Fatalf("читалка = %+v", view)
	}
	if view.Prev == nil || view.Next == nil || view.Next.TopicID != nextID {
		t.Fatalf("переходы = %+v / %+v", view.Prev, view.Next)
	}
	if view.PlanItemID == nil || *view.PlanItemID != planItemID {
		t.Fatalf("контекст плана потерян: %+v", view)
	}
	if view.PracticeHref != "/app/practice?topic="+topicID.String() {
		t.Fatalf("ссылка практики = %q", view.PracticeHref)
	}
	if len(view.Breadcrumbs) < 4 || view.Breadcrumbs[len(view.Breadcrumbs)-1].Title != "Квадратные уравнения" {
		t.Fatalf("хлебные крошки = %+v", view.Breadcrumbs)
	}
	if view.Breadcrumbs[2].Title != "Алгебра" || view.Breadcrumbs[2].Path != "/app/theory" {
		t.Fatalf("крошка раздела = %+v", view.Breadcrumbs[2])
	}
}

func TestTheoryReaderUnavailable(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	userID := uuid.Must(uuid.NewV7())
	provider := &fakeTheoryProvider{materialErr: map[uuid.UUID]error{topicID: ErrNotFound}}
	contentProvider := &fakeContentProvider{}
	repo := &theoryRepo{}
	service := theoryTestService(contentProvider, provider, repo, &fakeGoalProvider{})

	view, err := service.TheoryReader(context.Background(), userID, topicID, nil)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if view.Available || view.ContentMD != "" {
		t.Fatalf("недоступная теория раскрыла данные: %+v", view)
	}
	if view.PracticeHref != "/app/practice?topic="+topicID.String() {
		t.Fatalf("ссылка практики = %q", view.PracticeHref)
	}
}

func TestTheoryReaderIgnoresForeignPlanItem(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	planItemID := uuid.Must(uuid.NewV7())
	service := theoryTestService(&fakeContentProvider{}, &fakeTheoryProvider{}, &theoryRepo{}, &fakeGoalProvider{})

	view, err := service.TheoryReader(context.Background(), uuid.New(), topicID, &planItemID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if view.PlanItemID != nil {
		t.Fatalf("чужой пункт плана не должен попадать в читалку: %+v", view)
	}
}

func TestCompleteTheoryItem(t *testing.T) {
	itemID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	userID := uuid.Must(uuid.NewV7())

	t.Run("успешная отметка", func(t *testing.T) {
		repo := &theoryRepo{items: map[uuid.UUID]PlanItem{itemID: {ID: itemID, Kind: KindTheory, TopicID: &topicID, Status: ItemPending}}}
		service := theoryTestService(nil, nil, repo, nil)
		if err := service.CompleteTheoryItem(context.Background(), userID, itemID); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(repo.marked) != 1 || repo.marked[0] != itemID {
			t.Fatalf("отметки = %v", repo.marked)
		}
	})

	t.Run("повторная отметка идемпотентна", func(t *testing.T) {
		repo := &theoryRepo{items: map[uuid.UUID]PlanItem{itemID: {ID: itemID, Kind: KindTheory, TopicID: &topicID, Status: ItemDone}}}
		service := theoryTestService(nil, nil, repo, nil)
		if err := service.CompleteTheoryItem(context.Background(), userID, itemID); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(repo.marked) != 0 {
			t.Fatalf("уже выполненный пункт не должен отмечаться повторно: %v", repo.marked)
		}
	})

	t.Run("чужой пункт", func(t *testing.T) {
		repo := &theoryRepo{items: map[uuid.UUID]PlanItem{}}
		service := theoryTestService(nil, nil, repo, nil)
		if err := service.CompleteTheoryItem(context.Background(), userID, itemID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("ошибка = %v, ожидалась ErrNotFound", err)
		}
		if len(repo.marked) != 0 {
			t.Fatal("чужой пункт не должен изменяться")
		}
	})

	t.Run("пункт другого вида", func(t *testing.T) {
		repo := &theoryRepo{items: map[uuid.UUID]PlanItem{itemID: {ID: itemID, Kind: KindPractice, TopicID: &topicID, Status: ItemPending}}}
		service := theoryTestService(nil, nil, repo, nil)
		if err := service.CompleteTheoryItem(context.Background(), userID, itemID); !errors.Is(err, ErrNotTheoryItem) {
			t.Fatalf("ошибка = %v, ожидалась ErrNotTheoryItem", err)
		}
		if len(repo.marked) != 0 {
			t.Fatal("пункт другого вида не должен изменяться")
		}
	})
}

func TestNextStepTheoryLeadsToReader(t *testing.T) {
	plan := &Plan{ID: uuid.Must(uuid.NewV7())}
	week := Week{ID: uuid.Must(uuid.NewV7()), WeekStart: clock.New().Now(), Phase: PhaseBase}
	topicID := uuid.Must(uuid.NewV7())
	item := PlanItem{
		ID: uuid.Must(uuid.NewV7()), WeekID: week.ID, DayOfWeek: 1,
		Kind: KindTheory, TopicID: &topicID, TaskCount: 2, Status: ItemPending,
	}

	_, href := nextStep(plan, []Week{week}, []PlanItem{item})
	want := "/app/theory/" + topicID.String() + "?plan=" + item.ID.String()
	if href != want {
		t.Fatalf("nextStep = %q, ожидалось %q", href, want)
	}
}

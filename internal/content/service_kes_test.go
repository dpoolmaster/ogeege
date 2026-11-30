package content

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type kesRepo struct {
	Repository
	year        *ExamYear
	codifier    *KesCodifier
	elements    []KesElement
	topics      []Topic
	kims        map[uuid.UUID]*KimNumber
	kimLinks    []KimTopic
	elementYear map[uuid.UUID]uuid.UUID
	createdTask *Task
	preset      *ImportPreset
}

func (r *kesRepo) GetExamYear(_ context.Context, _ db.Querier, id uuid.UUID) (*ExamYear, error) {
	if r.year == nil || r.year.ID != id {
		return nil, ErrNotFound
	}
	return r.year, nil
}

func (r *kesRepo) GetKesCodifier(_ context.Context, _ db.Querier, id uuid.UUID) (*KesCodifier, error) {
	if r.codifier == nil || r.codifier.ID != id {
		return nil, ErrNotFound
	}
	return r.codifier, nil
}

func (r *kesRepo) GetKesCodifierByExamYear(_ context.Context, _ db.Querier, examYearID uuid.UUID) (*KesCodifier, error) {
	if r.codifier == nil || r.codifier.ExamYearID != examYearID {
		return nil, ErrNotFound
	}
	return r.codifier, nil
}

func (r *kesRepo) CreateKesCodifier(_ context.Context, _ db.Querier, codifier *KesCodifier) error {
	r.codifier = codifier
	return nil
}

func (r *kesRepo) UpdateKesCodifier(_ context.Context, _ db.Querier, codifier *KesCodifier) error {
	r.codifier = codifier
	return nil
}

func (r *kesRepo) ListKesElements(_ context.Context, _ db.Querier, codifierID uuid.UUID, includeRemoved bool) ([]KesElement, error) {
	var result []KesElement
	for _, element := range r.elements {
		if element.CodifierID != codifierID {
			continue
		}
		if !includeRemoved && element.RemovedAt != nil {
			continue
		}
		result = append(result, element)
	}
	return result, nil
}

func (r *kesRepo) ListKesElementsByExamYear(_ context.Context, _ db.Querier, examYearID uuid.UUID) ([]KesElement, error) {
	if r.codifier == nil || r.codifier.ExamYearID != examYearID {
		return nil, nil
	}
	var result []KesElement
	for _, element := range r.elements {
		if element.RemovedAt == nil {
			result = append(result, element)
		}
	}
	return result, nil
}

func (r *kesRepo) GetKesElement(_ context.Context, _ db.Querier, id uuid.UUID) (*KesElement, error) {
	for index := range r.elements {
		if r.elements[index].ID == id {
			element := r.elements[index]
			return &element, nil
		}
	}
	return nil, ErrNotFound
}

func (r *kesRepo) GetKesElementByYearCode(_ context.Context, _ db.Querier, examYearID uuid.UUID, code string) (*KesElement, error) {
	if r.codifier == nil || r.codifier.ExamYearID != examYearID {
		return nil, ErrNotFound
	}
	for index := range r.elements {
		element := r.elements[index]
		if element.Code == code && element.RemovedAt == nil {
			return &element, nil
		}
	}
	return nil, ErrNotFound
}

func (r *kesRepo) GetKesElementForYear(_ context.Context, _ db.Querier, id, examYearID uuid.UUID) (*KesElement, error) {
	if r.elementYear[id] != examYearID {
		return nil, ErrNotFound
	}
	return r.GetKesElement(context.Background(), nil, id)
}

func (r *kesRepo) UpsertKesElements(_ context.Context, _ db.Querier, elements []KesElement) error {
	for _, element := range elements {
		found := false
		for index := range r.elements {
			if r.elements[index].Code != element.Code {
				continue
			}
			element.TopicID = r.elements[index].TopicID
			element.CreatedAt = r.elements[index].CreatedAt
			r.elements[index] = element
			found = true
			break
		}
		if !found {
			r.elements = append(r.elements, element)
		}
	}
	return nil
}

func (r *kesRepo) MarkKesElementsRemoved(_ context.Context, _ db.Querier, codifierID uuid.UUID, keepCodes []string, now time.Time) error {
	keep := make(map[string]struct{}, len(keepCodes))
	for _, code := range keepCodes {
		keep[code] = struct{}{}
	}
	for index := range r.elements {
		if r.elements[index].CodifierID != codifierID || r.elements[index].RemovedAt != nil {
			continue
		}
		if _, ok := keep[r.elements[index].Code]; ok {
			continue
		}
		removed := now
		r.elements[index].RemovedAt = &removed
		r.elements[index].Included = false
	}
	return nil
}

func (r *kesRepo) SetKesElementTopic(_ context.Context, _ db.Querier, elementID uuid.UUID, topicID *uuid.UUID, now time.Time) error {
	for index := range r.elements {
		if r.elements[index].ID == elementID {
			r.elements[index].TopicID = topicID
			r.elements[index].UpdatedAt = now
			return nil
		}
	}
	return ErrNotFound
}

func (r *kesRepo) GetTopic(_ context.Context, _ db.Querier, id uuid.UUID) (*Topic, error) {
	for index := range r.topics {
		if r.topics[index].ID == id {
			topic := r.topics[index]
			return &topic, nil
		}
	}
	return nil, ErrNotFound
}

func (r *kesRepo) ListTopics(_ context.Context, _ db.Querier, filter TopicFilter) ([]Topic, error) {
	var result []Topic
	for _, topic := range r.topics {
		if filter.ExamID != nil && topic.ExamID != *filter.ExamID {
			continue
		}
		result = append(result, topic)
	}
	return result, nil
}

func (r *kesRepo) GetImportPreset(_ context.Context, _ db.Querier, examID uuid.UUID) (*ImportPreset, error) {
	if r.preset == nil || r.preset.ExamID != examID {
		return nil, ErrNotFound
	}
	return r.preset, nil
}

func (r *kesRepo) GetKimNumber(_ context.Context, _ db.Querier, id uuid.UUID) (*KimNumber, error) {
	kim, ok := r.kims[id]
	if !ok {
		return nil, ErrNotFound
	}
	return kim, nil
}

func (r *kesRepo) GetKimTopic(_ context.Context, _ db.Querier, kimNumberID, topicID uuid.UUID) (*KimTopic, error) {
	for index := range r.kimLinks {
		if r.kimLinks[index].KimNumberID == kimNumberID && r.kimLinks[index].TopicID == topicID {
			link := r.kimLinks[index]
			return &link, nil
		}
	}
	return nil, ErrNotFound
}

func (r *kesRepo) CreateTask(_ context.Context, _ db.Querier, task *Task) error {
	r.createdTask = task
	return nil
}

func (r *kesRepo) ReplaceTaskOptions(context.Context, db.Querier, uuid.UUID, []TaskOption) error {
	return nil
}

type kesTestLoader struct {
	snapshot *KesSnapshot
	err      error
}

func (l *kesTestLoader) Load(context.Context, uuid.UUID) (*KesSnapshot, error) {
	if l.err != nil {
		return nil, l.err
	}
	copy := *l.snapshot
	return &copy, nil
}

func newKesService(repo *kesRepo, loader *kesTestLoader) *Service {
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
	service.SetKesLoader(loader)
	return service
}

func newKesFixture() (*kesRepo, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	codifierID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	boundElementID := uuid.Must(uuid.NewV7())

	repo := &kesRepo{
		year:     &ExamYear{ID: yearID, ExamID: examID},
		codifier: &KesCodifier{ID: codifierID, ExamYearID: yearID, Source: "bank"},
		elements: []KesElement{
			{ID: uuid.Must(uuid.NewV7()), CodifierID: codifierID, Code: "1", Title: "Числа"},
			{ID: boundElementID, CodifierID: codifierID, Code: "1.1", Title: "Натуральные", TopicID: &topicID},
			{ID: uuid.Must(uuid.NewV7()), CodifierID: codifierID, Code: "1.2", Title: "Дроби"},
		},
		topics: []Topic{
			{ID: topicID, ExamID: examID, Code: "1.1", Title: "Натуральные числа"},
			{ID: uuid.Must(uuid.NewV7()), ExamID: examID, Code: "1.3", Title: "Степени"},
		},
		elementYear: map[uuid.UUID]uuid.UUID{boundElementID: yearID},
	}

	return repo, yearID, codifierID, topicID, boundElementID
}

func kesSnapshotFixture() *KesSnapshot {
	return &KesSnapshot{
		Source:    "bank",
		SourceURL: "https://ege.fipi.ru/bank/index.php?proj=AC437B34557F88EA4115D2F374B0A07B",
		Nodes: []KesNode{{
			Code: "1", Title: "Числа", Included: true,
			Children: []KesNode{
				{Code: "1.1", Title: "Натуральные числа", Included: true},
				{Code: "1.3", Title: "Степени", Included: true},
			},
		}},
	}
}

func TestPreviewKesImport(t *testing.T) {
	repo, yearID, _, _, _ := newKesFixture()
	service := newKesService(repo, &kesTestLoader{snapshot: kesSnapshotFixture()})

	preview, err := service.PreviewKesImport(context.Background(), yearID)
	if err != nil {
		t.Fatalf("предпросмотр: %v", err)
	}
	if len(preview.Diff.Added) != 1 || preview.Diff.Added[0].Code != "1.3" {
		t.Fatalf("добавленные = %+v", preview.Diff.Added)
	}
	if len(preview.Diff.Removed) != 1 || preview.Diff.Removed[0].Code != "1.2" {
		t.Fatalf("удалённые = %+v", preview.Diff.Removed)
	}
	if len(preview.Diff.Renamed) != 1 || preview.Diff.Renamed[0].Code != "1.1" {
		t.Fatalf("переименованные = %+v", preview.Diff.Renamed)
	}
	if len(preview.Suggestions) != 1 || preview.Suggestions[0].ElementCode != "1.3" {
		t.Fatalf("предложения = %+v", preview.Suggestions)
	}
	if len(repo.elements) != 3 {
		t.Fatalf("предпросмотр изменил элементы: %d", len(repo.elements))
	}
}

func TestApplyKesImportHashConflict(t *testing.T) {
	repo, yearID, _, _, _ := newKesFixture()
	service := newKesService(repo, &kesTestLoader{snapshot: kesSnapshotFixture()})

	_, err := service.ApplyKesImport(context.Background(), yearID, []byte("bad"))
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("ожидался конфликт, получено %v", err)
	}
}

func TestApplyKesImportSoftDeletePreservesBinding(t *testing.T) {
	repo, yearID, codifierID, topicID, boundElementID := newKesFixture()
	snapshot := kesSnapshotFixture()
	service := newKesService(repo, &kesTestLoader{snapshot: snapshot})

	result, err := service.ApplyKesImport(context.Background(), yearID, snapshot.Hash())
	if err != nil {
		t.Fatalf("применить: %v", err)
	}
	if result.Added != 1 || result.Removed != 1 || result.Updated != 2 {
		t.Fatalf("результат = %+v", result)
	}
	if repo.codifier.SourceHash == nil {
		t.Fatal("хеш снимка не сохранён")
	}

	var bound *KesElement
	var removed *KesElement
	for index := range repo.elements {
		switch repo.elements[index].Code {
		case "1.1":
			bound = &repo.elements[index]
		case "1.2":
			removed = &repo.elements[index]
		}
	}
	if bound == nil || bound.TopicID == nil || *bound.TopicID != topicID {
		t.Fatalf("привязка потеряна: %+v", bound)
	}
	if bound.ID != boundElementID {
		t.Fatalf("идентификатор элемента изменился: %s", bound.ID)
	}
	if removed == nil || removed.RemovedAt == nil {
		t.Fatalf("элемент 1.2 не удалён мягко: %+v", removed)
	}
	if removed.TopicID != nil {
		t.Fatalf("удалённый элемент не должен получить тему: %+v", removed)
	}

	second := &KesSnapshot{Nodes: []KesNode{{
		Code: "1", Title: "Числа", Included: true,
		Children: []KesNode{{Code: "1.3", Title: "Степени", Included: true}},
	}}}
	service = newKesService(repo, &kesTestLoader{snapshot: second})
	if _, err := service.ApplyKesImport(context.Background(), yearID, second.Hash()); err != nil {
		t.Fatalf("повторно применить: %v", err)
	}
	for index := range repo.elements {
		if repo.elements[index].Code != "1.1" {
			continue
		}
		if repo.elements[index].RemovedAt == nil {
			t.Fatal("исчезнувший элемент не помечен удалённым")
		}
		if repo.elements[index].TopicID == nil || *repo.elements[index].TopicID != topicID {
			t.Fatal("привязка исчезнувшего элемента не сохранена")
		}
	}
	if repo.codifier.ExamYearID != yearID || repo.codifier.ID != codifierID {
		t.Fatalf("шапка снимка изменена неверно: %+v", repo.codifier)
	}
}

func TestBindKesElementTopic(t *testing.T) {
	repo, _, _, topicID, boundElementID := newKesFixture()
	service := newKesService(repo, &kesTestLoader{})

	element, err := service.BindKesElementTopic(context.Background(), boundElementID, nil)
	if err != nil {
		t.Fatalf("снять привязку: %v", err)
	}
	if element.TopicID != nil {
		t.Fatalf("привязка не снята: %+v", element.TopicID)
	}

	element, err = service.BindKesElementTopic(context.Background(), boundElementID, &topicID)
	if err != nil {
		t.Fatalf("привязать: %v", err)
	}
	if element.TopicID == nil || *element.TopicID != topicID {
		t.Fatalf("привязка = %+v", element.TopicID)
	}

	otherExam := uuid.Must(uuid.NewV7())
	foreignTopic := Topic{ID: uuid.Must(uuid.NewV7()), ExamID: otherExam, Code: "9", Title: "Чужая"}
	repo.topics = append(repo.topics, foreignTopic)
	if _, err := service.BindKesElementTopic(context.Background(), boundElementID, &foreignTopic.ID); err == nil {
		t.Fatal("ожидалась ошибка привязки к чужому треку")
	}
}

func TestImportTaskStoresKesElement(t *testing.T) {
	repo, yearID, _, _, boundElementID := newKesFixture()
	kimID := uuid.Must(uuid.NewV7())
	repo.kims = map[uuid.UUID]*KimNumber{
		kimID: {ID: kimID, ExamYearID: yearID, Number: 1, Part: 1, MaxPrimaryScore: 1},
	}
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	task, err := service.CreateTask(context.Background(), TaskInput{
		ExamYearID: yearID, KimNumberID: kimID, KesElementID: &boundElementID,
		Difficulty: DifficultyEasy, StatementMD: "Вычислите $1+1$",
		AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["2"]}`), Source: "seed",
	})
	if err != nil {
		t.Fatalf("создать задание: %v", err)
	}
	if task.KesElementID == nil || *task.KesElementID != boundElementID {
		t.Fatalf("ссылка на КЭС = %+v", task.KesElementID)
	}

	otherYearElement := uuid.Must(uuid.NewV7())
	repo.elementYear[otherYearElement] = uuid.Must(uuid.NewV7())
	_, err = service.CreateTask(context.Background(), TaskInput{
		ExamYearID: yearID, KimNumberID: kimID, KesElementID: &otherYearElement,
		Difficulty: DifficultyEasy, StatementMD: "Вычислите $2+2$",
		AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["4"]}`), Source: "seed",
	})
	if err == nil {
		t.Fatal("ожидалась ошибка несовпадения учебного года")
	}
}

func TestResolveKesElementID(t *testing.T) {
	repo, yearID, _, _, boundElementID := newKesFixture()
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	found, err := service.resolveKesElementID(context.Background(), yearID, []string{"9.9", "1.1"})
	if err != nil {
		t.Fatalf("найти элемент: %v", err)
	}
	if found == nil || *found != boundElementID {
		t.Fatalf("элемент = %v", found)
	}

	missing, err := service.resolveKesElementID(context.Background(), yearID, []string{"9.9"})
	if err != nil {
		t.Fatalf("найти отсутствующий элемент: %v", err)
	}
	if missing != nil {
		t.Fatalf("ожидался nil, получено %v", missing)
	}
}

func TestGetKesSnapshotImportAvailability(t *testing.T) {
	repo, yearID, _, _, _ := newKesFixture()
	service := newKesService(repo, &kesTestLoader{})

	view, err := service.GetKesSnapshot(context.Background(), yearID)
	if err != nil {
		t.Fatalf("прочитать снимок: %v", err)
	}
	if view.ImportAvailable || view.ImportUnavailableReason == "" {
		t.Fatalf("доступность импорта = %+v", view)
	}

	repo.preset = &ImportPreset{ExamID: repo.year.ExamID, ProjectGUID: "AC437B34557F88EA4115D2F374B0A07B"}
	view, err = service.GetKesSnapshot(context.Background(), yearID)
	if err != nil {
		t.Fatalf("прочитать снимок: %v", err)
	}
	if !view.ImportAvailable || view.ImportUnavailableReason != "" {
		t.Fatalf("доступность импорта = %+v", view)
	}
}

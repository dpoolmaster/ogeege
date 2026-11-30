package fipi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

func TestParseKesTree(t *testing.T) {
	raw, err := os.ReadFile("testdata/bank_index.html")
	if err != nil {
		t.Fatalf("прочитать фикстуру: %v", err)
	}

	snapshot, err := ParseKesTree("https://ege.fipi.ru", raw)
	if err != nil {
		t.Fatalf("разобрать дерево: %v", err)
	}
	if snapshot.Source != "bank" {
		t.Fatalf("источник = %q", snapshot.Source)
	}
	if !strings.Contains(snapshot.SourceURL, "proj=AC437B34557F88EA4115D2F374B0A07B") {
		t.Fatalf("адрес источника = %q", snapshot.SourceURL)
	}
	if len(snapshot.Nodes) != 7 {
		t.Fatalf("разделов = %d, ожидалось 7", len(snapshot.Nodes))
	}
	first := snapshot.Nodes[0]
	if first.Code != "1" || first.Title != "Числа и вычисления" {
		t.Fatalf("первый раздел = %+v", first)
	}
	if len(first.Children) < 9 {
		t.Fatalf("подкодов первого раздела = %d", len(first.Children))
	}
	last := snapshot.Nodes[len(snapshot.Nodes)-1]
	if last.Code != "7" || last.Title != "Геометрия" {
		t.Fatalf("последний раздел = %+v", last)
	}
	found := findKesNode(snapshot.Nodes, "7.5")
	if found == nil || found.Title != "Координаты и векторы" {
		t.Fatalf("элемент 7.5 = %+v", found)
	}
}

func TestParseKesTreeRequiresBlocks(t *testing.T) {
	_, err := ParseKesTree("https://ege.fipi.ru", []byte(`<html><body><div class="filter-title">Другое</div></body></html>`))
	if err == nil {
		t.Fatal("ожидалась ошибка об отсутствии блоков кодификатора")
	}
}

type fakeKesStore struct {
	year   *content.ExamYear
	preset *content.ImportPreset
}

func (s *fakeKesStore) GetExamYear(context.Context, uuid.UUID) (*content.ExamYear, error) {
	return s.year, nil
}

func (s *fakeKesStore) GetImportPreset(context.Context, uuid.UUID) (*content.ImportPreset, error) {
	if s.preset == nil {
		return nil, content.ErrNotFound
	}

	return s.preset, nil
}

func TestKesLoaderLoad(t *testing.T) {
	raw, err := os.ReadFile("testdata/bank_index.html")
	if err != nil {
		t.Fatalf("прочитать фикстуру: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(raw)
	}))
	defer server.Close()

	store := &fakeKesStore{
		year:   &content.ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: uuid.Must(uuid.NewV7())},
		preset: &content.ImportPreset{ProjectGUID: "AC437B34557F88EA4115D2F374B0A07B", SourceBank: content.ImportBankEGE},
	}
	loader := NewKesLoader(store, server.URL, "", "test", nil)
	snapshot, err := loader.Load(context.Background(), store.year.ID)
	if err != nil {
		t.Fatalf("загрузить дерево: %v", err)
	}
	if len(snapshot.Nodes) != 7 {
		t.Fatalf("разделов = %d", len(snapshot.Nodes))
	}
}

func TestKesLoaderRequiresProject(t *testing.T) {
	store := &fakeKesStore{year: &content.ExamYear{ID: uuid.Must(uuid.NewV7())}}
	loader := NewKesLoader(store, "https://ege.fipi.ru", "", "test", nil)
	_, err := loader.Load(context.Background(), store.year.ID)
	if err == nil || !strings.Contains(err.Error(), "проект банка") {
		t.Fatalf("ожидалась ошибка о проекте банка, получено %v", err)
	}
}

func findKesNode(nodes []content.KesNode, code string) *content.KesNode {
	for index := range nodes {
		if nodes[index].Code == code {
			return &nodes[index]
		}
		if found := findKesNode(nodes[index].Children, code); found != nil {
			return found
		}
	}

	return nil
}

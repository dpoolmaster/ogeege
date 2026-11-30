package content

import (
	"bytes"
	"testing"
	"time"
)

func TestKesSnapshotHash(t *testing.T) {
	snapshot := KesSnapshot{Nodes: []KesNode{{
		Code: "1", Title: "Числа", Included: true,
		Children: []KesNode{{Code: "1.1", Title: "Натуральные числа", Included: true}},
	}}}

	first := snapshot.Hash()
	if len(first) != 32 {
		t.Fatalf("длина хеша = %d", len(first))
	}
	if !bytes.Equal(first, snapshot.Hash()) {
		t.Fatal("хеш нестабилен")
	}

	changed := snapshot
	changed.Nodes = []KesNode{{
		Code: "1", Title: "Числа и вычисления", Included: true,
		Children: []KesNode{{Code: "1.1", Title: "Натуральные числа", Included: true}},
	}}
	if bytes.Equal(first, changed.Hash()) {
		t.Fatal("хеш не изменился после переименования")
	}
}

func TestDiffKes(t *testing.T) {
	existing := []KesElement{
		{Code: "1", Title: "Числа"},
		{Code: "1.1", Title: "Натуральные числа"},
		{Code: "1.2", Title: "Дроби"},
		{Code: "1.3", Title: "Проценты", RemovedAt: func() *time.Time { v := time.Now(); return &v }()},
	}
	snapshot := KesSnapshot{Nodes: []KesNode{{
		Code: "1", Title: "Числа", Included: true,
		Children: []KesNode{
			{Code: "1.1", Title: "Натуральные числа", Included: true},
			{Code: "1.4", Title: "Степени", Included: true},
		},
	}}}

	diff := DiffKes(existing, snapshot)
	if len(diff.Added) != 1 || diff.Added[0].Code != "1.4" {
		t.Fatalf("добавленные = %+v", diff.Added)
	}
	if len(diff.Removed) != 1 || diff.Removed[0].Code != "1.2" {
		t.Fatalf("удалённые = %+v", diff.Removed)
	}
	if len(diff.Renamed) != 0 {
		t.Fatalf("переименованные = %+v", diff.Renamed)
	}

	renamed := KesSnapshot{Nodes: []KesNode{{
		Code: "1", Title: "Числа", Included: true,
		Children: []KesNode{
			{Code: "1.1", Title: "Натуральные и целые числа", Included: true},
			{Code: "1.2", Title: "Дроби", Included: true},
		},
	}}}
	diff = DiffKes(existing, renamed)
	if len(diff.Renamed) != 1 || diff.Renamed[0].Code != "1.1" || diff.Renamed[0].PreviousTitle != "Натуральные числа" {
		t.Fatalf("переименованные = %+v", diff.Renamed)
	}
}

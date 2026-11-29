package fipi

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update", false, "обновить golden-файлы")

func TestParseList(t *testing.T) {
	raw, err := os.ReadFile("testdata/list.html")
	if err != nil {
		t.Fatalf("прочитать фикстуру: %v", err)
	}

	entries, err := ParseList("https://ege.fipi.ru/bank/", raw)
	if err != nil {
		t.Fatalf("разобрать список: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("записей = %d, ожидалось 2", len(entries))
	}

	first := entries[0]
	if first.GUID != "AC437B34557F88EA4115D2F374B0A07B" {
		t.Fatalf("GUID = %q", first.GUID)
	}
	if first.Number != 1 {
		t.Fatalf("номер = %d, ожидался 1", first.Number)
	}
	if first.AnswerType != "short" {
		t.Fatalf("тип ответа = %q, ожидался short", first.AnswerType)
	}
	if len(first.KESCodes) != 2 || first.KESCodes[0] != "1.1" {
		t.Fatalf("КЭС = %v", first.KESCodes)
	}
	if first.URL != "https://ege.fipi.ru/ege/bank/task.html?guid=AC437B34557F88EA4115D2F374B0A07B" {
		t.Fatalf("URL = %q", first.URL)
	}
	if entries[1].AnswerType != "extended" {
		t.Fatalf("тип ответа второго = %q", entries[1].AnswerType)
	}
}

func TestParseTaskGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/task.html")
	if err != nil {
		t.Fatalf("прочитать фикстуру: %v", err)
	}

	task, err := ParseTask("https://ege.fipi.ru/bank/", "https://ege.fipi.ru/bank/task.html?guid=AC437B34557F88EA4115D2F374B0A07B", raw)
	if err != nil {
		t.Fatalf("разобрать задание: %v", err)
	}
	if task.GUID != "AC437B34557F88EA4115D2F374B0A07B" {
		t.Fatalf("GUID = %q", task.GUID)
	}
	if task.AnswerType != "short" {
		t.Fatalf("тип ответа = %q", task.AnswerType)
	}
	if len(task.Images) != 1 || task.Images[0].URL != "https://ege.fipi.ru/images/scheme.png" {
		t.Fatalf("изображения = %+v", task.Images)
	}
	if !strings.Contains(task.StatementRaw, "m:math") {
		t.Fatalf("архив не содержит исходную разметку: %s", task.StatementRaw)
	}
	checkGolden(t, "testdata/task.golden", task.StatementMD)
}

func TestParseTaskFormulasGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/task_formulas.html")
	if err != nil {
		t.Fatalf("прочитать фикстуру: %v", err)
	}

	task, err := ParseTask("https://ege.fipi.ru/bank/", "https://ege.fipi.ru/bank/task.html?guid=DE0E276E497AB3784C3FC4CC20248DC0", raw)
	if err != nil {
		t.Fatalf("разобрать задание: %v", err)
	}
	checkGolden(t, "testdata/task_formulas.golden", task.StatementMD)
}

func checkGolden(t *testing.T, path, actual string) {
	t.Helper()
	if *updateGolden {
		if err := os.WriteFile(filepath.Clean(path), []byte(actual), 0o600); err != nil {
			t.Fatalf("записать golden: %v", err)
		}
		return
	}
	expected, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("прочитать golden: %v", err)
	}
	if strings.TrimSpace(string(expected)) != strings.TrimSpace(actual) {
		t.Fatalf("разбор не совпал с golden\nполучено:\n%s\nожидалось:\n%s", actual, expected)
	}
}

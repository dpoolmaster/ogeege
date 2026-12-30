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

func TestParseBankTaskUsesExplicitAnswerTypeParam(t *testing.T) {
	raw := []byte(`<div id="q166F42" class="qblock">
  <div class="cell_0"><p>Решите неравенство.</p></div>
</div>
<div id="i166F42">
  <div class="task-info-content">
    <table><tbody>
      <tr><td class="param-name">Тип ответа:</td><td>Краткий ответ</td></tr>
    </tbody></table>
    <p>Пояснение к заданиям с развёрнутым ответом.</p>
  </div>
</div>`)

	task, err := ParseTask("https://oge.fipi.ru", "https://oge.fipi.ru/bank/questions.php?qid=166F42", raw)
	if err != nil {
		t.Fatalf("разобрать задание: %v", err)
	}
	if task.AnswerType != "short" {
		t.Fatalf("тип ответа = %q, ожидался short", task.AnswerType)
	}
}

func TestParseBankTaskCollectsOptionImages(t *testing.T) {
	raw := []byte(`<div id="q123" class="qblock">
  <div class="cell_0"><p>Выберите верный вариант.</p></div>
  <table class="distractors-table">
    <tr class="active-distractor"><td><input value="1"></td><td><img src="/images/a.png" alt="A"></td></tr>
    <tr class="active-distractor"><td><input value="2"></td><td>Текст</td></tr>
  </table>
</div>`)

	task, err := ParseTask("https://oge.fipi.ru", "https://oge.fipi.ru/bank/questions.php?guid=ABC", raw)
	if err != nil {
		t.Fatalf("разобрать задание: %v", err)
	}
	if len(task.Images) != 1 || task.Images[0].URL != "https://oge.fipi.ru/images/a.png" {
		t.Fatalf("изображения = %+v", task.Images)
	}
	if len(task.Options) != 2 || task.Options[0].ContentMD != "![A](https://oge.fipi.ru/images/a.png)" {
		t.Fatalf("варианты = %+v", task.Options)
	}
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

func TestParseBankList(t *testing.T) {
	raw, err := os.ReadFile("testdata/bank_questions.html")
	if err != nil {
		t.Fatalf("прочитать фикстуру: %v", err)
	}

	entries, err := ParseList("https://oge.fipi.ru", raw)
	if err != nil {
		t.Fatalf("разобрать список: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("записей = %d, ожидалось 2", len(entries))
	}

	first := entries[0]
	if first.GUID != "00048BBEB81FA06F4CD9D713B8A500DE" {
		t.Fatalf("GUID = %q", first.GUID)
	}
	if first.ExternalID != "45B944" {
		t.Fatalf("внешний идентификатор = %q, ожидался 45B944", first.ExternalID)
	}
	if first.AnswerType != "choice" {
		t.Fatalf("тип ответа = %q, ожидался choice", first.AnswerType)
	}
	if len(first.KESCodes) != 1 || first.KESCodes[0] != "7" {
		t.Fatalf("КЭС = %v, ожидался [7]", first.KESCodes)
	}
	wantURL := "https://oge.fipi.ru/bank/questions.php?guid=00048BBEB81FA06F4CD9D713B8A500DE&pagesize=10&proj=DE0E276E497AB3784C3FC4CC20248DC0&qid=45B944&search=1"
	if first.URL != wantURL {
		t.Fatalf("URL = %q, ожидался %q", first.URL, wantURL)
	}
	if entries[1].AnswerType != "short" {
		t.Fatalf("тип ответа второго = %q, ожидался short", entries[1].AnswerType)
	}
}

func TestParseBankTask(t *testing.T) {
	raw, err := os.ReadFile("testdata/bank_questions.html")
	if err != nil {
		t.Fatalf("прочитать фикстуру: %v", err)
	}
	rawURL := "https://oge.fipi.ru/bank/questions.php?proj=DE0E276E497AB3784C3FC4CC20248DC0&qid=45B944"

	task, err := ParseTask("https://oge.fipi.ru", rawURL, raw)
	if err != nil {
		t.Fatalf("разобрать задание: %v", err)
	}
	if task.GUID != "00048BBEB81FA06F4CD9D713B8A500DE" {
		t.Fatalf("GUID = %q", task.GUID)
	}
	if task.ExternalID != "45B944" {
		t.Fatalf("внешний идентификатор = %q", task.ExternalID)
	}
	if task.AnswerType != "choice" {
		t.Fatalf("тип ответа = %q, ожидался choice", task.AnswerType)
	}
	if len(task.Options) != 2 {
		t.Fatalf("вариантов = %d, ожидалось 2", len(task.Options))
	}
	if task.Options[0].Label != "1" || task.Options[0].ContentMD == "" {
		t.Fatalf("первый вариант = %+v", task.Options[0])
	}
	if !strings.Contains(task.StatementMD, "истинным высказыванием") {
		t.Fatalf("условие = %q", task.StatementMD)
	}
}

func TestExtractQuestionCount(t *testing.T) {
	raw, err := os.ReadFile("testdata/bank_questions.html")
	if err != nil {
		t.Fatalf("прочитать фикстуру: %v", err)
	}
	count, ok := extractQuestionCount(raw)
	if !ok || count != 2 {
		t.Fatalf("количество = %d, ok = %v", count, ok)
	}
}

func TestExtractImagesFromShowPicture(t *testing.T) {
	raw := []byte(`<html><body><div class="task-content"><p>Условие</p><script>ShowPictureQ('docs/DE0E/questions/a.png');</script></div></body></html>`)
	doc, err := parseDocument(raw)
	if err != nil {
		t.Fatalf("разобрать HTML: %v", err)
	}
	images := extractImages("https://oge.fipi.ru", doc)
	if len(images) != 1 {
		t.Fatalf("изображений = %d, ожидалось 1", len(images))
	}
	want := "https://oge.fipi.ru/docs/DE0E/questions/a.png"
	if images[0].URL != want {
		t.Fatalf("URL изображения = %q, ожидался %q", images[0].URL, want)
	}
	if images[0].Alt != defaultImageAlt {
		t.Fatalf("описание изображения = %q, ожидалось %q", images[0].Alt, defaultImageAlt)
	}
}

func TestParseBankTaskFillsMissingImageAlt(t *testing.T) {
	raw := []byte(`<div id="q123" class="qblock">
  <div class="cell_0">
    <p>Выберите график.</p>
    <p><script language="javascript">ShowPictureQ('docs/DE0E/questions/a.png');</script></p>
    <p><img src="/images/b.png"></p>
    <p><img src="/images/c.png" title="График функции"></p>
  </div>
</div>`)

	task, err := ParseTask("https://oge.fipi.ru", "https://oge.fipi.ru/bank/questions.php?guid=ABC", raw)
	if err != nil {
		t.Fatalf("разобрать задание: %v", err)
	}
	if len(task.Images) != 3 {
		t.Fatalf("изображений = %d, ожидалось 3", len(task.Images))
	}
	for _, image := range task.Images {
		if strings.TrimSpace(image.Alt) == "" {
			t.Fatalf("у изображения %s пустой alt", image.URL)
		}
	}
	if task.Images[0].Alt != defaultImageAlt || task.Images[1].Alt != defaultImageAlt {
		t.Fatalf("описания по умолчанию = %+v", task.Images[:2])
	}
	if task.Images[2].Alt != "График функции" {
		t.Fatalf("описание из title = %q", task.Images[2].Alt)
	}
	if !strings.Contains(task.StatementMD, "!["+defaultImageAlt+"](") {
		t.Fatalf("условие без описания изображения: %q", task.StatementMD)
	}
}

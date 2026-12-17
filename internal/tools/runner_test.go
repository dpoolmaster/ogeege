package tools

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// sampleMetaPost — минимальный рисунок, который mpost 2.02 превращает в SVG.
const sampleMetaPost = `beginfig(1);
  u := 1cm;
  pair A, B, C;
  A := (0,0); B := (3u,0); C := (0,4u);
  draw A--B--C--cycle;
  label(btex $x^2+\sqrt{2}$ etex, 1.5u*up);
endfig;
end;
`

func TestMPostRender(t *testing.T) {
	path, err := exec.LookPath("mpost")
	if err != nil {
		t.Skip("mpost не установлен")
	}

	renderer := NewMPost(MPostOptions{Path: path, Timeout: 30 * time.Second})
	svg, err := renderer.Render(context.Background(), sampleMetaPost)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	text := string(svg)
	for _, want := range []string{"<svg", "viewBox"} {
		if !strings.Contains(text, want) {
			t.Errorf("результат не содержит %q:\n%s", want, text)
		}
	}
}

func TestMPostRenderInvalidSource(t *testing.T) {
	path, err := exec.LookPath("mpost")
	if err != nil {
		t.Skip("mpost не установлен")
	}

	renderer := NewMPost(MPostOptions{Path: path, Timeout: 10 * time.Second})
	_, err = renderer.Render(context.Background(), "beginfig(1); draw (0,0)--; endfig; end;")
	if !errors.Is(err, ErrRender) {
		t.Fatalf("ожидалась ошибка ErrRender, получено %v", err)
	}
	if strings.Contains(err.Error(), "/tmp") || strings.Contains(err.Error(), "/usr/share") {
		t.Fatalf("ошибка раскрывает внутренние пути: %v", err)
	}
}

func TestMPostRenderMissingBinary(t *testing.T) {
	renderer := NewMPost(MPostOptions{Path: "/nonexistent/mpost-binary", Timeout: time.Second})
	_, err := renderer.Render(context.Background(), sampleMetaPost)
	if !errors.Is(err, ErrRender) {
		t.Fatalf("ожидалась ошибка ErrRender, получено %v", err)
	}
	if !strings.Contains(err.Error(), "MetaPost") {
		t.Fatalf("ошибка не упоминает MetaPost: %v", err)
	}
}

func TestMPostRenderTimeout(t *testing.T) {
	path, err := exec.LookPath("mpost")
	if err != nil {
		t.Skip("mpost не установлен")
	}

	renderer := NewMPost(MPostOptions{Path: path, Timeout: 50 * time.Millisecond})
	// Пустой цикл без выхода из программы: без таймаута mpost не завершится.
	_, err = renderer.Render(context.Background(), "forever: endfor;\n")
	if !errors.Is(err, ErrRender) {
		t.Fatalf("ожидалась ошибка ErrRender, получено %v", err)
	}
	if !strings.Contains(err.Error(), "не завершился") {
		t.Fatalf("ошибка не описывает таймаут: %v", err)
	}
}

// TestMPostRenderEnlargesLabels проверяет, что прелюд умеренно увеличивает
// текстовые подписи: defaultscale = 1 в plain.mp даёт около 10pt, а в тексте
// задания такая подпись читается как мелкий шрифт. MetaPost выводит масштаб
// подписи отдельной группой matrix(2.1,...) вокруг text.
func TestMPostRenderEnlargesLabels(t *testing.T) {
	path, err := exec.LookPath("mpost")
	if err != nil {
		t.Skip("mpost не установлен")
	}

	source := `beginfig(1);
  z.A = (0,0); z.B = (3cm,0);
  draw z.A -- z.B;
  label.lft("A", z.A);
  setbounds currentpicture to (boundingbox currentpicture) enlarged (0.5cm);
endfig;
end;
`
	svg, err := NewMPost(MPostOptions{Path: path, Timeout: 30 * time.Second}).Render(context.Background(), source)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	if !strings.Contains(string(svg), "matrix(2.1") {
		t.Fatalf("подпись не увеличена:\n%s", svg)
	}
}

// TestMPostRenderEnlargesFormulaLabels проверяет, что подписи-формулы
// btex ... etex (например, $A_1$) увеличиваются вместе с обычными строками:
// plain.mp сам по себе масштабирует только строковые подписи.
func TestMPostRenderEnlargesFormulaLabels(t *testing.T) {
	path, err := exec.LookPath("mpost")
	if err != nil {
		t.Skip("mpost не установлен")
	}

	source := `beginfig(1);
  z.A = (0,0); z.B = (3cm,0);
  draw z.A -- z.B;
  label.rt(btex $A_1$ etex, z.B);
endfig;
end;
`
	svg, err := NewMPost(MPostOptions{Path: path, Timeout: 30 * time.Second}).Render(context.Background(), source)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	if !strings.Contains(string(svg), "matrix(2.1") {
		t.Fatalf("подпись-формула не увеличена:\n%s", svg)
	}
}

// TestMPostRenderRemovesTempDir проверяет, что каталог операции удаляется
// независимо от результата: в TMPDIR не остаётся каталогов mpost-*.
func TestMPostRenderRemovesTempDir(t *testing.T) {
	path, err := exec.LookPath("mpost")
	if err != nil {
		t.Skip("mpost не установлен")
	}

	tmpRoot := t.TempDir()
	t.Setenv("TMPDIR", tmpRoot)

	renderer := NewMPost(MPostOptions{Path: path, Timeout: 30 * time.Second})
	if _, err := renderer.Render(context.Background(), sampleMetaPost); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if _, err := renderer.Render(context.Background(), "beginfig(1); draw (0,0)--; endfig; end;"); err == nil {
		t.Fatal("ожидалась ошибка")
	}

	entries, err := os.ReadDir(tmpRoot)
	if err != nil {
		t.Fatalf("прочитать временный каталог: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "mpost-") {
			t.Fatalf("временный каталог %q не удалён", entry.Name())
		}
	}
}

func TestLimiterBuffer(t *testing.T) {
	buffer := &limitedBuffer{limit: 5}
	_, _ = buffer.Write([]byte("abcdefgh"))
	if got := buffer.tail(); got != "defgh" {
		t.Fatalf("хвост = %q", got)
	}

	empty := &limitedBuffer{limit: 5}
	if got := empty.tail(); got != "без описания" {
		t.Fatalf("пустой хвост = %q", got)
	}
}

func TestLimiterBufferDiagnostic(t *testing.T) {
	buffer := &limitedBuffer{limit: 1024}
	_, _ = buffer.Write([]byte("This is MetaPost\n(/tmp/mpost-1/run.mp\n! Emergency stop.\nTranscript written on run.log.\n"))

	got := buffer.diagnostic()
	if got != "! Emergency stop." {
		t.Fatalf("диагностика = %q", got)
	}
	if strings.Contains(got, "/tmp") {
		t.Fatalf("диагностика раскрывает путь: %q", got)
	}
}

package tools

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSVGRasterSize(t *testing.T) {
	tests := []struct {
		name      string
		svg       string
		wantW     int
		wantH     int
		wantError bool
	}{
		{
			name:  "width и height",
			svg:   `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="100"></svg>`,
			wantW: 1280, wantH: 640,
		},
		{
			name:  "единицы измерения width и height",
			svg:   `<svg xmlns="http://www.w3.org/2000/svg" width="300pt" height="150pt"></svg>`,
			wantW: 1280, wantH: 640,
		},
		{
			name:  "viewBox без размеров",
			svg:   `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 200"></svg>`,
			wantW: 640, wantH: 1280,
		},
		{
			name:  "viewBox с запятыми",
			svg:   `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0,0,400,100"></svg>`,
			wantW: 1280, wantH: 320,
		},
		{
			name:  "размеры по умолчанию",
			svg:   `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
			wantW: 1280, wantH: 1280,
		},
		{
			name:      "некорректный XML",
			svg:       `<svg`,
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			width, height, err := svgRasterSize([]byte(tt.svg))
			if tt.wantError {
				if err == nil {
					t.Fatal("ожидалась ошибка")
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if width != tt.wantW || height != tt.wantH {
				t.Fatalf("размер = %dx%d, ожидалось %dx%d", width, height, tt.wantW, tt.wantH)
			}
		})
	}
}

func writeFakeChromium(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "chromium")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatalf("записать подменный Chromium: %v", err)
	}

	return path
}

func TestChromiumRasterizeMissingBinary(t *testing.T) {
	rasterizer := NewChromium(ChromiumOptions{
		Path:    filepath.Join(t.TempDir(), "no-such-chromium"),
		Timeout: time.Second,
	})
	_, err := rasterizer.Rasterize(context.Background(), []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`))
	if err == nil {
		t.Fatal("ожидалась ошибка отсутствующего бинарника")
	}
	if !errors.Is(err, ErrRender) {
		t.Fatalf("ошибка = %v, ожидалась ErrRender", err)
	}
	if !strings.Contains(err.Error(), "Chromium") {
		t.Fatalf("ошибка не упоминает Chromium: %v", err)
	}
}

func TestChromiumRasterizeTimeout(t *testing.T) {
	path := writeFakeChromium(t, "sleep 5")
	rasterizer := NewChromium(ChromiumOptions{Path: path, Timeout: 50 * time.Millisecond})
	started := time.Now()
	_, err := rasterizer.Rasterize(context.Background(), []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`))
	if !errors.Is(err, ErrRenderAborted) {
		t.Fatalf("ошибка = %v, ожидалась ErrRenderAborted", err)
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("таймаут не прервал процесс: %s", elapsed)
	}
}

func TestChromiumRasterizeSuccessWithFakeProcess(t *testing.T) {
	var argsFile string
	argsScript := `printf '%s\n' "$@" > args.txt`
	pngScript := `printf '\211PNG\r\n\032\n%s' 'fake-png' > out.png`
	path := writeFakeChromium(t, argsScript+"\n"+pngScript)

	rasterizer := NewChromium(ChromiumOptions{Path: path, Timeout: time.Second})
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="200" height="100"></svg>`)
	result, err := rasterizer.Rasterize(context.Background(), svg)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !isPNG(result) || string(result) != "\x89PNG\r\n\x1a\nfake-png" {
		t.Fatalf("результат = %q", result)
	}

	// Подменный процесс записал аргументы в свой рабочий каталог; он удалён,
	// поэтому проверяем флаги через отдельный запуск со сценарием, который
	// копирует аргументы в постоянный файл.
	argsFile = filepath.Join(t.TempDir(), "args.txt")
	script := `printf '%s\n' "$@" > ` + argsFile + "\n" + pngScript
	path = writeFakeChromium(t, script)
	rasterizer = NewChromium(ChromiumOptions{Path: path, Timeout: time.Second})
	if _, err := rasterizer.Rasterize(context.Background(), svg); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("прочитать аргументы: %v", err)
	}
	args := string(raw)
	for _, want := range []string{
		"--headless=new", "--no-sandbox", "--disable-dev-shm-usage",
		"--default-background-color=FFFFFFFF", "--window-size=1280,640",
		"--screenshot=", "--user-data-dir=", "capture.html",
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("в аргументах Chromium нет %q: %s", want, args)
		}
	}
}

func TestChromiumRasterizeRejectsNonPNG(t *testing.T) {
	path := writeFakeChromium(t, `printf 'not-a-png' > out.png`)
	rasterizer := NewChromium(ChromiumOptions{Path: path, Timeout: time.Second})
	_, err := rasterizer.Rasterize(context.Background(), []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`))
	if !errors.Is(err, ErrRender) {
		t.Fatalf("ошибка = %v, ожидалась ErrRender", err)
	}
}

func TestChromiumRasterizeIntegration(t *testing.T) {
	path := os.Getenv("CHROME_PATH")
	if path == "" {
		for _, candidate := range []string{"chromium", "chromium-browser", "google-chrome"} {
			if found, err := exec.LookPath(candidate); err == nil {
				path = found
				break
			}
		}
	}
	if path == "" {
		t.Skip("Chromium не установлен")
	}

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="50"><rect width="100" height="50" fill="#ff0000"/></svg>`)
	rasterizer := NewChromium(ChromiumOptions{Path: path, Timeout: 30 * time.Second})
	result, err := rasterizer.Rasterize(context.Background(), svg)
	if err != nil {
		t.Fatalf("растеризация: %v", err)
	}
	if !isPNG(result) {
		t.Fatal("результат не PNG")
	}
	decoded, err := png.Decode(bytes.NewReader(result))
	if err != nil {
		t.Fatalf("декодировать PNG: %v", err)
	}
	if bounds := decoded.Bounds(); bounds.Dx() != 1280 || bounds.Dy() != 640 {
		t.Fatalf("размер PNG = %dx%d, ожидалось 1280x640", bounds.Dx(), bounds.Dy())
	}
}

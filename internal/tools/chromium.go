package tools

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// maxRasterSide — длинная сторона растеризованного PNG в пикселях.
	maxRasterSide = 1280
	// chromiumConcurrency — число одновременных запусков Chromium.
	chromiumConcurrency = 2
	rasterSVGName       = "in.svg"
	rasterHTMLName      = "capture.html"
	rasterOutputName    = "out.png"
)

// ChromiumOptions содержит настройки растеризации SVG через headless Chromium.
type ChromiumOptions struct {
	Path    string
	Timeout time.Duration
}

// Chromium растеризует SVG в PNG через headless Chromium.
type Chromium struct {
	path    string
	timeout time.Duration
	sem     chan struct{}
}

// NewChromium создаёт растеризатор SVG. Пустой путь означает chromium из PATH.
func NewChromium(opts ChromiumOptions) *Chromium {
	path := strings.TrimSpace(opts.Path)
	if path == "" {
		path = "chromium"
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	return &Chromium{
		path:    path,
		timeout: timeout,
		sem:     make(chan struct{}, chromiumConcurrency),
	}
}

// Rasterize строит PNG-изображение из SVG с белым фоном.
func (c *Chromium) Rasterize(ctx context.Context, svg []byte) ([]byte, error) {
	if len(svg) == 0 {
		return nil, fmt.Errorf("%w: пустой SVG", ErrRender)
	}
	width, height, err := svgRasterSize(svg)
	if err != nil {
		return nil, err
	}

	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %w: растеризация отменена", ErrRender, ErrRenderAborted)
	}

	dir, err := os.MkdirTemp("", "chromium-svg-*")
	if err != nil {
		return nil, fmt.Errorf("%w: создать временный каталог: %v", ErrRender, err)
	}
	defer func() {
		_ = os.RemoveAll(dir)
	}()

	profileDir := filepath.Join(dir, "profile")
	if err := os.Mkdir(profileDir, 0o700); err != nil {
		return nil, fmt.Errorf("%w: создать профиль Chromium: %v", ErrRender, err)
	}
	if err := os.WriteFile(filepath.Join(dir, rasterSVGName), svg, 0o600); err != nil {
		return nil, fmt.Errorf("%w: записать SVG: %v", ErrRender, err)
	}
	wrapper := fmt.Sprintf(`<!DOCTYPE html>
<html><head><meta charset="utf-8"><style>
html, body { margin: 0; padding: 0; width: %dpx; height: %dpx; overflow: hidden; background: #ffffff; }
img { display: block; width: %dpx; height: %dpx; margin: 0; padding: 0; border: 0; }
</style></head><body><img src="%s" alt=""></body></html>`,
		width, height, width, height, html.EscapeString(rasterSVGName))
	if err := os.WriteFile(filepath.Join(dir, rasterHTMLName), []byte(wrapper), 0o600); err != nil {
		return nil, fmt.Errorf("%w: записать HTML-обёртку: %v", ErrRender, err)
	}

	outputPath := filepath.Join(dir, rasterOutputName)
	runCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	args := []string{
		"--headless=new",
		"--no-sandbox",
		"--disable-gpu",
		"--disable-dev-shm-usage",
		"--hide-scrollbars",
		"--default-background-color=FFFFFFFF",
		"--allow-file-access-from-files",
		"--no-first-run",
		"--no-default-browser-check",
		"--user-data-dir=" + profileDir,
		fmt.Sprintf("--window-size=%d,%d", width, height),
		"--screenshot=" + outputPath,
		filepath.Join(dir, rasterHTMLName),
	}
	stderr := &limitedBuffer{limit: maxStderrBytes}
	cmd := exec.CommandContext(runCtx, c.path, args...)
	cmd.Dir = dir
	cmd.Stdout = stderr
	cmd.Stderr = stderr
	cmd.WaitDelay = waitDelay

	if err := cmd.Run(); err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: %w: Chromium не завершился за %s", ErrRender, ErrRenderAborted, c.timeout)
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, fmt.Errorf("%w: %w: запуск отменён", ErrRender, ErrRenderAborted)
		}
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("%w: не найден Chromium по пути %q", ErrRender, c.path)
		}
		return nil, fmt.Errorf("%w: Chromium завершился с ошибкой: %s", ErrRender, stderr.tail())
	}

	png, err := readRenderedPNG(outputPath)
	if err != nil {
		return nil, err
	}

	return png, nil
}

func readRenderedPNG(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("%w: Chromium не создал PNG", ErrRender)
	}
	if info.Size() <= 0 {
		return nil, fmt.Errorf("%w: Chromium создал пустой PNG", ErrRender)
	}
	if info.Size() > maxRenderBytes {
		return nil, fmt.Errorf("%w: PNG больше %d байт", ErrRender, maxRenderBytes)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w: прочитать PNG: %v", ErrRender, err)
	}
	if !isPNG(data) {
		return nil, fmt.Errorf("%w: Chromium вернул не PNG", ErrRender)
	}

	return data, nil
}

func isPNG(data []byte) bool {
	signature := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

	return len(data) >= len(signature) && bytes.Equal(data[:len(signature)], signature)
}

// svgRasterSize вычисляет размер окна по width/height или viewBox SVG:
// длинная сторона масштабируется до maxRasterSide с сохранением пропорций.
func svgRasterSize(svg []byte) (int, int, error) {
	width, height, err := svgIntrinsicSize(svg)
	if err != nil {
		return 0, 0, err
	}
	if width <= 0 || height <= 0 {
		width, height = maxRasterSide, maxRasterSide
	}
	longest := math.Max(width, height)
	scale := float64(maxRasterSide) / longest
	targetWidth := int(math.Round(width * scale))
	targetHeight := int(math.Round(height * scale))
	if targetWidth < 1 {
		targetWidth = 1
	}
	if targetHeight < 1 {
		targetHeight = 1
	}

	return targetWidth, targetHeight, nil
}

func svgIntrinsicSize(svg []byte) (float64, float64, error) {
	decoder := xml.NewDecoder(bytes.NewReader(svg))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return 0, 0, fmt.Errorf("%w: в SVG нет корневого элемента", ErrRender)
		}
		if err != nil {
			return 0, 0, fmt.Errorf("%w: разобрать SVG: %v", ErrRender, err)
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if !strings.EqualFold(start.Name.Local, "svg") {
			continue
		}
		var width, height float64
		var viewBox string
		for _, attr := range start.Attr {
			switch strings.ToLower(attr.Name.Local) {
			case "width":
				if parsed, ok := parseSVGLength(attr.Value); ok {
					width = parsed
				}
			case "height":
				if parsed, ok := parseSVGLength(attr.Value); ok {
					height = parsed
				}
			case "viewbox":
				viewBox = attr.Value
			}
		}
		if width > 0 && height > 0 {
			return width, height, nil
		}
		if vw, vh, ok := parseViewBox(viewBox); ok {
			return vw, vh, nil
		}

		return 0, 0, nil
	}
}

func parseSVGLength(value string) (float64, bool) {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasSuffix(value, "%") {
		return 0, false
	}
	end := 0
	for end < len(value) {
		ch := value[end]
		if (ch >= '0' && ch <= '9') || ch == '.' || ch == '+' || ch == '-' || ch == 'e' || ch == 'E' {
			end++
			continue
		}
		break
	}
	if end == 0 {
		return 0, false
	}
	parsed, err := strconv.ParseFloat(value[:end], 64)
	if err != nil || parsed <= 0 {
		return 0, false
	}

	return parsed, true
}

func parseViewBox(value string) (float64, float64, bool) {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		return r == ' ' || r == ',' || r == '\t' || r == '\n' || r == '\r'
	})
	if len(fields) != 4 {
		return 0, 0, false
	}
	width, errW := strconv.ParseFloat(fields[2], 64)
	height, errH := strconv.ParseFloat(fields[3], 64)
	if errW != nil || errH != nil || width <= 0 || height <= 0 {
		return 0, 0, false
	}

	return width, height, true
}

package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	// maxRenderBytes повторяет лимит загружаемого изображения: рисунок
	// крупнее не имеет смысла в тексте задания.
	maxRenderBytes int64 = 5 << 20
	// maxStderrBytes ограничивает хвост вывода mpost в сообщении об ошибке.
	maxStderrBytes = 2048
	// waitDelay ограничивает ожидание потомков mpost после отмены контекста.
	waitDelay  = 2 * time.Second
	sourceName = "body.mp"
	runnerName = "run.mp"
	outputName = "run.svg"
)

// runPreamble включает SVG и фиксированное имя результата.
//
// Без filenametemplate MetaPost создаёт файл figure.1 независимо от
// outputformat, поэтому оба оператора обязательны. prologues := 3 заставляет
// MetaPost выводить все глифы (и строки, и btex ... etex) контурами в
// <defs>/<use>: запись текста байтами шрифта ломает UTF-8, а не-ASCII глифы
// формул без этого режима теряются.
const runPreamble = `outputformat := "svg";
filenametemplate "%j.svg";
prologues := 3;

% defaultscale = 1 в plain.mp даёт подпись около 10pt на рисунок шириной
% несколько сантиметров: в тексте задания она читается как мелкий шрифт.
% Масштаб 2.1 (примерно 70% от прежнего увеличения втрое) делает подписи
% (label, dotlabel) умеренно крупнее, не перегружая рисунок, и не меняет
% его геометрию.
defaultscale := 2.1;

% plain.mp масштабирует defaultscale только строковые подписи, а готовые
% картинки TeX из btex ... etex (например, $A_1$) оставляет в кегле 10pt.
% Поэтому подписи с индексами выглядели заметно мельче обычных букв.
% Повторяем thelabel из plain.mp, масштабируя и картинки формул.
vardef thelabel@#(expr s,z) =
  save p; picture p;
  if picture s: p = s scaled defaultscale
  else: p = s infont defaultfont scaled defaultscale
  fi;
  p shifted (z + labeloffset*laboff@# -
     (labxf@#*lrcorner p + labyf@#*ulcorner p
       + (1-labxf@#-labyf@#)*llcorner p
     )
  )
enddef;

% TeX Live ставит MetaPost без mpboxes, поэтому операторов setbounds,
% boundingbox и enlarged в plain.mp нет: модель их использует, и mpost
% отвечает Improper 'clip'. Объявления повторяют mpboxes и plain.mp, чтобы
% такой код рисовался, а не отвергался.
vardef boundingbox primary p = bbox p enddef;
primarydef p enlarged d =
  (llcorner p - (d,d)) -- (lrcorner p + (d,-d)) --
  (urcorner p + (d,d)) -- (ulcorner p + (-d,d)) -- cycle
enddef;

input body.mp;
`

// latexPreamble подключает кириллицу и формулы в btex ... etex.
//
// mpost не наследует verbatimtex из run.mp в body.mpx, поэтому преамбула
// должна находиться в файле, где встречается btex, — перед кодом модели.
// \nofiles убирает побочные .aux/.log, а \pagestyle{empty} — номера страниц.
// Закрывающий \end{document} в обвязку mpx добавляется сам.
const latexPreamble = `verbatimtex
\documentclass{article}
\usepackage[T2A]{fontenc}
\usepackage[utf8]{inputenc}
\usepackage[russian]{babel}
\usepackage{amsmath}
\nofiles
\pagestyle{empty}
\begin{document}
etex
`

// Renderer запускает MetaPost и возвращает готовый SVG.
type Renderer interface {
	Render(ctx context.Context, source string) ([]byte, error)
}

// MPostOptions содержит настройки запуска MetaPost.
type MPostOptions struct {
	Path    string
	Timeout time.Duration
}

// MPost рисует SVG во временном каталоге на операцию.
type MPost struct {
	path    string
	timeout time.Duration
}

// NewMPost создаёт раннер MetaPost. Пустой путь означает команду из PATH.
func NewMPost(opts MPostOptions) *MPost {
	path := strings.TrimSpace(opts.Path)
	if path == "" {
		path = "mpost"
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	return &MPost{path: path, timeout: timeout}
}

// Render запускает mpost на исходном коде и возвращает SVG.
//
// Временный каталог создаётся на операцию и удаляется при любом исходе:
// рабочий каталог сервера не затрагивается, параллельные запросы не
// сталкиваются по именам файлов.
func (m *MPost) Render(ctx context.Context, source string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "mpost-*")
	if err != nil {
		return nil, fmt.Errorf("%w: создать временный каталог: %v", ErrRender, err)
	}
	defer func() {
		_ = os.RemoveAll(dir)
	}()

	if err := os.WriteFile(filepath.Join(dir, sourceName), []byte(latexPreamble+source), 0o600); err != nil {
		return nil, fmt.Errorf("%w: записать исходный код: %v", ErrRender, err)
	}
	if err := os.WriteFile(filepath.Join(dir, runnerName), []byte(runPreamble), 0o600); err != nil {
		return nil, fmt.Errorf("%w: записать прелюд MetaPost: %v", ErrRender, err)
	}

	runCtx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()

	stderr := &limitedBuffer{limit: maxStderrBytes}
	cmd := exec.CommandContext(runCtx, m.path, "--tex=latex", runnerName)
	cmd.Dir = dir
	// mpost печатает диагностику в stdout, а ошибки запуска (нет бинарника,
	// нет прав) — в stderr; в сообщение попадает хвост обоих потоков.
	cmd.Stdout = stderr
	cmd.Stderr = stderr
	cmd.WaitDelay = waitDelay

	if err := cmd.Run(); err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: %w: MetaPost не завершился за %s", ErrRender, ErrRenderAborted, m.timeout)
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, fmt.Errorf("%w: %w: запуск отменён", ErrRender, ErrRenderAborted)
		}
		return nil, fmt.Errorf("%w: MetaPost завершился с ошибкой: %s", ErrRender, stderr.diagnostic())
	}

	svg, err := readRendered(filepath.Join(dir, outputName))
	if err != nil {
		return nil, err
	}

	return svg, nil
}

// readRendered читает результат и проверяет его размер.
func readRendered(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("%w: MetaPost не создал файл рисунка", ErrRender)
	}
	if info.Size() <= 0 {
		return nil, fmt.Errorf("%w: MetaPost создал пустой файл рисунка", ErrRender)
	}
	if info.Size() > maxRenderBytes {
		return nil, fmt.Errorf("%w: рисунок больше %d байт", ErrRender, maxRenderBytes)
	}

	svg, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w: прочитать файл рисунка: %v", ErrRender, err)
	}

	return svg, nil
}

// limitedBuffer хранит только последние байты вывода.
//
// Полный stderr mpost содержит абсолютные пути временного каталога и
// установки TeX; в сообщении об ошибке остаётся только хвост.
type limitedBuffer struct {
	limit int
	data  bytes.Buffer
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	written := len(p)
	b.data.Write(p)
	if b.data.Len() > b.limit {
		rest := b.data.Bytes()[b.data.Len()-b.limit:]
		tail := append([]byte(nil), rest...)
		b.data.Reset()
		b.data.Write(tail)
	}

	return written, nil
}

func (b *limitedBuffer) tail() string {
	text := strings.TrimSpace(b.data.String())
	if text == "" {
		return "без описания"
	}

	return text
}

// diagnostic возвращает строки ошибок mpost без служебной обвязки.
//
// mpost начинает сообщение об ошибке строкой с «!». Обвязка до неё содержит
// абсолютные пути временного каталога и установки TeX, поэтому в ответ
// пользователю они не попадают.
func (b *limitedBuffer) diagnostic() string {
	lines := strings.Split(b.data.String(), "\n")
	errors := make([]string, 0, 2)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "!") {
			continue
		}
		errors = append(errors, trimmed)
		if len(errors) == 2 {
			break
		}
	}

	if len(errors) > 0 {
		return strings.Join(errors, " ")
	}

	return b.tail()
}

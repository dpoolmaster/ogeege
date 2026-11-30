package fipi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"oge-ege/internal/content"
)

const kesSourceBank = "bank"

// ParseKesTree разбирает страницу открытого банка в дерево кодификатора.
func ParseKesTree(baseURL string, raw []byte) (*content.KesSnapshot, error) {
	doc, err := parseDocument(raw)
	if err != nil {
		return nil, err
	}

	sectionsTitle := findFilterTitle(doc, "Разделы КЭС")
	if sectionsTitle == nil {
		return nil, errors.New("источник не содержит блок «Разделы КЭС»")
	}
	themesTitle := findFilterTitle(doc, "Темы КЭС")
	if themesTitle == nil {
		return nil, errors.New("источник не содержит блок «Темы КЭС»")
	}

	sections := parseKesSections(nextElementSibling(sectionsTitle))
	if len(sections) == 0 {
		return nil, errors.New("источник не содержит разделов кодификатора")
	}
	themes := parseKesThemes(nextElementSibling(themesTitle))
	if len(themes) == 0 {
		return nil, errors.New("источник не содержит тем кодификатора")
	}

	nodes := mergeKesTree(sections, themes)
	if len(nodes) == 0 {
		return nil, errors.New("источник не содержит элементов кодификатора")
	}

	snapshot := &content.KesSnapshot{
		Source:    kesSourceBank,
		SourceURL: bankIndexURL(baseURL, extractBankProj(doc, raw)),
		Nodes:     nodes,
	}

	return snapshot, nil
}

// KesPresetStore даёт учебный год и сохранённые настройки источника.
type KesPresetStore interface {
	GetExamYear(ctx context.Context, id uuid.UUID) (*content.ExamYear, error)
	GetImportPreset(ctx context.Context, examYearID uuid.UUID) (*content.ImportPreset, error)
}

// KesLoader загружает дерево кодификатора из открытого банка.
type KesLoader struct {
	store     KesPresetStore
	egeURL    string
	ogeURL    string
	userAgent string
	logger    *slog.Logger
}

// NewKesLoader создаёт загрузчик кодификатора.
func NewKesLoader(store KesPresetStore, egeURL, ogeURL, userAgent string, logger *slog.Logger) *KesLoader {
	return &KesLoader{store: store, egeURL: egeURL, ogeURL: ogeURL, userAgent: userAgent, logger: logger}
}

// Load получает и разбирает дерево кодификатора учебного года.
func (l *KesLoader) Load(ctx context.Context, examYearID uuid.UUID) (*content.KesSnapshot, error) {
	if _, err := l.store.GetExamYear(ctx, examYearID); err != nil {
		return nil, fmt.Errorf("прочитать учебный год: %w", err)
	}
	preset, err := l.store.GetImportPreset(ctx, examYearID)
	if errors.Is(err, content.ErrNotFound) {
		return nil, fmt.Errorf("%w: укажите проект банка в настройках импорта трека", content.ErrKesConfig)
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать настройки импорта: %w", err)
	}
	if strings.TrimSpace(preset.ProjectGUID) == "" {
		return nil, fmt.Errorf("%w: укажите проект банка в настройках импорта трека", content.ErrKesConfig)
	}

	baseURL := BankBaseURL(preset.SourceBank, l.egeURL, l.ogeURL)
	client := NewClient(Options{
		BaseURL:     baseURL,
		UserAgent:   l.userAgent,
		MinInterval: time.Second,
		MaxAttempts: 3,
		Timeout:     30 * time.Second,
		Logger:      l.logger,
	})
	raw, err := client.Get(ctx, bankIndexURL(baseURL, preset.ProjectGUID))
	if err != nil {
		return nil, fmt.Errorf("%w: загрузить кодификатор из банка: %v", content.ErrKesSource, err)
	}
	snapshot, err := ParseKesTree(baseURL, raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", content.ErrKesSource, err)
	}

	return snapshot, nil
}

func findFilterTitle(root *html.Node, title string) *html.Node {
	var found *html.Node
	walk(root, func(node *html.Node) {
		if found != nil || node.Type != html.ElementNode {
			return
		}
		if !hasClass(node, "filter-title") {
			return
		}
		if strings.TrimSpace(textContent(node)) == title {
			found = node
		}
	})

	return found
}

func nextElementSibling(node *html.Node) *html.Node {
	if node == nil {
		return nil
	}
	for sibling := node.NextSibling; sibling != nil; sibling = sibling.NextSibling {
		if sibling.Type == html.ElementNode {
			return sibling
		}
	}

	return nil
}

func parseKesSections(root *html.Node) []content.KesNode {
	if root == nil {
		return nil
	}
	var nodes []content.KesNode
	walk(root, func(node *html.Node) {
		if node.Type != html.ElementNode || node.Data != "input" {
			return
		}
		if attrValue(node, "name") != "theme" {
			return
		}
		code := strings.TrimSpace(attrValue(node, "value"))
		if code == "" {
			return
		}
		title := kesLabelTitle(node, code)
		if title == "" {
			return
		}
		nodes = append(nodes, content.KesNode{Code: code, Title: title, Included: true})
	})

	return nodes
}

func parseKesThemes(root *html.Node) []content.KesNode {
	if root == nil {
		return nil
	}
	list := findByClass(root, "dropdown-menu")
	if list == nil {
		return nil
	}

	var nodes []content.KesNode
	for item := list.FirstChild; item != nil; item = item.NextSibling {
		if item.Type != html.ElementNode || item.Data != "li" {
			continue
		}
		if hasClass(item, "dropdown-header") {
			code, title := splitKesLabel(textContent(item))
			if code != "" && title != "" {
				nodes = append(nodes, content.KesNode{Code: code, Title: title, Included: true})
			}
			continue
		}
		input := findFirst(item, "input")
		if input == nil || attrValue(input, "name") != "theme" {
			continue
		}
		code := strings.TrimSpace(attrValue(input, "value"))
		if code == "" {
			continue
		}
		title := kesLabelTitle(input, code)
		if title == "" {
			continue
		}
		nodes = append(nodes, content.KesNode{Code: code, Title: title, Included: true})
	}

	return nodes
}

func mergeKesTree(sections, themes []content.KesNode) []content.KesNode {
	byCode := make(map[string]*content.KesNode, len(sections))
	roots := make([]content.KesNode, 0, len(sections))
	for _, section := range sections {
		node := section
		byCode[node.Code] = &node
		roots = append(roots, node)
	}

	for _, theme := range themes {
		if existing, ok := byCode[theme.Code]; ok {
			existing.Title = theme.Title
			continue
		}
		parentCode := kesParentCode(theme.Code)
		if parent, ok := byCode[parentCode]; ok && parentCode != theme.Code {
			parent.Children = append(parent.Children, theme)
			continue
		}
		node := theme
		byCode[node.Code] = &node
		roots = append(roots, node)
	}

	result := make([]content.KesNode, 0, len(roots))
	seen := make(map[string]struct{}, len(roots))
	for _, root := range roots {
		if _, ok := seen[root.Code]; ok {
			continue
		}
		seen[root.Code] = struct{}{}
		result = append(result, *byCode[root.Code])
	}

	return result
}

func kesParentCode(code string) string {
	if index := strings.LastIndex(code, "."); index > 0 {
		return code[:index]
	}

	return ""
}

func kesLabelTitle(input *html.Node, code string) string {
	label := input.Parent
	if label == nil || label.Type != html.ElementNode || label.Data != "label" {
		return ""
	}
	text := strings.TrimSpace(textContent(label))
	if strings.HasPrefix(text, code) {
		text = strings.TrimSpace(strings.TrimPrefix(text, code))
	}

	return text
}

func splitKesLabel(value string) (string, string) {
	fields := strings.Fields(strings.TrimSpace(value))
	if len(fields) == 0 {
		return "", ""
	}
	code := fields[0]
	if !strings.ContainsAny(code, "0123456789") {
		return "", ""
	}
	title := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(value), code))

	return code, title
}

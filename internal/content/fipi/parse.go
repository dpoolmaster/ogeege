package fipi

import (
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/markdown"
)

var (
	guidPattern = regexp.MustCompile(`(?i)(?:guid=)?([0-9a-f]{32})`)
	kesPattern  = regexp.MustCompile(`\b\d+\.\d+(?:\.\d+)?\b`)
	numberRegex = regexp.MustCompile(`(?i)задание\s*(\d+)`)
)

// ListEntry — запись страницы списка заданий.
type ListEntry struct {
	GUID       string
	ExternalID string
	Number     int
	URL        string
	KESCodes   []string
	AnswerType string
}

// ParsedTask — разобранная страница задания.
type ParsedTask struct {
	GUID         string
	ExternalID   string
	URL          string
	Number       int
	KESCodes     []string
	AnswerType   string
	Difficulty   content.Difficulty
	StatementMD  string
	StatementRaw string
	Images       []content.ImportImage
	Options      []content.ImportOption
}

// ParseList разбирает страницу списка заданий.
func ParseList(baseURL string, raw []byte) ([]ListEntry, error) {
	doc, err := parseDocument(raw)
	if err != nil {
		return nil, err
	}

	if blocks := bankQBlocks(doc); len(blocks) > 0 {
		return parseBankList(doc, baseURL, blocks, extractBankProj(doc, raw))
	}

	seen := make(map[string]struct{})
	var entries []ListEntry
	walk(doc, func(node *html.Node) {
		if node.Type != html.ElementNode || node.Data != "a" {
			return
		}
		href := attrValue(node, "href")
		guid := extractGUID(href)
		if guid == "" {
			guid = extractGUID(textContent(node))
		}
		if guid == "" {
			return
		}
		if _, ok := seen[guid]; ok {
			return
		}
		seen[guid] = struct{}{}

		container := nearestTaskContainer(node)
		entry := ListEntry{
			GUID:       guid,
			ExternalID: guid,
			URL:        resolveURL(baseURL, href),
			Number:     extractNumber(container),
			KESCodes:   extractKES(container),
			AnswerType: extractAnswerType(container),
		}
		entries = append(entries, entry)
	})
	if err := walkErr(doc); err != nil {
		return nil, err
	}

	return entries, nil
}

func parseBankList(doc *html.Node, baseURL string, blocks []*html.Node, proj string) ([]ListEntry, error) {
	seen := make(map[string]struct{})
	entries := make([]ListEntry, 0, len(blocks))
	for _, block := range blocks {
		info := bankTaskInfo(doc, block)
		guid := findInputValue(block, "guid")
		number := bankTaskNumber(info)
		externalID := number
		if externalID == "" {
			externalID = guid
		}
		if externalID == "" {
			continue
		}
		if _, ok := seen[externalID]; ok {
			continue
		}
		seen[externalID] = struct{}{}
		entries = append(entries, ListEntry{
			GUID:       guid,
			ExternalID: externalID,
			URL:        bankTaskURL(baseURL, proj, number, guid),
			KESCodes:   bankKES(bankParam(info, "КЭС")),
			AnswerType: extractBankAnswerType(info),
		})
	}
	if err := walkErr(doc); err != nil {
		return nil, err
	}

	return entries, nil
}

// ParseTask разбирает страницу отдельного задания.
func ParseTask(baseURL, rawURL string, raw []byte) (*ParsedTask, error) {
	doc, err := parseDocument(raw)
	if err != nil {
		return nil, err
	}

	if block := bankQBlock(doc); block != nil {
		return parseBankTask(doc, block, baseURL, rawURL)
	}

	statement := findStatementNode(doc)
	if statement == nil {
		return nil, fmt.Errorf("не удалось найти условие задания")
	}

	statementMD, err := renderStatement(statement, baseURL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(statementMD) == "" {
		return nil, fmt.Errorf("условие задания пустое")
	}
	if err := markdown.ValidateFormulas(statementMD); err != nil {
		return nil, fmt.Errorf("проверить формулы условия: %w", err)
	}

	rawHTML, err := outerHTML(statement)
	if err != nil {
		return nil, err
	}

	task := &ParsedTask{
		GUID:         extractGUID(rawURL),
		ExternalID:   extractGUID(rawURL),
		URL:          rawURL,
		Number:       extractNumber(doc),
		KESCodes:     extractKES(doc),
		AnswerType:   extractAnswerType(doc),
		Difficulty:   extractDifficulty(doc),
		StatementMD:  statementMD,
		StatementRaw: rawHTML,
		Images:       extractImages(baseURL, statement),
		Options:      extractOptions(statement),
	}
	if task.GUID == "" {
		task.GUID = extractGUID(textContent(doc))
		task.ExternalID = task.GUID
	}
	if task.ExternalID == "" {
		task.ExternalID = rawURL
	}

	return task, nil
}

func parseBankTask(doc, block *html.Node, baseURL, rawURL string) (*ParsedTask, error) {
	statement := findByClass(block, "cell_0")
	if statement == nil {
		return nil, fmt.Errorf("не удалось найти условие задания")
	}

	statementMD, err := renderStatement(statement, baseURL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(statementMD) == "" {
		return nil, fmt.Errorf("условие задания пустое")
	}
	if err := markdown.ValidateFormulas(statementMD); err != nil {
		return nil, fmt.Errorf("проверить формулы условия: %w", err)
	}

	rawHTML, err := outerHTML(statement)
	if err != nil {
		return nil, err
	}

	info := bankTaskInfo(doc, block)
	guid := findInputValue(block, "guid")
	externalID := bankTaskNumber(info)
	if externalID == "" {
		externalID = guid
	}
	if externalID == "" {
		externalID = rawURL
	}

	// Варианты ответа лежат вне условия, поэтому их изображения нужно собрать
	// отдельно — иначе они останутся внешними ссылками и не попадут в хранилище.
	images := extractImages(baseURL, statement)
	if table := findByClass(block, "distractors-table"); table != nil {
		images = mergeImages(images, extractImages(baseURL, table))
	}

	return &ParsedTask{
		GUID:         guid,
		ExternalID:   externalID,
		URL:          rawURL,
		KESCodes:     bankKES(bankParam(info, "КЭС")),
		AnswerType:   extractBankAnswerType(info),
		StatementMD:  statementMD,
		StatementRaw: rawHTML,
		Images:       images,
		Options:      bankOptions(block, baseURL),
	}, nil
}

func mergeImages(images, extra []content.ImportImage) []content.ImportImage {
	seen := make(map[string]struct{}, len(images))
	for _, image := range images {
		seen[image.URL] = struct{}{}
	}
	for _, image := range extra {
		if _, ok := seen[image.URL]; ok {
			continue
		}
		seen[image.URL] = struct{}{}
		images = append(images, image)
	}

	return images
}

func parseDocument(raw []byte) (*html.Node, error) {
	doc, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("разобрать HTML источника: %w", err)
	}

	return doc, nil
}

func walk(node *html.Node, fn func(*html.Node)) {
	fn(node)
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		walk(child, fn)
	}
}

func walkErr(node *html.Node) error {
	if node.Type == html.ErrorNode {
		return fmt.Errorf("ошибка разбора HTML: %s", node.Data)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := walkErr(child); err != nil {
			return err
		}
	}

	return nil
}

func findStatementNode(doc *html.Node) *html.Node {
	for _, candidate := range []string{"statement", "task-text", "task-content", "task-body", "task__statement", "task-statement"} {
		if node := findByClass(doc, candidate); node != nil {
			return node
		}
	}
	if node := findByID(doc, "task"); node != nil {
		return node
	}
	if node := findByID(doc, "statement"); node != nil {
		return node
	}

	return findFirst(doc, "body")
}

func nearestTaskContainer(node *html.Node) *html.Node {
	for current := node.Parent; current != nil; current = current.Parent {
		if current.Type != html.ElementNode {
			continue
		}
		class := strings.ToLower(attrValue(current, "class"))
		if strings.Contains(class, "task") || strings.Contains(class, "item") {
			return current
		}
		if current.Data == "body" {
			break
		}
	}

	return node.Parent
}

func findByClass(root *html.Node, substrings ...string) *html.Node {
	var found *html.Node
	walk(root, func(node *html.Node) {
		if found != nil || node.Type != html.ElementNode {
			return
		}
		class := strings.ToLower(attrValue(node, "class"))
		for _, substring := range substrings {
			if strings.Contains(class, substring) {
				found = node
				return
			}
		}
	})

	return found
}

func findByID(root *html.Node, id string) *html.Node {
	var found *html.Node
	walk(root, func(node *html.Node) {
		if found != nil || node.Type != html.ElementNode {
			return
		}
		if attrValue(node, "id") == id {
			found = node
		}
	})

	return found
}

func findFirst(root *html.Node, tag string) *html.Node {
	var found *html.Node
	walk(root, func(node *html.Node) {
		if found != nil || node.Type != html.ElementNode {
			return
		}
		if node.Data == tag {
			found = node
		}
	})

	return found
}

func extractGUID(value string) string {
	match := guidPattern.FindStringSubmatch(value)
	if len(match) != 2 {
		return ""
	}

	return strings.ToUpper(match[1])
}

func extractNumber(node *html.Node) int {
	if node == nil {
		return 0
	}
	if raw := attrValue(node, "data-number"); raw != "" {
		if parsed, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			return parsed
		}
	}
	if numberNode := findByClass(node, "number"); numberNode != nil {
		if parsed, err := strconv.Atoi(strings.TrimSpace(textContent(numberNode))); err == nil {
			return parsed
		}
	}
	if match := numberRegex.FindStringSubmatch(textContent(node)); len(match) == 2 {
		if parsed, err := strconv.Atoi(match[1]); err == nil {
			return parsed
		}
	}

	return 0
}

func extractKES(node *html.Node) []string {
	if node == nil {
		return nil
	}
	if raw := attrValue(node, "data-kes"); raw != "" {
		return splitCodes(raw)
	}
	if kesNode := findByClass(node, "kes"); kesNode != nil {
		return splitCodes(textContent(kesNode))
	}
	matches := kesPattern.FindAllString(textContent(node), -1)

	return uniqueStrings(matches)
}

func splitCodes(value string) []string {
	value = strings.ReplaceAll(value, ",", " ")
	value = strings.ReplaceAll(value, ";", " ")

	return uniqueStrings(kesPattern.FindAllString(value, -1))
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}

	return result
}

func extractAnswerType(node *html.Node) string {
	if node == nil {
		return ""
	}
	if raw := attrValue(node, "data-answer-type"); raw != "" {
		return normalizeAnswerType(raw)
	}
	text := strings.ToLower(textContent(node))
	switch {
	case strings.Contains(text, "выбор"), strings.Contains(text, "выбрать"):
		return "choice"
	case strings.Contains(text, "развёрнут"), strings.Contains(text, "развернут"):
		return "extended"
	case strings.Contains(text, "кратк"), strings.Contains(text, "соответств"):
		return "short"
	default:
		return ""
	}
}

// extractBankAnswerType читает тип ответа банка из явной строки «Тип ответа»
// блока сведений о задании: общий поиск по тексту блока может захватить
// посторонние упоминания «развёрнутого» ответа и определить тип неверно.
func extractBankAnswerType(node *html.Node) string {
	if node == nil {
		return ""
	}
	if value := bankParam(node, "Тип ответа"); strings.TrimSpace(value) != "" {
		return normalizeAnswerType(value)
	}

	return extractAnswerType(node)
}

func extractDifficulty(node *html.Node) content.Difficulty {
	if node == nil {
		return ""
	}
	if raw := attrValue(node, "data-difficulty"); raw != "" {
		return normalizeDifficulty(raw)
	}
	text := strings.ToLower(textContent(node))
	switch {
	case strings.Contains(text, "высок"), strings.Contains(text, "сложн"):
		return content.DifficultyHard
	case strings.Contains(text, "повышен"):
		return content.DifficultyMedium
	case strings.Contains(text, "базов"):
		return content.DifficultyEasy
	default:
		return ""
	}
}

func normalizeDifficulty(value string) content.Difficulty {
	text := strings.ToLower(strings.TrimSpace(value))
	switch {
	case strings.Contains(text, "hard"), strings.Contains(text, "высок"), strings.Contains(text, "сложн"):
		return content.DifficultyHard
	case strings.Contains(text, "medium"), strings.Contains(text, "повышен"):
		return content.DifficultyMedium
	case strings.Contains(text, "easy"), strings.Contains(text, "базов"):
		return content.DifficultyEasy
	default:
		return ""
	}
}

func normalizeAnswerType(value string) string {
	text := strings.ToLower(strings.TrimSpace(value))
	switch {
	case strings.Contains(text, "choice"), strings.Contains(text, "выбор"):
		return "choice"
	case strings.Contains(text, "extended"), strings.Contains(text, "развёрн"), strings.Contains(text, "разверн"):
		return "extended"
	case strings.Contains(text, "short"), strings.Contains(text, "кратк"), strings.Contains(text, "соответств"):
		return "short"
	default:
		return ""
	}
}

func extractImages(baseURL string, root *html.Node) []content.ImportImage {
	var images []content.ImportImage
	seen := make(map[string]struct{})
	add := func(src, alt string) {
		src = strings.TrimSpace(src)
		if src == "" {
			return
		}
		resolved := resolveURL(baseURL, src)
		if _, ok := seen[resolved]; ok {
			return
		}
		seen[resolved] = struct{}{}
		alt = strings.TrimSpace(alt)
		if alt == "" {
			alt = defaultImageAlt
		}
		images = append(images, content.ImportImage{URL: resolved, Alt: alt})
	}
	walk(root, func(node *html.Node) {
		if node.Type != html.ElementNode {
			return
		}
		switch node.Data {
		case "img":
			add(attrValue(node, "src"), imageAlt(node))
		case "script":
			for _, src := range showPictureSources(textContent(node)) {
				add(src, "")
			}
		}
	})

	return images
}

func extractOptions(root *html.Node) []content.ImportOption {
	var options []content.ImportOption
	seen := make(map[string]struct{})
	walk(root, func(node *html.Node) {
		if node.Type != html.ElementNode {
			return
		}
		class := strings.ToLower(attrValue(node, "class"))
		if !strings.Contains(class, "option") && !strings.Contains(class, "variant") {
			return
		}
		label := strings.TrimSpace(attrValue(node, "data-label"))
		if label == "" {
			if input := findFirst(node, "input"); input != nil {
				label = strings.TrimSpace(attrValue(input, "value"))
			}
		}
		if label == "" {
			label = strconv.Itoa(len(options) + 1)
		}
		if _, ok := seen[label]; ok {
			return
		}
		seen[label] = struct{}{}
		options = append(options, content.ImportOption{
			Label:     label,
			ContentMD: strings.TrimSpace(renderInline(node, "")),
		})
	})

	return options
}

func resolveURL(baseURL, reference string) string {
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return ""
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return reference
	}
	ref, err := url.Parse(reference)
	if err != nil {
		return reference
	}

	return base.ResolveReference(ref).String()
}

func outerHTML(node *html.Node) (string, error) {
	var builder strings.Builder
	if err := html.Render(&builder, node); err != nil {
		return "", fmt.Errorf("сохранить исходную разметку: %w", err)
	}

	return builder.String(), nil
}

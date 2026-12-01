package fipi

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// softHyphenPattern удаляет мягкие переносы источника, разрывающие слова.
var softHyphenPattern = regexp.MustCompile(`\x{00ad}`)

// markdownLinkPattern вырезает адрес ссылки, оставляя её текст.
var markdownLinkPattern = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)

// displayMathPattern и inlineMathPattern вырезают формулы LaTeX: их запись
// различается между банками и не помогает поиску.
var (
	displayMathPattern = regexp.MustCompile(`(?s)\$\$.*?\$\$`)
	inlineMathPattern  = regexp.MustCompile(`\$[^$]*\$`)
)

// normalizeForCompare приводит условие к виду, пригодному для поиска и сравнения:
// убирает формулы, разметку, числа и знаки препинания. Числа вырезаются, потому
// что варианты одной задачи в банках отличаются только числовыми данными.
func normalizeForCompare(value string) string {
	value = displayMathPattern.ReplaceAllString(value, " ")
	value = inlineMathPattern.ReplaceAllString(value, " ")
	value = softHyphenPattern.ReplaceAllString(value, "")
	value = markdownLinkPattern.ReplaceAllString(value, "$1")
	var builder strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) {
			builder.WriteRune(r)
		} else {
			builder.WriteRune(' ')
		}
	}

	return strings.Join(strings.Fields(builder.String()), " ")
}

// positionPattern извлекает номер задания варианта из подписи «Тип N № M».
// Старые подписи вида «Тип Д38 C6» не соответствуют позиции КИМ и не подходят.
var positionPattern = regexp.MustCompile(`(?i)^\s*Тип\s+(\d+)\s*№`)

// SdamgiaMatch — задание, найденное во внешнем банке решений.
type SdamgiaMatch struct {
	Number      int
	KESCode     string
	StatementMD string
	URL         string
}

// ParseSdamgiaSearch разбирает страницу поиска внешнего банка: номер задания
// варианта, код КЭС и условие каждого найденного задания.
func ParseSdamgiaSearch(baseURL string, raw []byte) ([]SdamgiaMatch, error) {
	doc, err := parseDocument(raw)
	if err != nil {
		return nil, err
	}

	var matches []SdamgiaMatch
	walk(doc, func(node *html.Node) {
		if node.Type != html.ElementNode || node.Data != "div" || !hasClass(node, "prob_maindiv") {
			return
		}
		if match := parseSdamgiaBlock(node, baseURL); match != nil {
			matches = append(matches, *match)
		}
	})

	return matches, nil
}

func parseSdamgiaBlock(block *html.Node, baseURL string) *SdamgiaMatch {
	match := &SdamgiaMatch{}

	numbers := findByClass(block, "prob_nums")
	if numbers == nil {
		return nil
	}
	position := positionPattern.FindStringSubmatch(normalizeSpaces(textContent(numbers)))
	if len(position) != 2 {
		return nil
	}
	number, err := strconv.Atoi(position[1])
	if err != nil || number <= 0 {
		return nil
	}
	match.Number = number

	if link := findFirst(numbers, "a"); link != nil {
		match.URL = resolveURL(baseURL, attrValue(link, "href"))
	}

	match.KESCode = parseKesCode(block)

	if body := findByClass(block, "pbody"); body != nil {
		statement, err := renderStatement(body, baseURL)
		if err != nil {
			return nil
		}
		match.StatementMD = statement
	}

	return match
}

// normalizeSpaces заменяет неразрывные пробелы источника обычными.
func normalizeSpaces(value string) string {
	value = strings.ReplaceAll(value, "\u00a0", " ")

	return strings.Join(strings.Fields(value), " ")
}

// parseKesCode возвращает первый код КЭС из подписи «Раздел кодификатора ФИПИ».
// В разметке банка код лежит в ссылке внутри блока с классом align-left.
func parseKesCode(block *html.Node) string {
	info := findByClass(block, "align-left")
	if info == nil {
		return ""
	}
	var code string
	walk(info, func(node *html.Node) {
		if code != "" || node.Type != html.ElementNode || node.Data != "a" {
			return
		}
		text := strings.ReplaceAll(textContent(node), "\u00ad", "")
		if found := bankCodePattern.FindStringSubmatch(strings.TrimSpace(text)); len(found) == 2 {
			code = found[1]
		}
	})

	return code
}

// SdamgiaResolver определяет номер задания варианта по условию.
type SdamgiaResolver struct {
	client  *Client
	baseURL string
}

// NewSdamgiaResolver создаёт резолвер номера задания.
func NewSdamgiaResolver(client *Client, baseURL string) *SdamgiaResolver {
	return &SdamgiaResolver{client: client, baseURL: strings.TrimRight(baseURL, "/")}
}

// minShingles — минимальный размер условия, при котором сравнение надёжно.
// Короткие общие фразы вроде «Решите уравнение» не годятся: они совпадают
// с десятками заданий разных позиций.
const minShingles = 20

// Resolve находит номер задания варианта по тексту условия. Коды КЭС задания
// используются, только если несколько разных номеров совпали одинаково хорошо.
func (r *SdamgiaResolver) Resolve(ctx context.Context, statementMD string, kesCodes []string) (int, bool, error) {
	query := normalizeForCompare(statementMD)
	if strings.TrimSpace(query) == "" {
		return 0, false, nil
	}
	matches, err := r.search(ctx, query)
	if err != nil {
		return 0, false, err
	}

	bestByNumber := make(map[int]float64)
	bestOverall := 0.0
	for _, match := range matches {
		if match.StatementMD == "" || match.Number == 0 {
			continue
		}
		score := matchScore(query, normalizeForCompare(match.StatementMD))
		if score > bestByNumber[match.Number] {
			bestByNumber[match.Number] = score
		}
		if score > bestOverall {
			bestOverall = score
		}
	}
	if bestOverall < 0.5 {
		return 0, false, nil
	}

	const tieMargin = 0.02
	var candidates []int
	for number, score := range bestByNumber {
		if score >= bestOverall-tieMargin {
			candidates = append(candidates, number)
		}
	}
	if len(candidates) == 1 {
		return candidates[0], true, nil
	}

	// Несколько разных позиций совпали одинаково: уточняем по коду КЭС.
	filtered := filterByKes(matches, kesCodes)
	if len(filtered) == 1 {
		return filtered[0], true, nil
	}

	return 0, false, nil
}

// searchLimit — длина усечённого запроса. Банк решений плохо находит длинные
// условия: по короткому фрагменту выдача шире и стабильнее.
const searchLimit = 10

// search ищет задания по полному нормализованному условию, а если банк ничего
// не нашёл — по первым словам условия.
func (r *SdamgiaResolver) search(ctx context.Context, query string) ([]SdamgiaMatch, error) {
	matches, err := r.searchOnce(ctx, query)
	if err != nil {
		return nil, err
	}
	if len(matches) > 0 {
		return matches, nil
	}

	words := strings.Fields(query)
	if len(words) <= searchLimit {
		return matches, nil
	}

	return r.searchOnce(ctx, strings.Join(words[:searchLimit], " "))
}

func (r *SdamgiaResolver) searchOnce(ctx context.Context, query string) ([]SdamgiaMatch, error) {
	searchURL := r.baseURL + "/search?search=" + url.QueryEscape(query)
	raw, err := r.client.Get(ctx, searchURL)
	if err != nil {
		return nil, err
	}
	matches, err := ParseSdamgiaSearch(r.baseURL, raw)
	if err != nil {
		return nil, fmt.Errorf("разобрать результаты поиска: %w", err)
	}

	return matches, nil
}

// matchScore оценивает, насколько условие задания источника совпадает с
// найденным во внешнем банке. Условие ФИПИ часто короче (без вариантов
// ответа), поэтому дополнительно считается покрытие запроса кандидатом.
func matchScore(query, candidate string) float64 {
	left := shingles(query)
	right := shingles(candidate)
	leftSize := totalShingles(left)
	rightSize := totalShingles(right)
	if leftSize < minShingles || rightSize == 0 {
		return 0
	}

	intersection := 0
	for shingle, count := range left {
		if other, ok := right[shingle]; ok {
			if count < other {
				intersection += count
			} else {
				intersection += other
			}
		}
	}

	cosine := float64(intersection) / math.Sqrt(float64(leftSize*rightSize))
	coverage := float64(intersection) / float64(leftSize)
	if coverage > cosine {
		return coverage
	}

	return cosine
}

// filterByKes оставляет номера, у которых код КЭС входит в набор задания.
func filterByKes(matches []SdamgiaMatch, kesCodes []string) []int {
	if len(kesCodes) == 0 {
		return nil
	}
	allowed := make(map[string]struct{}, len(kesCodes))
	for _, code := range kesCodes {
		allowed[strings.TrimSpace(code)] = struct{}{}
	}
	seen := make(map[int]struct{})
	var numbers []int
	for _, match := range matches {
		if match.KESCode == "" {
			continue
		}
		if _, ok := allowed[match.KESCode]; !ok {
			continue
		}
		if _, ok := seen[match.Number]; ok {
			continue
		}
		seen[match.Number] = struct{}{}
		numbers = append(numbers, match.Number)
	}

	return numbers
}

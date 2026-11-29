package fipi

import (
	"fmt"
	"image"
	"math"
	"math/bits"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"oge-ege/internal/content"
)

// ParseExternal разбирает страницу внешнего источника решений.
func ParseExternal(baseURL, rawURL string, raw []byte) (*content.ExternalTask, error) {
	doc, err := parseDocument(raw)
	if err != nil {
		return nil, err
	}

	statement := findByClass(doc, "prob_maindiv", "pbody", "statement", "task-content")
	if statement == nil {
		statement = findStatementNode(doc)
	}
	if statement == nil {
		return nil, fmt.Errorf("не удалось найти условие внешнего задания")
	}
	statementMD, err := renderStatement(statement, baseURL)
	if err != nil {
		return nil, err
	}

	answerNode := findByClass(doc, "answer")
	solutionNode := findByClass(doc, "solution")
	solutionMD := ""
	if solutionNode != nil {
		solutionMD, err = renderStatement(solutionNode, baseURL)
		if err != nil {
			return nil, err
		}
	}

	task := &content.ExternalTask{
		Source:      "sdamgia",
		ExternalID:  externalIDFromURL(rawURL),
		URL:         rawURL,
		StatementMD: statementMD,
		AnswerText:  strings.TrimSpace(textContent(answerNode)),
		SolutionMD:  solutionMD,
	}
	if task.ExternalID == "" {
		task.ExternalID = rawURL
	}

	return task, nil
}

func externalIDFromURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	for _, key := range []string{"id", "problem", "num"} {
		if value := parsed.Query().Get(key); value != "" {
			return value
		}
	}
	path := strings.Trim(parsed.Path, "/")
	parts := strings.Split(path, "/")
	last := parts[len(parts)-1]
	if _, err := strconv.Atoi(last); err == nil {
		return last
	}

	return ""
}

// TextSimilarity оценивает сходство условий по символьным шинглам (косинус).
func TextSimilarity(a, b string) float64 {
	left := shingles(normalizeText(a))
	right := shingles(normalizeText(b))
	leftSize := totalShingles(left)
	rightSize := totalShingles(right)
	if leftSize == 0 || rightSize == 0 {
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

	return float64(intersection) / math.Sqrt(float64(leftSize*rightSize))
}

func normalizeText(value string) string {
	var builder strings.Builder
	for _, r := range strings.ToLower(value) {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r):
			builder.WriteRune(r)
		default:
			builder.WriteRune(' ')
		}
	}

	return strings.Join(strings.Fields(builder.String()), " ")
}

func totalShingles(values map[string]int) int {
	total := 0
	for _, count := range values {
		total += count
	}

	return total
}

func shingles(value string) map[string]int {
	runes := []rune(value)
	result := make(map[string]int)
	if len(runes) < 3 {
		if len(runes) > 0 {
			result[string(runes)] = 1
		}
		return result
	}
	for i := 0; i+3 <= len(runes); i++ {
		result[string(runes[i:i+3])]++
	}

	return result
}

// ImagePHash вычисляет perceptual hash изображения (average hash 8×8).
func ImagePHash(img image.Image) string {
	const size = 8
	var values [size * size]float64
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	if width == 0 || height == 0 {
		return ""
	}

	index := 0
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			px := bounds.Min.X + (x*width)/size + width/(2*size)
			py := bounds.Min.Y + (y*height)/size + height/(2*size)
			r, g, b, _ := img.At(px, py).RGBA()
			values[index] = 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(b>>8)
			index++
		}
	}

	sum := 0.0
	for _, value := range values {
		sum += value
	}
	average := sum / float64(len(values))

	var hash uint64
	for i, value := range values {
		if value >= average {
			hash |= 1 << uint(i)
		}
	}

	return fmt.Sprintf("%016x", hash)
}

// PHashSimilarity сравнивает два perceptual hash по расстоянию Хэмминга.
func PHashSimilarity(a, b string) float64 {
	left, ok := parseHash(a)
	if !ok {
		return 0
	}
	right, ok := parseHash(b)
	if !ok {
		return 0
	}

	distance := bits.OnesCount64(left ^ right)

	return 1 - float64(distance)/64
}

func parseHash(value string) (uint64, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	parsed, err := strconv.ParseUint(value, 16, 64)
	if err != nil {
		return 0, false
	}

	return parsed, true
}

// ExternalMatcher сопоставляет снимок внешнего источника с элементом импорта.
type ExternalMatcher struct {
	Threshold float64
}

// NewExternalMatcher создаёт сопоставитель снимков.
func NewExternalMatcher(threshold float64) *ExternalMatcher {
	if threshold <= 0 || threshold > 1 {
		threshold = 0.6
	}

	return &ExternalMatcher{Threshold: threshold}
}

// Score возвращает оценку сходства и способ сопоставления.
func (m *ExternalMatcher) Score(item content.ImportQueueItem, external content.ExternalTask) (float64, content.ExternalMatchMethod) {
	if item.ImagePHash != "" && external.ImagePHash != "" {
		return PHashSimilarity(item.ImagePHash, external.ImagePHash), content.ExternalMatchImagePHash
	}

	return TextSimilarity(item.StatementMD, external.StatementMD), content.ExternalMatchTextShingle
}

// Propose создаёт предложенную привязку, если сходство выше порога.
func (m *ExternalMatcher) Propose(item content.ImportQueueItem, external content.ExternalTask) (content.ExternalTaskMatch, bool) {
	score, method := m.Score(item, external)
	if score < m.Threshold {
		return content.ExternalTaskMatch{}, false
	}

	return content.ExternalTaskMatch{
		ExternalTaskID: external.ID,
		ImportItemID:   item.ID,
		Score:          math.Round(score*1000) / 1000,
		Method:         method,
		Status:         content.ExternalMatchProposed,
	}, true
}

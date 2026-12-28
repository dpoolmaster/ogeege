package publicsite

import (
	"encoding/json"
	stdhtml "html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/render"
	"oge-ege/internal/shared/render/ui"
)

func brandName(brand string) string {
	return render.Chrome{Brand: brand}.BrandName()
}

func answerHint(spec json.RawMessage) string {
	var payload struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(spec, &payload); err == nil && payload.Kind == "digits" {
		return "Введите цифры по порядку"
	}

	return ""
}

func uiCrumbs(crumbs []Breadcrumb) []ui.Crumb {
	items := make([]ui.Crumb, 0, len(crumbs))
	for _, crumb := range crumbs {
		items = append(items, ui.Crumb{Title: crumb.Title, Path: crumb.Path})
	}

	return items
}

func theoryExamTabs(page *TheoryCatalogPage) []ui.TabItem {
	items := make([]ui.TabItem, 0, len(page.Exams))
	for _, exam := range page.Exams {
		items = append(items, ui.TabItem{Label: exam.Title, Href: "/theory/" + exam.Code})
	}

	return items
}

func theoryCatalogHref(examCode, topicCode string) string {
	return "/theory/" + examCode + "/" + topicCode
}

func theoryHierarchyText(items []string) string {
	return strings.Join(items, " / ")
}

func theoryTOCItems(items []TheoryTOCItem) []ui.TOCItem {
	result := make([]ui.TOCItem, 0, len(items))
	for _, item := range items {
		result = append(result, ui.TOCItem{ID: item.ID, Title: item.Title, Level: item.Level})
	}

	return result
}

func (p *BankPage) kimNumber(kimNumberID uuid.UUID) int {
	for _, kim := range p.KimNumbers {
		if kim.ID == kimNumberID {
			return kim.Number
		}
	}

	return 0
}

func (p *BankPage) topicTitle(task content.Task) string {
	if task.TopicID == nil {
		return ""
	}
	for _, topic := range p.Topics {
		if topic.ID == *task.TopicID {
			return topic.Title
		}
	}

	return ""
}

func (p *BankPage) taskCard(task content.Task) ui.TaskCardProps {
	return ui.TaskCardProps{
		KimNumber: p.kimNumber(task.KimNumberID),
		Topic:     p.topicTitle(task),
		Excerpt:   plainExcerpt(task.StatementMD, 160),
		Href:      "/bank/" + task.ID.String(),
	}
}

func (p *BankPage) filterValues() url.Values {
	values := url.Values{}
	if p.Filter.ExamCode != "" {
		values.Set("exam", p.Filter.ExamCode)
	}
	if p.Filter.KimNumber > 0 {
		values.Set("kim", strconv.Itoa(p.Filter.KimNumber))
	}
	if p.Filter.TopicID != nil {
		values.Set("topic", p.Filter.TopicID.String())
	}

	return values
}

func (p *BankPage) filterURL() string {
	if encoded := p.filterValues().Encode(); encoded != "" {
		return "/bank?" + encoded
	}

	return "/bank"
}

func (p *BankPage) nextURL() string {
	values := p.filterValues()
	values.Set("cursor", p.NextCursor.String())

	return "/bank?" + values.Encode()
}

// Fact — факт экзамена для блока статистики.
type Fact struct {
	Value string
	Label string
}

func examFacts(page *LandingPage) []Fact {
	if page.Year == nil {
		return nil
	}

	return []Fact{
		{Value: intString(page.Year.Year), Label: "год экзамена"},
		{Value: page.Year.AcademicYearLabel(), Label: "учебный год"},
		{Value: intString(page.Year.DurationMinutes), Label: "минут на экзамен"},
		{Value: intString(len(page.KimNumbers)), Label: "номеров КИМ"},
	}
}

var (
	excerptLink = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	excerptTeX  = regexp.MustCompile("\\\\[a-zA-Z]+|[${}^_*`#]")
)

func plainExcerpt(markdown string, limit int) string {
	markdown = excerptLink.ReplaceAllString(markdown, "$1")
	markdown = excerptTeX.ReplaceAllString(markdown, "")
	cleaned := strings.Join(strings.Fields(markdown), " ")
	runes := []rune(cleaned)
	if len(runes) <= limit {
		return cleaned
	}

	return strings.TrimSpace(string(runes[:limit])) + "…"
}

func topicRows(topics []TopicResult) [][]string {
	rows := make([][]string, 0, len(topics))
	for _, topic := range topics {
		rows = append(rows, []string{
			topic.Title,
			intString(topic.Correct),
			intString(topic.Total),
		})
	}

	return rows
}

func answerTypeLabel(answerType content.AnswerType) string {
	switch answerType {
	case content.AnswerTypeShort:
		return "Краткий"
	case content.AnswerTypeExtended:
		return "Развёрнутый"
	default:
		return string(answerType)
	}
}

func kimRows(kimNumbers []content.KimNumber) [][]string {
	rows := make([][]string, 0, len(kimNumbers))
	for _, kim := range kimNumbers {
		rows = append(rows, []string{
			intString(kim.Number),
			intString(kim.Part),
			answerTypeLabel(kim.AnswerType),
			intString(kim.MaxPrimaryScore),
		})
	}

	return rows
}

// taskAttachmentView — локальное вложение, пригодное для вывода в карточке.
type taskAttachmentView struct {
	src string
	alt string
}

// taskAttachments оставляет только локальные изображения и гарантирует
// непустой alt для старых записей.
func taskAttachments(items []content.TaskAttachment) []taskAttachmentView {
	result := make([]taskAttachmentView, 0, len(items))
	for _, item := range items {
		src := strings.TrimSpace(item.URL)
		if src == "" && strings.TrimSpace(item.StorageKey) != "" {
			src = "/media/" + strings.TrimSpace(item.StorageKey)
		}
		if !content.IsLocalImageURL(src) {
			continue
		}
		alt := strings.TrimSpace(item.Alt)
		if alt == "" {
			alt = "Изображение к заданию"
		}
		result = append(result, taskAttachmentView{src: src, alt: alt})
	}

	return result
}

var (
	imgTagPattern = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	imgSrcPattern = regexp.MustCompile(`(?i)\bsrc="([^"]*)"`)
	imgAltPattern = regexp.MustCompile(`(?i)\balt="([^"]*)"`)
)

// sanitizeTaskImagesHTML убирает внешние изображения из отрендеренного
// условия и подставляет описательный alt локальным рисункам без описания.
func sanitizeTaskImagesHTML(html, fallbackAlt string) string {
	if strings.TrimSpace(fallbackAlt) == "" {
		fallbackAlt = "Изображение к заданию"
	}
	return imgTagPattern.ReplaceAllStringFunc(html, func(tag string) string {
		srcMatch := imgSrcPattern.FindStringSubmatch(tag)
		if len(srcMatch) != 2 {
			return ""
		}
		src := stdhtml.UnescapeString(srcMatch[1])
		if !content.IsLocalImageURL(src) {
			return ""
		}
		if altMatch := imgAltPattern.FindStringSubmatch(tag); len(altMatch) == 2 &&
			strings.TrimSpace(stdhtml.UnescapeString(altMatch[1])) != "" {
			return tag
		}
		escaped := stdhtml.EscapeString(fallbackAlt)
		if imgAltPattern.MatchString(tag) {
			return imgAltPattern.ReplaceAllString(tag, `alt="`+escaped+`"`)
		}
		if strings.HasSuffix(tag, "/>") {
			return strings.TrimSuffix(tag, "/>") + ` alt="` + escaped + `"/>`
		}
		return strings.TrimSuffix(tag, ">") + ` alt="` + escaped + `">`
	})
}

func taskImageFallback(topic *content.Topic) string {
	if topic != nil && strings.TrimSpace(topic.Title) != "" {
		return "Рисунок к заданию по теме «" + strings.TrimSpace(topic.Title) + "»"
	}

	return "Изображение к заданию"
}

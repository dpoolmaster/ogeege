package fipi

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// defaultImageAlt подставляется изображениям источника без описания: банк
// ФИПИ отдаёт рисунки через ShowPictureQ и часто без атрибута alt, а пустой
// alt отклоняется валидацией вложений при импорте.
const defaultImageAlt = "Изображение к заданию"

func renderStatement(node *html.Node, baseURL string) (string, error) {
	var builder strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := renderMarkdown(&builder, child, baseURL); err != nil {
			return "", err
		}
	}

	return normalizeMarkdown(builder.String()), nil
}

func renderInline(node *html.Node, baseURL string) string {
	var builder strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := renderMarkdown(&builder, child, baseURL); err != nil {
			continue
		}
	}

	return normalizeMarkdown(builder.String())
}

func renderMarkdown(builder *strings.Builder, node *html.Node, baseURL string) error {
	switch node.Type {
	case html.TextNode:
		builder.WriteString(strings.ReplaceAll(node.Data, "\u00a0", " "))
		return nil
	case html.ElementNode:
	default:
		return nil
	}

	tag := mathTag(node.Data)
	switch tag {
	case "script":
		for _, src := range showPictureSources(textContent(node)) {
			builder.WriteString("![" + defaultImageAlt + "](" + resolveURL(baseURL, src) + ")")
		}
		return nil
	case "style", "noscript":
		return nil
	case "math":
		latex, err := ConvertMathML(node)
		if err != nil {
			return err
		}
		if latex == "" {
			return nil
		}
		display := strings.EqualFold(attrValue(node, "display"), "block")
		if display {
			builder.WriteString("\n\n$$" + latex + "$$\n\n")
		} else {
			builder.WriteString(" $" + latex + "$ ")
		}
		return nil
	case "img":
		src := attrValue(node, "src")
		if src == "" {
			return nil
		}
		builder.WriteString("![" + imageAlt(node) + "](" + resolveURL(baseURL, src) + ")")
		return nil
	case "a":
		href := attrValue(node, "href")
		if href == "" || href == "#" {
			return renderChildren(builder, node, baseURL)
		}
		builder.WriteString("[")
		if err := renderChildren(builder, node, baseURL); err != nil {
			return err
		}
		builder.WriteString("](" + href + ")")
		return nil
	case "br":
		builder.WriteString("\n")
		return nil
	case "strong", "b":
		builder.WriteString("**")
		if err := renderChildren(builder, node, baseURL); err != nil {
			return err
		}
		builder.WriteString("**")
		return nil
	case "em", "i":
		builder.WriteString("*")
		if err := renderChildren(builder, node, baseURL); err != nil {
			return err
		}
		builder.WriteString("*")
		return nil
	case "sup":
		builder.WriteString("<sup>")
		if err := renderChildren(builder, node, baseURL); err != nil {
			return err
		}
		builder.WriteString("</sup>")
		return nil
	case "sub":
		builder.WriteString("<sub>")
		if err := renderChildren(builder, node, baseURL); err != nil {
			return err
		}
		builder.WriteString("</sub>")
		return nil
	case "code":
		builder.WriteString("`")
		if err := renderChildren(builder, node, baseURL); err != nil {
			return err
		}
		builder.WriteString("`")
		return nil
	case "pre":
		builder.WriteString("\n\n```\n")
		if err := renderChildren(builder, node, baseURL); err != nil {
			return err
		}
		builder.WriteString("\n```\n\n")
		return nil
	case "p", "div", "section", "article", "header", "footer", "table", "tbody", "thead", "tr", "blockquote":
		builder.WriteString("\n\n")
		if err := renderChildren(builder, node, baseURL); err != nil {
			return err
		}
		builder.WriteString("\n\n")
		return nil
	case "h1", "h2", "h3", "h4", "h5", "h6":
		level := int(tag[1] - '0')
		builder.WriteString("\n\n" + strings.Repeat("#", level) + " ")
		if err := renderChildren(builder, node, baseURL); err != nil {
			return err
		}
		builder.WriteString("\n\n")
		return nil
	case "ul", "ol":
		builder.WriteString("\n\n")
		if err := renderChildren(builder, node, baseURL); err != nil {
			return err
		}
		builder.WriteString("\n\n")
		return nil
	case "li":
		builder.WriteString("\n- ")
		if err := renderChildren(builder, node, baseURL); err != nil {
			return err
		}
		return nil
	default:
		return renderChildren(builder, node, baseURL)
	}
}

func renderChildren(builder *strings.Builder, node *html.Node, baseURL string) error {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := renderMarkdown(builder, child, baseURL); err != nil {
			return err
		}
	}

	return nil
}

// imageAlt возвращает описание изображения из разметки источника, а при его
// отсутствии — общее описание, чтобы импорт не отклонялся из-за пустого alt.
func imageAlt(node *html.Node) string {
	if alt := strings.TrimSpace(attrValue(node, "alt")); alt != "" {
		return alt
	}
	if title := strings.TrimSpace(attrValue(node, "title")); title != "" {
		return title
	}

	return defaultImageAlt
}

var multipleSpaces = regexp.MustCompile(`[ \t]{2,}`)

var showPicturePattern = regexp.MustCompile(`ShowPictureQ\(\s*['"]([^'"]+)['"]`)

func showPictureSources(script string) []string {
	matches := showPicturePattern.FindAllStringSubmatch(script, -1)
	sources := make([]string, 0, len(matches))
	for _, match := range matches {
		sources = append(sources, match[1])
	}

	return sources
}

func normalizeMarkdown(value string) string {
	lines := strings.Split(value, "\n")
	for index, line := range lines {
		lines[index] = multipleSpaces.ReplaceAllString(strings.TrimRight(line, " \t"), " ")
	}
	value = strings.Join(lines, "\n")
	for strings.Contains(value, "\n\n\n") {
		value = strings.ReplaceAll(value, "\n\n\n", "\n\n")
	}

	return strings.TrimSpace(value)
}

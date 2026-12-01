package fipi

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"oge-ege/internal/content"
)

var (
	csrfTokenPattern  = regexp.MustCompile(`name="csrftoken"\s+value="([0-9a-f]+)"`)
	questionCountExpr = regexp.MustCompile(`setQCount\((\d+)`)
	bankCodePattern   = regexp.MustCompile(`^\s*(\d+(?:\.\d+)*)`)
	bankNumberPattern = regexp.MustCompile(`(?i)Номер:\s*([0-9A-Za-z]+)`)
	bankProjPattern   = regexp.MustCompile(`proj=([0-9A-Fa-f]{32})`)
)

// bankQuestionsURL возвращает адрес страницы заданий открытого банка.
func bankQuestionsURL(baseURL string) string {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return strings.TrimRight(baseURL, "/") + "/bank/questions.php"
	}
	parsed.Path = "/bank/questions.php"
	parsed.RawQuery = ""

	return parsed.String()
}

// bankIndexURL возвращает адрес страницы проекта открытого банка.
func bankIndexURL(baseURL, proj string) string {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return strings.TrimRight(baseURL, "/") + "/bank/index.php?proj=" + url.QueryEscape(proj)
	}
	parsed.Path = "/bank/index.php"
	parsed.RawQuery = url.Values{"proj": {proj}}.Encode()

	return parsed.String()
}

func bankTaskURL(baseURL, proj, number, guid string) string {
	parsed, err := url.Parse(bankQuestionsURL(baseURL))
	if err != nil {
		return bankQuestionsURL(baseURL)
	}
	query := parsed.Query()
	// Банк отдаёт одно задание только при search=1; без него questions.php
	// возвращает весь общий список, и ссылка ведёт не на то задание.
	query.Set("search", "1")
	query.Set("pagesize", "10")
	query.Set("proj", proj)
	if number != "" {
		query.Set("qid", number)
	}
	if guid != "" {
		query.Set("guid", guid)
	}
	parsed.RawQuery = query.Encode()

	return parsed.String()
}

func bankQBlocks(doc *html.Node) []*html.Node {
	var blocks []*html.Node
	walk(doc, func(node *html.Node) {
		if node.Type != html.ElementNode || node.Data != "div" {
			return
		}
		if hasClass(node, "qblock") {
			blocks = append(blocks, node)
		}
	})

	return blocks
}

func bankQBlock(doc *html.Node) *html.Node {
	blocks := bankQBlocks(doc)
	if len(blocks) == 0 {
		return nil
	}

	return blocks[0]
}

func bankTaskInfo(doc, block *html.Node) *html.Node {
	id := attrValue(block, "id")
	if !strings.HasPrefix(id, "q") {
		return nil
	}

	return findByID(doc, "i"+strings.TrimPrefix(id, "q"))
}

func hasClass(node *html.Node, class string) bool {
	for _, value := range strings.Fields(attrValue(node, "class")) {
		if value == class {
			return true
		}
	}

	return false
}

func findInputValue(root *html.Node, name string) string {
	var value string
	walk(root, func(node *html.Node) {
		if value != "" || node.Type != html.ElementNode || node.Data != "input" {
			return
		}
		if attrValue(node, "name") == name {
			value = strings.TrimSpace(attrValue(node, "value"))
		}
	})

	return value
}

func bankParam(root *html.Node, name string) string {
	if root == nil {
		return ""
	}
	var value string
	walk(root, func(node *html.Node) {
		if value != "" || node.Type != html.ElementNode || node.Data != "td" {
			return
		}
		if !hasClass(node, "param-name") {
			return
		}
		if !strings.EqualFold(strings.TrimSpace(textContent(node)), name+":") {
			return
		}
		for sibling := node.NextSibling; sibling != nil; sibling = sibling.NextSibling {
			if sibling.Type == html.ElementNode && sibling.Data == "td" {
				value = strings.TrimSpace(textContent(sibling))
				return
			}
		}
	})

	return value
}

func bankTaskNumber(info *html.Node) string {
	if info == nil {
		return ""
	}
	if match := bankNumberPattern.FindStringSubmatch(textContent(info)); len(match) == 2 {
		return strings.ToUpper(strings.TrimSpace(match[1]))
	}

	return ""
}

func bankKES(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	match := bankCodePattern.FindStringSubmatch(value)
	if len(match) != 2 {
		return nil
	}

	return []string{match[1]}
}

func bankOptions(root *html.Node, baseURL string) []content.ImportOption {
	table := findByClass(root, "distractors-table")
	if table == nil {
		return nil
	}

	var options []content.ImportOption
	walk(table, func(node *html.Node) {
		if node.Type != html.ElementNode || node.Data != "tr" || !hasClass(node, "active-distractor") {
			return
		}
		input := findFirst(node, "input")
		label := strings.TrimSpace(attrValue(input, "value"))
		if label == "" {
			label = strconv.Itoa(len(options) + 1)
		}
		contentNode := lastCell(node)
		if contentNode == nil {
			contentNode = node
		}
		options = append(options, content.ImportOption{
			Label:     label,
			ContentMD: strings.TrimSpace(renderInline(contentNode, baseURL)),
		})
	})

	return options
}

func lastCell(row *html.Node) *html.Node {
	var cell *html.Node
	for child := row.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode && child.Data == "td" {
			cell = child
		}
	}

	return cell
}

func extractCSRFToken(raw []byte) string {
	match := csrfTokenPattern.FindSubmatch(raw)
	if len(match) != 2 {
		return ""
	}

	return string(match[1])
}

func extractQuestionCount(raw []byte) (int, bool) {
	match := questionCountExpr.FindSubmatch(raw)
	if len(match) != 2 {
		return 0, false
	}
	count, err := strconv.Atoi(string(match[1]))
	if err != nil {
		return 0, false
	}

	return count, true
}

func extractBankProj(doc *html.Node, raw []byte) string {
	if proj := findInputValue(doc, "proj"); proj != "" {
		return proj
	}
	match := bankProjPattern.FindSubmatch(raw)
	if len(match) != 2 {
		return ""
	}

	return strings.ToUpper(string(match[1]))
}

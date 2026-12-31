package fipi

import (
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// ConvertMathML переводит ограниченное подмножество MathML в LaTeX.
// Неподдержанная конструкция возвращает понятную ошибку, а не теряется молча.
func ConvertMathML(node *html.Node) (string, error) {
	latex, err := convertNode(node)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(latex), nil
}

func convertNode(node *html.Node) (string, error) {
	if node.Type == html.TextNode {
		return normalizeOperators(node.Data), nil
	}
	if node.Type != html.ElementNode {
		return "", nil
	}

	tag := mathTag(node.Data)
	switch tag {
	case "math", "mrow", "mstyle":
		return convertChildren(node)
	case "semantics":
		return convertSemantics(node)
	case "mi":
		return convertIdentifier(textContent(node)), nil
	case "mn":
		return strings.TrimSpace(normalizeOperators(textContent(node))), nil
	case "mo":
		return convertOperator(strings.TrimSpace(textContent(node))), nil
	case "mtext":
		return `\text{` + escapeLaTeXText(textContent(node)) + `}`, nil
	case "mfrac":
		return convertFraction(node)
	case "msup":
		return convertScript(node, "^")
	case "msub":
		return convertScript(node, "_")
	case "msubsup":
		return convertSubSup(node)
	case "munderover":
		return convertUnderOver(node)
	case "msqrt":
		inner, err := convertChildren(node)
		if err != nil {
			return "", err
		}
		return `\sqrt{` + inner + `}`, nil
	case "mroot":
		return convertRoot(node)
	case "mover":
		return convertOver(node)
	case "munder":
		return convertUnder(node)
	case "mspace":
		return `\,`, nil
	case "mfenced":
		return convertFenced(node)
	case "mtable":
		return convertTable(node)
	case "annotation", "annotation-xml":
		return "", nil
	default:
		return "", fmt.Errorf("неподдержанная конструкция MathML: <%s>", node.Data)
	}
}

func convertChildren(node *html.Node) (string, error) {
	var builder strings.Builder
	for child := node.FirstChild; child != nil; {
		if isOpeningBrace(child) {
			if after := nextElementSibling(child); after != nil {
				if table := bracedTable(after); table != nil {
					rows, err := convertTableRows(table)
					if err != nil {
						return "", err
					}
					if mathTag(after.Data) == "mtable" && countTableColumns(table) == 1 {
						builder.WriteString(`\begin{cases}` + rows + `\end{cases}`)
					} else {
						spec := tableColumnSpec(attrValue(table, "columnalign"), countTableColumns(table))
						builder.WriteString(`\left\{\begin{array}{` + spec + `}` + rows + `\end{array}\right.`)
					}
					child = after.NextSibling
					continue
				}
			}
		}

		part, err := convertNode(child)
		if err != nil {
			return "", err
		}
		builder.WriteString(part)
		child = child.NextSibling
	}

	return builder.String(), nil
}

// bracedTable возвращает таблицу, которая раскрывает фигурную скобку.
// В разметке ФИПИ таблица может быть завёрнута в дополнительный mrow.
func bracedTable(node *html.Node) *html.Node {
	if mathTag(node.Data) == "mtable" {
		return node
	}
	if mathTag(node.Data) != "mrow" {
		return nil
	}
	children := elementChildren(node)
	if len(children) == 1 && mathTag(children[0].Data) == "mtable" {
		return children[0]
	}

	return nil
}

func isOpeningBrace(node *html.Node) bool {
	return node.Type == html.ElementNode && mathTag(node.Data) == "mo" && strings.TrimSpace(textContent(node)) == "{"
}

func convertSemantics(node *html.Node) (string, error) {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode {
			continue
		}
		tag := mathTag(child.Data)
		if tag == "annotation" || tag == "annotation-xml" {
			continue
		}
		return convertNode(child)
	}

	return convertChildren(node)
}

func convertIdentifier(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	// Символы вроде градуса иногда размечены как <mi>, а не <mo>.
	// Их нужно отдавать оператором, иначе \circ попадёт в \mathrm как текст.
	if mapped, ok := operatorMap[value]; ok {
		return mapped
	}
	value = normalizeOperators(value)
	if value == "" {
		return ""
	}
	if mapped, ok := identifierMap[value]; ok {
		return mapped
	}
	// normalizeOperators превращает часть символов в LaTeX-команды.
	// Такую строку нельзя оборачивать в \mathrm: команды и ^ там уже значащие.
	if strings.ContainsAny(value, `\^`) {
		return value
	}
	if len([]rune(value)) > 1 {
		return `\mathrm{` + escapeLaTeXText(value) + `}`
	}

	return value
}

func convertOperator(value string) string {
	if value == "" {
		return ""
	}
	if mapped, ok := operatorMap[value]; ok {
		return mapped
	}

	return normalizeOperators(value)
}

func convertFraction(node *html.Node) (string, error) {
	children := elementChildren(node)
	if len(children) != 2 {
		return "", fmt.Errorf("mfrac требует числитель и знаменатель")
	}
	numerator, err := convertNode(children[0])
	if err != nil {
		return "", err
	}
	denominator, err := convertNode(children[1])
	if err != nil {
		return "", err
	}

	return `\frac{` + numerator + `}{` + denominator + `}`, nil
}

func convertScript(node *html.Node, operator string) (string, error) {
	children := elementChildren(node)
	if len(children) != 2 {
		return "", fmt.Errorf("msup/msub требует основание и показатель")
	}
	base, err := convertNode(children[0])
	if err != nil {
		return "", err
	}
	script, err := convertNode(children[1])
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(script) == "" {
		return base, nil
	}

	return `{` + base + `}` + operator + `{` + script + `}`, nil
}

func convertSubSup(node *html.Node) (string, error) {
	children := elementChildren(node)
	if len(children) != 3 {
		return "", fmt.Errorf("msubsup требует основание, индекс и показатель")
	}
	base, err := convertNode(children[0])
	if err != nil {
		return "", err
	}
	sub, err := convertNode(children[1])
	if err != nil {
		return "", err
	}
	sup, err := convertNode(children[2])
	if err != nil {
		return "", err
	}
	sub = strings.TrimSpace(sub)
	sup = strings.TrimSpace(sup)
	switch {
	case sub == "" && sup == "":
		return base, nil
	case sub == "":
		return `{` + base + `}^{` + sup + `}`, nil
	case sup == "":
		return `{` + base + `}_{` + sub + `}`, nil
	default:
		return `{` + base + `}_{` + sub + `}^{` + sup + `}`, nil
	}
}

func convertUnderOver(node *html.Node) (string, error) {
	children := elementChildren(node)
	if len(children) != 3 {
		return "", fmt.Errorf("munderover требует основание, подстрочный и надстрочный знак")
	}
	base, err := convertNode(children[0])
	if err != nil {
		return "", err
	}
	under, err := convertNode(children[1])
	if err != nil {
		return "", err
	}
	over, err := convertNode(children[2])
	if err != nil {
		return "", err
	}
	under = strings.TrimSpace(under)
	over = strings.TrimSpace(over)
	switch {
	case under == "" && over == "":
		return base, nil
	case under == "":
		return `\overset{` + over + `}{` + base + `}`, nil
	case over == "":
		return `\underset{` + under + `}{` + base + `}`, nil
	default:
		return `\underset{` + under + `}{\overset{` + over + `}{` + base + `}}`, nil
	}
}

func convertRoot(node *html.Node) (string, error) {
	children := elementChildren(node)
	if len(children) != 2 {
		return "", fmt.Errorf("mroot требует основание и показатель корня")
	}
	base, err := convertNode(children[0])
	if err != nil {
		return "", err
	}
	index, err := convertNode(children[1])
	if err != nil {
		return "", err
	}

	return `\sqrt[` + index + `]{` + base + `}`, nil
}

func convertOver(node *html.Node) (string, error) {
	children := elementChildren(node)
	if len(children) != 2 {
		return "", fmt.Errorf("mover требует основание и надстрочный знак")
	}
	base, err := convertNode(children[0])
	if err != nil {
		return "", err
	}
	over, err := convertNode(children[1])
	if err != nil {
		return "", err
	}
	overText := strings.TrimSpace(textContent(children[1]))
	if accent, ok := accentMap[overText]; ok {
		return `\` + accent + `{` + base + `}`, nil
	}

	return `\overset{` + over + `}{` + base + `}`, nil
}

func convertUnder(node *html.Node) (string, error) {
	children := elementChildren(node)
	if len(children) != 2 {
		return "", fmt.Errorf("munder требует основание и подстрочный знак")
	}
	base, err := convertNode(children[0])
	if err != nil {
		return "", err
	}
	under, err := convertNode(children[1])
	if err != nil {
		return "", err
	}

	return `\underset{` + under + `}{` + base + `}`, nil
}

func convertFenced(node *html.Node) (string, error) {
	open := attrValue(node, "open")
	if open == "" {
		open = "("
	}
	close := attrValue(node, "close")
	if close == "" {
		close = ")"
	}
	inner, err := convertChildren(node)
	if err != nil {
		return "", err
	}

	return open + inner + close, nil
}

func convertTable(node *html.Node) (string, error) {
	columns := countTableColumns(node)
	spec := tableColumnSpec(attrValue(node, "columnalign"), columns)
	rows, err := convertTableRows(node)
	if err != nil {
		return "", err
	}

	return `\begin{array}{` + spec + `}` + rows + `\end{array}`, nil
}

func convertTableRows(node *html.Node) (string, error) {
	var rows []string
	for _, row := range elementChildren(node) {
		if mathTag(row.Data) != "mtr" {
			return "", fmt.Errorf("неподдержанная конструкция MathML: <%s> в mtable", row.Data)
		}
		var cells []string
		for _, cell := range elementChildren(row) {
			if mathTag(cell.Data) != "mtd" {
				return "", fmt.Errorf("неподдержанная конструкция MathML: <%s> в mtr", cell.Data)
			}
			value, err := convertChildren(cell)
			if err != nil {
				return "", err
			}
			cells = append(cells, strings.TrimSpace(value))
		}
		rows = append(rows, strings.Join(cells, "&"))
	}

	return strings.Join(rows, `\\`), nil
}

func countTableColumns(node *html.Node) int {
	columns := 0
	for _, row := range elementChildren(node) {
		if mathTag(row.Data) != "mtr" {
			continue
		}
		count := 0
		for _, cell := range elementChildren(row) {
			if mathTag(cell.Data) == "mtd" {
				count++
			}
		}
		if count > columns {
			columns = count
		}
	}
	if columns == 0 {
		return 1
	}

	return columns
}

func tableColumnSpec(columnalign string, columns int) string {
	alignments := strings.Fields(columnalign)
	var builder strings.Builder
	for i := 0; i < columns; i++ {
		column := "c"
		if i < len(alignments) {
			switch alignments[i] {
			case "left":
				column = "l"
			case "center":
				column = "c"
			case "right":
				column = "r"
			}
		}
		builder.WriteString(column)
	}

	return builder.String()
}

func elementChildren(node *html.Node) []*html.Node {
	var children []*html.Node
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode {
			children = append(children, child)
		}
	}

	return children
}

func mathTag(value string) string {
	value = strings.ToLower(value)
	value = strings.TrimPrefix(value, "m:")

	return value
}

func textContent(node *html.Node) string {
	var builder strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		switch child.Type {
		case html.TextNode:
			builder.WriteString(child.Data)
		case html.ElementNode:
			builder.WriteString(textContent(child))
		}
	}

	return builder.String()
}

func attrValue(node *html.Node, name string) string {
	for _, attr := range node.Attr {
		if strings.EqualFold(attr.Key, name) {
			return attr.Val
		}
	}

	return ""
}

func escapeLaTeXText(value string) string {
	replacer := strings.NewReplacer(
		`\`, `\textbackslash{}`,
		`{`, `\{`,
		`}`, `\}`,
		`%`, `\%`,
		`$`, `\$`,
		`&`, `\&`,
		`#`, `\#`,
		`_`, `\_`,
		`^`, `\^{}`,
		`~`, `\~{}`,
	)

	return replacer.Replace(strings.TrimSpace(value))
}

// normalizeOperators приводит символы источника к каноническим операторам LaTeX.
func normalizeOperators(value string) string {
	replacer := strings.NewReplacer(
		"\u2212", "-",
		"\u2192", `\to `,
		"\u22C5", `\cdot `,
		"\u2009", "",
		"\u200A", "",
		"\u00A0", " ",
		"\u00B0", `^\circ`,
	)

	value = replacer.Replace(value)
	value = strings.Map(func(r rune) rune {
		if r == '\u200B' {
			return -1
		}
		if unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, value)

	return strings.Join(strings.Fields(value), " ")
}

var identifierMap = map[string]string{
	"π": `\pi `, "α": `\alpha `, "β": `\beta `, "γ": `\gamma `, "δ": `\delta `,
	"θ": `\theta `, "λ": `\lambda `, "μ": `\mu `, "σ": `\sigma `, "φ": `\varphi `,
	"ω": `\omega `, "sin": `\sin `, "cos": `\cos `, "tan": `\tan `, "log": `\log `,
	"ln": `\ln `, "max": `\max `, "min": `\min `, "lim": `\lim `,
}

var operatorMap = map[string]string{
	"−":  "-",
	"–":  "-",
	"—":  "-",
	"×":  `\times `,
	"·":  `\cdot `,
	"⋅":  `\cdot `,
	"÷":  `\div `,
	"≤":  `\le `,
	"≥":  `\ge `,
	"≠":  `\ne `,
	"≈":  `\approx `,
	"∞":  `\infty `,
	"→":  `\to `,
	"°":  `^\circ`,
	"±":  `\pm `,
	"√":  `\sqrt{}`,
	"∈":  `\in `,
	"∩":  `\cap `,
	"∪":  `\cup `,
	"∠":  `\angle `,
	"°C": `^\circ C`,
	"{":  `\{`,
	"}":  `\}`,
}

var accentMap = map[string]string{
	"^": "hat",
	"ˆ": "hat",
	"¯": "overline",
	"‾": "overline",
	"→": "vec",
	"˙": "dot",
	"¨": "ddot",
	"~": "tilde",
	"˜": "tilde",
}

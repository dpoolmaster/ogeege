package tools

import (
	"strings"
	"testing"
)

// metapostWithFormulas — фрагмент реального вывода `mpost` 2.02 для рисунка
// с подписями через label(btex ... etex ...): MetaPost вставляет служебные
// комментарии, g с transform, отдельные text для глифов формулы.
const metapostWithFormulas = `<?xml version="1.0"?>
<!-- Created by MetaPost 2.02 on 2026.12.13:1112 -->
<svg version="1.1" xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="103.101013" height="113.885803" viewBox="0 0 103.101013 113.885803">
<!-- Original BoundingBox: -17.811661 -0.250000 85.289352 113.635803 -->
  <path d="M17.811661 113.635803L102.851013 113.635803L17.811661 0.250000Z" style="stroke:rgb(0.000000%,0.000000%,0.000000%); stroke-width: 0.500000;stroke-linecap: round;stroke-linejoin: round;stroke-miterlimit: 10.000000;fill: none;"></path>
  <g transform="translate(0.000000 74.973862)" style="fill: rgb(0.000000%,0.000000%,0.000000%);">
    <text font-size="9.962646">x</text>
  </g>
  <g transform="translate(30.641998 74.973862)" style="fill: rgb(0.000000%,0.000000%,0.000000%);">
    <text font-size="9.962646">2</text>
  </g>
</svg>`

func TestSanitizeSVG(t *testing.T) {
	tests := []struct {
		name     string
		source   string
		wantErr  bool
		contains []string
		absent   []string
	}{
		{
			name:   "рисунок MetaPost с формулами",
			source: metapostWithFormulas,
			contains: []string{
				`viewBox="0 0 103.101013 113.885803"`,
				`xmlns="http://www.w3.org/2000/svg"`,
				`<path`,
				`<text font-size="9.962646">x</text>`,
				`stroke-linecap: round`,
			},
		},
		{
			name: "клиентский рисунок от руки",
			source: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 700" width="1000" height="700">
  <rect width="1000" height="700" fill="#ffffff"/>
  <path d="M10 10 Q15 15 20 20" fill="none" stroke="#111111" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`,
			contains: []string{
				`viewBox="0 0 1000 700"`,
				`width="1000"`,
				`height="700"`,
				`<rect width="1000" height="700" fill="#ffffff"`,
				`<path d="M10 10 Q15 15 20 20" fill="none" stroke="#111111" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"`,
			},
		},
		{
			name: "клиентский SVG со скриптом и внешней ссылкой",
			source: `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 1000 700" onload="evil()">
  <script>alert(1)</script>
  <use xlink:href="https://evil.example/defs.svg#a"/>
  <rect width="1000" height="700" fill="#ffffff"/>
</svg>`,
			contains: []string{
				`viewBox="0 0 1000 700"`,
				`<rect width="1000" height="700" fill="#ffffff"`,
			},
			absent: []string{"script", "onload", "evil.example", "alert"},
		},
		{
			name: "определения глифов и внутренние ссылки",
			source: `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">
  <defs><path id="g1" d="M0 0L1 1"/></defs>
  <use xlink:href="#g1"/>
</svg>`,
			contains: []string{`<defs>`, `<path id="g1"`, `xlink:href="#g1"`},
		},
		{
			name: "вывод prologues := 3 с контурами глифов",
			source: `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 60 30">
  <defs><g id="GLYPHlarm1000"><path d="M0 0L1 1"/><path d="M2 2L3 3"/></g></defs>
  <g transform="translate(10.000000 20.000000)" style="fill: rgb(0.000000%,0.000000%,0.000000%);">
    <use xlink:href="#GLYPHlarm1000"/>
  </g>
</svg>`,
			contains: []string{
				`<defs>`, `<g id="GLYPHlarm1000"`, `<path d="M0 0L1 1"`,
				`<g transform="translate(10.000000 20.000000)" style="fill: rgb(0.000000%,0.000000%,0.000000%);">`,
				`<use`, `xlink:href="#GLYPHlarm1000"`,
			},
		},
		{
			name: "скрипт и обработчик удаляются",
			source: `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)">
  <script>alert(1)</script>
  <a onmouseover="evil()"><rect width="1" height="1" onclick="evil()"/></a>
</svg>`,
			absent: []string{"script", "onload", "onclick", "onmouseover", "alert"},
		},
		{
			name: "встроенный внешний документ удаляется",
			source: `<svg xmlns="http://www.w3.org/2000/svg">
  <foreignObject><div xmlns="http://www.w3.org/1999/xhtml">text</div></foreignObject>
  <image xlink:href="https://example.com/a.png" width="1" height="1"/>
</svg>`,
			absent: []string{"foreignObject", "image", "example.com", "text"},
		},
		{
			name: "внешняя ссылка и url() удаляются",
			source: `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">
  <use xlink:href="http://evil.example/defs.svg#a"/>
  <path d="M0 0" style="fill: url(http://evil.example/a.svg#p)"/>
</svg>`,
			absent: []string{"evil.example", "url("},
		},
		{
			name: "внутренний url() сохраняется",
			source: `<svg xmlns="http://www.w3.org/2000/svg">
  <path d="M0 0" fill="url(#grad)"/>
</svg>`,
			contains: []string{`fill="url(#grad)"`},
		},
		{
			name: "правило заливки векторного пути сохраняется",
			source: `<svg xmlns="http://www.w3.org/2000/svg">
  <path d="M0 0L2 0L2 2Z" fill="#000" fill-rule="evenodd"/>
</svg>`,
			contains: []string{`fill-rule="evenodd"`},
		},
		{
			name:    "неразбираемый XML",
			source:  `<svg><path d="M0 0"</svg>`,
			wantErr: true,
		},
		{
			name:    "корень не SVG",
			source:  `<html><body>нет рисунка</body></html>`,
			wantErr: true,
		},
		{
			name:    "пустой файл",
			source:  "",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := SanitizeSVG([]byte(tt.source))
			if tt.wantErr {
				if err == nil {
					t.Fatal("ожидалась ошибка")
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}

			text := string(result)
			for _, want := range tt.contains {
				if !strings.Contains(text, want) {
					t.Errorf("результат не содержит %q:\n%s", want, text)
				}
			}
			for _, unwanted := range tt.absent {
				if strings.Contains(strings.ToLower(text), strings.ToLower(unwanted)) {
					t.Errorf("результат содержит запрещённое %q:\n%s", unwanted, text)
				}
			}
		})
	}
}

// TestSanitizeSVGKeepsViewBoxCase проверяет, что имена атрибутов не приводятся
// к нижнему регистру: браузер ищет именно viewBox, а не viewbox.
func TestSanitizeSVGKeepsViewBoxCase(t *testing.T) {
	result, err := SanitizeSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"/>`))
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	if !strings.Contains(string(result), `viewBox="0 0 10 10"`) {
		t.Fatalf("viewBox потерян:\n%s", result)
	}
	if strings.Contains(string(result), "viewbox") {
		t.Fatalf("регистр viewBox нарушен:\n%s", result)
	}
}

// TestSanitizeSVGVectorShapes проверяет, что эталонный SVG со всеми векторными
// фигурами ручного холста проходит очистку по allowlist без потери элементов
// и считается видимой графикой при проверке hasGraphicElements.
func TestSanitizeSVGVectorShapes(t *testing.T) {
	source := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 200" width="320" height="200">` +
		`<rect width="320" height="200" fill="#ffffff"/>` +
		`<line x1="10" y1="20" x2="90" y2="20" fill="none" stroke="#111111" stroke-width="2" stroke-linecap="round"/>` +
		`<rect x="40" y="50" width="80" height="50" fill="none" stroke="#1565c0" stroke-width="2" stroke-linejoin="round"/>` +
		`<ellipse cx="200" cy="75" rx="30" ry="20" fill="none" stroke="#c62828" stroke-width="4"/>` +
		`<g fill="none" stroke="#2e7d32" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` +
		`<rect x="100" y="100" width="60" height="40"/>` +
		`<line x1="115" y1="90" x2="175" y2="90"/>` +
		`<line x1="175" y1="90" x2="175" y2="130"/>` +
		`<line x1="100" y1="100" x2="115" y2="90"/>` +
		`<line x1="160" y1="100" x2="175" y2="90"/>` +
		`<line x1="160" y1="140" x2="175" y2="130"/>` +
		`</g>` +
		`</svg>`

	result, err := SanitizeSVG([]byte(source))
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	text := string(result)
	for _, want := range []string{
		`viewBox="0 0 320 200"`,
		`<line x1="10" y1="20" x2="90" y2="20" fill="none" stroke="#111111" stroke-width="2" stroke-linecap="round"`,
		`<rect x="40" y="50" width="80" height="50" fill="none" stroke="#1565c0" stroke-width="2" stroke-linejoin="round"`,
		`<ellipse cx="200" cy="75" rx="30" ry="20" fill="none" stroke="#c62828" stroke-width="4"`,
		`<g fill="none" stroke="#2e7d32" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"`,
		`<rect x="100" y="100" width="60" height="40"`,
		`<line x1="160" y1="140" x2="175" y2="130"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("результат не содержит %q:\n%s", want, text)
		}
	}
	if !hasGraphicElements(result) {
		t.Errorf("hasGraphicElements не увидел фигуры:\n%s", text)
	}
}

// TestSanitizeSVGMoreVectorShapes проверяет, что эталонный SVG с новыми фигурами
// ручного холста (параллелограмм, ромб, трапеции, дуга, прямой угол) проходит
// очистку по allowlist без потери элементов и считается видимой графикой.
func TestSanitizeSVGMoreVectorShapes(t *testing.T) {
	source := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 200" width="320" height="200">` +
		`<rect width="320" height="200" fill="#ffffff"/>` +
		`<polygon points="20,10 90,10 80,50 10,50" fill="none" stroke="#111111" stroke-width="2" stroke-linejoin="round"/>` +
		`<polygon points="110,10 150,30 110,50 70,30" fill="none" stroke="#1565c0" stroke-width="2" stroke-linejoin="round"/>` +
		`<polygon points="190,10 230,10 250,50 170,50" fill="none" stroke="#c62828" stroke-width="2" stroke-linejoin="round"/>` +
		`<polygon points="160,70 200,70 220,110 140,110" fill="none" stroke="#2e7d32" stroke-width="2" stroke-linejoin="round"/>` +
		`<polygon points="240,70 290,70 300,110 230,110" fill="none" stroke="#2e7d32" stroke-width="2" stroke-linejoin="round"/>` +
		`<polygon points="20,70 80,70 70,110 30,110" fill="none" stroke="#2e7d32" stroke-width="2" stroke-linejoin="round"/>` +
		`<path d="M 30 130 A 40 40 0 0 1 90 130" fill="none" stroke="#111111" stroke-width="2" stroke-linecap="round"/>` +
		`<polyline points="120,140 150,170 180,140" fill="none" stroke="#111111" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>` +
		`</svg>`

	result, err := SanitizeSVG([]byte(source))
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	text := string(result)
	for _, want := range []string{
		`viewBox="0 0 320 200"`,
		`<polygon points="20,10 90,10 80,50 10,50" fill="none" stroke="#111111" stroke-width="2" stroke-linejoin="round"`,
		`<polygon points="110,10 150,30 110,50 70,30"`,
		`<polygon points="20,70 80,70 70,110 30,110"`,
		`<path d="M 30 130 A 40 40 0 0 1 90 130" fill="none" stroke="#111111" stroke-width="2" stroke-linecap="round"`,
		`<polyline points="120,140 150,170 180,140" fill="none" stroke="#111111" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("результат не содержит %q:\n%s", want, text)
		}
	}
	if !hasGraphicElements(result) {
		t.Errorf("hasGraphicElements не увидел новые фигуры:\n%s", text)
	}
}

// TestSanitizeSVGKeepsTextMarks проверяет, что метка ручного холста со всеми
// атрибутами шрифта выживает в очистке, а выравнивание по точке, не входящее
// в allowlist, вырезается: метка в сохранённом рисунке остаётся текстом.
func TestSanitizeSVGKeepsTextMarks(t *testing.T) {
	source := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 200" width="320" height="200">` +
		`<rect width="320" height="200" fill="#ffffff"/>` +
		`<text x="40" y="60" font-family="sans-serif" font-size="12" font-style="normal" fill="#c62828">A&amp;B</text>` +
		`<text x="80" y="90" font-family="sans-serif" font-size="12" fill="#111111" text-anchor="middle" dominant-baseline="central">C</text>` +
		`</svg>`

	result, err := SanitizeSVG([]byte(source))
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	text := string(result)
	for _, want := range []string{
		`<text x="40" y="60" font-family="sans-serif" font-size="12" font-style="normal" fill="#c62828">A&amp;B</text>`,
		`<text x="80" y="90" font-family="sans-serif" font-size="12" fill="#111111">C</text>`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("результат не содержит %q:\n%s", want, text)
		}
	}
	for _, unwanted := range []string{"text-anchor", "dominant-baseline"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("результат содержит %q:\n%s", unwanted, text)
		}
	}
	if !hasGraphicElements(result) {
		t.Errorf("hasGraphicElements не увидел метку:\n%s", text)
	}
}

// TestSanitizeSVGStripsActiveContent проверяет, что активное содержимое и
// внешние ссылки отсутствуют в сохранённом рисунке.
func TestSanitizeSVGStripsActiveContent(t *testing.T) {
	source := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" onload="evil()">
  <script type="text/javascript">evil()</script>
  <use xlink:href="https://evil.example/a.svg#x"/>
  <a href="javascript:evil()"><text>ссылка</text></a>
  <rect width="1" height="1"/>
</svg>`

	result, err := SanitizeSVG([]byte(source))
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	text := strings.ToLower(string(result))
	for _, unwanted := range []string{"script", "onload", "https://", "javascript:", "xlink:href"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("в результате осталось %q:\n%s", unwanted, result)
		}
	}
	if !strings.Contains(string(result), "<rect") {
		t.Errorf("безопасный элемент потерян:\n%s", result)
	}
}

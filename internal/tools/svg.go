package tools

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

// allowedElements — элементы SVG, которые пропускаются в сохранённый рисунок.
// Всё остальное, включая script, foreignObject, image и style, вырезается
// вместе с поддеревом.
var allowedElements = map[string]bool{
	"svg":      true,
	"g":        true,
	"path":     true,
	"text":     true,
	"use":      true,
	"defs":     true,
	"circle":   true,
	"line":     true,
	"rect":     true,
	"polygon":  true,
	"polyline": true,
	"ellipse":  true,
	"title":    true,
	"desc":     true,
}

// graphicElements — элементы, которые дают видимый рисунок. Пустой SVG после
// очистки (например, из одних script) не сохраняется.
var graphicElements = map[string]bool{
	"path":     true,
	"text":     true,
	"use":      true,
	"circle":   true,
	"line":     true,
	"rect":     true,
	"polygon":  true,
	"polyline": true,
	"ellipse":  true,
}

// allowedAttributes — точные имена атрибутов без префикса. Атрибуты stroke-*
// и font-* разрешаются отдельно, по префиксу.
var allowedAttributes = map[string]bool{
	"d":         true,
	"style":     true,
	"transform": true,
	"fill":      true,
	"stroke":    true,
	"fill-rule": true,
	"x":         true,
	"y":         true,
	"x1":        true,
	"y1":        true,
	"x2":        true,
	"y2":        true,
	"cx":        true,
	"cy":        true,
	"r":         true,
	"rx":        true,
	"ry":        true,
	"id":        true,
	"points":    true,
	"viewBox":   true,
	"version":   true,
	"width":     true,
	"height":    true,
}

const (
	svgNamespace   = "http://www.w3.org/2000/svg"
	xlinkNamespace = "http://www.w3.org/1999/xlink"
)

// SanitizeSVG очищает сгенерированный SVG по allowlist.
//
// Возвращаются только разрешённые элементы и атрибуты; скрипты, обработчики
// событий, встроенные внешние документы и внешние ссылки удаляются. Внутренние
// ссылки вида xlink:href="#..." сохраняются: на них опираются определения
// глифов формул и повторное использование элементов.
//
// Разбор идёт потоково, поэтому регистр имён (viewBox) и вложенность defs
// сохраняются: имена атрибутов не нормализуются.
func SanitizeSVG(source []byte) ([]byte, error) {
	decoder := xml.NewDecoder(bytes.NewReader(source))
	decoder.Strict = true

	var output bytes.Buffer
	output.WriteString(xml.Header)
	encoder := xml.NewEncoder(&output)

	var (
		depth    int
		skip     int
		rootSeen bool
		rootOK   bool
	)

	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: разобрать SVG: %v", ErrInvalid, err)
		}

		switch value := token.(type) {
		case xml.StartElement:
			if skip > 0 {
				skip++
				continue
			}

			name := strings.ToLower(value.Name.Local)
			if !allowedElements[name] {
				// Поддерево неразрешённого элемента вырезается целиком:
				// очищать содержимое script или foreignObject незачем.
				skip = 1
				continue
			}
			if depth == 0 {
				rootSeen = true
				rootOK = name == "svg"
			}

			element := xml.StartElement{Name: xml.Name{Local: name}}
			element.Attr = safeAttributes(value.Attr)
			if depth == 0 {
				// Корень всегда объявляет пространство имён SVG: без него
				// браузер не отрисует файл, отданный как image/svg+xml.
				element.Attr = append(element.Attr, xml.Attr{Name: xml.Name{Local: "xmlns"}, Value: svgNamespace})
			}
			if err := encoder.EncodeToken(element); err != nil {
				return nil, fmt.Errorf("%w: записать SVG: %v", ErrInvalid, err)
			}
			depth++

		case xml.EndElement:
			if skip > 0 {
				skip--
				continue
			}
			if depth == 0 {
				continue
			}

			depth--
			if err := encoder.EncodeToken(xml.EndElement{Name: xml.Name{Local: strings.ToLower(value.Name.Local)}}); err != nil {
				return nil, fmt.Errorf("%w: записать SVG: %v", ErrInvalid, err)
			}

		case xml.CharData:
			if skip > 0 || depth == 0 {
				continue
			}
			if err := encoder.EncodeToken(value.Copy()); err != nil {
				return nil, fmt.Errorf("%w: записать SVG: %v", ErrInvalid, err)
			}
		}
	}

	if !rootSeen {
		return nil, fmt.Errorf("%w: в файле нет корневого элемента SVG", ErrInvalid)
	}
	if !rootOK {
		return nil, fmt.Errorf("%w: корневой элемент не является SVG", ErrInvalid)
	}
	if skip != 0 || depth != 0 {
		return nil, fmt.Errorf("%w: незакрытые элементы SVG", ErrInvalid)
	}

	if err := encoder.Flush(); err != nil {
		return nil, fmt.Errorf("%w: записать SVG: %v", ErrInvalid, err)
	}

	return output.Bytes(), nil
}

// hasGraphicElements сообщает, остался ли в очищенном SVG хотя бы один
// элемент, который что-то рисует. Проверка идёт после SanitizeSVG, поэтому
// запрещённые элементы уже вырезаны.
func hasGraphicElements(source []byte) bool {
	decoder := xml.NewDecoder(bytes.NewReader(source))
	for {
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		if start, ok := token.(xml.StartElement); ok && graphicElements[strings.ToLower(start.Name.Local)] {
			return true
		}
	}
}

// safeAttributes оставляет только разрешённые атрибуты с безопасными значениями.
func safeAttributes(attrs []xml.Attr) []xml.Attr {
	result := make([]xml.Attr, 0, len(attrs))
	for _, attr := range attrs {
		switch attr.Name.Space {
		case "":
			if attr.Name.Local == "xmlns" {
				continue
			}
			if !isAllowedAttribute(attr.Name.Local) || !isSafeValue(attr.Name.Local, attr.Value) {
				continue
			}
			result = append(result, xml.Attr{Name: xml.Name{Local: attr.Name.Local}, Value: attr.Value})
		case "xmlns":
			// Объявления пространств имён пишет сериализатор сам.
			continue
		case xlinkNamespace:
			// Внешние ссылки запрещены: рисунок должен быть автономным.
			if !strings.EqualFold(attr.Name.Local, "href") || !isInternalReference(attr.Value) {
				continue
			}
			result = append(result, xml.Attr{Name: xml.Name{Space: xlinkNamespace, Local: "href"}, Value: attr.Value})
		}
	}

	return result
}

func isAllowedAttribute(name string) bool {
	if allowedAttributes[name] {
		return true
	}
	lower := strings.ToLower(name)

	return strings.HasPrefix(lower, "stroke-") || strings.HasPrefix(lower, "font-")
}

// isSafeValue отсекает CSS-конструкции, которые могут загрузить внешний ресурс.
func isSafeValue(name, value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	switch strings.ToLower(name) {
	case "style":
		if strings.Contains(lower, "@import") {
			return false
		}
		return !hasExternalURL(lower)
	case "fill", "stroke":
		return !hasExternalURL(lower)
	}

	return !strings.Contains(lower, "javascript:")
}

// hasExternalURL ищет url(...) с внешним адресом. Внутренние ссылки вида
// url(#id) допустимы: так MetaPost ссылается на определения внутри defs.
func hasExternalURL(value string) bool {
	for {
		index := strings.Index(value, "url(")
		if index < 0 {
			return false
		}
		value = value[index+len("url("):]
		end := strings.Index(value, ")")
		if end < 0 {
			return true
		}
		if !isInternalReference(value[:end]) {
			return true
		}
		value = value[end+1:]
	}
}

// isInternalReference сообщает, что значение ссылается на элемент документа.
func isInternalReference(value string) bool {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "#") {
		return len(value) > 1
	}
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "url(#") && strings.HasSuffix(lower, ")") {
		return true
	}

	return false
}

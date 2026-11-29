package fipi

import (
	"strings"
	"unicode/utf8"
)

// windows1251Upper содержит символы для байтов 0x80–0xBF.
var windows1251Upper = [64]rune{
	'\u0402', '\u0403', '\u201A', '\u0453', '\u201E', '\u2026', '\u2020', '\u2021',
	'\u20AC', '\u2030', '\u0409', '\u2039', '\u040A', '\u040C', '\u040B', '\u040F',
	'\u0452', '\u2018', '\u2019', '\u201C', '\u201D', '\u2022', '\u2013', '\u2014',
	'\u0098', '\u2122', '\u0459', '\u203A', '\u045A', '\u045C', '\u045B', '\u045F',
	'\u00A0', '\u040E', '\u045E', '\u0408', '\u00A4', '\u0490', '\u00A6', '\u00A7',
	'\u0401', '\u00A9', '\u0404', '\u00AB', '\u00AC', '\u00AD', '\u00AE', '\u0407',
	'\u00B0', '\u00B1', '\u0406', '\u0456', '\u0491', '\u00B5', '\u00B6', '\u00B7',
	'\u0451', '\u2116', '\u0454', '\u00BB', '\u0458', '\u0405', '\u0455', '\u0457',
}

// decodeBody переводит тело ответа из windows-1251 в UTF-8, если источник
// не объявил UTF-8. ФИПИ отдаёт windows-1251 без надёжного заголовка.
func decodeBody(raw []byte, contentType string) []byte {
	if strings.Contains(strings.ToLower(contentType), "utf-8") {
		return raw
	}
	if !looksLikeWindows1251(raw, contentType) {
		return raw
	}

	return decodeWindows1251(raw)
}

func looksLikeWindows1251(raw []byte, contentType string) bool {
	lower := strings.ToLower(contentType)
	if strings.Contains(lower, "windows-1251") || strings.Contains(lower, "cp1251") {
		return true
	}
	if utf8.Valid(raw) {
		// Валидный UTF-8 без объявленной кодировки не перекодируем.
		return false
	}

	return true
}

// decodeWindows1251 декодирует однобайтовую кодировку windows-1251.
func decodeWindows1251(raw []byte) []byte {
	var builder strings.Builder
	builder.Grow(len(raw) * 2)
	for _, b := range raw {
		switch {
		case b < 0x80:
			builder.WriteByte(b)
		case b < 0xC0:
			builder.WriteRune(windows1251Upper[b-0x80])
		default:
			builder.WriteRune(rune(0x0410) + rune(b-0xC0))
		}
	}

	return []byte(builder.String())
}

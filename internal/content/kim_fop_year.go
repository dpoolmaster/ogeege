package content

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// ExtractExamYearFromFilename извлекает год экзамена из базового имени файла.
// Годом считается отдельный сегмент из четырёх цифр; привязки к коду трека
// или предмету нет. Отсутствие или неоднозначность года — ошибка валидации.
func ExtractExamYearFromFilename(filename string) (int, error) {
	base := filepath.Base(strings.TrimSpace(filename))
	if base == "" || base == "." {
		return 0, invalid("filename", "в имени файла не найден год экзамена (четыре цифры)")
	}
	base = strings.TrimSuffix(base, filepath.Ext(base))

	runes := []rune(base)
	var years []string
	for index := 0; index < len(runes); {
		if !isASCIIDigit(runes[index]) {
			index++
			continue
		}
		start := index
		for index < len(runes) && isASCIIDigit(runes[index]) {
			index++
		}
		if index-start != 4 {
			continue
		}
		if start > 0 && isFilenameWordRune(runes[start-1]) {
			continue
		}
		if index < len(runes) && isFilenameWordRune(runes[index]) {
			continue
		}
		years = append(years, string(runes[start:index]))
	}

	switch len(years) {
	case 0:
		return 0, invalid("filename", "в имени файла не найден год экзамена (четыре цифры)")
	case 1:
		year, err := strconv.Atoi(years[0])
		if err != nil {
			return 0, invalid("filename", "не удалось прочитать год экзамена из имени файла")
		}
		return year, nil
	default:
		return 0, invalid("filename", "в имени файла найдено несколько лет экзамена: "+strings.Join(years, ", "))
	}
}

// ValidateExamYearFilename проверяет, что год из имени файла совпадает
// с годом выбранного учебного года.
func ValidateExamYearFilename(filename string, expectedYear int) (int, error) {
	year, err := ExtractExamYearFromFilename(filename)
	if err != nil {
		return 0, err
	}
	if year != expectedYear {
		return year, invalid("filename", fmt.Sprintf("год в имени файла (%d) не совпадает с выбранным учебным годом (%d)", year, expectedYear))
	}

	return year, nil
}

func isASCIIDigit(r rune) bool {
	return r >= '0' && r <= '9'
}

func isFilenameWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// Package tools реализует служебные инструменты администратора: раздел
// «Инструменты» с вкладками и генерацию рисунков к геометрическим задачам.
package tools

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrNotFound возвращается, когда рисунок отсутствует в базе данных.
	ErrNotFound = errors.New("рисунок не найден")
	// ErrInvalid возвращается при некорректных входных данных или ключе.
	ErrInvalid = errors.New("некорректные данные")
	// ErrRender возвращается, когда MetaPost не построил рисунок.
	ErrRender = errors.New("не удалось построить рисунок")
	// ErrStorage возвращается при ошибке объектного хранилища.
	ErrStorage = errors.New("ошибка объектного хранилища")
	// ErrAIUnavailable возвращается, когда модель отключена или недоступна.
	ErrAIUnavailable = errors.New("модель недоступна")
	// ErrAITimeout возвращается, когда модель не ответила за отведённое время.
	ErrAITimeout = errors.New("истёк таймаут модели")
	// ErrAIBudget возвращается при исчерпанном суточном бюджете AI.
	ErrAIBudget = errors.New("исчерпан бюджет AI")
)

// Drawing описывает сохранённый рисунок к геометрической задаче.
//
// CreatedBy — логическая ссылка на пользователя без Foreign Key: проверку
// существования пользователя выполняет модуль auth.
type Drawing struct {
	ID         uuid.UUID
	StorageKey string
	TaskText   string
	SourceMP   string
	SVGSize    int64
	CreatedBy  *uuid.UUID
	CreatedAt  time.Time
}

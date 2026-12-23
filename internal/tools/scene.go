package tools

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// SceneVersion — текущая версия редактируемой сцены рисунка.
const SceneVersion = 1

const (
	maxSceneBytes        = 512 << 10
	maxSceneItems        = 1000
	maxSceneCanvasSide   = 10000
	maxSceneCoordinate   = 1000000
	maxScenePoints       = 5000
	maxScenePaths        = 2000
	maxSceneTexts        = 2000
	maxScenePathData     = 20000
	maxSceneTextLength   = 2000
	maxScenePaintLength  = 128
	maxSceneShapeLength  = 64
	maxSceneFontLength   = 256
	maxSceneIDLength     = 64
	maxSceneStrokeWidth  = 1000
	maxSceneFontSize     = 1000
	maxSceneSagittaRatio = 100
	maxSceneAngleSize    = 100000
)

// Scene — редактируемая модель рисунка версии 1. Она хранится рядом с
// публичным SVG и не используется сервером для отрисовки.
type Scene struct {
	Version int         `json:"version"`
	Canvas  SceneCanvas `json:"canvas"`
	Items   []SceneItem `json:"items"`
}

// SceneCanvas задаёт логический размер холста сцены.
type SceneCanvas struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// ScenePoint — точка в логических координатах холста.
type ScenePoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// SceneItem — один объект сцены: нативная фигура, штрих, подпись или
// импортированный векторный объект.
type SceneItem struct {
	ID   string `json:"id"`
	Type string `json:"type"`

	Shape        string       `json:"shape,omitempty"`
	Tool         string       `json:"tool,omitempty"`
	Start        *ScenePoint  `json:"start,omitempty"`
	End          *ScenePoint  `json:"end,omitempty"`
	Points       []ScenePoint `json:"points,omitempty"`
	Color        string       `json:"color,omitempty"`
	Width        float64      `json:"width,omitempty"`
	SagittaRatio *float64     `json:"sagittaRatio,omitempty"`
	AngleSize    *float64     `json:"angleSize,omitempty"`
	Text         string       `json:"text,omitempty"`
	FontSize     float64      `json:"fontSize,omitempty"`

	Transform []float64   `json:"transform,omitempty"`
	Paths     []ScenePath `json:"paths,omitempty"`
	Texts     []SceneText `json:"texts,omitempty"`
}

// ScenePath — нормализованный путь импортированного векторного объекта.
type ScenePath struct {
	D                string   `json:"d"`
	Fill             string   `json:"fill,omitempty"`
	Stroke           string   `json:"stroke,omitempty"`
	StrokeWidth      float64  `json:"strokeWidth,omitempty"`
	StrokeLinecap    string   `json:"strokeLinecap,omitempty"`
	StrokeLinejoin   string   `json:"strokeLinejoin,omitempty"`
	StrokeMiterLimit *float64 `json:"strokeMiterLimit,omitempty"`
	FillRule         string   `json:"fillRule,omitempty"`
}

// SceneText — текстовый глиф или сгруппированная подпись импортированного
// векторного объекта. Внутренний текст такой группы не редактируется.
type SceneText struct {
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
	Text        string  `json:"text"`
	FontFamily  string  `json:"fontFamily,omitempty"`
	FontSize    float64 `json:"fontSize"`
	Fill        string  `json:"fill,omitempty"`
	Stroke      string  `json:"stroke,omitempty"`
	StrokeWidth float64 `json:"strokeWidth,omitempty"`
	FontStyle   string  `json:"fontStyle,omitempty"`
	FontWeight  string  `json:"fontWeight,omitempty"`
}

// FieldError связывает ошибку валидации с конкретным полем запроса.
type FieldError struct {
	Field   string
	Message string
}

// Error возвращает безопасное сообщение для пользователя.
func (e *FieldError) Error() string {
	return e.Message
}

// Unwrap сохраняет совместимость с errors.Is(err, ErrInvalid).
func (e *FieldError) Unwrap() error {
	return ErrInvalid
}

// ParseScene разбирает и проверяет сцену из недоверенного JSON.
//
// Пустое значение и null означают отсутствие сцены (старый клиент или
// сгенерированный рисунок). Неизвестные поля отклоняются: сцена
// сохраняется как типизированная структура и сериализуется заново.
func ParseScene(raw json.RawMessage) (*Scene, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if len(trimmed) > maxSceneBytes {
		return nil, &FieldError{Field: "scene", Message: "сцена рисунка слишком большая"}
	}

	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	var scene Scene
	if err := decoder.Decode(&scene); err != nil {
		return nil, &FieldError{Field: "scene", Message: "некорректная сцена рисунка"}
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, &FieldError{Field: "scene", Message: "некорректная сцена рисунка"}
	}
	if err := validateScene(&scene); err != nil {
		return nil, &FieldError{Field: "scene", Message: err.Error()}
	}

	return &scene, nil
}

func validateScene(scene *Scene) error {
	if scene.Version != SceneVersion {
		return fmt.Errorf("неизвестная версия сцены: %d", scene.Version)
	}
	if !validNumber(scene.Canvas.Width) || scene.Canvas.Width <= 0 || scene.Canvas.Width > maxSceneCanvasSide {
		return fmt.Errorf("некорректная ширина холста")
	}
	if !validNumber(scene.Canvas.Height) || scene.Canvas.Height <= 0 || scene.Canvas.Height > maxSceneCanvasSide {
		return fmt.Errorf("некорректная высота холста")
	}
	if len(scene.Items) > maxSceneItems {
		return fmt.Errorf("слишком много объектов сцены: %d", len(scene.Items))
	}

	seenIDs := make(map[string]bool, len(scene.Items))
	for index := range scene.Items {
		item := &scene.Items[index]
		if err := validateSceneItem(item, seenIDs); err != nil {
			return fmt.Errorf("объект %d: %w", index+1, err)
		}
	}

	return nil
}

func validateSceneItem(item *SceneItem, seenIDs map[string]bool) error {
	if item.ID == "" || len(item.ID) > maxSceneIDLength {
		return fmt.Errorf("некорректный идентификатор")
	}
	if _, err := uuid.Parse(item.ID); err != nil {
		return fmt.Errorf("некорректный идентификатор")
	}
	if seenIDs[item.ID] {
		return fmt.Errorf("идентификатор повторяется")
	}
	seenIDs[item.ID] = true

	switch item.Type {
	case "shape":
		return validateSceneShape(item)
	case "stroke":
		return validateSceneStroke(item)
	case "text":
		return validateSceneText(item)
	case "vector":
		return validateSceneVector(item)
	default:
		return fmt.Errorf("неизвестный тип объекта")
	}
}

func validateSceneShape(item *SceneItem) error {
	if !validShapeName(item.Shape) {
		return fmt.Errorf("неизвестная фигура")
	}
	if item.Start == nil || item.End == nil {
		return fmt.Errorf("не заданы начало и конец фигуры")
	}
	if !validPoint(*item.Start) || !validPoint(*item.End) {
		return fmt.Errorf("некорректные координаты фигуры")
	}
	if err := validatePaint("color", item.Color, true); err != nil {
		return err
	}
	if !validPositive(item.Width, maxSceneStrokeWidth) {
		return fmt.Errorf("некорректная толщина линии")
	}
	if len(item.Points) > maxScenePoints {
		return fmt.Errorf("слишком много точек фигуры")
	}
	for _, point := range item.Points {
		if !validPoint(point) {
			return fmt.Errorf("некорректные точки фигуры")
		}
	}
	if item.Shape == "trapezoid-free" && len(item.Points) < 3 {
		return fmt.Errorf("у произвольной трапеции меньше трёх точек")
	}
	if item.SagittaRatio != nil && (!validNumber(*item.SagittaRatio) || *item.SagittaRatio <= 0 || *item.SagittaRatio > maxSceneSagittaRatio) {
		return fmt.Errorf("некорректный изгиб дуги")
	}
	if item.AngleSize != nil && (!validNumber(*item.AngleSize) || *item.AngleSize <= 0 || *item.AngleSize > maxSceneAngleSize) {
		return fmt.Errorf("некорректный размер маркера угла")
	}

	return nil
}

func validateSceneStroke(item *SceneItem) error {
	if item.Tool != "pen" && item.Tool != "eraser" {
		return fmt.Errorf("неизвестный инструмент штриха")
	}
	if len(item.Points) == 0 || len(item.Points) > maxScenePoints {
		return fmt.Errorf("некорректное число точек штриха")
	}
	for _, point := range item.Points {
		if !validPoint(point) {
			return fmt.Errorf("некорректные точки штриха")
		}
	}
	if err := validatePaint("color", item.Color, true); err != nil {
		return err
	}
	if !validPositive(item.Width, maxSceneStrokeWidth) {
		return fmt.Errorf("некорректная толщина штриха")
	}

	return nil
}

func validateSceneText(item *SceneItem) error {
	if strings.TrimSpace(item.Text) == "" || utf8.RuneCountInString(item.Text) > maxSceneTextLength {
		return fmt.Errorf("некорректный текст подписи")
	}
	if item.Start == nil || !validPoint(*item.Start) {
		return fmt.Errorf("некорректная позиция подписи")
	}
	if err := validatePaint("color", item.Color, true); err != nil {
		return err
	}
	if !validPositive(item.FontSize, maxSceneFontSize) {
		return fmt.Errorf("некорректный размер шрифта")
	}

	return nil
}

func validateSceneVector(item *SceneItem) error {
	if len(item.Transform) != 6 {
		return fmt.Errorf("некорректная трансформация объекта")
	}
	for _, value := range item.Transform {
		if !validNumber(value) || math.Abs(value) > maxSceneCoordinate {
			return fmt.Errorf("некорректная трансформация объекта")
		}
	}
	if len(item.Paths) > maxScenePaths {
		return fmt.Errorf("слишком много путей объекта")
	}
	if len(item.Texts) > maxSceneTexts {
		return fmt.Errorf("слишком много текстов объекта")
	}
	if len(item.Paths) == 0 && len(item.Texts) == 0 {
		return fmt.Errorf("векторный объект пуст")
	}
	for _, path := range item.Paths {
		if strings.TrimSpace(path.D) == "" || len(path.D) > maxScenePathData {
			return fmt.Errorf("некорректные данные пути")
		}
		if err := validatePaint("fill", path.Fill, false); err != nil {
			return err
		}
		if err := validatePaint("stroke", path.Stroke, false); err != nil {
			return err
		}
		if path.StrokeWidth < 0 || !validNumber(path.StrokeWidth) || path.StrokeWidth > maxSceneStrokeWidth {
			return fmt.Errorf("некорректная толщина пути")
		}
		if len(path.StrokeLinecap) > maxSceneShapeLength || !validEnum(path.StrokeLinecap, "butt", "round", "square") {
			return fmt.Errorf("некорректное окончание линии")
		}
		if len(path.StrokeLinejoin) > maxSceneShapeLength || !validEnum(path.StrokeLinejoin, "miter", "round", "bevel") {
			return fmt.Errorf("некорректное соединение линии")
		}
		if len(path.FillRule) > maxSceneShapeLength || !validEnum(path.FillRule, "nonzero", "evenodd") {
			return fmt.Errorf("некорректное правило заливки")
		}
		if path.StrokeMiterLimit != nil && (!validNumber(*path.StrokeMiterLimit) || *path.StrokeMiterLimit < 0 || *path.StrokeMiterLimit > maxSceneStrokeWidth) {
			return fmt.Errorf("некорректный предел скоса")
		}
	}
	for _, text := range item.Texts {
		if strings.TrimSpace(text.Text) == "" || utf8.RuneCountInString(text.Text) > maxSceneTextLength {
			return fmt.Errorf("некорректный текст объекта")
		}
		if !validPoint(ScenePoint{X: text.X, Y: text.Y}) {
			return fmt.Errorf("некорректная позиция текста объекта")
		}
		if len(text.FontFamily) > maxSceneFontLength || hasControlChars(text.FontFamily) {
			return fmt.Errorf("некорректная гарнитура объекта")
		}
		if !validPositive(text.FontSize, maxSceneFontSize) {
			return fmt.Errorf("некорректный размер шрифта объекта")
		}
		if err := validatePaint("fill", text.Fill, false); err != nil {
			return err
		}
		if err := validatePaint("stroke", text.Stroke, false); err != nil {
			return err
		}
		if text.StrokeWidth < 0 || !validNumber(text.StrokeWidth) || text.StrokeWidth > maxSceneStrokeWidth {
			return fmt.Errorf("некорректная толщина текста объекта")
		}
		if len(text.FontStyle) > maxSceneShapeLength || !validEnum(text.FontStyle, "normal", "italic", "oblique") {
			return fmt.Errorf("некорректный наклон шрифта")
		}
		if len(text.FontWeight) > maxSceneShapeLength || hasControlChars(text.FontWeight) {
			return fmt.Errorf("некорректная насыщенность шрифта")
		}
	}

	return nil
}

func validNumber(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func validPositive(value, max float64) bool {
	return validNumber(value) && value > 0 && value <= max
}

func validPoint(point ScenePoint) bool {
	return validNumber(point.X) && validNumber(point.Y) &&
		math.Abs(point.X) <= maxSceneCoordinate && math.Abs(point.Y) <= maxSceneCoordinate
}

func validShapeName(shape string) bool {
	switch shape {
	case "line", "rect", "ellipse", "cuboid", "arc", "right-angle", "trapezoid-free",
		"parallelogram", "rhombus", "triangle-acute", "triangle-right", "triangle-right-right",
		"triangle-obtuse", "triangle-obtuse-base", "triangle-obtuse-base-right",
		"trapezoid-isosceles", "trapezoid-right-left", "trapezoid-right-right", "pi":
		return true
	default:
		return false
	}
}

func validEnum(value string, allowed ...string) bool {
	if value == "" {
		return true
	}
	for _, item := range allowed {
		if value == item {
			return true
		}
	}

	return false
}

func validatePaint(name, value string, required bool) error {
	if value == "" {
		if required {
			return fmt.Errorf("не задан цвет %s", name)
		}
		return nil
	}
	if len(value) > maxScenePaintLength || hasControlChars(value) {
		return fmt.Errorf("некорректный цвет %s", name)
	}
	lower := strings.ToLower(value)
	if strings.Contains(lower, "url(") || strings.Contains(lower, "javascript:") {
		return fmt.Errorf("некорректный цвет %s", name)
	}

	return nil
}

func hasControlChars(value string) bool {
	for _, char := range value {
		if char < 0x20 || char == 0x7f {
			return true
		}
	}

	return false
}

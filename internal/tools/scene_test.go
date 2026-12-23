package tools

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const validSceneJSON = `{
  "version": 1,
  "canvas": {"width": 320, "height": 200},
  "items": [
    {
      "id": "018f0000-0000-7000-8000-000000000001",
      "type": "shape",
      "shape": "line",
      "start": {"x": 1, "y": 2},
      "end": {"x": 30, "y": 40},
      "color": "#111111",
      "width": 2
    },
    {
      "id": "018f0000-0000-7000-8000-000000000002",
      "type": "vector",
      "transform": [1, 0, 0, 1, 0, 0],
      "paths": [
        {"d": "M0 0L10 10Z", "fill": "none", "stroke": "rgb(0%,0%,0%)", "strokeWidth": 0.5}
      ],
      "texts": [
        {"x": 4, "y": 8, "text": "x", "fontFamily": "serif", "fontSize": 9.96, "fill": "#000000"}
      ]
    }
  ]
}`

func TestParseScene(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		wantNil bool
		wantErr string
	}{
		{name: "корректная сцена", raw: validSceneJSON},
		{name: "отсутствует", raw: "", wantNil: true},
		{name: "null", raw: "null", wantNil: true},
		{name: "неизвестная версия", raw: `{"version":2,"canvas":{"width":320,"height":200},"items":[]}`, wantErr: "версия"},
		{name: "версия не указана", raw: `{"canvas":{"width":320,"height":200},"items":[]}`, wantErr: "версия"},
		{name: "нулевой холст", raw: `{"version":1,"canvas":{"width":0,"height":200},"items":[]}`, wantErr: "ширина"},
		{name: "огромный холст", raw: `{"version":1,"canvas":{"width":20000,"height":200},"items":[]}`, wantErr: "ширина"},
		{name: "не объект", raw: `[]`, wantErr: "некорректная"},
		{name: "некорректный JSON", raw: `{"version":`, wantErr: "некорректная"},
		{name: "неизвестное поле сцены", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[],"extra":1}`, wantErr: "некорректная"},
		{name: "неизвестное поле объекта", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"shape","shape":"line","start":{"x":0,"y":0},"end":{"x":1,"y":1},"color":"#111","width":1,"extra":1}]}`, wantErr: "некорректная"},
		{name: "неизвестный тип", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"image"}]}`, wantErr: "тип"},
		{name: "некорректный id", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"1","type":"text","text":"A","start":{"x":0,"y":0},"color":"#111","fontSize":10}]}`, wantErr: "идентификатор"},
		{name: "повтор id", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"text","text":"A","start":{"x":0,"y":0},"color":"#111","fontSize":10},{"id":"018f0000-0000-7000-8000-000000000001","type":"text","text":"B","start":{"x":0,"y":0},"color":"#111","fontSize":10}]}`, wantErr: "повторяется"},
		{name: "неизвестная фигура", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"shape","shape":"star","start":{"x":0,"y":0},"end":{"x":1,"y":1},"color":"#111","width":1}]}`, wantErr: "фигура"},
		{name: "нет конца фигуры", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"shape","shape":"line","start":{"x":0,"y":0},"color":"#111","width":1}]}`, wantErr: "конец"},
		{name: "нулевая толщина", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"shape","shape":"line","start":{"x":0,"y":0},"end":{"x":1,"y":1},"color":"#111","width":0}]}`, wantErr: "толщина"},
		{name: "некорректный цвет", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"text","text":"A","start":{"x":0,"y":0},"color":"url(https://evil.example/a)","fontSize":10}]}`, wantErr: "цвет"},
		{name: "штрих без точек", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"stroke","tool":"pen","color":"#111","width":1}]}`, wantErr: "точек"},
		{name: "неизвестный инструмент штриха", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"stroke","tool":"brush","color":"#111","width":1,"points":[{"x":0,"y":0}]}]}`, wantErr: "инструмент"},
		{name: "пустой текст", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"text","text":" ","start":{"x":0,"y":0},"color":"#111","fontSize":10}]}`, wantErr: "текст"},
		{name: "нулевой шрифт", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"text","text":"A","start":{"x":0,"y":0},"color":"#111","fontSize":0}]}`, wantErr: "шрифт"},
		{name: "короткая трансформация", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"vector","transform":[1,0,0,1],"paths":[{"d":"M0 0"}]}]}`, wantErr: "трансформация"},
		{name: "пустой вектор", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"vector","transform":[1,0,0,1,0,0]}]}`, wantErr: "пуст"},
		{name: "пустой путь", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"vector","transform":[1,0,0,1,0,0],"paths":[{"d":" "}]}]}`, wantErr: "пути"},
		{name: "слишком длинный путь", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"vector","transform":[1,0,0,1,0,0],"paths":[{"d":"` + strings.Repeat("M0 0", 6000) + `"}]}]}`, wantErr: "пути"},
		{name: "некорректная заливка", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"vector","transform":[1,0,0,1,0,0],"paths":[{"d":"M0 0","fill":"url(#grad)"}]}]}`, wantErr: "цвет"},
		{name: "некорректное окончание линии", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"vector","transform":[1,0,0,1,0,0],"paths":[{"d":"M0 0","strokeLinecap":"evil"}]}]}`, wantErr: "окончание"},
		{name: "неизвестное поле вектора", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"vector","transform":[1,0,0,1,0,0],"paths":[{"d":"M0 0","extra":1}]}]}`, wantErr: "некорректная"},
		{name: "переполнение числа", raw: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"text","text":"A","start":{"x":1e999,"y":0},"color":"#111","fontSize":10}]}`, wantErr: "некорректная"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scene, err := ParseScene(json.RawMessage(tt.raw))
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("ожидалась ошибка, получена сцена %+v", scene)
				}
				if !errors.Is(err, ErrInvalid) {
					t.Fatalf("ошибка = %v, ожидалась ErrInvalid", err)
				}
				var fieldErr *FieldError
				if !errors.As(err, &fieldErr) || fieldErr.Field != "scene" {
					t.Fatalf("ожидалась ошибка поля scene, получено %v", err)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("сообщение %q не содержит %q", err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if tt.wantNil {
				if scene != nil {
					t.Fatalf("сцена = %+v, ожидалось отсутствие", scene)
				}
				return
			}
			if scene == nil || scene.Version != SceneVersion || len(scene.Items) != 2 {
				t.Fatalf("сцена = %+v", scene)
			}
		})
	}
}

func TestParseScenePiShape(t *testing.T) {
	const itemPrefix = `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"shape","shape":`
	tests := []struct {
		name    string
		item    string
		wantErr string
	}{
		{
			name: "знак π сохраняется",
			item: `"pi","start":{"x":10,"y":20},"end":{"x":34,"y":44},"color":"#111111","width":1}`,
		},
		{name: "неизвестное имя фигуры", item: `"π","start":{"x":10,"y":20},"end":{"x":34,"y":44},"color":"#111111","width":1}`, wantErr: "фигура"},
		{name: "нет конца знака", item: `"pi","start":{"x":10,"y":20},"color":"#111111","width":1}`, wantErr: "конец"},
		{name: "некорректные координаты", item: `"pi","start":{"x":10,"y":20},"end":{"x":1e999,"y":44},"color":"#111111","width":1}`, wantErr: "некорректная"},
		{name: "не задан цвет", item: `"pi","start":{"x":10,"y":20},"end":{"x":34,"y":44},"width":1}`, wantErr: "цвет"},
		{name: "некорректный цвет", item: `"pi","start":{"x":10,"y":20},"end":{"x":34,"y":44},"color":"url(#evil)","width":1}`, wantErr: "цвет"},
		{name: "нулевая толщина", item: `"pi","start":{"x":10,"y":20},"end":{"x":34,"y":44},"color":"#111111","width":0}`, wantErr: "толщина"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := itemPrefix + tt.item + `]}`
			scene, err := ParseScene(json.RawMessage(raw))
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("ожидалась ошибка, получена сцена %+v", scene)
				}
				if !errors.Is(err, ErrInvalid) {
					t.Fatalf("ошибка = %v, ожидалась ErrInvalid", err)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("сообщение %q не содержит %q", err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if scene == nil || len(scene.Items) != 1 || scene.Items[0].Shape != "pi" {
				t.Fatalf("сцена = %+v", scene)
			}
		})
	}
}

func TestParseSceneLimits(t *testing.T) {
	t.Run("слишком большой JSON", func(t *testing.T) {
		raw := `{"version":1,"canvas":{"width":320,"height":200},"items":[],"pad":"` + strings.Repeat("x", maxSceneBytes) + `"}`
		if _, err := ParseScene(json.RawMessage(raw)); err == nil {
			t.Fatal("ожидалась ошибка")
		}
	})

	t.Run("слишком много объектов", func(t *testing.T) {
		items := make([]map[string]any, 0, maxSceneItems+1)
		for i := 0; i <= maxSceneItems; i++ {
			items = append(items, map[string]any{
				"id":       newSceneTestID(i),
				"type":     "text",
				"text":     "A",
				"start":    map[string]float64{"x": 0, "y": 0},
				"color":    "#111111",
				"fontSize": 10,
			})
		}
		raw, err := json.Marshal(map[string]any{
			"version": 1,
			"canvas":  map[string]float64{"width": 320, "height": 200},
			"items":   items,
		})
		if err != nil {
			t.Fatalf("собрать сцену: %v", err)
		}
		if _, err := ParseScene(raw); err == nil || !strings.Contains(err.Error(), "много") {
			t.Fatalf("ошибка = %v", err)
		}
	})
}

func newSceneTestID(index int) string {
	const hex = "0123456789abcdef"
	value := index
	chars := make([]byte, 12)
	for i := len(chars) - 1; i >= 0; i-- {
		chars[i] = hex[value%16]
		value /= 16
	}

	return "018f0000-0000-7000-8000-" + string(chars)
}

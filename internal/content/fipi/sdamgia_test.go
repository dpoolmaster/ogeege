package fipi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestParseSdamgiaSearch(t *testing.T) {
	raw, err := os.ReadFile("testdata/sdamgia_search.html")
	if err != nil {
		t.Fatalf("прочитать фикстуру: %v", err)
	}

	matches, err := ParseSdamgiaSearch("https://oge.sdamgia.ru", raw)
	if err != nil {
		t.Fatalf("разобрать поиск: %v", err)
	}
	// Задания со старой подписью «Тип Д38 C6» не являются позицией КИМ
	// и отбрасываются, поэтому находится только одно задание.
	if len(matches) != 1 {
		t.Fatalf("найдено заданий = %d, ожидалось 1", len(matches))
	}

	first := matches[0]
	if first.Number != 23 {
		t.Fatalf("номер задания = %d, ожидался 23", first.Number)
	}
	if first.KESCode != "7.2" {
		t.Fatalf("код КЭС = %q, ожидался 7.2", first.KESCode)
	}
	if first.URL != "https://oge.sdamgia.ru/problem?id=50" {
		t.Fatalf("ссылка = %q", first.URL)
	}
	if first.StatementMD == "" {
		t.Fatal("условие пустое")
	}
}

func TestSdamgiaResolverResolve(t *testing.T) {
	raw, err := os.ReadFile("testdata/sdamgia_search.html")
	if err != nil {
		t.Fatalf("прочитать фикстуру: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(raw)
	}))
	defer server.Close()

	client := NewClient(Options{
		BaseURL:     server.URL,
		MaxAttempts: 2,
		Sleep:       func(context.Context, time.Duration) error { return nil },
	})
	resolver := NewSdamgiaResolver(client, server.URL)

	number, found, err := resolver.Resolve(context.Background(), "В прямоугольном треугольнике ABC с прямым углом C известны катеты: AC = 6, BC = 8 . Найдите медиану CK этого треугольника.", []string{"7.2"})
	if err != nil {
		t.Fatalf("определить номер: %v", err)
	}
	if !found {
		t.Fatal("номер задания не найден")
	}
	if number != 23 {
		t.Fatalf("номер задания = %d, ожидался 23", number)
	}
}

func TestSdamgiaResolverResolveNoMatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html><body>нет результатов</body></html>"))
	}))
	defer server.Close()

	client := NewClient(Options{
		BaseURL:     server.URL,
		MaxAttempts: 2,
		Sleep:       func(context.Context, time.Duration) error { return nil },
	})
	resolver := NewSdamgiaResolver(client, server.URL)

	if _, found, err := resolver.Resolve(context.Background(), "любое условие", nil); err != nil {
		t.Fatalf("определить номер: %v", err)
	} else if found {
		t.Fatal("не ожидалось совпадение")
	}
}

func TestPositionPattern(t *testing.T) {
	tests := []struct {
		label  string
		want   int
		expect bool
	}{
		{label: "Тип 23 № 50", want: 23, expect: true},
		{label: "Тип 19 № 450517", want: 19, expect: true},
		{label: "Тип Д38 C6 № 52", expect: false},
		{label: "Тип Д24 № 66", expect: false},
		{label: "Номер: 45B944", expect: false},
	}

	for _, tt := range tests {
		position := positionPattern.FindStringSubmatch(tt.label)
		if tt.expect {
			if len(position) != 2 {
				t.Fatalf("%q: код позиции не найден", tt.label)
			}
			if position[1] != itoa(tt.want) {
				t.Fatalf("%q: номер = %q, ожидался %d", tt.label, position[1], tt.want)
			}
			continue
		}
		if len(position) == 2 {
			t.Fatalf("%q: не ожидался номер позиции, получено %q", tt.label, position[1])
		}
	}
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}

	return digits
}

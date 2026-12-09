package notify

import (
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// InAppItemView содержит данные одного уведомления для шаблона.
type InAppItemView struct {
	ID        uuid.UUID
	Title     string
	Body      string
	Link      string
	CreatedAt string
	Unread    bool
}

// InAppPageData содержит данные страницы ленты.
type InAppPageData struct {
	Brand      string
	Items      []InAppItemView
	Unread     int
	NextCursor string
	Error      string
	CSRF       string
}

func newInAppPageData(brand string, items []InAppNotification, unread int, next *InAppCursor, csrf string) InAppPageData {
	views := make([]InAppItemView, 0, len(items))
	for _, item := range items {
		views = append(views, InAppItemView{
			ID:        item.ID,
			Title:     item.Title,
			Body:      item.Body,
			Link:      item.Link,
			CreatedAt: item.CreatedAt.Local().Format("02.01.2006 15:04"),
			Unread:    item.ReadAt == nil,
		})
	}

	data := InAppPageData{
		Brand:  brand,
		Items:  views,
		Unread: unread,
		CSRF:   csrf,
	}
	if next != nil {
		data.NextCursor = encodeCursor(next)
	}

	return data
}

// encodeCursor кодирует позицию ленты в строку запроса.
func encodeCursor(cursor *InAppCursor) string {
	if cursor == nil {
		return ""
	}

	return strconv.FormatInt(cursor.CreatedAt.UnixNano(), 10) + "_" + cursor.ID.String()
}

// decodeCursor разбирает курсор; некорректное значение означает первую страницу.
func decodeCursor(raw string) *InAppCursor {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}

	createdAtRaw, idRaw, found := strings.Cut(raw, "_")
	if !found {
		return nil
	}

	nanos, err := strconv.ParseInt(createdAtRaw, 10, 64)
	if err != nil {
		return nil
	}
	id, err := uuid.Parse(idRaw)
	if err != nil {
		return nil
	}

	return &InAppCursor{CreatedAt: time.Unix(0, nanos), ID: id}
}

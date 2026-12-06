package httpserver

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// WriteDeadline продлевает срок записи ответа для длительных маршрутов.
//
// http.Server.WriteTimeout ограничивает весь цикл обработки запроса, поэтому
// маршрут, который дольше серверного лимита ждёт внешнюю систему (например,
// модель AI), обрывается уже после успешной обработки: клиент получает пустой
// ответ. Для таких маршрутов дедлайн продлевается явно, остальные остаются
// под серверным лимитом.
func WriteDeadline(routeLimits map[string]time.Duration, logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limit, ok := routeLimits[c.FullPath()]; ok && limit > 0 {
			controller := http.NewResponseController(c.Writer)
			if err := controller.SetWriteDeadline(time.Now().Add(limit)); err != nil && logger != nil {
				// Некоторые обёртки не поддерживают дедлайны; запрос продолжается
				// с серверным лимитом.
				logger.Debug("не удалось продлить срок записи ответа", "path", c.FullPath(), "error", err)
			}
		}
		c.Next()
	}
}

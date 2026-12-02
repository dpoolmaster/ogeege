package httpserver

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// BodyLimit ограничивает размер тела запроса.
// Для маршрутов из routeLimits действует отдельный лимит, остальные получают defaultMax.
func BodyLimit(defaultMax int64, routeLimits map[string]int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		maxBytes := defaultMax
		if limit, ok := routeLimits[c.FullPath()]; ok {
			maxBytes = limit
		}
		if maxBytes <= 0 {
			c.Next()
			return
		}

		if c.Request.ContentLength > maxBytes {
			AbortWithError(c, http.StatusRequestEntityTooLarge, "bad_request", "Размер тела запроса превышает допустимый")
			return
		}

		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		c.Next()
	}
}

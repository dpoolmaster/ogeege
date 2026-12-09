package render

import (
	"embed"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	stylesPath     = "/static/app.css"
	trialTimerPath = "/static/trial-timer.js"
	fontsPrefix    = "/static/fonts/"
	faviconPath    = "/favicon.svg"
	fontsDirName   = "fonts"
	picoPrefix     = "/static/pico/"
	katexPrefix    = "/static/katex/"
)

//go:embed assets
var assetsFS embed.FS

// StylesHandler отдаёт общий CSS приложения.
func StylesHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		data, err := assetsFS.ReadFile("assets/app.css")
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "public, max-age=86400")
		c.Data(http.StatusOK, "text/css; charset=utf-8", data)
	}
}

// TrialTimerHandler отдаёт информационный таймер пробника.
func TrialTimerHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		data, err := assetsFS.ReadFile("assets/trial-timer.js")
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "public, max-age=86400")
		c.Data(http.StatusOK, "text/javascript; charset=utf-8", data)
	}
}

// FontsHandler отдаёт self-hosted шрифты.
func FontsHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		name := path.Clean(strings.TrimPrefix(c.Param("file"), "/"))
		if name == "." || strings.HasPrefix(name, "..") || strings.Contains(name, "/") {
			c.Status(http.StatusNotFound)
			return
		}

		data, err := assetsFS.ReadFile("assets/" + fontsDirName + "/" + name)
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}

		contentType := mime.TypeByExtension(path.Ext(name))
		if contentType == "" {
			contentType = "font/woff2"
		}
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
		c.Data(http.StatusOK, contentType, data)
	}
}

// FaviconHandler отдаёт favicon в формате SVG.
func FaviconHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		data, err := assetsFS.ReadFile("assets/favicon.svg")
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "public, max-age=86400")
		c.Data(http.StatusOK, "image/svg+xml", data)
	}
}

// PicoHandler отдаёт self-host Pico CSS.
func PicoHandler() gin.HandlerFunc {
	return staticHandler("assets/pico")
}

// KaTeXHandler отдаёт self-host KaTeX (стили, скрипты и шрифты).
func KaTeXHandler() gin.HandlerFunc {
	return staticHandler("assets/katex")
}

func staticHandler(root string) gin.HandlerFunc {
	return func(c *gin.Context) {
		name := strings.TrimPrefix(c.Param("file"), "/")
		cleaned := path.Clean("/" + name)
		if cleaned == "/" || strings.Contains(cleaned, "..") {
			c.Status(http.StatusNotFound)
			return
		}

		relative := strings.TrimPrefix(cleaned, "/")
		data, err := assetsFS.ReadFile(root + "/" + relative)
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}

		contentType := mime.TypeByExtension(path.Ext(relative))
		if contentType == "" {
			contentType = fallbackContentType(relative)
		}
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
		c.Data(http.StatusOK, contentType, data)
	}
}

func fallbackContentType(name string) string {
	switch path.Ext(name) {
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}

// PicoStylesPath возвращает путь к self-host Pico CSS.
func PicoStylesPath() string {
	return picoPrefix + "pico.min.css"
}

// KaTeXStylesPath возвращает путь к self-host стилям KaTeX.
func KaTeXStylesPath() string {
	return katexPrefix + "katex.min.css"
}

// KaTeXScriptPath возвращает путь к self-host скрипту KaTeX.
func KaTeXScriptPath() string {
	return katexPrefix + "katex.min.js"
}

// KaTeXAutoRenderPath возвращает путь к скрипту авторазметки KaTeX.
func KaTeXAutoRenderPath() string {
	return katexPrefix + "contrib/auto-render.min.js"
}

// StylesPath возвращает путь к общему CSS для подключения в layout.
func StylesPath() string {
	return stylesPath
}

// TrialTimerPath возвращает путь к скрипту таймера пробника.
func TrialTimerPath() string {
	return trialTimerPath
}

// FontsPath возвращает путь к self-hosted шрифту.
func FontsPath(name string) string {
	return fontsPrefix + name
}

// FaviconPath возвращает путь к favicon.
func FaviconPath() string {
	return faviconPath
}

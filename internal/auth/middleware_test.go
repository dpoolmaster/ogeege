package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/shared/render"
)

func TestRequireRole(t *testing.T) {
	tests := []struct {
		name       string
		role       Role
		wantStatus int
	}{
		{name: "ученик", role: RoleStudent, wantStatus: http.StatusForbidden},
		{name: "родитель", role: RoleParent, wantStatus: http.StatusForbidden},
		{name: "методист", role: RoleMethodist, wantStatus: http.StatusForbidden},
		{name: "администратор", role: RoleAdmin, wantStatus: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.GET("/admin",
				func(c *gin.Context) {
					c.Set(userContextKey, &User{Role: tt.role})
					c.Next()
				},
				RequireRole(RoleAdmin),
				func(c *gin.Context) { c.Status(http.StatusOK) },
			)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))

			if rec.Code != tt.wantStatus {
				t.Fatalf("статус = %d, ожидался %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

func TestRequireRoleWithoutAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/admin", RequireRole(RoleAdmin), func(c *gin.Context) { c.Status(http.StatusOK) })

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("статус = %d", rec.Code)
	}
}

func TestRequireRolePage(t *testing.T) {
	tests := []struct {
		name       string
		role       Role
		wantStatus int
	}{
		{name: "ученик", role: RoleStudent, wantStatus: http.StatusForbidden},
		{name: "родитель", role: RoleParent, wantStatus: http.StatusForbidden},
		{name: "методист", role: RoleMethodist, wantStatus: http.StatusOK},
		{name: "администратор", role: RoleAdmin, wantStatus: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.GET("/admin",
				func(c *gin.Context) {
					c.Set(userContextKey, &User{Role: tt.role})
					c.Next()
				},
				RequireRolePage("Верно", RoleMethodist, RoleAdmin),
				func(c *gin.Context) { c.Status(http.StatusOK) },
			)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))

			if rec.Code != tt.wantStatus {
				t.Fatalf("статус = %d, ожидался %d", rec.Code, tt.wantStatus)
			}
			if tt.wantStatus == http.StatusForbidden && !strings.Contains(rec.Body.String(), "Доступ запрещён") {
				t.Fatalf("тело ответа не содержит сообщение об отказе: %s", rec.Body.String())
			}
		})
	}
}

func TestRequireRolePageWithoutAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/admin", RequireRolePage("Верно", RoleMethodist, RoleAdmin), func(c *gin.Context) { c.Status(http.StatusOK) })

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("статус = %d, ожидался %d", rec.Code, http.StatusSeeOther)
	}
	if location := rec.Header().Get("Location"); location != "/login" {
		t.Fatalf("Location = %q, ожидался /login", location)
	}
}

// TestCabinetRoleIsolation проверяет, что ученик и родитель не открывают чужой кабинет.
func TestCabinetRoleIsolation(t *testing.T) {
	tests := []struct {
		name       string
		role       Role
		path       string
		wantStatus int
	}{
		{name: "ученик в учебном маршруте", role: RoleStudent, path: "/app", wantStatus: http.StatusOK},
		{name: "ученик в кабинете родителя", role: RoleStudent, path: "/parent", wantStatus: http.StatusForbidden},
		{name: "родитель в учебном маршруте", role: RoleParent, path: "/app", wantStatus: http.StatusForbidden},
		{name: "родитель в своём кабинете", role: RoleParent, path: "/parent", wantStatus: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.Use(func(c *gin.Context) {
				c.Set(userContextKey, &User{ID: uuid.New(), Role: tt.role, Status: StatusActive})
				c.Next()
			})
			appGroup := router.Group("/app", RequireRolePage("Верно", RoleStudent))
			appGroup.GET("", func(c *gin.Context) { c.Status(http.StatusOK) })
			parentGroup := router.Group("/parent", RequireRolePage("Верно", RoleParent))
			parentGroup.GET("", func(c *gin.Context) { c.Status(http.StatusOK) })

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))

			if rec.Code != tt.wantStatus {
				t.Fatalf("статус = %d, ожидался %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

// TestLoginRedirectKeepsLocalNext проверяет, что неаутентифицированный переход
// на закрытую страницу ведёт на вход с безопасным адресом возврата.
func TestLoginRedirectKeepsLocalNext(t *testing.T) {
	env := newTestEnv()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/app/progress", AuthPage(env.service), func(c *gin.Context) { c.Status(http.StatusOK) })

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/progress", nil))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("статус = %d", rec.Code)
	}
	if location := rec.Header().Get("Location"); location != "/login?next=%2Fapp%2Fprogress" {
		t.Fatalf("Location = %q", location)
	}
}

func TestAuthMiddleware(t *testing.T) {
	env := newTestEnv()
	user := env.register(t)
	env.verify(t, user)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/protected", Auth(env.service), func(c *gin.Context) { c.Status(http.StatusOK) })

	_, token, err := env.service.Login(t.Context(), "student@example.ru", "strong-password", "127.0.0.1", "agent")
	if err != nil {
		t.Fatalf("вход: %v", err)
	}

	t.Run("действующая сессия", func(t *testing.T) {
		rec := performWithCookie(t, router, token)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("истёкшая сессия", func(t *testing.T) {
		env.clock.Advance(SessionDuration + time.Minute)
		rec := performWithCookie(t, router, token)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("статус = %d", rec.Code)
		}
		env.clock.Advance(-(SessionDuration + time.Minute))
	})

	t.Run("отозванная сессия", func(t *testing.T) {
		session, err := env.repo.GetSessionByTokenHash(t.Context(), nil, HashToken(token))
		if err != nil {
			t.Fatalf("сессия: %v", err)
		}
		if err := env.service.Logout(t.Context(), session.ID); err != nil {
			t.Fatalf("выход: %v", err)
		}
		rec := performWithCookie(t, router, token)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("без cookie", func(t *testing.T) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/protected", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("статус = %d", rec.Code)
		}
	})
}

func TestSessionCookieAttributes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)

	SetSessionCookie(c, "session-token")

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookie = %d", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != SessionCookieName {
		t.Fatalf("имя = %q", cookie.Name)
	}
	if !cookie.HttpOnly {
		t.Fatal("cookie не HttpOnly")
	}
	if !cookie.Secure {
		t.Fatal("cookie не Secure")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("SameSite = %v", cookie.SameSite)
	}
	if cookie.Path != "/" {
		t.Fatalf("Path = %q", cookie.Path)
	}
}

func performWithCookie(t *testing.T, router *gin.Engine, token string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

func TestMethodistDeniedAdminCapabilities(t *testing.T) {
	gin.SetMode(gin.TestMode)

	routes := []string{"/admin/users/roles", "/admin/billing"}
	for _, route := range routes {
		t.Run(route, func(t *testing.T) {
			router := gin.New()
			router.GET(route,
				func(c *gin.Context) {
					c.Set(userContextKey, &User{Role: RoleMethodist})
					c.Next()
				},
				RequireRole(RoleAdmin),
				func(c *gin.Context) { c.Status(http.StatusOK) },
			)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, route, nil))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("методист получил статус %d", rec.Code)
			}
		})
	}
}

func TestOptionalAuth(t *testing.T) {
	env := newTestEnv()
	user := env.register(t)
	env.verify(t, user)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/public", OptionalAuth(env.service), func(c *gin.Context) {
		if _, ok := CurrentUser(c); ok {
			c.String(http.StatusOK, "user")
			return
		}
		c.String(http.StatusOK, "anonymous")
	})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/public", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "anonymous" {
		t.Fatalf("аноним: %d %q", rec.Code, rec.Body.String())
	}

	_, token, err := env.service.Login(t.Context(), "student@example.ru", "strong-password", "127.0.0.1", "agent")
	if err != nil {
		t.Fatalf("вход: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/public", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "user" {
		t.Fatalf("аутентификация: %d %q", rec.Code, rec.Body.String())
	}
}

func TestWithSiteViewerPutsEmailIntoRenderContext(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var got render.SiteViewer
	router := gin.New()
	router.GET("/app", func(c *gin.Context) {
		withSiteViewer(c, &User{Email: "student@example.ru"})
		got = render.SiteViewerFrom(c.Request.Context())
		c.Status(http.StatusOK)
	})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app", nil))

	if !got.SignedIn || got.Label != "student@example.ru" {
		t.Fatalf("контекст рендера = %+v, ожидался email пользователя", got)
	}
	if label := got.LinkLabel(); label != "student@example.ru" {
		t.Fatalf("подпись ссылки = %q", label)
	}
}

package maintenance

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/shared/httpserver"
)

func newHandlerRouter(service *Service, user *auth.User) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/api/admin", func(c *gin.Context) {
		if user != nil {
			auth.WithUser(c, user)
		}
		c.Next()
	}, auth.RequireRole(auth.RoleAdmin))
	NewHandler(service, nil).Register(group)

	return router
}

func adminUser(role auth.Role) *auth.User {
	return &auth.User{
		ID:     uuid.Must(uuid.NewV7()),
		Email:  "admin@example.ru",
		Role:   role,
		Status: auth.StatusActive,
	}
}

func doRequest(t *testing.T, router *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()

	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

func TestHandlerAccess(t *testing.T) {
	fixture := newServiceFixture(t)

	admin := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))
	if rec := doRequest(t, admin, http.MethodGet, "/api/admin/maintenance/backup", nil); rec.Code != http.StatusOK {
		t.Fatalf("администратор: код %d, тело %s", rec.Code, rec.Body.String())
	}

	methodist := newHandlerRouter(fixture.service, adminUser(auth.RoleMethodist))
	if rec := doRequest(t, methodist, http.MethodGet, "/api/admin/maintenance/backup", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("методист: код %d", rec.Code)
	}

	anonymous := newHandlerRouter(fixture.service, nil)
	if rec := doRequest(t, anonymous, http.MethodGet, "/api/admin/maintenance/backup", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("аноним: код %d", rec.Code)
	}
}

func TestHandlerGetSettingsAvailability(t *testing.T) {
	fixture := newServiceFixture(t)
	fixture.runner.available = false
	fixture.runner.reason = "pg_dump не найден"
	router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))

	rec := doRequest(t, router, http.MethodGet, "/api/admin/maintenance/backup", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("код %d", rec.Code)
	}

	var response settingsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Available || response.UnavailableReason != "pg_dump не найден" {
		t.Fatalf("ответ = %+v", response)
	}
}

func TestHandlerUpdateSettings(t *testing.T) {
	fixture := newServiceFixture(t)
	router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))

	invalid := doRequest(t, router, http.MethodPut, "/api/admin/maintenance/backup", settingsRequest{
		Enabled: true, TimeOfDay: "03:00", Timezone: "Europe/Moscow", RetentionDays: 0,
	})
	if invalid.Code != http.StatusUnprocessableEntity {
		t.Fatalf("некорректные настройки: код %d", invalid.Code)
	}
	if !strings.Contains(invalid.Body.String(), "retention_days") {
		t.Fatalf("нет ошибки поля: %s", invalid.Body.String())
	}

	valid := doRequest(t, router, http.MethodPut, "/api/admin/maintenance/backup", settingsRequest{
		Enabled: true, TimeOfDay: "04:15", Timezone: "Europe/Moscow", RetentionDays: 14, Format: FormatPlain,
	})
	if valid.Code != http.StatusOK {
		t.Fatalf("корректные настройки: код %d, тело %s", valid.Code, valid.Body.String())
	}
	if fixture.repo.settings[KindDatabase].TimeOfDay != "04:15" || fixture.repo.settings[KindDatabase].RetentionDays != 14 || fixture.repo.settings[KindDatabase].Format != FormatPlain {
		t.Fatalf("настройки не сохранены: %+v", fixture.repo.settings[KindDatabase])
	}
}

func TestHandlerStartRun(t *testing.T) {
	t.Run("принят", func(t *testing.T) {
		fixture := newServiceFixture(t)
		router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))
		rec := doRequest(t, router, http.MethodPost, "/api/admin/maintenance/backup/runs", nil)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("код %d, тело %s", rec.Code, rec.Body.String())
		}
		if len(fixture.repo.runs) != 1 {
			t.Fatal("запуск не создан")
		}
	})

	t.Run("активный запуск", func(t *testing.T) {
		fixture := newServiceFixture(t)
		fixture.repo.runs[uuid.Must(uuid.NewV7())] = &BackupRun{Kind: KindDatabase, Status: StatusRunning}
		router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))
		rec := doRequest(t, router, http.MethodPost, "/api/admin/maintenance/backup/runs", nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("код %d, тело %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("недоступно", func(t *testing.T) {
		fixture := newServiceFixture(t)
		fixture.runner.available = false
		fixture.runner.reason = "pg_dump не найден"
		router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))
		rec := doRequest(t, router, http.MethodPost, "/api/admin/maintenance/backup/runs", nil)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("код %d, тело %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "pg_dump") {
			t.Fatalf("нет причины: %s", rec.Body.String())
		}
	})
}

func TestHandlerListRuns(t *testing.T) {
	fixture := newServiceFixture(t)
	router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))

	empty := doRequest(t, router, http.MethodGet, "/api/admin/maintenance/backup/runs", nil)
	if empty.Code != http.StatusOK {
		t.Fatalf("код %d", empty.Code)
	}
	if !strings.Contains(empty.Body.String(), `"items":[]`) {
		t.Fatalf("нет пустого списка: %s", empty.Body.String())
	}

	now := fixture.clk.now
	for i := 0; i < 3; i++ {
		id := uuid.Must(uuid.NewV7())
		fixture.repo.runs[id] = &BackupRun{Kind: KindDatabase, ID: id, CreatedAt: now, Status: StatusSucceeded}
	}
	rec := doRequest(t, router, http.MethodGet, "/api/admin/maintenance/backup/runs?limit=2", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("код %d", rec.Code)
	}
	var response runListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Items) != 2 || response.NextCursor == "" {
		t.Fatalf("пагинация = %+v", response)
	}
}

func TestHandlerDownloadFile(t *testing.T) {
	fixture := newServiceFixture(t)
	fileName := "backup.dump"
	path := filepath.Join(fixture.dir, fileName)
	if err := os.WriteFile(path, []byte("dumpdata"), 0o600); err != nil {
		t.Fatal(err)
	}
	finished := fixture.clk.now
	run := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusSucceeded, FileName: fileName, FinishedAt: &finished}
	fixture.repo.runs[run.ID] = run
	router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))

	rec := doRequest(t, router, http.MethodGet, "/api/admin/maintenance/backup/runs/"+run.ID.String()+"/file", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("код %d, тело %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "dumpdata" {
		t.Fatalf("тело = %q", rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("Content-Disposition = %q", rec.Header().Get("Content-Disposition"))
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
}

func TestHandlerDownloadUnavailable(t *testing.T) {
	fixture := newServiceFixture(t)
	finished := fixture.clk.now
	deleted := fixture.clk.now
	router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))

	deletedRun := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusSucceeded, FileName: "gone.dump", FinishedAt: &finished, FileDeletedAt: &deleted}
	fixture.repo.runs[deletedRun.ID] = deletedRun
	if rec := doRequest(t, router, http.MethodGet, "/api/admin/maintenance/backup/runs/"+deletedRun.ID.String()+"/file", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("удалённый файл: код %d", rec.Code)
	}

	traversal := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusSucceeded, FileName: "../secret", FinishedAt: &finished}
	fixture.repo.runs[traversal.ID] = traversal
	if rec := doRequest(t, router, http.MethodGet, "/api/admin/maintenance/backup/runs/"+traversal.ID.String()+"/file", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("выход за каталог: код %d", rec.Code)
	}

	if rec := doRequest(t, router, http.MethodGet, "/api/admin/maintenance/backup/runs/"+uuid.Must(uuid.NewV7()).String()+"/file", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("отсутствующий запуск: код %d", rec.Code)
	}
}

func TestHandlerDeleteFileIdempotent(t *testing.T) {
	fixture := newServiceFixture(t)
	fileName := "backup.dump"
	if err := os.WriteFile(filepath.Join(fixture.dir, fileName), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	finished := fixture.clk.now
	run := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusSucceeded, FileName: fileName, FinishedAt: &finished}
	fixture.repo.runs[run.ID] = run
	router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))
	path := "/api/admin/maintenance/backup/runs/" + run.ID.String() + "/file"

	if rec := doRequest(t, router, http.MethodDelete, path, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("первое удаление: код %d", rec.Code)
	}
	if rec := doRequest(t, router, http.MethodDelete, path, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("повторное удаление: код %d", rec.Code)
	}
	if len(fixture.audit.calls) != 1 {
		t.Fatalf("записей аудита = %d", len(fixture.audit.calls))
	}
}

func TestHandlerMethodistCannotDelete(t *testing.T) {
	fixture := newServiceFixture(t)
	finished := fixture.clk.now
	run := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusSucceeded, FileName: "x.dump", FinishedAt: &finished}
	fixture.repo.runs[run.ID] = run
	router := newHandlerRouter(fixture.service, adminUser(auth.RoleMethodist))

	rec := doRequest(t, router, http.MethodDelete, "/api/admin/maintenance/backup/runs/"+run.ID.String()+"/file", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("код %d", rec.Code)
	}
}

func TestHandlerGetRunNotFound(t *testing.T) {
	fixture := newServiceFixture(t)
	router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))
	rec := doRequest(t, router, http.MethodGet, "/api/admin/maintenance/backup/runs/"+uuid.Must(uuid.NewV7()).String(), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("код %d", rec.Code)
	}
}

func TestHandlerUpdateSettingsRequiresCSRF(t *testing.T) {
	fixture := newServiceFixture(t)
	user := adminUser(auth.RoleAdmin)
	csrf := httpserver.NewCSRF("test-secret", false, nil)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group(
		"/api/admin",
		csrf.Middleware(),
		func(c *gin.Context) {
			auth.WithUser(c, user)
			c.Next()
		},
		auth.RequireRole(auth.RoleAdmin),
	)
	NewHandler(fixture.service, nil).Register(group)

	rec := doRequest(t, router, http.MethodGet, "/api/admin/maintenance/backup", nil)
	var token string
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "csrf_token" {
			token = cookie.Value
		}
	}
	if token == "" {
		t.Fatal("CSRF-токен не выдан")
	}

	withoutToken := doRequest(t, router, http.MethodPut, "/api/admin/maintenance/backup", settingsRequest{
		Enabled: true, TimeOfDay: "03:00", Timezone: "Europe/Moscow", RetentionDays: 30,
	})
	if withoutToken.Code != http.StatusForbidden {
		t.Fatalf("без CSRF: код %d", withoutToken.Code)
	}

	data, err := json.Marshal(settingsRequest{Enabled: true, TimeOfDay: "03:00", Timezone: "Europe/Moscow", RetentionDays: 30})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/admin/maintenance/backup", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", token)
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})
	withToken := httptest.NewRecorder()
	router.ServeHTTP(withToken, req)
	if withToken.Code != http.StatusOK {
		t.Fatalf("с CSRF: код %d, тело %s", withToken.Code, withToken.Body.String())
	}
}

func TestHandlerFilesAccess(t *testing.T) {
	fixture := newServiceFixture(t)

	admin := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))
	if rec := doRequest(t, admin, http.MethodGet, "/api/admin/maintenance/files", nil); rec.Code != http.StatusOK {
		t.Fatalf("администратор: код %d, тело %s", rec.Code, rec.Body.String())
	}

	methodist := newHandlerRouter(fixture.service, adminUser(auth.RoleMethodist))
	if rec := doRequest(t, methodist, http.MethodGet, "/api/admin/maintenance/files", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("методист: код %d", rec.Code)
	}

	anonymous := newHandlerRouter(fixture.service, nil)
	if rec := doRequest(t, anonymous, http.MethodGet, "/api/admin/maintenance/files", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("аноним: код %d", rec.Code)
	}
}

func TestHandlerFilesSettings(t *testing.T) {
	fixture := newServiceFixture(t)
	router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))

	rec := doRequest(t, router, http.MethodGet, "/api/admin/maintenance/files", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("код %d", rec.Code)
	}
	var response settingsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Kind != string(KindFiles) || response.TimeOfDay != "03:30" {
		t.Fatalf("ответ = %+v", response)
	}

	valid := doRequest(t, router, http.MethodPut, "/api/admin/maintenance/files", settingsRequest{
		Enabled: true, TimeOfDay: "04:45", Timezone: "UTC", RetentionDays: 45, Format: "tar",
	})
	if valid.Code != http.StatusOK {
		t.Fatalf("код %d, тело %s", valid.Code, valid.Body.String())
	}
	if fixture.repo.settings[KindFiles].TimeOfDay != "04:45" || fixture.repo.settings[KindFiles].RetentionDays != 45 {
		t.Fatalf("настройки файлов = %+v", fixture.repo.settings[KindFiles])
	}
	if fixture.repo.settings[KindFiles].Format != FormatCustom {
		t.Fatalf("формат файлов = %q", fixture.repo.settings[KindFiles].Format)
	}
}

func TestHandlerFilesRunsJSON(t *testing.T) {
	fixture := newServiceFixture(t)
	router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))

	accepted := doRequest(t, router, http.MethodPost, "/api/admin/maintenance/files/runs", nil)
	if accepted.Code != http.StatusAccepted {
		t.Fatalf("код %d, тело %s", accepted.Code, accepted.Body.String())
	}
	var created runResponse
	if err := json.Unmarshal(accepted.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Kind != string(KindFiles) {
		t.Fatalf("тип запуска = %q", created.Kind)
	}

	finished := fixture.clk.now
	run := &BackupRun{
		ID: uuid.Must(uuid.NewV7()), Kind: KindFiles, Status: StatusSucceeded,
		ObjectCount: 7, FileName: "files.tar.gz", FinishedAt: &finished,
	}
	fixture.repo.runs[run.ID] = run

	list := doRequest(t, router, http.MethodGet, "/api/admin/maintenance/files/runs", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("код %d", list.Code)
	}
	var response runListResponse
	if err := json.Unmarshal(list.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, item := range response.Items {
		if item.Kind != string(KindFiles) {
			t.Fatalf("чужой тип в списке: %+v", item)
		}
		if item.FileName == "files.tar.gz" {
			found = true
			if item.ObjectCount != 7 {
				t.Fatalf("число объектов = %d", item.ObjectCount)
			}
		}
	}
	if !found {
		t.Fatalf("файловый запуск отсутствует: %+v", response.Items)
	}

	databaseList := doRequest(t, router, http.MethodGet, "/api/admin/maintenance/backup/runs", nil)
	if databaseList.Code != http.StatusOK {
		t.Fatalf("код %d", databaseList.Code)
	}
	if strings.Contains(databaseList.Body.String(), "files.tar.gz") {
		t.Fatalf("файловый запуск попал в список базы: %s", databaseList.Body.String())
	}
}

func TestHandlerFilesKindIsolation(t *testing.T) {
	fixture := newServiceFixture(t)
	fileName := "files.tar.gz"
	if err := os.WriteFile(filepath.Join(fixture.dir, fileName), []byte("archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	finished := fixture.clk.now
	run := &BackupRun{ID: uuid.Must(uuid.NewV7()), Kind: KindFiles, Status: StatusSucceeded, FileName: fileName, FinishedAt: &finished}
	fixture.repo.runs[run.ID] = run
	router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))

	databasePath := "/api/admin/maintenance/backup/runs/" + run.ID.String() + "/file"
	if rec := doRequest(t, router, http.MethodGet, databasePath, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("файловый запуск через маршрут базы: код %d", rec.Code)
	}
	if rec := doRequest(t, router, http.MethodDelete, databasePath, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("удаление файлового запуска через маршрут базы: код %d", rec.Code)
	}

	filesPath := "/api/admin/maintenance/files/runs/" + run.ID.String() + "/file"
	download := doRequest(t, router, http.MethodGet, filesPath, nil)
	if download.Code != http.StatusOK || download.Body.String() != "archive" {
		t.Fatalf("скачивание файла: код %d, тело %s", download.Code, download.Body.String())
	}
	if rec := doRequest(t, router, http.MethodDelete, filesPath, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("удаление файла: код %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(fixture.dir, fileName)); !os.IsNotExist(err) {
		t.Fatal("файл не удалён")
	}
}

func TestHandlerFilesUnavailable(t *testing.T) {
	fixture := newServiceFixture(t)
	fixture.filesRunner.available = false
	fixture.filesRunner.reason = "хранилище недоступно"
	router := newHandlerRouter(fixture.service, adminUser(auth.RoleAdmin))

	rec := doRequest(t, router, http.MethodPost, "/api/admin/maintenance/files/runs", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("код %d, тело %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "хранилище недоступно") {
		t.Fatalf("нет причины: %s", rec.Body.String())
	}
}

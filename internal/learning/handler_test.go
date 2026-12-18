package learning

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/review"
	"oge-ege/internal/shared/httpserver"
	"oge-ege/internal/shared/render/ui"
)

type fakeService struct {
	todayData      TodayData
	todayErr       error
	goalPageData   GoalPageData
	goalPageErr    error
	setupGoalErr   error
	prepareData    DiagnosticStartData
	prepareErr     error
	startSession   *Session
	startErr       error
	practiceData   PracticeStartData
	practiceErr    error
	reviewData     ReviewStartData
	reviewErr      error
	sessionKind    string
	sessionKindErr error
	sessionView    SessionView
	sessionErr     error
	answerResult   AnswerResult
	answerErr      error
	appealErr      error
	reviewItem     *review.QueueItem
	reviewGetErr   error
	trialData      TrialStartData
	trialErr       error
	reviewSession  *Session
	reviewStartErr error
	completeResult *SessionResult
	completeErr    error
	resultView     *ResultView
	resultErr      error
	gapsView       GapMapView
	gapsErr        error
	planView       PlanView
	planErr        error
	replanPlan     *Plan
	replanErr      error
	markErr        error

	theoryCatalog      TheoryCatalogView
	theoryCatalogErr   error
	theoryReader       TheoryReaderView
	theoryReaderErr    error
	completeTheoryErr  error
	completedTheoryIDs []uuid.UUID
}

func (f *fakeService) Today(context.Context, uuid.UUID) (TodayData, error) {
	return f.todayData, f.todayErr
}

func (f *fakeService) GoalPageData(context.Context, uuid.UUID) (GoalPageData, error) {
	return f.goalPageData, f.goalPageErr
}

func (f *fakeService) SetupGoal(context.Context, uuid.UUID, GoalInput) (*Plan, error) {
	return &Plan{}, f.setupGoalErr
}

func (f *fakeService) PrepareDiagnostic(context.Context, uuid.UUID, string) (DiagnosticStartData, error) {
	return f.prepareData, f.prepareErr
}

func (f *fakeService) StartDiagnostic(context.Context, uuid.UUID, string) (*Session, error) {
	return f.startSession, f.startErr
}

func (f *fakeService) PracticeStartData(context.Context, uuid.UUID) (PracticeStartData, error) {
	return f.practiceData, f.practiceErr
}

func (f *fakeService) StartPractice(context.Context, uuid.UUID, PracticeInput) (*Session, error) {
	return f.startSession, f.startErr
}

func (f *fakeService) ReviewStartData(context.Context, uuid.UUID) (ReviewStartData, error) {
	return f.reviewData, f.reviewErr
}

func (f *fakeService) StartReview(context.Context, uuid.UUID) (*Session, error) {
	return f.startSession, f.startErr
}

func (f *fakeService) SessionKind(context.Context, uuid.UUID, uuid.UUID) (string, error) {
	return f.sessionKind, f.sessionKindErr
}

func (f *fakeService) SessionView(context.Context, uuid.UUID, uuid.UUID) (SessionView, error) {
	return f.sessionView, f.sessionErr
}

func (f *fakeService) SaveAnswer(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string) (AnswerResult, error) {
	return f.answerResult, f.answerErr
}

func (f *fakeService) TrialStartData(context.Context, uuid.UUID, string) (TrialStartData, error) {
	return f.trialData, f.trialErr
}

func (f *fakeService) StartTrial(context.Context, uuid.UUID, string) (*Session, error) {
	return f.startSession, f.startErr
}

func (f *fakeService) StartTrialReview(context.Context, uuid.UUID, uuid.UUID) (*Session, error) {
	return f.reviewSession, f.reviewStartErr
}

func (f *fakeService) SaveTrialAnswer(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string) (AnswerResult, error) {
	return f.answerResult, f.answerErr
}

func (f *fakeService) CompleteSession(context.Context, uuid.UUID, uuid.UUID) (*SessionResult, error) {
	return f.completeResult, f.completeErr
}

func (f *fakeService) Result(context.Context, uuid.UUID, uuid.UUID) (*ResultView, error) {
	return f.resultView, f.resultErr
}

func (f *fakeService) SubmitAppeal(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string) (*review.Appeal, error) {
	if f.appealErr != nil {
		return nil, f.appealErr
	}
	return &review.Appeal{ID: uuid.New(), Status: "pending"}, nil
}

func (f *fakeService) ReviewByID(context.Context, uuid.UUID, uuid.UUID) (*review.QueueItem, error) {
	if f.reviewGetErr != nil {
		return nil, f.reviewGetErr
	}
	if f.reviewItem == nil {
		return nil, ErrNotFound
	}
	return f.reviewItem, nil
}

func (f *fakeService) Gaps(context.Context, uuid.UUID) (GapMapView, error) {
	return f.gapsView, f.gapsErr
}

func (f *fakeService) PlanView(context.Context, uuid.UUID) (PlanView, error) {
	return f.planView, f.planErr
}

func (f *fakeService) Replan(context.Context, uuid.UUID) (*Plan, error) {
	return f.replanPlan, f.replanErr
}

func (f *fakeService) MarkItemDone(context.Context, uuid.UUID, uuid.UUID) error {
	return f.markErr
}

func (f *fakeService) TheoryCatalog(context.Context, uuid.UUID, string) (TheoryCatalogView, error) {
	return f.theoryCatalog, f.theoryCatalogErr
}

func (f *fakeService) TheoryReader(context.Context, uuid.UUID, uuid.UUID, *uuid.UUID) (TheoryReaderView, error) {
	return f.theoryReader, f.theoryReaderErr
}

func (f *fakeService) CompleteTheoryItem(_ context.Context, _ uuid.UUID, itemID uuid.UUID) error {
	if f.completeTheoryErr != nil {
		return f.completeTheoryErr
	}
	f.completedTheoryIDs = append(f.completedTheoryIDs, itemID)

	return nil
}

func newTestHandler(service ServiceAPI) *Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	return NewHandler(service, nil, logger, "Верно")
}

func testContext(method, target string, body io.Reader) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(method, target, body)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	context.Request = request

	return context, recorder
}

func withUser(context *gin.Context) {
	auth.WithUser(context, &auth.User{ID: uuid.New(), Role: auth.RoleStudent, Status: auth.StatusActive})
}

func TestShowTodayRedirectsAnonymous(t *testing.T) {
	handler := newTestHandler(&fakeService{})
	context, recorder := testContext(http.MethodGet, "/app", nil)

	handler.ShowToday(context)

	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("статус = %d, ожидался 303", recorder.Code)
	}
	if recorder.Header().Get("Location") != "/login" {
		t.Fatalf("редирект = %q", recorder.Header().Get("Location"))
	}
}

func TestShowTodayRendersSingleHeading(t *testing.T) {
	handler := newTestHandler(&fakeService{todayData: TodayData{
		HasGoal:  true,
		NextStep: "Изучите теорию",
		NextHref: "/app/plan",
		Goal:     "Цель: 70 баллов",
		GoalMax:  100,
	}})
	context, recorder := testContext(http.MethodGet, "/app", nil)
	withUser(context)

	handler.ShowToday(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	body := recorder.Body.String()
	if strings.Count(body, "<h1") != 1 {
		t.Fatalf("на странице должен быть один h1")
	}
	if !strings.Contains(body, "Сегодня") || !strings.Contains(body, "Изучите теорию") {
		t.Fatal("страница не содержит ожидаемых данных")
	}
	if !strings.Contains(body, `href="/app/billing"`) || !strings.Contains(body, "Тарифы") {
		t.Fatal("в меню кабинета нет пункта «Тарифы»")
	}
	if !strings.Contains(body, `href="/app/billing/history"`) || !strings.Contains(body, "Подписка и платежи") {
		t.Fatal("в меню кабинета нет пункта «Подписка и платежи»")
	}
}

func TestSubmitGoalValidationError(t *testing.T) {
	service := &fakeService{
		setupGoalErr: ErrInvalidExamDate,
		goalPageData: GoalPageData{Exams: []ExamOption{{Code: "oge_math", Title: "ОГЭ математика"}}},
	}
	handler := newTestHandler(service)
	body := strings.NewReader("exam_code=oge_math&exam_date=2020-01-01&target_score=50&weekly_minutes=300")
	context, recorder := testContext(http.MethodPost, "/app/goal", body)
	withUser(context)

	handler.SubmitGoal(context)

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("статус = %d, ожидался 422", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Укажите будущую дату экзамена") {
		t.Fatal("ошибка должна выводиться рядом с полем")
	}
}

func TestSubmitGoalRequiresCSRF(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := &fakeService{}
	handler := newTestHandler(service)
	csrf := httpserver.NewCSRF("secret", false, func(*gin.Context) string { return "" })
	router := gin.New()
	router.Use(csrf.Middleware())
	router.POST("/app/goal", handler.SubmitGoal)

	request := httptest.NewRequest(http.MethodPost, "/app/goal", strings.NewReader("exam_code=oge_math"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("статус = %d, ожидался 403", recorder.Code)
	}
}

func TestAPIStartDiagnosticRejectsUnsupportedKind(t *testing.T) {
	handler := newTestHandler(&fakeService{})
	body := strings.NewReader(`{"kind":"practice"}`)
	context, recorder := testContext(http.MethodPost, "/api/diagnostics", body)
	context.Request.Header.Set("Content-Type", "application/json")
	withUser(context)

	handler.APIStartDiagnostic(context)

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("статус = %d, ожидался 422", recorder.Code)
	}
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("разобрать конверт ошибки: %v", err)
	}
	if envelope.Error.Code != "unsupported_kind" {
		t.Fatalf("код ошибки = %q", envelope.Error.Code)
	}
}

func TestAPIAnswerPendingDoesNotReturnNegativeVerdict(t *testing.T) {
	handler := newTestHandler(&fakeService{
		sessionKind: SessionKindPractice,
		answerResult: AnswerResult{
			Status: AnswerPending,
			Reason: "ожидает проверки",
		},
	})
	context, recorder := testContext(http.MethodPost, "/api/sessions/x/items/y", strings.NewReader(`{"answer":"решение"}`))
	context.Request.Header.Set("Content-Type", "application/json")
	context.Params = gin.Params{{Key: "id", Value: uuid.New().String()}, {Key: "itemId", Value: uuid.New().String()}}
	withUser(context)

	handler.APIAnswer(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", recorder.Code, recorder.Body.String())
	}
	var envelope struct {
		Result map[string]any `json:"result"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("разобрать ответ: %v", err)
	}
	if envelope.Result["status"] != string(AnswerPending) {
		t.Fatalf("статус ответа = %v", envelope.Result["status"])
	}
	if _, ok := envelope.Result["correct"]; ok {
		t.Fatalf("ожидающий ответ не должен выдавать вердикт: %s", recorder.Body.String())
	}
}

func TestAPIPlanNoGoalEnvelope(t *testing.T) {
	handler := newTestHandler(&fakeService{planErr: ErrNoGoal})
	context, recorder := testContext(http.MethodGet, "/api/plan", nil)
	withUser(context)

	handler.APIPlan(context)

	if recorder.Code != http.StatusConflict {
		t.Fatalf("статус = %d, ожидался 409", recorder.Code)
	}
	if !bytes.Contains(recorder.Body.Bytes(), []byte(`"code":"no_goal"`)) {
		t.Fatalf("тело ошибки = %s", recorder.Body.String())
	}
}

func TestAPIPlanRequiresAuthentication(t *testing.T) {
	handler := newTestHandler(&fakeService{})
	context, recorder := testContext(http.MethodGet, "/api/plan", nil)

	handler.APIPlan(context)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("статус = %d, ожидался 401", recorder.Code)
	}
}

func TestShowSessionForeignNotFound(t *testing.T) {
	handler := newTestHandler(&fakeService{sessionErr: ErrNotFound})
	context, recorder := testContext(http.MethodGet, "/app/diagnostics/"+uuid.New().String(), nil)
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: uuid.New().String()}}

	handler.ShowSession(context)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("статус = %d, ожидался 404", recorder.Code)
	}
}

func TestShowSessionRendersCheckedState(t *testing.T) {
	sessionID := uuid.New()
	itemID := uuid.New()
	snapshot, _ := json.Marshal(TaskSnapshot{StatementMD: "Сколько будет 2+2?", AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["4"]}`), MaxPoints: 1})
	correct := true
	answer := &Answer{RawAnswer: "4", Status: AnswerChecked, IsCorrect: &correct, AwardedPoints: 1}
	handler := newTestHandler(&fakeService{sessionView: SessionView{
		Session: Session{ID: sessionID, Status: SessionInProgress},
		Items: []SessionItemView{{
			Item:     SessionItem{ID: itemID, Position: 1, TaskSnapshot: snapshot},
			Snapshot: TaskSnapshot{StatementMD: "Сколько будет 2+2?", AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["4"]}`), MaxPoints: 1},
			Answer:   answer,
		}},
	}})
	context, recorder := testContext(http.MethodGet, "/app/diagnostics/"+sessionID.String(), nil)
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: sessionID.String()}}

	handler.ShowSession(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `role="status"`) {
		t.Fatal("результат проверки должен иметь role=status")
	}
	if !strings.Contains(body, "/items/"+itemID.String()) {
		t.Fatal("форма ответа должна указывать на задание")
	}
	if !strings.Contains(body, "Сколько будет 2+2?") {
		t.Fatal("условие задания не отображено")
	}
}

func TestShowGapsRendersTextState(t *testing.T) {
	handler := newTestHandler(&fakeService{gapsView: GapMapView{
		Topics:     []string{"Тема 1"},
		KimNumbers: []int{1},
		Cells:      [][]ui.GapCell{{{State: ui.GapNone, Label: "нет связи"}}},
		HasData:    true,
	}})
	context, recorder := testContext(http.MethodGet, "/app/gaps", nil)
	withUser(context)

	handler.ShowGaps(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "нет связи") {
		t.Fatal("карта пробелов должна содержать текстовое состояние ячейки")
	}
}

func TestShowPlanRendersWeeks(t *testing.T) {
	planID := uuid.New()
	handler := newTestHandler(&fakeService{planView: PlanView{
		HasGoal: true,
		Plan: &Plan{
			ID:            planID,
			ExamDate:      time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC),
			TargetScore:   70,
			WeeklyMinutes: 300,
			Version:       1,
		},
		Weeks: []WeekView{{
			Week: Week{WeekStart: time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC), Phase: PhaseBase},
			Items: []PlanItemView{{
				Item: PlanItem{DayOfWeek: 1, Kind: KindTheory, TaskCount: 10, Status: ItemPending},
			}},
		}},
	}})
	context, recorder := testContext(http.MethodGet, "/app/plan", nil)
	withUser(context)

	handler.ShowPlan(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Неделя с 16.11.2026") {
		t.Fatal("страница плана не содержит неделю")
	}
}

func TestShowPracticeRendersForm(t *testing.T) {
	handler := newTestHandler(&fakeService{practiceData: PracticeStartData{
		Available: true,
		Choices:   []PracticeChoice{{Value: "topic:" + uuid.New().String(), Label: "Тема: Алгебра"}},
	}})
	context, recorder := testContext(http.MethodGet, "/app/practice", nil)
	withUser(context)

	handler.ShowPractice(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Начать практику") {
		t.Fatal("экран должен содержать кнопку старта практики")
	}
}

func TestShowPracticeSessionRejectsOtherKind(t *testing.T) {
	handler := newTestHandler(&fakeService{sessionView: SessionView{
		Session: Session{ID: uuid.New(), Kind: SessionKindDiagnostic},
	}})
	context, recorder := testContext(http.MethodGet, "/app/practice/"+uuid.New().String(), nil)
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: uuid.New().String()}}

	handler.ShowPracticeSession(context)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("статус = %d, ожидался 404", recorder.Code)
	}
}

func TestSubmitStartPracticeRedirects(t *testing.T) {
	sessionID := uuid.New()
	handler := newTestHandler(&fakeService{startSession: &Session{ID: sessionID, Kind: SessionKindPractice}})
	body := strings.NewReader("choice=topic:" + uuid.New().String())
	context, recorder := testContext(http.MethodPost, "/app/practice", body)
	withUser(context)

	handler.SubmitStartPractice(context)
	context.Writer.WriteHeaderNow()

	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("статус = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Location") != "/app/practice/"+sessionID.String() {
		t.Fatalf("редирект = %q", recorder.Header().Get("Location"))
	}
}

func TestSubmitStartReviewEmptyState(t *testing.T) {
	handler := newTestHandler(&fakeService{
		startErr:   ErrNoReviewTasks,
		reviewData: ReviewStartData{Available: true},
	})
	context, recorder := testContext(http.MethodPost, "/app/review", strings.NewReader(""))
	withUser(context)

	handler.SubmitStartReview(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Нет заданий для повторения") {
		t.Fatal("должно отображаться пустое состояние")
	}
}

func TestAPICreateSessionUnsupportedKind(t *testing.T) {
	handler := newTestHandler(&fakeService{})
	context, recorder := testContext(http.MethodPost, "/api/sessions", strings.NewReader(`{"kind":"webinar"}`))
	withUser(context)

	handler.APICreateSession(context)

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("статус = %d", recorder.Code)
	}
}

func TestSubmitStartPracticeNoContentShowsReason(t *testing.T) {
	handler := newTestHandler(&fakeService{startErr: ErrContentUnavailable})
	body := strings.NewReader("choice=topic:" + uuid.New().String())
	context, recorder := testContext(http.MethodPost, "/app/practice", body)
	withUser(context)

	handler.SubmitStartPractice(context)

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("статус = %d, ожидался 422", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "нет опубликованных заданий") {
		t.Fatal("должно отображаться объяснение причины")
	}
}

func TestShowTrialRendersStart(t *testing.T) {
	handler := newTestHandler(&fakeService{trialData: TrialStartData{
		Available: true, Year: 2027, VariantTitle: "Пробник", DurationMinutes: 180, TaskCount: 3,
	}})
	context, recorder := testContext(http.MethodGet, "/app/trial", nil)
	withUser(context)

	handler.ShowTrial(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Начать пробник") {
		t.Fatal("нет действия старта пробника")
	}
}

func TestShowTrialUnavailable(t *testing.T) {
	handler := newTestHandler(&fakeService{trialData: TrialStartData{Reason: "Нет полного пробника"}})
	context, recorder := testContext(http.MethodGet, "/app/trial", nil)
	withUser(context)

	handler.ShowTrial(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Пробник недоступен") {
		t.Fatal("нет состояния недоступности")
	}
}

func TestShowTrialRendersHistory(t *testing.T) {
	sessionID := uuid.New()
	finishedAt := time.Date(2026, time.November, 20, 12, 0, 0, 0, time.UTC)
	handler := newTestHandler(&fakeService{trialData: TrialStartData{
		History: []TrialHistoryItem{{
			SessionID: sessionID, FinishedAt: finishedAt, ExamTitle: "ОГЭ математика",
			PrimaryScore: 12, MaxScore: 25, Status: ResultFinal,
		}},
	}})
	context, recorder := testContext(http.MethodGet, "/app/trial", nil)
	withUser(context)

	handler.ShowTrial(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "История пробников") || !strings.Contains(body, "ОГЭ математика") {
		t.Fatal("нет истории пробников")
	}
	if !strings.Contains(body, "/app/trial/"+sessionID.String()+"/result") {
		t.Fatal("нет ссылки на результат")
	}
}

func TestShowTrialNoGoalKeepsHistory(t *testing.T) {
	sessionID := uuid.New()
	handler := newTestHandler(&fakeService{
		trialData: TrialStartData{History: []TrialHistoryItem{{
			SessionID: sessionID, FinishedAt: time.Now(), ExamTitle: "ЕГЭ математика",
			PrimaryScore: 10, MaxScore: 32, Status: ResultFinal,
		}}},
		trialErr: ErrNoGoal,
	})
	context, recorder := testContext(http.MethodGet, "/app/trial", nil)
	withUser(context)

	handler.ShowTrial(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "Задайте учебную цель") {
		t.Fatal("нет объяснения про цель")
	}
	if !strings.Contains(body, "ЕГЭ математика") {
		t.Fatal("история скрыта без учебной цели")
	}
}

func TestShowTrialResultRendersReview(t *testing.T) {
	sessionID := uuid.New()
	handler := newTestHandler(&fakeService{resultView: &ResultView{
		Session: Session{ID: sessionID, Kind: SessionKindMock, Status: SessionCompleted},
		Result:  SessionResult{PrimaryScore: 10, MaxScore: 20, Status: ResultFinal},
		Review: &TrialReviewData{
			Available: true, ErrorCount: 3, UnavailableCount: 1, PendingCount: 2,
		},
	}})
	context, recorder := testContext(http.MethodGet, "/app/trial/"+sessionID.String()+"/result", nil)
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: sessionID.String()}}

	handler.ShowTrialResult(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	body := recorder.Body.String()
	for _, want := range []string{"Разбор ошибок", "Недоступно в банке заданий: 1", "Ждут проверки (часть 2): 2"} {
		if !strings.Contains(body, want) {
			t.Fatalf("нет %q: %s", want, body)
		}
	}
	if !strings.Contains(body, "/app/trial/"+sessionID.String()+"/review") {
		t.Fatal("нет формы запуска разбора")
	}
}

func TestShowTrialResultHighlightsPendingReview(t *testing.T) {
	sessionID := uuid.New()
	handler := newTestHandler(&fakeService{resultView: &ResultView{
		Session: Session{ID: sessionID, Kind: SessionKindMock, Status: SessionCompleted},
		Result:  SessionResult{PrimaryScore: 1, MaxScore: 5, Status: ResultPendingReview},
		Items: []BreakdownItem{
			{Position: 1, KimNumber: 1, Correct: false, Awarded: 0, MaxPoints: 1, Status: AnswerChecked, Reason: "не совпало"},
			{Position: 2, KimNumber: 2, Awarded: 0, MaxPoints: 2, Status: AnswerChecked, Reason: "не совпало", NeedsReview: true},
		},
		Review: &TrialReviewData{Available: true, ErrorCount: 1, PendingCount: 1},
	}})
	context, recorder := testContext(http.MethodGet, "/app/trial/"+sessionID.String()+"/result", nil)
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: sessionID.String()}}

	handler.ShowTrialResult(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `class="v-table__row--warn"`) {
		t.Fatal("строка части 2 не подсвечена")
	}
	if !strings.Contains(body, "ожидает проверки") {
		t.Fatal("нет текстового статуса ожидания проверки")
	}
	if strings.Contains(body, "0 из 2") {
		t.Fatal("для ожидающей проверки строки не должно быть нулевого балла")
	}
}

func TestShowTrialResultNoReviewAvailable(t *testing.T) {
	sessionID := uuid.New()
	handler := newTestHandler(&fakeService{resultView: &ResultView{
		Session: Session{ID: sessionID, Kind: SessionKindMock, Status: SessionCompleted},
		Result:  SessionResult{PrimaryScore: 10, MaxScore: 20, Status: ResultFinal},
		Review: &TrialReviewData{
			Reason: "В этом пробнике нет проверенных ошибок части 1 для разбора.",
		},
	}})
	context, recorder := testContext(http.MethodGet, "/app/trial/"+sessionID.String()+"/result", nil)
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: sessionID.String()}}

	handler.ShowTrialResult(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "нет проверенных ошибок") {
		t.Fatal("нет объяснения причины")
	}
	if strings.Contains(body, "/app/trial/"+sessionID.String()+"/review") {
		t.Fatal("кнопка разбора не должна показываться")
	}
}

func TestSubmitStartTrialReviewRedirects(t *testing.T) {
	sessionID := uuid.New()
	reviewID := uuid.New()
	handler := newTestHandler(&fakeService{reviewSession: &Session{ID: reviewID, Kind: SessionKindReview}})
	context, recorder := testContext(http.MethodPost, "/app/trial/"+sessionID.String()+"/review", nil)
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: sessionID.String()}}

	handler.SubmitStartTrialReview(context)
	context.Writer.WriteHeaderNow()

	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("статус = %d", recorder.Code)
	}
	if recorder.Header().Get("Location") != "/app/review/"+reviewID.String() {
		t.Fatalf("редирект = %q", recorder.Header().Get("Location"))
	}
}

func TestSubmitStartTrialReviewForeignNotFound(t *testing.T) {
	sessionID := uuid.New()
	handler := newTestHandler(&fakeService{reviewStartErr: ErrNotFound})
	context, recorder := testContext(http.MethodPost, "/app/trial/"+sessionID.String()+"/review", nil)
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: sessionID.String()}}

	handler.SubmitStartTrialReview(context)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("статус = %d", recorder.Code)
	}
}

func TestSubmitStartTrialReviewNoErrorsRedirects(t *testing.T) {
	sessionID := uuid.New()
	handler := newTestHandler(&fakeService{reviewStartErr: ErrNoReviewTasks})
	context, recorder := testContext(http.MethodPost, "/app/trial/"+sessionID.String()+"/review", nil)
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: sessionID.String()}}

	handler.SubmitStartTrialReview(context)
	context.Writer.WriteHeaderNow()

	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("статус = %d", recorder.Code)
	}
	if recorder.Header().Get("Location") != "/app/trial/"+sessionID.String()+"/result" {
		t.Fatalf("редирект = %q", recorder.Header().Get("Location"))
	}
}

func TestShowTrialSessionForeignNotFound(t *testing.T) {
	handler := newTestHandler(&fakeService{sessionErr: ErrNotFound})
	context, recorder := testContext(http.MethodGet, "/app/trial/"+uuid.New().String(), nil)
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: uuid.New().String()}}

	handler.ShowTrialSession(context)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("статус = %d", recorder.Code)
	}
}

func TestSubmitTrialAnswerExpiredRedirectsToResult(t *testing.T) {
	sessionID := uuid.New()
	handler := newTestHandler(&fakeService{sessionKind: SessionKindMock, answerErr: ErrTrialExpired})
	body := strings.NewReader("answer=1")
	context, recorder := testContext(http.MethodPost, "/app/trial/"+sessionID.String()+"/items/"+uuid.New().String(), body)
	withUser(context)
	context.Params = gin.Params{
		{Key: "id", Value: sessionID.String()},
		{Key: "itemId", Value: uuid.New().String()},
	}

	handler.SubmitTrialAnswer(context)
	context.Writer.WriteHeaderNow()

	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("статус = %d", recorder.Code)
	}
	if recorder.Header().Get("Location") != "/app/trial/"+sessionID.String()+"/result" {
		t.Fatalf("редирект = %q", recorder.Header().Get("Location"))
	}
}

func TestAPICreateSessionMock(t *testing.T) {
	handler := newTestHandler(&fakeService{startSession: &Session{ID: uuid.New(), Kind: SessionKindMock, Status: SessionInProgress}})
	context, recorder := testContext(http.MethodPost, "/api/sessions", strings.NewReader(`{"kind":"mock"}`))
	withUser(context)

	handler.APICreateSession(context)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("статус = %d, тело = %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), `"kind":"mock"`) {
		t.Fatalf("тело = %s", recorder.Body.String())
	}
}

func TestAPIResultIncludesScale(t *testing.T) {
	testScore := 42
	grade := 4
	handler := newTestHandler(&fakeService{resultView: &ResultView{
		Session: Session{ID: uuid.New(), Kind: SessionKindMock, Status: SessionCompleted},
		Result: SessionResult{
			SessionID: uuid.New(), PrimaryScore: 10, MaxScore: 20,
			TestScore: &testScore, Grade: &grade, Status: ResultPendingReview,
		},
	}})
	context, recorder := testContext(http.MethodGet, "/api/sessions/"+uuid.New().String()+"/result", nil)
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: uuid.New().String()}}

	handler.APIResult(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	body := recorder.Body.String()
	for _, want := range []string{`"test_score":42`, `"grade":4`, `"status":"pending_review"`, `"preliminary":true`} {
		if !strings.Contains(body, want) {
			t.Fatalf("в ответе нет %s: %s", want, body)
		}
	}
}

func TestShowTrialSessionRendersTimerWithoutVerdict(t *testing.T) {
	sessionID := uuid.New()
	itemID := uuid.New()
	deadline := time.Now().Add(time.Hour)
	snapshot, _ := json.Marshal(TaskSnapshot{StatementMD: "Задание", AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["1"]}`), MaxPoints: 1})
	handler := newTestHandler(&fakeService{sessionView: SessionView{
		Session: Session{ID: sessionID, Kind: SessionKindMock, Status: SessionInProgress, DeadlineAt: &deadline},
		Items: []SessionItemView{{
			Item:     SessionItem{ID: itemID, Position: 1, TaskSnapshot: snapshot},
			Snapshot: TaskSnapshot{StatementMD: "Задание", AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["1"]}`), MaxPoints: 1},
			Answer:   &Answer{RawAnswer: "1", Status: AnswerSubmitted},
		}},
		RemainingSeconds: 3600,
	}})
	context, recorder := testContext(http.MethodGet, "/app/trial/"+sessionID.String(), nil)
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: sessionID.String()}}

	handler.ShowTrialSession(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "/static/trial-timer.js") {
		t.Fatal("нет self-hosted таймера")
	}
	if !strings.Contains(body, "data-deadline") {
		t.Fatal("нет дедлайна для таймера")
	}
	if strings.Contains(body, "Ответ проверен") {
		t.Fatal("экран пробника раскрывает правильность")
	}
	if strings.Count(body, "<h1") != 1 {
		t.Fatalf("на экране должен быть один H1: %d", strings.Count(body, "<h1"))
	}
	if strings.Contains(body, "<script>") {
		t.Fatal("inline-скрипт запрещён CSP")
	}
}

func TestTrialRoutesRequireAuth(t *testing.T) {
	handler := newTestHandler(&fakeService{})
	context, recorder := testContext(http.MethodGet, "/app/trial", nil)

	handler.ShowTrial(context)
	context.Writer.WriteHeaderNow()

	if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != "/login" {
		t.Fatalf("статус = %d, редирект = %q", recorder.Code, recorder.Header().Get("Location"))
	}
}

func TestAPIAppealRequiresAuth(t *testing.T) {
	handler := newTestHandler(&fakeService{})
	context, recorder := testContext(http.MethodPost, "/api/sessions/s/items/i/appeal", strings.NewReader(`{"comment":"x"}`))
	context.Params = gin.Params{{Key: "id", Value: uuid.New().String()}, {Key: "itemId", Value: uuid.New().String()}}

	handler.APIAppeal(context)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("статус = %d", recorder.Code)
	}
}

func TestAPIAppealMapsExpiredWindow(t *testing.T) {
	handler := newTestHandler(&fakeService{appealErr: ErrAppealWindowClosed})
	context, recorder := testContext(http.MethodPost, "/api/sessions/s/items/i/appeal", strings.NewReader(`{"comment":"x"}`))
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: uuid.New().String()}, {Key: "itemId", Value: uuid.New().String()}}

	handler.APIAppeal(context)

	if recorder.Code != http.StatusUnprocessableEntity || !strings.Contains(recorder.Body.String(), "appeal_window_closed") {
		t.Fatalf("статус = %d, тело = %s", recorder.Code, recorder.Body.String())
	}
}

func TestAPIReviewHidesForeignWork(t *testing.T) {
	handler := newTestHandler(&fakeService{reviewGetErr: ErrNotFound})
	context, recorder := testContext(http.MethodGet, "/api/reviews/r", nil)
	withUser(context)
	context.Params = gin.Params{{Key: "id", Value: uuid.New().String()}}

	handler.APIReview(context)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("статус = %d", recorder.Code)
	}
}

package billing

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	stateOK          = "ok"
	stateLoading     = "loading"
	stateEmpty       = "empty"
	stateError       = "error"
	stateUnavailable = "unavailable"
	stateSuccess     = "success"
	statePending     = "pending"
)

// ConfirmationPageData описывает экран подтверждения офлайн-оплаты.
type ConfirmationPageData struct {
	Brand       string
	State       string
	Message     string
	Error       string
	CSRF        string
	OrderID     uuid.UUID
	PlanTitle   string
	Amount      int64
	PaymentPaid bool
}

// PageData описывает состояние экранов тарифов и истории.
type PageData struct {
	Brand          string
	State          string
	Message        string
	Notice         string
	Error          string
	CSRF           string
	Plans          []PlanView
	PurchaseKeys   map[uuid.UUID]string
	Subscriptions  []SubscriptionView
	Payments       []PaymentView
	BillingEnabled bool
	TestMode       bool
}

func featureLabel(feature string) string {
	switch feature {
	case FeatureUnlimitedTrials:
		return "Безлимитные пробники"
	case FeaturePracticeCheck:
		return "Неограниченная проверка практики"
	case FeatureFullPlan:
		return "Полный план до экзамена"
	case FeatureExtendedReview:
		return "Проверка части 2"
	case FeatureForecast:
		return "Прогноз балла"
	case FeatureAIExplanation:
		return "AI-разбор ошибок"
	default:
		return feature
	}
}

func featureLabels(features []string) []string {
	result := make([]string, 0, len(features))
	for _, feature := range features {
		result = append(result, featureLabel(feature))
	}

	return result
}

func periodLabel(period Period) string {
	switch period {
	case PeriodMonth:
		return "на месяц"
	case PeriodYear:
		return "на год"
	default:
		return ""
	}
}

func money(kopecks int64) string {
	sign := ""
	if kopecks < 0 {
		sign = "-"
		kopecks = -kopecks
	}
	rubles := kopecks / 100
	remainder := kopecks % 100
	text := groupDigits(rubles)
	if remainder != 0 {
		text += fmt.Sprintf(",%02d", remainder)
	}

	return sign + text + " ₽"
}

// groupDigits разделяет тысячи неразрывным пробелом: 1 490.
func groupDigits(value int64) string {
	digits := fmt.Sprintf("%d", value)
	var parts []string
	for len(digits) > 3 {
		parts = append([]string{digits[len(digits)-3:]}, parts...)
		digits = digits[:len(digits)-3]
	}
	parts = append([]string{digits}, parts...)

	return strings.Join(parts, "\u00a0")
}

func dateText(value time.Time) string {
	return value.Format("02.01.2006")
}

func dateTimeText(value time.Time) string {
	return value.Local().Format("02.01.2006 15:04:05")
}

func subscriptionStatusLabel(status SubscriptionStatus) string {
	switch status {
	case SubscriptionActive:
		return "Действует"
	case SubscriptionCanceled:
		return "Отменена"
	default:
		return string(status)
	}
}

func paymentStatusLabel(status PaymentStatus) string {
	switch status {
	case PaymentSucceeded:
		return "Оплачен"
	case PaymentCanceled:
		return "Отменён"
	case PaymentPending:
		return "Ожидает оплаты"
	default:
		return string(status)
	}
}

func receiptLabel(registration string) string {
	registration = strings.TrimSpace(registration)
	if registration == "" {
		return "Чек не зарегистрирован"
	}

	return "Чек: " + registration
}

func paymentRows(payments []PaymentView) [][]string {
	rows := make([][]string, 0, len(payments))
	for _, payment := range payments {
		rows = append(rows, []string{
			dateTimeText(payment.CreatedAt),
			payment.PlanTitle,
			money(payment.AmountKopecks),
			paymentStatusLabel(payment.Status),
			receiptLabel(payment.ReceiptRegistration),
		})
	}

	return rows
}

func subscriptionRows(subscriptions []SubscriptionView) [][]string {
	rows := make([][]string, 0, len(subscriptions))
	for _, subscription := range subscriptions {
		rows = append(rows, []string{
			subscription.PlanTitle,
			subscriptionStatusLabel(subscription.Status),
			dateText(subscription.StartedAt),
			dateText(subscription.CurrentPeriodEnd),
		})
	}

	return rows
}

package billing

import (
	"testing"
	"time"
)

func TestPaymentRowsShowHoursAndMinutes(t *testing.T) {
	createdAt := time.Date(2026, time.December, 15, 18, 45, 32, 0, time.Local)
	rows := paymentRows([]PaymentView{{
		Payment: Payment{
			CreatedAt:     createdAt,
			AmountKopecks: 10000,
			Status:        PaymentSucceeded,
			RawJSON:       []byte(`{}`),
		},
		PlanTitle: "Подписка на трек (месяц)",
	}})

	if len(rows) != 1 {
		t.Fatalf("строк платежей = %d, ожидалось 1", len(rows))
	}
	if got := rows[0][0]; got != "15.12.2026 18:45:32" {
		t.Fatalf("дата платежа = %q, ожидалось %q", got, "15.12.2026 18:45:32")
	}
}

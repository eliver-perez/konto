package ledger

import "testing"

// TestPeriodStatus comprueba la tabla de estados de un periodo (D-060), incluidos los bordes: el
// día del corte todavía es «en curso», el día del límite todavía es «pendiente», una meta de
// cero o menos es «pagado» y, sin mínimo capturado, cualquier pago después del límite es
// «parcial».
func TestPeriodStatus(t *testing.T) {
	t.Parallel()
	cents := func(value int64) *int64 { return &value }
	base := CardPeriod{StatementDate: "2026-12-05", DueDate: "2026-12-25", TargetCents: 1000}
	cases := []struct {
		name    string
		today   string
		paid    int64
		target  int64
		minimum *int64
		want    string
	}{
		{name: "el día del corte sigue en curso", today: "2026-12-05", target: 1000, want: PeriodOpen},
		{name: "cortado sin pagar", today: "2026-12-06", target: 1000, want: PeriodPending},
		{name: "el día del límite sigue pendiente", today: "2026-12-25", paid: 999, target: 1000, want: PeriodPending},
		{name: "pagado antes del límite", today: "2026-12-10", paid: 1000, target: 1000, want: PeriodPaid},
		{name: "pagado de más", today: "2026-12-26", paid: 1500, target: 1000, want: PeriodPaid},
		{name: "meta en cero (saldo a favor)", today: "2026-12-10", target: 0, want: PeriodPaid},
		{name: "meta negativa", today: "2026-12-26", target: -500, want: PeriodPaid},
		{name: "el mínimo justo es parcial", today: "2026-12-26", paid: 100, target: 1000, minimum: cents(100), want: PeriodPartial},
		{name: "menos del mínimo es vencido", today: "2026-12-26", paid: 99, target: 1000, minimum: cents(100), want: PeriodOverdue},
		{name: "sin mínimo, algún pago es parcial", today: "2026-12-26", paid: 1, target: 1000, want: PeriodPartial},
		{name: "sin mínimo ni pago es vencido", today: "2026-12-26", target: 1000, want: PeriodOverdue},
	}
	for _, test := range cases {
		period := base
		period.PaidCents = test.paid
		period.TargetCents = test.target
		period.MinimumPaymentCents = test.minimum
		if got := periodStatus(period, test.today); got != test.want {
			t.Errorf("%s: el estado debía ser %s y fue %s", test.name, test.want, got)
		}
	}
}

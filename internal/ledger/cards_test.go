package ledger

import (
	"testing"
	"time"
)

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

// TestEstimatePayments comprueba la estimación conservadora de los pagos de un periodo (D-062):
// redondea hacia arriba al peso, toma el saldo al corte capturado antes que la deuda de Konto,
// aplica el mayor entre el 1.5 % del saldo revolvente más cargos y mensualidades y el 1.25 % del
// límite, y el mínimo nunca pasa del pago para no generar intereses.
func TestEstimatePayments(t *testing.T) {
	t.Parallel()
	cents := func(value int64) *int64 { return &value }
	noInterest := []struct {
		name    string
		balance *int64
		debt    int64
		want    int64
	}{
		{name: "deuda exacta en pesos", debt: 1_000_000, want: 1_000_000},
		{name: "un centavo sube al peso siguiente", debt: 1_000_001, want: 1_000_100},
		{name: "saldo a favor no se paga", debt: -50_000, want: 0},
		{name: "el saldo al corte capturado manda", balance: cents(250_050), debt: 900_000, want: 250_100},
	}
	for _, test := range noInterest {
		if got := estimateNoInterestPayment(test.balance, test.debt); got != test.want {
			t.Errorf("%s: el pago para no generar intereses estimado debía ser %d y fue %d", test.name, test.want, got)
		}
	}
	minimum := []struct {
		name                        string
		noInterest, installments    int64
		interest, fees, creditLimit *int64
		want                        int64
	}{
		{name: "1.5 % del saldo", noInterest: 1_000_000, want: 15_000},
		{name: "1.5 % redondeado hacia arriba", noInterest: 1_000_100, want: 15_100},
		{name: "más las mensualidades de MSI", noInterest: 1_000_000, installments: 200_000, want: 212_000},
		{name: "más intereses y comisiones", noInterest: 1_000_000, interest: cents(30_000), fees: cents(20_000), want: 64_300},
		{name: "el 1.25 % del límite si es mayor", noInterest: 1_000_000, creditLimit: cents(5_000_000), want: 62_500},
		{name: "nunca más que el pago sin intereses", noInterest: 40_000, creditLimit: cents(5_000_000), want: 40_000},
		{name: "sin deuda no hay mínimo", noInterest: 0, creditLimit: cents(5_000_000), want: 0},
	}
	for _, test := range minimum {
		got := estimateMinimumPayment(test.noInterest, test.installments, test.interest, test.fees, test.creditLimit)
		if got != test.want {
			t.Errorf("%s: el mínimo estimado debía ser %d y fue %d", test.name, test.want, got)
		}
	}
}

// TestCompletePeriodKeepsConfirmedPayments comprueba que completePeriod estima solo los montos que
// faltan: un monto manual o del estado de cuenta se respeta y el mínimo estimado sale del pago
// para no generar intereses confirmado.
func TestCompletePeriodKeepsConfirmedPayments(t *testing.T) {
	t.Parallel()
	cents := func(value int64) *int64 { return &value }
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	period := CardPeriod{
		StatementDate:           "2026-12-05",
		DueDate:                 "2026-12-25",
		MinimumPaymentSource:    PaymentEstimated,
		NoInterestPaymentSource: PaymentStatement,
		NoInterestPaymentCents:  cents(500_000),
	}
	completePeriod(&period, 900_000, nil, today)
	if period.TargetCents != 500_000 || period.TargetEstimated || period.NoInterestPaymentSource != PaymentStatement {
		t.Errorf("el pago del estado de cuenta debía ser la meta: %+v", period)
	}
	if period.MinimumPaymentCents == nil || *period.MinimumPaymentCents != 7_500 || period.MinimumPaymentSource != PaymentEstimated {
		t.Errorf("el mínimo debía estimarse con el 1.5 %% del pago confirmado: %+v", period)
	}
	estimated := CardPeriod{StatementDate: "2026-12-05", DueDate: "2026-12-25", MinimumPaymentSource: PaymentEstimated, NoInterestPaymentSource: PaymentEstimated}
	completePeriod(&estimated, 123_456, nil, today)
	if estimated.TargetCents != 123_500 || !estimated.TargetEstimated || *estimated.MinimumPaymentCents != 1_900 {
		t.Errorf("sin datos capturados debían estimarse los dos pagos: %+v", estimated)
	}
}

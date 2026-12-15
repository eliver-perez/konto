package ledger

import (
	"testing"
	"time"
)

// TestExpectedInMonth comprueba lo esperado de una fuente en un mes según su frecuencia.
func TestExpectedInMonth(t *testing.T) {
	amount := int64(100000)
	day := func(value int) *int { return &value }
	february := time.Date(2027, time.February, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		source IncomeSource
		want   *int64
	}{
		{"mensual", IncomeSource{Frequency: FrequencyMonthly, ExpectedAmountCents: &amount}, ptr(100000)},
		{"quincenal", IncomeSource{Frequency: FrequencyBiweekly, ExpectedAmountCents: &amount, ExpectedDay: day(15)}, ptr(200000)},
		// Febrero de 2027 empieza en lunes: cuatro lunes y cuatro domingos.
		{"semanal en lunes", IncomeSource{Frequency: FrequencyWeekly, ExpectedAmountCents: &amount, ExpectedDay: day(1)}, ptr(400000)},
		{"semanal en domingo", IncomeSource{Frequency: FrequencyWeekly, ExpectedAmountCents: &amount, ExpectedDay: day(7)}, ptr(400000)},
		{"semanal sin día", IncomeSource{Frequency: FrequencyWeekly, ExpectedAmountCents: &amount}, ptr(400000)},
		{"irregular", IncomeSource{Frequency: FrequencyIrregular, ExpectedAmountCents: &amount}, nil},
		{"sin importe", IncomeSource{Frequency: FrequencyMonthly}, nil},
	}
	for _, test := range cases {
		got := expectedInMonth(test.source, february)
		switch {
		case got == nil && test.want == nil:
		case got == nil || test.want == nil || *got != *test.want:
			t.Errorf("%s: se esperaba %v y fue %v", test.name, deref(test.want), deref(got))
		}
	}

	// Un mes de 31 días sin día de la semana: la parte proporcional, redondeada.
	march := time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC)
	if got := expectedInMonth(IncomeSource{Frequency: FrequencyWeekly, ExpectedAmountCents: &amount}, march); got == nil || *got != 442857 {
		t.Errorf("marzo sin día: se esperaba 442857 y fue %v", deref(got))
	}
}

// ptr devuelve un apuntador a un importe, para las tablas de prueba.
func ptr(value int64) *int64 {
	return &value
}

// deref muestra un importe que puede ser nulo.
func deref(value *int64) any {
	if value == nil {
		return "nulo"
	}
	return *value
}

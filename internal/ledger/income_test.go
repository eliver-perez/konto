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

// TestClosestExpectedSource comprueba qué fuente propone la captura rápida de ingreso por su
// fecha esperada (paso 1 del prompt de la etapa 4). Hoy es lunes 14 de diciembre de 2026.
func TestClosestExpectedSource(t *testing.T) {
	today := time.Date(2026, time.December, 14, 0, 0, 0, 0, time.UTC)
	day := func(value int) *int { return &value }
	archived := today.Add(-time.Hour)
	source := func(id string, frequency string, expected *int) IncomeSource {
		return IncomeSource{ID: id, Name: id, Frequency: frequency, ExpectedDay: expected}
	}
	cases := []struct {
		name     string
		sources  []IncomeSource
		received map[string]bool
		want     string
	}{
		{"sin fuentes", nil, nil, ""},
		{
			"la más cercana, antes o después",
			[]IncomeSource{source("día 1", FrequencyMonthly, day(1)), source("día 20", FrequencyMonthly, day(20))},
			nil,
			"día 20",
		},
		{
			"en empate, la que ya debió llegar",
			[]IncomeSource{source("día 15", FrequencyMonthly, day(15)), source("día 13", FrequencyMonthly, day(13))},
			nil,
			"día 13",
		},
		{
			"en empate y del mismo lado, por nombre",
			[]IncomeSource{source("b", FrequencyMonthly, day(10)), source("a", FrequencyMonthly, day(10))},
			nil,
			"a",
		},
		{
			"la que ya recibió no compite",
			[]IncomeSource{source("día 14", FrequencyMonthly, day(14)), source("día 30", FrequencyMonthly, day(30))},
			map[string]bool{"día 14": true},
			"día 30",
		},
		{
			"la archivada no compite",
			[]IncomeSource{
				{ID: "archivada", Name: "archivada", Frequency: FrequencyMonthly, ExpectedDay: day(14), ArchivedAt: &archived},
				source("día 2", FrequencyMonthly, day(2)),
			},
			nil,
			"día 2",
		},
		{
			"irregulares y sin día no compiten",
			[]IncomeSource{source("irregular", FrequencyIrregular, nil), source("sin día", FrequencyMonthly, nil)},
			nil,
			"",
		},
		{
			// Quincenal del 1: 1 y 16 de diciembre (2 días). Semanal del viernes: 11 y 18 (3 días).
			"quincenal y semanal: la fecha más cercana de cada una",
			[]IncomeSource{source("semanal", FrequencyWeekly, day(5)), source("quincenal", FrequencyBiweekly, day(1))},
			nil,
			"quincenal",
		},
		{
			// El lunes es hoy: distancia cero.
			"semanal de lunes",
			[]IncomeSource{source("quincenal", FrequencyBiweekly, day(1)), source("lunes", FrequencyWeekly, day(1))},
			nil,
			"lunes",
		},
	}
	for _, test := range cases {
		if got := closestExpectedSource(test.sources, test.received, today); got != test.want {
			t.Errorf("%s: se propuso %q y se esperaba %q", test.name, got, test.want)
		}
	}

	// Un mes corto lleva el día 31 al último del mes.
	february := time.Date(2027, time.February, 10, 0, 0, 0, 0, time.UTC)
	dates := expectedDatesInMonth(source("fin", FrequencyMonthly, day(31)), february)
	if len(dates) != 1 || dates[0].Day() != 28 {
		t.Errorf("el día 31 en febrero debía quedar en el 28: %v", dates)
	}
	dates = expectedDatesInMonth(source("quincena", FrequencyBiweekly, day(15)), february)
	if len(dates) != 2 || dates[0].Day() != 15 || dates[1].Day() != 28 {
		t.Errorf("la quincena del 15 en febrero debía ser 15 y 28: %v", dates)
	}
}

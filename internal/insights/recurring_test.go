package insights

import (
	"testing"
	"time"
)

// date arma una fecha sin hora para las pruebas.
func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// every arma count cargos de amount centavos, uno cada step (días o meses) desde start.
func every(start time.Time, count int, step func(time.Time, int) time.Time, amount int64) []Charge {
	charges := make([]Charge, 0, count)
	for index := range count {
		charges = append(charges, Charge{Date: step(start, index), AmountCents: amount})
	}
	return charges
}

// byDays avanza n veces size días.
func byDays(size int) func(time.Time, int) time.Time {
	return func(start time.Time, n int) time.Time {
		return start.AddDate(0, 0, n*size)
	}
}

// byMonths avanza n veces size meses, conservando el día.
func byMonths(size int) func(time.Time, int) time.Time {
	return func(start time.Time, n int) time.Time {
		return addMonths(start, n*size)
	}
}

// TestDetectEachFrequency comprueba que se detecta cada frecuencia de la sección 12.2 con su
// importe típico y el siguiente cargo esperado.
func TestDetectEachFrequency(t *testing.T) {
	cases := []struct {
		name    string
		charges []Charge
		want    Frequency
		next    time.Time
	}{
		{"semanal", every(date(2026, 10, 5), 6, byDays(7), 15000), Weekly, date(2026, 11, 16)},
		{"quincenal", every(date(2026, 9, 1), 5, byDays(15), 50000), Biweekly, date(2026, 11, 15)},
		{"mensual", every(date(2026, 1, 15), 12, byMonths(1), 21900), Monthly, date(2027, 1, 15)},
		{"bimestral", every(date(2026, 1, 20), 6, byMonths(2), 89000), Bimonthly, date(2027, 1, 20)},
		{"trimestral", every(date(2026, 2, 10), 4, byMonths(3), 120000), Quarterly, date(2027, 2, 10)},
		{"anual con dos cargos", every(date(2025, 12, 3), 2, byMonths(12), 99900), Yearly, date(2027, 12, 3)},
	}
	for _, test := range cases {
		pattern, ok := Detect(test.charges)
		if !ok {
			t.Errorf("%s: debía detectarse", test.name)
			continue
		}
		if pattern.Frequency != test.want {
			t.Errorf("%s: frecuencia %s, se esperaba %s", test.name, pattern.Frequency, test.want)
		}
		if !pattern.NextDate.Equal(test.next) {
			t.Errorf("%s: siguiente cargo %s, se esperaba %s", test.name, pattern.NextDate.Format(time.DateOnly), test.next.Format(time.DateOnly))
		}
		if pattern.Count != len(test.charges) || pattern.TypicalCents != test.charges[0].AmountCents {
			t.Errorf("%s: resumen inesperado %+v", test.name, pattern)
		}
	}
}

// TestDetectToleratesRealCharges comprueba los casos reales que sí son recurrentes: días que se
// mueven dentro del rango, un mes sin cargo, un cambio de precio pequeño y una suscripción que
// empezó hace poco.
func TestDetectToleratesRealCharges(t *testing.T) {
	moving := []Charge{
		{date(2026, 1, 2), 21900}, {date(2026, 2, 3), 21900}, {date(2026, 3, 2), 21900},
		{date(2026, 4, 1), 21900}, {date(2026, 5, 4), 21900}, {date(2026, 6, 1), 21900},
	}
	if pattern, ok := Detect(moving); !ok || pattern.Frequency != Monthly {
		t.Errorf("un cargo mensual que se mueve unos días debía detectarse: %+v %v", pattern, ok)
	}

	skipped := every(date(2026, 1, 10), 12, byMonths(1), 16900)
	skipped = append(skipped[:5], skipped[6:]...)
	if pattern, ok := Detect(skipped); !ok || pattern.Frequency != Monthly {
		t.Errorf("un mes sin cargo no debía romper la serie: %+v %v", pattern, ok)
	}

	raised := every(date(2026, 1, 10), 10, byMonths(1), 19900)
	raised[8].AmountCents, raised[9].AmountCents = 21900, 21900
	pattern, ok := Detect(raised)
	if !ok {
		t.Fatal("una subida de 10 % debía seguir siendo recurrente")
	}
	if pattern.PriceUp {
		t.Error("el segundo cargo con el precio nuevo ya no debía avisar de la subida")
	}
	if Summarize(raised[:9], Monthly).PriceUp != true {
		t.Error("el primer cargo con el precio nuevo debía avisar de la subida")
	}

	recent := every(date(2026, 9, 28), 3, byMonths(1), 13900)
	if _, ok := Detect(recent); !ok {
		t.Error("tres cargos mensuales debían bastar")
	}
}

// TestDetectRejectsIrregular comprueba los casos que no deben marcarse como recurrentes.
func TestDetectRejectsIrregular(t *testing.T) {
	cases := map[string][]Charge{
		"compras irregulares": {
			{date(2026, 1, 3), 45000}, {date(2026, 1, 6), 12000}, {date(2026, 1, 23), 78000},
			{date(2026, 3, 9), 23000}, {date(2026, 3, 14), 9900}, {date(2026, 5, 2), 56000},
			{date(2026, 5, 30), 31000}, {date(2026, 6, 4), 18000}, {date(2026, 8, 19), 64000},
		},
		"intervalos irregulares con el mismo importe": {
			{date(2026, 1, 3), 10000}, {date(2026, 1, 6), 10000}, {date(2026, 1, 23), 10000},
			{date(2026, 3, 9), 10000}, {date(2026, 3, 14), 10000}, {date(2026, 5, 2), 10000},
		},
		"importe que varía más de 15 %":  {{date(2026, 1, 5), 50000}, {date(2026, 2, 5), 62000}, {date(2026, 3, 5), 41000}, {date(2026, 4, 5), 50000}},
		"solo dos cargos mensuales":      every(date(2026, 10, 1), 2, byMonths(1), 19900),
		"un solo cargo anual":            {{date(2026, 3, 1), 99900}},
		"sin cargos":                     nil,
		"dos cargos el mismo día al mes": append(every(date(2026, 1, 5), 4, byMonths(1), 19900), every(date(2026, 1, 5), 4, byMonths(1), 19900)...),
		"anual con un intervalo de 400 días": {
			{date(2025, 1, 1), 99900}, {date(2026, 2, 5), 99900},
		},
	}
	for name, charges := range cases {
		if pattern, ok := Detect(charges); ok {
			t.Errorf("%s: no debía detectarse y salió %+v", name, pattern)
		}
	}
}

// TestNextAndOverdue comprueba la fecha del siguiente cargo al fin de mes, cuándo un cargo se da
// por atrasado y cuándo una serie dejó de cobrar.
func TestNextAndOverdue(t *testing.T) {
	if got := NextDate(date(2026, 1, 31), Monthly); !got.Equal(date(2026, 2, 28)) {
		t.Errorf("31 de enero más un mes debía ser 28 de febrero: %s", got.Format(time.DateOnly))
	}
	if got := NextDate(date(2024, 2, 29), Yearly); !got.Equal(date(2025, 2, 28)) {
		t.Errorf("29 de febrero más un año debía ser 28 de febrero: %s", got.Format(time.DateOnly))
	}
	last := date(2026, 11, 5)
	if expected, late := Overdue(last, Monthly, date(2026, 12, 10)); late || !expected.Equal(date(2026, 12, 5)) {
		t.Errorf("el 10 de diciembre el cargo mensual aún estaba en su rango: %s %v", expected.Format(time.DateOnly), late)
	}
	if _, late := Overdue(last, Monthly, date(2026, 12, 11)); !late {
		t.Error("el 11 de diciembre el cargo mensual ya debía darse por atrasado")
	}
	if Lapsed(last, Monthly, date(2027, 1, 14)) || !Lapsed(last, Monthly, date(2027, 1, 15)) {
		t.Error("una serie mensual deja de estar vigente 70 días después de su último cargo")
	}
}

// TestMonthlyCents comprueba lo que cada frecuencia compromete al mes.
func TestMonthlyCents(t *testing.T) {
	cases := map[Frequency]int64{
		Weekly:    43333,
		Biweekly:  200000,
		Monthly:   100000,
		Bimonthly: 50000,
		Quarterly: 33333,
		Yearly:    8333,
	}
	amounts := map[Frequency]int64{Weekly: 10000, Biweekly: 100000, Monthly: 100000, Bimonthly: 100000, Quarterly: 100000, Yearly: 100000}
	for frequency, want := range cases {
		if got := MonthlyCents(amounts[frequency], frequency); got != want {
			t.Errorf("%s: %d al mes, se esperaba %d", frequency, got, want)
		}
	}
}

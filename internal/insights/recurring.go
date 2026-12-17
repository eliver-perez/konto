// Package insights tiene las reglas de análisis de la sección 12 de la especificación que no
// dependen de la base: cuándo una serie de cargos de un comercio es recurrente, con qué
// frecuencia, cuál es su importe típico, cuándo se espera el siguiente cargo y cuándo se le
// considera atrasado o más caro.
//
// El paquete ledger lee los cargos con el alcance de quien entra al espacio y aplica estas
// reglas; aquí solo hay cuentas con fechas e importes, con pruebas para cada caso.
package insights

import (
	"slices"
	"time"
)

// Frequency es la frecuencia de una serie recurrente (columna frequency de recurring_series).
type Frequency string

// Frecuencias de la sección 12.2.
const (
	Weekly    Frequency = "weekly"
	Biweekly  Frequency = "biweekly"
	Monthly   Frequency = "monthly"
	Bimonthly Frequency = "bimonthly"
	Quarterly Frequency = "quarterly"
	Yearly    Frequency = "yearly"
)

// Frequencies son las frecuencias en orden, de la más corta a la más larga.
var Frequencies = []Frequency{Weekly, Biweekly, Monthly, Bimonthly, Quarterly, Yearly}

// Valid dice si la frecuencia es una de las conocidas.
func (frequency Frequency) Valid() bool {
	return slices.Contains(Frequencies, frequency)
}

// window es el rango de días entre dos cargos seguidos que se acepta para una frecuencia
// (sección 12.2): semanal 6–8, quincenal 13–17, mensual 26–35, bimestral 55–65, trimestral
// 85–97 y anual 350–380.
type window struct {
	low  int
	high int
}

// windows son los rangos de cada frecuencia.
var windows = map[Frequency]window{
	Weekly:    {6, 8},
	Biweekly:  {13, 17},
	Monthly:   {26, 35},
	Bimonthly: {55, 65},
	Quarterly: {85, 97},
	Yearly:    {350, 380},
}

// Reglas de la detección.
const (
	// MinCharges es cuántos cargos hacen falta para sugerir una serie (sección 12.2).
	MinCharges = 3
	// MinYearlyCharges es cuántos hacen falta para una serie anual: con dos cargos separados
	// por un año ya hay historial suficiente.
	MinYearlyCharges = 2
	// MaxVariationPercent es cuánto puede alejarse un cargo de la mediana (en porcentaje).
	MaxVariationPercent = 15
	// PriceUpPercent es cuánto debe subir un cargo sobre el típico para avisar.
	PriceUpPercent = 5
	// TypicalCharges es cuántos de los últimos cargos dan el importe típico (su mediana): así
	// el típico sigue a un cambio de precio sin olvidar el de antes de inmediato.
	TypicalCharges = 6
	// LookbackMonths es cuántos meses de cargos se revisan.
	LookbackMonths = 13
)

// Charge es un cargo de un comercio en una cuenta: su fecha (sin hora) y su importe en centavos.
type Charge struct {
	Date        time.Time
	AmountCents int64
}

// Pattern es el resumen de una serie: frecuencia, importes, último cargo y el siguiente que se
// espera.
type Pattern struct {
	Frequency    Frequency
	TypicalCents int64
	LastCents    int64
	FirstDate    time.Time
	LastDate     time.Time
	NextDate     time.Time
	// Count es cuántos cargos forman la serie.
	Count int
	// PriceUp dice si el último cargo subió más de PriceUpPercent sobre el típico y sobre el
	// cargo anterior (el primer cargo con el precio nuevo; los siguientes ya no avisan).
	PriceUp bool
}

// Detect dice si los cargos de un comercio en una cuenta forman una serie recurrente (sección
// 12.2) y la resume. Lo es si:
//
//   - la mediana de los días entre cargos cae en el rango de una frecuencia;
//   - hay al menos MinCharges cargos (MinYearlyCharges si es anual) y, de los intervalos, al
//     menos uno menos que eso cae en el rango;
//   - a lo más uno de cada cinco intervalos queda fuera del rango, sin contar los que son de
//     dos periodos (un cargo que no llegó, salvo en las anuales);
//   - ningún importe se aleja más de MaxVariationPercent de la mediana.
//
// Así no se marca como recurrente un comercio con compras a intervalos o por importes
// irregulares.
func Detect(charges []Charge) (Pattern, bool) {
	sorted := sortedCharges(charges)
	if len(sorted) < MinYearlyCharges {
		return Pattern{}, false
	}
	intervals := make([]int, 0, len(sorted)-1)
	for index := 1; index < len(sorted); index++ {
		intervals = append(intervals, days(sorted[index-1].Date, sorted[index].Date))
	}
	frequency, ok := frequencyOf(median(intervals))
	if !ok {
		return Pattern{}, false
	}
	minimum := MinCharges
	if frequency == Yearly {
		minimum = MinYearlyCharges
	}
	if len(sorted) < minimum {
		return Pattern{}, false
	}
	span := windows[frequency]
	inRange, outOfRange := 0, 0
	for _, interval := range intervals {
		switch {
		case interval >= span.low && interval <= span.high:
			inRange++
		case frequency != Yearly && interval >= 2*span.low && interval <= 2*span.high:
			// Un cargo que no llegó: ni cuenta a favor ni en contra.
		default:
			outOfRange++
		}
	}
	if inRange < minimum-1 || outOfRange*5 > len(intervals) {
		return Pattern{}, false
	}
	if !steadyAmounts(sorted) {
		return Pattern{}, false
	}
	return Summarize(sorted, frequency), true
}

// Summarize resume los cargos de una serie que ya existe, con la frecuencia que tiene, sin
// revisar si siguen cumpliendo las reglas de Detect: una serie confirmada sigue su curso aunque
// suba de precio. Si no hay cargos devuelve un resumen vacío (Count cero).
func Summarize(charges []Charge, frequency Frequency) Pattern {
	sorted := sortedCharges(charges)
	if len(sorted) == 0 {
		return Pattern{Frequency: frequency}
	}
	last := sorted[len(sorted)-1]
	recent := sorted[max(0, len(sorted)-TypicalCharges):]
	amounts := make([]int64, 0, len(recent))
	for _, charge := range recent {
		amounts = append(amounts, charge.AmountCents)
	}
	pattern := Pattern{
		Frequency:    frequency,
		TypicalCents: median64(amounts),
		LastCents:    last.AmountCents,
		FirstDate:    sorted[0].Date,
		LastDate:     last.Date,
		NextDate:     NextDate(last.Date, frequency),
		Count:        len(sorted),
	}
	if len(sorted) >= 2 {
		// El típico, sin el último cargo: contra él se mide la subida.
		before := sorted[max(0, len(sorted)-1-TypicalCharges) : len(sorted)-1]
		previous := make([]int64, 0, len(before))
		for _, charge := range before {
			previous = append(previous, charge.AmountCents)
		}
		typical := median64(previous)
		prior := sorted[len(sorted)-2].AmountCents
		pattern.PriceUp = above(last.AmountCents, typical, PriceUpPercent) && above(last.AmountCents, prior, PriceUpPercent)
	}
	return pattern
}

// NextDate es la fecha en que se espera el cargo que sigue a uno: una o dos semanas después, o
// el mismo día de uno, dos, tres o doce meses después (el último día del mes si ese no tiene
// tantos días).
func NextDate(last time.Time, frequency Frequency) time.Time {
	switch frequency {
	case Weekly:
		return last.AddDate(0, 0, 7)
	case Biweekly:
		return last.AddDate(0, 0, 15)
	case Monthly:
		return addMonths(last, 1)
	case Bimonthly:
		return addMonths(last, 2)
	case Quarterly:
		return addMonths(last, 3)
	default:
		return addMonths(last, 12)
	}
}

// Overdue dice si el cargo que seguía a last ya no llegó a tiempo: hoy pasó el último día del
// rango de su frecuencia. Devuelve también la fecha en que se esperaba.
func Overdue(last time.Time, frequency Frequency, today time.Time) (time.Time, bool) {
	expected := NextDate(last, frequency)
	limit := last.AddDate(0, 0, windows[frequency].high)
	if expected.After(limit) {
		limit = expected
	}
	return expected, today.After(limit)
}

// Lapsed dice si una serie dejó de cobrar hace tanto que ya no cuenta como vigente: pasaron dos
// rangos completos de su frecuencia desde el último cargo. Una sugerida así no se suma a los
// recurrentes del mes.
func Lapsed(last time.Time, frequency Frequency, today time.Time) bool {
	return today.After(last.AddDate(0, 0, 2*windows[frequency].high))
}

// MonthlyCents es lo que una serie compromete al mes: semanal por 52/12, quincenal por dos,
// mensual igual, bimestral entre dos, trimestral entre tres y anual entre doce. Redondea al
// centavo.
func MonthlyCents(amountCents int64, frequency Frequency) int64 {
	switch frequency {
	case Weekly:
		return roundDiv(amountCents*52, 12)
	case Biweekly:
		return amountCents * 2
	case Monthly:
		return amountCents
	case Bimonthly:
		return roundDiv(amountCents, 2)
	case Quarterly:
		return roundDiv(amountCents, 3)
	default:
		return roundDiv(amountCents, 12)
	}
}

// frequencyOf devuelve la frecuencia en cuyo rango cae un intervalo de días.
func frequencyOf(interval int) (Frequency, bool) {
	for _, frequency := range Frequencies {
		span := windows[frequency]
		if interval >= span.low && interval <= span.high {
			return frequency, true
		}
	}
	return "", false
}

// steadyAmounts dice si ningún importe se aleja más de MaxVariationPercent de la mediana.
func steadyAmounts(charges []Charge) bool {
	amounts := make([]int64, 0, len(charges))
	for _, charge := range charges {
		amounts = append(amounts, charge.AmountCents)
	}
	middle := median64(amounts)
	for _, amount := range amounts {
		difference := amount - middle
		if difference < 0 {
			difference = -difference
		}
		if difference*100 > middle*MaxVariationPercent {
			return false
		}
	}
	return true
}

// above dice si amount pasa a base por más de percent por ciento.
func above(amount int64, base int64, percent int64) bool {
	return amount*100 > base*(100+percent)
}

// sortedCharges copia los cargos y los ordena por fecha.
func sortedCharges(charges []Charge) []Charge {
	sorted := slices.Clone(charges)
	slices.SortStableFunc(sorted, func(left, right Charge) int {
		return left.Date.Compare(right.Date)
	})
	return sorted
}

// days cuenta los días de una fecha a otra.
func days(from time.Time, to time.Time) int {
	return int(to.Sub(from).Hours()/24 + 0.5)
}

// median devuelve la mediana de una lista de enteros (la de abajo si son pares).
func median(values []int) int {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	return sorted[(len(sorted)-1)/2]
}

// median64 devuelve la mediana de una lista de importes, redondeada al centavo: con una
// cantidad par, el promedio de los dos de en medio.
func median64(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return roundDiv(sorted[middle-1]+sorted[middle], 2)
}

// roundDiv divide dos enteros positivos redondeando a la mitad hacia arriba.
func roundDiv(value int64, divisor int64) int64 {
	return (value*2 + divisor) / (divisor * 2)
}

// addMonths suma meses a una fecha conservando el día, o el último día del mes si ese no lo
// tiene (31 de enero más un mes es 28 o 29 de febrero, no 3 de marzo).
func addMonths(date time.Time, months int) time.Time {
	first := time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, date.Location()).AddDate(0, months, 0)
	lastDay := first.AddDate(0, 1, -1).Day()
	day := min(date.Day(), lastDay)
	return time.Date(first.Year(), first.Month(), day, 0, 0, 0, 0, date.Location())
}

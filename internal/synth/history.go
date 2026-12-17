package synth

import (
	"math/rand/v2"
	"sort"
	"time"
)

// HistoryEntry es un movimiento sintético de la historia de un espacio, para las pruebas del
// análisis de la etapa 8 (recurrentes, gasto hormiga, fugas, tablero y rendimiento). Todo es
// inventado: comercios genéricos, importes al azar con semilla fija.
type HistoryEntry struct {
	Date time.Time
	// Account es «debit» (la cuenta de nómina) o «card» (la tarjeta de crédito).
	Account     string
	Description string
	// Type es expense, income o adjustment.
	Type        string
	AmountCents int64
	// Category es el nombre de una categoría de las que se siembran en cada espacio (sección
	// 7.10), de gasto o de ingreso según Type.
	Category string
	Business bool
}

// HistoryOptions dice qué historia generar.
type HistoryOptions struct {
	// End es el último día de la historia (incluido) y Months cuántos meses abarca, contando el
	// de End: con 13, la historia empieza el día 1 del mismo mes del año anterior.
	End    time.Time
	Months int
	// Extra es cuántas compras de relleno se agregan por mes, para el volumen de la prueba de
	// rendimiento (unas 400 por mes dan unos 15,000 movimientos en tres años).
	Extra int
	// Seed fija los números al azar: la misma semilla da la misma historia.
	Seed uint64
}

// Comercios fijos de la historia, para que las pruebas los busquen.
const (
	// Suscripciones mensuales en la tarjeta.
	MerchantNetflix = "NETFLIX.COM 866-579"
	MerchantSpotify = "SPOTIFY MEXICO"
	// Una suscripción que empezó dos meses antes del final: es «nueva» en el tablero de fugas.
	MerchantDisney = "DISNEY PLUS"
	// La suscripción anual, cobrada el día 5 del mes de End de cada año.
	MerchantPrime = "AMAZON PRIME MX"
	// Gastos fijos de la cuenta de nómina.
	MerchantRent    = "RENTA DEPTO"
	MerchantGym     = "SMART FIT POLANCO"
	MerchantTelecom = "TELMEX INFINITUM"
	// Un comercio con compras irregulares en fecha e importe: no debe salir como recurrente.
	MerchantIrregular = "LIVERPOOL INSURGENTES"
	// La luz: bimestral, pero con importes que varían más de 15 %.
	MerchantPower = "CFE SUMINISTRADOR"
)

// fillers son los comercios de relleno, con su categoría y el rango de sus importes.
var fillers = []struct {
	name     string
	category string
	low      int64
	high     int64
}{
	{"MERCADO LIBRE", "Hogar y muebles", 15000, 250000},
	{"FARMACIA GUADALAJARA", "Farmacia", 4000, 90000},
	{"7 ELEVEN", "Café y antojos", 2500, 18000},
	{"RAPPI", "Comida a domicilio", 15000, 60000},
	{"DIDI FOOD", "Comida a domicilio", 12000, 55000},
	{"CINEPOLIS", "Entretenimiento", 9000, 45000},
	{"HOME DEPOT", "Hogar y muebles", 20000, 400000},
	{"SANBORNS", "Restaurantes", 18000, 90000},
	{"SORIANA", "Supermercado", 30000, 200000},
	{"CHEDRAUI", "Supermercado", 25000, 180000},
	{"PETCO", "Mascotas", 20000, 150000},
	{"ESTACIONAMIENTO", "Estacionamiento", 2000, 12000},
	{"CASETA AUTOPISTA", "Casetas", 4000, 25000},
	{"PALACIO DE HIERRO", "Ropa y cuidado personal", 50000, 600000},
	{"SUBURBIA", "Ropa y cuidado personal", 25000, 150000},
	{"GANDHI LIBRERIA", "Educación", 15000, 120000},
	{"BENAVIDES", "Farmacia", 3000, 70000},
	{"COSTCO", "Supermercado", 80000, 450000},
	{"ITALIANNIS", "Restaurantes", 40000, 160000},
	{"LA COMER", "Supermercado", 30000, 220000},
}

// History genera la historia sintética de un espacio: los gastos fijos y las suscripciones,
// compras del día a día (súper, gasolina, comida, antojos chicos que son gasto hormiga),
// compras irregulares, la nómina quincenal, ingresos y gastos de negocio, intereses de la
// tarjeta, ajustes de saldo y, si se pide, compras de relleno. Devuelve los movimientos en
// orden de fecha.
func History(options HistoryOptions) []HistoryEntry {
	random := rand.New(rand.NewPCG(options.Seed, options.Seed^0x5bd1e9955bd1e995))
	end := day(options.End)
	start := time.Date(end.Year(), end.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -(options.Months - 1), 0)
	var entries []HistoryEntry
	add := func(date time.Time, entry HistoryEntry) {
		if date.Before(start) || date.After(end) {
			return
		}
		entry.Date = date
		entries = append(entries, entry)
	}
	between := func(low int64, high int64) int64 {
		return low + random.Int64N(high-low+1)
	}

	for month := start; !month.After(end); month = month.AddDate(0, 1, 0) {
		days := month.AddDate(0, 1, -1).Day()
		at := func(dayOfMonth int) time.Time {
			return month.AddDate(0, 0, min(dayOfMonth, days)-1)
		}
		randomDay := func() time.Time {
			return at(1 + random.IntN(days))
		}

		// Gastos fijos y suscripciones.
		add(at(1), HistoryEntry{Account: "debit", Description: MerchantRent, Type: "expense", AmountCents: 1200000, Category: "Renta o hipoteca"})
		add(at(2), HistoryEntry{Account: "debit", Description: MerchantGym, Type: "expense", AmountCents: 49900, Category: "Entretenimiento"})
		add(at(3), HistoryEntry{Account: "card", Description: MerchantSpotify, Type: "expense", AmountCents: 12900, Category: "Suscripciones"})
		add(at(8), HistoryEntry{Account: "debit", Description: MerchantTelecom, Type: "expense", AmountCents: 58900, Category: "Internet y teléfono"})
		add(at(12), HistoryEntry{Account: "card", Description: MerchantNetflix, Type: "expense", AmountCents: 21900, Category: "Suscripciones"})
		if !month.Before(time.Date(end.Year(), end.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -2, 0)) {
			add(at(6), HistoryEntry{Account: "card", Description: MerchantDisney, Type: "expense", AmountCents: 15900, Category: "Suscripciones"})
		}
		if month.Month() == end.Month() {
			add(at(5), HistoryEntry{Account: "card", Description: MerchantPrime, Type: "expense", AmountCents: 89900, Category: "Suscripciones"})
		}
		if month.Month()%2 == 0 {
			add(at(20), HistoryEntry{Account: "debit", Description: MerchantPower, Type: "expense", AmountCents: between(60000, 180000), Category: "Luz"})
		}

		// Nómina quincenal e ingresos del negocio.
		add(at(15), HistoryEntry{Account: "debit", Description: "NOMINA EMPRESA", Type: "income", AmountCents: 2500000, Category: "Sueldo u honorarios"})
		add(at(days), HistoryEntry{Account: "debit", Description: "NOMINA EMPRESA", Type: "income", AmountCents: 2500000, Category: "Sueldo u honorarios"})
		for range 1 + random.IntN(2) {
			add(randomDay(), HistoryEntry{Account: "debit", Description: "PAGO CLIENTE", Type: "income", AmountCents: between(800000, 3000000), Category: "Facturación", Business: true})
		}
		for range 1 + random.IntN(3) {
			add(randomDay(), HistoryEntry{Account: "card", Description: "OFFICE DEPOT", Type: "expense", AmountCents: between(30000, 250000), Category: "Hogar y muebles", Business: true})
		}

		// Compras irregulares.
		for range random.IntN(4) {
			add(randomDay(), HistoryEntry{Account: "card", Description: MerchantIrregular, Type: "expense", AmountCents: between(30000, 350000), Category: "Ropa y cuidado personal"})
		}

		// Súper cada cinco a nueve días, alternando la cuenta.
		for date := at(1 + random.IntN(5)); date.Month() == month.Month(); date = date.AddDate(0, 0, 5+random.IntN(5)) {
			account := "card"
			if date.Day()%2 == 0 {
				account = "debit"
			}
			add(date, HistoryEntry{Account: account, Description: "WALMART SUPERCENTER", Type: "expense", AmountCents: between(60000, 240000), Category: "Supermercado"})
		}

		// Gasolina, restaurantes y transporte.
		for range 3 + random.IntN(3) {
			add(randomDay(), HistoryEntry{Account: "card", Description: "OXXO GAS", Type: "expense", AmountCents: between(70000, 120000), Category: "Gasolina"})
		}
		for range 2 + random.IntN(4) {
			add(randomDay(), HistoryEntry{Account: "card", Description: "RESTAURANTE EL BAJIO", Type: "expense", AmountCents: between(35000, 150000), Category: "Restaurantes"})
		}
		for range 4 + random.IntN(7) {
			add(randomDay(), HistoryEntry{Account: "card", Description: "UBER TRIP", Type: "expense", AmountCents: between(6000, 28000), Category: "Taxi y apps"})
		}

		// Gasto hormiga: antojos y café chicos, muchas veces al mes.
		for range 10 + random.IntN(7) {
			add(randomDay(), HistoryEntry{Account: "debit", Description: "OXXO", Type: "expense", AmountCents: between(2500, 15000), Category: "Café y antojos"})
		}
		for range 3 + random.IntN(4) {
			add(randomDay(), HistoryEntry{Account: "card", Description: "STARBUCKS", Type: "expense", AmountCents: between(6500, 14000), Category: "Café y antojos"})
		}

		// Intereses de la tarjeta la mitad de los meses y un ajuste de saldo cada tres.
		if random.IntN(2) == 0 {
			add(at(21), HistoryEntry{Account: "card", Description: "INTERESES ORDINARIOS", Type: "expense", AmountCents: between(20000, 90000), Category: "Intereses y comisiones"})
		}
		if month.Month()%3 == 0 {
			add(at(25), HistoryEntry{Account: "debit", Description: "Ajuste por verificación de saldo", Type: "adjustment", AmountCents: between(50000, 300000), Category: "Sin registrar"})
		}

		// Relleno para el volumen.
		for range options.Extra {
			filler := fillers[random.IntN(len(fillers))]
			account := "card"
			if random.IntN(3) == 0 {
				account = "debit"
			}
			add(randomDay(), HistoryEntry{Account: account, Description: filler.name, Type: "expense", AmountCents: between(filler.low, filler.high), Category: filler.category})
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].Date.Before(entries[j].Date)
	})
	return entries
}

// day quita la hora de una fecha y la deja en UTC.
func day(value time.Time) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}

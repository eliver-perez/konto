package synth

import (
	"context"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
)

// Statement es un estado de cuenta sintético de un banco de prueba inventado: sus páginas y lo que
// un perfil de lectura debe sacar de él. Las pruebas de la importación comparan lo leído con
// Summary y Movements, en la versión de texto y en la rasterizada.
type Statement struct {
	// Name es la base del nombre de archivo y también el de su perfil en testdata/profiles.
	Name string
	// Bank es el nombre del banco inventado, tal como sale impreso.
	Bank string
	// Kind es credit_card o debit, como el tipo de cuenta de los perfiles.
	Kind      string
	Summary   Summary
	Movements []Movement
	pages     [][]Text
}

// Summary son los datos del resumen que trae impresos el estado de cuenta. Las fechas van como
// AAAA-MM-DD; un campo vacío o en cero es que ese formato no lo imprime.
type Summary struct {
	PeriodStart            string
	StatementDate          string
	DueDate                string
	OpeningBalanceCents    int64
	StatementBalanceCents  int64
	MinimumPaymentCents    int64
	NoInterestPaymentCents int64
	TotalChargesCents      int64
	TotalCreditsCents      int64
}

// Movement es un renglón de movimientos tal como debe leerse.
type Movement struct {
	// Date es AAAA-MM-DD.
	Date string
	// Description es el texto completo, con sus renglones de continuación unidos por un espacio y
	// sin el dato de la moneda extranjera.
	Description string
	AmountCents int64
	// Direction es out (cargo o retiro) o in (abono o depósito).
	Direction string
	// Kind es movement, payment (pago a la tarjeta) o installment (mensualidad de un plan MSI).
	Kind                string
	PlasticLast4        string
	InstallmentNumber   int
	InstallmentMonths   int
	OriginalCurrency    string
	OriginalAmountCents int64
}

// TextPDF devuelve la versión con texto del estado de cuenta.
func (statement Statement) TextPDF() []byte {
	return TextPDF(statement.pages)
}

// ScannedPDF devuelve la versión rasterizada (solo imágenes), siempre igual para el mismo estado de
// cuenta: la semilla del ruido sale de su nombre.
func (statement Statement) ScannedPDF(ctx context.Context) ([]byte, error) {
	seed := fnv.New64a()
	seed.Write([]byte(statement.Name))
	return Rasterize(ctx, statement.TextPDF(), seed.Sum64())
}

// Statements devuelve los tres estados de cuenta sintéticos: una tarjeta con adicional y MSI, una
// tarjeta con compras en dólares y una cuenta de débito con saldo corrido.
func Statements() []Statement {
	return []Statement{northCard(), imaginaryCard(), inventedDebit()}
}

// Medidas de la página de los estados de cuenta sintéticos, en puntos. Courier de 10 puntos mide 6
// puntos por carácter: caben 85 columnas entre los márgenes.
const (
	sheetMargin = 50.0
	sheetTop    = 740.0
	sheetBottom = 50.0
	bodySize    = 10.0
	bodyLeading = 14.0
	titleSize   = 14.0
)

// Leyenda que llevan todas las páginas: estos PDF nunca deben confundirse con uno real.
const syntheticNotice = "DOCUMENTO SINTETICO DE PRUEBA - DATOS INVENTADOS"

// sheet acomoda renglones de texto, de arriba hacia abajo, en páginas carta.
type sheet struct {
	pages [][]Text
	y     float64
}

// newSheet empieza un documento con su primera página.
func newSheet() *sheet {
	paper := &sheet{}
	paper.newPage()
	return paper
}

// newPage empieza una página nueva arriba.
func (paper *sheet) newPage() {
	paper.pages = append(paper.pages, nil)
	paper.y = sheetTop
}

// add escribe un renglón y baja el cursor. Pasarse del margen inferior es un error de diseño del
// estado de cuenta sintético, no un dato: por eso detiene el programa.
func (paper *sheet) add(font string, size, advance float64, value string) {
	if paper.y < sheetBottom {
		panic("synth: el renglón no cabe en la página: " + value)
	}
	last := len(paper.pages) - 1
	if value != "" {
		paper.pages[last] = append(paper.pages[last], Text{X: sheetMargin, Y: paper.y, Font: font, Size: size, Value: value})
	}
	paper.y -= advance
}

// title escribe un título en Helvetica negrita.
func (paper *sheet) title(value string) {
	paper.add(FontSans, titleSize, 22, value)
}

// line escribe un renglón en Courier, con formato de fmt.
func (paper *sheet) line(format string, args ...any) {
	paper.add(FontMono, bodySize, bodyLeading, fmt.Sprintf(format, args...))
}

// blank deja un renglón vacío.
func (paper *sheet) blank() {
	paper.y -= bodyLeading
}

// money escribe un importe en centavos con comas de miles y punto decimal: 1,245.80.
func money(cents int64) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	digits := strconv.FormatInt(cents/100, 10)
	var grouped strings.Builder
	for index, digit := range digits {
		if index > 0 && (len(digits)-index)%3 == 0 {
			grouped.WriteByte(',')
		}
		grouped.WriteRune(digit)
	}
	return fmt.Sprintf("%s%s.%02d", sign, grouped.String(), cents%100)
}

// Meses abreviados en español, como los imprimen los bancos.
var spanishMonths = []string{"ENE", "FEB", "MAR", "ABR", "MAY", "JUN", "JUL", "AGO", "SEP", "OCT", "NOV", "DIC"}

// dateParts separa una fecha AAAA-MM-DD en año, mes y día.
func dateParts(date string) (year, month, day int) {
	if _, err := fmt.Sscanf(date, "%d-%d-%d", &year, &month, &day); err != nil {
		panic("synth: fecha inválida " + date)
	}
	return year, month, day
}

// dashedDate escribe 07-OCT-2026.
func dashedDate(date string) string {
	year, month, day := dateParts(date)
	return fmt.Sprintf("%02d-%s-%04d", day, spanishMonths[month-1], year)
}

// slashedDate escribe 07/10/2026 o, con año corto, 07/10/26.
func slashedDate(date string, shortYear bool) string {
	year, month, day := dateParts(date)
	if shortYear {
		return fmt.Sprintf("%02d/%02d/%02d", day, month, year%100)
	}
	return fmt.Sprintf("%02d/%02d/%04d", day, month, year)
}

// shortDate escribe 07 OCT, sin año.
func shortDate(date string) string {
	_, month, day := dateParts(date)
	return fmt.Sprintf("%02d %s", day, spanishMonths[month-1])
}

// entry es un movimiento con lo que se imprime para él: su primer renglón de descripción y los
// renglones de continuación.
type entry struct {
	Movement
	printed      string
	continuation []string
}

// charge arma un cargo común.
func charge(date, description string, cents int64) entry {
	return entry{Movement: Movement{Date: date, Description: description, AmountCents: cents, Direction: "out", Kind: "movement"}, printed: description}
}

// credit arma un abono común.
func credit(date, description string, cents int64) entry {
	item := charge(date, description, cents)
	item.Direction = "in"
	return item
}

// continued agrega renglones de continuación, que también forman parte de la descripción.
func (item entry) continued(lines ...string) entry {
	item.continuation = append(item.continuation, lines...)
	item.Description = strings.Join(append([]string{item.printed}, item.continuation...), " ")
	return item
}

// totals suma los cargos y los abonos de una lista de movimientos.
func totals(items []entry) (charges, credits int64) {
	for _, item := range items {
		if item.Direction == "out" {
			charges += item.AmountCents
		} else {
			credits += item.AmountCents
		}
	}
	return charges, credits
}

// movements quita a cada entrada lo que solo sirve para imprimirla.
func movements(items []entry) []Movement {
	list := make([]Movement, 0, len(items))
	for _, item := range items {
		list = append(list, item.Movement)
	}
	return list
}

// minimumPayment calcula el pago mínimo impreso: el mayor entre 1.5 % del saldo y 1.25 % del límite
// de crédito, redondeado al peso hacia arriba y nunca mayor que el saldo.
func minimumPayment(balance, limit int64) int64 {
	minimum := max((balance*150+9999)/10000, (limit*125+9999)/10000)
	minimum = (minimum + 99) / 100 * 100
	return min(minimum, balance)
}

// northCard es el formato del «Banco del Norte Ficticio»: tarjeta de crédito con tarjeta titular y
// adicional en secciones separadas, una mensualidad MSI, abonos con signo menos, una descripción con
// continuación y dos páginas.
func northCard() Statement {
	const (
		holder     = "4821"
		additional = "7710"
		opening    = 845030
		limit      = 6000000
	)
	payment := credit("2026-10-09", "SU PAGO GRACIAS", opening)
	payment.Kind = "payment"
	furniture := charge("2026-10-15", "MUEBLERIA EL ROBLE MSI 03/12", 125000)
	furniture.Kind = "installment"
	furniture.InstallmentNumber, furniture.InstallmentMonths = 3, 12
	holderItems := []entry{
		charge("2026-10-07", "SUPERMERCADO LA ESPIGA SUC 12", 124580),
		payment,
		charge("2026-10-12", "GASOLINERA RUTA NORTE", 85000),
		furniture,
		charge("2026-10-18", "FARMACIA DEL PUENTE", 31245).continued("SUCURSAL PLAZA ORIENTE"),
		charge("2026-10-22", "SERVICIO DE VIDEO IMAGINARIO", 21900),
		charge("2026-10-28", "RESTAURANTE EL FOGON", 118000),
	}
	additionalItems := []entry{
		charge("2026-10-10", "CAFETERIA LA TAZA ROTA", 9650),
		charge("2026-10-14", "LIBRERIA PAGINA CIEN", 45800),
		credit("2026-10-20", "DEVOLUCION LIBRERIA PAGINA CIEN", 15800),
		charge("2026-10-25", "ESTACIONAMIENTO CENTRO HISTORICO", 4500),
	}
	feeItems := []entry{
		charge("2026-11-05", "COMISION POR ANUALIDAD", 65000),
		charge("2026-11-05", "IVA DE COMISION", 10400),
	}
	for index := range holderItems {
		holderItems[index].PlasticLast4 = holder
	}
	for index := range additionalItems {
		additionalItems[index].PlasticLast4 = additional
	}
	for index := range feeItems {
		feeItems[index].PlasticLast4 = holder
	}
	all := append(append(append([]entry{}, holderItems...), additionalItems...), feeItems...)
	charges, credits := totals(all)
	balance := opening + charges - credits
	summary := Summary{
		PeriodStart:            "2026-10-06",
		StatementDate:          "2026-11-05",
		DueDate:                "2026-11-25",
		OpeningBalanceCents:    opening,
		StatementBalanceCents:  balance,
		MinimumPaymentCents:    minimumPayment(balance, limit),
		NoInterestPaymentCents: balance,
		TotalChargesCents:      charges,
		TotalCreditsCents:      credits,
	}

	paper := newSheet()
	paper.title("BANCO DEL NORTE FICTICIO")
	paper.line(syntheticNotice)
	paper.line("ESTADO DE CUENTA - TARJETA DE CREDITO ORO NORTE")
	paper.line("TITULAR: CLIENTE DE PRUEBA UNO")
	paper.line("TARJETA: XXXX XXXX XXXX %s", holder)
	paper.blank()
	paper.line("RESUMEN DEL PERIODO")
	summaryLine := func(label, value string) {
		paper.line("%-34s%s", label, value)
	}
	summaryLine("PERIODO:", dashedDate(summary.PeriodStart)+" AL "+dashedDate(summary.StatementDate))
	summaryLine("FECHA DE CORTE:", dashedDate(summary.StatementDate))
	summaryLine("FECHA LIMITE DE PAGO:", dashedDate(summary.DueDate))
	summaryLine("LIMITE DE CREDITO:", "$"+money(limit))
	summaryLine("SALDO ANTERIOR:", "$"+money(opening))
	summaryLine("(+) CARGOS DEL PERIODO:", "$"+money(charges))
	summaryLine("(-) ABONOS DEL PERIODO:", "$"+money(credits))
	summaryLine("SALDO AL CORTE:", "$"+money(balance))
	summaryLine("PAGO PARA NO GENERAR INTERESES:", "$"+money(summary.NoInterestPaymentCents))
	summaryLine("PAGO MINIMO:", "$"+money(summary.MinimumPaymentCents))
	paper.blank()
	paper.line("DETALLE DE MOVIMIENTOS")
	paper.line("%-11s  %-48s%12s", "FECHA", "DESCRIPCION", "IMPORTE")
	movementLine := func(item entry) {
		amount := money(item.AmountCents)
		if item.Direction == "in" {
			amount = "-" + amount
		}
		paper.line("%-11s  %-48s%12s", dashedDate(item.Date), item.printed, amount)
		for _, extra := range item.continuation {
			paper.line("%13s%s", "", extra)
		}
	}
	paper.line("TARJETA TITULAR TERMINACION %s", holder)
	paper.line("%-11s  %-48s%12s", dashedDate(summary.PeriodStart), "SALDO ANTERIOR", money(opening))
	for _, item := range holderItems {
		movementLine(item)
	}
	paper.blank()
	paper.line("%70s", "PAGINA 1 DE 2")

	paper.newPage()
	paper.title("BANCO DEL NORTE FICTICIO")
	paper.line(syntheticNotice)
	paper.line("DETALLE DE MOVIMIENTOS (CONTINUACION)")
	paper.blank()
	paper.line("TARJETA ADICIONAL TERMINACION %s", additional)
	for _, item := range additionalItems {
		movementLine(item)
	}
	paper.blank()
	paper.line("TARJETA TITULAR TERMINACION %s - COMISIONES", holder)
	for _, item := range feeItems {
		movementLine(item)
	}
	paper.blank()
	paper.line("TOTAL DE MOVIMIENTOS: CARGOS $%s  ABONOS $%s", money(charges), money(credits))
	paper.blank()
	paper.line("AVISO: ESTE DOCUMENTO NO TIENE VALIDEZ. LOS DATOS SON INVENTADOS.")
	paper.blank()
	paper.line("%70s", "PAGINA 2 DE 2")

	return Statement{
		Name:      "norte-tarjeta",
		Bank:      "Banco del Norte Ficticio",
		Kind:      "credit_card",
		Summary:   summary,
		Movements: movements(all),
		pages:     paper.pages,
	}
}

// imaginaryCard es el formato de «Banca Imaginaria»: tarjeta de crédito con fecha de operación y de
// cargo (dd/mm/aa), compras en dólares con su tipo de cambio en el renglón siguiente, abonos con
// signo más, dos compras iguales el mismo día y el resumen en dos columnas.
func imaginaryCard() Statement {
	const (
		last4   = "3307"
		opening = 321000
	)
	foreign := func(date, description string, cents, usdCents int64, rate string) entry {
		item := charge(date, description, cents)
		item.OriginalCurrency = "USD"
		item.OriginalAmountCents = usdCents
		item.continuation = []string{"USD " + money(usdCents) + " TC " + rate}
		return item
	}
	payment := credit("2026-10-08", "PAGO RECIBIDO GRACIAS", opening)
	payment.Kind = "payment"
	items := []entry{
		foreign("2026-10-06", "SUSCRIPCION NUBE GLOBAL INC", 29502, 1599, "18.4500"),
		payment,
		charge("2026-10-11", "TIENDA DEPORTIVA EL MARATON", 134900),
		foreign("2026-10-15", "HOTEL PLAYA SERENA RESERVA", 462775, 25000, "18.5110"),
		credit("2026-10-19", "BONIFICACION CARGO NO RECONOCIDO", 12000),
		charge("2026-10-21", "PANADERIA LA HOGAZA", 8740),
		charge("2026-10-21", "PANADERIA LA HOGAZA", 8740),
		foreign("2026-10-27", "APP DE TRANSPORTE GLOBAL", 21430, 1150, "18.6348"),
		charge("2026-11-02", "LIBRERIA DIGITAL MUNDIAL", 38900).continued("COMPRA DE LIBROS ELECTRONICOS"),
	}
	posted := map[string]string{
		"2026-10-06": "2026-10-07", "2026-10-08": "2026-10-08", "2026-10-11": "2026-10-12",
		"2026-10-15": "2026-10-16", "2026-10-19": "2026-10-20", "2026-10-21": "2026-10-22",
		"2026-10-27": "2026-10-28", "2026-11-02": "2026-11-03",
	}
	charges, credits := totals(items)
	balance := opening + charges - credits
	summary := Summary{
		PeriodStart:            "2026-10-05",
		StatementDate:          "2026-11-04",
		DueDate:                "2026-11-24",
		OpeningBalanceCents:    opening,
		StatementBalanceCents:  balance,
		MinimumPaymentCents:    minimumPayment(balance, 3500000),
		NoInterestPaymentCents: balance,
		TotalChargesCents:      charges,
		TotalCreditsCents:      credits,
	}

	paper := newSheet()
	paper.title("BANCA IMAGINARIA")
	paper.line(syntheticNotice)
	paper.line("TARJETA DE CREDITO CLASICA IMAGINARIA          TERMINACION %s", last4)
	paper.line("TITULAR: CLIENTE DE PRUEBA DOS")
	paper.blank()
	twoColumns := func(leftLabel, leftValue, rightLabel, rightValue string) {
		paper.line("%-22s%-12s  %-32s%14s", leftLabel, leftValue, rightLabel, rightValue)
	}
	twoColumns("PERIODO DEL:", slashedDate(summary.PeriodStart, false), "SALDO ANTERIOR:", money(opening))
	twoColumns("FECHA DE CORTE:", slashedDate(summary.StatementDate, false), "COMPRAS Y CARGOS:", money(charges))
	twoColumns("FECHA LIMITE DE PAGO:", slashedDate(summary.DueDate, false), "PAGOS Y ABONOS:", money(credits))
	twoColumns("", "", "SALDO TOTAL AL CORTE:", money(balance))
	twoColumns("", "", "PAGO MINIMO:", money(summary.MinimumPaymentCents))
	twoColumns("", "", "PAGO PARA NO GENERAR INTERESES:", money(summary.NoInterestPaymentCents))
	paper.blank()
	paper.line("MOVIMIENTOS DEL PERIODO")
	paper.line("%-8s  %-8s  %-44s%12s", "F. OPER", "F. CARGO", "CONCEPTO", "IMPORTE")
	for _, item := range items {
		amount := money(item.AmountCents)
		if item.Direction == "in" {
			amount = "+" + amount
		}
		paper.line("%-8s  %-8s  %-44s%12s", slashedDate(item.Date, true), slashedDate(posted[item.Date], true), item.printed, amount)
		for _, extra := range item.continuation {
			paper.line("%20s%s", "", extra)
		}
	}
	paper.blank()
	paper.line("TOTAL CARGOS %s     TOTAL ABONOS %s", money(charges), money(credits))
	paper.blank()
	paper.line("LAS COMPRAS EN MONEDA EXTRANJERA SE CONVIERTEN AL TIPO DE CAMBIO DEL DIA DE CARGO.")

	return Statement{
		Name:      "imaginaria-tarjeta",
		Bank:      "Banca Imaginaria",
		Kind:      "credit_card",
		Summary:   summary,
		Movements: movements(items),
		pages:     paper.pages,
	}
}

// inventedDebit es el formato de «Caja Inventada»: cuenta de débito con columnas de retiros y
// depósitos y saldo corrido, fechas sin año (07 NOV) y una descripción con continuación. La
// dirección de cada renglón solo se sabe por el cambio del saldo.
func inventedDebit() Statement {
	const opening = 1250000
	items := []entry{
		credit("2026-11-03", "DEPOSITO NOMINA EMPRESA FICTICIA", 1800000),
		charge("2026-11-05", "PAGO TARJETA BANCO DEL NORTE", 845030),
		charge("2026-11-07", "RETIRO CAJERO AUTOMATICO SUC 44", 200000),
		charge("2026-11-10", "TRANSFERENCIA A TERCERO RENTA", 950000).continued("REF 00123 DEPARTAMENTO"),
		charge("2026-11-12", "COMPRA TIENDA DE CONVENIENCIA", 18550),
		credit("2026-11-15", "DEPOSITO TRANSFERENCIA RECIBIDA", 125000),
		charge("2026-11-18", "PAGO SERVICIO DE LUZ", 64200),
		charge("2026-11-22", "COMPRA FARMACIA DEL PUENTE", 31245),
		credit("2026-11-25", "INTERESES GANADOS", 815),
		charge("2026-11-28", "COMISION MANEJO DE CUENTA", 5000),
		charge("2026-11-28", "IVA COMISION", 800),
	}
	withdrawals, deposits := totals(items)
	closing := opening - withdrawals + deposits
	summary := Summary{
		PeriodStart:           "2026-11-01",
		StatementDate:         "2026-11-30",
		OpeningBalanceCents:   opening,
		StatementBalanceCents: closing,
		TotalChargesCents:     withdrawals,
		TotalCreditsCents:     deposits,
	}

	paper := newSheet()
	paper.title("CAJA INVENTADA")
	paper.line(syntheticNotice)
	paper.line("ESTADO DE CUENTA DE DEBITO - CUENTA AHORRO FACIL TERMINACION 5520")
	paper.line("TITULAR: CLIENTE DE PRUEBA TRES")
	paper.line("PERIODO DEL %s AL %s", slashedDate(summary.PeriodStart, false), slashedDate(summary.StatementDate, false))
	paper.line("FECHA DE CORTE: %s", slashedDate(summary.StatementDate, false))
	paper.blank()
	paper.line("%-22s%14s", "SALDO INICIAL", money(opening))
	paper.line("%-22s%14s", "DEPOSITOS", money(deposits))
	paper.line("%-22s%14s", "RETIROS", money(withdrawals))
	paper.line("%-22s%14s", "SALDO FINAL", money(closing))
	paper.blank()
	paper.line("DETALLE DE OPERACIONES")
	paper.line("%-6s  %-34s%12s%12s%13s", "FECHA", "CONCEPTO", "RETIROS", "DEPOSITOS", "SALDO")
	paper.line("%-6s  %-34s%12s%12s%13s", shortDate(summary.PeriodStart), "SALDO INICIAL", "", "", money(opening))
	running := int64(opening)
	for _, item := range items {
		out, in := "", ""
		if item.Direction == "out" {
			running -= item.AmountCents
			out = money(item.AmountCents)
		} else {
			running += item.AmountCents
			in = money(item.AmountCents)
		}
		paper.line("%-6s  %-34s%12s%12s%13s", shortDate(item.Date), item.printed, out, in, money(running))
		for _, extra := range item.continuation {
			paper.line("%8s%s", "", extra)
		}
	}
	paper.blank()
	paper.line("FIN DEL DETALLE")
	paper.blank()
	paper.line("CONSULTA TUS MOVIMIENTOS EN LA SUCURSAL IMAGINARIA MAS CERCANA.")

	return Statement{
		Name:      "inventada-debito",
		Bank:      "Caja Inventada",
		Kind:      "debit",
		Summary:   summary,
		Movements: movements(items),
		pages:     paper.pages,
	}
}

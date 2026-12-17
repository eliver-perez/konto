package statements

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/eliver-perez/konto/internal/extract"
)

// Piezas de las expresiones del lector genérico: una fecha (numérica, AAAA-MM-DD o con el mes
// abreviado, con un cero del OCR en lugar de la O) y un importe con dos decimales.
const (
	genericDate   = `\d{1,2}[/-]\d{1,2}[/-]\d{2,4}|\d{4}-\d{2}-\d{2}|\d{1,2}[-/ ][A-Za-z0]{3}[A-Za-z]*\.?(?:[-/ ]\d{4}|[-/]\d{2})?`
	genericAmount = `-?\$?\s?[\d,.]*\d[.,]\d{2}\b`
)

// Expresiones del lector genérico (sección 10.5).
var (
	// genericLine reconoce un renglón que empieza con una fecha (y quizá una segunda, la de
	// cargo), con alguna basura del OCR antes; rest es lo que sigue.
	genericLine = regexp.MustCompile(`^\s*[.,'"|]?\s*(?P<date>` + genericDate + `)(?:\s+(?:` + genericDate + `))?\s+(?P<rest>\S.*)$`)
	// amountToken es un importe suelto: con signo de pesos, signo antes o después, o CR.
	amountToken = regexp.MustCompile(`(?i)^([+-]?)\$?(?:\d{1,3}(?:[,.]\d{3})+|\d+)[.,]\d{2}(CR|[+-])?$`)
	// currencyCode es un código de moneda extranjera que suele ir antes de un importe original.
	currencyCode = regexp.MustCompile(`^(USD|EUR|CAD|GBP|JPY|CHF)$`)
	// genericIgnore son renglones con fecha que no son movimientos: saldos y totales.
	genericIgnore = regexp.MustCompile(`(?i)^(saldo\s+(anterior|inicial|final|al\s+corte|promedio)|total\b)`)
	// genericPlastic es el encabezado de la sección de un plástico.
	genericPlastic = regexp.MustCompile(`(?i)^\s*tarjeta\s+(?:titular|adicional)\b\D*?(?P<last4>\d{4})\b`)
	// genericForeign es un importe original en moneda extranjera, con su tipo de cambio si lo trae.
	genericForeign = regexp.MustCompile(`(?i)\b(?P<original_currency>USD|EUR|CAD|GBP|JPY|CHF)\s*\$?\s*(?P<original_amount>\d[\d,]*[.,]\d{2})\b(?:\s+(?:T\.?\s?C\.?|TIPO\s+DE\s+CAMBIO)\s*:?\s*[\d.,]+)?`)
	// genericInstallment es la mensualidad de un plan: «MSI 03/12», «MENSUALIDAD 3 DE 12».
	genericInstallment = regexp.MustCompile(`(?i)(?:\bMSI\b|meses\s+sin\s+intereses|mensualidad)\D{0,5}(?P<number>\d{1,2})\s*(?:/|de)\s*(?P<months>\d{1,2})\b`)
	// genericPayment reconoce, entre los abonos de una tarjeta, el pago a la tarjeta.
	genericPayment = regexp.MustCompile(`(?i)\bpago\b`)
	// Palabras de abono (sección 10.5). En una cuenta de débito «pago» es un cargo (pago de un
	// servicio), por eso no está en su lista.
	genericCardCredit  = regexp.MustCompile(`(?i)\b(pago|abono|dep[oó]sito|bonificaci[oó]n|devoluci[oó]n|reembolso)\b`)
	genericDebitCredit = regexp.MustCompile(`(?i)\b(abono|dep[oó]sito|bonificaci[oó]n|devoluci[oó]n|reembolso)\b`)
)

// genericSummary son las frases comunes de los datos del resumen. Entre la frase y el valor solo
// puede haber espacios y signos (dos puntos, el signo de pesos), hasta 40: los resúmenes en
// columnas dejan mucho espacio.
var genericSummary = map[string]*regexp.Regexp{
	FieldStatementDate: regexp.MustCompile(`(?i)fecha\s+de\s+corte(?:[^\dA-Za-z]{0,40}?)(?P<value>` + genericDate + `)`),
	FieldDueDate:       regexp.MustCompile(`(?i)(?:fecha\s+l[ií]mite\s+de\s+pago|pagar\s+antes\s+del?)(?:[^\dA-Za-z]{0,40}?)(?P<value>` + genericDate + `)`),
	FieldPeriodStart:   regexp.MustCompile(`(?i)periodo\b(?:\s+del)?(?:[^\dA-Za-z]{0,40}?)(?P<value>` + genericDate + `)`),
	FieldOpeningBalance: regexp.MustCompile(
		`(?i)saldo\s+(?:anterior|inicial)(?:[^\dA-Za-z]{0,40}?)(?P<value>` + genericAmount + `)`),
	FieldStatementBalance: regexp.MustCompile(
		`(?i)(?:saldo\s+(?:total\s+)?al\s+corte|saldo\s+final|nuevo\s+saldo|saldo\s+actual)(?:[^\dA-Za-z]{0,40}?)(?P<value>` + genericAmount + `)`),
	FieldMinimumPayment: regexp.MustCompile(`(?i)pago\s+m[ií]nimo(?:[^\dA-Za-z]{0,40}?)(?P<value>` + genericAmount + `)`),
	FieldNoInterestPayment: regexp.MustCompile(
		`(?i)pago\s+para\s+no\s+generar\s+intereses(?:[^\dA-Za-z]{0,40}?)(?P<value>` + genericAmount + `)`),
	FieldTotalCharges: regexp.MustCompile(
		`(?i)(?:cargos\s+del\s+periodo|compras\s+y\s+cargos|total\s+(?:de\s+)?cargos|retiros|cargos)(?:[^\dA-Za-z]{0,40}?)(?P<value>` + genericAmount + `)`),
	FieldTotalCredits: regexp.MustCompile(
		`(?i)(?:abonos\s+del\s+periodo|pagos\s+y\s+abonos|total\s+(?:de\s+)?abonos|dep[oó]sitos|abonos)(?:[^\dA-Za-z]{0,40}?)(?P<value>` + genericAmount + `)`),
}

// genericMovement es un renglón con fecha ya separado: la descripción, el importe y, si trae dos
// importes al final, el saldo.
type genericMovement struct {
	movementText
	// column es la columna donde empieza la descripción, para reconocer las continuaciones.
	column int
}

// readGeneric lee un estado de cuenta sin reglas de banco (sección 10.5): renglones que empiezan
// con fecha y terminan con importe (dos importes al final son importe y saldo), continuaciones con
// sangría hasta la columna de la descripción, abonos por saldo, por signo o por palabras, y el
// resumen con frases comunes. Siempre avisa que hay que revisar todo.
func readGeneric(document extract.Document, profile *Profile, options Options) Result {
	state := newReader(document, profile, options)
	state.readSummary(genericSummary)
	column := 0
	for _, line := range state.lines {
		text := line.text
		if strings.TrimSpace(text) == "" {
			state.close()
			continue
		}
		if movement, ok := splitGeneric(text); ok && state.isDate(movement.date) {
			state.close()
			if genericIgnore.MatchString(movement.description) {
				continue
			}
			state.open(line, movement.movementText)
			column = movement.column
			continue
		}
		if match := genericPlastic.FindStringSubmatch(text); match != nil {
			state.close()
			state.setPlastic(group(genericPlastic, match, "last4"))
			continue
		}
		if state.current != nil && isGenericContinuation(text, column) {
			state.continueWith(line, strings.TrimSpace(text))
			continue
		}
		if genericLine.MatchString(text) {
			// Empieza con fecha pero no termina con importe: se muestra como no leído.
			state.unread(line)
		}
		state.close()
	}
	state.close()
	state.resolve(genericDirection(state.read, options.AccountKind), genericPayment, genericForeign, genericInstallment)
	state.result.warn(WarningGeneric, "Lectura genérica: revisa todos los movimientos.")
	state.result.finish(options.AccountKind)
	if document.Method == extract.MethodOCR {
		state.result.warn(WarningOCR, "El estado de cuenta se leyó con OCR (es una imagen): revisa con más cuidado.")
	}
	return *state.result
}

// isDate dice si un texto es una fecha que se puede leer: «10 MESES» empieza como fecha, pero no
// lo es.
func (state *reader) isDate(value string) bool {
	_, _, ok := parseDate(value, state.profile.dateFormats, state.profile.spanish, state.reference)
	return ok
}

// splitGeneric separa un renglón que empieza con fecha y termina con uno o dos importes. Un importe
// precedido de un código de moneda (USD 15.99) es parte de la descripción, no el importe.
func splitGeneric(text string) (genericMovement, bool) {
	match := genericLine.FindStringSubmatchIndex(text)
	if match == nil {
		return genericMovement{}, false
	}
	date := text[match[2]:match[3]]
	restStart := match[4]
	fields := strings.Fields(text[restStart:])
	type amount struct{ text, sign string }
	var amounts []amount
	credit := false
	index := len(fields) - 1
	if index > 0 && strings.EqualFold(fields[index], "CR") {
		credit = true
		index--
	}
	for index >= 0 && len(amounts) < 2 {
		token := amountToken.FindStringSubmatch(fields[index])
		if token == nil {
			break
		}
		sign := token[1]
		if strings.EqualFold(token[2], "CR") {
			sign = "CR"
		} else if token[2] != "" {
			sign = token[2]
		}
		before := index - 1
		for before >= 0 && (fields[before] == "$" || fields[before] == "-" || fields[before] == "+") {
			if fields[before] != "$" {
				sign = fields[before]
			}
			before--
		}
		if before >= 0 && currencyCode.MatchString(strings.ToUpper(fields[before])) {
			break
		}
		amounts = append(amounts, amount{text: fields[index], sign: sign})
		index = before
	}
	description := strings.Join(fields[:index+1], " ")
	if len(amounts) == 0 || !strings.ContainsFunc(description, unicode.IsLetter) {
		return genericMovement{}, false
	}
	movement := genericMovement{column: utf8.RuneCountInString(text[:restStart])}
	movement.date = date
	movement.description = description
	last := amounts[len(amounts)-1]
	movement.amount, movement.sign = last.text, last.sign
	if len(amounts) == 2 {
		movement.balance = amounts[0].text
	}
	if credit {
		movement.sign = "CR"
	}
	return movement, true
}

// isGenericContinuation dice si un renglón sigue la descripción del movimiento anterior: tiene
// sangría (al menos cuatro espacios) pero no pasa mucho de la columna de la descripción, tiene
// letras y no termina con importe. Así un pie de página muy a la derecha no se pega a la
// descripción.
func isGenericContinuation(text string, column int) bool {
	indent := utf8.RuneCountInString(text) - utf8.RuneCountInString(strings.TrimLeft(text, " "))
	if indent < 4 || indent > column+6 {
		return false
	}
	fields := strings.Fields(text)
	if len(fields) == 0 || !strings.ContainsFunc(text, unicode.IsLetter) {
		return false
	}
	return amountToken.FindStringSubmatch(fields[len(fields)-1]) == nil
}

// genericDirection arma la regla de dirección del lector genérico, que mira todos los signos del
// estado de cuenta: CR siempre es abono; en débito, + es abono y - es cargo; en una tarjeta, si
// hay renglones con -, el - marca los abonos (los cargos van sin signo); si solo hay +, el + los
// marca. Sin signo, deciden las palabras de abono.
func genericDirection(read []*pending, accountKind string) directionRule {
	minus := false
	for _, item := range read {
		minus = minus || item.sign == "-"
	}
	words := genericCardCredit
	if accountKind == AccountDebit {
		words = genericDebitCredit
	}
	return func(sign, description string) string {
		switch {
		case sign == "CR":
			return DirectionIn
		case accountKind == AccountDebit && sign == "+":
			return DirectionIn
		case accountKind == AccountDebit && sign == "-":
			return DirectionOut
		case sign == "-":
			return DirectionIn
		case sign == "+" && minus:
			return DirectionOut
		case sign == "+":
			return DirectionIn
		case words.MatchString(description):
			return DirectionIn
		}
		return DirectionOut
	}
}

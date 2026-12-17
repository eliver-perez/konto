package statements

import (
	"regexp"
	"strings"

	"github.com/eliver-perez/konto/internal/extract"
)

// textLine es un renglón del texto extraído, con su lugar y su confianza.
type textLine struct {
	TextRef
	text       string
	confidence float64
}

// flatten pone en una sola lista los renglones de todas las páginas.
func flatten(document extract.Document) []textLine {
	var lines []textLine
	for _, page := range document.Pages {
		for index, line := range page.Lines {
			lines = append(lines, textLine{
				TextRef:    TextRef{Page: page.Number, Line: index + 1},
				text:       line.Text,
				confidence: line.Confidence,
			})
		}
	}
	return lines
}

// pending es un movimiento que se está leyendo: todavía puede recibir renglones de continuación y
// su dirección puede quedar pendiente hasta conocer la descripción completa.
type pending struct {
	line  Line
	parts []string
	sign  string
}

// reader guarda el estado de una lectura, común al lector con perfil y al genérico.
type reader struct {
	profile *Profile
	options Options
	lines   []textLine
	result  *Result
	// reference es la fecha (AAAA-MM-DD) con la que se deduce el año de las fechas sin año.
	reference string
	// balance es el último saldo corrido leído, para deducir la dirección por el cambio del saldo.
	balance  *int64
	plastic  string
	read     []*pending
	current  *pending
	yearNote bool
}

// newReader prepara una lectura.
func newReader(document extract.Document, profile *Profile, options Options) *reader {
	return &reader{
		profile: profile,
		options: options,
		lines:   flatten(document),
		result:  &Result{Detected: true},
	}
}

// Read lee un estado de cuenta con un perfil: el resumen, los movimientos, los renglones de la
// sección de movimientos que no se reconocieron, la comparación con los totales y los avisos.
func Read(document extract.Document, profile *Profile, options Options) Result {
	if profile.generic {
		return readGeneric(document, profile, options)
	}
	state := newReader(document, profile, options)
	state.result.Detected = profile.detects(state.lines)
	if !state.result.Detected {
		state.result.warn(WarningProfileMismatch, "El texto no tiene las marcas de este perfil: puede que sea de otro banco o de otro formato.")
	}
	state.readSummary(profile.summary)
	inSection := profile.start == nil
	for _, line := range state.lines {
		text := line.text
		if !inSection {
			if profile.start != nil && profile.start.MatchString(text) {
				inSection = true
			}
			continue
		}
		switch {
		case profile.end != nil && profile.end.MatchString(text):
			state.close()
			inSection = false
			continue
		case profile.start != nil && profile.start.MatchString(text):
			// El encabezado de la sección repetido en otra página.
			state.close()
			continue
		case strings.TrimSpace(text) == "" || matchesAny(profile.ignore, text):
			state.close()
			continue
		}
		if match := profile.line.FindStringSubmatch(text); match != nil {
			state.close()
			state.openMatch(line, profile.line, match)
			continue
		}
		if profile.plastic != nil {
			if match := profile.plastic.FindStringSubmatch(text); match != nil {
				state.close()
				state.setPlastic(group(profile.plastic, match, "last4"))
				continue
			}
		}
		if state.current != nil && profile.continuation != nil {
			if match := profile.continuation.FindStringSubmatch(text); match != nil {
				state.continueWith(line, group(profile.continuation, match, "description"))
				continue
			}
		}
		state.close()
		state.unread(line)
	}
	state.close()
	state.resolve(profile.ruleDirection, profile.payment, profile.foreign, profile.installment)
	state.result.finish(options.AccountKind)
	if document.Method == extract.MethodOCR {
		state.result.warn(WarningOCR, "El estado de cuenta se leyó con OCR (es una imagen): revisa con más cuidado.")
	}
	return *state.result
}

// Detects dice si un estado de cuenta tiene los textos que identifican el formato del perfil. Con
// él se elige, entre los perfiles del banco de la cuenta, el que corresponde al PDF. El genérico
// y un perfil sin textos de identificación siempre dicen que sí.
func (profile *Profile) Detects(document extract.Document) bool {
	return profile.generic || profile.detects(flatten(document))
}

// detects dice si el texto tiene todos los textos que identifican el formato del perfil.
func (profile *Profile) detects(lines []textLine) bool {
	if len(profile.detect) == 0 {
		return true
	}
	var all strings.Builder
	for _, line := range lines {
		all.WriteString(normalizeText(line.text))
		all.WriteByte('\n')
	}
	text := all.String()
	for _, mark := range profile.detect {
		if !strings.Contains(text, mark) {
			return false
		}
	}
	return true
}

// matchesAny dice si un texto cumple alguna de las expresiones.
func matchesAny(patterns []*regexp.Regexp, text string) bool {
	for _, pattern := range patterns {
		if pattern.MatchString(text) {
			return true
		}
	}
	return false
}

// group devuelve el texto de un grupo con nombre, o vacío si la expresión no lo tiene.
func group(pattern *regexp.Regexp, match []string, name string) string {
	index := pattern.SubexpIndex(name)
	if index < 0 || index >= len(match) {
		return ""
	}
	return match[index]
}

// readSummary busca cada dato del resumen: el primer renglón donde la expresión encuentra un valor
// que se puede leer. La fecha de corte va primero porque sirve de referencia para el año.
func (state *reader) readSummary(patterns map[string]*regexp.Regexp) {
	summary := &state.result.Summary
	for _, field := range summaryFields {
		pattern := patterns[field]
		if pattern == nil {
			continue
		}
		var failed *textLine
		for index, line := range state.lines {
			match := pattern.FindStringSubmatch(line.text)
			if match == nil {
				continue
			}
			if state.summaryValue(field, group(pattern, match, "value")) {
				if summary.Found == nil {
					summary.Found = map[string]TextRef{}
				}
				summary.Found[field] = line.TextRef
				failed = nil
				break
			}
			if failed == nil {
				failed = &state.lines[index]
			}
		}
		if failed != nil {
			state.result.warnAt(failed.TextRef, WarningUnreadable, "no se pudo leer el dato del resumen %s en «%s».", field, strings.TrimSpace(failed.text))
		}
	}
	state.reference = summary.StatementDate
	if state.reference == "" {
		state.reference = state.options.Today
	}
	// El saldo anterior es el punto de partida del saldo corrido.
	if summary.OpeningBalanceCents != nil {
		opening := *summary.OpeningBalanceCents
		state.balance = &opening
	}
}

// summaryValue lee y guarda un dato del resumen; dice si se pudo leer.
func (state *reader) summaryValue(field, value string) bool {
	summary := &state.result.Summary
	if isDateField(field) {
		reference := summary.StatementDate
		if reference == "" {
			reference = state.options.Today
		}
		date, _, ok := parseDate(value, state.profile.dateFormats, state.profile.spanish, reference)
		if ok {
			summary.setDate(field, date)
		}
		return ok
	}
	cents, ok := parseAmount(value)
	if ok {
		summary.setAmount(field, cents)
	}
	return ok
}

// date lee la fecha de un movimiento; si el año se dedujo sin fecha de corte, avisa una vez.
func (state *reader) date(value string) (string, bool) {
	date, inferred, ok := parseDate(value, state.profile.dateFormats, state.profile.spanish, state.reference)
	if ok && inferred && state.result.Summary.StatementDate == "" && !state.yearNote {
		state.yearNote = true
		state.result.warn(WarningYear, "No se encontró la fecha de corte: el año de las fechas que no lo traen se tomó de la fecha de hoy.")
	}
	return date, ok
}

// movementText son las partes de un renglón de movimiento ya separadas por un lector.
type movementText struct {
	date, description, amount string
	// direction es out o in si el renglón trae columnas separadas de cargos y abonos.
	direction string
	sign      string
	balance   string
	last4     string
}

// openMatch abre un movimiento con los grupos de la expresión del renglón.
func (state *reader) openMatch(line textLine, pattern *regexp.Regexp, match []string) {
	parts := movementText{
		date:        group(pattern, match, "date"),
		description: group(pattern, match, "description"),
		amount:      group(pattern, match, "amount"),
		sign:        strings.TrimSpace(group(pattern, match, "sign")),
		balance:     group(pattern, match, "balance"),
		last4:       group(pattern, match, "last4"),
	}
	if in := strings.TrimSpace(group(pattern, match, "amount_in")); in != "" {
		parts.amount, parts.direction = in, DirectionIn
	} else if out := strings.TrimSpace(group(pattern, match, "amount_out")); out != "" {
		parts.amount, parts.direction = out, DirectionOut
	}
	state.open(line, parts)
}

// open abre un movimiento: lee su fecha, su importe y su saldo; la dirección sale de las columnas
// de cargo y abono o del cambio del saldo, y si no, queda pendiente hasta tener la descripción
// completa. Un renglón cuya fecha o importe no se pueden leer queda como no leído, con aviso.
func (state *reader) open(line textLine, parts movementText) {
	date, ok := state.date(parts.date)
	if !ok {
		state.result.warnAt(line.TextRef, WarningUnreadable, "fecha no reconocida «%s».", strings.TrimSpace(parts.date))
		state.unread(line)
		return
	}
	amount, ok := parseAmount(parts.amount)
	if !ok || amount == 0 {
		state.result.warnAt(line.TextRef, WarningUnreadable, "importe no reconocido «%s».", strings.TrimSpace(parts.amount))
		state.unread(line)
		return
	}
	sign := parts.sign
	if sign == "" {
		trimmed := strings.TrimSpace(parts.amount)
		switch {
		case strings.HasPrefix(trimmed, "-") || strings.HasSuffix(trimmed, "-"):
			sign = "-"
		case strings.HasPrefix(trimmed, "+") || strings.HasSuffix(trimmed, "+"):
			sign = "+"
		}
	}
	direction := parts.direction
	if parts.balance != "" {
		balance, ok := parseAmount(parts.balance)
		if ok {
			if strings.HasPrefix(strings.TrimSpace(parts.balance), "-") {
				balance = -balance
			}
			if direction == "" && state.balance != nil {
				direction = balanceDirection(*state.balance, balance, amount, state.options.AccountKind)
				if direction == "" {
					state.result.warnAt(line.TextRef, WarningBalance, "el saldo no cambia en el importe del movimiento: revisa si es cargo o abono.")
				}
			}
			state.balance = &balance
		}
	}
	last4 := parts.last4
	if !isLast4(last4) {
		last4 = state.plastic
	}
	state.current = &pending{
		line: Line{
			Page:         line.Page,
			TextLine:     line.Line,
			Date:         date,
			AmountCents:  amount,
			Direction:    direction,
			PlasticLast4: last4,
			Confidence:   line.confidence,
		},
		parts: []string{parts.description},
		sign:  sign,
	}
	state.read = append(state.read, state.current)
}

// balanceDirection deduce la dirección por el cambio del saldo corrido: en una cuenta de débito un
// cargo baja el saldo; en una tarjeta, sube la deuda. Vacío si el cambio no es el importe.
func balanceDirection(previous, current, amount int64, accountKind string) string {
	change := current - previous
	if accountKind == AccountCreditCard {
		change = -change
	}
	switch change {
	case amount:
		return DirectionIn
	case -amount:
		return DirectionOut
	}
	return ""
}

// isLast4 dice si un texto son los cuatro últimos dígitos de un plástico.
func isLast4(text string) bool {
	if len(text) != 4 {
		return false
	}
	for _, digit := range text {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

// setPlastic cambia el plástico de los movimientos siguientes.
func (state *reader) setPlastic(last4 string) {
	if isLast4(last4) {
		state.plastic = last4
	}
}

// continueWith agrega un renglón de continuación a la descripción del movimiento abierto; la
// confianza del movimiento es la menor de sus renglones.
func (state *reader) continueWith(line textLine, description string) {
	state.current.parts = append(state.current.parts, description)
	state.current.line.Confidence = min(state.current.line.Confidence, line.confidence)
}

// close cierra el movimiento abierto: ya no recibe continuaciones.
func (state *reader) close() {
	state.current = nil
}

// unread anota un renglón de la sección de movimientos que no se reconoció.
func (state *reader) unread(line textLine) {
	if strings.TrimSpace(line.text) == "" {
		return
	}
	state.result.Unread = append(state.result.Unread, UnreadLine{TextRef: line.TextRef, Text: line.text})
}

// directionRule decide la dirección de un movimiento que no la trae por columnas ni por saldo, con
// su signo y su descripción completa.
type directionRule func(sign, description string) string

// ruleDirection aplica credit_when del perfil: es abono si el signo es el de los abonos o si la
// descripción lo dice; si no, es cargo.
func (profile *Profile) ruleDirection(sign, description string) string {
	if profile.creditSign != "" && strings.EqualFold(sign, profile.creditSign) {
		return DirectionIn
	}
	if profile.creditDescription != nil && profile.creditDescription.MatchString(description) {
		return DirectionIn
	}
	return DirectionOut
}

// resolve termina los movimientos leídos: une la descripción, saca la moneda extranjera y la
// mensualidad, decide la dirección que faltaba y si un abono de tarjeta es pago.
func (state *reader) resolve(direction directionRule, payment, foreign, installment *regexp.Regexp) {
	for _, item := range state.read {
		line := item.line
		description := cleanDescription(strings.Join(item.parts, " "))
		if foreign != nil {
			if match := foreign.FindStringSubmatchIndex(description); match != nil {
				values := foreign.FindStringSubmatch(description)
				currency := strings.ToUpper(strings.TrimSpace(group(foreign, values, "original_currency")))
				amount, ok := parseAmount(group(foreign, values, "original_amount"))
				if ok && amount > 0 && len(currency) == 3 {
					line.OriginalCurrency, line.OriginalAmountCents = currency, amount
					if rest := cleanDescription(description[:match[0]] + " " + description[match[1]:]); rest != "" {
						description = rest
					}
				}
			}
		}
		line.Description = description
		if line.Direction == "" {
			line.Direction = direction(item.sign, description)
		}
		line.Kind = KindMovement
		switch {
		case line.Direction == DirectionIn && state.options.AccountKind == AccountCreditCard &&
			payment != nil && payment.MatchString(description):
			line.Kind = KindPayment
		case line.Direction == DirectionOut && installment != nil:
			if values := installment.FindStringSubmatch(description); values != nil {
				number, months := smallNumber(group(installment, values, "number")), smallNumber(group(installment, values, "months"))
				if number >= 1 && months <= 60 && number <= months {
					line.Kind = KindInstallment
					line.InstallmentNumber, line.InstallmentMonths = number, months
				}
			}
		}
		state.result.Lines = append(state.result.Lines, line)
	}
}

// smallNumber lee un número de una o dos cifras; cero si no lo es.
func smallNumber(text string) int {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 2 {
		return 0
	}
	value := 0
	for _, digit := range text {
		if digit < '0' || digit > '9' {
			return 0
		}
		value = value*10 + int(digit-'0')
	}
	return value
}

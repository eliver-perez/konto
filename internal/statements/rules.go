// Package statements lee el resumen y los movimientos de un estado de cuenta a partir de su texto
// extraído (internal/extract): con las reglas de un perfil de lectura (secciones 10.3 y 10.4 de la
// especificación) o con el lector genérico (sección 10.5). No toca la base de datos: recibe el
// texto y devuelve lo leído, con los avisos para la vista previa y el probador de perfiles.
package statements

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

// Límites de las reglas de un perfil: las escribe el superadministrador, pero se validan igual que
// cualquier dato que llega por la API.
const (
	// MaxRulesBytes es el tamaño máximo del JSON de reglas.
	MaxRulesBytes = 64 << 10
	maxPatternLen = 1000
	maxDetect     = 20
	maxIgnore     = 50
	maxFormats    = 10
)

// Rules son las reglas de un perfil de lectura, tal como se guardan en JSON (sección 10.4).
type Rules struct {
	// Detect son textos que identifican el formato: todos deben aparecer en el estado de cuenta.
	Detect []string `json:"detect,omitempty"`
	// DateFormats son formatos de fecha de Go (02/01/2006, 02-Jan-06, 02 Jan...). Vacío usa los
	// formatos comunes.
	DateFormats []string `json:"date_formats,omitempty"`
	// MonthNames es el idioma de los meses con nombre: es (por omisión) o en.
	MonthNames string `json:"month_names,omitempty"`
	// DecimalSeparator es "." (por omisión) o ",". Documenta el formato: los importes se leen
	// igual con los dos (ver parseAmount).
	DecimalSeparator string `json:"decimal_separator,omitempty"`
	// Summary tiene una expresión por dato del resumen; cada una con el grupo value.
	Summary   map[string]string `json:"summary,omitempty"`
	Movements *MovementRules    `json:"movements,omitempty"`
}

// MovementRules son las reglas de la sección de movimientos.
type MovementRules struct {
	// Start y End marcan la sección de movimientos; sin Start, todo el texto es la sección. La
	// sección puede abrirse otra vez (en otra página) después de End.
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
	// Line reconoce un renglón de movimiento. Grupos: date, description y amount (o amount_in y
	// amount_out, si cargos y abonos van en columnas distintas); opcionales sign, balance y last4.
	Line string `json:"line"`
	// Continuation reconoce un renglón que sigue la descripción del movimiento anterior (grupo
	// description).
	Continuation string      `json:"continuation,omitempty"`
	CreditWhen   *CreditWhen `json:"credit_when,omitempty"`
	// Payment reconoce, entre los abonos de una tarjeta, los que son pago a la tarjeta.
	Payment string `json:"payment,omitempty"`
	// Ignore son renglones de la sección que no son movimientos (saldo anterior, encabezados).
	Ignore []string `json:"ignore,omitempty"`
	// ForeignCurrency reconoce en la descripción el importe original en otra moneda (grupos
	// original_amount y original_currency); lo reconocido se quita de la descripción.
	ForeignCurrency string `json:"foreign_currency,omitempty"`
	// Installment reconoce en la descripción la mensualidad de un plan (grupos number y months).
	Installment string `json:"installment,omitempty"`
	// PlasticSection reconoce el encabezado de la sección de un plástico (grupo last4): los
	// movimientos siguientes son de ese plástico hasta la siguiente sección.
	PlasticSection string `json:"plastic_section,omitempty"`
}

// CreditWhen dice cuándo un renglón es abono: si su grupo sign es igual a Sign, o si su
// descripción cumple DescriptionRegex. Si el renglón trae saldo o columnas de cargo y abono, esas
// mandan.
type CreditWhen struct {
	Sign             string `json:"sign,omitempty"`
	DescriptionRegex string `json:"description_regex,omitempty"`
}

// Claves del resumen que entiende Konto (Rules.Summary y Summary.Found).
const (
	FieldPeriodStart       = "period_start"
	FieldStatementDate     = "statement_date"
	FieldDueDate           = "due_date"
	FieldOpeningBalance    = "opening_balance"
	FieldStatementBalance  = "statement_balance"
	FieldMinimumPayment    = "minimum_payment"
	FieldNoInterestPayment = "no_interest_payment"
	FieldTotalCharges      = "total_charges"
	FieldTotalCredits      = "total_credits"
)

// summaryFields son las claves del resumen en el orden en que se buscan: la fecha de corte
// primero, porque de ella se deduce el año de las fechas que no lo traen.
var summaryFields = []string{
	FieldStatementDate, FieldPeriodStart, FieldDueDate, FieldOpeningBalance, FieldStatementBalance,
	FieldMinimumPayment, FieldNoInterestPayment, FieldTotalCharges, FieldTotalCredits,
}

// isDateField dice si un dato del resumen es una fecha (los demás son importes).
func isDateField(field string) bool {
	return field == FieldStatementDate || field == FieldPeriodStart || field == FieldDueDate
}

// defaultDateFormats son los formatos de fecha que se prueban si el perfil no dice otros: los más
// comunes en los estados de cuenta de México.
var defaultDateFormats = []string{
	"02/01/2006", "02/01/06", "2/1/2006", "02-01-2006", "02-01-06", "2006-01-02",
	"02-Jan-2006", "02-Jan-06", "02/Jan/2006", "02/Jan/06", "02 Jan 2006", "02 Jan 06", "02 Jan", "02-Jan", "02/Jan",
}

// Problem es un error de unas reglas, con el campo donde está, para mostrarlo en el editor del
// probador.
type Problem struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// RulesError junta los problemas de unas reglas que no se pueden usar.
type RulesError struct {
	Problems []Problem
}

// Error junta los problemas en un texto.
func (err *RulesError) Error() string {
	parts := make([]string, 0, len(err.Problems))
	for _, problem := range err.Problems {
		if problem.Field == "" {
			parts = append(parts, problem.Message)
			continue
		}
		parts = append(parts, problem.Field+": "+problem.Message)
	}
	return "reglas inválidas: " + strings.Join(parts, "; ")
}

// Profile son las reglas de un perfil ya validadas y compiladas, listas para leer.
type Profile struct {
	rules   Rules
	generic bool

	detect      []string
	dateFormats []string
	// spanish: los meses con nombre vienen en español (ENE, ABR, AGO, DIC...).
	spanish bool
	summary map[string]*regexp.Regexp

	start, end, line, continuation *regexp.Regexp
	creditSign                     string
	creditDescription, payment     *regexp.Regexp
	ignore                         []*regexp.Regexp
	foreign, installment, plastic  *regexp.Regexp
}

// Rules devuelve las reglas del perfil.
func (profile *Profile) Rules() Rules {
	return profile.rules
}

// Generic dice si es el perfil genérico.
func (profile *Profile) Generic() bool {
	return profile.generic
}

// Compile valida y compila las reglas de un perfil. generic indica el perfil genérico, que solo
// admite el idioma de los meses, el separador decimal y los formatos de fecha: lo demás lo pone el
// lector genérico. Si algo está mal devuelve un *RulesError con todos los problemas.
func Compile(raw []byte, generic bool) (*Profile, error) {
	if len(raw) > MaxRulesBytes {
		return nil, &RulesError{Problems: []Problem{{Message: fmt.Sprintf("las reglas pasan de %d KB", MaxRulesBytes>>10)}}}
	}
	var rules Rules
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&rules); err != nil {
		return nil, &RulesError{Problems: []Problem{{Message: "el JSON no es válido: " + jsonMessage(err)}}}
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, &RulesError{Problems: []Problem{{Message: "el JSON no es válido: sobra texto después de las reglas"}}}
	}
	checker := &compiler{profile: &Profile{rules: rules, generic: generic}}
	checker.compile()
	if len(checker.problems) > 0 {
		return nil, &RulesError{Problems: checker.problems}
	}
	return checker.profile, nil
}

// jsonMessage traduce los errores más comunes del decodificador de JSON.
func jsonMessage(err error) string {
	var syntax *json.SyntaxError
	var typeError *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntax):
		return fmt.Sprintf("error de sintaxis cerca del carácter %d", syntax.Offset)
	case errors.As(err, &typeError):
		return fmt.Sprintf("el campo %s tiene un tipo de dato equivocado", typeError.Field)
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		return "campo desconocido " + strings.TrimPrefix(err.Error(), "json: unknown field ")
	default:
		return err.Error()
	}
}

// compiler junta los problemas mientras compila las reglas.
type compiler struct {
	profile  *Profile
	problems []Problem
}

// fail anota un problema.
func (checker *compiler) fail(field, format string, args ...any) {
	checker.problems = append(checker.problems, Problem{Field: field, Message: fmt.Sprintf(format, args...)})
}

// pattern compila una expresión opcional y revisa que tenga los grupos que se piden.
func (checker *compiler) pattern(field, source string, groups ...string) *regexp.Regexp {
	if source == "" {
		return nil
	}
	if len(source) > maxPatternLen {
		checker.fail(field, "la expresión pasa de %d caracteres", maxPatternLen)
		return nil
	}
	compiled, err := regexp.Compile(source)
	if err != nil {
		checker.fail(field, "la expresión no compila: %v", err)
		return nil
	}
	for _, group := range groups {
		if compiled.SubexpIndex(group) < 0 {
			checker.fail(field, "falta el grupo (?P<%s>...)", group)
		}
	}
	return compiled
}

// compile revisa cada parte de las reglas.
func (checker *compiler) compile() {
	profile, rules := checker.profile, checker.profile.rules
	switch rules.MonthNames {
	case "", "es":
		profile.spanish = true
	case "en":
	default:
		checker.fail("month_names", "debe ser es o en")
	}
	// El separador decimal solo se valida: parseAmount reconoce los dos por su posición.
	switch rules.DecimalSeparator {
	case "", ".", ",":
	default:
		checker.fail("decimal_separator", "debe ser . o ,")
	}
	checker.dateFormats(rules.DateFormats)
	if profile.generic {
		if len(rules.Detect) > 0 || len(rules.Summary) > 0 || rules.Movements != nil {
			checker.fail("", "el perfil genérico solo admite month_names, decimal_separator y date_formats")
		}
		return
	}
	if len(rules.Detect) > maxDetect {
		checker.fail("detect", "admite hasta %d textos", maxDetect)
	}
	for index, text := range rules.Detect {
		normalized := normalizeText(text)
		if normalized == "" || len(text) > 200 {
			checker.fail(fmt.Sprintf("detect[%d]", index), "debe tener de 1 a 200 caracteres")
			continue
		}
		profile.detect = append(profile.detect, normalized)
	}
	profile.summary = map[string]*regexp.Regexp{}
	for field, source := range rules.Summary {
		if !isSummaryField(field) {
			checker.fail("summary."+field, "dato del resumen desconocido")
			continue
		}
		if compiled := checker.pattern("summary."+field, source, "value"); compiled != nil {
			profile.summary[field] = compiled
		}
	}
	movements := rules.Movements
	if movements == nil || movements.Line == "" {
		checker.fail("movements.line", "falta la expresión del renglón de movimiento")
		return
	}
	profile.line = checker.pattern("movements.line", movements.Line, "date", "description")
	if profile.line != nil && profile.line.SubexpIndex("amount") < 0 &&
		profile.line.SubexpIndex("amount_in") < 0 && profile.line.SubexpIndex("amount_out") < 0 {
		checker.fail("movements.line", "falta el grupo (?P<amount>...), o (?P<amount_in>...) y (?P<amount_out>...)")
	}
	profile.start = checker.pattern("movements.start", movements.Start)
	profile.end = checker.pattern("movements.end", movements.End)
	profile.continuation = checker.pattern("movements.continuation", movements.Continuation, "description")
	if movements.CreditWhen != nil {
		if len(movements.CreditWhen.Sign) > 3 {
			checker.fail("movements.credit_when.sign", "debe tener de 1 a 3 caracteres")
		}
		profile.creditSign = strings.TrimSpace(movements.CreditWhen.Sign)
		profile.creditDescription = checker.pattern("movements.credit_when.description_regex", movements.CreditWhen.DescriptionRegex)
	}
	profile.payment = checker.pattern("movements.payment", movements.Payment)
	if len(movements.Ignore) > maxIgnore {
		checker.fail("movements.ignore", "admite hasta %d expresiones", maxIgnore)
	}
	for index, source := range movements.Ignore {
		if compiled := checker.pattern(fmt.Sprintf("movements.ignore[%d]", index), source); compiled != nil {
			profile.ignore = append(profile.ignore, compiled)
		}
	}
	profile.foreign = checker.pattern("movements.foreign_currency", movements.ForeignCurrency, "original_amount", "original_currency")
	profile.installment = checker.pattern("movements.installment", movements.Installment, "number", "months")
	profile.plastic = checker.pattern("movements.plastic_section", movements.PlasticSection, "last4")
}

// dateFormats revisa los formatos de fecha: cada uno debe tener día y mes y leer de vuelta una
// fecha escrita con él.
func (checker *compiler) dateFormats(formats []string) {
	if len(formats) == 0 {
		checker.profile.dateFormats = defaultDateFormats
		return
	}
	if len(formats) > maxFormats {
		checker.fail("date_formats", "admite hasta %d formatos", maxFormats)
	}
	sample := time.Date(2026, time.November, 25, 0, 0, 0, 0, time.UTC)
	for index, layout := range formats {
		parsed, err := time.Parse(layout, sample.Format(layout))
		if err != nil || layout == "" || len(layout) > 40 || parsed.Day() != 25 || parsed.Month() != time.November {
			checker.fail(fmt.Sprintf("date_formats[%d]", index), "formato de fecha inválido: usa el estilo de Go, como 02/01/2006 o 02-Jan-06")
			continue
		}
		checker.profile.dateFormats = append(checker.profile.dateFormats, layout)
	}
}

// isSummaryField dice si una clave del resumen es de las que entiende Konto.
func isSummaryField(field string) bool {
	for _, known := range summaryFields {
		if field == known {
			return true
		}
	}
	return false
}

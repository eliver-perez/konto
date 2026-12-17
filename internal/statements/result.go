package statements

import (
	"fmt"

	"github.com/eliver-perez/konto/internal/notify"
)

// LowConfidence es la confianza del OCR por debajo de la cual un renglón se resalta en la vista
// previa para revisarlo (sección 10.7).
const LowConfidence = 0.8

// Direcciones y tipos de renglón (statement_import_lines.direction y kind).
const (
	DirectionOut = "out"
	DirectionIn  = "in"

	KindMovement    = "movement"
	KindPayment     = "payment"
	KindInstallment = "installment"
)

// Tipos de cuenta a los que se importa (Options.AccountKind).
const (
	AccountCreditCard = "credit_card"
	AccountDebit      = "debit"
)

// Códigos de los avisos de una lectura.
const (
	WarningGeneric         = "generic"
	WarningOCR             = "ocr"
	WarningLowConfidence   = "low_confidence"
	WarningProfileMismatch = "profile_mismatch"
	WarningNoMovements     = "no_movements"
	WarningTotals          = "totals_mismatch"
	WarningBalance         = "balance_mismatch"
	WarningUnreadable      = "unreadable_value"
	WarningYear            = "year_without_statement_date"
	WarningUnread          = "unread_lines"
)

// Options son los datos de la cuenta y del momento que la lectura necesita.
type Options struct {
	// AccountKind es credit_card o debit: dice cómo se mueve el saldo con un cargo y si un abono
	// puede ser pago a la tarjeta.
	AccountKind string
	// Today (AAAA-MM-DD) sirve para deducir el año de las fechas que no lo traen cuando el estado de
	// cuenta no tiene fecha de corte.
	Today string
}

// TextRef es un renglón del texto extraído: su página y su número dentro de ella, desde 1.
type TextRef struct {
	Page int `json:"page"`
	Line int `json:"line"`
}

// Summary son los datos del resumen que se encontraron. Las fechas van como AAAA-MM-DD y los
// importes en centavos; lo que no se encontró queda vacío.
type Summary struct {
	PeriodStart            string `json:"period_start,omitempty"`
	StatementDate          string `json:"statement_date,omitempty"`
	DueDate                string `json:"due_date,omitempty"`
	OpeningBalanceCents    *int64 `json:"opening_balance_cents,omitempty"`
	StatementBalanceCents  *int64 `json:"statement_balance_cents,omitempty"`
	MinimumPaymentCents    *int64 `json:"minimum_payment_cents,omitempty"`
	NoInterestPaymentCents *int64 `json:"no_interest_payment_cents,omitempty"`
	TotalChargesCents      *int64 `json:"total_charges_cents,omitempty"`
	TotalCreditsCents      *int64 `json:"total_credits_cents,omitempty"`
	// Found dice en qué renglón se encontró cada dato, con las claves de Rules.Summary.
	Found map[string]TextRef `json:"found,omitempty"`
}

// setDate guarda una fecha del resumen.
func (summary *Summary) setDate(field, value string) {
	switch field {
	case FieldPeriodStart:
		summary.PeriodStart = value
	case FieldStatementDate:
		summary.StatementDate = value
	case FieldDueDate:
		summary.DueDate = value
	}
}

// setAmount guarda un importe del resumen.
func (summary *Summary) setAmount(field string, cents int64) {
	value := &cents
	switch field {
	case FieldOpeningBalance:
		summary.OpeningBalanceCents = value
	case FieldStatementBalance:
		summary.StatementBalanceCents = value
	case FieldMinimumPayment:
		summary.MinimumPaymentCents = value
	case FieldNoInterestPayment:
		summary.NoInterestPaymentCents = value
	case FieldTotalCharges:
		summary.TotalChargesCents = value
	case FieldTotalCredits:
		summary.TotalCreditsCents = value
	}
}

// Line es un movimiento leído.
type Line struct {
	// Page y TextLine dicen de qué renglón del texto salió (desde 1).
	Page                int     `json:"page"`
	TextLine            int     `json:"text_line"`
	Date                string  `json:"date"`
	Description         string  `json:"description"`
	AmountCents         int64   `json:"amount_cents"`
	Direction           string  `json:"direction"`
	Kind                string  `json:"kind"`
	OriginalCurrency    string  `json:"original_currency,omitempty"`
	OriginalAmountCents int64   `json:"original_amount_cents,omitempty"`
	PlasticLast4        string  `json:"plastic_last4,omitempty"`
	InstallmentNumber   int     `json:"installment_number,omitempty"`
	InstallmentMonths   int     `json:"installment_months,omitempty"`
	Confidence          float64 `json:"confidence"`
}

// UnreadLine es un renglón de la sección de movimientos que no se reconoció: el probador los
// muestra para ajustar las reglas.
type UnreadLine struct {
	TextRef
	Text string `json:"text"`
}

// Totals compara la suma de los movimientos leídos con los totales del estado de cuenta.
type Totals struct {
	ChargesCents int64 `json:"charges_cents"`
	CreditsCents int64 `json:"credits_cents"`
	// Checked: el estado de cuenta trae totales o saldos con qué comparar. Balanced: cuadran.
	Checked  bool `json:"checked"`
	Balanced bool `json:"balanced"`
}

// Warning es un aviso de la lectura para la vista previa. Page y Line apuntan al renglón, si el
// aviso es de uno.
type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Page    int    `json:"page,omitempty"`
	Line    int    `json:"line,omitempty"`
}

// Result es lo que se leyó de un estado de cuenta.
type Result struct {
	Summary  Summary      `json:"summary"`
	Lines    []Line       `json:"lines"`
	Unread   []UnreadLine `json:"unread"`
	Totals   Totals       `json:"totals"`
	Warnings []Warning    `json:"warnings"`
	// Detected: el texto tiene los textos que identifican el formato del perfil.
	Detected bool `json:"detected"`
}

// warn agrega un aviso general.
func (result *Result) warn(code, format string, args ...any) {
	result.Warnings = append(result.Warnings, Warning{Code: code, Message: fmt.Sprintf(format, args...)})
}

// warnAt agrega un aviso de un renglón.
func (result *Result) warnAt(ref TextRef, code, format string, args ...any) {
	result.Warnings = append(result.Warnings, Warning{
		Code:    code,
		Message: fmt.Sprintf("Página %d, renglón %d: ", ref.Page, ref.Line) + fmt.Sprintf(format, args...),
		Page:    ref.Page,
		Line:    ref.Line,
	})
}

// finish suma los movimientos, los compara con los totales y saldos del resumen y agrega los
// avisos generales: sin movimientos, renglones sin leer y renglones de baja confianza.
func (result *Result) finish(accountKind string) {
	if result.Lines == nil {
		result.Lines = []Line{}
	}
	if result.Unread == nil {
		result.Unread = []UnreadLine{}
	}
	lowConfidence := 0
	for _, line := range result.Lines {
		if line.Direction == DirectionOut {
			result.Totals.ChargesCents += line.AmountCents
		} else {
			result.Totals.CreditsCents += line.AmountCents
		}
		if line.Confidence < LowConfidence {
			lowConfidence++
		}
	}
	summary, totals := result.Summary, &result.Totals
	var mismatches []string
	if summary.TotalChargesCents != nil {
		totals.Checked = true
		if *summary.TotalChargesCents != totals.ChargesCents {
			mismatches = append(mismatches, fmt.Sprintf("los cargos leídos suman %s y el estado de cuenta dice %s",
				notify.FormatMoney(totals.ChargesCents, ""), notify.FormatMoney(*summary.TotalChargesCents, "")))
		}
	}
	if summary.TotalCreditsCents != nil {
		totals.Checked = true
		if *summary.TotalCreditsCents != totals.CreditsCents {
			mismatches = append(mismatches, fmt.Sprintf("los abonos leídos suman %s y el estado de cuenta dice %s",
				notify.FormatMoney(totals.CreditsCents, ""), notify.FormatMoney(*summary.TotalCreditsCents, "")))
		}
	}
	if summary.OpeningBalanceCents != nil && summary.StatementBalanceCents != nil {
		totals.Checked = true
		expected := *summary.OpeningBalanceCents + totals.ChargesCents - totals.CreditsCents
		if accountKind == AccountDebit {
			expected = *summary.OpeningBalanceCents - totals.ChargesCents + totals.CreditsCents
		}
		if expected != *summary.StatementBalanceCents {
			mismatches = append(mismatches, fmt.Sprintf("con los movimientos leídos el saldo final sería %s y el estado de cuenta dice %s",
				notify.FormatMoney(expected, ""), notify.FormatMoney(*summary.StatementBalanceCents, "")))
		}
	}
	totals.Balanced = totals.Checked && len(mismatches) == 0
	for _, mismatch := range mismatches {
		result.warn(WarningTotals, "Los totales no cuadran: %s. Revisa los movimientos.", mismatch)
	}
	if len(result.Lines) == 0 {
		result.warn(WarningNoMovements, "No se reconoció ningún movimiento.")
	}
	if len(result.Unread) > 0 {
		result.warn(WarningUnread, "%d renglones de la sección de movimientos no se reconocieron.", len(result.Unread))
	}
	if lowConfidence > 0 {
		result.warn(WarningLowConfidence, "%d movimientos se leyeron con poca confianza: están resaltados para revisarlos.", lowConfidence)
	}
	// Una lectura limpia no tiene avisos: va la lista vacía, que la importación guarda como
	// arreglo (la base no admite null).
	if result.Warnings == nil {
		result.Warnings = []Warning{}
	}
}

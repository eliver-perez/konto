package statements_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/eliver-perez/konto/internal/extract"
	"github.com/eliver-perez/konto/internal/statements"
	"github.com/eliver-perez/konto/internal/synth"
)

// newExtractor prepara el extractor, o salta la prueba si faltan Poppler o Tesseract (a menos que
// KONTO_REQUIRE_OCR=1 los exija).
func newExtractor(t *testing.T) *extract.Extractor {
	t.Helper()
	extractor, err := extract.New(extract.Options{TempDir: t.TempDir()})
	if err != nil {
		if os.Getenv("KONTO_REQUIRE_OCR") == "1" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	return extractor
}

// loadProfile compila el perfil de prueba de un estado de cuenta sintético.
func loadProfile(t *testing.T, name string) *statements.Profile {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "profiles", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	profile, err := statements.Compile(raw, false)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return profile
}

// extractStatement saca el texto de la versión de texto o de la escaneada.
func extractStatement(t *testing.T, extractor *extract.Extractor, statement synth.Statement, scanned bool) extract.Document {
	t.Helper()
	pdf := statement.TextPDF()
	if scanned {
		var err error
		if pdf, err = statement.ScannedPDF(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	document, err := extractor.Extract(context.Background(), pdf)
	if err != nil {
		t.Fatal(err)
	}
	return document
}

// options son las opciones de lectura de un estado de cuenta sintético.
func options(statement synth.Statement) statements.Options {
	return statements.Options{AccountKind: statement.Kind, Today: "2026-12-16"}
}

// TestProfilesReadSyntheticStatements comprueba el criterio de aceptación: los tres formatos
// sintéticos, en su versión de texto y en la escaneada (OCR), se leen completos con su perfil, con
// el resumen esperado y los totales cuadrados.
func TestProfilesReadSyntheticStatements(t *testing.T) {
	extractor := newExtractor(t)
	for _, statement := range synth.Statements() {
		for _, scanned := range []bool{false, true} {
			name := statement.Name + "-texto"
			if scanned {
				name = statement.Name + "-escaneado"
			}
			t.Run(name, func(t *testing.T) {
				document := extractStatement(t, extractor, statement, scanned)
				result := statements.Read(document, loadProfile(t, statement.Name), options(statement))
				if !result.Detected {
					t.Error("el perfil debía reconocer su formato")
				}
				checkSummary(t, result.Summary, statement.Summary)
				checkMovements(t, result.Lines, statement.Movements)
				if !result.Totals.Checked || !result.Totals.Balanced {
					t.Errorf("los totales debían cuadrar: %+v %+v", result.Totals, result.Warnings)
				}
				if scanned != hasWarning(result, statements.WarningOCR) {
					t.Errorf("el aviso de OCR debía salir solo en la versión escaneada: %+v", result.Warnings)
				}
				for _, line := range result.Lines {
					if !scanned && line.Confidence != 1 {
						t.Errorf("en texto la confianza es 1: %+v", line)
					}
				}
				if len(result.Unread) > 0 {
					t.Logf("renglones sin leer: %+v", result.Unread)
				}
			})
		}
	}
}

// TestGenericReadsSyntheticStatements comprueba que el perfil genérico lee los movimientos de los
// tres PDF sintéticos de texto, siempre con su aviso de revisión.
func TestGenericReadsSyntheticStatements(t *testing.T) {
	extractor := newExtractor(t)
	generic, err := statements.Compile([]byte(`{"month_names":"es","decimal_separator":"."}`), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range synth.Statements() {
		t.Run(statement.Name, func(t *testing.T) {
			document := extractStatement(t, extractor, statement, false)
			result := statements.Read(document, generic, options(statement))
			if !hasWarning(result, statements.WarningGeneric) {
				t.Errorf("la lectura genérica debía avisar que hay que revisar: %+v", result.Warnings)
			}
			checkMovements(t, result.Lines, statement.Movements)
			if result.Summary.StatementDate != statement.Summary.StatementDate {
				t.Errorf("fecha de corte %q, se esperaba %q", result.Summary.StatementDate, statement.Summary.StatementDate)
			}
			if !result.Totals.Balanced {
				t.Errorf("los totales debían cuadrar también en la lectura genérica: %+v %+v", result.Totals, result.Warnings)
			}
		})
	}
}

// checkSummary compara el resumen leído con el esperado.
func checkSummary(t *testing.T, got statements.Summary, want synth.Summary) {
	t.Helper()
	dates := []struct{ name, got, want string }{
		{"period_start", got.PeriodStart, want.PeriodStart},
		{"statement_date", got.StatementDate, want.StatementDate},
		{"due_date", got.DueDate, want.DueDate},
	}
	for _, date := range dates {
		if date.got != date.want {
			t.Errorf("%s: %q, se esperaba %q", date.name, date.got, date.want)
		}
	}
	amounts := []struct {
		name string
		got  *int64
		want int64
	}{
		{"opening_balance", got.OpeningBalanceCents, want.OpeningBalanceCents},
		{"statement_balance", got.StatementBalanceCents, want.StatementBalanceCents},
		{"minimum_payment", got.MinimumPaymentCents, want.MinimumPaymentCents},
		{"no_interest_payment", got.NoInterestPaymentCents, want.NoInterestPaymentCents},
		{"total_charges", got.TotalChargesCents, want.TotalChargesCents},
		{"total_credits", got.TotalCreditsCents, want.TotalCreditsCents},
	}
	for _, amount := range amounts {
		switch {
		case amount.want == 0 && amount.got != nil:
			t.Errorf("%s: no lo imprime y se leyó %d", amount.name, *amount.got)
		case amount.want != 0 && (amount.got == nil || *amount.got != amount.want):
			t.Errorf("%s: %v, se esperaba %d", amount.name, amount.got, amount.want)
		}
	}
}

// checkMovements compara los movimientos leídos con los esperados, uno por uno.
func checkMovements(t *testing.T, got []statements.Line, want []synth.Movement) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("se leyeron %d movimientos, se esperaban %d", len(got), len(want))
	}
	for index := range min(len(got), len(want)) {
		line, expected := got[index], want[index]
		actual := synth.Movement{
			Date:                line.Date,
			Description:         line.Description,
			AmountCents:         line.AmountCents,
			Direction:           line.Direction,
			Kind:                line.Kind,
			PlasticLast4:        line.PlasticLast4,
			InstallmentNumber:   line.InstallmentNumber,
			InstallmentMonths:   line.InstallmentMonths,
			OriginalCurrency:    line.OriginalCurrency,
			OriginalAmountCents: line.OriginalAmountCents,
		}
		if actual != expected {
			t.Errorf("movimiento %d (página %d, renglón %d, confianza %.2f):\n leído   %+v\n esperado %+v",
				index+1, line.Page, line.TextLine, line.Confidence, actual, expected)
		}
	}
}

// hasWarning dice si la lectura trae un aviso con ese código.
func hasWarning(result statements.Result, code string) bool {
	for _, warning := range result.Warnings {
		if warning.Code == code {
			return true
		}
	}
	return false
}

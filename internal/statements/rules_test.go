package statements

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/extract"
)

// problems compila unas reglas que deben fallar y devuelve los campos con problema.
func problems(t *testing.T, raw string, generic bool) []string {
	t.Helper()
	_, err := Compile([]byte(raw), generic)
	var rulesError *RulesError
	if !errors.As(err, &rulesError) {
		t.Fatalf("las reglas debían rechazarse con RulesError: %v", err)
	}
	fields := make([]string, 0, len(rulesError.Problems))
	for _, problem := range rulesError.Problems {
		fields = append(fields, problem.Field+": "+problem.Message)
	}
	return fields
}

// TestCompileRejectsBadRules comprueba la validación al guardar (sección 10.4): JSON con campos
// desconocidos, expresiones que no compilan, grupos que faltan, formatos de fecha inválidos y el
// perfil genérico con reglas de banco.
func TestCompileRejectsBadRules(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw     string
		generic bool
		want    []string
	}{
		{`{"movements":{"line":"x"},"extra":1}`, false, []string{"campo desconocido \"extra\""}},
		{`{"movements":`, false, []string{"el JSON no es válido"}},
		{`{} {}`, false, []string{"sobra texto"}},
		{`{"summary":{"statement_date":"(?i)fecha de corte (\\d+"}}`, false, []string{"summary.statement_date: la expresión no compila", "movements.line: falta la expresión"}},
		{`{"summary":{"saldo":"(?P<value>x)"},"movements":{"line":"(?P<date>x)(?P<description>y)"}}`, false,
			[]string{"summary.saldo: dato del resumen desconocido", "movements.line: falta el grupo (?P<amount>"}},
		{`{"summary":{"due_date":"fecha"},"movements":{"line":"(?P<date>x)(?P<description>y)(?P<amount>z)","foreign_currency":"(?P<original_amount>x)"}}`, false,
			[]string{"summary.due_date: falta el grupo (?P<value>", "movements.foreign_currency: falta el grupo (?P<original_currency>"}},
		{`{"date_formats":["dd/mm/yyyy"],"month_names":"fr","decimal_separator":";","movements":{"line":"(?P<date>x)(?P<description>y)(?P<amount_in>z)"}}`, false,
			[]string{"date_formats[0]: formato de fecha inválido", "month_names: debe ser es o en", "decimal_separator: debe ser . o ,"}},
		{`{"detect":["BANCO"]}`, true, []string{"el perfil genérico solo admite"}},
	}
	for _, item := range cases {
		got := strings.Join(problems(t, item.raw, item.generic), "\n")
		for _, want := range item.want {
			if !strings.Contains(got, want) {
				t.Errorf("con %s debía salir %q:\n%s", item.raw, want, got)
			}
		}
	}
	if _, err := Compile([]byte(strings.Repeat(" ", MaxRulesBytes+1)), false); err == nil {
		t.Error("unas reglas demasiado grandes debían rechazarse")
	}
}

// TestReadRules comprueba la lectura con reglas en un texto pequeño: sección que se abre otra vez
// en otra página, columnas separadas de cargo y abono, renglones ignorados, continuaciones, plástico
// por sección, renglones sin leer, el aviso de formato distinto y el año sin fecha de corte.
func TestReadRules(t *testing.T) {
	t.Parallel()
	profile, err := Compile([]byte(`{
		"detect": ["BANCO DE PRUEBA"],
		"date_formats": ["02 Jan"],
		"movements": {
			"start": "^MOVIMIENTOS",
			"end": "^FIN",
			"line": "^(?P<date>\\d{2} \\w{3})  (?P<description>.{18})(?P<amount_out>[ \\d,.]{10})(?P<amount_in>[ \\d,.]{10})?$",
			"continuation": "^\\s{4,}(?P<description>\\S.*)$",
			"ignore": ["^PAGINA"],
			"plastic_section": "TARJETA (?P<last4>\\d{4})"
		}
	}`), false)
	if err != nil {
		t.Fatal(err)
	}
	// row escribe un renglón con las columnas fijas: fecha, descripción, cargo y abono.
	row := func(date, description, out, in string) string {
		return strings.TrimRight(fmt.Sprintf("%-6s  %-18s%10s%10s", date, description, out, in), " ")
	}
	page := func(number int, lines ...string) extract.Page {
		result := extract.Page{Number: number, Method: extract.MethodText}
		for _, line := range lines {
			result.Lines = append(result.Lines, extract.Line{Text: line, Confidence: 1})
		}
		return result
	}
	document := extract.Document{Method: extract.MethodText, Pages: []extract.Page{
		page(1, "OTRO BANCO", row("03 NOV", "FUERA DE SECCION", "10.00", ""), "MOVIMIENTOS", "TARJETA 1234",
			row("03 NOV", "TIENDA UNO", "100.00", ""), "        SUCURSAL CENTRO", "PAGINA 1", "        NO ES CONTINUACION"),
		page(2, "MOVIMIENTOS", row("05 NOV", "DEVOLUCION", "", "25.50"), row("05 NOV", "RENGLON ROTO", "1O0.00", ""),
			"FIN", row("06 NOV", "DESPUES", "5.00", "")),
	}}
	result := Read(document, profile, Options{AccountKind: AccountCreditCard, Today: "2026-11-30"})
	if len(result.Lines) != 2 {
		t.Fatalf("debían leerse dos movimientos: %+v", result.Lines)
	}
	first, second := result.Lines[0], result.Lines[1]
	if first.Description != "TIENDA UNO SUCURSAL CENTRO" || first.Direction != DirectionOut || first.PlasticLast4 != "1234" ||
		first.Date != "2026-11-03" || first.AmountCents != 10000 || first.Page != 1 || first.TextLine != 5 {
		t.Errorf("primer movimiento inesperado: %+v", first)
	}
	if second.Description != "DEVOLUCION" || second.Direction != DirectionIn || second.AmountCents != 2550 || second.PlasticLast4 != "1234" {
		t.Errorf("segundo movimiento inesperado: %+v", second)
	}
	if len(result.Unread) != 2 || result.Unread[0].Text != "        NO ES CONTINUACION" || result.Unread[1].Page != 2 {
		t.Errorf("renglones sin leer inesperados: %+v", result.Unread)
	}
	for _, code := range []string{WarningProfileMismatch, WarningYear, WarningUnread} {
		found := false
		for _, warning := range result.Warnings {
			found = found || warning.Code == code
		}
		if !found {
			t.Errorf("faltó el aviso %s: %+v", code, result.Warnings)
		}
	}
	if result.Totals.Checked {
		t.Errorf("sin totales en el resumen no hay con qué comparar: %+v", result.Totals)
	}
}

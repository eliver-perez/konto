package synth

import (
	"strings"
	"testing"
)

// TestMoney comprueba el formato de los importes impresos.
func TestMoney(t *testing.T) {
	t.Parallel()
	cases := map[int64]string{0: "0.00", 5: "0.05", 9650: "96.50", 124580: "1,245.80", 1800000: "18,000.00", 123456789: "1,234,567.89", -15800: "-158.00"}
	for cents, want := range cases {
		if got := money(cents); got != want {
			t.Errorf("money(%d) = %q, se esperaba %q", cents, got, want)
		}
	}
}

// TestStatementsAreConsistent comprueba que cada estado de cuenta sintético cuadra (saldo anterior
// más cargos menos abonos da el saldo al corte), que sus movimientos tienen datos válidos y que
// todas sus páginas llevan la leyenda de documento sintético.
func TestStatementsAreConsistent(t *testing.T) {
	t.Parallel()
	names := map[string]bool{}
	for _, statement := range Statements() {
		if names[statement.Name] {
			t.Errorf("nombre repetido: %s", statement.Name)
		}
		names[statement.Name] = true
		summary := statement.Summary
		var charges, credits int64
		for _, movement := range statement.Movements {
			switch movement.Direction {
			case "out":
				charges += movement.AmountCents
			case "in":
				credits += movement.AmountCents
			default:
				t.Errorf("%s: dirección inválida %+v", statement.Name, movement)
			}
			if movement.AmountCents <= 0 || movement.Date < summary.PeriodStart || movement.Date > summary.StatementDate {
				t.Errorf("%s: movimiento fuera del periodo o sin importe: %+v", statement.Name, movement)
			}
			if (movement.Kind == "installment") != (movement.InstallmentMonths > 0) {
				t.Errorf("%s: mensualidad incompleta: %+v", statement.Name, movement)
			}
		}
		if charges != summary.TotalChargesCents || credits != summary.TotalCreditsCents {
			t.Errorf("%s: los totales no cuadran con los movimientos", statement.Name)
		}
		if summary.OpeningBalanceCents+charges-credits != summary.StatementBalanceCents && statement.Kind == "credit_card" {
			t.Errorf("%s: el saldo al corte no cuadra", statement.Name)
		}
		if summary.OpeningBalanceCents-charges+credits != summary.StatementBalanceCents && statement.Kind == "debit" {
			t.Errorf("%s: el saldo final no cuadra", statement.Name)
		}
		for index, page := range statement.pages {
			found := false
			for _, text := range page {
				found = found || strings.Contains(text.Value, syntheticNotice)
			}
			if !found {
				t.Errorf("%s: la página %d no dice que es sintética", statement.Name, index+1)
			}
		}
	}
}

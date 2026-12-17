package ledger

import (
	"testing"

	"github.com/eliver-perez/konto/internal/statements"
)

// TestWithKnownCurrencies comprueba que una moneda extranjera fuera del catálogo (o un código
// mal leído por el OCR) no llega a la base: la línea se queda con su importe en pesos y el
// original pasa a la descripción (D-074). Una moneda del catálogo no cambia, y las líneas
// recibidas tampoco.
func TestWithKnownCurrencies(t *testing.T) {
	known := map[string]bool{"MXN": true, "USD": true}
	lines := []statements.Line{
		{Description: "SUSCRIPCION NUBE", AmountCents: 29502, OriginalCurrency: "USD", OriginalAmountCents: 1599},
		{Description: "HOTEL EN LONDRES", AmountCents: 250000, OriginalCurrency: "GBP", OriginalAmountCents: 10005},
		{Description: "APP DE TRANSPORTE", AmountCents: 21430, OriginalCurrency: "U5D", OriginalAmountCents: 1150},
		{Description: "PANADERIA", AmountCents: 8740},
	}
	checked := withKnownCurrencies(lines, known)
	want := []struct {
		description string
		currency    string
		original    int64
	}{
		{"SUSCRIPCION NUBE", "USD", 1599},
		{"HOTEL EN LONDRES GBP 100.05", "", 0},
		{"APP DE TRANSPORTE U5D 11.50", "", 0},
		{"PANADERIA", "", 0},
	}
	for index, line := range checked {
		expected := want[index]
		if line.Description != expected.description || line.OriginalCurrency != expected.currency ||
			line.OriginalAmountCents != expected.original || line.AmountCents != lines[index].AmountCents {
			t.Errorf("línea %d: %+v, se esperaba %+v", index, line, expected)
		}
	}
	if lines[1].OriginalCurrency != "GBP" || lines[1].Description != "HOTEL EN LONDRES" {
		t.Errorf("las líneas recibidas no debían cambiar: %+v", lines[1])
	}
}

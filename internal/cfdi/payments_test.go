package cfdi

import (
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/synth"
)

// Pruebas de la validación de los importes de un complemento de pagos (D-079) con los ejemplos de
// la guía de llenado del complemento de pagos 2.0 del SAT y con complementos que no cuadran.

// TestPaymentsGuideExamples lee los dos ejemplos de la guía: una factura en pesos pagada en
// dólares y una en dólares pagada en pesos. Los dos cuadran y guardan su equivalencia.
func TestPaymentsGuideExamples(t *testing.T) {
	cases := []struct {
		name, currency, rate, equivalence, relatedCurrency string
		amount                                             int64
	}{
		{"pago-dolares", "USD", "17.7331", "17.7331", "MXN", 1962432},
		{"pago-pesos", "MXN", "1", "0.0563917194", "USD", 617111880},
	}
	for _, test := range cases {
		document, err := Parse(synth.SampleCFDI(test.name).XML())
		if err != nil {
			t.Fatalf("%s: no se pudo leer: %v", test.name, err)
		}
		if document.PaymentError != "" {
			t.Errorf("%s: el ejemplo de la guía debía cuadrar: %s", test.name, document.PaymentError)
		}
		payment := document.Payments[0]
		related := payment.Related[0]
		if payment.Number != 1 || payment.Currency != test.currency || payment.ExchangeRate != test.rate || payment.AmountCents != test.amount {
			t.Errorf("%s: pago mal leído: %+v", test.name, payment)
		}
		if related.Currency != test.relatedCurrency || related.Equivalence != test.equivalence || related.PaidCents != 34800000 {
			t.Errorf("%s: documento mal leído: %+v", test.name, related)
		}
	}
}

// TestSamplePaymentsAreConsistent comprueba que todos los complementos de muestra cuadran, también
// el que dice un saldo anterior que no es el de Konto (eso se avisa al ligar, no es un error del
// XML) y el de pagos 2.0 sin EquivalenciaDR en la misma moneda (vale 1).
func TestSamplePaymentsAreConsistent(t *testing.T) {
	for _, sample := range synth.SampleCFDIs() {
		if sample.Kind != KindPayment {
			continue
		}
		document, err := Parse(sample.XML())
		if err != nil {
			t.Fatalf("%s: no se pudo leer: %v", sample.Name, err)
		}
		if document.PaymentError != "" {
			t.Errorf("%s: debía cuadrar: %s", sample.Name, document.PaymentError)
		}
		for _, payment := range document.Payments {
			for _, related := range payment.Related {
				if related.Currency == payment.Currency && related.Equivalence != "1" {
					t.Errorf("%s: en la misma moneda la equivalencia debía ser 1: %q", sample.Name, related.Equivalence)
				}
			}
		}
	}
	three, _ := Parse(synth.SampleCFDI("pago-tres").XML())
	if len(three.Payments) != 1 || len(three.Payments[0].Related) != 3 {
		t.Errorf("el pago de tres facturas debía tener un pago con tres documentos: %+v", three.Payments)
	}
}

// TestPaymentsInconsistent comprueba cada complemento que no cuadra: se lee sin error de lectura,
// pero con el motivo en PaymentError. También la tolerancia de la guía: un monto un poco menor que
// lo pagado convertido cabe si queda dentro de los límites.
func TestPaymentsInconsistent(t *testing.T) {
	cases := []struct {
		name   string
		sample string
		change func(*synth.CFDI)
		want   string
	}{
		{"saldo insoluto", "pago-ppd", func(c *synth.CFDI) { c.Payments[0].Related[0].Balance = "1.00" }, "saldo insoluto"},
		{"pagado de más", "pago-ppd", func(c *synth.CFDI) {
			c.Payments[0].Related[0].PreviousBalance, c.Payments[0].Related[0].Balance = "100.00", ""
		}, "se paga más"},
		{"sin equivalencia", "pago-dolares", func(c *synth.CFDI) { c.Payments[0].Related[0].Equivalence = "" }, "no trae la equivalencia"},
		{"equivalencia en la misma moneda", "pago-ppd", func(c *synth.CFDI) { c.Payments[0].Related[0].Equivalence = "2" }, "debe ser 1"},
		{"monto menor en la misma moneda", "pago-tres", func(c *synth.CFDI) { c.Payments[0].Amount = "19719.99" }, "no alcanza"},
		{"monto fuera de los límites", "pago-dolares", func(c *synth.CFDI) { c.Payments[0].Amount = "19624.25" }, "no alcanza"},
		{"monto dentro de los límites", "pago-dolares", func(c *synth.CFDI) { c.Payments[0].Amount = "19624.27" }, ""},
		{"monto dentro de los límites en pesos", "pago-pesos", func(c *synth.CFDI) { c.Payments[0].Amount = "6171118.79" }, ""},
	}
	for _, test := range cases {
		sample := synth.SampleCFDI(test.sample)
		test.change(&sample)
		document, err := Parse(sample.XML())
		if err != nil {
			t.Errorf("%s: un complemento que no cuadra debía leerse: %v", test.name, err)
			continue
		}
		switch {
		case test.want == "" && document.PaymentError != "":
			t.Errorf("%s: debía cuadrar con la tolerancia: %s", test.name, document.PaymentError)
		case test.want != "" && !strings.Contains(document.PaymentError, test.want):
			t.Errorf("%s: el motivo debía decir %q: %q", test.name, test.want, document.PaymentError)
		}
	}
}

// TestPayments10Equivalence lee TipoCambioDR de un complemento de pagos 1.0 como la equivalencia.
func TestPayments10Equivalence(t *testing.T) {
	sample := synth.SampleCFDI("pago-dolares")
	sample.Version = "3.3"
	document, err := Parse(sample.XML())
	if err != nil {
		t.Fatal(err)
	}
	if got := document.Payments[0].Related[0].Equivalence; got != "17.7331" || document.PaymentError != "" {
		t.Errorf("TipoCambioDR debía leerse como la equivalencia: %q %q", got, document.PaymentError)
	}
}

// TestConvertWithEquivalence pasa lo pagado a la moneda del pago con la equivalencia.
func TestConvertWithEquivalence(t *testing.T) {
	cases := []struct {
		paid        int64
		equivalence string
		want        int64
	}{
		{34800000, "17.7331", 1962432},
		{34800000, "0.0563917194", 617111880},
		{580000, "1", 580000},
	}
	for _, test := range cases {
		if got, ok := ConvertWithEquivalence(test.paid, test.equivalence); !ok || got != test.want {
			t.Errorf("%d / %s: debía dar %d y dio %d (%v)", test.paid, test.equivalence, test.want, got, ok)
		}
	}
	if _, ok := ConvertWithEquivalence(100, "0"); ok {
		t.Error("una equivalencia de cero no debía convertir")
	}
}

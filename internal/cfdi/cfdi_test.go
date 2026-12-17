package cfdi

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/synth"
)

// Pruebas del lector de CFDI con los XML sintéticos (internal/synth): lo que se lee de cada
// comprobante de muestra, el complemento de pagos 1.0 y 2.0, los importes exactos y el rechazo
// claro de lo que no es un CFDI timbrado de ingreso, egreso o pago.

// TestParseSamples lee cada CFDI de muestra y compara lo que importa a Konto.
func TestParseSamples(t *testing.T) {
	type want struct {
		version, kind, issuer, receiver, date, currency, rate, method string
		subtotal, taxes, withheld, total                              int64
	}
	cases := map[string]want{
		"emitida-pue":  {"4.0", "I", synth.RFCRosa, synth.RFCClient, "2026-11-05", "MXN", "1", "PUE", 1000000, 160000, 0, 1160000},
		"emitida-ppd":  {"4.0", "I", synth.RFCRosa, synth.RFCClient, "2026-11-12", "MXN", "1", "PPD", 2000000, 320000, 413333, 1906667},
		"pago-ppd":     {"4.0", "P", synth.RFCRosa, synth.RFCClient, "2026-12-03", "XXX", "1", "", 0, 0, 0, 0},
		"recibida-pue": {"4.0", "I", synth.RFCStationery, synth.RFCRosa, "2026-11-08", "MXN", "1", "PUE", 125000, 20000, 0, 145000},
		"recibida-usd": {"4.0", "I", synth.RFCSoftware, synth.RFCRosa, "2026-11-20", "USD", "17.25", "PUE", 10000, 1600, 0, 11600},
		"nota-credito": {"4.0", "E", synth.RFCStationery, synth.RFCRosa, "2026-11-15", "MXN", "1", "PUE", 25000, 4000, 0, 29000},
		"emitida-3.3":  {"3.3", "I", synth.RFCRosa, synth.RFCClient, "2023-03-10", "MXN", "1", "PUE", 500000, 80000, 0, 580000},
		"ajena":        {"4.0", "I", synth.RFCStranger, synth.RFCOtherStranger, "2026-11-18", "MXN", "1", "PUE", 50000, 8000, 0, 58000},
		// Etapa 8: varios pagos y pagos en otra moneda.
		"emitida-tres-a":        {"4.0", "I", synth.RFCRosa, synth.RFCClient, "2026-12-01", "MXN", "1", "PPD", 500000, 80000, 0, 580000},
		"emitida-tres-b":        {"4.0", "I", synth.RFCRosa, synth.RFCClient, "2026-12-03", "MXN", "1", "PPD", 1000000, 160000, 0, 1160000},
		"emitida-tres-c":        {"4.0", "I", synth.RFCRosa, synth.RFCClient, "2026-12-05", "MXN", "1", "PPD", 200000, 32000, 0, 232000},
		"pago-tres":             {"4.0", "P", synth.RFCRosa, synth.RFCClient, "2026-12-11", "XXX", "1", "", 0, 0, 0, 0},
		"emitida-parcialidades": {"4.0", "I", synth.RFCRosa, synth.RFCClient, "2026-10-15", "MXN", "1", "PPD", 3000000, 480000, 0, 3480000},
		"pago-parcialidad-1":    {"4.0", "P", synth.RFCRosa, synth.RFCClient, "2026-10-31", "XXX", "1", "", 0, 0, 0, 0},
		"pago-parcialidad-2":    {"4.0", "P", synth.RFCRosa, synth.RFCClient, "2026-12-01", "XXX", "1", "", 0, 0, 0, 0},
		"pago-parcialidad-3":    {"4.0", "P", synth.RFCRosa, synth.RFCClient, "2026-12-16", "XXX", "1", "", 0, 0, 0, 0},
		"emitida-pesos":         {"4.0", "I", synth.RFCRosa, synth.RFCClient, "2026-12-01", "MXN", "1", "PPD", 30000000, 4800000, 0, 34800000},
		"pago-dolares":          {"4.0", "P", synth.RFCRosa, synth.RFCClient, "2026-12-12", "XXX", "1", "", 0, 0, 0, 0},
		"emitida-dolares":       {"4.0", "I", synth.RFCRosa, synth.RFCClient, "2026-12-01", "USD", "17.7331", "PPD", 30000000, 4800000, 0, 34800000},
		"pago-pesos":            {"4.0", "P", synth.RFCRosa, synth.RFCClient, "2026-12-12", "XXX", "1", "", 0, 0, 0, 0},
		"emitida-saldo":         {"4.0", "I", synth.RFCRosa, synth.RFCClient, "2026-12-08", "MXN", "1", "PPD", 1000000, 160000, 0, 1160000},
		"pago-saldo-no-cuadra":  {"4.0", "P", synth.RFCRosa, synth.RFCClient, "2026-12-14", "XXX", "1", "", 0, 0, 0, 0},
	}
	for _, sample := range synth.SampleCFDIs() {
		expected, ok := cases[sample.Name]
		if !ok {
			t.Errorf("falta lo esperado de %s", sample.Name)
			continue
		}
		document, err := Parse(sample.XML())
		if err != nil {
			t.Errorf("%s: no se pudo leer: %v", sample.Name, err)
			continue
		}
		got := want{
			document.Version, document.Kind, document.IssuerRFC, document.ReceiverRFC, document.IssueDate,
			document.Currency, document.ExchangeRate, document.PaymentMethod,
			document.SubtotalCents, document.TaxesCents, document.WithheldCents, document.TotalCents,
		}
		if got != expected {
			t.Errorf("%s:\n se leyó   %+v\n se esperaba %+v", sample.Name, got, expected)
		}
		if document.UUID != sample.UUID {
			t.Errorf("%s: el UUID leído es %s", sample.Name, document.UUID)
		}
		if document.IssuerName != sample.Issuer.Name || document.ReceiverName != sample.Receiver.Name {
			t.Errorf("%s: nombres leídos %q y %q", sample.Name, document.IssuerName, document.ReceiverName)
		}
		if document.Series != sample.Series || document.Folio != sample.Folio || document.PaymentForm != sample.PaymentForm {
			t.Errorf("%s: serie, folio o forma de pago no coinciden: %q %q %q", sample.Name, document.Series, document.Folio, document.PaymentForm)
		}
	}
}

// TestParsePayments20 lee el complemento de pagos 2.0 del pago de la factura PPD.
func TestParsePayments20(t *testing.T) {
	document, err := Parse(synth.SampleCFDI("pago-ppd").XML())
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Payments) != 1 || len(document.Payments[0].Related) != 1 {
		t.Fatalf("se esperaba un pago con un documento: %+v", document.Payments)
	}
	payment := document.Payments[0]
	related := payment.Related[0]
	if payment.Date != "2026-12-02" || payment.Currency != "MXN" || payment.AmountCents != 1906667 {
		t.Errorf("pago mal leído: %+v", payment)
	}
	if related.UUID != synth.UUIDIssuedPPD || related.PaidCents != 1906667 || related.Installment == nil || *related.Installment != 1 ||
		related.PreviousBalanceCents == nil || *related.PreviousBalanceCents != 1906667 || related.BalanceCents == nil || *related.BalanceCents != 0 {
		t.Errorf("documento relacionado mal leído: %+v", related)
	}
	date, currency, amount := document.PaymentSummary()
	if date != "2026-12-02" || currency != "MXN" || amount != 1906667 {
		t.Errorf("resumen del pago: %s %s %d", date, currency, amount)
	}
}

// TestParsePayments10 lee un complemento de pagos 1.0 (CFDI 3.3) con dos pagos en monedas
// distintas; el segundo salda un solo documento sin ImpPagado, que entonces es el monto del pago.
func TestParsePayments10(t *testing.T) {
	sample := synth.CFDI{
		Version: "3.3", UUID: "CFD10000-7000-4000-8000-0000000000A1", Kind: "P", Date: "2023-04-02T10:00:00",
		Issuer: synth.Party{RFC: synth.RFCRosa, Name: "ROSA"}, Receiver: synth.Party{RFC: synth.RFCClient, Name: "LINCE"},
		Currency: "XXX", Concept: "Pago", Subtotal: "0", Total: "0",
		Payments: []synth.CFDIPayment{
			{
				Date: "2023-04-01T12:00:00", Currency: "MXN", Amount: "1000.00",
				Related: []synth.CFDIRelated{
					{UUID: "cfd10000-7000-4000-8000-0000000000b1", Currency: "MXN", Installment: "2", Paid: "600.00", Balance: "0"},
					{UUID: "CFD10000-7000-4000-8000-0000000000B2", Currency: "MXN", Installment: "1", Paid: "400.00", Balance: "100.00"},
				},
			},
			{
				Date: "2023-03-30T12:00:00", Currency: "USD", ExchangeRate: "18.5", Amount: "10.00",
				Related: []synth.CFDIRelated{{UUID: "CFD10000-7000-4000-8000-0000000000B3", Currency: "USD"}},
			},
		},
	}
	document, err := Parse(sample.XML())
	if err != nil {
		t.Fatal(err)
	}
	if document.Version != "3.3" || len(document.Payments) != 2 {
		t.Fatalf("se esperaban dos pagos de un CFDI 3.3: %+v", document)
	}
	first := document.Payments[0].Related[0]
	if first.UUID != "CFD10000-7000-4000-8000-0000000000B1" || first.PaidCents != 60000 || *first.BalanceCents != 0 {
		t.Errorf("primer documento mal leído (el UUID va en mayúsculas): %+v", first)
	}
	last := document.Payments[1].Related[0]
	if last.PaidCents != 1000 || last.BalanceCents != nil || last.Installment != nil {
		t.Errorf("sin ImpPagado, lo pagado debía ser el monto del pago: %+v", last)
	}
	// En monedas distintas, el resumen va en pesos: 1,000 + 10 × 18.5 = 1,185.00; la fecha es la
	// del pago más antiguo.
	date, currency, amount := document.PaymentSummary()
	if date != "2023-03-30" || currency != "MXN" || amount != 118500 {
		t.Errorf("resumen del pago: %s %s %d", date, currency, amount)
	}
}

// TestVoucherTaxesNotConcepts comprueba que los impuestos son los del comprobante y no los de sus
// conceptos: sin el total del comprobante, los impuestos son cero.
func TestVoucherTaxesNotConcepts(t *testing.T) {
	data := synth.SampleCFDI("emitida-pue").XML()
	voucherTaxes := []byte(`  <cfdi:Impuestos TotalImpuestosTrasladados="1600.00"/>` + "\n")
	if !bytes.Contains(data, voucherTaxes) {
		t.Fatalf("el XML de muestra cambió de forma:\n%s", data)
	}
	document, err := Parse(bytes.Replace(data, voucherTaxes, nil, 1))
	if err != nil {
		t.Fatal(err)
	}
	if document.TaxesCents != 0 || document.TotalCents != 1160000 {
		t.Errorf("los impuestos de un concepto no son los del comprobante: %+v", document)
	}
}

// TestRejected comprueba que lo que no es un CFDI que Konto lee se rechaza con un mensaje claro.
func TestRejected(t *testing.T) {
	valid := synth.SampleCFDI("emitida-pue")
	change := func(edit func(sample *synth.CFDI)) []byte {
		sample := valid
		edit(&sample)
		return sample.XML()
	}
	replace := func(old string, new string) []byte {
		return bytes.Replace(valid.XML(), []byte(old), []byte(new), 1)
	}
	cases := []struct {
		name    string
		data    []byte
		message string
	}{
		{"un PDF", []byte("%PDF-1.7\n..."), "no es un XML"},
		{"vacío", nil, "no es un XML"},
		{"cortado", valid.XML()[:400], "dañado o incompleto"},
		{"otro XML", []byte(`<?xml version="1.0"?><factura><total>10</total></factura>`), "no es un CFDI"},
		{"retenciones", []byte(`<retenciones:Retenciones xmlns:retenciones="http://www.sat.gob.mx/esquemas/retencionpago/2" Version="2.0"/>`), "no es un CFDI"},
		{"versión 3.2", replace(`Version="4.0" Serie`, `Version="3.2" Serie`), "no coincide"},
		{"espacio desconocido", replace("http://www.sat.gob.mx/cfd/4", "http://ejemplo.test/cfd"), "4.0 y 3.3"},
		{"sin timbre", change(func(sample *synth.CFDI) { sample.Unstamped = true }), "no está timbrado"},
		{"nómina", change(func(sample *synth.CFDI) { sample.Kind = "N" }), "nómina"},
		{"traslado", change(func(sample *synth.CFDI) { sample.Kind = "T" }), "traslado"},
		{"RFC mal escrito", change(func(sample *synth.CFDI) { sample.Issuer.RFC = "ROPR80" }), "RFC del emisor"},
		{"sin receptor", change(func(sample *synth.CFDI) { sample.Receiver.RFC = "" }), "Falta el RFC del receptor"},
		{"total con comas", change(func(sample *synth.CFDI) { sample.Total = "11,600.00" }), "total"},
		{"total negativo", change(func(sample *synth.CFDI) { sample.Total = "-1" }), "total"},
		{"dólares sin tipo de cambio", change(func(sample *synth.CFDI) { sample.Currency = "USD" }), "tipo de cambio"},
		{"fecha mal escrita", change(func(sample *synth.CFDI) { sample.Date = "05/11/2026" }), "fecha"},
		{"método de pago raro", change(func(sample *synth.CFDI) { sample.PaymentMethod = "XYZ" }), "PUE ni PPD"},
		{"UUID mal escrito", change(func(sample *synth.CFDI) { sample.UUID = "123" }), "UUID"},
		{"latin1", replace(`encoding="UTF-8"`, `encoding="ISO-8859-1"`), "UTF-8"},
		{"pago sin complemento", change(func(sample *synth.CFDI) { sample.Kind = "P"; sample.PaymentMethod = "" }), "complemento de pagos"},
		{"total enorme", change(func(sample *synth.CFDI) { sample.Total = "999999999999999" }), "demasiado grande"},
		{"enorme en pesos", change(func(sample *synth.CFDI) {
			sample.Currency, sample.ExchangeRate, sample.Total = "USD", "99999999", "100000000"
		}), "demasiado grande"},
		{"pago enorme", func() []byte {
			payment := synth.SampleCFDI("pago-ppd")
			payment.Payments[0].Amount = "999999999999999"
			return payment.XML()
		}(), "demasiado grande"},
		{"pagado enorme", func() []byte {
			payment := synth.SampleCFDI("pago-ppd")
			payment.Payments[0].Related[0].Paid = "999999999999999"
			return payment.XML()
		}(), "demasiado grande"},
	}
	for _, item := range cases {
		_, err := Parse(item.data)
		var problem *Error
		if !errors.As(err, &problem) {
			t.Errorf("%s: se esperaba un *Error y llegó %v", item.name, err)
			continue
		}
		if !strings.Contains(problem.Message, item.message) {
			t.Errorf("%s: el mensaje «%s» no dice «%s»", item.name, problem.Message, item.message)
		}
	}

	// Dos timbres también se rechazan.
	stamp := `    <tfd:TimbreFiscalDigital`
	data := valid.XML()
	at := bytes.Index(data, []byte(stamp))
	end := at + bytes.Index(data[at:], []byte("/>\n")) + 3
	twice := append(append(append([]byte{}, data[:end]...), data[at:end]...), data[end:]...)
	if _, err := Parse(twice); err == nil || !strings.Contains(err.Error(), "más de un timbre") {
		t.Errorf("dos timbres debían rechazarse: %v", err)
	}
}

// TestParseCents comprueba la lectura exacta de importes: sin flotantes, con redondeo de la mitad
// hacia arriba al centavo.
func TestParseCents(t *testing.T) {
	cases := map[string]int64{
		"1160.00":  116000,
		"1160":     116000,
		"1.5":      150,
		"0.125":    13,
		"0.124999": 12,
		"0.005":    1,
		" 7.10 ":   710,
		"0":        0,
	}
	for text, want := range cases {
		got, ok := parseCents(text)
		if !ok || got != want {
			t.Errorf("parseCents(%q) = %d, %v; se esperaba %d", text, got, ok, want)
		}
	}
	for _, text := range []string{"", "1,160.00", "-5", "1e3", "1.1234567", ".5", "abc", "1234567890123456"} {
		if _, ok := parseCents(text); ok {
			t.Errorf("parseCents(%q) debía rechazarse", text)
		}
	}
	rates := map[string]string{"17.250000": "17.25", "1": "1", "20.123456": "20.123456", "0.050000": "0.05"}
	for text, want := range rates {
		if got, ok := parseRate(text); !ok || got != want {
			t.Errorf("parseRate(%q) = %q, %v; se esperaba %q", text, got, ok, want)
		}
	}
	for _, text := range []string{"0", "0.000000", "123456789", "1.1234567", "-1"} {
		if _, ok := parseRate(text); ok {
			t.Errorf("parseRate(%q) debía rechazarse", text)
		}
	}
	if got := convertCents(11600, "17.25"); got != 200100 {
		t.Errorf("116.00 USD a 17.25 debían ser 2,001.00 pesos; salió %d", got)
	}
}

// TestIsXML comprueba la revisión rápida del contenido.
func TestIsXML(t *testing.T) {
	if !IsXML([]byte("\xEF\xBB\xBF  \n<?xml version=\"1.0\"?>")) {
		t.Error("un XML con marca de orden de bytes y espacios debía reconocerse")
	}
	if IsXML([]byte("PK\x03\x04")) || IsXML([]byte("   ")) {
		t.Error("un ZIP o un texto en blanco no son XML")
	}
}

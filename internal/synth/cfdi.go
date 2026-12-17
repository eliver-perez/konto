package synth

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"
)

// CFDI sintéticos (paso 10 del prompt de la etapa 7): XML con la forma de los del SAT, con RFC,
// nombres y UUID inventados, sin sello ni certificado reales. Sirven para las pruebas del lector, de
// la subida y de punta a punta; scripts/gen-cfdi los escribe en testdata/cfdi/.

// RFC inventados de los CFDI de muestra. La homoclave «ZZ» con dígito no es la de nadie: Konto no
// revisa el dígito verificador.
const (
	// RFCRosa es el RFC del espacio de prueba: Rosa Robles Pérez, persona física.
	RFCRosa = "ROPR800101ZZ9"
	// RFCClient es un cliente de Rosa (persona moral).
	RFCClient = "CLI900101ZZ8"
	// RFCStationery y RFCSoftware son proveedores de Rosa.
	RFCStationery = "PAN850101ZZ7"
	RFCSoftware   = "SOF100101ZZ6"
	// RFCStranger y RFCOtherStranger no tienen que ver con el espacio.
	RFCStranger      = "XYZ010101ZZ5"
	RFCOtherStranger = "ABC020202ZZ4"
)

// Party es el emisor o el receptor de un CFDI sintético.
type Party struct {
	RFC  string
	Name string
}

// Personas y empresas inventadas de los CFDI de muestra.
var (
	partyRosa       = Party{RFC: RFCRosa, Name: "ROSA ROBLES PEREZ"}
	partyClient     = Party{RFC: RFCClient, Name: "COMERCIALIZADORA LINCE"}
	partyStationery = Party{RFC: RFCStationery, Name: "PAPELERIA ANDROMEDA"}
	partySoftware   = Party{RFC: RFCSoftware, Name: "SOFTWARE NEBULOSA"}
	partyStranger   = Party{RFC: RFCStranger, Name: "EMPRESA AJENA"}
	partyOther      = Party{RFC: RFCOtherStranger, Name: "OTRA EMPRESA AJENA"}
)

// CFDI es un comprobante sintético: lo que dice su XML. Los importes van como texto decimal, igual
// que en el XML («11600.00»).
type CFDI struct {
	// Name es el nombre del archivo, sin la extensión .xml.
	Name    string
	Version string
	UUID    string
	// Kind es I, E o P (o T y N, para probar el rechazo).
	Kind     string
	Series   string
	Folio    string
	Date     string
	Issuer   Party
	Receiver Party
	Currency string
	// ExchangeRate es TipoCambio; vacío no lo escribe.
	ExchangeRate string
	Concept      string
	Subtotal     string
	Discount     string
	// Transferred y Withheld son los totales de impuestos trasladados y retenidos; vacíos no los
	// escriben.
	Transferred   string
	Withheld      string
	Total         string
	PaymentMethod string
	PaymentForm   string
	Payments      []CFDIPayment
	// Unstamped quita el timbre fiscal, para probar el rechazo.
	Unstamped bool
	// Addenda es un documento que algunos proveedores anexan al final del XML (por ejemplo, la
	// representación impresa en PDF), en base64 dentro de cfdi:Addenda. Konto no lo lee: sirve
	// para armar XML de tamaño realista. Vacío no escribe la addenda.
	Addenda []byte
}

// CFDIPayment es un pago del complemento de pagos.
type CFDIPayment struct {
	Date         string
	Currency     string
	ExchangeRate string
	Amount       string
	Related      []CFDIRelated
}

// CFDIRelated es una factura que salda un pago. Los campos vacíos no se escriben.
type CFDIRelated struct {
	UUID     string
	Currency string
	// Equivalence es EquivalenciaDR (TipoCambioDR en pagos 1.0): cuántas unidades de la moneda de
	// la factura vale una de la moneda del pago.
	Equivalence     string
	Installment     string
	PreviousBalance string
	Paid            string
	Balance         string
}

// UUID inventados de los CFDI de muestra: «CFD1» y un número, todo en hexadecimal.
const (
	UUIDIssuedPUE   = "CFD10000-7000-4000-8000-000000000001"
	UUIDIssuedPPD   = "CFD10000-7000-4000-8000-000000000002"
	UUIDPaymentPPD  = "CFD10000-7000-4000-8000-000000000003"
	UUIDReceivedPUE = "CFD10000-7000-4000-8000-000000000004"
	UUIDReceivedUSD = "CFD10000-7000-4000-8000-000000000005"
	UUIDCreditNote  = "CFD10000-7000-4000-8000-000000000006"
	UUIDIssued33    = "CFD10000-7000-4000-8000-000000000007"
	UUIDStranger    = "CFD10000-7000-4000-8000-000000000008"
	// Facturas con varios pagos y pagos en otra moneda (etapa 8).
	UUIDThreeA         = "CFD10000-7000-4000-8000-000000000009"
	UUIDThreeB         = "CFD10000-7000-4000-8000-00000000000A"
	UUIDThreeC         = "CFD10000-7000-4000-8000-00000000000B"
	UUIDPaymentThree   = "CFD10000-7000-4000-8000-00000000000C"
	UUIDInstallments   = "CFD10000-7000-4000-8000-00000000000D"
	UUIDInstallment1   = "CFD10000-7000-4000-8000-00000000000E"
	UUIDInstallment2   = "CFD10000-7000-4000-8000-00000000000F"
	UUIDInstallment3   = "CFD10000-7000-4000-8000-000000000010"
	UUIDPesosInvoice   = "CFD10000-7000-4000-8000-000000000011"
	UUIDPaymentDollars = "CFD10000-7000-4000-8000-000000000012"
	UUIDDollarsInvoice = "CFD10000-7000-4000-8000-000000000013"
	UUIDPaymentPesos   = "CFD10000-7000-4000-8000-000000000014"
	UUIDShortInvoice   = "CFD10000-7000-4000-8000-000000000015"
	UUIDPaymentShort   = "CFD10000-7000-4000-8000-000000000016"
)

// SampleCFDIs son los CFDI de muestra del espacio de Rosa:
//
//	emitida-pue      ingreso PUE a un cliente, noviembre de 2026: 10,000 + IVA = 11,600.00
//	emitida-ppd      ingreso PPD al mismo cliente, con retenciones: 19,066.67
//	pago-ppd         complemento de pago (2.0) que salda la PPD el 2 de diciembre
//	recibida-pue     gasto PUE de papelería: 1,450.00
//	recibida-usd     gasto en dólares: 116.00 USD a 17.25 (2,001.00 pesos)
//	nota-credito     egreso (nota de crédito) de la papelería: 290.00
//	emitida-3.3      ingreso en CFDI 3.3, de 2023: 5,800.00
//	ajena            factura entre dos empresas que no son del espacio
//
// Noviembre de 2026: emitido 30,666.67; recibido 1,450.00 + 2,001.00 − 290.00 = 3,161.00.
//
// Los de varios pagos y otra moneda (etapa 8) están en MultiPaymentCFDIs.
func SampleCFDIs() []CFDI {
	return append(basicCFDIs(), MultiPaymentCFDIs()...)
}

// basicCFDIs son los CFDI de muestra de la etapa 7.
func basicCFDIs() []CFDI {
	return []CFDI{
		{
			Name: "emitida-pue", Version: "4.0", UUID: UUIDIssuedPUE, Kind: "I", Series: "A", Folio: "101",
			Date: "2026-11-05T10:30:00", Issuer: partyRosa, Receiver: partyClient, Currency: "MXN",
			Concept: "Consultoría de noviembre", Subtotal: "10000.00", Transferred: "1600.00", Total: "11600.00",
			PaymentMethod: "PUE", PaymentForm: "03",
		},
		{
			Name: "emitida-ppd", Version: "4.0", UUID: UUIDIssuedPPD, Kind: "I", Series: "A", Folio: "102",
			Date: "2026-11-12T09:00:00", Issuer: partyRosa, Receiver: partyClient, Currency: "MXN",
			Concept: "Desarrollo de sistema, primera etapa", Subtotal: "20000.00", Transferred: "3200.00",
			Withheld: "4133.33", Total: "19066.67", PaymentMethod: "PPD", PaymentForm: "99",
		},
		{
			Name: "pago-ppd", Version: "4.0", UUID: UUIDPaymentPPD, Kind: "P", Series: "P", Folio: "7",
			Date: "2026-12-03T11:00:00", Issuer: partyRosa, Receiver: partyClient, Currency: "XXX",
			Concept: "Pago", Subtotal: "0", Total: "0",
			Payments: []CFDIPayment{{
				Date: "2026-12-02T12:00:00", Currency: "MXN", ExchangeRate: "1", Amount: "19066.67",
				Related: []CFDIRelated{{
					UUID: UUIDIssuedPPD, Currency: "MXN", Installment: "1",
					PreviousBalance: "19066.67", Paid: "19066.67", Balance: "0.00",
				}},
			}},
		},
		{
			Name: "recibida-pue", Version: "4.0", UUID: UUIDReceivedPUE, Kind: "I", Series: "F", Folio: "5521",
			Date: "2026-11-08T17:45:10", Issuer: partyStationery, Receiver: partyRosa, Currency: "MXN",
			Concept: "Papelería y consumibles", Subtotal: "1250.00", Transferred: "200.00", Total: "1450.00",
			PaymentMethod: "PUE", PaymentForm: "04",
		},
		{
			Name: "recibida-usd", Version: "4.0", UUID: UUIDReceivedUSD, Kind: "I", Series: "INV", Folio: "88",
			Date: "2026-11-20T08:15:00", Issuer: partySoftware, Receiver: partyRosa, Currency: "USD",
			ExchangeRate: "17.250000", Concept: "Suscripción anual de software", Subtotal: "100.00",
			Transferred: "16.00", Total: "116.00", PaymentMethod: "PUE", PaymentForm: "04",
		},
		{
			Name: "nota-credito", Version: "4.0", UUID: UUIDCreditNote, Kind: "E", Series: "NC", Folio: "12",
			Date: "2026-11-15T13:20:00", Issuer: partyStationery, Receiver: partyRosa, Currency: "MXN",
			Concept: "Devolución de consumibles", Subtotal: "250.00", Transferred: "40.00", Total: "290.00",
			PaymentMethod: "PUE", PaymentForm: "15",
		},
		{
			Name: "emitida-3.3", Version: "3.3", UUID: UUIDIssued33, Kind: "I", Series: "A", Folio: "12",
			Date: "2023-03-10T16:00:00", Issuer: partyRosa, Receiver: partyClient, Currency: "MXN",
			Concept: "Consultoría de marzo", Subtotal: "5000.00", Transferred: "800.00", Total: "5800.00",
			PaymentMethod: "PUE", PaymentForm: "03",
		},
		{
			Name: "ajena", Version: "4.0", UUID: UUIDStranger, Kind: "I", Series: "X", Folio: "1",
			Date: "2026-11-18T10:00:00", Issuer: partyStranger, Receiver: partyOther, Currency: "MXN",
			Concept: "Servicio", Subtotal: "500.00", Transferred: "80.00", Total: "580.00",
			PaymentMethod: "PUE", PaymentForm: "03",
		},
	}
}

// MultiPaymentCFDIs son los CFDI de muestra de la etapa 8: facturas con varios pagos y pagos en otra
// moneda, todos emitidos por Rosa a la comercializadora.
//
//	emitida-tres-a, -b, -c  tres facturas PPD de diciembre: 5,800.00, 11,600.00 y 2,320.00
//	pago-tres               un solo pago de 19,720.00 que salda las tres
//	emitida-parcialidades   factura PPD de 34,800.00, de octubre
//	pago-parcialidad-1..3   tres parcialidades de 11,600.00 (octubre, noviembre y diciembre)
//	emitida-pesos           factura PPD de 348,000.00 pesos
//	pago-dolares            la paga con 19,624.32 dólares: EquivalenciaDR 17.7331 (TipoCambioP 17.7331)
//	emitida-dolares         factura PPD de 348,000.00 dólares (TipoCambio 17.7331)
//	pago-pesos              la paga con 6,171,118.80 pesos: EquivalenciaDR 0.0563917194
//	emitida-saldo           factura PPD de 11,600.00
//	pago-saldo-no-cuadra    segunda parcialidad que dice un saldo anterior de 5,800.00 (falta la primera)
//
// Los dos pagos en otra moneda son los ejemplos de la guía de llenado del complemento de pagos 2.0
// del SAT (apéndice de facturas en pesos pagadas en dólares y en dólares pagadas en pesos), con los
// mismos importes y equivalencias.
func MultiPaymentCFDIs() []CFDI {
	invoice := func(name string, uuid string, folio string, date string, concept string, subtotal string, iva string, total string) CFDI {
		return CFDI{
			Name: name, Version: "4.0", UUID: uuid, Kind: "I", Series: "A", Folio: folio, Date: date,
			Issuer: partyRosa, Receiver: partyClient, Currency: "MXN", Concept: concept,
			Subtotal: subtotal, Transferred: iva, Total: total, PaymentMethod: "PPD", PaymentForm: "99",
		}
	}
	payment := func(name string, uuid string, folio string, date string, payments ...CFDIPayment) CFDI {
		return CFDI{
			Name: name, Version: "4.0", UUID: uuid, Kind: "P", Series: "P", Folio: folio, Date: date,
			Issuer: partyRosa, Receiver: partyClient, Currency: "XXX", Concept: "Pago", Subtotal: "0", Total: "0",
			Payments: payments,
		}
	}
	paid := func(uuid string, installment string, previous string, amount string, balance string) CFDIRelated {
		return CFDIRelated{
			UUID: uuid, Currency: "MXN", Equivalence: "1", Installment: installment,
			PreviousBalance: previous, Paid: amount, Balance: balance,
		}
	}
	dollars := invoice("emitida-dolares", UUIDDollarsInvoice, "230", "2026-12-01T10:00:00",
		"Maquinaria para exportación", "300000.00", "48000.00", "348000.00")
	dollars.Currency, dollars.ExchangeRate = "USD", "17.7331"
	return []CFDI{
		invoice("emitida-tres-a", UUIDThreeA, "201", "2026-12-01T09:00:00", "Soporte de diciembre", "5000.00", "800.00", "5800.00"),
		invoice("emitida-tres-b", UUIDThreeB, "202", "2026-12-03T09:00:00", "Licencias de diciembre", "10000.00", "1600.00", "11600.00"),
		invoice("emitida-tres-c", UUIDThreeC, "203", "2026-12-05T09:00:00", "Capacitación", "2000.00", "320.00", "2320.00"),
		payment("pago-tres", UUIDPaymentThree, "20", "2026-12-11T10:00:00", CFDIPayment{
			Date: "2026-12-10T12:00:00", Currency: "MXN", ExchangeRate: "1", Amount: "19720.00",
			Related: []CFDIRelated{
				paid(UUIDThreeA, "1", "5800.00", "5800.00", "0.00"),
				paid(UUIDThreeB, "1", "11600.00", "11600.00", "0.00"),
				paid(UUIDThreeC, "1", "2320.00", "2320.00", "0.00"),
			},
		}),
		invoice("emitida-parcialidades", UUIDInstallments, "210", "2026-10-15T09:00:00",
			"Implementación en tres pagos", "30000.00", "4800.00", "34800.00"),
		payment("pago-parcialidad-1", UUIDInstallment1, "21", "2026-10-31T10:00:00", CFDIPayment{
			Date: "2026-10-30T12:00:00", Currency: "MXN", ExchangeRate: "1", Amount: "11600.00",
			Related: []CFDIRelated{paid(UUIDInstallments, "1", "34800.00", "11600.00", "23200.00")},
		}),
		payment("pago-parcialidad-2", UUIDInstallment2, "22", "2026-12-01T10:00:00", CFDIPayment{
			Date: "2026-11-30T12:00:00", Currency: "MXN", ExchangeRate: "1", Amount: "11600.00",
			Related: []CFDIRelated{paid(UUIDInstallments, "2", "23200.00", "11600.00", "11600.00")},
		}),
		payment("pago-parcialidad-3", UUIDInstallment3, "23", "2026-12-16T10:00:00", CFDIPayment{
			Date: "2026-12-15T12:00:00", Currency: "MXN", ExchangeRate: "1", Amount: "11600.00",
			Related: []CFDIRelated{paid(UUIDInstallments, "3", "11600.00", "11600.00", "0.00")},
		}),
		invoice("emitida-pesos", UUIDPesosInvoice, "220", "2026-12-01T11:00:00",
			"Maquinaria para trabajar madera", "300000.00", "48000.00", "348000.00"),
		payment("pago-dolares", UUIDPaymentDollars, "24", "2026-12-12T10:00:00", CFDIPayment{
			Date: "2026-12-11T12:00:00", Currency: "USD", ExchangeRate: "17.7331", Amount: "19624.32",
			Related: []CFDIRelated{{
				UUID: UUIDPesosInvoice, Currency: "MXN", Equivalence: "17.7331", Installment: "1",
				PreviousBalance: "348000.00", Paid: "348000.00", Balance: "0.00",
			}},
		}),
		dollars,
		payment("pago-pesos", UUIDPaymentPesos, "25", "2026-12-12T11:00:00", CFDIPayment{
			Date: "2026-12-11T12:00:00", Currency: "MXN", ExchangeRate: "1", Amount: "6171118.80",
			Related: []CFDIRelated{{
				UUID: UUIDDollarsInvoice, Currency: "USD", Equivalence: "0.0563917194", Installment: "1",
				PreviousBalance: "348000.00", Paid: "348000.00", Balance: "0.00",
			}},
		}),
		invoice("emitida-saldo", UUIDShortInvoice, "240", "2026-12-08T09:00:00", "Auditoría", "10000.00", "1600.00", "11600.00"),
		payment("pago-saldo-no-cuadra", UUIDPaymentShort, "26", "2026-12-14T10:00:00", CFDIPayment{
			Date: "2026-12-13T12:00:00", Currency: "MXN", ExchangeRate: "1", Amount: "5800.00",
			Related: []CFDIRelated{paid(UUIDShortInvoice, "2", "5800.00", "5800.00", "0.00")},
		}),
	}
}

// SampleCFDI devuelve el CFDI de muestra con ese nombre. Entra en pánico si no existe: es un error
// de la prueba.
func SampleCFDI(name string) CFDI {
	for _, sample := range SampleCFDIs() {
		if sample.Name == name {
			return sample
		}
	}
	panic("synth: no hay un CFDI de muestra llamado " + name)
}

// BatchNames son los CFDI del ZIP de muestra (lote-noviembre.zip): las facturas emitidas y recibidas
// de noviembre y la ajena, sin el complemento de pago, que llega después. Además lleva una copia de
// emitida-pue en una carpeta, que la subida reporta como repetida.
var BatchNames = []string{"emitida-pue", "emitida-ppd", "recibida-pue", "recibida-usd", "nota-credito", "ajena"}

// BatchZIP arma el ZIP de muestra con BatchNames y la copia repetida.
func BatchZIP() []byte {
	entries := []ZIPEntry{}
	for _, name := range BatchNames {
		entries = append(entries, ZIPEntry{Name: "noviembre/" + name + ".xml", Data: SampleCFDI(name).XML()})
	}
	entries = append(entries, ZIPEntry{Name: "copias/emitida-pue.xml", Data: SampleCFDI("emitida-pue").XML()})
	return ZIP(entries)
}

// Tamaño del lote grande de CFDI para comprobar la subida a través de Nginx en el VPS: 200 XML (el
// máximo de una subida) que comprimidos suman unos 19.8 MB (18.9 MiB), debajo del límite de 20 MiB de
// Konto y de Nginx (sección 17.2).
const (
	LargeBatchCount        = 200
	LargeBatchAddendaBytes = 83 * 1024
)

// LargeBatchCFDIs son las facturas del lote grande: count facturas PUE recibidas por Rosa de sus dos
// proveedores, con UUID, folio, fecha e importe propios, y una addenda de addendaBytes bytes
// pseudoaleatorios (siempre los mismos), que no se comprimen y dan a cada XML un tamaño realista.
func LargeBatchCFDIs(count int, addendaBytes int) []CFDI {
	source := rand.NewChaCha8([32]byte{'k', 'o', 'n', 't', 'o'})
	samples := make([]CFDI, 0, count)
	for number := 1; number <= count; number++ {
		issuer := partyStationery
		if number%2 == 0 {
			issuer = partySoftware
		}
		subtotal := int64(10000 + number*731)
		tax := subtotal * 16 / 100
		addenda := make([]byte, addendaBytes)
		_, _ = source.Read(addenda)
		samples = append(samples, CFDI{
			Name:          fmt.Sprintf("lote-grande-%03d", number),
			Version:       "4.0",
			UUID:          fmt.Sprintf("CFD20000-7000-4000-8000-%012X", number),
			Kind:          "I",
			Series:        "G",
			Folio:         fmt.Sprint(number),
			Date:          fmt.Sprintf("2026-10-%02dT%02d:%02d:00", 1+number%28, 8+number%10, number%60),
			Issuer:        issuer,
			Receiver:      partyRosa,
			Currency:      "MXN",
			Concept:       "Material de oficina (lote sintético de prueba de instalación)",
			Subtotal:      cents(subtotal),
			Transferred:   cents(tax),
			Total:         cents(subtotal + tax),
			PaymentMethod: "PUE",
			PaymentForm:   "03",
			Addenda:       addenda,
		})
	}
	return samples
}

// LargeBatchZIP arma el ZIP del lote grande (LargeBatchCFDIs con los tamaños de arriba).
func LargeBatchZIP() []byte {
	entries := []ZIPEntry{}
	for _, sample := range LargeBatchCFDIs(LargeBatchCount, LargeBatchAddendaBytes) {
		entries = append(entries, ZIPEntry{Name: "lote-grande/" + sample.Name + ".xml", Data: sample.XML()})
	}
	return ZIP(entries)
}

// cents escribe un importe en centavos como texto decimal con dos decimales («1234.50»).
func cents(amount int64) string {
	return fmt.Sprintf("%d.%02d", amount/100, amount%100)
}

// ZIPEntry es un archivo dentro de un ZIP sintético.
type ZIPEntry struct {
	Name string
	Data []byte
}

// zipTime es la fecha de los archivos de los ZIP sintéticos: fija, para que el ZIP salga igual
// cada vez.
var zipTime = time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)

// ZIP arma un ZIP con esos archivos, comprimidos y con fecha fija.
func ZIP(entries []ZIPEntry) []byte {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.Name, Method: zip.Deflate, Modified: zipTime}
		file, err := writer.CreateHeader(header)
		if err != nil {
			panic(err)
		}
		if _, err := file.Write(entry.Data); err != nil {
			panic(err)
		}
	}
	if err := writer.Close(); err != nil {
		panic(err)
	}
	return buffer.Bytes()
}

// xmlWriter escribe un XML con sangría, un elemento por renglón, como lo entregan los
// proveedores de timbrado.
type xmlWriter struct {
	buffer bytes.Buffer
	depth  int
}

// attribute es un atributo de un elemento, en el orden en que se escribe.
type attribute struct {
	name  string
	value string
}

// open abre un elemento con sus atributos (los vacíos no se escriben); empty lo cierra en el mismo
// renglón.
func (writer *xmlWriter) open(name string, attributes []attribute, empty bool) {
	writer.buffer.WriteString(strings.Repeat("  ", writer.depth))
	writer.buffer.WriteString("<" + name)
	for _, item := range attributes {
		if item.value == "" {
			continue
		}
		writer.buffer.WriteString(" " + item.name + `="`)
		_ = xml.EscapeText(&writer.buffer, []byte(item.value))
		writer.buffer.WriteString(`"`)
	}
	if empty {
		writer.buffer.WriteString("/>\n")
		return
	}
	writer.buffer.WriteString(">\n")
	writer.depth++
}

// close cierra un elemento abierto con open.
func (writer *xmlWriter) close(name string) {
	writer.depth--
	writer.buffer.WriteString(strings.Repeat("  ", writer.depth) + "</" + name + ">\n")
}

// XML devuelve el comprobante como lo entrega un proveedor de timbrado: el comprobante, sus
// conceptos con impuestos, el complemento de pagos si es un pago y el timbre fiscal.
func (sample CFDI) XML() []byte {
	writer := &xmlWriter{}
	writer.buffer.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	namespace := "http://www.sat.gob.mx/cfd/4"
	if sample.Version == "3.3" {
		namespace = "http://www.sat.gob.mx/cfd/3"
	}
	export := "01"
	if sample.Version == "3.3" {
		export = ""
	}
	writer.open("cfdi:Comprobante", []attribute{
		{"xmlns:cfdi", namespace},
		{"xmlns:xsi", "http://www.w3.org/2001/XMLSchema-instance"},
		{"Version", sample.Version},
		{"Serie", sample.Series},
		{"Folio", sample.Folio},
		{"Fecha", sample.Date},
		{"Sello", "U0lOVEVUSUNPLVNJTi1TRUxMTw=="},
		{"FormaPago", sample.PaymentForm},
		{"NoCertificado", "00000000000000000000"},
		{"Certificado", "U0lOVEVUSUNPLVNJTi1DRVJUSUZJQ0FETw=="},
		{"SubTotal", sample.Subtotal},
		{"Descuento", sample.Discount},
		{"Moneda", sample.Currency},
		{"TipoCambio", sample.ExchangeRate},
		{"Total", sample.Total},
		{"TipoDeComprobante", sample.Kind},
		{"Exportacion", export},
		{"MetodoPago", sample.PaymentMethod},
		{"LugarExpedicion", "64000"},
	}, false)
	writer.open("cfdi:Emisor", []attribute{
		{"Rfc", sample.Issuer.RFC},
		{"Nombre", sample.Issuer.Name},
		{"RegimenFiscal", "612"},
	}, true)
	use := "G03"
	if sample.Kind == "P" {
		use = "CP01"
		if sample.Version == "3.3" {
			use = "P01"
		}
	}
	receiver := []attribute{{"Rfc", sample.Receiver.RFC}, {"Nombre", sample.Receiver.Name}}
	if sample.Version == "4.0" {
		receiver = append(receiver, attribute{"DomicilioFiscalReceptor", "64000"}, attribute{"RegimenFiscalReceptor", "601"})
	}
	receiver = append(receiver, attribute{"UsoCFDI", use})
	writer.open("cfdi:Receptor", receiver, true)
	sample.writeConcepts(writer)
	if sample.Transferred != "" || sample.Withheld != "" {
		writer.open("cfdi:Impuestos", []attribute{
			{"TotalImpuestosRetenidos", sample.Withheld},
			{"TotalImpuestosTrasladados", sample.Transferred},
		}, true)
	}
	if !sample.Unstamped || len(sample.Payments) > 0 {
		writer.open("cfdi:Complemento", nil, false)
		sample.writePayments(writer)
		if !sample.Unstamped {
			writer.open("tfd:TimbreFiscalDigital", []attribute{
				{"xmlns:tfd", "http://www.sat.gob.mx/TimbreFiscalDigital"},
				{"Version", "1.1"},
				{"UUID", sample.UUID},
				{"FechaTimbrado", sample.Date},
				{"RfcProvCertif", "PAC010101ZZ1"},
				{"SelloCFD", "U0lOVEVUSUNPLVNJTi1TRUxMTw=="},
				{"NoCertificadoSAT", "00000000000000000000"},
				{"SelloSAT", "U0lOVEVUSUNPLVNJTi1TRUxMTy1TQVQ="},
			}, true)
		}
		writer.close("cfdi:Complemento")
	}
	if len(sample.Addenda) > 0 {
		writer.open("cfdi:Addenda", nil, false)
		writer.buffer.WriteString(strings.Repeat("  ", writer.depth))
		writer.buffer.WriteString(`<sintetico:Documento xmlns:sintetico="urn:konto:sintetico" Tipo="application/pdf">`)
		writer.buffer.WriteString(base64.StdEncoding.EncodeToString(sample.Addenda))
		writer.buffer.WriteString("</sintetico:Documento>\n")
		writer.close("cfdi:Addenda")
	}
	writer.close("cfdi:Comprobante")
	return writer.buffer.Bytes()
}

// writeConcepts escribe el único concepto del comprobante, con sus impuestos trasladados (que
// repiten los del comprobante: el lector debe tomar los del comprobante, no los del concepto).
func (sample CFDI) writeConcepts(writer *xmlWriter) {
	writer.open("cfdi:Conceptos", nil, false)
	// Un pago lleva el concepto fijo del SAT: «Pago», clave 84111506, unidad ACT y sin impuestos.
	product, unit, object := "80111600", "E48", "02"
	if sample.Kind == "P" {
		product, unit, object = "84111506", "ACT", "01"
	}
	concept := []attribute{
		{"ClaveProdServ", product},
		{"Cantidad", "1"},
		{"ClaveUnidad", unit},
		{"Descripcion", sample.Concept},
		{"ValorUnitario", sample.Subtotal},
		{"Importe", sample.Subtotal},
	}
	if sample.Version == "4.0" {
		concept = append(concept, attribute{"ObjetoImp", object})
	}
	if sample.Transferred == "" {
		writer.open("cfdi:Concepto", concept, true)
		writer.close("cfdi:Conceptos")
		return
	}
	writer.open("cfdi:Concepto", concept, false)
	writer.open("cfdi:Impuestos", nil, false)
	writer.open("cfdi:Traslados", nil, false)
	writer.open("cfdi:Traslado", []attribute{
		{"Base", sample.Subtotal},
		{"Impuesto", "002"},
		{"TipoFactor", "Tasa"},
		{"TasaOCuota", "0.160000"},
		{"Importe", sample.Transferred},
	}, true)
	writer.close("cfdi:Traslados")
	writer.close("cfdi:Impuestos")
	writer.close("cfdi:Concepto")
	writer.close("cfdi:Conceptos")
}

// writePayments escribe el complemento de pagos: 2.0 en CFDI 4.0 y 1.0 en CFDI 3.3.
func (sample CFDI) writePayments(writer *xmlWriter) {
	if len(sample.Payments) == 0 {
		return
	}
	prefix, namespace, version := "pago20", "http://www.sat.gob.mx/Pagos20", "2.0"
	if sample.Version == "3.3" {
		prefix, namespace, version = "pago10", "http://www.sat.gob.mx/Pagos", "1.0"
	}
	writer.open(prefix+":Pagos", []attribute{{"xmlns:" + prefix, namespace}, {"Version", version}}, false)
	for _, payment := range sample.Payments {
		writer.open(prefix+":Pago", []attribute{
			{"FechaPago", payment.Date},
			{"FormaDePagoP", "03"},
			{"MonedaP", payment.Currency},
			{"TipoCambioP", payment.ExchangeRate},
			{"Monto", payment.Amount},
		}, false)
		for _, related := range payment.Related {
			equivalence := "EquivalenciaDR"
			if sample.Version == "3.3" {
				equivalence = "TipoCambioDR"
			}
			writer.open(prefix+":DoctoRelacionado", []attribute{
				{"IdDocumento", related.UUID},
				{"MonedaDR", related.Currency},
				{equivalence, related.Equivalence},
				{"NumParcialidad", related.Installment},
				{"ImpSaldoAnt", related.PreviousBalance},
				{"ImpPagado", related.Paid},
				{"ImpSaldoInsoluto", related.Balance},
			}, true)
		}
		writer.close(prefix + ":Pago")
	}
	writer.close(prefix + ":Pagos")
}

// CFDIFiles son los archivos de testdata/cfdi/: cada CFDI de muestra (<nombre>.xml), el ZIP de
// muestra (lote-noviembre.zip) y dos XML que Konto debe rechazar: uno que no es un CFDI y uno sin
// timbre fiscal.
func CFDIFiles() []ZIPEntry {
	files := []ZIPEntry{}
	for _, sample := range SampleCFDIs() {
		files = append(files, ZIPEntry{Name: sample.Name + ".xml", Data: sample.XML()})
	}
	files = append(files, ZIPEntry{Name: "lote-noviembre.zip", Data: BatchZIP()})
	files = append(files, ZIPEntry{
		Name: "no-es-cfdi.xml",
		Data: []byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<pedido numero="15">` + "\n" + `  <total>580.00</total>` + "\n" + `</pedido>` + "\n"),
	})
	unstamped := SampleCFDI("recibida-pue")
	unstamped.Unstamped = true
	files = append(files, ZIPEntry{Name: "sin-timbre.xml", Data: unstamped.XML()})
	return files
}

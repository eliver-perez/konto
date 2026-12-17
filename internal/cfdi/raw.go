package cfdi

import "encoding/xml"

// Estructuras con la forma del XML del SAT, tal como llegan. Los nombres de los atributos son los
// mismos en CFDI 3.3 y 4.0, y en pagos 1.0 y 2.0, así que una sola estructura lee las dos
// versiones; los espacios de nombres se revisan en document. Los atributos se leen sin espacio de
// nombres y los elementos hijos solo directos: los Impuestos de cada concepto no se confunden con
// los del comprobante.

// rawVoucher es el elemento raíz cfdi:Comprobante.
type rawVoucher struct {
	XMLName       xml.Name
	Version       string          `xml:"Version,attr"`
	Series        string          `xml:"Serie,attr"`
	Folio         string          `xml:"Folio,attr"`
	Date          string          `xml:"Fecha,attr"`
	PaymentForm   string          `xml:"FormaPago,attr"`
	Subtotal      string          `xml:"SubTotal,attr"`
	Discount      string          `xml:"Descuento,attr"`
	Currency      string          `xml:"Moneda,attr"`
	ExchangeRate  string          `xml:"TipoCambio,attr"`
	Total         string          `xml:"Total,attr"`
	Kind          string          `xml:"TipoDeComprobante,attr"`
	PaymentMethod string          `xml:"MetodoPago,attr"`
	Issuer        rawParty        `xml:"Emisor"`
	Receiver      rawParty        `xml:"Receptor"`
	Taxes         *rawTaxes       `xml:"Impuestos"`
	Complements   []rawComplement `xml:"Complemento"`
}

// rawParty es el emisor o el receptor.
type rawParty struct {
	RFC  string `xml:"Rfc,attr"`
	Name string `xml:"Nombre,attr"`
}

// rawTaxes son los totales de impuestos del comprobante.
type rawTaxes struct {
	Transferred string `xml:"TotalImpuestosTrasladados,attr"`
	Withheld    string `xml:"TotalImpuestosRetenidos,attr"`
}

// rawComplement es cfdi:Complemento: el timbre y, en un comprobante de pago, los pagos.
type rawComplement struct {
	Stamps   []rawStamp    `xml:"TimbreFiscalDigital"`
	Payments []rawPayments `xml:"Pagos"`
}

// rawStamp es tfd:TimbreFiscalDigital.
type rawStamp struct {
	XMLName xml.Name
	UUID    string `xml:"UUID,attr"`
}

// rawPayments es pago10:Pagos o pago20:Pagos.
type rawPayments struct {
	XMLName  xml.Name
	Payments []rawPayment `xml:"Pago"`
}

// rawPayment es un pago del complemento.
type rawPayment struct {
	Date         string       `xml:"FechaPago,attr"`
	Currency     string       `xml:"MonedaP,attr"`
	ExchangeRate string       `xml:"TipoCambioP,attr"`
	Amount       string       `xml:"Monto,attr"`
	Related      []rawRelated `xml:"DoctoRelacionado"`
}

// rawRelated es un documento relacionado de un pago: la factura que se salda. La equivalencia se
// llama EquivalenciaDR en pagos 2.0 y TipoCambioDR en pagos 1.0; las dos dicen cuántas unidades de
// la moneda de la factura vale una unidad de la moneda del pago.
type rawRelated struct {
	UUID            string `xml:"IdDocumento,attr"`
	Currency        string `xml:"MonedaDR,attr"`
	Equivalence     string `xml:"EquivalenciaDR,attr"`
	ExchangeRateDR  string `xml:"TipoCambioDR,attr"`
	Installment     string `xml:"NumParcialidad,attr"`
	PreviousBalance string `xml:"ImpSaldoAnt,attr"`
	Paid            string `xml:"ImpPagado,attr"`
	Balance         string `xml:"ImpSaldoInsoluto,attr"`
}

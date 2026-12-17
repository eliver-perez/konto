// Package cfdi lee el XML de un CFDI 4.0 o 3.3 (sección 11): el timbre fiscal (UUID), el
// comprobante, el emisor, el receptor, los impuestos y, en un comprobante de pago, el complemento
// de pagos (1.0 o 2.0). Solo usa encoding/xml de la biblioteca estándar.
//
// No valida el sello ni consulta al SAT (fuera de la versión 1): solo lee lo que dice el archivo
// y rechaza con un mensaje claro lo que no es un CFDI timbrado de ingreso, egreso o pago.
package cfdi

import (
	"bytes"
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Versiones que se leen.
const (
	Version40 = "4.0"
	Version33 = "3.3"
)

// Tipos de comprobante que se leen (sección 7.8).
const (
	KindIncome  = "I"
	KindEgress  = "E"
	KindPayment = "P"
)

// Métodos de pago de una factura.
const (
	MethodPUE = "PUE"
	MethodPPD = "PPD"
)

// Espacios de nombres del SAT.
const (
	namespaceCFDI40   = "http://www.sat.gob.mx/cfd/4"
	namespaceCFDI33   = "http://www.sat.gob.mx/cfd/3"
	namespaceStamp    = "http://www.sat.gob.mx/TimbreFiscalDigital"
	namespacePayments = "http://www.sat.gob.mx/Pagos"
	namespacePays20   = "http://www.sat.gob.mx/Pagos20"
)

// Largos máximos de los textos que se guardan (los del esquema del SAT, con holgura).
const (
	maxNameLength   = 300
	maxSeriesLength = 25
	maxFolioLength  = 40
)

// Patrones de los datos que se validan.
var (
	uuidPattern     = regexp.MustCompile(`^[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}$`)
	rfcPattern      = regexp.MustCompile(`^[A-ZÑ&]{3,4}[0-9]{6}[A-Z0-9]{3}$`)
	currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	formPattern     = regexp.MustCompile(`^[0-9]{2}$`)
)

// Document es lo que Konto lee de un CFDI. Los importes van en centavos de la moneda del
// comprobante; ExchangeRate es su tipo de cambio a pesos («1» en pesos).
type Document struct {
	Version      string
	UUID         string
	Kind         string
	Series       string
	Folio        string
	IssuerRFC    string
	IssuerName   string
	ReceiverRFC  string
	ReceiverName string
	// IssueDate es la fecha del comprobante, AAAA-MM-DD (la hora local de quien lo emitió).
	IssueDate     string
	Currency      string
	ExchangeRate  string
	SubtotalCents int64
	DiscountCents int64
	// TaxesCents son los impuestos trasladados (IVA, IEPS) y WithheldCents los retenidos.
	TaxesCents    int64
	WithheldCents int64
	TotalCents    int64
	// PaymentMethod es PUE o PPD; vacío en un comprobante de pago o si el XML no lo dice.
	PaymentMethod string
	// PaymentForm es la clave de la forma de pago del SAT («03» transferencia), si la trae.
	PaymentForm string
	// Payments son los pagos del complemento, solo en un comprobante de pago.
	Payments []Payment
	// PaymentError, en un comprobante de pago, dice por qué sus importes no cuadran (la
	// equivalencia, un saldo insoluto o el monto contra lo pagado, con la tolerancia de la guía del
	// SAT). Vacío si cuadran. Un complemento con error se guarda, pero no aplica sus importes.
	PaymentError string
}

// Payment es un pago del complemento de pagos.
type Payment struct {
	// Number es el lugar del pago dentro del complemento, desde 1.
	Number int
	// Date es la fecha del pago, AAAA-MM-DD.
	Date     string
	Currency string
	// ExchangeRate es el tipo de cambio del pago a pesos (TipoCambioP): «1» en pesos y vacío si el
	// pago es en otra moneda y el XML no lo trae.
	ExchangeRate string
	AmountCents  int64
	Related      []RelatedDocument
	// amountText es el monto como viene en el XML, para validar con sus decimales.
	amountText string
}

// RelatedDocument es una factura que un pago salda en todo o en parte. Los importes van en la
// moneda de la factura; los que el XML no trae son nil.
type RelatedDocument struct {
	UUID     string
	Currency string
	// Equivalence es cuántas unidades de la moneda de la factura vale una unidad de la moneda del
	// pago (EquivalenciaDR, o TipoCambioDR en pagos 1.0), sin ceros de más: «1» si son la misma
	// moneda y vacío si son distintas y el XML no la trae (entonces el complemento tiene error).
	Equivalence          string
	Installment          *int
	PreviousBalanceCents *int64
	PaidCents            int64
	BalanceCents         *int64
	// paidText y equivalenceText son ImpPagado y la equivalencia como vienen en el XML: la
	// tolerancia de la guía depende de cuántos decimales trae cada uno.
	paidText        string
	equivalenceText string
}

// PaymentSummary devuelve, de un comprobante de pago, la fecha del primer pago, la moneda y la
// suma de lo pagado. Si los pagos vienen en monedas distintas, la suma va en pesos, con el tipo de
// cambio de cada pago.
func (document Document) PaymentSummary() (date string, currency string, amountCents int64) {
	if len(document.Payments) == 0 {
		return "", "", 0
	}
	date, currency = document.Payments[0].Date, document.Payments[0].Currency
	same := true
	for _, payment := range document.Payments {
		if payment.Date < date {
			date = payment.Date
		}
		if payment.Currency != currency {
			same = false
		}
	}
	for _, payment := range document.Payments {
		switch {
		case same:
			amountCents += payment.AmountCents
		case payment.Currency == "MXN":
			amountCents += payment.AmountCents
		default:
			amountCents += convertCents(payment.AmountCents, payment.ExchangeRate)
		}
	}
	if !same {
		currency = "MXN"
	}
	return date, currency, amountCents
}

// Error es un archivo que no se pudo leer como CFDI. Message es para el usuario.
type Error struct {
	Message string
}

// Error devuelve el mensaje.
func (problem *Error) Error() string {
	return problem.Message
}

// fail arma un Error con el mensaje para el usuario.
func fail(format string, arguments ...any) error {
	return &Error{Message: fmt.Sprintf(format, arguments...)}
}

// Mensajes de los errores más comunes.
const (
	messageNotXML      = "El archivo no es un XML."
	messageDamaged     = "El XML está dañado o incompleto."
	messageNotCFDI     = "El XML no es un CFDI: no tiene un comprobante fiscal."
	messageNotStamped  = "El CFDI no está timbrado: le falta el timbre fiscal digital (UUID)."
	messageNotUTF8     = "El XML no está en UTF-8, como pide el SAT."
	messageNoPayments  = "El comprobante de pago no trae el complemento de pagos."
	messageUnsupported = "Konto solo lee CFDI de ingreso, egreso y pago (I, E y P)."
)

// IsXML dice si el contenido parece un XML: lo primero, después de espacios y de la marca de
// orden de bytes, es «<».
func IsXML(data []byte) bool {
	data = bytes.TrimLeft(bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF")), " \t\r\n")
	return len(data) > 0 && data[0] == '<'
}

// Parse lee un CFDI de su XML. Un archivo que no es un CFDI timbrado de ingreso, egreso o pago, o
// que trae un dato mal escrito, devuelve un *Error con el motivo.
func Parse(data []byte) (Document, error) {
	if !IsXML(data) {
		return Document{}, fail(messageNotXML)
	}
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	decoder := xml.NewDecoder(bytes.NewReader(data))
	// Go solo llama a CharsetReader si el XML declara una codificación distinta de UTF-8.
	decoder.CharsetReader = func(string, io.Reader) (io.Reader, error) {
		return nil, errNotUTF8
	}
	var raw rawVoucher
	if err := decoder.Decode(&raw); err != nil {
		if errors.Is(err, errNotUTF8) {
			return Document{}, fail(messageNotUTF8)
		}
		var unexpected xml.UnmarshalError
		if errors.As(err, &unexpected) {
			return Document{}, fail(messageNotCFDI)
		}
		return Document{}, fail(messageDamaged)
	}
	if raw.XMLName.Local != "Comprobante" {
		return Document{}, fail(messageNotCFDI)
	}
	return raw.document()
}

// errNotUTF8 marca un XML declarado en otra codificación.
var errNotUTF8 = errors.New("codificación distinta de UTF-8")

// document valida lo leído y arma el Document.
func (raw rawVoucher) document() (Document, error) {
	var document Document
	switch {
	case raw.XMLName.Space == namespaceCFDI40 && raw.Version == Version40:
		document.Version = Version40
	case raw.XMLName.Space == namespaceCFDI33 && raw.Version == Version33:
		document.Version = Version33
	case raw.XMLName.Space == namespaceCFDI40 || raw.XMLName.Space == namespaceCFDI33:
		return Document{}, fail("La versión del CFDI no coincide con su espacio de nombres (dice «%s»).", clip(raw.Version, 10))
	default:
		return Document{}, fail("Konto lee CFDI 4.0 y 3.3; este XML no es de ninguna de las dos versiones.")
	}

	switch kind := strings.TrimSpace(raw.Kind); kind {
	case KindIncome, KindEgress, KindPayment:
		document.Kind = kind
	case "T":
		return Document{}, fail("Es un CFDI de traslado (T). %s", messageUnsupported)
	case "N":
		return Document{}, fail("Es un CFDI de nómina (N). %s", messageUnsupported)
	default:
		return Document{}, fail(messageUnsupported)
	}

	uuid, err := raw.stampUUID()
	if err != nil {
		return Document{}, err
	}
	document.UUID = uuid

	if document.IssuerRFC, err = rfcOf(raw.Issuer.RFC, "emisor"); err != nil {
		return Document{}, err
	}
	if document.ReceiverRFC, err = rfcOf(raw.Receiver.RFC, "receptor"); err != nil {
		return Document{}, err
	}
	document.IssuerName = clip(strings.TrimSpace(raw.Issuer.Name), maxNameLength)
	document.ReceiverName = clip(strings.TrimSpace(raw.Receiver.Name), maxNameLength)
	document.Series = clip(strings.TrimSpace(raw.Series), maxSeriesLength)
	document.Folio = clip(strings.TrimSpace(raw.Folio), maxFolioLength)

	if document.IssueDate, err = dateOf(raw.Date, "la fecha del comprobante"); err != nil {
		return Document{}, err
	}
	if err := raw.readAmounts(&document); err != nil {
		return Document{}, err
	}
	if form := strings.TrimSpace(raw.PaymentForm); formPattern.MatchString(form) {
		document.PaymentForm = form
	}
	if document.Kind == KindPayment {
		if document.Payments, err = raw.payments(); err != nil {
			return Document{}, err
		}
		document.PaymentError = paymentsError(document.Payments)
		return document, nil
	}
	switch method := strings.TrimSpace(raw.PaymentMethod); method {
	case MethodPUE, MethodPPD, "":
		document.PaymentMethod = method
	default:
		return Document{}, fail("El método de pago «%s» no es PUE ni PPD.", clip(method, 10))
	}
	return document, nil
}

// readAmounts lee la moneda, el tipo de cambio y los importes del comprobante.
func (raw rawVoucher) readAmounts(document *Document) error {
	currency := strings.ToUpper(strings.TrimSpace(raw.Currency))
	if !currencyPattern.MatchString(currency) {
		return fail("La moneda del comprobante no es un código de tres letras.")
	}
	document.Currency = currency
	switch rate := strings.TrimSpace(raw.ExchangeRate); {
	case currency == "MXN" || currency == "XXX":
		document.ExchangeRate = "1"
	case rate == "":
		return fail("El comprobante está en %s y no trae el tipo de cambio.", currency)
	default:
		parsed, ok := parseRate(rate)
		if !ok {
			return fail("El tipo de cambio del comprobante no es válido.")
		}
		document.ExchangeRate = parsed
	}
	var ok bool
	if document.SubtotalCents, ok = parseCents(raw.Subtotal); !ok {
		return fail("El subtotal del comprobante no es un importe válido.")
	}
	if document.TotalCents, ok = parseCents(raw.Total); !ok {
		return fail("El total del comprobante no es un importe válido.")
	}
	if document.DiscountCents, ok = optionalCents(raw.Discount); !ok {
		return fail("El descuento del comprobante no es un importe válido.")
	}
	if raw.Taxes != nil {
		if document.TaxesCents, ok = optionalCents(raw.Taxes.Transferred); !ok {
			return fail("El total de impuestos trasladados no es un importe válido.")
		}
		if document.WithheldCents, ok = optionalCents(raw.Taxes.Withheld); !ok {
			return fail("El total de impuestos retenidos no es un importe válido.")
		}
	}
	amounts := []int64{document.SubtotalCents, document.DiscountCents, document.TaxesCents, document.WithheldCents, document.TotalCents}
	for _, cents := range amounts {
		if !withinLimit(cents, document.ExchangeRate) {
			return fail(messageAmountTooLarge)
		}
	}
	return nil
}

// stampUUID devuelve el UUID del único timbre fiscal digital del comprobante, en mayúsculas.
func (raw rawVoucher) stampUUID() (string, error) {
	var stamps []rawStamp
	for _, complement := range raw.Complements {
		for _, stamp := range complement.Stamps {
			if stamp.XMLName.Space == namespaceStamp {
				stamps = append(stamps, stamp)
			}
		}
	}
	switch len(stamps) {
	case 0:
		return "", fail(messageNotStamped)
	case 1:
	default:
		return "", fail("El CFDI trae más de un timbre fiscal digital.")
	}
	uuid := strings.ToUpper(strings.TrimSpace(stamps[0].UUID))
	if uuid == "" {
		return "", fail(messageNotStamped)
	}
	if !uuidPattern.MatchString(uuid) {
		return "", fail("El UUID del timbre fiscal no tiene el formato del SAT.")
	}
	return uuid, nil
}

// payments lee el complemento de pagos (1.0 en CFDI 3.3, 2.0 en CFDI 4.0).
func (raw rawVoucher) payments() ([]Payment, error) {
	var groups []rawPayments
	for _, complement := range raw.Complements {
		for _, group := range complement.Payments {
			if group.XMLName.Space == namespacePayments || group.XMLName.Space == namespacePays20 {
				groups = append(groups, group)
			}
		}
	}
	var payments []Payment
	for _, group := range groups {
		for _, item := range group.Payments {
			payment, err := item.payment(len(payments) + 1)
			if err != nil {
				return nil, err
			}
			payments = append(payments, payment)
		}
	}
	if len(payments) == 0 {
		return nil, fail(messageNoPayments)
	}
	return payments, nil
}

// payment valida un pago del complemento; number es su lugar, para el mensaje de error.
func (item rawPayment) payment(number int) (Payment, error) {
	var (
		payment Payment
		err     error
		ok      bool
	)
	if payment.Date, err = dateOf(item.Date, fmt.Sprintf("la fecha del pago %d", number)); err != nil {
		return Payment{}, err
	}
	payment.Currency = strings.ToUpper(strings.TrimSpace(item.Currency))
	if !currencyPattern.MatchString(payment.Currency) || payment.Currency == "XXX" {
		return Payment{}, fail("La moneda del pago %d no es válida.", number)
	}
	payment.Number = number
	if payment.Currency == "MXN" {
		payment.ExchangeRate = "1"
	} else if rate := strings.TrimSpace(item.ExchangeRate); rate != "" {
		if payment.ExchangeRate, ok = parseRate(rate); !ok {
			return Payment{}, fail("El tipo de cambio del pago %d no es válido.", number)
		}
	}
	if payment.AmountCents, ok = parseCents(item.Amount); !ok {
		return Payment{}, fail("El monto del pago %d no es un importe válido.", number)
	}
	payment.amountText = strings.TrimSpace(item.Amount)
	// Sin tipo de cambio, el tope se revisa como si fuera en pesos.
	if !withinLimit(payment.AmountCents, cmp.Or(payment.ExchangeRate, "1")) {
		return Payment{}, fail(messageAmountTooLarge)
	}
	for index, docto := range item.Related {
		related, err := docto.related(number, index+1, len(item.Related), payment)
		if err != nil {
			return Payment{}, err
		}
		payment.Related = append(payment.Related, related)
	}
	return payment, nil
}

// related valida un documento relacionado de un pago. En pagos 1.0, ImpPagado puede faltar si el
// pago salda un solo documento en su misma moneda: entonces es el monto del pago.
func (docto rawRelated) related(paymentNumber int, number int, count int, payment Payment) (RelatedDocument, error) {
	var (
		related RelatedDocument
		ok      bool
	)
	related.UUID = strings.ToUpper(strings.TrimSpace(docto.UUID))
	if !uuidPattern.MatchString(related.UUID) {
		return RelatedDocument{}, fail("El documento %d del pago %d no tiene un UUID válido.", number, paymentNumber)
	}
	related.Currency = strings.ToUpper(strings.TrimSpace(docto.Currency))
	if related.Currency == "" {
		related.Currency = payment.Currency
	}
	if !currencyPattern.MatchString(related.Currency) {
		return RelatedDocument{}, fail("La moneda del documento %d del pago %d no es válida.", number, paymentNumber)
	}
	related.equivalenceText = strings.TrimSpace(cmp.Or(docto.Equivalence, docto.ExchangeRateDR))
	switch {
	case related.equivalenceText != "":
		value, ok := parseEquivalence(related.equivalenceText)
		if !ok {
			return RelatedDocument{}, fail("La equivalencia del documento %d del pago %d no es válida.", number, paymentNumber)
		}
		related.Equivalence = value
	case related.Currency == payment.Currency:
		related.Equivalence = "1"
	}
	if text := strings.TrimSpace(docto.Installment); text != "" {
		installment, err := strconv.Atoi(text)
		if err != nil || installment <= 0 || installment > 999 {
			return RelatedDocument{}, fail("La parcialidad del documento %d del pago %d no es válida.", number, paymentNumber)
		}
		related.Installment = &installment
	}
	switch paid := strings.TrimSpace(docto.Paid); {
	case paid != "":
		if related.PaidCents, ok = parseCents(paid); !ok {
			return RelatedDocument{}, fail("El importe pagado del documento %d del pago %d no es válido.", number, paymentNumber)
		}
		related.paidText = paid
	case count == 1 && related.Currency == payment.Currency:
		related.PaidCents = payment.AmountCents
		related.paidText = payment.amountText
	default:
		return RelatedDocument{}, fail("El documento %d del pago %d no dice cuánto se pagó.", number, paymentNumber)
	}
	var err error
	if related.PreviousBalanceCents, err = optionalPointer(docto.PreviousBalance, "el saldo anterior", number, paymentNumber); err != nil {
		return RelatedDocument{}, err
	}
	if related.BalanceCents, err = optionalPointer(docto.Balance, "el saldo insoluto", number, paymentNumber); err != nil {
		return RelatedDocument{}, err
	}
	// Van en la moneda de la factura, sin tipo de cambio a pesos: basta con el tope.
	for _, cents := range []*int64{&related.PaidCents, related.PreviousBalanceCents, related.BalanceCents} {
		if cents != nil && *cents > MaxAmountCents {
			return RelatedDocument{}, fail(messageAmountTooLarge)
		}
	}
	return related, nil
}

// optionalPointer lee un importe opcional de un documento relacionado: nil si no viene.
func optionalPointer(text string, what string, number int, paymentNumber int) (*int64, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	cents, ok := parseCents(text)
	if !ok {
		return nil, fail("%s del documento %d del pago %d no es un importe válido.", capitalize(what), number, paymentNumber)
	}
	return &cents, nil
}

// rfcOf valida el RFC del emisor o del receptor y lo devuelve en mayúsculas.
func rfcOf(text string, party string) (string, error) {
	rfc := strings.ToUpper(strings.TrimSpace(text))
	if rfc == "" {
		return "", fail("Falta el RFC del %s.", party)
	}
	if !rfcPattern.MatchString(rfc) {
		return "", fail("El RFC del %s no tiene el formato del SAT.", party)
	}
	return rfc, nil
}

// dateOf lee una fecha del SAT («2026-11-05T10:30:00», sin zona) y devuelve su día, AAAA-MM-DD.
func dateOf(text string, what string) (string, error) {
	text = strings.TrimSpace(text)
	parsed, err := time.Parse("2006-01-02T15:04:05", text)
	if err != nil {
		// Algunos emisores de pagos 1.0 mandan la fecha sin hora.
		parsed, err = time.Parse(time.DateOnly, text)
	}
	if err != nil {
		return "", fail("%s no es válida.", capitalize(what))
	}
	return parsed.Format(time.DateOnly), nil
}

// clip corta un texto a un número de caracteres, sin partir uno de varios bytes.
func clip(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}

// capitalize pone en mayúscula la primera letra de un texto.
func capitalize(text string) string {
	if text == "" {
		return text
	}
	first, size := utf8.DecodeRuneInString(text)
	return strings.ToUpper(string(first)) + text[size:]
}

// RFC genéricos del SAT: público en general y residentes en el extranjero. No identifican a nadie,
// así que no pueden ser RFC de un espacio.
const (
	GenericRFCPublic  = "XAXX010101000"
	GenericRFCForeign = "XEXX010101000"
)

// NormalizeRFC pone un RFC escrito a mano en mayúsculas, sin espacios ni guiones.
func NormalizeRFC(text string) string {
	text = strings.ToUpper(strings.TrimSpace(text))
	return strings.NewReplacer(" ", "", "-", "").Replace(text)
}

// ValidRFC dice si un RFC (ya normalizado) tiene el formato del SAT: tres letras (persona moral) o
// cuatro (persona física), seis dígitos de la fecha y tres caracteres de homoclave. No revisa el
// dígito verificador.
func ValidRFC(rfc string) bool {
	return rfcPattern.MatchString(rfc)
}

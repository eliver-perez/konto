package cfdi

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

// Validación de los importes de un complemento de pagos, según la guía de llenado del comprobante
// con complemento para recepción de pagos 2.0 del SAT (atributos Monto, EquivalenciaDR,
// ImpSaldoAnt, ImpPagado e ImpSaldoInsoluto). Un complemento que no cuadra no es un error de
// lectura: se guarda con el motivo y no aplica sus importes (D-079).

// equivalencePattern es una EquivalenciaDR: hasta 18 enteros y 10 decimales, como en el esquema.
var equivalencePattern = regexp.MustCompile(`^[0-9]{1,18}(\.[0-9]{1,10})?$`)

// equivalenceDecimals son los decimales con que la guía calcula la tolerancia de una equivalencia
// de 1 cuando el pago mezcla documentos en su moneda y en otra.
const equivalenceDecimals = 10

// paymentDecimals son los decimales de la moneda del pago. Konto guarda los importes en centavos,
// así que trabaja con dos.
const paymentDecimals = 2

// parseEquivalence lee una EquivalenciaDR («17.7331», «0.0563917194») y la devuelve sin ceros de
// más. Debe ser mayor que cero.
func parseEquivalence(text string) (string, bool) {
	if !equivalencePattern.MatchString(text) {
		return "", false
	}
	value, ok := new(big.Rat).SetString(text)
	if !ok || value.Sign() <= 0 {
		return "", false
	}
	written := value.FloatString(equivalenceDecimals)
	written = strings.TrimRight(written, "0")
	return strings.TrimSuffix(written, "."), true
}

// paymentsError revisa los importes de cada pago y devuelve el primer problema, o vacío si todos
// cuadran.
func paymentsError(payments []Payment) string {
	for _, payment := range payments {
		if problem := payment.problem(); problem != "" {
			return problem
		}
	}
	return ""
}

// problem revisa un pago: cada documento con equivalencia válida, lo pagado mayor que cero, el
// saldo insoluto igual al anterior menos lo pagado y el monto suficiente para lo pagado.
func (payment Payment) problem() string {
	mixed := false
	for index, related := range payment.Related {
		number := index + 1
		switch {
		case related.Equivalence == "":
			return fmt.Sprintf("El documento %d del pago %d está en %s y el pago en %s, pero no trae la equivalencia entre las dos monedas.",
				number, payment.Number, related.Currency, payment.Currency)
		case related.Currency == payment.Currency && related.Equivalence != "1":
			return fmt.Sprintf("El documento %d del pago %d está en la moneda del pago: su equivalencia debe ser 1 y es %s.",
				number, payment.Number, related.Equivalence)
		case related.PaidCents <= 0:
			return fmt.Sprintf("El documento %d del pago %d no dice un importe pagado mayor que cero.", number, payment.Number)
		}
		if related.PreviousBalanceCents != nil && related.BalanceCents != nil &&
			*related.BalanceCents != *related.PreviousBalanceCents-related.PaidCents {
			return fmt.Sprintf("En el documento %d del pago %d, el saldo insoluto (%s) no es el saldo anterior (%s) menos lo pagado (%s).",
				number, payment.Number, centsText(*related.BalanceCents), centsText(*related.PreviousBalanceCents), centsText(related.PaidCents))
		}
		if related.PreviousBalanceCents != nil && related.PaidCents > *related.PreviousBalanceCents {
			return fmt.Sprintf("En el documento %d del pago %d se paga más (%s) que el saldo anterior (%s).",
				number, payment.Number, centsText(related.PaidCents), centsText(*related.PreviousBalanceCents))
		}
		if related.Currency != payment.Currency {
			mixed = true
		}
	}
	if !payment.amountCovers(mixed) {
		return fmt.Sprintf("El monto del pago %d (%s %s) no alcanza para lo pagado a sus documentos, convertido con su equivalencia.",
			payment.Number, centsText(payment.AmountCents), payment.Currency)
	}
	return ""
}

// amountCovers dice si el monto del pago cubre lo pagado a sus documentos. En la misma moneda, la
// suma de lo pagado no pasa del monto, sin tolerancia. Si algún documento está en otra moneda, la
// suma de lo pagado convertido a la moneda del pago (pagado / equivalencia), truncada a sus
// decimales, no pasa del monto; o, si pasa, el monto queda entre la suma de los límites inferiores
// y la de los superiores que da la fórmula de la guía.
func (payment Payment) amountCovers(mixed bool) bool {
	amount := big.NewRat(payment.AmountCents, 100)
	if !mixed {
		var paid int64
		for _, related := range payment.Related {
			paid += related.PaidCents
		}
		return paid <= payment.AmountCents
	}
	converted := new(big.Rat)
	lower := new(big.Rat)
	upper := new(big.Rat)
	for _, related := range payment.Related {
		paid := big.NewRat(related.PaidCents, 100)
		equivalence, _ := new(big.Rat).SetString(related.Equivalence)
		converted.Add(converted, new(big.Rat).Quo(paid, equivalence))
		low, high := related.limits(paid, equivalence)
		lower.Add(lower, low)
		upper.Add(upper, high)
	}
	if truncate(converted, paymentDecimals).Cmp(amount) <= 0 {
		return true
	}
	return amount.Cmp(lower) >= 0 && amount.Cmp(upper) <= 0
}

// limits calcula los límites inferior y superior de lo pagado a un documento, convertido a la
// moneda del pago, con la fórmula de la guía:
//
//	inferior = (ImpPagado − 10^−dImp / 2) / (EquivalenciaDR + 10^−dEq / 2) − 0.0000000000000001
//	superior = (ImpPagado + 10^−dImp / 2 − 0.0000000000000001) / (EquivalenciaDR − 10^−dEq / 2)
//
// dImp y dEq son los decimales con que vienen escritos ImpPagado y la equivalencia (10 si la
// equivalencia es 1). El inferior se trunca y el superior se redondea a los decimales del pago.
func (related RelatedDocument) limits(paid *big.Rat, equivalence *big.Rat) (*big.Rat, *big.Rat) {
	paidMargin := halfUnit(decimalsOf(related.paidText))
	equivalenceDigits := decimalsOf(related.equivalenceText)
	if related.Equivalence == "1" {
		equivalenceDigits = equivalenceDecimals
	}
	equivalenceMargin := halfUnit(equivalenceDigits)
	epsilon := big.NewRat(1, 10_000_000_000_000_000)

	low := new(big.Rat).Sub(paid, paidMargin)
	low.Quo(low, new(big.Rat).Add(equivalence, equivalenceMargin))
	low.Sub(low, epsilon)

	high := new(big.Rat).Add(paid, paidMargin)
	high.Sub(high, epsilon)
	divisor := new(big.Rat).Sub(equivalence, equivalenceMargin)
	if divisor.Sign() <= 0 {
		// Una equivalencia de menos de medio dígito no tiene techo: cualquier monto cabe arriba.
		return truncate(low, paymentDecimals), new(big.Rat).SetInt64(MaxAmountCents)
	}
	high.Quo(high, divisor)
	return truncate(low, paymentDecimals), round(high, paymentDecimals)
}

// decimalsOf cuenta los decimales de un número escrito («348000.00» tiene 2; «17» tiene 0).
func decimalsOf(text string) int {
	_, fraction, found := strings.Cut(strings.TrimSpace(text), ".")
	if !found {
		return 0
	}
	return len(fraction)
}

// halfUnit es la mitad de una unidad en el último decimal: 10^−digits / 2.
func halfUnit(digits int) *big.Rat {
	return new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Mul(big.NewInt(2), pow10(digits)))
}

// pow10 es 10 elevado a digits.
func pow10(digits int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits)), nil)
}

// truncate corta una cantidad a unos decimales, hacia abajo si es positiva.
func truncate(value *big.Rat, digits int) *big.Rat {
	scale := pow10(digits)
	scaled := new(big.Rat).Mul(value, new(big.Rat).SetInt(scale))
	whole := new(big.Int).Quo(scaled.Num(), scaled.Denom())
	return new(big.Rat).SetFrac(whole, scale)
}

// round redondea una cantidad positiva a unos decimales, la mitad hacia arriba.
func round(value *big.Rat, digits int) *big.Rat {
	scale := pow10(digits)
	scaled := new(big.Rat).Mul(value, new(big.Rat).SetInt(scale))
	scaled.Add(scaled, big.NewRat(1, 2))
	whole := new(big.Int).Quo(scaled.Num(), scaled.Denom())
	return new(big.Rat).SetFrac(whole, scale)
}

// centsText escribe unos centavos como importe con dos decimales («348000.00»), para los mensajes.
func centsText(cents int64) string {
	return big.NewRat(cents, 100).FloatString(2)
}

// ConvertWithEquivalence pasa lo pagado a una factura (en su moneda) a la moneda del pago:
// pagado / equivalencia, redondeado a centavos. ok es falso si la equivalencia no es válida.
func ConvertWithEquivalence(paidCents int64, equivalence string) (int64, bool) {
	value, ok := new(big.Rat).SetString(equivalence)
	if !ok || value.Sign() <= 0 {
		return 0, false
	}
	return roundCents(new(big.Rat).Quo(big.NewRat(paidCents, 1), value)), true
}

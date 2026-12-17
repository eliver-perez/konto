package cfdi

import (
	"math/big"
	"regexp"
	"strings"
)

// decimalPattern es un importe o un tipo de cambio del XML: dígitos y, opcional, un punto con
// hasta seis decimales (el SAT admite hasta seis en algunos importes).
var decimalPattern = regexp.MustCompile(`^[0-9]{1,15}(\.[0-9]{1,6})?$`)

// ratePattern es un tipo de cambio que cabe en numeric(14,6): hasta ocho enteros y seis decimales.
var ratePattern = regexp.MustCompile(`^[0-9]{1,8}(\.[0-9]{1,6})?$`)

// hundred son los centavos de una unidad.
var hundred = big.NewRat(100, 1)

// MaxAmountCents es el importe más alto que se lee de un CFDI, en centavos: diez mil millones de
// unidades, el mismo tope que el de los movimientos (ledger.MaxAmountCents). Un XML con un importe
// mayor, o que lo pasa al convertirlo a pesos, es un error de ese archivo: así ningún cálculo se
// desborda y el movimiento que se crea desde el CFDI cabe en el tope.
const MaxAmountCents int64 = 1_000_000_000_000

// messageAmountTooLarge es el error de un importe que pasa de MaxAmountCents.
const messageAmountTooLarge = "El CFDI trae un importe demasiado grande: Konto acepta hasta 10,000,000,000.00, también convertido a pesos."

// withinLimit dice si unos centavos, y lo que valen en pesos con el tipo de cambio, no pasan de
// MaxAmountCents. Calcula con fracciones exactas, sin riesgo de desbordar.
func withinLimit(cents int64, rate string) bool {
	if cents > MaxAmountCents {
		return false
	}
	value, ok := new(big.Rat).SetString(rate)
	if !ok {
		return false
	}
	value.Mul(value, big.NewRat(cents, 1))
	return value.Cmp(new(big.Rat).SetInt64(MaxAmountCents)) <= 0
}

// parseCents convierte un importe del XML («1160.00», «1160», «0.125») a centavos, redondeando la
// mitad hacia arriba. No usa flotantes: el texto se lee como fracción exacta. Un importe vacío o
// mal escrito es un error.
func parseCents(text string) (int64, bool) {
	text = strings.TrimSpace(text)
	if !decimalPattern.MatchString(text) {
		return 0, false
	}
	value, ok := new(big.Rat).SetString(text)
	if !ok {
		return 0, false
	}
	return roundCents(value.Mul(value, hundred)), true
}

// optionalCents es parseCents para un importe que puede faltar: vacío es cero.
func optionalCents(text string) (int64, bool) {
	if strings.TrimSpace(text) == "" {
		return 0, true
	}
	return parseCents(text)
}

// roundCents redondea una cantidad de centavos (fracción no negativa) a entero, la mitad hacia
// arriba.
func roundCents(cents *big.Rat) int64 {
	half := new(big.Rat).Add(cents, big.NewRat(1, 2))
	return new(big.Int).Quo(half.Num(), half.Denom()).Int64()
}

// parseRate lee un tipo de cambio («17.250000», «1») y lo devuelve como texto decimal sin ceros de
// más («17.25», «1»). Debe ser mayor que cero.
func parseRate(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if !ratePattern.MatchString(text) {
		return "", false
	}
	value, ok := new(big.Rat).SetString(text)
	if !ok || value.Sign() <= 0 {
		return "", false
	}
	return rateText(value), true
}

// rateText escribe un tipo de cambio con seis decimales como máximo y sin ceros a la derecha.
func rateText(value *big.Rat) string {
	text := value.FloatString(6)
	text = strings.TrimRight(text, "0")
	return strings.TrimSuffix(text, ".")
}

// convertCents multiplica unos centavos por un tipo de cambio y redondea: el importe en pesos de un
// importe en otra moneda. Solo recibe importes que ya pasaron por withinLimit.
func convertCents(cents int64, rate string) int64 {
	value, ok := new(big.Rat).SetString(rate)
	if !ok {
		return cents
	}
	return roundCents(value.Mul(value, big.NewRat(cents, 1)))
}

package ledger

// Orígenes del pago mínimo y del pago para no generar intereses de un periodo de tarjeta
// (D-062). Se guardan en card_periods; un monto confirmado (manual o statement) nunca vuelve a
// estimado.
const (
	// PaymentEstimated es un monto que calcula Konto porque falta el del estado de cuenta.
	PaymentEstimated = "estimated"
	// PaymentManual es un monto que capturó o corrigió el usuario.
	PaymentManual = "manual"
	// PaymentStatement es un monto leído del estado de cuenta importado.
	PaymentStatement = "statement"
)

// Porcentajes de la estimación del pago mínimo, en puntos base (1 % = 100), tomados de la regla
// de Banco de México para el pago mínimo de las tarjetas de crédito (D-062).
const (
	// minimumBalanceBasisPoints es el 1.5 % del saldo revolvente al corte.
	minimumBalanceBasisPoints = 150
	// minimumLimitBasisPoints es el 1.25 % del límite de crédito.
	minimumLimitBasisPoints = 125
)

// roundUpToUnit redondea un importe en centavos hacia arriba, a la unidad completa de la moneda
// (al peso). Un importe de cero o menos es cero: no hay nada que pagar.
func roundUpToUnit(cents int64) int64 {
	if cents <= 0 {
		return 0
	}
	return (cents + 99) / 100 * 100
}

// percentRoundedUp calcula basisPoints puntos base de un importe en centavos, redondeando hacia
// arriba al centavo. Un importe de cero o menos da cero.
func percentRoundedUp(cents int64, basisPoints int64) int64 {
	if cents <= 0 {
		return 0
	}
	return (cents*basisPoints + 9999) / 10000
}

// estimateNoInterestPayment estima el pago para no generar intereses de un periodo cortado: el
// saldo al corte del estado de cuenta, si se capturó, o la deuda al corte calculada con Konto sin
// las mensualidades de MSI futuras (debtEstimate). Se redondea hacia arriba al peso para no
// invitar a pagar de menos (D-062).
func estimateNoInterestPayment(statementBalance *int64, debtEstimate int64) int64 {
	if statementBalance != nil {
		return roundUpToUnit(*statementBalance)
	}
	return roundUpToUnit(debtEstimate)
}

// estimateMinimumPayment estima el pago mínimo de un periodo con la regla de Banco de México: el
// mayor entre el 1.5 % del saldo revolvente (sin intereses, comisiones ni mensualidades de MSI)
// más los intereses, las comisiones y las mensualidades del corte, y el 1.25 % del límite de
// crédito. Nunca pasa del pago para no generar intereses y se redondea hacia arriba al peso
// (D-062). Los intereses y comisiones que no se capturaron cuentan como cero.
func estimateMinimumPayment(noInterest int64, installments int64, interest *int64, fees *int64, creditLimit *int64) int64 {
	if noInterest <= 0 {
		return 0
	}
	var charges int64
	if interest != nil {
		charges += *interest
	}
	if fees != nil {
		charges += *fees
	}
	revolving := max(noInterest-installments-charges, 0)
	minimum := percentRoundedUp(revolving, minimumBalanceBasisPoints) + charges + installments
	if creditLimit != nil {
		minimum = max(minimum, percentRoundedUp(*creditLimit, minimumLimitBasisPoints))
	}
	return min(roundUpToUnit(minimum), noInterest)
}

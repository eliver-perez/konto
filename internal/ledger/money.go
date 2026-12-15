package ledger

import "fmt"

// baseAmountJoin es el LATERAL que busca el tipo de cambio manual con el que un movimiento de
// una cuenta en otra moneda se pasa a la moneda base del espacio (sección 8.3): el último
// registrado hasta la fecha del movimiento o, si no hay ninguno antes, el primero después.
// Espera los alias t (transactions) y a (accounts); baseParam es el parámetro de la consulta
// con la moneda base (por ejemplo "$2"). Va junto con baseAmount.
func baseAmountJoin(baseParam string) string {
	return fmt.Sprintf(`
		LEFT JOIN LATERAL (
			SELECT r.rate
			FROM exchange_rates r
			WHERE r.space_id = t.space_id
			  AND r.currency = a.currency
			ORDER BY
				r.rate_date <= t.date DESC,
				CASE WHEN r.rate_date <= t.date THEN r.rate_date END DESC,
				r.rate_date
			LIMIT 1
		) base_rate
			ON a.currency <> %[1]s
			AND t.original_currency IS DISTINCT FROM %[1]s`, baseParam)
}

// baseAmount es la expresión del importe de un movimiento en la moneda base del espacio, en
// centavos y sin signo: el de la cuenta si está en la moneda base; el original si la operación
// fue en la moneda base (el tipo de cambio del propio movimiento); si no, el de la cuenta por
// el tipo de cambio manual de baseAmountJoin. Es nulo si no hay con qué convertirlo: los
// reportes lo dejan fuera y avisan cuántos quedaron sin convertir.
func baseAmount(baseParam string) string {
	return fmt.Sprintf(`
		CASE
			WHEN a.currency = %[1]s THEN t.amount_cents
			WHEN t.original_currency = %[1]s THEN t.original_amount_cents
			ELSE round(t.amount_cents * base_rate.rate)::bigint
		END`, baseParam)
}

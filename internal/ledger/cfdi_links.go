package ledger

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/cfdi"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Ligas entre facturas y movimientos (D-079, pasos 1 a 4 del prompt de la etapa 8): una factura se
// paga con uno o varios movimientos y un movimiento paga una o varias facturas. Cada liga dice lo
// aplicado a la factura (en su moneda) y lo que toma del movimiento (en la moneda de su cuenta).
// Nunca se aplica más que el saldo de la factura ni más que lo libre del movimiento. Las ligas de
// un complemento de pago las respalda cada documento relacionado de un pago, con su equivalencia.

// linkScope dice de qué lado se leen las ligas.
type linkScope int

// Lados desde los que se leen las ligas: las de una factura, las de los pagos de un complemento y
// las de un movimiento.
const (
	linksOfInvoice linkScope = iota
	linksOfComplement
	linksOfTransaction
)

// cfdiLinks lee las ligas de una factura, de un complemento o de un movimiento, en orden de fecha
// del movimiento.
func cfdiLinks(ctx context.Context, tx pgx.Tx, spaceID string, scope linkScope, id string) ([]CFDILinkView, error) {
	var condition string
	switch scope {
	case linksOfInvoice:
		condition = `l.document_id = $2`
	case linksOfComplement:
		condition = `p.payment_document_id = $2`
	default:
		condition = `l.transaction_id = $2`
	}
	query := `
		SELECT
			l.id,
			l.source,
			l.document_id,
			coalesce(d.uuid, p.related_uuid),
			coalesce(nullif(concat_ws('-', nullif(d.series, ''), nullif(d.folio, '')), ''), ''),
			coalesce(d.currency, p.currency),
			coalesce(CASE WHEN d.direction = 'issued' THEN d.receiver_name ELSE d.issuer_name END, ''),
			t.id,
			to_char(t.date, 'YYYY-MM-DD'),
			t.description,
			t.direction,
			t.type,
			t.amount_cents,
			a.name,
			a.currency,
			t.amount_cents - (
				SELECT coalesce(sum(x.transaction_cents), 0)
				FROM cfdi_links x
				WHERE x.transaction_id = t.id
			)::bigint,
			l.applied_cents,
			l.transaction_cents,
			trim_scale(l.equivalence)::text,
			p.payment_document_id,
			payment.uuid,
			p.payment_number
		FROM cfdi_links l
		JOIN transactions t
			ON t.id = l.transaction_id
		JOIN accounts a
			ON a.id = t.account_id
		LEFT JOIN cfdi_documents d
			ON d.id = l.document_id
		LEFT JOIN cfdi_payments p
			ON p.id = l.payment_line_id
		LEFT JOIN cfdi_documents payment
			ON payment.id = p.payment_document_id
		WHERE l.space_id = $1
		  AND ` + condition + `
		ORDER BY
			t.date,
			p.payment_number NULLS FIRST,
			p.position NULLS FIRST,
			l.created_at,
			l.id`
	rows, err := tx.Query(ctx, query, spaceID, id)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer las ligas del CFDI: %w", err)
	}
	links, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CFDILinkView, error) {
		var link CFDILinkView
		movement := &link.Transaction
		err := row.Scan(&link.ID, &link.Source, &link.DocumentID, &link.DocumentUUID, &link.DocumentLabel,
			&link.DocumentCurrency, &link.Counterpart,
			&movement.ID, &movement.Date, &movement.Description, &movement.Direction, &movement.Type,
			&movement.AmountCents, &movement.AccountName, &movement.AccountCurrency, &movement.FreeCents,
			&link.AppliedCents, &link.TransactionCents, &link.Equivalence,
			&link.PaymentDocumentID, &link.PaymentUUID, &link.PaymentNumber)
		return link, err
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer una liga del CFDI: %w", err)
	}
	return links, nil
}

// TransactionCFDI son las facturas ligadas a un movimiento y lo que le queda sin factura, en la
// moneda de su cuenta (paso 5 del prompt de la etapa 8).
type TransactionCFDI struct {
	Links           []CFDILinkView `json:"links"`
	AssignedCents   int64          `json:"assigned_cents"`
	UnassignedCents int64          `json:"unassigned_cents"`
}

// transactionCFDI lee las ligas de un movimiento para su detalle. Nil si no tiene.
func transactionCFDI(ctx context.Context, tx pgx.Tx, spaceID string, item Transaction) (*TransactionCFDI, error) {
	links, err := cfdiLinks(ctx, tx, spaceID, linksOfTransaction, item.ID)
	if err != nil || len(links) == 0 {
		return nil, err
	}
	view := &TransactionCFDI{Links: links}
	for _, link := range links {
		view.AssignedCents += link.TransactionCents
	}
	view.UnassignedCents = max(item.AmountCents-view.AssignedCents, 0)
	return view, nil
}

// transactionTaken suma lo que un movimiento ya aplica a facturas, en la moneda de su cuenta.
func transactionTaken(ctx context.Context, tx pgx.Tx, transactionID string) (int64, error) {
	const query = `
		SELECT coalesce(sum(transaction_cents), 0)::bigint
		FROM cfdi_links
		WHERE transaction_id = $1`
	var taken int64
	if err := tx.QueryRow(ctx, query, transactionID).Scan(&taken); err != nil {
		return 0, fmt.Errorf("finanzas: no se pudo leer lo aplicado del movimiento: %w", err)
	}
	return taken, nil
}

// cfdiStatusChange es un CFDI cuyo estado cambió al recalcularlo.
type cfdiStatusChange struct {
	ID     string
	Before string
	After  string
}

// refreshCFDI recalcula el estado de unos CFDI con konto_cfdi_refresh (los ignorados no cambian) y
// devuelve los que cambiaron.
func refreshCFDI(ctx context.Context, tx pgx.Tx, ids []string) ([]cfdiStatusChange, error) {
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(ids) == 0 {
		return nil, nil
	}
	read := func() (map[string]string, error) {
		const query = `
			SELECT
				id::text,
				status
			FROM cfdi_documents
			WHERE id = ANY ($1::uuid[])`
		rows, err := tx.Query(ctx, query, ids)
		if err != nil {
			return nil, err
		}
		statuses := map[string]string{}
		for rows.Next() {
			var id, status string
			if err := rows.Scan(&id, &status); err != nil {
				rows.Close()
				return nil, err
			}
			statuses[id] = status
		}
		return statuses, rows.Err()
	}
	before, err := read()
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer el estado de los CFDI: %w", err)
	}
	if _, err := tx.Exec(ctx, `SELECT konto_cfdi_refresh($1::uuid[])`, ids); err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo recalcular el estado de los CFDI: %w", err)
	}
	after, err := read()
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer el estado de los CFDI: %w", err)
	}
	var changes []cfdiStatusChange
	for _, id := range ids {
		if before[id] != after[id] {
			changes = append(changes, cfdiStatusChange{ID: id, Before: before[id], After: after[id]})
		}
	}
	return changes, nil
}

// recordStatusChanges anota en la bitácora los CFDI que cambiaron de estado sin que la acción los
// tocara directamente (los de skip ya los anota la acción).
func recordStatusChanges(ctx context.Context, tx pgx.Tx, access spaces.Access, changes []cfdiStatusChange, skip ...string) error {
	for _, change := range changes {
		if slices.Contains(skip, change.ID) {
			continue
		}
		if err := record(ctx, tx, access, audit.ActionCFDIStatusChanged, audit.EntityCFDI, change.ID,
			map[string]any{"status": change.Before}, map[string]any{"status": change.After}); err != nil {
			return err
		}
	}
	return nil
}

// statusAfter devuelve el estado con que quedó un CFDI después de recalcular, o el que tenía.
func statusAfter(changes []cfdiStatusChange, id string, current string) string {
	for _, change := range changes {
		if change.ID == id {
			return change.After
		}
	}
	return current
}

// checkInvoiceLinkable revisa que una factura se pueda ligar a mano: es de ingreso o egreso, tiene
// sentido y no está ignorada.
func checkInvoiceLinkable(current CFDIDocument) error {
	switch {
	case current.Kind == cfdi.KindPayment:
		return &platform.ConflictError{Message: "Un complemento de pago se liga por cada uno de sus pagos."}
	case current.Direction == nil:
		return &platform.ConflictError{Message: conflictNoDirection}
	case current.Status == CFDIIgnored:
		return &platform.ConflictError{Message: conflictIgnored}
	}
	return nil
}

// linkMovement lee el movimiento de una liga y revisa que sirva: del espacio, vivo, gasto, ingreso o
// devolución, y del tipo que le toca al CFDI (expected). Los problemas van al campo field. Sin
// bloqueo: la seguridad por fila no deja al Editor bloquear un movimiento ajeno; el disparador de
// la liga (migración 0012) revisa otra vez, con bloqueo, que siga vivo.
func linkMovement(ctx context.Context, tx pgx.Tx, spaceID string, transactionID string, expected string, field string, problems *problems) (Transaction, error) {
	item, err := findTransaction(ctx, tx, spaceID, transactionID, false)
	switch {
	case errors.Is(err, platform.ErrNotFound):
		problems.add(field, "Elige un movimiento del espacio.")
	case err != nil:
		return Transaction{}, err
	case item.DeletedAt != nil:
		problems.add(field, "Ese movimiento está borrado.")
	case !identifiable(item):
		problems.add(field, "Un CFDI se liga con un gasto, un ingreso o una devolución.")
	case item.Direction != directionOf(expected):
		problems.add(field, fmt.Sprintf("Este CFDI va con un %s: el movimiento debe ser de dinero que %s.",
			cfdiTypeName(expected), directionVerb(directionOf(expected))))
	}
	return item, nil
}

// linkRate es la equivalencia que Konto propone entre la moneda de una factura y la de la cuenta de
// un movimiento: cuántas unidades de la factura vale una del movimiento. Es 1 en la misma moneda,
// la del movimiento si se capturó en la moneda de la factura (importe original) y, en una cuenta en
// pesos, la inversa del tipo de cambio de la factura. Nil si no se sabe: entonces quien liga
// escribe los dos importes.
func linkRate(item CFDIDocument, movement Transaction) *big.Rat {
	switch {
	case item.Currency == movement.AccountCurrency:
		return big.NewRat(1, 1)
	case movement.OriginalCurrency != nil && *movement.OriginalCurrency == item.Currency && movement.OriginalAmountCents != nil:
		return big.NewRat(*movement.OriginalAmountCents, movement.AmountCents)
	case movement.AccountCurrency == "MXN":
		rate, ok := new(big.Rat).SetString(item.ExchangeRate)
		if !ok || rate.Sign() <= 0 {
			return nil
		}
		return rate.Inv(rate)
	}
	return nil
}

// roundRat redondea una cantidad no negativa a entero, la mitad hacia arriba.
func roundRat(value *big.Rat) int64 {
	half := new(big.Rat).Add(value, big.NewRat(1, 2))
	return new(big.Int).Quo(half.Num(), half.Denom()).Int64()
}

// equivalenceText es lo aplicado entre lo tomado, con diez decimales, como se guarda en la liga.
// Si lo tomado es cero (un pago repartido en un movimiento menor), usa la equivalencia del pago.
func equivalenceText(applied int64, taken int64, fallback string) string {
	if taken <= 0 || applied <= 0 {
		if fallback == "" {
			return "1"
		}
		return fallback
	}
	return big.NewRat(applied, taken).FloatString(10)
}

// manualLink es una liga manual que ya existe entre una factura y un movimiento.
type manualLink struct {
	ID      string
	Applied int64
	Taken   int64
}

// manualLinkOf lee la liga manual entre una factura y un movimiento, si la hay.
func manualLinkOf(ctx context.Context, tx pgx.Tx, documentID string, transactionID string) (*manualLink, error) {
	if !db.IsUUID(transactionID) {
		return nil, nil
	}
	const query = `
		SELECT
			id::text,
			applied_cents,
			transaction_cents
		FROM cfdi_links
		WHERE document_id = $1
		  AND transaction_id = $2
		  AND source = 'manual'`
	var link manualLink
	err := tx.QueryRow(ctx, query, documentID, transactionID).Scan(&link.ID, &link.Applied, &link.Taken)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer la liga: %w", err)
	}
	return &link, nil
}

// linkAmounts son lo aplicado a la factura y lo que se toma del movimiento en una liga manual.
type linkAmounts struct {
	Applied int64
	Taken   int64
}

// proposeAmounts propone el reparto de una liga manual cuando falta alguno de los importes: con la
// equivalencia de linkRate, lo más que cabe en el saldo de la factura y en lo libre del movimiento.
// Sin equivalencia, pide los dos importes. Los problemas van a los campos con el prefijo dado.
func proposeAmounts(applied *int64, taken *int64, balance int64, free int64, rate *big.Rat, prefix string, problems *problems) linkAmounts {
	var amounts linkAmounts
	switch {
	case applied != nil && taken != nil:
		amounts = linkAmounts{Applied: *applied, Taken: *taken}
	case rate == nil:
		problems.add(prefix+"applied_cents", "La factura y el movimiento están en monedas distintas: escribe cuánto se aplica a la factura y cuánto se toma del movimiento.")
		return amounts
	case applied != nil:
		amounts = linkAmounts{Applied: *applied, Taken: roundRat(new(big.Rat).Quo(big.NewRat(*applied, 1), rate))}
	case taken != nil:
		amounts = linkAmounts{Applied: roundRat(new(big.Rat).Mul(big.NewRat(*taken, 1), rate)), Taken: *taken}
	default:
		fits := roundRat(new(big.Rat).Mul(big.NewRat(free, 1), rate))
		if fits >= balance {
			amounts = linkAmounts{Applied: balance, Taken: min(free, max(roundRat(new(big.Rat).Quo(big.NewRat(balance, 1), rate)), 1))}
		} else {
			amounts = linkAmounts{Applied: fits, Taken: free}
		}
	}
	return amounts
}

// checkAmounts revisa una liga manual: lo aplicado entre cero y el saldo de la factura y lo tomado
// entre cero y lo libre del movimiento.
func checkAmounts(amounts linkAmounts, balance int64, free int64, currency string, accountCurrency string, prefix string, problems *problems) {
	switch {
	case amounts.Applied <= 0:
		problems.add(prefix+"applied_cents", "Lo aplicado a la factura debe ser mayor que cero.")
	case amounts.Applied > balance:
		problems.add(prefix+"applied_cents", fmt.Sprintf("A la factura solo le faltan %s %s.", centsText(balance), currency))
	}
	switch {
	case amounts.Taken <= 0:
		problems.add(prefix+"transaction_cents", "Lo que se toma del movimiento debe ser mayor que cero.")
	case amounts.Taken > free:
		problems.add(prefix+"transaction_cents", fmt.Sprintf("Del movimiento solo quedan %s %s sin factura.", centsText(free), accountCurrency))
	}
}

// saveManualLink guarda una liga manual entre una factura y un movimiento ya revisados, o corrige
// la que ya tenían, y lo anota en la bitácora. No recalcula el estado: lo hace quien llama.
func saveManualLink(ctx context.Context, tx pgx.Tx, access spaces.Access, current CFDIDocument, movement Transaction, existing *manualLink, amounts linkAmounts) error {
	equivalence := equivalenceText(amounts.Applied, amounts.Taken, "1")
	after := map[string]any{
		"transaction_id":    movement.ID,
		"applied_cents":     amounts.Applied,
		"transaction_cents": amounts.Taken,
	}
	if existing != nil {
		const update = `
			UPDATE cfdi_links
			SET
				applied_cents = $2,
				transaction_cents = $3,
				equivalence = $4::numeric
			WHERE id = $1`
		if _, err := tx.Exec(ctx, update, existing.ID, amounts.Applied, amounts.Taken, equivalence); err != nil {
			return fmt.Errorf("finanzas: no se pudo corregir la liga: %w", err)
		}
		before := map[string]any{
			"transaction_id":    movement.ID,
			"applied_cents":     existing.Applied,
			"transaction_cents": existing.Taken,
		}
		return record(ctx, tx, access, audit.ActionCFDILinked, audit.EntityCFDI, current.ID, before, after)
	}
	const insert = `
		INSERT INTO cfdi_links (
			client_id,
			space_id,
			document_id,
			transaction_id,
			applied_cents,
			transaction_cents,
			equivalence,
			source
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, 'manual')`
	_, err := tx.Exec(ctx, insert, access.Caller.Identity.ClientID, access.Space.ID, current.ID, movement.ID,
		amounts.Applied, amounts.Taken, equivalence)
	if err := linkError(err); err != nil {
		return err
	}
	return record(ctx, tx, access, audit.ActionCFDILinked, audit.EntityCFDI, current.ID,
		map[string]any{"status": current.Status}, after)
}

// stateLinkCFDI es el código de error del disparador que revisa el movimiento de una liga
// (konto_check_cfdi_link, migración 0012).
const stateLinkCFDI = "KT012"

// linkError traduce el error al guardar una liga: el movimiento que se borró a la vez es un
// conflicto.
func linkError(err error) error {
	switch {
	case err == nil:
		return nil
	case db.ErrorCode(err) == stateLinkCFDI:
		return &platform.ConflictError{Message: db.ErrorMessage(err)}
	case db.IsUniqueViolation(err, "cfdi_links_payment_line_unique"):
		return &platform.ConflictError{Message: "Ese pago ya está ligado a un movimiento."}
	default:
		return fmt.Errorf("finanzas: no se pudo guardar la liga: %w", err)
	}
}

// linkInvoice liga a mano una factura con un movimiento (o corrige su liga): con los importes
// dados o, si faltan, los que propone Konto. Recalcula el estado de la factura.
func linkInvoice(ctx context.Context, tx pgx.Tx, access spaces.Access, current CFDIDocument, input CFDILinkInput) error {
	if err := checkInvoiceLinkable(current); err != nil {
		return err
	}
	problems := newProblems()
	movement, err := linkMovement(ctx, tx, access.Space.ID, input.TransactionID, expectedCFDIType(current), "transaction_id", problems)
	if err != nil {
		return err
	}
	if err := problems.err(); err != nil {
		return err
	}
	existing, err := manualLinkOf(ctx, tx, current.ID, movement.ID)
	if err != nil {
		return err
	}
	taken, err := transactionTaken(ctx, tx, movement.ID)
	if err != nil {
		return err
	}
	balance := max(current.TotalCents-current.AppliedCents, 0)
	free := movement.AmountCents - taken
	if existing != nil {
		balance = max(current.TotalCents-(current.AppliedCents-existing.Applied), 0)
		free += existing.Taken
	}
	switch {
	case balance <= 0:
		return &platform.ConflictError{Message: "La factura ya está cubierta: no le falta nada por aplicar."}
	case free <= 0:
		return &platform.ConflictError{Message: "Todo el importe del movimiento ya está aplicado a otras facturas."}
	}
	amounts := proposeAmounts(input.AppliedCents, input.TransactionCents, balance, free, linkRate(current, movement), "", problems)
	if err := problems.err(); err != nil {
		return err
	}
	checkAmounts(amounts, balance, free, current.Currency, movement.AccountCurrency, "", problems)
	if err := problems.err(); err != nil {
		return err
	}
	if err := saveManualLink(ctx, tx, access, current, movement, existing, amounts); err != nil {
		return err
	}
	_, err = refreshCFDI(ctx, tx, []string{current.ID})
	return err
}

// paymentLine es un documento relacionado de un pago, con lo necesario para ligarlo.
type paymentLine struct {
	ID          string
	DocumentID  *string
	Paid        int64
	Equivalence *string
}

// paymentLinesOf lee los documentos relacionados con algo pagado de un pago de un complemento, en
// su orden.
func paymentLinesOf(ctx context.Context, tx pgx.Tx, documentID string, number int) ([]paymentLine, error) {
	const query = `
		SELECT
			id::text,
			related_document_id::text,
			paid_cents,
			trim_scale(equivalence)::text
		FROM cfdi_payments
		WHERE payment_document_id = $1
		  AND payment_number = $2
		  AND paid_cents > 0
		ORDER BY position`
	rows, err := tx.Query(ctx, query, documentID, number)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los documentos del pago: %w", err)
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (paymentLine, error) {
		var line paymentLine
		err := row.Scan(&line.ID, &line.DocumentID, &line.Paid, &line.Equivalence)
		return line, err
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los documentos del pago: %w", err)
	}
	return lines, nil
}

// pickPaymentGroup elige el pago de un complemento que se liga: el número pedido o, con cero, el
// primero que se puede ligar y no está ligado.
func pickPaymentGroup(ctx context.Context, tx pgx.Tx, current CFDIDocument, number int, field string, problems *problems) (CFDIPaymentGroup, bool, error) {
	groups, err := cfdiPaymentGroupsOf(ctx, tx, current)
	if err != nil {
		return CFDIPaymentGroup{}, false, err
	}
	linked, err := linkedPaymentNumbers(ctx, tx, current.ID)
	if err != nil {
		return CFDIPaymentGroup{}, false, err
	}
	for _, group := range groups {
		if number == 0 && group.Linkable && !slices.Contains(linked, group.Number) {
			return group, slices.Contains(linked, group.Number), nil
		}
		if number != 0 && group.Number == number {
			return group, slices.Contains(linked, group.Number), nil
		}
	}
	if number == 0 {
		return CFDIPaymentGroup{}, false, &platform.ConflictError{Message: "El complemento no tiene pagos por ligar."}
	}
	problems.add(field, "El complemento no tiene ese pago.")
	return CFDIPaymentGroup{}, false, nil
}

// linkedPaymentNumbers son los pagos de un complemento que ya tienen movimiento.
func linkedPaymentNumbers(ctx context.Context, tx pgx.Tx, documentID string) ([]int, error) {
	const query = `
		SELECT DISTINCT p.payment_number
		FROM cfdi_payments p
		JOIN cfdi_links l
			ON l.payment_line_id = p.id
		WHERE p.payment_document_id = $1`
	rows, err := tx.Query(ctx, query, documentID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los pagos ligados: %w", err)
	}
	numbers, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los pagos ligados: %w", err)
	}
	return numbers, nil
}

// checkComplementLinkable revisa que un complemento pueda ligar sus pagos: tiene sentido, no está
// ignorado y sus importes cuadran.
func checkComplementLinkable(current CFDIDocument) error {
	switch {
	case current.Direction == nil:
		return &platform.ConflictError{Message: conflictNoDirection}
	case current.Status == CFDIIgnored:
		return &platform.ConflictError{Message: conflictIgnored}
	case current.PaymentError != nil:
		return &platform.ConflictError{Message: "Los importes del complemento no cuadran: no se liga. " + *current.PaymentError}
	}
	return nil
}

// paymentConversion pasa lo pagado de un pago (en su moneda) a la moneda de la cuenta del
// movimiento: igual si es la misma moneda; con el tipo de cambio del movimiento si se capturó en la
// moneda del pago; o, en una cuenta en pesos, con el TipoCambioP del pago. Devuelve la conversión y
// un aviso con la diferencia contra el importe del movimiento, si la hay.
func paymentConversion(group CFDIPaymentGroup, movement Transaction) (*big.Rat, string, error) {
	switch {
	case group.Currency == movement.AccountCurrency:
		return big.NewRat(1, 1), "", nil
	case movement.OriginalCurrency != nil && *movement.OriginalCurrency == group.Currency && movement.OriginalAmountCents != nil:
		rate := big.NewRat(movement.AmountCents, *movement.OriginalAmountCents)
		notice := ""
		if *movement.OriginalAmountCents != group.AmountCents {
			converted := roundRat(new(big.Rat).Mul(big.NewRat(group.AmountCents, 1), rate))
			notice = fmt.Sprintf("El pago es de %s %s y el movimiento de %s %s: con el tipo de cambio del movimiento, el pago son %s %s (diferencia de %s %s).",
				centsText(group.AmountCents), group.Currency, centsText(*movement.OriginalAmountCents), group.Currency,
				centsText(converted), movement.AccountCurrency, centsText(abs64(converted-movement.AmountCents)), movement.AccountCurrency)
		}
		return rate, notice, nil
	case movement.AccountCurrency == "MXN" && group.ExchangeRate != nil:
		rate, ok := new(big.Rat).SetString(*group.ExchangeRate)
		if !ok || rate.Sign() <= 0 {
			break
		}
		converted := roundRat(new(big.Rat).Mul(big.NewRat(group.AmountCents, 1), rate))
		notice := ""
		if converted != movement.AmountCents {
			notice = fmt.Sprintf("El pago es en %s: con su tipo de cambio (%s) son %s MXN y el movimiento es de %s MXN (diferencia de %s MXN).",
				group.Currency, *group.ExchangeRate, centsText(converted), centsText(movement.AmountCents),
				centsText(abs64(converted-movement.AmountCents)))
		}
		return rate, notice, nil
	}
	return nil, "", &platform.ConflictError{Message: fmt.Sprintf(
		"El pago está en %s y el movimiento en %s sin un tipo de cambio para convertirlo: liga el pago con un movimiento en %s o en pesos, o liga sus facturas a mano.",
		group.Currency, movement.AccountCurrency, group.Currency)}
}

// abs64 es el valor absoluto de un entero.
func abs64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

// linkPayment liga un pago de un complemento con un movimiento: crea, en un solo paso, la liga de
// cada factura del pago (también de las que aún no están en Konto) con lo pagado en la moneda de la
// factura y su parte del movimiento, convertida con la EquivalenciaDR y, si hace falta, con el tipo
// de cambio. Si el pago convertido pasa de lo libre del movimiento (por ejemplo, un depósito con
// comisión), las partes se ajustan a lo libre y se avisa. Devuelve los avisos.
func linkPayment(ctx context.Context, tx pgx.Tx, access spaces.Access, current CFDIDocument, input CFDILinkInput) ([]string, error) {
	if err := checkComplementLinkable(current); err != nil {
		return nil, err
	}
	problems := newProblems()
	group, linked, err := pickPaymentGroup(ctx, tx, current, input.PaymentNumber, "payment_number", problems)
	if err != nil {
		return nil, err
	}
	movement, err := linkMovement(ctx, tx, access.Space.ID, input.TransactionID, expectedCFDIType(current), "transaction_id", problems)
	if err != nil {
		return nil, err
	}
	if err := problems.err(); err != nil {
		return nil, err
	}
	switch {
	case linked:
		return nil, &platform.ConflictError{Message: "Ese pago ya está ligado a un movimiento: suéltalo primero."}
	case !group.Linkable:
		return nil, &platform.ConflictError{Message: "Este pago se leyó antes de la versión 0.8.0 sin su equivalencia: liga sus facturas a mano."}
	}
	lines, err := paymentLinesOf(ctx, tx, current.ID, group.Number)
	if err != nil {
		return nil, err
	}
	rate, notice, err := paymentConversion(group, movement)
	if err != nil {
		return nil, err
	}
	var notices []string
	if notice != "" {
		notices = append(notices, notice)
	}
	// Cada parte en la moneda del pago (pagado / equivalencia) y luego en la de la cuenta.
	parts := make([]int64, len(lines))
	var sum int64
	for index, line := range lines {
		inPayment, ok := cfdi.ConvertWithEquivalence(line.Paid, textOf(line.Equivalence))
		if !ok {
			return nil, &platform.ConflictError{Message: "Este pago no trae una equivalencia válida: liga sus facturas a mano."}
		}
		parts[index] = roundRat(new(big.Rat).Mul(big.NewRat(inPayment, 1), rate))
		sum += parts[index]
	}
	taken, err := transactionTaken(ctx, tx, movement.ID)
	if err != nil {
		return nil, err
	}
	free := movement.AmountCents - taken
	switch {
	case free <= 0:
		return nil, &platform.ConflictError{Message: "Todo el importe del movimiento ya está aplicado a otras facturas."}
	case sum > free:
		notices = append(notices, fmt.Sprintf(
			"Al movimiento le quedan %s %s sin factura y el pago convertido es de %s %s: se repartió lo que tiene entre las facturas del pago (diferencia de %s %s, por ejemplo una comisión).",
			centsText(free), movement.AccountCurrency, centsText(sum), movement.AccountCurrency, centsText(sum-free), movement.AccountCurrency))
		parts = scaleParts(parts, sum, free)
	}
	touched := []string{current.ID}
	for index, line := range lines {
		const insert = `
			INSERT INTO cfdi_links (
				client_id,
				space_id,
				document_id,
				transaction_id,
				applied_cents,
				transaction_cents,
				equivalence,
				source,
				payment_line_id
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, 'complement', $8)`
		_, err := tx.Exec(ctx, insert, access.Caller.Identity.ClientID, access.Space.ID, line.DocumentID, movement.ID,
			line.Paid, parts[index], equivalenceText(line.Paid, parts[index], textOf(line.Equivalence)), line.ID)
		if err := linkError(err); err != nil {
			return nil, err
		}
		if line.DocumentID != nil {
			touched = append(touched, *line.DocumentID)
		}
	}
	changes, err := refreshCFDI(ctx, tx, touched)
	if err != nil {
		return nil, err
	}
	after := map[string]any{
		"payment_number": group.Number,
		"transaction_id": movement.ID,
		"invoices":       len(lines),
		"status":         statusAfter(changes, current.ID, current.Status),
	}
	if err := record(ctx, tx, access, audit.ActionCFDILinked, audit.EntityCFDI, current.ID,
		map[string]any{"status": current.Status}, after); err != nil {
		return nil, err
	}
	return notices, recordStatusChanges(ctx, tx, access, changes, current.ID)
}

// scaleParts ajusta unas partes para que sumen total en lugar de sum, en proporción: cada una toma
// la diferencia de los pisos acumulados, así la suma es exacta.
func scaleParts(parts []int64, sum int64, total int64) []int64 {
	scaled := make([]int64, len(parts))
	var running, previous int64
	for index, part := range parts {
		running += part
		cut := new(big.Int).Quo(new(big.Int).Mul(big.NewInt(total), big.NewInt(running)), big.NewInt(sum)).Int64()
		scaled[index] = cut - previous
		previous = cut
	}
	return scaled
}

// removedLink es una liga que se quitó: su factura y su complemento, para recalcular.
type removedLink struct {
	DocumentID        *string
	PaymentDocumentID *string
	TransactionID     string
}

// deleteLinks quita las ligas que cumplen la condición (sobre l, con los argumentos dados) y
// devuelve los CFDI que tocaban.
func deleteLinks(ctx context.Context, tx pgx.Tx, condition string, arguments ...any) ([]removedLink, error) {
	query := `
		DELETE FROM cfdi_links l
		USING cfdi_links target
		LEFT JOIN cfdi_payments p
			ON p.id = target.payment_line_id
		WHERE l.id = target.id
		  AND ` + condition + `
		RETURNING
			l.document_id::text,
			p.payment_document_id::text,
			l.transaction_id::text`
	rows, err := tx.Query(ctx, query, arguments...)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron soltar las ligas: %w", err)
	}
	removed, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (removedLink, error) {
		var link removedLink
		err := row.Scan(&link.DocumentID, &link.PaymentDocumentID, &link.TransactionID)
		return link, err
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron soltar las ligas: %w", err)
	}
	return removed, nil
}

// touchedBy son los CFDI que tocaban unas ligas quitadas, para recalcular su estado.
func touchedBy(removed []removedLink) []string {
	var ids []string
	for _, link := range removed {
		if link.DocumentID != nil {
			ids = append(ids, *link.DocumentID)
		}
		if link.PaymentDocumentID != nil {
			ids = append(ids, *link.PaymentDocumentID)
		}
	}
	return ids
}

// checkLinkedEdit revisa la edición de un movimiento ligado a facturas: no cambia de tipo (la
// factura quedaría ligada a un ingreso siendo un gasto, o al revés), su importe no baja de lo que
// ya aplica a facturas y no pasa a una cuenta en otra moneda (cada liga guarda su parte en la
// moneda de la cuenta). Lo demás sí cambia.
func checkLinkedEdit(ctx context.Context, tx pgx.Tx, access spaces.Access, current Transaction, row transactionRow, problems *problems) error {
	const query = `
		SELECT
			count(*)::int,
			coalesce(sum(transaction_cents), 0)::bigint
		FROM cfdi_links
		WHERE transaction_id = $1`
	var (
		links int
		taken int64
	)
	if err := tx.QueryRow(ctx, query, current.ID).Scan(&links, &taken); err != nil {
		return fmt.Errorf("finanzas: no se pudieron leer las facturas del movimiento: %w", err)
	}
	if links == 0 {
		return nil
	}
	if row.kind != current.Type {
		problems.add("type", "Este movimiento está ligado a un CFDI: suéltalo desde el CFDI antes de cambiar el tipo.")
	}
	if row.amount < taken {
		problems.add("amount_cents", fmt.Sprintf("Este movimiento aplica %s %s a facturas: suelta o corrige sus ligas antes de bajar el importe.",
			centsText(taken), current.AccountCurrency))
	}
	if row.accountID != current.AccountID && db.IsUUID(row.accountID) {
		account, err := findAccount(ctx, tx, access.Space.ID, row.accountID, false)
		switch {
		case errors.Is(err, platform.ErrNotFound):
		case err != nil:
			return err
		case account.Currency != current.AccountCurrency:
			problems.add("account_id", "Este movimiento está ligado a facturas: solo puede pasar a otra cuenta en "+current.AccountCurrency+".")
		}
	}
	return nil
}

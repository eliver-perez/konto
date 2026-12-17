package ledger

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/cfdi"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Acciones sobre un CFDI (pasos 7 y 8 del prompt de la etapa 7, con las ligas de muchos a muchos de
// la etapa 8): decir si se emitió o se recibió, ligarlo con un movimiento (una factura por una parte
// o todo su saldo; un complemento por cada uno de sus pagos), soltarlo, ignorarlo, volverlo a
// pendiente y crear su ingreso o gasto. Las hacen quienes capturan: el Titular y el Editor. Cada una
// devuelve el detalle como quedó.

// Mensajes de los conflictos de las acciones.
const (
	conflictNoDirection = "Primero di si este CFDI lo emitiste o lo recibiste."
	conflictIgnored     = "El CFDI está ignorado: vuélvelo a pendiente para ligarlo."
)

// cfdiLockClass es la clase del candado consultivo que atiende una tras otra las subidas y las
// acciones sobre los CFDI de un espacio. Las clases 8721 a 8723 son del acceso y de las
// verificaciones de saldo; la 8724, de los periodos de tarjeta (migración 0008).
const cfdiLockClass = 8725

// lockSpaceCFDI toma el candado de los CFDI del espacio hasta el final de la transacción. Sin él,
// dos subidas a la vez (una con la factura y otra con su complemento) no se ven entre sí y la
// relación del pago con su factura se pierde; o dos ligas a la vez aplican más que el saldo de la
// factura o que lo libre del movimiento. Es un candado consultivo porque el Editor no puede
// bloquear filas ajenas.
func lockSpaceCFDI(ctx context.Context, tx pgx.Tx, spaceID string) error {
	const serialize = `SELECT pg_advisory_xact_lock($1, hashtext($2))`
	if _, err := tx.Exec(ctx, serialize, cfdiLockClass, spaceID); err != nil {
		return fmt.Errorf("finanzas: no se pudieron ordenar los cambios de CFDI: %w", err)
	}
	return nil
}

// changeCFDI corre work sobre un CFDI bloqueado, con el permiso de capturar, y devuelve el detalle
// como quedó. Toma antes el candado de los CFDI del espacio, en el mismo orden que la subida.
func (service *Service) changeCFDI(ctx context.Context, caller platform.Caller, spaceID string, documentID string, work func(tx pgx.Tx, access spaces.Access, current CFDIDocument) error) (CFDIDetail, error) {
	var detail CFDIDetail
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		if err := lockSpaceCFDI(ctx, tx, access.Space.ID); err != nil {
			return err
		}
		current, err := findCFDI(ctx, tx, access.Space.ID, documentID, true)
		if err != nil {
			return err
		}
		if err := work(tx, access, current); err != nil {
			return err
		}
		detail, err = cfdiDetail(ctx, tx, access.Space.ID, current.ID)
		return err
	})
	return detail, err
}

// SetCFDIDirection contesta «¿lo emitiste o lo recibiste?»: fija el sentido de un CFDI (o lo
// corrige) mientras no esté ligado a ningún movimiento.
func (service *Service) SetCFDIDirection(ctx context.Context, caller platform.Caller, spaceID string, documentID string, direction string) (CFDIDetail, error) {
	if direction != CFDIIssued && direction != CFDIReceived {
		problems := newProblems()
		problems.add("direction", "Elige si lo emitiste o lo recibiste.")
		return CFDIDetail{}, problems.err()
	}
	return service.changeCFDI(ctx, caller, spaceID, documentID, func(tx pgx.Tx, access spaces.Access, current CFDIDocument) error {
		if current.LinkedTransactions > 0 {
			return &platform.ConflictError{Message: "El CFDI está ligado a movimientos: suéltalo antes de cambiar su sentido."}
		}
		before := textOf(current.Direction)
		if before == direction {
			return nil
		}
		const update = `
			UPDATE cfdi_documents
			SET direction = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, update, current.ID, direction); err != nil {
			return fmt.Errorf("finanzas: no se pudo guardar el sentido del CFDI: %w", err)
		}
		return record(ctx, tx, access, audit.ActionCFDIDirectionSet, audit.EntityCFDI, current.ID,
			map[string]any{"direction": nullable(before)},
			map[string]any{"direction": direction},
		)
	})
}

// CFDILinkInput son los datos de una liga. En una factura: el movimiento y, si se quieren dar, lo
// aplicado a la factura (en su moneda) y lo que se toma del movimiento (en la de su cuenta); lo que
// falta lo propone Konto. Si ya estaban ligados, la liga se corrige. En un complemento: el
// movimiento y el número del pago (cero es el primero sin ligar).
type CFDILinkInput struct {
	TransactionID    string
	AppliedCents     *int64
	TransactionCents *int64
	PaymentNumber    int
}

// LinkCFDI liga un CFDI con un movimiento que ya existe: un gasto, un ingreso o una devolución vivo,
// en la dirección que le toca. Una factura se liga por lo que le falta o por una parte, con uno o
// varios movimientos; un complemento liga en un paso todas las facturas de un pago. El movimiento
// no se edita, así que el Editor puede ligar uno que capturó otra persona.
func (service *Service) LinkCFDI(ctx context.Context, caller platform.Caller, spaceID string, documentID string, input CFDILinkInput) (CFDIDetail, error) {
	var notices []string
	detail, err := service.changeCFDI(ctx, caller, spaceID, documentID, func(tx pgx.Tx, access spaces.Access, current CFDIDocument) error {
		if current.Kind == cfdi.KindPayment {
			var err error
			notices, err = linkPayment(ctx, tx, access, current, input)
			return err
		}
		return linkInvoice(ctx, tx, access, current, input)
	})
	detail.Notices = notices
	return detail, err
}

// CFDIUnlinkInput dice qué se suelta. En una factura, LinkID es una de sus ligas manuales (vacío,
// todas). En un complemento, PaymentNumber es el pago que se suelta (cero, todos). Las ligas que
// vienen de un complemento se sueltan desde el complemento.
type CFDIUnlinkInput struct {
	LinkID        string
	PaymentNumber int
}

// UnlinkCFDI suelta ligas de un CFDI. Los movimientos no cambian; el CFDI y las facturas que tocaba
// recalculan su estado.
func (service *Service) UnlinkCFDI(ctx context.Context, caller platform.Caller, spaceID string, documentID string, input CFDIUnlinkInput) (CFDIDetail, error) {
	return service.changeCFDI(ctx, caller, spaceID, documentID, func(tx pgx.Tx, access spaces.Access, current CFDIDocument) error {
		var (
			removed []removedLink
			err     error
		)
		switch {
		case current.Kind == cfdi.KindPayment:
			removed, err = deleteLinks(ctx, tx, `p.payment_document_id = $1 AND ($2::int = 0 OR p.payment_number = $2::int)`,
				current.ID, input.PaymentNumber)
		case input.LinkID != "":
			if !db.IsUUID(input.LinkID) {
				problems := newProblems()
				problems.add("link_id", "Elige una liga de la factura.")
				return problems.err()
			}
			removed, err = deleteLinks(ctx, tx, `l.id = $1 AND l.document_id = $2 AND l.source = 'manual'`, input.LinkID, current.ID)
		default:
			removed, err = deleteLinks(ctx, tx, `l.document_id = $1 AND l.source = 'manual'`, current.ID)
		}
		if err != nil {
			return err
		}
		if len(removed) == 0 {
			switch {
			case current.Kind == cfdi.KindPayment:
				return &platform.ConflictError{Message: "El complemento no tiene ese pago ligado a un movimiento."}
			case current.LinkedTransactions > 0:
				return &platform.ConflictError{Message: "Esa liga viene de un complemento de pago: suéltala desde el complemento."}
			default:
				return &platform.ConflictError{Message: "La factura no está ligada a ningún movimiento."}
			}
		}
		changes, err := refreshCFDI(ctx, tx, append(touchedBy(removed), current.ID))
		if err != nil {
			return err
		}
		transactions := []string{}
		for _, link := range removed {
			transactions = append(transactions, link.TransactionID)
		}
		before := map[string]any{"status": current.Status, "transactions": transactions}
		if input.PaymentNumber != 0 {
			before["payment_number"] = input.PaymentNumber
		}
		if err := record(ctx, tx, access, audit.ActionCFDIUnlinked, audit.EntityCFDI, current.ID, before,
			map[string]any{"status": statusAfter(changes, current.ID, current.Status)}); err != nil {
			return err
		}
		return recordStatusChanges(ctx, tx, access, changes, current.ID)
	})
}

// IgnoreCFDI marca un CFDI como ignorado: no se liga ni cuenta en los totales del mes (por ejemplo,
// una factura cancelada). No puede tener ligas ni, una factura, pagos de complementos. Ignorar un
// complemento de pago deja de contar lo que pagó: sus facturas recalculan su estado.
func (service *Service) IgnoreCFDI(ctx context.Context, caller platform.Caller, spaceID string, documentID string) (CFDIDetail, error) {
	return service.changeCFDI(ctx, caller, spaceID, documentID, func(tx pgx.Tx, access spaces.Access, current CFDIDocument) error {
		switch {
		case current.Status == CFDIIgnored:
			return nil
		case current.Kind == cfdi.KindPayment && current.LinkedTransactions > 0:
			return &platform.ConflictError{Message: "El complemento tiene pagos ligados a movimientos: suéltalos antes de ignorarlo."}
		case current.Kind != cfdi.KindPayment && current.PaidCents > 0:
			return &platform.ConflictError{Message: "La factura tiene pagos de complementos. Si uno se canceló, ignora ese complemento."}
		case current.LinkedTransactions > 0:
			return &platform.ConflictError{Message: "La factura está ligada a movimientos: suéltala antes de ignorarla."}
		}
		const update = `
			UPDATE cfdi_documents
			SET status = 'ignored'
			WHERE id = $1`
		if _, err := tx.Exec(ctx, update, current.ID); err != nil {
			return fmt.Errorf("finanzas: no se pudo ignorar el CFDI: %w", err)
		}
		if err := record(ctx, tx, access, audit.ActionCFDIIgnored, audit.EntityCFDI, current.ID,
			map[string]any{"status": current.Status}, map[string]any{"status": CFDIIgnored}); err != nil {
			return err
		}
		if current.Kind != cfdi.KindPayment {
			return nil
		}
		invoices, err := paidInvoices(ctx, tx, current.ID)
		if err != nil {
			return err
		}
		changes, err := refreshCFDI(ctx, tx, invoices)
		if err != nil {
			return err
		}
		return recordStatusChanges(ctx, tx, access, changes)
	})
}

// RestoreCFDI vuelve a contar un CFDI ignorado: queda con el estado de lo que tiene aplicado. Un
// complemento de pago vuelve a contar lo que pagó: sus facturas recalculan su estado.
func (service *Service) RestoreCFDI(ctx context.Context, caller platform.Caller, spaceID string, documentID string) (CFDIDetail, error) {
	return service.changeCFDI(ctx, caller, spaceID, documentID, func(tx pgx.Tx, access spaces.Access, current CFDIDocument) error {
		if current.Status != CFDIIgnored {
			return &platform.ConflictError{Message: "El CFDI no está ignorado."}
		}
		const update = `
			UPDATE cfdi_documents
			SET status = 'pending'
			WHERE id = $1`
		if _, err := tx.Exec(ctx, update, current.ID); err != nil {
			return fmt.Errorf("finanzas: no se pudo restaurar el CFDI: %w", err)
		}
		touched := []string{current.ID}
		if current.Kind == cfdi.KindPayment {
			invoices, err := paidInvoices(ctx, tx, current.ID)
			if err != nil {
				return err
			}
			touched = append(touched, invoices...)
		}
		changes, err := refreshCFDI(ctx, tx, touched)
		if err != nil {
			return err
		}
		if err := record(ctx, tx, access, audit.ActionCFDIRestored, audit.EntityCFDI, current.ID,
			map[string]any{"status": CFDIIgnored}, map[string]any{"status": statusAfter(changes, current.ID, CFDIPending)}); err != nil {
			return err
		}
		return recordStatusChanges(ctx, tx, access, changes, current.ID)
	})
}

// paidInvoices devuelve las facturas del espacio que paga un complemento de pago.
func paidInvoices(ctx context.Context, tx pgx.Tx, paymentID string) ([]string, error) {
	const query = `
		SELECT DISTINCT related_document_id::text
		FROM cfdi_payments
		WHERE payment_document_id = $1
		  AND related_document_id IS NOT NULL`
	rows, err := tx.Query(ctx, query, paymentID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer las facturas del complemento: %w", err)
	}
	invoices, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer las facturas del complemento: %w", err)
	}
	return invoices, nil
}

// CFDITransactionInput son los datos del movimiento que se crea desde un CFDI. El tipo, el importe y
// la moneda salen del CFDI; lo vacío toma lo que propone Konto.
type CFDITransactionInput struct {
	AccountID string
	// Date es AAAA-MM-DD; vacía usa la del CFDI (la del pago, en un complemento).
	Date string
	// Description vacía usa «Factura A-101 COMERCIALIZADORA LINCE».
	Description string
	Notes       string
	CategoryID  string
	PersonID    string
	// IsBusiness nil lo marca como de negocio (sección 11).
	IsBusiness *bool
	// PaymentNumber es, en un complemento, el pago del que se crea el movimiento (cero, el primero
	// sin ligar).
	PaymentNumber int
}

// CreateCFDITransaction crea el ingreso, el gasto o la devolución de un CFDI y lo liga (sección 11):
// de una factura, por lo que le falta; de un complemento, por el monto de uno de sus pagos. En su
// moneda o, en una cuenta en pesos, convertido con el tipo de cambio del CFDI (o del pago), y con la
// marca de negocio. Queda confirmado, como una captura.
func (service *Service) CreateCFDITransaction(ctx context.Context, caller platform.Caller, spaceID string, documentID string, input CFDITransactionInput) (CFDIDetail, error) {
	var notices []string
	detail, err := service.changeCFDI(ctx, caller, spaceID, documentID, func(tx pgx.Tx, access spaces.Access, current CFDIDocument) error {
		problems := newProblems()
		target, err := cfdiTransactionTarget(ctx, tx, current, input.PaymentNumber, problems)
		if err != nil {
			return err
		}
		if err := problems.err(); err != nil {
			return err
		}
		transaction, err := cfdiTransactionInput(ctx, tx, access, current, target, input, problems)
		if err != nil {
			return err
		}
		if err := problems.err(); err != nil {
			return err
		}
		row := service.checkTransaction(ctx, tx, access, transaction, nil, problems)
		if err := problems.err(); err != nil {
			return err
		}
		id, err := insertTransaction(ctx, tx, access, row, SourceCFDI, "")
		if err != nil {
			return openingDateError(err, "date")
		}
		if current.Kind == cfdi.KindPayment {
			notices, err = linkPayment(ctx, tx, access, current, CFDILinkInput{TransactionID: id, PaymentNumber: target.PaymentNumber})
			return err
		}
		applied, taken := target.AmountCents, row.amount
		return linkInvoice(ctx, tx, access, current, CFDILinkInput{TransactionID: id, AppliedCents: &applied, TransactionCents: &taken})
	})
	detail.Notices = notices
	return detail, err
}

// cfdiMovementTarget es el movimiento que se crea desde un CFDI: su importe, moneda y fecha, el
// tipo de cambio a pesos (si se conoce) y, en un complemento, el número del pago.
type cfdiMovementTarget struct {
	AmountCents   int64
	Currency      string
	Date          string
	ExchangeRate  *string
	PaymentNumber int
}

// cfdiTransactionTarget dice qué movimiento se crea: lo que le falta a una factura, o el monto de un
// pago de un complemento que todavía no está ligado.
func cfdiTransactionTarget(ctx context.Context, tx pgx.Tx, current CFDIDocument, number int, problems *problems) (cfdiMovementTarget, error) {
	if current.Kind != cfdi.KindPayment {
		if err := checkInvoiceLinkable(current); err != nil {
			return cfdiMovementTarget{}, err
		}
		if current.BalanceCents <= 0 {
			return cfdiMovementTarget{}, &platform.ConflictError{Message: "La factura ya está cubierta: no hay importe para crear el movimiento."}
		}
		rate := current.ExchangeRate
		return cfdiMovementTarget{AmountCents: current.BalanceCents, Currency: current.Currency, Date: current.IssueDate, ExchangeRate: &rate}, nil
	}
	if err := checkComplementLinkable(current); err != nil {
		return cfdiMovementTarget{}, err
	}
	group, linked, err := pickPaymentGroup(ctx, tx, current, number, "payment_number", problems)
	switch {
	case err != nil || problems.err() != nil:
		return cfdiMovementTarget{}, err
	case linked:
		return cfdiMovementTarget{}, &platform.ConflictError{Message: "Ese pago ya está ligado a un movimiento."}
	case !group.Linkable:
		return cfdiMovementTarget{}, &platform.ConflictError{Message: "Este pago se leyó antes de la versión 0.8.0 sin su equivalencia: captura el movimiento a mano y liga sus facturas."}
	}
	return cfdiMovementTarget{
		AmountCents:   group.AmountCents,
		Currency:      group.Currency,
		Date:          group.Date,
		ExchangeRate:  group.ExchangeRate,
		PaymentNumber: group.Number,
	}, nil
}

// cfdiTransactionInput arma los datos del movimiento de un CFDI: tipo, importe y moneda según la
// cuenta elegida, fecha y descripción por omisión y la marca de negocio.
func cfdiTransactionInput(ctx context.Context, tx pgx.Tx, access spaces.Access, current CFDIDocument, target cfdiMovementTarget, input CFDITransactionInput, problems *problems) (TransactionInput, error) {
	if target.AmountCents <= 0 {
		problems.add("amount_cents", "El CFDI no trae un importe para crear el movimiento: captúralo a mano.")
	}
	isBusiness := true
	if input.IsBusiness != nil {
		isBusiness = *input.IsBusiness
	}
	transaction := TransactionInput{
		Type:        expectedCFDIType(current),
		AccountID:   input.AccountID,
		Date:        input.Date,
		Description: strings.TrimSpace(input.Description),
		Notes:       input.Notes,
		AmountCents: target.AmountCents,
		CategoryID:  input.CategoryID,
		PersonID:    input.PersonID,
		IsBusiness:  &isBusiness,
	}
	if transaction.Date == "" {
		transaction.Date = target.Date
	}
	if transaction.Description == "" {
		transaction.Description = cfdiDescription(current)
	}
	if input.AccountID == "" || !db.IsUUID(input.AccountID) {
		return transaction, nil
	}
	account, err := findAccount(ctx, tx, access.Space.ID, input.AccountID, false)
	if errors.Is(err, platform.ErrNotFound) {
		return transaction, nil
	}
	if err != nil {
		return transaction, err
	}
	rate, known := new(big.Rat), false
	if target.ExchangeRate != nil {
		_, known = rate.SetString(*target.ExchangeRate)
	}
	switch {
	case account.Currency == target.Currency:
	case account.Currency == "MXN" && known && rate.Sign() > 0:
		// En una cuenta en pesos, el importe en pesos con el tipo de cambio del CFDI (o del pago) y
		// el original en su moneda.
		transaction.Currency = target.Currency
		transaction.OriginalAmountCents = target.AmountCents
		transaction.AmountCents = roundRat(new(big.Rat).Mul(big.NewRat(target.AmountCents, 1), rate))
	default:
		problems.add("account_id", fmt.Sprintf("El CFDI está en %s y la cuenta en %s: elige una cuenta en %s o en pesos, o captura el movimiento a mano.",
			target.Currency, account.Currency, target.Currency))
	}
	return transaction, nil
}

// cfdiDescription es la descripción por omisión del movimiento de un CFDI: qué es, su serie y folio
// y la otra parte («Factura A-101 COMERCIALIZADORA LINCE»).
func cfdiDescription(current CFDIDocument) string {
	what := "Factura"
	switch current.Kind {
	case cfdi.KindEgress:
		what = "Nota de crédito"
	case cfdi.KindPayment:
		what = "Pago de factura"
	}
	counterpart := current.IssuerName
	if current.Direction != nil && *current.Direction == CFDIIssued {
		counterpart = current.ReceiverName
	}
	parts := []string{what}
	if label := strings.Trim(current.Series+"-"+current.Folio, "-"); label != "" {
		parts = append(parts, label)
	}
	if counterpart != "" {
		parts = append(parts, counterpart)
	}
	description := strings.Join(parts, " ")
	if len([]rune(description)) > MaxDescriptionLength {
		description = string([]rune(description)[:MaxDescriptionLength])
	}
	return description
}

// directionOf es la dirección del dinero de un tipo de movimiento: sale en un gasto, entra en lo
// demás.
func directionOf(kind string) string {
	if kind == TypeExpense {
		return DirectionOut
	}
	return DirectionIn
}

// cfdiTypeName es el nombre de un tipo de movimiento para los mensajes.
func cfdiTypeName(kind string) string {
	switch kind {
	case TypeIncome:
		return "ingreso"
	case TypeRefund:
		return "devolución"
	default:
		return "gasto"
	}
}

// directionVerb dice, para los mensajes, si el dinero entra o sale.
func directionVerb(direction string) string {
	if direction == DirectionIn {
		return "entra"
	}
	return "sale"
}

package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/cfdi"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Acciones sobre un CFDI (pasos 7 y 8 del prompt de la etapa 7): decir si se emitió o se recibió,
// ligarlo con un movimiento, soltarlo, ignorarlo, volverlo a pendiente y crear su ingreso o gasto.
// Las hacen quienes capturan: el Titular y el Editor. Cada una devuelve el detalle como quedó.

// Mensajes de los conflictos de las acciones.
const (
	conflictNoDirection = "Primero di si este CFDI lo emitiste o lo recibiste."
	conflictIgnored     = "El CFDI está ignorado: vuélvelo a pendiente para ligarlo."
	conflictLinked      = "El CFDI ya está ligado a un movimiento: suéltalo primero."
)

// cfdiLockClass es la clase del candado consultivo que atiende una tras otra las subidas y las
// acciones sobre los CFDI de un espacio. Las clases 8721 a 8723 son del acceso y de las
// verificaciones de saldo; la 8724, de los periodos de tarjeta (migración 0008).
const cfdiLockClass = 8725

// lockSpaceCFDI toma el candado de los CFDI del espacio hasta el final de la transacción. Sin él,
// dos subidas a la vez (una con la factura y otra con su complemento) no se ven entre sí y la
// relación del pago con su factura se pierde; o un complemento ignorado mientras se sube otro deja
// mal saldada su factura. Es un candado consultivo porque el Editor no puede bloquear filas ajenas.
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
// corrige) mientras no esté ligado a un movimiento.
func (service *Service) SetCFDIDirection(ctx context.Context, caller platform.Caller, spaceID string, documentID string, direction string) (CFDIDetail, error) {
	if direction != CFDIIssued && direction != CFDIReceived {
		problems := newProblems()
		problems.add("direction", "Elige si lo emitiste o lo recibiste.")
		return CFDIDetail{}, problems.err()
	}
	return service.changeCFDI(ctx, caller, spaceID, documentID, func(tx pgx.Tx, access spaces.Access, current CFDIDocument) error {
		if current.Transaction != nil {
			return &platform.ConflictError{Message: "El CFDI está ligado a un movimiento: suéltalo antes de cambiar su sentido."}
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

// checkLinkable revisa que un CFDI se pueda ligar: con sentido, no ignorado y sin movimiento.
func checkLinkable(current CFDIDocument) error {
	switch {
	case current.Direction == nil:
		return &platform.ConflictError{Message: conflictNoDirection}
	case current.Status == CFDIIgnored:
		return &platform.ConflictError{Message: conflictIgnored}
	case current.Transaction != nil:
		return &platform.ConflictError{Message: conflictLinked}
	}
	return nil
}

// LinkCFDI liga un CFDI con un movimiento que ya existe: un gasto, un ingreso o una devolución vivo,
// en la dirección que le toca y sin otro CFDI. El importe puede ser distinto (por ejemplo, un
// depósito con comisión): la propuesta busca el mismo, pero quien liga decide. El movimiento no se
// edita, así que el Editor puede ligar uno que capturó otra persona.
func (service *Service) LinkCFDI(ctx context.Context, caller platform.Caller, spaceID string, documentID string, transactionID string) (CFDIDetail, error) {
	return service.changeCFDI(ctx, caller, spaceID, documentID, func(tx pgx.Tx, access spaces.Access, current CFDIDocument) error {
		if err := checkLinkable(current); err != nil {
			return err
		}
		problems := newProblems()
		// Sin bloqueo: la seguridad por fila no deja al Editor bloquear un movimiento ajeno. El
		// disparador de la liga (migración 0011) revisa otra vez, con bloqueo, que siga vivo.
		item, err := findTransaction(ctx, tx, access.Space.ID, transactionID, false)
		expected := expectedCFDIType(current)
		switch {
		case errors.Is(err, platform.ErrNotFound):
			problems.add("transaction_id", "Elige un movimiento del espacio.")
		case err != nil:
			return err
		case item.DeletedAt != nil:
			problems.add("transaction_id", "Ese movimiento está borrado.")
		case !identifiable(item):
			problems.add("transaction_id", "Un CFDI se liga con un gasto, un ingreso o una devolución.")
		case item.Direction != directionOf(expected):
			problems.add("transaction_id", fmt.Sprintf("Este CFDI va con un %s: el movimiento debe ser de dinero que %s.",
				cfdiTypeName(expected), directionVerb(directionOf(expected))))
		}
		if err := problems.err(); err != nil {
			return err
		}
		return linkCFDI(ctx, tx, access, current, item.ID, false)
	})
}

// stateLinkCFDI es el código de error del disparador que revisa el movimiento de una liga
// (konto_check_cfdi_transaction, migración 0011).
const stateLinkCFDI = "KT012"

// linkCFDI guarda la liga y la anota en la bitácora; created dice si el movimiento se creó desde el
// CFDI.
func linkCFDI(ctx context.Context, tx pgx.Tx, access spaces.Access, current CFDIDocument, transactionID string, created bool) error {
	const update = `
		UPDATE cfdi_documents
		SET
			transaction_id = $2,
			status = 'linked'
		WHERE id = $1`
	_, err := tx.Exec(ctx, update, current.ID, transactionID)
	switch {
	case db.IsUniqueViolation(err, "cfdi_documents_one_per_transaction"):
		return &platform.ConflictError{Message: "Ese movimiento ya está ligado a otro CFDI."}
	case db.ErrorCode(err) == stateLinkCFDI:
		return &platform.ConflictError{Message: db.ErrorMessage(err)}
	case err != nil:
		return fmt.Errorf("finanzas: no se pudo ligar el CFDI: %w", err)
	}
	after := map[string]any{"status": CFDILinked, "transaction_id": transactionID}
	if created {
		after["created_transaction"] = true
	}
	return record(ctx, tx, access, audit.ActionCFDILinked, audit.EntityCFDI, current.ID,
		map[string]any{"status": current.Status}, after)
}

// UnlinkCFDI suelta el movimiento ligado a un CFDI. El movimiento no cambia. El CFDI vuelve a
// pendiente, salvo una factura PPD que sus complementos ya saldaron.
func (service *Service) UnlinkCFDI(ctx context.Context, caller platform.Caller, spaceID string, documentID string) (CFDIDetail, error) {
	return service.changeCFDI(ctx, caller, spaceID, documentID, func(tx pgx.Tx, access spaces.Access, current CFDIDocument) error {
		if current.Transaction == nil {
			return &platform.ConflictError{Message: "El CFDI no está ligado a ningún movimiento."}
		}
		status, err := reopenCFDI(ctx, tx, current, true)
		if err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionCFDIUnlinked, audit.EntityCFDI, current.ID,
			map[string]any{"status": current.Status, "transaction_id": current.Transaction.ID},
			map[string]any{"status": status},
		)
	})
}

// reopenCFDI deja un CFDI sin movimiento (si unlink) y en pendiente, o ligado si es una PPD saldada
// por sus complementos. Devuelve el estado con que quedó.
func reopenCFDI(ctx context.Context, tx pgx.Tx, current CFDIDocument, unlink bool) (string, error) {
	const update = `
		UPDATE cfdi_documents
		SET
			transaction_id = CASE WHEN $2 THEN NULL ELSE transaction_id END,
			status = CASE
				WHEN kind IN ('I', 'E') AND payment_method = 'PPD' AND konto_cfdi_settled(id, total_cents) THEN 'linked'
				ELSE 'pending'
			END
		WHERE id = $1
		RETURNING status`
	var status string
	if err := tx.QueryRow(ctx, update, current.ID, unlink).Scan(&status); err != nil {
		return "", fmt.Errorf("finanzas: no se pudo cambiar el estado del CFDI: %w", err)
	}
	return status, nil
}

// IgnoreCFDI marca un CFDI como ignorado: no se liga ni cuenta en los totales del mes (por ejemplo,
// una factura cancelada). No puede estar ligado: ni con un movimiento ni, una PPD, saldada por sus
// complementos. Ignorar un complemento de pago deja de contar lo que pagó: las facturas que
// saldaba vuelven a pendiente.
func (service *Service) IgnoreCFDI(ctx context.Context, caller platform.Caller, spaceID string, documentID string) (CFDIDetail, error) {
	return service.changeCFDI(ctx, caller, spaceID, documentID, func(tx pgx.Tx, access spaces.Access, current CFDIDocument) error {
		switch {
		case current.Status == CFDIIgnored:
			return nil
		case current.Transaction != nil:
			return &platform.ConflictError{Message: "El CFDI está ligado a un movimiento: suéltalo antes de ignorarlo."}
		case current.Status == CFDILinked:
			return &platform.ConflictError{Message: "La factura ya está saldada por sus complementos de pago. Si uno se canceló, ignora ese complemento."}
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
		return unsettleCFDIInvoices(ctx, tx, access, invoices)
	})
}

// RestoreCFDI vuelve a pendiente un CFDI ignorado (o a ligado, una PPD saldada). Un complemento de
// pago vuelve a contar: las facturas que salda pasan a ligadas.
func (service *Service) RestoreCFDI(ctx context.Context, caller platform.Caller, spaceID string, documentID string) (CFDIDetail, error) {
	return service.changeCFDI(ctx, caller, spaceID, documentID, func(tx pgx.Tx, access spaces.Access, current CFDIDocument) error {
		if current.Status != CFDIIgnored {
			return &platform.ConflictError{Message: "El CFDI no está ignorado."}
		}
		status, err := reopenCFDI(ctx, tx, current, false)
		if err != nil {
			return err
		}
		if err := record(ctx, tx, access, audit.ActionCFDIRestored, audit.EntityCFDI, current.ID,
			map[string]any{"status": CFDIIgnored}, map[string]any{"status": status}); err != nil {
			return err
		}
		if current.Kind != cfdi.KindPayment {
			return nil
		}
		invoices, err := paidInvoices(ctx, tx, current.ID)
		if err != nil {
			return err
		}
		_, err = settleCFDIInvoices(ctx, tx, access, invoices)
		return err
	})
}

// paidInvoices devuelve las facturas del espacio que paga un complemento de pago.
func paidInvoices(ctx context.Context, tx pgx.Tx, paymentID string) ([]string, error) {
	const query = `
		SELECT DISTINCT related_document_id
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

// unsettleCFDIInvoices regresa a pendiente las facturas PPD ligadas sin movimiento que ya no quedan
// saldadas (porque se ignoró uno de sus complementos), y lo anota en la bitácora.
func unsettleCFDIInvoices(ctx context.Context, tx pgx.Tx, access spaces.Access, invoices []string) error {
	if len(invoices) == 0 {
		return nil
	}
	const unsettle = `
		UPDATE cfdi_documents
		SET status = 'pending'
		WHERE space_id = $1
		  AND id = ANY ($2::uuid[])
		  AND status = 'linked'
		  AND transaction_id IS NULL
		  AND kind IN ('I', 'E')
		  AND payment_method = 'PPD'
		  AND NOT konto_cfdi_settled(id, total_cents)
		RETURNING id`
	rows, err := tx.Query(ctx, unsettle, access.Space.ID, invoices)
	if err != nil {
		return fmt.Errorf("finanzas: no se pudieron reabrir las facturas: %w", err)
	}
	reopened, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("finanzas: no se pudieron reabrir las facturas: %w", err)
	}
	for _, id := range reopened {
		before := map[string]any{"status": CFDILinked, "settled_by_payments": true}
		if err := record(ctx, tx, access, audit.ActionCFDIUnlinked, audit.EntityCFDI, id, before, map[string]any{"status": CFDIPending}); err != nil {
			return err
		}
	}
	return nil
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
}

// CreateCFDITransaction crea el ingreso, el gasto o la devolución de un CFDI y lo liga (sección 11):
// con el total del CFDI (lo pagado, en un complemento), en su moneda o convertido a pesos con su tipo
// de cambio si la cuenta es en pesos, y con la marca de negocio. Queda confirmado, como una captura.
func (service *Service) CreateCFDITransaction(ctx context.Context, caller platform.Caller, spaceID string, documentID string, input CFDITransactionInput) (CFDIDetail, error) {
	return service.changeCFDI(ctx, caller, spaceID, documentID, func(tx pgx.Tx, access spaces.Access, current CFDIDocument) error {
		if err := checkLinkable(current); err != nil {
			return err
		}
		problems := newProblems()
		transaction, err := cfdiTransactionInput(ctx, tx, access, current, input, problems)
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
		return linkCFDI(ctx, tx, access, current, id, true)
	})
}

// cfdiTransactionInput arma los datos del movimiento de un CFDI: tipo, importe y moneda según la
// cuenta elegida, fecha y descripción por omisión y la marca de negocio.
func cfdiTransactionInput(ctx context.Context, tx pgx.Tx, access spaces.Access, current CFDIDocument, input CFDITransactionInput, problems *problems) (TransactionInput, error) {
	amount, currency, date := current.TotalCents, current.Currency, current.IssueDate
	if current.Kind == cfdi.KindPayment {
		amount, currency, date = derefInt64(current.PaymentAmountCents), textOf(current.PaymentCurrency), textOf(current.PaymentDate)
	}
	if amount <= 0 {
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
		AmountCents: amount,
		CategoryID:  input.CategoryID,
		PersonID:    input.PersonID,
		IsBusiness:  &isBusiness,
	}
	if transaction.Date == "" {
		transaction.Date = date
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
	switch {
	case account.Currency == currency:
	case current.Kind != cfdi.KindPayment && account.Currency == "MXN":
		// En una cuenta en pesos, el importe en pesos con el tipo de cambio del CFDI y el original
		// en su moneda.
		transaction.Currency = currency
		transaction.OriginalAmountCents = amount
		transaction.AmountCents = current.TotalBaseCents
	default:
		problems.add("account_id", fmt.Sprintf("El CFDI está en %s y la cuenta en %s: elige una cuenta en %s o en pesos, o captura el movimiento a mano.",
			currency, account.Currency, currency))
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

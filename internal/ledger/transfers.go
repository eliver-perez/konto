package ledger

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/merchant"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Clases de transferencia (sección 7.5). La clase sale de las cuentas: hacia una tarjeta es un
// pago de tarjeta; hacia una cuenta de efectivo desde otra que no lo es, un retiro; lo demás,
// una transferencia.
const (
	TransferKindTransfer       = "transfer"
	TransferKindCardPayment    = "card_payment"
	TransferKindCashWithdrawal = "cash_withdrawal"
)

// Transfer es una transferencia: dos movimientos ligados, uno que sale de una cuenta y otro que
// entra a otra (sección 8.1). No cuenta como gasto ni como ingreso.
type Transfer struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// From es la pata que sale y To la que entra.
	From Transaction `json:"from"`
	To   Transaction `json:"to"`
	// CanEdit dice si quien consulta puede editarla o borrarla.
	CanEdit bool `json:"can_edit"`
}

// TransferInput son los datos de una transferencia en el alta y en la edición (que manda todos).
type TransferInput struct {
	FromAccountID string
	ToAccountID   string
	// Date es AAAA-MM-DD. Vacía usa hoy, en la zona del espacio.
	Date string
	// AmountCents es lo que sale, en la moneda de la cuenta de origen.
	AmountCents int64
	// ToAmountCents es lo que entra, en la moneda de la cuenta destino. Solo hace falta si las
	// dos cuentas tienen monedas distintas; si no, es el mismo importe.
	ToAmountCents int64
	Description   string
	Notes         string
}

// transferRow son los valores ya validados de una transferencia.
type transferRow struct {
	kind        string
	from, to    Account
	date        string
	amount      int64
	toAmount    int64
	description string
	notes       string
}

// transferKind decide la clase de una transferencia por sus cuentas.
func transferKind(from Account, to Account) string {
	switch {
	case to.Kind == KindCreditCard:
		return TransferKindCardPayment
	case to.Kind == KindCash && from.Kind != KindCash:
		return TransferKindCashWithdrawal
	default:
		return TransferKindTransfer
	}
}

// legType es el tipo de las dos patas de una transferencia de la clase dada.
func legType(kind string) string {
	if kind == TransferKindCardPayment {
		return TypeCardPayment
	}
	return TypeTransfer
}

// CreateTransfer captura una transferencia, un pago de tarjeta o un retiro de efectivo: las dos
// patas se guardan juntas (la base revisa al confirmar que la transferencia quede completa).
// Lo hacen el Titular y el Editor.
func (service *Service) CreateTransfer(ctx context.Context, caller platform.Caller, spaceID string, input TransferInput) (Transfer, error) {
	var created Transfer
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		row := service.checkTransfer(ctx, tx, access, input, nil, problems)
		if err := problems.err(); err != nil {
			return err
		}
		id := db.NewID()
		const insertTransfer = `
			INSERT INTO transfers (
				id,
				client_id,
				space_id,
				kind
			)
			VALUES ($1, $2, $3, $4)`
		if _, err := tx.Exec(ctx, insertTransfer, id, access.Caller.Identity.ClientID, access.Space.ID, row.kind); err != nil {
			return err
		}
		for _, leg := range row.legs() {
			const insertLeg = `
				INSERT INTO transactions (
					id,
					client_id,
					space_id,
					account_id,
					date,
					description,
					merchant_key,
					notes,
					direction,
					amount_cents,
					original_currency,
					original_amount_cents,
					exchange_rate,
					type,
					source,
					status,
					transfer_id
				)
				VALUES (
					$1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
					$11, $12, $13::numeric, $14, $15, $16, $17
				)`
			_, err := tx.Exec(ctx, insertLeg,
				db.NewID(),
				access.Caller.Identity.ClientID,
				access.Space.ID,
				leg.accountID,
				row.date,
				row.description,
				merchant.Key(row.description),
				row.notes,
				leg.direction,
				leg.amount,
				nullable(leg.originalCurrency),
				int64OrNil(positiveOrNil(leg.originalAmount)),
				nullable(leg.exchangeRate),
				legType(row.kind),
				SourceManual,
				StatusConfirmed,
				id,
			)
			if err != nil {
				return err
			}
		}
		after := row.fields()
		after["kind"] = row.kind
		if err := record(ctx, tx, access, audit.ActionTransferCreated, audit.EntityTransfer, id, nil, after); err != nil {
			return err
		}
		var err error
		created, err = findTransfer(ctx, tx, access, id, false)
		return err
	})
	if err != nil {
		return Transfer{}, openingDateError(err, "date")
	}
	return created, nil
}

// Transfer devuelve una transferencia del espacio con sus dos patas.
func (service *Service) Transfer(ctx context.Context, caller platform.Caller, spaceID string, transferID string) (Transfer, error) {
	var found Transfer
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		var err error
		found, err = findTransfer(ctx, tx, access, transferID, false)
		return err
	})
	return found, err
}

// UpdateTransfer cambia las cuentas, la fecha, los importes, la descripción o las notas de una
// transferencia viva. La clase no cambia: si las cuentas nuevas darían otra clase, se pide
// borrarla y capturarla de nuevo.
func (service *Service) UpdateTransfer(ctx context.Context, caller platform.Caller, spaceID string, transferID string, input TransferInput) (Transfer, error) {
	updated, err := service.changeTransfer(ctx, caller, spaceID, transferID, func(tx pgx.Tx, access spaces.Access, current Transfer) error {
		if current.From.DeletedAt != nil {
			return &platform.ConflictError{Message: "La transferencia está borrada: restáurala para cambiarla."}
		}
		problems := newProblems()
		row := service.checkTransfer(ctx, tx, access, input, &current, problems)
		if row.kind != current.Kind && problems.err() == nil {
			problems.add("to_account_id", "Con esas cuentas cambiaría la clase (transferencia, pago de tarjeta o retiro): bórrala y captúrala de nuevo.")
		}
		if err := problems.err(); err != nil {
			return err
		}
		before := transferFieldsOf(current)
		after := row.fields()
		if _, changed := audit.Changes(before, after); changed == nil {
			return nil
		}
		for _, leg := range row.legs() {
			legID := current.From.ID
			if leg.direction == DirectionIn {
				legID = current.To.ID
			}
			const save = `
				UPDATE transactions
				SET
					account_id = $2,
					date = $3,
					description = $4,
					merchant_key = $5,
					notes = $6,
					amount_cents = $7,
					original_currency = $8,
					original_amount_cents = $9,
					exchange_rate = $10::numeric
				WHERE id = $1`
			_, err := tx.Exec(ctx, save,
				legID,
				leg.accountID,
				row.date,
				row.description,
				merchant.Key(row.description),
				row.notes,
				leg.amount,
				nullable(leg.originalCurrency),
				int64OrNil(positiveOrNil(leg.originalAmount)),
				nullable(leg.exchangeRate),
			)
			if err != nil {
				return err
			}
		}
		_, err := recordChanges(ctx, tx, access, audit.ActionTransferUpdated, audit.EntityTransfer, current.ID, before, after)
		return err
	})
	return updated, statementLinkError(openingDateError(err, "date"), "")
}

// DeleteTransfer borra las dos patas de una transferencia (borrado lógico).
func (service *Service) DeleteTransfer(ctx context.Context, caller platform.Caller, spaceID string, transferID string) (Transfer, error) {
	return service.changeTransfer(ctx, caller, spaceID, transferID, func(tx pgx.Tx, access spaces.Access, current Transfer) error {
		if current.From.DeletedAt != nil {
			return nil
		}
		return service.setDeleted(ctx, tx, access, current.From, true)
	})
}

// RestoreTransfer restaura las dos patas de una transferencia borrada.
func (service *Service) RestoreTransfer(ctx context.Context, caller platform.Caller, spaceID string, transferID string) (Transfer, error) {
	restored, err := service.changeTransfer(ctx, caller, spaceID, transferID, func(tx pgx.Tx, access spaces.Access, current Transfer) error {
		if current.From.DeletedAt == nil {
			return nil
		}
		return service.setDeleted(ctx, tx, access, current.From, false)
	})
	return restored, statementLinkError(openingDateError(err, ""), "")
}

// changeTransfer es el molde de los cambios a una transferencia: entra con permiso de editar lo
// propio, revisa que quien llama pueda tocar sus dos patas, las bloquea, corre el cambio y la
// devuelve como quedó.
func (service *Service) changeTransfer(ctx context.Context, caller platform.Caller, spaceID string, transferID string, work func(tx pgx.Tx, access spaces.Access, current Transfer) error) (Transfer, error) {
	var updated Transfer
	need := spaces.Need{Action: spaces.ActionEditOwnMovements, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		current, err := findTransfer(ctx, tx, access, transferID, false)
		if err != nil {
			return err
		}
		if !current.CanEdit {
			return spaces.ErrForbidden
		}
		current, err = findTransfer(ctx, tx, access, transferID, true)
		if err != nil {
			return err
		}
		if err := work(tx, access, current); err != nil {
			return err
		}
		updated, err = findTransfer(ctx, tx, access, transferID, false)
		return err
	})
	if err != nil {
		return Transfer{}, err
	}
	return updated, nil
}

// findTransfer lee una transferencia del espacio con sus dos patas. lock bloquea las patas.
// Devuelve platform.ErrNotFound si no existe en el espacio.
func findTransfer(ctx context.Context, tx pgx.Tx, access spaces.Access, id string, lock bool) (Transfer, error) {
	if !db.IsUUID(id) {
		return Transfer{}, platform.ErrNotFound
	}
	const query = `
		SELECT
			tr.kind,
			coalesce((
				SELECT x.id::text
				FROM transactions x
				WHERE x.transfer_id = tr.id
				  AND x.direction = 'out'
			), ''),
			coalesce((
				SELECT x.id::text
				FROM transactions x
				WHERE x.transfer_id = tr.id
				  AND x.direction = 'in'
			), '')
		FROM transfers tr
		WHERE tr.space_id = $1
		  AND tr.id = $2`
	found := Transfer{ID: id}
	var fromID, toID string
	err := tx.QueryRow(ctx, query, access.Space.ID, id).Scan(&found.Kind, &fromID, &toID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Transfer{}, platform.ErrNotFound
	}
	if err != nil {
		return Transfer{}, fmt.Errorf("finanzas: no se pudo leer la transferencia: %w", err)
	}
	if found.From, err = findTransaction(ctx, tx, access.Space.ID, fromID, lock); err != nil {
		return Transfer{}, err
	}
	if found.To, err = findTransaction(ctx, tx, access.Space.ID, toID, lock); err != nil {
		return Transfer{}, err
	}
	found.CanEdit = canEdit(access, found.From) && canEdit(access, found.To)
	found.From.CanEdit, found.To.CanEdit = found.CanEdit, found.CanEdit
	return found, nil
}

// legs arma las dos patas de la transferencia: la que sale de la cuenta de origen y la que
// entra a la destino. Si las monedas difieren, cada pata guarda el importe de la otra como su
// importe original, con el tipo de cambio que resulta.
func (row transferRow) legs() []transferLeg {
	from := transferLeg{accountID: row.from.ID, direction: DirectionOut, amount: row.amount}
	to := transferLeg{accountID: row.to.ID, direction: DirectionIn, amount: row.toAmount}
	if row.from.Currency != row.to.Currency {
		from.originalCurrency = row.to.Currency
		from.originalAmount = row.toAmount
		from.exchangeRate = big.NewRat(row.amount, row.toAmount).FloatString(6)
		to.originalCurrency = row.from.Currency
		to.originalAmount = row.amount
		to.exchangeRate = big.NewRat(row.toAmount, row.amount).FloatString(6)
	}
	return []transferLeg{from, to}
}

// transferLeg son los valores de una de las patas de una transferencia.
type transferLeg struct {
	accountID        string
	direction        string
	amount           int64
	originalCurrency string
	originalAmount   int64
	exchangeRate     string
}

// checkTransfer valida los datos de una transferencia y los deja listos para guardarse.
// current es la transferencia como está (nil en el alta): sus cuentas se aceptan aunque se
// hayan archivado. Los problemas (y una falla de la base, si la hay) se anotan en problems.
func (service *Service) checkTransfer(ctx context.Context, tx pgx.Tx, access spaces.Access, input TransferInput, current *Transfer, problems *problems) transferRow {
	row := transferRow{}
	keptAccounts := map[string]bool{}
	if current != nil {
		keptAccounts[current.From.AccountID] = true
		keptAccounts[current.To.AccountID] = true
	}
	lookup := func(field string, id string) (Account, bool) {
		if id == "" {
			problems.add(field, "Elige la cuenta.")
			return Account{}, false
		}
		account, err := findAccount(ctx, tx, access.Space.ID, id, false)
		switch {
		case errors.Is(err, platform.ErrNotFound):
			problems.add(field, "Elige una cuenta del espacio.")
		case err != nil:
			problems.addError(field, err)
		case account.ArchivedAt != nil && !keptAccounts[account.ID]:
			problems.add(field, "Esa cuenta está archivada.")
		default:
			return account, true
		}
		return Account{}, false
	}
	from, fromFound := lookup("from_account_id", input.FromAccountID)
	to, toFound := lookup("to_account_id", input.ToAccountID)
	both := fromFound && toFound
	if both && from.ID == to.ID {
		problems.add("to_account_id", "La cuenta destino tiene que ser otra.")
		both = false
	}
	row.from, row.to = from, to
	if both {
		row.kind = transferKind(from, to)
	}

	today := service.today(access)
	switch date, ok := parseDate(input.Date); {
	case input.Date == "":
		row.date = today.Format(time.DateOnly)
	case !ok:
		problems.add("date", "La fecha no es válida (AAAA-MM-DD).")
	case date.Before(earliestOpeningDate):
		problems.add("date", "La fecha es demasiado antigua.")
	case date.After(today.AddDate(0, 0, MaxFutureDays)):
		problems.add("date", "La fecha está demasiado adelante.")
	default:
		row.date = date.Format(time.DateOnly)
	}
	for _, account := range []Account{from, to} {
		if account.ID != "" && row.date != "" && row.date < account.OpeningDate {
			problems.add("date", fmt.Sprintf("La cuenta «%s» empieza el %s: la transferencia no puede ser anterior.", account.Name, account.OpeningDate))
		}
	}

	if input.AmountCents <= 0 || !validAmount(input.AmountCents, false) {
		problems.add("amount_cents", "Escribe un importe mayor que cero.")
	} else {
		row.amount = input.AmountCents
		row.toAmount = input.AmountCents
	}
	if both && from.Currency != to.Currency {
		switch {
		case input.ToAmountCents <= 0 || !validAmount(input.ToAmountCents, false):
			problems.add("to_amount_cents", fmt.Sprintf("Escribe cuánto entró, en %s.", to.Currency))
		case row.amount > 0:
			rate := big.NewRat(input.ToAmountCents, row.amount)
			inverse := big.NewRat(row.amount, input.ToAmountCents)
			if rate.Cmp(minExchangeRate) < 0 || rate.Cmp(maxExchangeRate) > 0 ||
				inverse.Cmp(minExchangeRate) < 0 || inverse.Cmp(maxExchangeRate) > 0 {
				problems.add("to_amount_cents", "El tipo de cambio que resulta de los dos importes no es razonable.")
			} else {
				row.toAmount = input.ToAmountCents
			}
		}
	}

	if description, ok := cleanFreeText(input.Description, MaxDescriptionLength, false); ok {
		row.description = description
	} else {
		problems.add("description", fmt.Sprintf("La descripción tiene máximo %d caracteres.", MaxDescriptionLength))
	}
	if notes, ok := cleanFreeText(input.Notes, MaxNotesLength, true); ok {
		row.notes = notes
	} else {
		problems.add("notes", fmt.Sprintf("Las notas tienen máximo %d caracteres.", MaxNotesLength))
	}
	return row
}

// fields son los campos de la transferencia que guarda la bitácora.
func (row transferRow) fields() map[string]any {
	return map[string]any{
		"from_account_id": row.from.ID,
		"to_account_id":   row.to.ID,
		"date":            row.date,
		"amount_cents":    row.amount,
		"to_amount_cents": row.toAmount,
		"description":     row.description,
		"notes":           row.notes,
	}
}

// transferFieldsOf son los campos de una transferencia guardada, con las mismas claves y tipos
// que transferRow.fields, para compararlos.
func transferFieldsOf(transfer Transfer) map[string]any {
	return map[string]any{
		"from_account_id": transfer.From.AccountID,
		"to_account_id":   transfer.To.AccountID,
		"date":            transfer.From.Date,
		"amount_cents":    transfer.From.AmountCents,
		"to_amount_cents": transfer.To.AmountCents,
		"description":     transfer.From.Description,
		"notes":           transfer.From.Notes,
	}
}

package ledger

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Clases de cuenta (sección 7.4).
const (
	KindDebit      = "debit"
	KindCash       = "cash"
	KindCreditCard = "credit_card"
)

// Reglas del límite de pago de una tarjeta de crédito (sección 7.4): unos días después del
// corte o un día fijo del mes, según el banco.
const (
	DueDaysAfterStatement = "days_after_statement"
	DueFixedDay           = "fixed_day"
)

// earliestOpeningDate es la fecha más antigua que se acepta como inicio de una cuenta. Antes
// de eso casi seguro es un error de captura.
var earliestOpeningDate = time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC)

// Account es una cuenta de un espacio: de débito, de efectivo o una tarjeta de crédito. Los
// campos de tarjeta van nulos en las demás.
type Account struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// BankID es el banco del catálogo. Nulo si es efectivo o si se escribió otro banco.
	BankID *string `json:"bank_id"`
	// BankName es el nombre corto del banco del catálogo o el que se escribió, para mostrarlo.
	BankName      string  `json:"bank_name"`
	BankOtherName *string `json:"bank_other_name"`
	Last4         *string `json:"last4"`
	Currency      string  `json:"currency"`
	// OpeningBalanceCents es el saldo al inicio de OpeningDate (AAAA-MM-DD). En una tarjeta es
	// la deuda.
	OpeningBalanceCents int64   `json:"opening_balance_cents"`
	OpeningDate         string  `json:"opening_date"`
	OwnerPersonID       *string `json:"owner_person_id"`
	Color               string  `json:"color"`
	CreditLimitCents    *int64  `json:"credit_limit_cents"`
	StatementDay        *int    `json:"statement_day"`
	PaymentDueRule      *string `json:"payment_due_rule"`
	PaymentDueDays      *int    `json:"payment_due_days"`
	PaymentDueDay       *int    `json:"payment_due_day"`
	// ArchivedAt es cuándo se archivó. Nil mientras la cuenta está en uso.
	ArchivedAt *time.Time `json:"archived_at"`
	// BalanceCents es el saldo calculado al final de hoy (sección 8.4), en la moneda de la
	// cuenta; en una tarjeta, la deuda. Solo lo llenan las respuestas de la API.
	BalanceCents int64 `json:"balance_cents"`
	// Plastics son los plásticos de una tarjeta, primero el titular. Vacío en las demás.
	Plastics []Plastic `json:"plastics"`
}

// AccountFields son los datos de una cuenta que se capturan en el alta y se pueden cambiar
// después. La edición manda todos (como el formulario), no solo los que cambiaron.
type AccountFields struct {
	Name string
	// BankID y BankOtherName son excluyentes: un banco del catálogo o «Otro» con su nombre.
	// Ninguno de los dos en el efectivo.
	BankID        string
	BankOtherName string
	Last4         string
	// OpeningBalanceCents puede ser negativo (una cuenta sobregirada).
	OpeningBalanceCents int64
	// OpeningDate es AAAA-MM-DD. Vacía usa hoy, en la zona del espacio.
	OpeningDate   string
	OwnerPersonID string
	// Color es una clave de Colors. Vacío conserva el actual o, en el alta, toma uno libre.
	Color string
	// Campos de tarjeta de crédito.
	CreditLimitCents *int64
	StatementDay     int
	PaymentDueRule   string
	PaymentDueDays   int
	PaymentDueDay    int
}

// AccountInput son los datos del alta de una cuenta. La clase y la moneda no cambian después.
type AccountInput struct {
	Kind string
	// Currency es el código de la moneda. Vacía usa la moneda base del espacio.
	Currency string
	AccountFields
	// Plastics son los plásticos con los que nace una tarjeta. Solo para tarjetas.
	Plastics []PlasticInput
}

// accountRow son los valores ya validados de las columnas que se pueden cambiar de una cuenta.
type accountRow struct {
	name           string
	bankID         string
	bankOtherName  string
	last4          string
	openingBalance int64
	openingDate    string
	ownerPersonID  string
	color          string
	creditLimit    *int64
	statementDay   *int
	dueRule        string
	dueDays        *int
	dueDay         *int
}

// accountColumns es la lista de columnas con las que se lee una cuenta. Va con accountFrom.
const accountColumns = `
			a.id,
			a.kind,
			a.name,
			coalesce(a.bank_id::text, ''),
			coalesce(b.short_name, a.bank_other_name, ''),
			coalesce(a.bank_other_name, ''),
			coalesce(a.last4, ''),
			a.currency,
			a.opening_balance_cents,
			to_char(a.opening_date, 'YYYY-MM-DD'),
			coalesce(a.owner_person_id::text, ''),
			a.color,
			a.credit_limit_cents,
			a.statement_day,
			coalesce(a.payment_due_rule, ''),
			a.payment_due_days,
			a.payment_due_day,
			a.archived_at`

// accountFrom es el origen de las consultas de cuentas: la cuenta con su banco del catálogo.
const accountFrom = `
		FROM accounts a
		LEFT JOIN banks b
			ON b.id = a.bank_id`

// scanAccount lee una fila con las columnas de accountColumns.
func scanAccount(row pgx.Row) (Account, error) {
	var (
		account                               Account
		bankID, otherName, last4, owner, rule string
		statementDay, dueDays, dueDay         *int16
	)
	err := row.Scan(
		&account.ID,
		&account.Kind,
		&account.Name,
		&bankID,
		&account.BankName,
		&otherName,
		&last4,
		&account.Currency,
		&account.OpeningBalanceCents,
		&account.OpeningDate,
		&owner,
		&account.Color,
		&account.CreditLimitCents,
		&statementDay,
		&rule,
		&dueDays,
		&dueDay,
		&account.ArchivedAt,
	)
	if err != nil {
		return Account{}, err
	}
	account.BankID = textOrNil(bankID)
	account.BankOtherName = textOrNil(otherName)
	account.Last4 = textOrNil(last4)
	account.OwnerPersonID = textOrNil(owner)
	account.PaymentDueRule = textOrNil(rule)
	account.StatementDay = smallOrNil(statementDay)
	account.PaymentDueDays = smallOrNil(dueDays)
	account.PaymentDueDay = smallOrNil(dueDay)
	account.Plastics = []Plastic{}
	return account, nil
}

// smallOrNil convierte un smallint nulo de la base en un entero nulo para JSON.
func smallOrNil(value *int16) *int {
	if value == nil {
		return nil
	}
	converted := int(*value)
	return &converted
}

// findAccount lee una cuenta del espacio con sus plásticos. lock bloquea su fila hasta el final
// de la transacción. Devuelve platform.ErrNotFound si no existe en ese espacio.
func findAccount(ctx context.Context, tx pgx.Tx, spaceID string, id string, lock bool) (Account, error) {
	if !db.IsUUID(id) {
		return Account{}, platform.ErrNotFound
	}
	query := `
		SELECT` + accountColumns + accountFrom + `
		WHERE a.space_id = $1
		  AND a.id = $2`
	if lock {
		query += `
		FOR UPDATE OF a`
	}
	account, err := scanAccount(tx.QueryRow(ctx, query, spaceID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, platform.ErrNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("finanzas: no se pudo leer la cuenta: %w", err)
	}
	plastics, err := listPlastics(ctx, tx, spaceID, account.ID)
	if err != nil {
		return Account{}, err
	}
	account.Plastics = plastics
	return account, nil
}

// Accounts devuelve las cuentas de un espacio con sus plásticos: primero las que están en uso,
// por nombre, y después las archivadas. Las ve cualquier miembro.
func (service *Service) Accounts(ctx context.Context, caller platform.Caller, spaceID string) ([]Account, error) {
	var accounts []Account
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		found, err := service.listAccounts(ctx, tx, access, "")
		accounts = found
		return err
	})
	if err != nil {
		return nil, err
	}
	return accounts, nil
}

// listAccounts lee las cuentas del espacio (solo las de la clase kind, si no es vacía) con sus
// plásticos y su saldo a hoy, en el orden de Accounts.
func (service *Service) listAccounts(ctx context.Context, tx pgx.Tx, access spaces.Access, kind string) ([]Account, error) {
	query := `
		SELECT` + accountColumns + accountFrom + `
		WHERE a.space_id = $1
		  AND ($2::text IS NULL OR a.kind = $2)
		ORDER BY
			(a.archived_at IS NOT NULL),
			lower(a.name),
			a.id`
	rows, err := tx.Query(ctx, query, access.Space.ID, nullable(kind))
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron listar las cuentas: %w", err)
	}
	accounts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Account, error) {
		return scanAccount(row)
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer una cuenta: %w", err)
	}
	plastics, err := listPlastics(ctx, tx, access.Space.ID, "")
	if err != nil {
		return nil, err
	}
	byAccount := map[string]int{}
	for index := range accounts {
		byAccount[accounts[index].ID] = index
	}
	for _, plastic := range plastics {
		if index, ok := byAccount[plastic.AccountID]; ok {
			accounts[index].Plastics = append(accounts[index].Plastics, plastic)
		}
	}
	balances, err := accountBalances(ctx, tx, access.Space.ID, service.today(access).Format(time.DateOnly), "")
	if err != nil {
		return nil, err
	}
	for index := range accounts {
		accounts[index].BalanceCents = balances[accounts[index].ID]
	}
	return accounts, nil
}

// Account devuelve una cuenta del espacio con sus plásticos.
func (service *Service) Account(ctx context.Context, caller platform.Caller, spaceID string, accountID string) (Account, error) {
	var account Account
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		found, err := findAccount(ctx, tx, access.Space.ID, accountID, false)
		if err != nil {
			return err
		}
		account, err = service.withBalance(ctx, tx, access, found)
		return err
	})
	return account, err
}

// CreateAccount da de alta una cuenta en el espacio y, si es tarjeta, sus plásticos. Es parte
// de la configuración del espacio: la hace su Titular.
func (service *Service) CreateAccount(ctx context.Context, caller platform.Caller, spaceID string, input AccountInput) (Account, error) {
	var created Account
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		kind := input.Kind
		switch kind {
		case KindDebit, KindCash, KindCreditCard:
		default:
			problems.add("kind", "Elige si es cuenta de débito, efectivo o tarjeta de crédito.")
			// Se sigue validando como débito para señalar los demás campos de una vez.
			kind = KindDebit
		}
		currency := input.Currency
		if currency == "" {
			currency = access.Space.BaseCurrency
		}
		problems.addError("currency", checkCurrency(ctx, tx, currency, ""))
		row := service.checkAccount(ctx, tx, access, kind, input.AccountFields, nil, problems)
		if len(input.Plastics) > 0 && kind != KindCreditCard {
			problems.add("plastics", "Solo las tarjetas de crédito llevan plásticos.")
		}
		holders := 0
		for index, plastic := range input.Plastics {
			if !plastic.IsAdditional {
				holders++
			}
			checkPlastic(ctx, tx, access.Space.ID, plastic.PlasticFields, nil, problems, fmt.Sprintf("plastics.%d.", index))
		}
		if holders > 1 {
			problems.add("plastics", "Una tarjeta tiene un solo plástico titular; los demás son adicionales.")
		}
		if err := problems.err(); err != nil {
			return err
		}

		id := db.NewID()
		const insert = `
			INSERT INTO accounts (
				id,
				client_id,
				space_id,
				kind,
				name,
				bank_id,
				bank_other_name,
				last4,
				currency,
				opening_balance_cents,
				opening_date,
				owner_person_id,
				color,
				credit_limit_cents,
				statement_day,
				payment_due_rule,
				payment_due_days,
				payment_due_day
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`
		_, err := tx.Exec(ctx, insert,
			id,
			access.Caller.Identity.ClientID,
			access.Space.ID,
			kind,
			row.name,
			nullable(row.bankID),
			nullable(row.bankOtherName),
			nullable(row.last4),
			currency,
			row.openingBalance,
			row.openingDate,
			nullable(row.ownerPersonID),
			row.color,
			row.creditLimit,
			row.statementDay,
			nullable(row.dueRule),
			row.dueDays,
			row.dueDay,
		)
		if err != nil {
			return err
		}
		after := row.fields()
		after["kind"] = kind
		after["currency"] = currency
		if err := record(ctx, tx, access, audit.ActionAccountCreated, audit.EntityAccount, id, nil, after); err != nil {
			return err
		}
		for _, plastic := range input.Plastics {
			if _, err := insertPlastic(ctx, tx, access, id, plastic); err != nil {
				return err
			}
		}
		created, err = findAccount(ctx, tx, access.Space.ID, id, false)
		if err != nil {
			return err
		}
		created, err = service.withBalance(ctx, tx, access, created)
		return err
	})
	if err != nil {
		return Account{}, accountConflict(err)
	}
	return created, nil
}

// UpdateAccount cambia los datos de una cuenta en uso. La clase y la moneda no cambian. En la
// bitácora queda el antes y el después de lo que cambió.
func (service *Service) UpdateAccount(ctx context.Context, caller platform.Caller, spaceID string, accountID string, fields AccountFields) (Account, error) {
	return service.changeAccount(ctx, caller, spaceID, accountID, func(tx pgx.Tx, access spaces.Access, current Account) error {
		if current.ArchivedAt != nil {
			return &platform.ConflictError{Message: "La cuenta está archivada: restáurala para cambiarla."}
		}
		problems := newProblems()
		row := service.checkAccount(ctx, tx, access, current.Kind, fields, &current, problems)
		if row.openingDate > current.OpeningDate {
			problems.addError("opening_date", checkFirstMovement(ctx, tx, current.ID, row.openingDate))
		}
		if err := problems.err(); err != nil {
			return err
		}
		const save = `
			UPDATE accounts
			SET
				name = $2,
				bank_id = $3,
				bank_other_name = $4,
				last4 = $5,
				opening_balance_cents = $6,
				opening_date = $7,
				owner_person_id = $8,
				color = $9,
				credit_limit_cents = $10,
				statement_day = $11,
				payment_due_rule = $12,
				payment_due_days = $13,
				payment_due_day = $14
			WHERE id = $1`
		before := accountFieldsOf(current)
		after := row.fields()
		if _, changed := audit.Changes(before, after); changed == nil {
			return nil
		}
		_, err := tx.Exec(ctx, save,
			current.ID,
			row.name,
			nullable(row.bankID),
			nullable(row.bankOtherName),
			nullable(row.last4),
			row.openingBalance,
			row.openingDate,
			nullable(row.ownerPersonID),
			row.color,
			row.creditLimit,
			row.statementDay,
			nullable(row.dueRule),
			row.dueDays,
			row.dueDay,
		)
		if err != nil {
			return err
		}
		if current.Kind == KindCreditCard && cycleChanged(before, after) {
			if err := service.recalculatePeriods(ctx, tx, access, current.ID); err != nil {
				return err
			}
		}
		_, err = recordChanges(ctx, tx, access, audit.ActionAccountUpdated, audit.EntityAccount, current.ID, before, after)
		return err
	})
}

// cycleChanged dice si una edición de tarjeta cambió su ciclo: el día de corte o la regla del
// límite de pago. Entonces sus periodos que no han cortado se recalculan (D-060).
func cycleChanged(before map[string]any, after map[string]any) bool {
	for _, field := range []string{"statement_day", "payment_due_rule", "payment_due_days", "payment_due_day"} {
		if fmt.Sprint(before[field]) != fmt.Sprint(after[field]) {
			return true
		}
	}
	return false
}

// ArchiveAccount archiva una cuenta: deja de ofrecerse para movimientos nuevos, pero conserva
// sus movimientos y su historia. Archivar una cuenta ya archivada no hace nada.
func (service *Service) ArchiveAccount(ctx context.Context, caller platform.Caller, spaceID string, accountID string) (Account, error) {
	return service.changeAccount(ctx, caller, spaceID, accountID, func(tx pgx.Tx, access spaces.Access, current Account) error {
		if current.ArchivedAt != nil {
			return nil
		}
		const archive = `
			UPDATE accounts
			SET archived_at = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, archive, current.ID, service.now()); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionAccountArchived, audit.EntityAccount, current.ID, nil, nil)
	})
}

// RestoreAccount vuelve a poner en uso una cuenta archivada. Falla si mientras tanto otra
// cuenta en uso tomó su nombre.
func (service *Service) RestoreAccount(ctx context.Context, caller platform.Caller, spaceID string, accountID string) (Account, error) {
	return service.changeAccount(ctx, caller, spaceID, accountID, func(tx pgx.Tx, access spaces.Access, current Account) error {
		if current.ArchivedAt == nil {
			return nil
		}
		const restore = `
			UPDATE accounts
			SET archived_at = NULL
			WHERE id = $1`
		if _, err := tx.Exec(ctx, restore, current.ID); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionAccountRestored, audit.EntityAccount, current.ID, nil, nil)
	})
}

// changeAccount es el molde de los cambios a una cuenta: entra al espacio como Titular, lee la
// cuenta con su fila bloqueada, corre el cambio y la devuelve como quedó.
func (service *Service) changeAccount(ctx context.Context, caller platform.Caller, spaceID string, accountID string, work func(tx pgx.Tx, access spaces.Access, current Account) error) (Account, error) {
	var updated Account
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		current, err := findAccount(ctx, tx, access.Space.ID, accountID, true)
		if err != nil {
			return err
		}
		if err := work(tx, access, current); err != nil {
			return err
		}
		updated, err = findAccount(ctx, tx, access.Space.ID, accountID, false)
		if err != nil {
			return err
		}
		updated, err = service.withBalance(ctx, tx, access, updated)
		return err
	})
	if err != nil {
		return Account{}, accountConflict(err)
	}
	return updated, nil
}

// accountConflict traduce los choques con los índices únicos de cuentas y plásticos, y el
// rechazo de la base a un inicio después de un movimiento (D-058), a errores de validación en
// el campo que corresponde. Devuelve el mismo error si no es ninguno.
func accountConflict(err error) error {
	switch {
	case db.IsUniqueViolation(err, "accounts_name_unique"):
		return &platform.ValidationError{Fields: map[string]string{"name": "Ya hay una cuenta en uso con ese nombre en este espacio."}}
	case db.IsUniqueViolation(err, "card_plastics_one_holder"):
		return &platform.ValidationError{Fields: map[string]string{"is_additional": "Esta tarjeta ya tiene un plástico titular en uso."}}
	default:
		return openingDateError(err, "")
	}
}

// checkAccount valida los datos de una cuenta de la clase dada y los deja listos para
// guardarse. current es la cuenta como está (nil en el alta): lo que ya usa, aunque se haya
// desactivado en el catálogo o archivado, se le permite conservar. Los problemas (y una falla
// de la base, si la hay) se anotan en problems.
func (service *Service) checkAccount(ctx context.Context, tx pgx.Tx, access spaces.Access, kind string, fields AccountFields, current *Account, problems *problems) accountRow {
	row := accountRow{}

	if name, ok := cleanText(fields.Name, platform.MaxNameLength); ok {
		row.name = name
	} else {
		problems.add("name", fmt.Sprintf("Escribe el nombre de la cuenta (máximo %d caracteres).", platform.MaxNameLength))
	}

	if kind == KindCash {
		if fields.BankID != "" || fields.BankOtherName != "" {
			problems.add("bank_id", "El efectivo no lleva banco.")
		}
		if fields.Last4 != "" {
			problems.add("last4", "El efectivo no lleva número de cuenta.")
		}
	} else {
		switch {
		case fields.BankID != "" && fields.BankOtherName != "":
			problems.add("bank_id", "Elige un banco de la lista o escribe otro, no los dos.")
		case fields.BankID != "":
			kept := ""
			if current != nil {
				kept = textOf(current.BankID)
			}
			problems.addError("bank_id", checkBank(ctx, tx, fields.BankID, kept))
			row.bankID = fields.BankID
		case fields.BankOtherName != "":
			if other, ok := cleanText(fields.BankOtherName, platform.MaxNameLength); ok {
				row.bankOtherName = other
			} else {
				problems.add("bank_other_name", fmt.Sprintf("Escribe el nombre del banco (máximo %d caracteres).", platform.MaxNameLength))
			}
		}
		if fields.Last4 != "" {
			if last4Pattern.MatchString(fields.Last4) {
				row.last4 = fields.Last4
			} else {
				problems.add("last4", "Escribe los últimos 4 dígitos, solo números.")
			}
		}
	}

	if validAmount(fields.OpeningBalanceCents, true) {
		row.openingBalance = fields.OpeningBalanceCents
	} else {
		problems.add("opening_balance_cents", "El saldo inicial está fuera de rango.")
	}

	today := service.today(access)
	switch date, ok := parseDate(fields.OpeningDate); {
	case fields.OpeningDate == "":
		row.openingDate = today.Format(time.DateOnly)
	case !ok:
		problems.add("opening_date", "La fecha no es válida (AAAA-MM-DD).")
	case date.After(today):
		problems.add("opening_date", "La fecha del saldo inicial no puede ser futura.")
	case date.Before(earliestOpeningDate):
		problems.add("opening_date", "La fecha del saldo inicial es demasiado antigua.")
	default:
		row.openingDate = date.Format(time.DateOnly)
	}

	if fields.OwnerPersonID != "" {
		kept := ""
		if current != nil {
			kept = textOf(current.OwnerPersonID)
		}
		problems.addError("owner_person_id", checkPerson(ctx, tx, access.Space.ID, fields.OwnerPersonID, kept))
		row.ownerPersonID = fields.OwnerPersonID
	}

	switch {
	case fields.Color != "" && !validColor(fields.Color):
		problems.add("color", "El color no es válido.")
	case fields.Color != "":
		row.color = fields.Color
	case current != nil:
		row.color = current.Color
	default:
		const used = `
			SELECT color
			FROM accounts
			WHERE space_id = $1
			  AND archived_at IS NULL`
		color, err := nextColor(ctx, tx, used, access.Space.ID)
		problems.addError("color", err)
		row.color = color
	}

	if kind == KindCreditCard {
		checkCardCycle(fields, &row, problems)
	} else if fields.CreditLimitCents != nil || fields.StatementDay != 0 || fields.PaymentDueRule != "" ||
		fields.PaymentDueDays != 0 || fields.PaymentDueDay != 0 {
		problems.add("statement_day", "El límite, el corte y el pago son solo de tarjetas de crédito.")
	}
	return row
}

// checkCardCycle valida el límite de crédito, el día de corte y la regla del límite de pago de
// una tarjeta (sección 9.1).
func checkCardCycle(fields AccountFields, row *accountRow, problems *problems) {
	if fields.CreditLimitCents != nil {
		if validAmount(*fields.CreditLimitCents, false) {
			limit := *fields.CreditLimitCents
			row.creditLimit = &limit
		} else {
			problems.add("credit_limit_cents", "El límite de crédito está fuera de rango.")
		}
	}
	if fields.StatementDay >= 1 && fields.StatementDay <= 31 {
		day := fields.StatementDay
		row.statementDay = &day
	} else {
		problems.add("statement_day", "Elige el día de corte (1 a 31).")
	}
	switch fields.PaymentDueRule {
	case DueDaysAfterStatement:
		if fields.PaymentDueDays < 1 || fields.PaymentDueDays > 60 {
			problems.add("payment_due_days", "Los días para pagar después del corte van de 1 a 60.")
		} else {
			days := fields.PaymentDueDays
			row.dueRule, row.dueDays = DueDaysAfterStatement, &days
		}
		if fields.PaymentDueDay != 0 {
			problems.add("payment_due_day", "Con días después del corte no se elige un día fijo.")
		}
	case DueFixedDay:
		if fields.PaymentDueDay < 1 || fields.PaymentDueDay > 31 {
			problems.add("payment_due_day", "Elige el día del límite de pago (1 a 31).")
		} else {
			day := fields.PaymentDueDay
			row.dueRule, row.dueDay = DueFixedDay, &day
		}
		if fields.PaymentDueDays != 0 {
			problems.add("payment_due_days", "Con un día fijo no se cuentan días después del corte.")
		}
	default:
		problems.add("payment_due_rule", "Elige cómo se calcula el límite de pago: días después del corte o día fijo.")
	}
}

// fields son los campos de la cuenta que guarda la bitácora.
func (row accountRow) fields() map[string]any {
	return map[string]any{
		"name":                  row.name,
		"bank_id":               nullable(row.bankID),
		"bank_other_name":       nullable(row.bankOtherName),
		"last4":                 nullable(row.last4),
		"opening_balance_cents": row.openingBalance,
		"opening_date":          row.openingDate,
		"owner_person_id":       nullable(row.ownerPersonID),
		"color":                 row.color,
		"credit_limit_cents":    int64OrNil(row.creditLimit),
		"statement_day":         intOrNil(row.statementDay),
		"payment_due_rule":      nullable(row.dueRule),
		"payment_due_days":      intOrNil(row.dueDays),
		"payment_due_day":       intOrNil(row.dueDay),
	}
}

// accountFieldsOf son los campos de una cuenta guardada, con las mismas claves y tipos que
// accountRow.fields, para compararlos.
func accountFieldsOf(account Account) map[string]any {
	return accountRow{
		name:           account.Name,
		bankID:         textOf(account.BankID),
		bankOtherName:  textOf(account.BankOtherName),
		last4:          textOf(account.Last4),
		openingBalance: account.OpeningBalanceCents,
		openingDate:    account.OpeningDate,
		ownerPersonID:  textOf(account.OwnerPersonID),
		color:          account.Color,
		creditLimit:    account.CreditLimitCents,
		statementDay:   account.StatementDay,
		dueRule:        textOf(account.PaymentDueRule),
		dueDays:        account.PaymentDueDays,
		dueDay:         account.PaymentDueDay,
	}.fields()
}

// intOrNil convierte un entero nulo en nil, para la bitácora.
func intOrNil(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

// int64OrNil convierte un entero nulo en nil, para la bitácora.
func int64OrNil(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

// checkBank revisa que un banco exista en el catálogo y esté activo. kept es el banco que la
// cuenta ya tiene: ese se acepta aunque se haya desactivado.
func checkBank(ctx context.Context, tx pgx.Tx, bankID string, kept string) error {
	if !db.IsUUID(bankID) {
		return problem("Elige un banco de la lista.")
	}
	const query = `
		SELECT active
		FROM banks
		WHERE id = $1`
	var active bool
	err := tx.QueryRow(ctx, query, bankID).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem("Elige un banco de la lista.")
	}
	if err != nil {
		return fmt.Errorf("finanzas: no se pudo revisar el banco: %w", err)
	}
	if !active && bankID != kept {
		return problem("Ese banco ya no se ofrece para cuentas nuevas.")
	}
	return nil
}

// checkCurrency revisa que una moneda exista en el catálogo y esté activa. kept es la moneda
// que ya se usa: esa se acepta aunque se haya desactivado.
func checkCurrency(ctx context.Context, tx pgx.Tx, code string, kept string) error {
	const query = `
		SELECT active
		FROM currencies
		WHERE code = $1`
	var active bool
	err := tx.QueryRow(ctx, query, code).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem("Elige una moneda de la lista.")
	}
	if err != nil {
		return fmt.Errorf("finanzas: no se pudo revisar la moneda: %w", err)
	}
	if !active && code != kept {
		return problem("Esa moneda ya no se ofrece para cuentas ni movimientos nuevos.")
	}
	return nil
}

// checkPerson revisa que una persona sea del espacio y esté en uso. kept es la persona que ya
// se usa: esa se acepta aunque se haya archivado.
func checkPerson(ctx context.Context, tx pgx.Tx, spaceID string, personID string, kept string) error {
	if !db.IsUUID(personID) {
		return problem("Elige una persona del espacio.")
	}
	const query = `
		SELECT archived_at IS NOT NULL
		FROM people
		WHERE space_id = $1
		  AND id = $2`
	var archived bool
	err := tx.QueryRow(ctx, query, spaceID, personID).Scan(&archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem("Elige una persona del espacio.")
	}
	if err != nil {
		return fmt.Errorf("finanzas: no se pudo revisar la persona: %w", err)
	}
	if archived && personID != kept {
		return problem("Esa persona está archivada.")
	}
	return nil
}

// Códigos de error de los disparadores de la migración 0007, que ponen en orden el cambio del
// inicio de una cuenta y la captura de sus movimientos (D-058).
const (
	// stateBeforeOpening: un movimiento vivo quedaría antes del inicio de su cuenta.
	stateBeforeOpening = "KT007"
	// stateOpeningAfterMovement: el inicio de una cuenta quedaría después de uno de sus
	// movimientos vivos.
	stateOpeningAfterMovement = "KT008"
)

// openingDateError traduce el rechazo de la base a un movimiento antes del inicio de su cuenta.
// La aplicación ya lo revisa antes de guardar; la base solo lo rechaza si el Titular movió el
// inicio mientras se guardaba (D-058). field es el campo de la fecha en la petición: con field
// el rechazo es un error de validación en ese campo, y sin él (al restaurar) un conflicto.
// Cualquier otro error se devuelve igual.
func openingDateError(err error, field string) error {
	switch db.ErrorCode(err) {
	case stateBeforeOpening:
		message := db.ErrorMessage(err)
		if field == "" {
			return &platform.ConflictError{Message: message}
		}
		return &platform.ValidationError{Fields: map[string]string{field: message}}
	case stateOpeningAfterMovement:
		return &platform.ValidationError{Fields: map[string]string{"opening_date": db.ErrorMessage(err)}}
	default:
		return err
	}
}

// checkFirstMovement revisa que una cuenta no tenga movimientos vivos antes de la fecha que se
// propone como inicio: el saldo se calcula desde esa fecha y esos movimientos dejarían de
// contar.
func checkFirstMovement(ctx context.Context, tx pgx.Tx, accountID string, openingDate string) error {
	const query = `
		SELECT coalesce(to_char(min(date), 'YYYY-MM-DD'), '')
		FROM transactions
		WHERE account_id = $1
		  AND deleted_at IS NULL`
	var first string
	if err := tx.QueryRow(ctx, query, accountID).Scan(&first); err != nil {
		return fmt.Errorf("finanzas: no se pudo leer el primer movimiento de la cuenta: %w", err)
	}
	if first != "" && first < openingDate {
		return problem(fmt.Sprintf("La cuenta tiene movimientos desde el %s: el saldo inicial no puede ser posterior.", first))
	}
	return nil
}

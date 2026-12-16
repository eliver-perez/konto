package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Límites de la verificación de saldo.
const (
	// balanceCheckPage es cuántas verificaciones de una cuenta devuelve la lista, las más recientes.
	balanceCheckPage = 50
	// adjustmentDescription es la descripción del movimiento de ajuste que crea una verificación.
	adjustmentDescription = "Ajuste por verificación de saldo"
)

// Balance es el saldo calculado de una cuenta al final de un día, en la moneda de la cuenta. En
// una tarjeta de crédito es la deuda.
type Balance struct {
	AccountID    string `json:"account_id"`
	Date         string `json:"date"`
	BalanceCents int64  `json:"balance_cents"`
}

// BalanceCheck es una verificación de saldo: el saldo real que vio el usuario, el que calculó
// Konto ese día y, si aceptó ajustar, el movimiento de ajuste (sección 8.4).
type BalanceCheck struct {
	ID                      string    `json:"id"`
	AccountID               string    `json:"account_id"`
	CheckDate               string    `json:"check_date"`
	RealBalanceCents        int64     `json:"real_balance_cents"`
	ComputedBalanceCents    int64     `json:"computed_balance_cents"`
	DifferenceCents         int64     `json:"difference_cents"`
	AdjustmentTransactionID *string   `json:"adjustment_transaction_id"`
	CreatedByName           string    `json:"created_by_name"`
	CreatedAt               time.Time `json:"created_at"`
}

// BalanceCheckInput son los datos de una verificación de saldo.
type BalanceCheckInput struct {
	// CheckDate es el día del saldo real (AAAA-MM-DD). Vacío es hoy en la zona del espacio.
	CheckDate string
	// RealBalanceCents es el saldo que se ve en el banco o el efectivo que se trae. En una
	// tarjeta, la deuda. Puede ser negativo (un sobregiro o un saldo a favor).
	RealBalanceCents int64
	// Adjust crea el movimiento de ajuste por la diferencia, si la hay.
	Adjust bool
}

// accountBalances calcula el saldo de las cuentas de un espacio (o de una sola, si accountID no
// va vacío) al final del día asOf (AAAA-MM-DD): saldo inicial más entradas menos salidas no
// borradas desde el inicio de la cuenta. En una tarjeta de crédito los cargos suman a la deuda
// y los pagos y devoluciones la reducen (sección 8.4).
func accountBalances(ctx context.Context, tx pgx.Tx, spaceID string, asOf string, accountID string) (map[string]int64, error) {
	const query = `
		SELECT
			a.id,
			a.opening_balance_cents + coalesce(sum(
				CASE
					WHEN (t.direction = 'in') <> (a.kind = 'credit_card') THEN t.amount_cents
					ELSE -t.amount_cents
				END
			), 0)
		FROM accounts a
		LEFT JOIN transactions t
			ON t.account_id = a.id
			AND t.deleted_at IS NULL
			AND t.type <> 'installment'
			AND t.date >= a.opening_date
			AND t.date <= $2
		WHERE a.space_id = $1
		  AND ($3::uuid IS NULL OR a.id = $3::uuid)
		GROUP BY
			a.id,
			a.opening_balance_cents,
			a.kind`
	rows, err := tx.Query(ctx, query, spaceID, asOf, nullable(accountID))
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron calcular los saldos: %w", err)
	}
	balances := map[string]int64{}
	for rows.Next() {
		var (
			id      string
			balance int64
		)
		if err := rows.Scan(&id, &balance); err != nil {
			rows.Close()
			return nil, fmt.Errorf("finanzas: no se pudo leer un saldo: %w", err)
		}
		balances[id] = balance
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron calcular los saldos: %w", err)
	}
	return balances, nil
}

// withBalance completa una cuenta con su saldo calculado a hoy, para devolverla por la API.
func (service *Service) withBalance(ctx context.Context, tx pgx.Tx, access spaces.Access, account Account) (Account, error) {
	balances, err := accountBalances(ctx, tx, access.Space.ID, service.today(access).Format(time.DateOnly), account.ID)
	if err != nil {
		return Account{}, err
	}
	account.BalanceCents = balances[account.ID]
	return account, nil
}

// AccountBalance devuelve el saldo calculado de una cuenta al final de un día (AAAA-MM-DD; vacío
// es hoy). Lo ve cualquier miembro; la pantalla de verificación lo usa para mostrar la
// diferencia antes de registrar nada.
func (service *Service) AccountBalance(ctx context.Context, caller platform.Caller, spaceID string, accountID string, date string) (Balance, error) {
	var balance Balance
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		account, err := findAccount(ctx, tx, access.Space.ID, accountID, false)
		if err != nil {
			return err
		}
		day, err := service.balanceDate(access, account, date, "date")
		if err != nil {
			return err
		}
		balances, err := accountBalances(ctx, tx, access.Space.ID, day, account.ID)
		if err != nil {
			return err
		}
		balance = Balance{AccountID: account.ID, Date: day, BalanceCents: balances[account.ID]}
		return nil
	})
	if err != nil {
		return Balance{}, err
	}
	return balance, nil
}

// balanceDate valida el día de un saldo: desde el inicio de la cuenta hasta hoy. Vacío es hoy.
// field es el nombre del campo para el error de validación.
func (service *Service) balanceDate(access spaces.Access, account Account, date string, field string) (string, error) {
	today := service.today(access).Format(time.DateOnly)
	if date == "" {
		date = today
	}
	parsed, ok := parseDate(date)
	switch {
	case !ok:
		return "", &platform.ValidationError{Fields: map[string]string{field: "La fecha no es válida (AAAA-MM-DD)."}}
	case parsed.Format(time.DateOnly) < account.OpeningDate:
		message := fmt.Sprintf("La cuenta «%s» empieza el %s: no hay saldo antes.", account.Name, account.OpeningDate)
		return "", &platform.ValidationError{Fields: map[string]string{field: message}}
	case parsed.Format(time.DateOnly) > today:
		return "", &platform.ValidationError{Fields: map[string]string{field: "El saldo se verifica hasta hoy, no en días que no han pasado."}}
	}
	return parsed.Format(time.DateOnly), nil
}

// BalanceChecks devuelve las verificaciones de saldo de una cuenta, de la más reciente a la
// más antigua (las últimas 50). Las ve cualquier miembro.
func (service *Service) BalanceChecks(ctx context.Context, caller platform.Caller, spaceID string, accountID string) ([]BalanceCheck, error) {
	checks := []BalanceCheck{}
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		account, err := findAccount(ctx, tx, access.Space.ID, accountID, false)
		if err != nil {
			return err
		}
		query := `
			SELECT` + balanceCheckColumns + balanceCheckFrom + `
			WHERE b.space_id = $1
			  AND b.account_id = $2
			ORDER BY
				b.check_date DESC,
				b.created_at DESC,
				b.id DESC
			LIMIT $3`
		rows, err := tx.Query(ctx, query, access.Space.ID, account.ID, balanceCheckPage)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudieron listar las verificaciones de saldo: %w", err)
		}
		checks, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (BalanceCheck, error) {
			return scanBalanceCheck(row)
		})
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo leer una verificación de saldo: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return checks, nil
}

// balanceCheckColumns es la lista de columnas con las que se lee una verificación. Va con
// balanceCheckFrom.
const balanceCheckColumns = `
				b.id,
				b.account_id,
				b.check_date::text,
				b.real_balance_cents,
				b.computed_balance_cents,
				b.difference_cents,
				b.adjustment_transaction_id::text,
				coalesce(author.name, ''),
				b.created_at`

// balanceCheckFrom es el origen de las consultas de verificaciones: la verificación con quien
// la hizo.
const balanceCheckFrom = `
			FROM balance_checks b
			LEFT JOIN client_directory author
				ON author.id = b.created_by`

// scanBalanceCheck lee una fila con las columnas de balanceCheckColumns.
func scanBalanceCheck(row pgx.Row) (BalanceCheck, error) {
	var check BalanceCheck
	err := row.Scan(
		&check.ID,
		&check.AccountID,
		&check.CheckDate,
		&check.RealBalanceCents,
		&check.ComputedBalanceCents,
		&check.DifferenceCents,
		&check.AdjustmentTransactionID,
		&check.CreatedByName,
		&check.CreatedAt,
	)
	return check, err
}

// balanceCheckLockClass es la clase del candado consultivo que ordena las verificaciones de
// saldo de una misma cuenta. Las clases 8721 y 8722 son del acceso (internal/auth).
const balanceCheckLockClass = 8723

// CheckBalance registra una verificación de saldo de una cuenta: compara el saldo real con el
// calculado ese día y, si se pide ajustar y hay diferencia, crea un movimiento `adjustment` en
// la categoría de sistema «Sin registrar» por la diferencia (sección 8.4). La hacen quienes
// capturan (Titular y Editor). El registro no se cambia después; el ajuste se puede borrar como
// cualquier movimiento.
func (service *Service) CheckBalance(ctx context.Context, caller platform.Caller, spaceID string, accountID string, input BalanceCheckInput) (BalanceCheck, error) {
	var check BalanceCheck
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		account, err := findAccount(ctx, tx, access.Space.ID, accountID, false)
		if err != nil {
			return err
		}
		if account.ArchivedAt != nil {
			return &platform.ConflictError{Message: "La cuenta está archivada: restáurala para verificar su saldo."}
		}
		// Dos verificaciones simultáneas de la misma cuenta (un doble clic, un reintento) se
		// atienden una tras otra: la segunda calcula el saldo ya con el ajuste de la primera y
		// no lo repite. Es un candado consultivo porque el Editor no puede bloquear la fila de la
		// cuenta; dura hasta el final de la transacción.
		const serialize = `SELECT pg_advisory_xact_lock($1, hashtext($2))`
		if _, err := tx.Exec(ctx, serialize, balanceCheckLockClass, account.ID); err != nil {
			return fmt.Errorf("finanzas: no se pudo ordenar la verificación de saldo: %w", err)
		}
		day, err := service.balanceDate(access, account, input.CheckDate, "check_date")
		if err != nil {
			return err
		}
		if !validAmount(input.RealBalanceCents, true) {
			return &platform.ValidationError{Fields: map[string]string{"real_balance_cents": "El saldo real no es válido."}}
		}
		balances, err := accountBalances(ctx, tx, access.Space.ID, day, account.ID)
		if err != nil {
			return err
		}
		computed := balances[account.ID]
		difference := input.RealBalanceCents - computed

		adjustmentID := ""
		if input.Adjust && difference != 0 {
			adjustmentID, err = service.insertAdjustment(ctx, tx, access, account, day, difference)
			if err != nil {
				return err
			}
		}

		id := db.NewID()
		const insert = `
			INSERT INTO balance_checks (
				id,
				client_id,
				space_id,
				account_id,
				check_date,
				real_balance_cents,
				computed_balance_cents,
				difference_cents,
				adjustment_transaction_id
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
		_, err = tx.Exec(ctx, insert,
			id,
			access.Caller.Identity.ClientID,
			access.Space.ID,
			account.ID,
			day,
			input.RealBalanceCents,
			computed,
			difference,
			nullable(adjustmentID),
		)
		if err != nil {
			return err
		}
		after := map[string]any{
			"account_id":                account.ID,
			"check_date":                day,
			"real_balance_cents":        input.RealBalanceCents,
			"computed_balance_cents":    computed,
			"difference_cents":          difference,
			"adjustment_transaction_id": nullable(adjustmentID),
		}
		if err := record(ctx, tx, access, audit.ActionBalanceChecked, audit.EntityBalanceCheck, id, nil, after); err != nil {
			return err
		}
		query := `
			SELECT` + balanceCheckColumns + balanceCheckFrom + `
			WHERE b.id = $1`
		check, err = scanBalanceCheck(tx.QueryRow(ctx, query, id))
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo leer la verificación de saldo: %w", err)
		}
		return nil
	})
	if err != nil {
		return BalanceCheck{}, openingDateError(err, "check_date")
	}
	return check, nil
}

// insertAdjustment crea el movimiento de ajuste de una verificación de saldo y devuelve su
// identificador. difference es real menos calculado: en una cuenta, si es positiva entró dinero
// sin registro; en una tarjeta (donde el saldo es deuda), si es positiva hubo cargos sin
// registro. El ajuste va en «Sin registrar», sin persona, con el origen `adjustment`.
func (service *Service) insertAdjustment(ctx context.Context, tx pgx.Tx, access spaces.Access, account Account, day string, difference int64) (string, error) {
	categoryID, err := systemCategory(ctx, tx, access.Space.ID, SystemUnrecorded)
	if err != nil {
		return "", err
	}
	direction := DirectionIn
	if (difference > 0) == (account.Kind == KindCreditCard) {
		direction = DirectionOut
	}
	amount := difference
	if amount < 0 {
		amount = -amount
	}
	if !validAmount(amount, false) {
		return "", &platform.ValidationError{Fields: map[string]string{"real_balance_cents": "La diferencia es demasiado grande para ajustarla."}}
	}
	id := db.NewID()
	const insert = `
		INSERT INTO transactions (
			id,
			client_id,
			space_id,
			account_id,
			date,
			description,
			merchant_key,
			direction,
			amount_cents,
			type,
			category_id,
			source,
			status
		)
		VALUES ($1, $2, $3, $4, $5, $6, '', $7, $8, $9, $10, $11, $12)`
	_, err = tx.Exec(ctx, insert,
		id,
		access.Caller.Identity.ClientID,
		access.Space.ID,
		account.ID,
		day,
		adjustmentDescription,
		direction,
		amount,
		TypeAdjustment,
		categoryID,
		SourceAdjustment,
		StatusConfirmed,
	)
	if err != nil {
		return "", err
	}
	after := map[string]any{
		"account_id":   account.ID,
		"date":         day,
		"description":  adjustmentDescription,
		"direction":    direction,
		"amount_cents": amount,
		"type":         TypeAdjustment,
		"category_id":  categoryID,
		"source":       SourceAdjustment,
	}
	if err := record(ctx, tx, access, audit.ActionTransactionCreated, audit.EntityTransaction, id, nil, after); err != nil {
		return "", err
	}
	return id, nil
}

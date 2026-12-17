package ledger

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/merchant"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Tipos de movimiento (sección 8.1).
const (
	TypeExpense     = "expense"
	TypeIncome      = "income"
	TypeRefund      = "refund"
	TypeTransfer    = "transfer"
	TypeCardPayment = "card_payment"
	TypeAdjustment  = "adjustment"
	// TypeInstallment es la mensualidad de un plan de meses sin intereses: el calendario de
	// cargos de la tarjeta. No es gasto ni mueve el saldo, porque la compra completa ya lo
	// movió (D-060).
	TypeInstallment = "installment"
)

// Sentidos de un movimiento: sale dinero de la cuenta o entra. En una tarjeta de crédito, lo
// que sale es un cargo (aumenta la deuda) y lo que entra, un pago o una devolución.
const (
	DirectionOut = "out"
	DirectionIn  = "in"
)

// Orígenes de un movimiento: captura completa, rápida, ajustes de saldo y mensualidades de MSI.
const (
	SourceManual      = "manual"
	SourceQuick       = "quick"
	SourceAdjustment  = "adjustment"
	SourceInstallment = "installment"
)

// Estados de un movimiento: los capturados a mano quedan confirmados (sección 8.2).
const (
	StatusConfirmed  = "confirmed"
	StatusToIdentify = "to_identify"
)

// Límites de la captura de movimientos.
const (
	MaxDescriptionLength = 500
	MaxNotesLength       = 2000
	// MaxFutureDays es cuántos días hacia adelante se acepta la fecha de un movimiento: un
	// pago programado cabe, un año equivocado no.
	MaxFutureDays = 366
	// defaultPageSize y maxPageSize son el tamaño de página por omisión y el máximo de la lista.
	defaultPageSize = 50
	maxPageSize     = 200
)

// Límites del tipo de cambio que cabe en la columna numeric(14,6).
var (
	minExchangeRate = big.NewRat(1, 1_000_000)
	maxExchangeRate = big.NewRat(99_999_999_999_999, 1_000_000)
)

// Transaction es un movimiento como lo ve un miembro del espacio, con los nombres de lo que
// referencia para mostrarlo sin más consultas.
type Transaction struct {
	ID              string `json:"id"`
	AccountID       string `json:"account_id"`
	AccountName     string `json:"account_name"`
	AccountKind     string `json:"account_kind"`
	AccountCurrency string `json:"account_currency"`
	// Date es AAAA-MM-DD, en la zona del espacio.
	Date        string `json:"date"`
	Description string `json:"description"`
	MerchantKey string `json:"merchant_key"`
	Notes       string `json:"notes"`
	Direction   string `json:"direction"`
	// AmountCents es el importe en la moneda de la cuenta, siempre positivo.
	AmountCents int64 `json:"amount_cents"`
	// Moneda e importe de la operación, si fue en otra moneda, y el tipo de cambio que
	// resulta (unidades de la moneda de la cuenta por unidad de la otra), como texto decimal.
	OriginalCurrency    *string `json:"original_currency"`
	OriginalAmountCents *int64  `json:"original_amount_cents"`
	ExchangeRate        *string `json:"exchange_rate"`
	Type                string  `json:"type"`
	CategoryID          *string `json:"category_id"`
	CategoryName        string  `json:"category_name"`
	CategoryColor       string  `json:"category_color"`
	PersonID            *string `json:"person_id"`
	PersonName          string  `json:"person_name"`
	PlasticID           *string `json:"plastic_id"`
	IncomeSourceID      *string `json:"income_source_id"`
	IncomeSourceName    string  `json:"income_source_name"`
	IsBusiness          bool    `json:"is_business"`
	Source              string  `json:"source"`
	Status              string  `json:"status"`
	// Datos de la transferencia, si el movimiento es una de sus patas: su clase y la cuenta de
	// la otra pata.
	TransferID             *string `json:"transfer_id"`
	TransferKind           string  `json:"transfer_kind"`
	CounterpartAccountID   *string `json:"counterpart_account_id"`
	CounterpartAccountName string  `json:"counterpart_account_name"`
	// InstallmentPlanID es el plan de meses sin intereses de la compra o de la mensualidad, y
	// InstallmentNumber, el número de la mensualidad (nil en la compra).
	InstallmentPlanID *string `json:"installment_plan_id"`
	InstallmentNumber *int    `json:"installment_number"`
	// CreatedBy es quien lo capturó.
	CreatedBy     string     `json:"created_by"`
	CreatedByName string     `json:"created_by_name"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	DeletedAt     *time.Time `json:"deleted_at"`
	// CanEdit dice si quien consulta puede editarlo o borrarlo (sección 6.2).
	CanEdit bool `json:"can_edit"`
}

// HistoryEntry es un registro de la historia de un movimiento: un cambio, quién lo hizo y
// cuándo. No lleva la dirección IP, que solo ve el Titular en la bitácora del espacio.
type HistoryEntry struct {
	ID        string          `json:"id"`
	CreatedAt time.Time       `json:"created_at"`
	Action    string          `json:"action"`
	ActorName string          `json:"actor_name"`
	Before    json.RawMessage `json:"before"`
	After     json.RawMessage `json:"after"`
}

// TransactionDetail es un movimiento con su historia, de lo más reciente a lo más antiguo.
type TransactionDetail struct {
	Transaction
	History []HistoryEntry `json:"history"`
	// CFDI es el CFDI ligado al movimiento, si lo hay (sección 11).
	CFDI *CFDILink `json:"cfdi"`
}

// TransactionInput son los datos de un movimiento en la captura completa y en la edición (que
// manda todos, como el formulario). En esta etapa se capturan gastos, ingresos y devoluciones;
// las transferencias y los ajustes tienen su propia operación.
type TransactionInput struct {
	Type      string
	AccountID string
	// Date es AAAA-MM-DD. Vacía usa hoy, en la zona del espacio.
	Date        string
	Description string
	Notes       string
	// AmountCents es el importe en la moneda de la cuenta (lo que cobró o abonó).
	AmountCents int64
	// Currency es la moneda de la operación. Vacía usa la de la cuenta; si es otra, hace falta
	// OriginalAmountCents (sección 8.3).
	Currency            string
	OriginalAmountCents int64
	// CategoryID vacío usa, en el alta, la que propongan las reglas o la fuente de ingreso; un
	// gasto o una devolución sin categoría quedan en «Sin categoría».
	CategoryID string
	// PersonID vacío usa, en el alta, la persona del plástico o la de quien captura.
	PersonID       string
	PlasticID      string
	IncomeSourceID string
	// IsBusiness nil usa, en el alta, lo que propongan las reglas o la fuente; en la edición
	// conserva lo que tenía.
	IsBusiness *bool
	// Source es SourceManual (por omisión) o SourceQuick. Solo cuenta en el alta.
	Source string
}

// TransactionFilter son los filtros de la lista de movimientos. Los vacíos no filtran.
type TransactionFilter struct {
	// From y To son fechas AAAA-MM-DD, las dos incluidas.
	From      string
	To        string
	AccountID string
	// CategoryID incluye las subcategorías de la categoría.
	CategoryID string
	PersonID   string
	// Type es un tipo de movimiento; TypeTransfer incluye los pagos de tarjeta.
	Type       string
	IsBusiness *bool
	Source     string
	Status     string
	// Search busca en la descripción, las notas y el comercio; si parece un importe, también
	// por importe.
	Search string
	Cursor string
	Limit  int
}

// TransactionPage es una página de movimientos, de lo más reciente a lo más antiguo.
type TransactionPage struct {
	Items      []Transaction `json:"items"`
	NextCursor string        `json:"next_cursor"`
}

// transactionRow son los valores ya validados de las columnas de un movimiento que se capturan.
type transactionRow struct {
	kind             string
	direction        string
	accountID        string
	date             string
	description      string
	notes            string
	amount           int64
	originalCurrency string
	originalAmount   int64
	exchangeRate     string
	categoryID       string
	personID         string
	plasticID        string
	incomeSourceID   string
	isBusiness       bool
	// ruleID es la regla que propuso la categoría en el alta, para contar su aplicación.
	ruleID string
}

// transactionColumns es la lista de columnas con las que se lee un movimiento. Va con
// transactionFrom.
const transactionColumns = `
			t.id,
			t.account_id,
			a.name,
			a.kind,
			a.currency,
			to_char(t.date, 'YYYY-MM-DD'),
			t.description,
			t.merchant_key,
			t.notes,
			t.direction,
			t.amount_cents,
			coalesce(t.original_currency, ''),
			t.original_amount_cents,
			coalesce(t.exchange_rate::text, ''),
			t.type,
			coalesce(t.category_id::text, ''),
			coalesce(c.name, ''),
			coalesce(c.color, ''),
			coalesce(t.person_id::text, ''),
			coalesce(p.name, ''),
			coalesce(t.plastic_id::text, ''),
			coalesce(t.income_source_id::text, ''),
			coalesce(s.name, ''),
			t.is_business,
			t.source,
			t.status,
			coalesce(t.transfer_id::text, ''),
			coalesce(tr.kind, ''),
			coalesce(other.account_id::text, ''),
			coalesce(other_account.name, ''),
			coalesce(t.installment_plan_id::text, ''),
			t.installment_number,
			coalesce(t.created_by::text, ''),
			coalesce(author.name, ''),
			t.created_at,
			t.updated_at,
			t.deleted_at`

// transactionFrom es el origen de las consultas de movimientos: el movimiento con su cuenta,
// categoría, persona, fuente, transferencia (y la otra pata) y autor.
const transactionFrom = `
		FROM transactions t
		JOIN accounts a
			ON a.id = t.account_id
		LEFT JOIN categories c
			ON c.id = t.category_id
		LEFT JOIN people p
			ON p.id = t.person_id
		LEFT JOIN income_sources s
			ON s.id = t.income_source_id
		LEFT JOIN transfers tr
			ON tr.id = t.transfer_id
		LEFT JOIN transactions other
			ON other.transfer_id = t.transfer_id AND other.id <> t.id
		LEFT JOIN accounts other_account
			ON other_account.id = other.account_id
		LEFT JOIN client_directory author
			ON author.id = t.created_by`

// scanTransaction lee una fila con las columnas de transactionColumns.
func scanTransaction(row pgx.Row) (Transaction, error) {
	var (
		item                                     Transaction
		originalCurrency, rate, category, person string
		plastic, source, transfer, counterpart   string
		plan                                     string
		installment                              *int16
	)
	err := row.Scan(
		&item.ID,
		&item.AccountID,
		&item.AccountName,
		&item.AccountKind,
		&item.AccountCurrency,
		&item.Date,
		&item.Description,
		&item.MerchantKey,
		&item.Notes,
		&item.Direction,
		&item.AmountCents,
		&originalCurrency,
		&item.OriginalAmountCents,
		&rate,
		&item.Type,
		&category,
		&item.CategoryName,
		&item.CategoryColor,
		&person,
		&item.PersonName,
		&plastic,
		&source,
		&item.IncomeSourceName,
		&item.IsBusiness,
		&item.Source,
		&item.Status,
		&transfer,
		&item.TransferKind,
		&counterpart,
		&item.CounterpartAccountName,
		&plan,
		&installment,
		&item.CreatedBy,
		&item.CreatedByName,
		&item.CreatedAt,
		&item.UpdatedAt,
		&item.DeletedAt,
	)
	item.OriginalCurrency = textOrNil(originalCurrency)
	item.ExchangeRate = textOrNil(rate)
	item.CategoryID = textOrNil(category)
	item.PersonID = textOrNil(person)
	item.PlasticID = textOrNil(plastic)
	item.IncomeSourceID = textOrNil(source)
	item.TransferID = textOrNil(transfer)
	item.CounterpartAccountID = textOrNil(counterpart)
	item.InstallmentPlanID = textOrNil(plan)
	if installment != nil {
		number := int(*installment)
		item.InstallmentNumber = &number
	}
	return item, err
}

// findTransaction lee un movimiento del espacio, también si está borrado. lock bloquea su fila
// (solo se concede a quien puede editarlo). Devuelve platform.ErrNotFound si no existe ahí.
func findTransaction(ctx context.Context, tx pgx.Tx, spaceID string, id string, lock bool) (Transaction, error) {
	if !db.IsUUID(id) {
		return Transaction{}, platform.ErrNotFound
	}
	query := `
		SELECT` + transactionColumns + transactionFrom + `
		WHERE t.space_id = $1
		  AND t.id = $2`
	if lock {
		query += `
		FOR UPDATE OF t`
	}
	item, err := scanTransaction(tx.QueryRow(ctx, query, spaceID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Transaction{}, platform.ErrNotFound
	}
	if err != nil {
		return Transaction{}, fmt.Errorf("finanzas: no se pudo leer el movimiento: %w", err)
	}
	return item, nil
}

// canEdit dice si quien entró al espacio puede editar o borrar un movimiento: el Titular,
// cualquiera; el Editor, los que él capturó (sección 6.2). La base aplica la misma regla.
func canEdit(access spaces.Access, item Transaction) bool {
	role := access.Space.Role
	if role.Can(spaces.ActionEditOthersMovements) {
		return true
	}
	return role.Can(spaces.ActionEditOwnMovements) && item.CreatedBy == access.Caller.Identity.UserID
}

// Transactions devuelve una página de los movimientos vivos de un espacio con los filtros
// dados, de lo más reciente a lo más antiguo. Los ve cualquier miembro.
func (service *Service) Transactions(ctx context.Context, caller platform.Caller, spaceID string, filter TransactionFilter) (TransactionPage, error) {
	query, arguments, limit, err := transactionQuery(filter)
	if err != nil {
		return TransactionPage{}, err
	}
	page := TransactionPage{Items: []Transaction{}}
	err = service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		rows, err := tx.Query(ctx, query, append([]any{access.Space.ID}, arguments...)...)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudieron listar los movimientos: %w", err)
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Transaction, error) {
			return scanTransaction(row)
		})
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo leer un movimiento: %w", err)
		}
		if len(items) > limit {
			last := items[limit-1]
			page.NextCursor = encodeTransactionCursor(last)
			items = items[:limit]
		}
		for index := range items {
			items[index].CanEdit = canEdit(access, items[index])
		}
		page.Items = items
		return nil
	})
	if err != nil {
		return TransactionPage{}, err
	}
	return page, nil
}

// transactionQuery arma la consulta de la lista con sus argumentos (sin el del espacio, que va
// primero) y el tamaño de página. Valida los filtros.
func transactionQuery(filter TransactionFilter) (string, []any, int, error) {
	problems := newProblems()
	dateFilter := func(field string, text string) any {
		if text == "" {
			return nil
		}
		date, ok := parseDate(text)
		if !ok {
			problems.add(field, "La fecha no es válida (AAAA-MM-DD).")
			return nil
		}
		return date.Format(time.DateOnly)
	}
	idFilter := func(field string, id string) any {
		if id == "" {
			return nil
		}
		if !db.IsUUID(id) {
			problems.add(field, "El identificador no es válido.")
			return nil
		}
		return id
	}
	oneOf := func(field string, value string, allowed ...string) any {
		if value == "" {
			return nil
		}
		for _, candidate := range allowed {
			if value == candidate {
				return value
			}
		}
		problems.add(field, "El valor no es válido.")
		return nil
	}

	from := dateFilter("from", filter.From)
	to := dateFilter("to", filter.To)
	account := idFilter("account_id", filter.AccountID)
	category := idFilter("category_id", filter.CategoryID)
	person := idFilter("person_id", filter.PersonID)
	kind := oneOf("type", filter.Type, TypeExpense, TypeIncome, TypeRefund, TypeTransfer, TypeAdjustment)
	source := oneOf("source", filter.Source, SourceManual, SourceQuick, SourceAdjustment)
	status := oneOf("status", filter.Status, StatusConfirmed, StatusToIdentify)
	var business any
	if filter.IsBusiness != nil {
		business = *filter.IsBusiness
	}

	var text, merchantText, amount any
	if search := strings.TrimSpace(filter.Search); search != "" {
		text = "%" + likeEscaper.Replace(search) + "%"
		if key := merchant.Key(search); key != "" {
			merchantText = "%" + likeEscaper.Replace(key) + "%"
		}
		if cents, ok := parseAmount(search); ok {
			amount = cents
		}
	}

	var cursorDate, cursorCreated, cursorID any
	if filter.Cursor != "" {
		date, created, id, err := decodeTransactionCursor(filter.Cursor)
		if err != nil {
			problems.add("cursor", "El cursor de paginación no es válido.")
		} else {
			cursorDate, cursorCreated, cursorID = date, created, id
		}
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = defaultPageSize
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	if err := problems.err(); err != nil {
		return "", nil, 0, err
	}

	query := `
		SELECT` + transactionColumns + transactionFrom + `
		WHERE t.space_id = $1
		  AND t.deleted_at IS NULL
		  AND t.type <> 'installment'
		  AND ($2::date IS NULL OR t.date >= $2)
		  AND ($3::date IS NULL OR t.date <= $3)
		  AND ($4::uuid IS NULL OR t.account_id = $4)
		  AND ($5::uuid IS NULL OR t.category_id = $5 OR c.parent_id = $5)
		  AND ($6::uuid IS NULL OR t.person_id = $6)
		  AND (
				$7::text IS NULL
				OR t.type = $7
				OR ($7 = 'transfer' AND t.type = 'card_payment')
		  )
		  AND ($8::boolean IS NULL OR t.is_business = $8)
		  AND ($9::text IS NULL OR t.source = $9)
		  AND ($10::text IS NULL OR t.status = $10)
		  AND (
				$11::text IS NULL
				OR t.description ILIKE $11
				OR t.notes ILIKE $11
				OR t.merchant_key LIKE $12
				OR t.amount_cents = $13
				OR t.original_amount_cents = $13
		  )
		  AND ($14::date IS NULL OR (t.date, t.created_at, t.id) < ($14, $15, $16::uuid))
		ORDER BY
			t.date DESC,
			t.created_at DESC,
			t.id DESC
		LIMIT $17`
	arguments := []any{
		from, to, account, category, person, kind, business, source, status,
		text, merchantText, amount,
		cursorDate, cursorCreated, cursorID,
		limit + 1,
	}
	return query, arguments, limit, nil
}

// likeEscaper escapa los comodines de LIKE en un texto de búsqueda.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// parseAmount lee un importe escrito por el usuario («245.50», «$1,245.5», «300») en
// centavos. Devuelve false si el texto no es un importe.
func parseAmount(text string) (int64, bool) {
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "$"))
	text = strings.ReplaceAll(text, ",", "")
	if text == "" {
		return 0, false
	}
	whole, fraction, hasFraction := strings.Cut(text, ".")
	if whole == "" || len(whole) > 12 || (hasFraction && (fraction == "" || len(fraction) > 2)) {
		return 0, false
	}
	for _, character := range whole + fraction {
		if character < '0' || character > '9' {
			return 0, false
		}
	}
	for len(fraction) < 2 {
		fraction += "0"
	}
	var cents int64
	for _, character := range whole + fraction {
		cents = cents*10 + int64(character-'0')
	}
	return cents, cents > 0
}

// encodeTransactionCursor arma el cursor de la página siguiente a partir del último movimiento
// de la página.
func encodeTransactionCursor(last Transaction) string {
	key := last.Date + "|" + last.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + last.ID
	return base64.RawURLEncoding.EncodeToString([]byte(key))
}

// decodeTransactionCursor lee un cursor de encodeTransactionCursor.
func decodeTransactionCursor(cursor string) (string, time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", time.Time{}, "", err
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 3 {
		return "", time.Time{}, "", errors.New("cursor incompleto")
	}
	date, ok := parseDate(parts[0])
	if !ok {
		return "", time.Time{}, "", errors.New("fecha inválida")
	}
	created, err := time.Parse(time.RFC3339Nano, parts[1])
	if err != nil {
		return "", time.Time{}, "", err
	}
	if !db.IsUUID(parts[2]) {
		return "", time.Time{}, "", errors.New("identificador inválido")
	}
	return date.Format(time.DateOnly), created, parts[2], nil
}

// Transaction devuelve un movimiento del espacio (también si está borrado) con su historia.
func (service *Service) Transaction(ctx context.Context, caller platform.Caller, spaceID string, transactionID string) (TransactionDetail, error) {
	var detail TransactionDetail
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		item, err := findTransaction(ctx, tx, access.Space.ID, transactionID, false)
		if err != nil {
			return err
		}
		item.CanEdit = canEdit(access, item)
		history, err := transactionHistory(ctx, tx, access.Space.ID, item)
		if err != nil {
			return err
		}
		link, err := transactionCFDI(ctx, tx, access.Space.ID, item.ID)
		if err != nil {
			return err
		}
		detail = TransactionDetail{Transaction: item, History: history, CFDI: link}
		return nil
	})
	return detail, err
}

// transactionHistory lee los registros de bitácora de un movimiento y, si es pata de una
// transferencia, los de la transferencia. La política de la tabla deja verlos a cualquier
// miembro del espacio.
func transactionHistory(ctx context.Context, tx pgx.Tx, spaceID string, item Transaction) ([]HistoryEntry, error) {
	const query = `
		SELECT
			a.id,
			a.created_at,
			a.action,
			coalesce(actor.name, ''),
			a.before,
			a.after
		FROM audit_log a
		LEFT JOIN client_directory actor
			ON actor.id = a.user_id
		WHERE a.space_id = $1
		  AND (
				(a.entity = 'transaction' AND a.entity_id = $2)
				OR (a.entity = 'transfer' AND a.entity_id = $3::uuid)
		  )
		ORDER BY a.created_at DESC, a.id DESC`
	rows, err := tx.Query(ctx, query, spaceID, item.ID, nullable(textOf(item.TransferID)))
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer la historia del movimiento: %w", err)
	}
	history, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (HistoryEntry, error) {
		var (
			entry         HistoryEntry
			before, after []byte
		)
		err := row.Scan(&entry.ID, &entry.CreatedAt, &entry.Action, &entry.ActorName, &before, &after)
		entry.Before = rawOrNil(before)
		entry.After = rawOrNil(after)
		return entry, err
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer la historia del movimiento: %w", err)
	}
	return history, nil
}

// rawOrNil deja un JSON vacío de la base como null en la respuesta.
func rawOrNil(data []byte) json.RawMessage {
	if len(data) == 0 {
		return nil
	}
	return json.RawMessage(data)
}

// CreateTransaction captura un gasto, un ingreso o una devolución. Lo hacen el Titular y el
// Editor. Los movimientos capturados a mano quedan confirmados (sección 8.2).
func (service *Service) CreateTransaction(ctx context.Context, caller platform.Caller, spaceID string, input TransactionInput) (Transaction, error) {
	var created Transaction
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		source := input.Source
		switch source {
		case "":
			source = SourceManual
		case SourceManual, SourceQuick:
		default:
			problems.add("source", "El origen no es válido.")
		}
		row := service.checkTransaction(ctx, tx, access, input, nil, problems)
		if err := problems.err(); err != nil {
			return err
		}
		id, err := insertTransaction(ctx, tx, access, row, source, "")
		if err != nil {
			return err
		}
		created, err = findTransaction(ctx, tx, access.Space.ID, id, false)
		created.CanEdit = true
		return err
	})
	if err != nil {
		return Transaction{}, openingDateError(err, "date")
	}
	return created, nil
}

// insertTransaction guarda un gasto, un ingreso o una devolución ya validados, confirmado, y
// anota su alta en la bitácora (con la regla que propuso la categoría, si la hubo, cuya cuenta
// de aplicaciones sube). planID liga la compra a su plan de MSI; vacío si no tiene. Devuelve el
// identificador del movimiento.
func insertTransaction(ctx context.Context, tx pgx.Tx, access spaces.Access, row transactionRow, source string, planID string) (string, error) {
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
			notes,
			direction,
			amount_cents,
			original_currency,
			original_amount_cents,
			exchange_rate,
			type,
			category_id,
			person_id,
			plastic_id,
			income_source_id,
			is_business,
			source,
			status,
			installment_plan_id
		)
		VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
			$11, $12, $13::numeric, $14, $15, $16, $17, $18, $19, $20, $21, $22
		)`
	_, err := tx.Exec(ctx, insert,
		id,
		access.Caller.Identity.ClientID,
		access.Space.ID,
		row.accountID,
		row.date,
		row.description,
		merchant.Key(row.description),
		row.notes,
		row.direction,
		row.amount,
		nullable(row.originalCurrency),
		int64OrNil(positiveOrNil(row.originalAmount)),
		nullable(row.exchangeRate),
		row.kind,
		nullable(row.categoryID),
		nullable(row.personID),
		nullable(row.plasticID),
		nullable(row.incomeSourceID),
		row.isBusiness,
		source,
		StatusConfirmed,
		nullable(planID),
	)
	if err != nil {
		return "", err
	}
	after := row.fields()
	after["source"] = source
	if planID != "" {
		after["installment_plan_id"] = planID
	}
	if row.ruleID != "" {
		after["rule_id"] = row.ruleID
		if err := countRuleHit(ctx, tx, row.ruleID); err != nil {
			return "", err
		}
	}
	if err := record(ctx, tx, access, audit.ActionTransactionCreated, audit.EntityTransaction, id, nil, after); err != nil {
		return "", err
	}
	return id, nil
}

// UpdateTransaction cambia un gasto, un ingreso o una devolución. El Titular cambia cualquiera;
// el Editor, solo los que él capturó. Las patas de una transferencia se cambian desde la
// transferencia; los ajustes de saldo, las mensualidades de MSI y los abonos sin cuenta de
// origen no se editan. La compra de un plan de MSI no cambia de importe, fecha, moneda ni
// cuenta mientras tenga plan (D-060).
func (service *Service) UpdateTransaction(ctx context.Context, caller platform.Caller, spaceID string, transactionID string, input TransactionInput) (Transaction, error) {
	updated, err := service.changeTransaction(ctx, caller, spaceID, transactionID, func(tx pgx.Tx, access spaces.Access, current Transaction) error {
		switch {
		case current.DeletedAt != nil:
			return &platform.ConflictError{Message: "El movimiento está borrado: restáuralo para cambiarlo."}
		case current.TransferID != nil:
			return &platform.ConflictError{Message: "Este movimiento es parte de una transferencia: cámbialo desde la transferencia."}
		case current.Type == TypeAdjustment:
			return &platform.ConflictError{Message: "Un ajuste de saldo no se edita: bórralo y vuelve a verificar el saldo."}
		case current.Type == TypeInstallment:
			return &platform.ConflictError{Message: "Una mensualidad de meses sin intereses se cambia desde su plan."}
		case current.Type == TypeCardPayment:
			return &platform.ConflictError{Message: "Un abono a la tarjeta no se edita: bórralo y captúralo de nuevo."}
		}
		problems := newProblems()
		row := service.checkTransaction(ctx, tx, access, input, &current, problems)
		if current.InstallmentPlanID != nil {
			checkPlanPurchase(current, row, problems)
		}
		// Un movimiento ligado a un CFDI no cambia de tipo: el CFDI quedaría ligado a un ingreso
		// siendo un gasto, o al revés. El importe y lo demás sí cambian (D-077).
		if row.kind != current.Type {
			link, err := transactionCFDI(ctx, tx, access.Space.ID, current.ID)
			if err != nil {
				return err
			}
			if link != nil {
				problems.add("type", "Este movimiento está ligado a un CFDI: suéltalo desde el CFDI antes de cambiar el tipo.")
			}
		}
		if err := problems.err(); err != nil {
			return err
		}
		// Un movimiento «Por identificar» queda confirmado al tener categoría y persona.
		uncategorized, err := systemCategory(ctx, tx, access.Space.ID, SystemUncategorized)
		if err != nil {
			return err
		}
		status := identifiedStatus(current.Status, row.categoryID, row.personID, uncategorized)
		before := transactionFieldsOf(current)
		after := row.fields()
		if status != current.Status {
			before["status"], after["status"] = current.Status, status
		}
		if _, changed := audit.Changes(before, after); changed == nil {
			return nil
		}
		const save = `
			UPDATE transactions
			SET
				status = $18,
				account_id = $2,
				date = $3,
				description = $4,
				merchant_key = $5,
				notes = $6,
				direction = $7,
				amount_cents = $8,
				original_currency = $9,
				original_amount_cents = $10,
				exchange_rate = $11::numeric,
				type = $12,
				category_id = $13,
				person_id = $14,
				plastic_id = $15,
				income_source_id = $16,
				is_business = $17
			WHERE id = $1`
		_, err = tx.Exec(ctx, save,
			current.ID,
			row.accountID,
			row.date,
			row.description,
			merchant.Key(row.description),
			row.notes,
			row.direction,
			row.amount,
			nullable(row.originalCurrency),
			int64OrNil(positiveOrNil(row.originalAmount)),
			nullable(row.exchangeRate),
			row.kind,
			nullable(row.categoryID),
			nullable(row.personID),
			nullable(row.plasticID),
			nullable(row.incomeSourceID),
			row.isBusiness,
			status,
		)
		if err != nil {
			return err
		}
		_, err = recordChanges(ctx, tx, access, audit.ActionTransactionUpdated, audit.EntityTransaction, current.ID, before, after)
		return err
	})
	return updated, statementLinkError(openingDateError(err, "date"), "account_id")
}

// DeleteTransaction borra un movimiento (borrado lógico: queda en la base con su historia y se
// puede restaurar). Si es pata de una transferencia, se borran las dos. Borrar uno ya borrado
// no hace nada.
func (service *Service) DeleteTransaction(ctx context.Context, caller platform.Caller, spaceID string, transactionID string) (Transaction, error) {
	return service.changeTransaction(ctx, caller, spaceID, transactionID, func(tx pgx.Tx, access spaces.Access, current Transaction) error {
		if current.DeletedAt != nil {
			return nil
		}
		if err := checkOutsidePlan(current); err != nil {
			return err
		}
		return service.setDeleted(ctx, tx, access, current, true)
	})
}

// checkOutsidePlan rechaza borrar o restaurar suelto un movimiento de un plan de meses sin
// intereses: la compra y sus mensualidades se borran juntas, desde el plan (D-060).
func checkOutsidePlan(current Transaction) error {
	switch {
	case current.Type == TypeInstallment:
		return &platform.ConflictError{Message: "Una mensualidad de meses sin intereses se cambia desde su plan."}
	case current.InstallmentPlanID != nil:
		return &platform.ConflictError{Message: "Esta compra es a meses sin intereses: bórrala desde su plan."}
	}
	return nil
}

// checkPlanPurchase revisa que la edición de la compra de un plan de meses sin intereses no
// cambie lo que fija su calendario: importe, fecha, moneda, cuenta y tipo (D-060). Lo demás
// (categoría, persona, descripción, notas, negocio) sí se cambia.
func checkPlanPurchase(current Transaction, row transactionRow, problems *problems) {
	const message = "La compra es a meses sin intereses: para cambiar esto, borra el plan y captúralo de nuevo."
	original := int64(0)
	if current.OriginalAmountCents != nil {
		original = *current.OriginalAmountCents
	}
	switch {
	case row.kind != current.Type:
		problems.add("type", message)
	case row.accountID != "" && row.accountID != current.AccountID:
		problems.add("account_id", message)
	case row.date != "" && row.date != current.Date:
		problems.add("date", message)
	case row.amount != 0 && row.amount != current.AmountCents:
		problems.add("amount_cents", message)
	case row.originalCurrency != textOf(current.OriginalCurrency) || row.originalAmount != original:
		problems.add("currency", message)
	}
}

// RestoreTransaction restaura un movimiento borrado (con su otra pata, si es de una
// transferencia). Restaurar uno vivo no hace nada.
func (service *Service) RestoreTransaction(ctx context.Context, caller platform.Caller, spaceID string, transactionID string) (Transaction, error) {
	restored, err := service.changeTransaction(ctx, caller, spaceID, transactionID, func(tx pgx.Tx, access spaces.Access, current Transaction) error {
		if current.DeletedAt == nil {
			return nil
		}
		if err := checkOutsidePlan(current); err != nil {
			return err
		}
		return service.setDeleted(ctx, tx, access, current, false)
	})
	return restored, statementLinkError(openingDateError(err, ""), "")
}

// checkRestorable revisa que un movimiento borrado, o cualquiera de las patas de su
// transferencia, no quede antes del inicio de su cuenta: mientras estaba borrado el Titular
// pudo mover esa fecha, y un movimiento anterior no contaría en el saldo pero sí en el tablero.
func checkRestorable(ctx context.Context, tx pgx.Tx, spaceID string, current Transaction) error {
	const query = `
		SELECT
			a.name,
			to_char(a.opening_date, 'YYYY-MM-DD')
		FROM transactions AS t
		JOIN accounts AS a
			ON a.id = t.account_id
		WHERE t.space_id = $1
		  AND (t.id = $2 OR t.transfer_id = $3)
		  AND t.date < a.opening_date
		LIMIT 1`
	var name, opening string
	err := tx.QueryRow(ctx, query, spaceID, current.ID, current.TransferID).Scan(&name, &opening)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("finanzas: no se pudo revisar el inicio de la cuenta: %w", err)
	}
	return &platform.ConflictError{
		Message: fmt.Sprintf("La cuenta «%s» ahora empieza el %s y el movimiento es anterior: cambia el inicio de la cuenta para restaurarlo.", name, opening),
	}
}

// setDeleted borra o restaura un movimiento, o las dos patas de su transferencia, y lo anota
// en la bitácora. Antes de restaurar revisa que quepa en las fechas de sus cuentas.
func (service *Service) setDeleted(ctx context.Context, tx pgx.Tx, access spaces.Access, current Transaction, deleted bool) error {
	var deletedAt any
	if deleted {
		deletedAt = service.now()
	} else if err := checkRestorable(ctx, tx, access.Space.ID, current); err != nil {
		return err
	}
	if current.TransferID == nil {
		const save = `
			UPDATE transactions
			SET deleted_at = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, save, current.ID, deletedAt); err != nil {
			return err
		}
		action := audit.ActionTransactionRestored
		if deleted {
			action = audit.ActionTransactionDeleted
		}
		return record(ctx, tx, access, action, audit.EntityTransaction, current.ID, nil, nil)
	}
	const saveLegs = `
		UPDATE transactions
		SET deleted_at = $2
		WHERE space_id = $3
		  AND transfer_id = $1`
	result, err := tx.Exec(ctx, saveLegs, *current.TransferID, deletedAt, access.Space.ID)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 2 {
		// La otra pata la capturó alguien más y el Editor no la puede tocar: no se deja una
		// transferencia a medias (la base tampoco lo permitiría al confirmar).
		return spaces.ErrForbidden
	}
	action := audit.ActionTransferRestored
	if deleted {
		action = audit.ActionTransferDeleted
	}
	return record(ctx, tx, access, action, audit.EntityTransfer, *current.TransferID, nil, nil)
}

// changeTransaction es el molde de los cambios a un movimiento: entra al espacio con permiso de
// editar lo propio, revisa que quien llama pueda tocar este movimiento, lo bloquea, corre el
// cambio y lo devuelve como quedó.
func (service *Service) changeTransaction(ctx context.Context, caller platform.Caller, spaceID string, transactionID string, work func(tx pgx.Tx, access spaces.Access, current Transaction) error) (Transaction, error) {
	var updated Transaction
	need := spaces.Need{Action: spaces.ActionEditOwnMovements, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		current, err := findTransaction(ctx, tx, access.Space.ID, transactionID, false)
		if err != nil {
			return err
		}
		if !canEdit(access, current) {
			return spaces.ErrForbidden
		}
		// Ahora sí se bloquea: la base solo deja bloquear lo que el usuario puede cambiar.
		current, err = findTransaction(ctx, tx, access.Space.ID, transactionID, true)
		if err != nil {
			return err
		}
		if err := work(tx, access, current); err != nil {
			return err
		}
		updated, err = findTransaction(ctx, tx, access.Space.ID, transactionID, false)
		updated.CanEdit = true
		return err
	})
	if err != nil {
		return Transaction{}, err
	}
	return updated, nil
}

// checkTransaction valida los datos de un gasto, un ingreso o una devolución y los deja listos
// para guardarse. current es el movimiento como está (nil en el alta): lo que ya usa se le
// permite conservar aunque se haya archivado, y los valores por omisión solo se aplican en el
// alta. Los problemas (y una falla de la base, si la hay) se anotan en problems.
func (service *Service) checkTransaction(ctx context.Context, tx pgx.Tx, access spaces.Access, input TransactionInput, current *Transaction, problems *problems) transactionRow {
	spaceID := access.Space.ID
	row := transactionRow{kind: input.Type}
	switch input.Type {
	case TypeExpense:
		row.direction = DirectionOut
	case TypeIncome, TypeRefund:
		row.direction = DirectionIn
	default:
		problems.add("type", "Elige si es gasto, ingreso o devolución.")
		row.kind, row.direction = TypeExpense, DirectionOut
	}

	// La cuenta. En el alta de un ingreso sin cuenta, la que propone su fuente (sección 8.2).
	var account Account
	accountFound := false
	accountID := input.AccountID
	if accountID == "" && current == nil && input.Type == TypeIncome && input.IncomeSourceID != "" {
		proposed, err := incomeSourceAccount(ctx, tx, spaceID, input.IncomeSourceID)
		problems.addError("account_id", err)
		accountID = proposed
	}
	if accountID == "" {
		problems.add("account_id", "Elige la cuenta.")
	} else {
		found, err := findAccount(ctx, tx, spaceID, accountID, false)
		switch {
		case errors.Is(err, platform.ErrNotFound):
			problems.add("account_id", "Elige una cuenta del espacio.")
		case err != nil:
			problems.addError("account_id", err)
		case found.ArchivedAt != nil && (current == nil || current.AccountID != found.ID):
			problems.add("account_id", "Esa cuenta está archivada.")
		default:
			account, accountFound = found, true
			row.accountID = found.ID
		}
	}

	// La fecha, entre el inicio de la cuenta y un año adelante.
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
	if accountFound && row.date != "" && row.date < account.OpeningDate {
		problems.add("date", fmt.Sprintf("La cuenta «%s» empieza el %s: el movimiento no puede ser anterior.", account.Name, account.OpeningDate))
	}

	// El importe y la moneda (sección 8.3).
	if input.AmountCents <= 0 || !validAmount(input.AmountCents, false) {
		problems.add("amount_cents", "Escribe un importe mayor que cero.")
	} else {
		row.amount = input.AmountCents
	}
	if accountFound {
		currency := strings.ToUpper(strings.TrimSpace(input.Currency))
		if currency != "" && currency != account.Currency {
			kept := ""
			if current != nil {
				kept = textOf(current.OriginalCurrency)
			}
			problems.addError("currency", checkCurrency(ctx, tx, currency, kept))
			switch {
			case input.OriginalAmountCents <= 0 || !validAmount(input.OriginalAmountCents, false):
				problems.add("original_amount_cents", fmt.Sprintf("Escribe el importe en %s.", currency))
			case row.amount > 0:
				rate := big.NewRat(row.amount, input.OriginalAmountCents)
				if rate.Cmp(minExchangeRate) < 0 || rate.Cmp(maxExchangeRate) > 0 {
					problems.add("original_amount_cents", "El tipo de cambio que resulta de los dos importes no es razonable.")
				} else {
					row.originalCurrency = currency
					row.originalAmount = input.OriginalAmountCents
					row.exchangeRate = rate.FloatString(6)
				}
			}
		}
	}

	// Descripción y notas.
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

	// Fuente de ingreso: solo en ingresos.
	var incomeSource *incomeSourceDefaults
	if input.IncomeSourceID != "" {
		if row.kind != TypeIncome {
			problems.add("income_source_id", "Solo los ingresos llevan fuente.")
		} else {
			kept := ""
			if current != nil {
				kept = textOf(current.IncomeSourceID)
			}
			found, err := findIncomeSourceDefaults(ctx, tx, spaceID, input.IncomeSourceID, kept)
			problems.addError("income_source_id", err)
			if err == nil {
				incomeSource = &found
				row.incomeSourceID = found.id
			}
		}
	}

	// Plástico: solo en tarjetas, de la misma tarjeta.
	var plastic *Plastic
	if input.PlasticID != "" && accountFound {
		if account.Kind != KindCreditCard {
			problems.add("plastic_id", "Solo los cargos a tarjeta de crédito llevan plástico.")
		} else {
			found, err := findPlastic(ctx, tx, spaceID, account.ID, input.PlasticID, false)
			kept := current != nil && textOf(current.PlasticID) == input.PlasticID
			switch {
			case errors.Is(err, platform.ErrNotFound):
				problems.add("plastic_id", "Elige un plástico de esta tarjeta.")
			case err != nil:
				problems.addError("plastic_id", err)
			case found.ArchivedAt != nil && !kept:
				problems.add("plastic_id", "Ese plástico está archivado.")
			default:
				plastic = &found
				row.plasticID = found.ID
			}
		}
	}

	// Lo que proponen las reglas del espacio o las palabras clave de intereses y comisiones
	// (sección 8.5): solo en el alta, si no se eligió categoría ni fuente de ingreso (la fuente
	// elegida trae su propia categoría y marca de negocio).
	var proposed proposal
	if current == nil && input.CategoryID == "" && incomeSource == nil && row.accountID != "" {
		found, err := propose(ctx, tx, spaceID, row.kind, row.accountID, row.description)
		problems.addError("category_id", err)
		proposed = found
		row.ruleID = found.ruleID
	}

	// Persona: la elegida o, en el alta, la del plástico, la de la regla o la de quien captura.
	switch {
	case input.PersonID != "":
		kept := ""
		if current != nil {
			kept = textOf(current.PersonID)
		}
		problems.addError("person_id", checkPerson(ctx, tx, spaceID, input.PersonID, kept))
		row.personID = input.PersonID
	case current != nil:
	case plastic != nil:
		row.personID = plastic.PersonID
	case proposed.personID != "":
		row.personID = proposed.personID
	case row.kind != TypeIncome:
		person, err := personOfUser(ctx, tx, spaceID, access.Caller.Identity.UserID)
		problems.addError("person_id", err)
		row.personID = person
	}

	// Categoría: la elegida, la de la fuente de ingreso, la propuesta por las reglas o, en un
	// gasto o devolución, «Sin categoría».
	categoryKind := CategoryExpense
	if row.kind == TypeIncome {
		categoryKind = CategoryIncome
	}
	switch {
	case input.CategoryID != "":
		found, err := findCategory(ctx, tx, spaceID, input.CategoryID, false)
		kept := current != nil && textOf(current.CategoryID) == input.CategoryID
		switch {
		case errors.Is(err, platform.ErrNotFound):
			problems.add("category_id", "Elige una categoría del espacio.")
		case err != nil:
			problems.addError("category_id", err)
		case found.Kind != categoryKind && categoryKind == CategoryIncome:
			problems.add("category_id", "Un ingreso lleva una categoría de ingreso.")
		case found.Kind != categoryKind:
			problems.add("category_id", "Un gasto o una devolución llevan una categoría de gasto.")
		case found.ArchivedAt != nil && !kept:
			problems.add("category_id", "Esa categoría está archivada.")
		default:
			row.categoryID = found.ID
		}
	case incomeSource != nil && incomeSource.categoryID != "" && current == nil:
		row.categoryID = incomeSource.categoryID
	case proposed.categoryID != "":
		row.categoryID = proposed.categoryID
	case categoryKind == CategoryExpense:
		id, err := systemCategory(ctx, tx, spaceID, SystemUncategorized)
		problems.addError("category_id", err)
		row.categoryID = id
	}

	// Negocio o personal (sección 8.6).
	switch {
	case input.IsBusiness != nil:
		row.isBusiness = *input.IsBusiness
	case current != nil:
		row.isBusiness = current.IsBusiness
	case incomeSource != nil:
		row.isBusiness = incomeSource.isBusiness
	case proposed.isBusiness != nil:
		row.isBusiness = *proposed.isBusiness
	}
	return row
}

// incomeSourceDefaults es lo que una fuente de ingreso propone al capturar un ingreso.
type incomeSourceDefaults struct {
	id         string
	categoryID string
	isBusiness bool
}

// findIncomeSourceDefaults lee una fuente de ingreso del espacio. kept es la fuente que el
// movimiento ya tiene: esa se acepta aunque se haya archivado.
func findIncomeSourceDefaults(ctx context.Context, tx pgx.Tx, spaceID string, id string, kept string) (incomeSourceDefaults, error) {
	if !db.IsUUID(id) {
		return incomeSourceDefaults{}, problem("Elige una fuente de ingreso del espacio.")
	}
	const query = `
		SELECT
			s.id,
			coalesce(c.id::text, ''),
			s.is_business,
			s.archived_at IS NOT NULL
		FROM income_sources s
		LEFT JOIN categories c
			ON c.id = s.category_id
			AND c.archived_at IS NULL
		WHERE s.space_id = $1
		  AND s.id = $2`
	var (
		found    incomeSourceDefaults
		archived bool
	)
	err := tx.QueryRow(ctx, query, spaceID, id).Scan(&found.id, &found.categoryID, &found.isBusiness, &archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return incomeSourceDefaults{}, problem("Elige una fuente de ingreso del espacio.")
	}
	if err != nil {
		return incomeSourceDefaults{}, fmt.Errorf("finanzas: no se pudo leer la fuente de ingreso: %w", err)
	}
	if archived && id != kept {
		return incomeSourceDefaults{}, problem("Esa fuente de ingreso está archivada.")
	}
	return found, nil
}

// personOfUser devuelve la persona en uso de un usuario en el espacio, o vacío si no tiene.
func personOfUser(ctx context.Context, tx pgx.Tx, spaceID string, userID string) (string, error) {
	const query = `
		SELECT id
		FROM people
		WHERE space_id = $1
		  AND user_id = $2
		  AND archived_at IS NULL`
	var id string
	err := tx.QueryRow(ctx, query, spaceID, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("finanzas: no se pudo leer la persona del usuario: %w", err)
	}
	return id, nil
}

// systemCategory devuelve el identificador de una categoría de sistema del espacio.
func systemCategory(ctx context.Context, tx pgx.Tx, spaceID string, key string) (string, error) {
	const query = `
		SELECT id
		FROM categories
		WHERE space_id = $1
		  AND system_key = $2`
	var id string
	if err := tx.QueryRow(ctx, query, spaceID, key).Scan(&id); err != nil {
		return "", fmt.Errorf("finanzas: no se encontró la categoría de sistema %s: %w", key, err)
	}
	return id, nil
}

// cleanFreeText deja un texto libre (descripción o notas) listo para guardarse: sin espacios
// alrededor y sin caracteres de control (salvo saltos de línea y tabuladores si multiline).
// Puede quedar vacío. Devuelve false si pasa del largo.
func cleanFreeText(text string, maxLength int, multiline bool) (string, bool) {
	cleaned := strings.Map(func(character rune) rune {
		switch {
		case multiline && (character == '\n' || character == '\t'):
			return character
		case unicode.IsControl(character), character == utf8.RuneError:
			return ' '
		default:
			return character
		}
	}, text)
	if !multiline {
		cleaned = strings.Join(strings.Fields(cleaned), " ")
	}
	cleaned = strings.TrimSpace(cleaned)
	return cleaned, utf8.RuneCountInString(cleaned) <= maxLength
}

// positiveOrNil devuelve nil para cero, para guardar NULL en un importe que no aplica.
func positiveOrNil(value int64) *int64 {
	if value <= 0 {
		return nil
	}
	return &value
}

// fields son los campos del movimiento que guarda la bitácora.
func (row transactionRow) fields() map[string]any {
	return map[string]any{
		"type":                  row.kind,
		"account_id":            row.accountID,
		"date":                  row.date,
		"description":           row.description,
		"notes":                 row.notes,
		"amount_cents":          row.amount,
		"original_currency":     nullable(row.originalCurrency),
		"original_amount_cents": int64OrNil(positiveOrNil(row.originalAmount)),
		"exchange_rate":         nullable(row.exchangeRate),
		"category_id":           nullable(row.categoryID),
		"person_id":             nullable(row.personID),
		"plastic_id":            nullable(row.plasticID),
		"income_source_id":      nullable(row.incomeSourceID),
		"is_business":           row.isBusiness,
	}
}

// transactionFieldsOf son los campos de un movimiento guardado, con las mismas claves y tipos
// que transactionRow.fields, para compararlos.
func transactionFieldsOf(item Transaction) map[string]any {
	original := int64(0)
	if item.OriginalAmountCents != nil {
		original = *item.OriginalAmountCents
	}
	return transactionRow{
		kind:             item.Type,
		accountID:        item.AccountID,
		date:             item.Date,
		description:      item.Description,
		notes:            item.Notes,
		amount:           item.AmountCents,
		originalCurrency: textOf(item.OriginalCurrency),
		originalAmount:   original,
		exchangeRate:     textOf(item.ExchangeRate),
		categoryID:       textOf(item.CategoryID),
		personID:         textOf(item.PersonID),
		plasticID:        textOf(item.PlasticID),
		incomeSourceID:   textOf(item.IncomeSourceID),
		isBusiness:       item.IsBusiness,
	}.fields()
}

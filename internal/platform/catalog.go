package platform

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
)

// Límites del catálogo global de bancos y monedas (sección 7.3).
const (
	// MaxShortNameLength es el largo máximo del nombre corto de un banco, el que se muestra en
	// las listas («BBVA», «Amex»).
	MaxShortNameLength = 30
	// MaxSymbolLength es el largo máximo del símbolo de una moneda («$», «US$», «CA$»).
	MaxSymbolLength = 5
	// MaxSortOrder es el valor más alto del orden de un banco o de una moneda.
	MaxSortOrder = 100000
)

// currencyCodePattern es la forma de un código de moneda ISO 4217: tres letras mayúsculas. La
// tabla tiene la misma regla.
var currencyCodePattern = regexp.MustCompile(`^[A-Z]{3}$`)

// Bank es un banco del catálogo global. Un banco inactivo no se ofrece para cuentas nuevas,
// pero las cuentas que ya lo usan lo conservan.
type Bank struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
	Active    bool   `json:"active"`
	SortOrder int    `json:"sort_order"`
}

// Currency es una moneda del catálogo global. Decimals dice cuántos decimales se muestran (0
// o 2); los importes siempre se guardan en centésimas.
type Currency struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Symbol    string `json:"symbol"`
	Decimals  int    `json:"decimals"`
	Active    bool   `json:"active"`
	SortOrder int    `json:"sort_order"`
}

// Catalog es el catálogo completo, en el orden en que se muestra: por sort_order y después
// por nombre.
type Catalog struct {
	Banks      []Bank     `json:"banks"`
	Currencies []Currency `json:"currencies"`
}

// BankInput son los datos de un banco nuevo. Active en nil deja el banco activo; SortOrder en
// nil lo pone al final.
type BankInput struct {
	Name      string
	ShortName string
	Active    *bool
	SortOrder *int
}

// BankUpdate son los cambios a un banco. Un campo en nil no se modifica.
type BankUpdate struct {
	Name      *string
	ShortName *string
	Active    *bool
	SortOrder *int
}

// CurrencyInput son los datos de una moneda nueva. Decimals en nil usa 2, Active en nil la
// deja activa y SortOrder en nil la pone al final.
type CurrencyInput struct {
	Code      string
	Name      string
	Symbol    string
	Decimals  *int
	Active    *bool
	SortOrder *int
}

// CurrencyUpdate son los cambios a una moneda. El código no cambia: es la llave con la que la
// usan las cuentas y los movimientos. Un campo en nil no se modifica.
type CurrencyUpdate struct {
	Name      *string
	Symbol    *string
	Decimals  *int
	Active    *bool
	SortOrder *int
}

// PanelCatalog devuelve el catálogo completo para el panel del superadministrador, con los
// bancos y las monedas inactivos.
func (service *Service) PanelCatalog(ctx context.Context) (Catalog, error) {
	var catalog Catalog
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		var err error
		catalog, err = readCatalog(ctx, tx)
		return err
	})
	return catalog, err
}

// ClientCatalog devuelve el catálogo para un usuario de un cliente. Trae también lo inactivo,
// marcado, porque una cuenta que ya usa un banco o una moneda desactivados tiene que poder
// mostrarlos; los formularios solo ofrecen lo activo.
func (service *Service) ClientCatalog(ctx context.Context, caller Caller) (Catalog, error) {
	var catalog Catalog
	err := service.database.InUser(ctx, caller.Identity.ClientID, caller.Identity.UserID, func(tx pgx.Tx) error {
		var err error
		catalog, err = readCatalog(ctx, tx)
		return err
	})
	return catalog, err
}

// readCatalog lee los bancos y las monedas con el alcance de la transacción.
func readCatalog(ctx context.Context, tx pgx.Tx) (Catalog, error) {
	catalog := Catalog{Banks: []Bank{}, Currencies: []Currency{}}

	const banks = `
		SELECT
			id,
			name,
			short_name,
			active,
			sort_order
		FROM banks
		ORDER BY sort_order, lower(name), id`
	rows, err := tx.Query(ctx, banks)
	if err != nil {
		return Catalog{}, fmt.Errorf("catálogo: no se pudieron leer los bancos: %w", err)
	}
	catalog.Banks, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Bank, error) {
		var bank Bank
		err := row.Scan(&bank.ID, &bank.Name, &bank.ShortName, &bank.Active, &bank.SortOrder)
		return bank, err
	})
	if err != nil {
		return Catalog{}, fmt.Errorf("catálogo: no se pudieron leer los bancos: %w", err)
	}

	const currencies = `
		SELECT
			code,
			name,
			symbol,
			decimals,
			active,
			sort_order
		FROM currencies
		ORDER BY sort_order, code`
	rows, err = tx.Query(ctx, currencies)
	if err != nil {
		return Catalog{}, fmt.Errorf("catálogo: no se pudieron leer las monedas: %w", err)
	}
	catalog.Currencies, err = pgx.CollectRows(rows, scanCurrency)
	if err != nil {
		return Catalog{}, fmt.Errorf("catálogo: no se pudieron leer las monedas: %w", err)
	}
	return catalog, nil
}

// scanCurrency lee una moneda con las columnas de readCatalog.
func scanCurrency(row pgx.CollectableRow) (Currency, error) {
	var currency Currency
	err := row.Scan(
		&currency.Code,
		&currency.Name,
		&currency.Symbol,
		&currency.Decimals,
		&currency.Active,
		&currency.SortOrder,
	)
	return currency, err
}

// CreateBank da de alta un banco en el catálogo. El nombre no se puede repetir (sin importar
// mayúsculas).
func (service *Service) CreateBank(ctx context.Context, actor Actor, input BankInput) (Bank, error) {
	problems := fieldErrors{}
	bank := Bank{ID: db.NewID(), Active: true}
	if name, ok := cleanName(input.Name); ok {
		bank.Name = name
	} else {
		problems.add("name", fmt.Sprintf("Escribe el nombre del banco (máximo %d caracteres).", MaxNameLength))
	}
	if shortName, ok := cleanShortName(input.ShortName); ok {
		bank.ShortName = shortName
	} else {
		problems.add("short_name", fmt.Sprintf("Escribe el nombre corto (máximo %d caracteres).", MaxShortNameLength))
	}
	if input.Active != nil {
		bank.Active = *input.Active
	}
	if input.SortOrder != nil {
		if validSortOrder(*input.SortOrder) {
			bank.SortOrder = *input.SortOrder
		} else {
			problems.add("sort_order", fmt.Sprintf("El orden va de 0 a %d.", MaxSortOrder))
		}
	}
	if err := problems.err(); err != nil {
		return Bank{}, err
	}

	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		if input.SortOrder == nil {
			next, err := nextSortOrder(ctx, tx, "banks")
			if err != nil {
				return err
			}
			bank.SortOrder = next
		}
		const insert = `
			INSERT INTO banks (
				id,
				name,
				short_name,
				active,
				sort_order
			)
			VALUES ($1, $2, $3, $4, $5)`
		_, err := tx.Exec(ctx, insert, bank.ID, bank.Name, bank.ShortName, bank.Active, bank.SortOrder)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			UserID:   actor.UserID,
			Action:   audit.ActionBankCreated,
			Entity:   audit.EntityBank,
			EntityID: bank.ID,
			After:    bankFields(bank),
			IP:       actor.IP,
		})
	})
	if db.IsUniqueViolation(err, "banks_name_unique") {
		return Bank{}, &ValidationError{Fields: map[string]string{"name": "Ya existe un banco con ese nombre."}}
	}
	if err != nil {
		return Bank{}, fmt.Errorf("catálogo: no se pudo dar de alta el banco: %w", err)
	}
	return bank, nil
}

// UpdateBank cambia el nombre, el nombre corto, el orden o si un banco está activo. En la
// bitácora queda el antes y el después de lo que cambió.
func (service *Service) UpdateBank(ctx context.Context, actor Actor, id string, update BankUpdate) (Bank, error) {
	if !db.IsUUID(id) {
		return Bank{}, ErrNotFound
	}
	var updated Bank
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		const find = `
			SELECT
				id,
				name,
				short_name,
				active,
				sort_order
			FROM banks
			WHERE id = $1
			FOR UPDATE`
		var current Bank
		err := tx.QueryRow(ctx, find, id).Scan(
			&current.ID,
			&current.Name,
			&current.ShortName,
			&current.Active,
			&current.SortOrder,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("catálogo: no se pudo leer el banco: %w", err)
		}

		problems := fieldErrors{}
		next := current
		if update.Name != nil {
			if name, ok := cleanName(*update.Name); ok {
				next.Name = name
			} else {
				problems.add("name", fmt.Sprintf("Escribe el nombre del banco (máximo %d caracteres).", MaxNameLength))
			}
		}
		if update.ShortName != nil {
			if shortName, ok := cleanShortName(*update.ShortName); ok {
				next.ShortName = shortName
			} else {
				problems.add("short_name", fmt.Sprintf("Escribe el nombre corto (máximo %d caracteres).", MaxShortNameLength))
			}
		}
		if update.Active != nil {
			next.Active = *update.Active
		}
		if update.SortOrder != nil {
			if validSortOrder(*update.SortOrder) {
				next.SortOrder = *update.SortOrder
			} else {
				problems.add("sort_order", fmt.Sprintf("El orden va de 0 a %d.", MaxSortOrder))
			}
		}
		if err := problems.err(); err != nil {
			return err
		}

		before, after := audit.Changes(bankFields(current), bankFields(next))
		updated = next
		if after == nil {
			return nil
		}
		const save = `
			UPDATE banks
			SET
				name = $2,
				short_name = $3,
				active = $4,
				sort_order = $5
			WHERE id = $1`
		_, err = tx.Exec(ctx, save, next.ID, next.Name, next.ShortName, next.Active, next.SortOrder)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			UserID:   actor.UserID,
			Action:   audit.ActionBankUpdated,
			Entity:   audit.EntityBank,
			EntityID: next.ID,
			Before:   before,
			After:    after,
			IP:       actor.IP,
		})
	})
	if db.IsUniqueViolation(err, "banks_name_unique") {
		return Bank{}, &ValidationError{Fields: map[string]string{"name": "Ya existe un banco con ese nombre."}}
	}
	if err != nil {
		return Bank{}, wrapCatalogError(err, "no se pudo guardar el banco")
	}
	return updated, nil
}

// CreateCurrency da de alta una moneda en el catálogo. El código es el de ISO 4217 y no se
// puede repetir.
func (service *Service) CreateCurrency(ctx context.Context, actor Actor, input CurrencyInput) (Currency, error) {
	problems := fieldErrors{}
	currency := Currency{
		Code:     strings.ToUpper(strings.TrimSpace(input.Code)),
		Decimals: 2,
		Active:   true,
	}
	if !currencyCodePattern.MatchString(currency.Code) {
		problems.add("code", "El código son tres letras, como MXN o USD (ISO 4217).")
	}
	if name, ok := cleanName(input.Name); ok {
		currency.Name = name
	} else {
		problems.add("name", fmt.Sprintf("Escribe el nombre de la moneda (máximo %d caracteres).", MaxNameLength))
	}
	if symbol, ok := cleanSymbol(input.Symbol); ok {
		currency.Symbol = symbol
	} else {
		problems.add("symbol", fmt.Sprintf("Escribe el símbolo, sin espacios (máximo %d caracteres).", MaxSymbolLength))
	}
	if input.Decimals != nil {
		if validDecimals(*input.Decimals) {
			currency.Decimals = *input.Decimals
		} else {
			problems.add("decimals", "Los decimales que se muestran son 0 o 2.")
		}
	}
	if input.Active != nil {
		currency.Active = *input.Active
	}
	if input.SortOrder != nil {
		if validSortOrder(*input.SortOrder) {
			currency.SortOrder = *input.SortOrder
		} else {
			problems.add("sort_order", fmt.Sprintf("El orden va de 0 a %d.", MaxSortOrder))
		}
	}
	if err := problems.err(); err != nil {
		return Currency{}, err
	}

	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		if input.SortOrder == nil {
			next, err := nextSortOrder(ctx, tx, "currencies")
			if err != nil {
				return err
			}
			currency.SortOrder = next
		}
		const insert = `
			INSERT INTO currencies (
				code,
				name,
				symbol,
				decimals,
				active,
				sort_order
			)
			VALUES ($1, $2, $3, $4, $5, $6)`
		_, err := tx.Exec(ctx, insert,
			currency.Code,
			currency.Name,
			currency.Symbol,
			currency.Decimals,
			currency.Active,
			currency.SortOrder,
		)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			UserID: actor.UserID,
			Action: audit.ActionCurrencyCreated,
			Entity: audit.EntityCurrency,
			After:  currencyFields(currency),
			IP:     actor.IP,
		})
	})
	if db.IsUniqueViolation(err, "currencies_pkey") {
		return Currency{}, &ValidationError{Fields: map[string]string{"code": "Esa moneda ya está en el catálogo."}}
	}
	if err != nil {
		return Currency{}, fmt.Errorf("catálogo: no se pudo dar de alta la moneda: %w", err)
	}
	return currency, nil
}

// UpdateCurrency cambia el nombre, el símbolo, los decimales, el orden o si una moneda está
// activa. Una moneda inactiva no se ofrece para cuentas ni movimientos nuevos; lo que ya la
// usa la conserva.
func (service *Service) UpdateCurrency(ctx context.Context, actor Actor, code string, update CurrencyUpdate) (Currency, error) {
	if !currencyCodePattern.MatchString(code) {
		return Currency{}, ErrNotFound
	}
	var updated Currency
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		const find = `
			SELECT
				code,
				name,
				symbol,
				decimals,
				active,
				sort_order
			FROM currencies
			WHERE code = $1
			FOR UPDATE`
		rows, err := tx.Query(ctx, find, code)
		if err != nil {
			return fmt.Errorf("catálogo: no se pudo leer la moneda: %w", err)
		}
		current, err := pgx.CollectExactlyOneRow(rows, scanCurrency)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("catálogo: no se pudo leer la moneda: %w", err)
		}

		problems := fieldErrors{}
		next := current
		if update.Name != nil {
			if name, ok := cleanName(*update.Name); ok {
				next.Name = name
			} else {
				problems.add("name", fmt.Sprintf("Escribe el nombre de la moneda (máximo %d caracteres).", MaxNameLength))
			}
		}
		if update.Symbol != nil {
			if symbol, ok := cleanSymbol(*update.Symbol); ok {
				next.Symbol = symbol
			} else {
				problems.add("symbol", fmt.Sprintf("Escribe el símbolo, sin espacios (máximo %d caracteres).", MaxSymbolLength))
			}
		}
		if update.Decimals != nil {
			if validDecimals(*update.Decimals) {
				next.Decimals = *update.Decimals
			} else {
				problems.add("decimals", "Los decimales que se muestran son 0 o 2.")
			}
		}
		if update.Active != nil {
			next.Active = *update.Active
		}
		if update.SortOrder != nil {
			if validSortOrder(*update.SortOrder) {
				next.SortOrder = *update.SortOrder
			} else {
				problems.add("sort_order", fmt.Sprintf("El orden va de 0 a %d.", MaxSortOrder))
			}
		}
		if err := problems.err(); err != nil {
			return err
		}

		before, after := audit.Changes(currencyFields(current), currencyFields(next))
		updated = next
		if after == nil {
			return nil
		}
		// El código va siempre en el después: es lo que identifica a la moneda en la bitácora.
		after["code"] = next.Code
		const save = `
			UPDATE currencies
			SET
				name = $2,
				symbol = $3,
				decimals = $4,
				active = $5,
				sort_order = $6
			WHERE code = $1`
		_, err = tx.Exec(ctx, save,
			next.Code,
			next.Name,
			next.Symbol,
			next.Decimals,
			next.Active,
			next.SortOrder,
		)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			UserID: actor.UserID,
			Action: audit.ActionCurrencyUpdated,
			Entity: audit.EntityCurrency,
			Before: before,
			After:  after,
			IP:     actor.IP,
		})
	})
	if err != nil {
		return Currency{}, wrapCatalogError(err, "no se pudo guardar la moneda")
	}
	return updated, nil
}

// wrapCatalogError agrega contexto a un error de la base y deja pasar sin tocar los errores
// que la API traduce (no encontrado, validación).
func wrapCatalogError(err error, context string) error {
	var validation *ValidationError
	if errors.Is(err, ErrNotFound) || errors.As(err, &validation) {
		return err
	}
	return fmt.Errorf("catálogo: %s: %w", context, err)
}

// nextSortOrder devuelve el orden que deja una fila nueva al final de su tabla: el mayor más
// 10, para que quede lugar entre filas sin reordenar las demás.
func nextSortOrder(ctx context.Context, tx pgx.Tx, table string) (int, error) {
	var query string
	switch table {
	case "banks":
		query = `
			SELECT coalesce(max(sort_order), 0)
			FROM banks`
	case "currencies":
		query = `
			SELECT coalesce(max(sort_order), 0)
			FROM currencies`
	default:
		return 0, fmt.Errorf("catálogo: tabla desconocida %q", table)
	}
	var highest int
	if err := tx.QueryRow(ctx, query).Scan(&highest); err != nil {
		return 0, fmt.Errorf("catálogo: no se pudo calcular el orden: %w", err)
	}
	return min(highest+10, MaxSortOrder), nil
}

// bankFields son los campos de un banco que guarda la bitácora.
func bankFields(bank Bank) map[string]any {
	return map[string]any{
		"name":       bank.Name,
		"short_name": bank.ShortName,
		"active":     bank.Active,
		"sort_order": bank.SortOrder,
	}
}

// currencyFields son los campos de una moneda que guarda la bitácora.
func currencyFields(currency Currency) map[string]any {
	return map[string]any{
		"code":       currency.Code,
		"name":       currency.Name,
		"symbol":     currency.Symbol,
		"decimals":   currency.Decimals,
		"active":     currency.Active,
		"sort_order": currency.SortOrder,
	}
}

// cleanShortName deja el nombre corto de un banco listo para guardarse, con las reglas de
// cleanName y un largo menor.
func cleanShortName(name string) (string, bool) {
	cleaned, ok := cleanName(name)
	if !ok || utf8.RuneCountInString(cleaned) > MaxShortNameLength {
		return "", false
	}
	return cleaned, true
}

// cleanSymbol deja el símbolo de una moneda listo para guardarse: sin espacios ni caracteres
// de control, de uno a MaxSymbolLength caracteres.
func cleanSymbol(symbol string) (string, bool) {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" || utf8.RuneCountInString(symbol) > MaxSymbolLength {
		return "", false
	}
	for _, character := range symbol {
		if unicode.IsSpace(character) || unicode.IsControl(character) || character == utf8.RuneError {
			return "", false
		}
	}
	return symbol, true
}

// validDecimals dice si un número de decimales es de los que acepta la tabla.
func validDecimals(decimals int) bool {
	return decimals == 0 || decimals == 2
}

// validSortOrder dice si un orden está en el rango permitido.
func validSortOrder(order int) bool {
	return order >= 0 && order <= MaxSortOrder
}

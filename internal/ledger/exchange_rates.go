package ledger

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// ratePattern es la forma de un tipo de cambio escrito: un número con hasta 8 enteros y 6
// decimales, como cabe en la columna numeric(14,6).
var ratePattern = regexp.MustCompile(`^[0-9]{1,8}(\.[0-9]{1,6})?$`)

// ExchangeRate es un tipo de cambio que el Titular registró para el espacio (sección 8.3):
// cuántas unidades de la moneda base vale una unidad de Currency en RateDate. Los reportes lo
// usan para las cuentas en otra moneda cuando el movimiento no trae su propio tipo de cambio.
type ExchangeRate struct {
	ID       string `json:"id"`
	Currency string `json:"currency"`
	// RateDate es AAAA-MM-DD.
	RateDate string `json:"rate_date"`
	// Rate es el tipo de cambio como texto decimal con seis decimales («17.250000»).
	Rate      string    `json:"rate"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ExchangeRateInput son los datos de un tipo de cambio. Si ya hay uno para esa moneda y ese
// día, se reemplaza.
type ExchangeRateInput struct {
	Currency string
	// RateDate es AAAA-MM-DD. Vacía usa hoy, en la zona del espacio.
	RateDate string
	Rate     string
}

// exchangeRateColumns es la lista de columnas con las que se lee un tipo de cambio.
const exchangeRateColumns = `
			id,
			currency,
			to_char(rate_date, 'YYYY-MM-DD'),
			rate::text,
			updated_at`

// scanExchangeRate lee una fila con las columnas de exchangeRateColumns.
func scanExchangeRate(row pgx.Row) (ExchangeRate, error) {
	var rate ExchangeRate
	err := row.Scan(&rate.ID, &rate.Currency, &rate.RateDate, &rate.Rate, &rate.UpdatedAt)
	return rate, err
}

// ExchangeRates devuelve los tipos de cambio del espacio, por moneda y del más reciente al más
// antiguo. Los ve cualquier miembro.
func (service *Service) ExchangeRates(ctx context.Context, caller platform.Caller, spaceID string) ([]ExchangeRate, error) {
	var rates []ExchangeRate
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		query := `
			SELECT` + exchangeRateColumns + `
			FROM exchange_rates
			WHERE space_id = $1
			ORDER BY
				currency,
				rate_date DESC`
		rows, err := tx.Query(ctx, query, access.Space.ID)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudieron listar los tipos de cambio: %w", err)
		}
		rates, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (ExchangeRate, error) {
			return scanExchangeRate(row)
		})
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo leer un tipo de cambio: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rates, nil
}

// SetExchangeRate registra el tipo de cambio de una moneda en un día, o reemplaza el que ya
// había. Es parte de la configuración del espacio: lo hace su Titular.
func (service *Service) SetExchangeRate(ctx context.Context, caller platform.Caller, spaceID string, input ExchangeRateInput) (ExchangeRate, error) {
	var saved ExchangeRate
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		currency := strings.ToUpper(strings.TrimSpace(input.Currency))
		if currency == access.Space.BaseCurrency {
			problems.add("currency", "La moneda base del espacio no lleva tipo de cambio.")
		} else {
			problems.addError("currency", checkCurrency(ctx, tx, currency, ""))
		}
		today := service.today(access)
		date := today
		if input.RateDate != "" {
			parsed, ok := parseDate(input.RateDate)
			switch {
			case !ok:
				problems.add("rate_date", "La fecha no es válida (AAAA-MM-DD).")
			case parsed.After(today):
				problems.add("rate_date", "La fecha no puede ser futura.")
			case parsed.Before(earliestOpeningDate):
				problems.add("rate_date", "La fecha es demasiado antigua.")
			default:
				date = parsed
			}
		}
		rate, ok := parseRate(input.Rate)
		if !ok {
			problems.add("rate", "Escribe el tipo de cambio: un número mayor que cero, con hasta 6 decimales.")
		}
		if err := problems.err(); err != nil {
			return err
		}

		const existing = `
			SELECT` + exchangeRateColumns + `
			FROM exchange_rates
			WHERE space_id = $1
			  AND currency = $2
			  AND rate_date = $3
			FOR UPDATE`
		current, err := scanExchangeRate(tx.QueryRow(ctx, existing, access.Space.ID, currency, date.Format(time.DateOnly)))
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			id := db.NewID()
			const insert = `
				INSERT INTO exchange_rates (
					id,
					client_id,
					space_id,
					currency,
					rate_date,
					rate
				)
				VALUES ($1, $2, $3, $4, $5, $6::numeric)`
			_, err := tx.Exec(ctx, insert, id, access.Caller.Identity.ClientID, access.Space.ID, currency, date.Format(time.DateOnly), rate)
			if err != nil {
				return err
			}
			after := map[string]any{"currency": currency, "rate_date": date.Format(time.DateOnly), "rate": rate}
			if err := record(ctx, tx, access, audit.ActionExchangeRateSet, audit.EntityExchangeRate, id, nil, after); err != nil {
				return err
			}
			current.ID = id
		case err != nil:
			return fmt.Errorf("finanzas: no se pudo leer el tipo de cambio: %w", err)
		case current.Rate != rate:
			const save = `
				UPDATE exchange_rates
				SET rate = $2::numeric
				WHERE id = $1`
			if _, err := tx.Exec(ctx, save, current.ID, rate); err != nil {
				return err
			}
			err := record(ctx, tx, access, audit.ActionExchangeRateSet, audit.EntityExchangeRate, current.ID,
				map[string]any{"rate": current.Rate},
				map[string]any{"rate": rate},
			)
			if err != nil {
				return err
			}
		}
		query := `
			SELECT` + exchangeRateColumns + `
			FROM exchange_rates
			WHERE id = $1`
		saved, err = scanExchangeRate(tx.QueryRow(ctx, query, current.ID))
		return err
	})
	if err != nil {
		return ExchangeRate{}, err
	}
	return saved, nil
}

// DeleteExchangeRate borra un tipo de cambio del espacio. Los movimientos no cambian: los que
// se capturaron en otra moneda guardan su propio tipo de cambio.
func (service *Service) DeleteExchangeRate(ctx context.Context, caller platform.Caller, spaceID string, rateID string) error {
	return service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		if !db.IsUUID(rateID) {
			return platform.ErrNotFound
		}
		const remove = `
			DELETE FROM exchange_rates
			WHERE space_id = $1
			  AND id = $2
			RETURNING
				currency,
				to_char(rate_date, 'YYYY-MM-DD'),
				rate::text`
		var currency, date, rate string
		err := tx.QueryRow(ctx, remove, access.Space.ID, rateID).Scan(&currency, &date, &rate)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo borrar el tipo de cambio: %w", err)
		}
		before := map[string]any{"currency": currency, "rate_date": date, "rate": rate}
		return record(ctx, tx, access, audit.ActionExchangeRateDeleted, audit.EntityExchangeRate, rateID, before, nil)
	})
}

// parseRate lee un tipo de cambio escrito y lo devuelve con seis decimales, como lo guarda la
// base. Devuelve false si no tiene la forma o no es mayor que cero.
func parseRate(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if !ratePattern.MatchString(text) {
		return "", false
	}
	rate, ok := new(big.Rat).SetString(text)
	if !ok || rate.Sign() <= 0 {
		return "", false
	}
	return rate.FloatString(6), true
}

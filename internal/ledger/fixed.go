package ledger

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// FixedExpenses es la vista «Gastos fijos» (sección 12.2, paso 11 del prompt de la etapa 8):
// los gastos recurrentes confirmados y los MSI vigentes, con el total mensual comprometido en la
// moneda base y su peso frente al ingreso esperado del mes.
type FixedExpenses struct {
	// Month es el mes en curso (AAAA-MM) y Currency la moneda base del espacio.
	Month    string `json:"month"`
	Currency string `json:"currency"`
	// Series son los gastos fijos confirmados; Suggested, los cargos recurrentes detectados que
	// falta confirmar o ignorar (sin los que ya dejaron de cobrar); Closed, los terminados y los
	// ignorados, para volverlos a abrir.
	Series    []RecurringSeries `json:"series"`
	Suggested []RecurringSeries `json:"suggested"`
	Closed    []RecurringSeries `json:"closed"`
	// Plans son los planes de MSI vigentes con su siguiente mensualidad.
	Plans []FixedInstallment `json:"plans"`
	// SeriesMonthlyCents e InstallmentsMonthlyCents son lo que comprometen al mes los gastos
	// fijos y los MSI, en la moneda base; MonthlyTotalCents, la suma.
	SeriesMonthlyCents       int64 `json:"series_monthly_cents"`
	InstallmentsMonthlyCents int64 `json:"installments_monthly_cents"`
	MonthlyTotalCents        int64 `json:"monthly_total_cents"`
	// ExpectedIncomeCents es el ingreso esperado del mes según las fuentes de ingreso (nulo si
	// ninguna tiene importe esperado); SharePercent, qué parte de él se va en compromisos fijos.
	ExpectedIncomeCents *int64 `json:"expected_income_cents"`
	SharePercent        *int   `json:"share_percent"`
	// Unconverted es cuántos compromisos en otra moneda quedaron fuera de los totales por no
	// tener un tipo de cambio registrado.
	Unconverted int `json:"unconverted"`
}

// FixedInstallment es un plan de MSI vigente en la vista de gastos fijos.
type FixedInstallment struct {
	PlanID      string `json:"plan_id"`
	Description string `json:"description"`
	AccountID   string `json:"account_id"`
	AccountName string `json:"account_name"`
	Currency    string `json:"currency"`
	// MonthlyCents es la siguiente mensualidad por cargar; NextDate, su corte.
	MonthlyCents   int64   `json:"monthly_cents"`
	NextDate       *string `json:"next_date"`
	RemainingCount int     `json:"remaining_count"`
	EndsOn         string  `json:"ends_on"`
}

// FixedExpensesView arma la vista de gastos fijos del mes en curso. La ve cualquier miembro.
func (service *Service) FixedExpensesView(ctx context.Context, caller platform.Caller, spaceID string) (FixedExpenses, error) {
	var view FixedExpenses
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		today := service.today(access)
		start := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		view = FixedExpenses{
			Month:     start.Format("2006-01"),
			Currency:  access.Space.BaseCurrency,
			Series:    []RecurringSeries{},
			Suggested: []RecurringSeries{},
			Closed:    []RecurringSeries{},
			Plans:     []FixedInstallment{},
		}
		rates, err := latestRates(ctx, tx, access.Space.ID)
		if err != nil {
			return err
		}
		toBase := func(cents int64, currency string) (int64, bool) {
			return convertToBase(cents, currency, access.Space.BaseCurrency, rates)
		}

		series, err := listRecurring(ctx, tx, access, today)
		if err != nil {
			return err
		}
		for _, item := range series {
			switch {
			case item.Status == RecurringConfirmed:
				view.Series = append(view.Series, item)
				if cents, ok := toBase(item.MonthlyCents, item.Currency); ok {
					view.SeriesMonthlyCents += cents
				} else {
					view.Unconverted++
				}
			case item.Status == RecurringSuggested && !item.Lapsed:
				view.Suggested = append(view.Suggested, item)
			case item.Status == RecurringEnded || item.Status == RecurringIgnored:
				view.Closed = append(view.Closed, item)
			}
		}

		plans, err := service.listPlans(ctx, tx, access, "", today)
		if err != nil {
			return err
		}
		for _, plan := range plans {
			if plan.Status != PlanActive {
				continue
			}
			fixed := FixedInstallment{
				PlanID:         plan.ID,
				Description:    plan.Description,
				AccountID:      plan.AccountID,
				AccountName:    plan.AccountName,
				Currency:       plan.AccountCurrency,
				NextDate:       plan.NextDate,
				RemainingCount: plan.RemainingCount,
				EndsOn:         plan.LastDate,
			}
			for _, item := range plan.Installments {
				if !item.Cancelled && !item.Charged {
					fixed.MonthlyCents = item.AmountCents
					break
				}
			}
			view.Plans = append(view.Plans, fixed)
			if cents, ok := toBase(fixed.MonthlyCents, fixed.Currency); ok {
				view.InstallmentsMonthlyCents += cents
			} else {
				view.Unconverted++
			}
		}
		view.MonthlyTotalCents = view.SeriesMonthlyCents + view.InstallmentsMonthlyCents

		sources, err := listIncomeSources(ctx, tx, access.Space.ID)
		if err != nil {
			return err
		}
		var expected int64
		known := false
		for _, source := range sources {
			if source.ArchivedAt != nil {
				continue
			}
			if amount := expectedInMonth(source, start); amount != nil {
				expected += *amount
				known = true
			}
		}
		if known {
			view.ExpectedIncomeCents = &expected
			if expected > 0 {
				share := int((view.MonthlyTotalCents*100 + expected/2) / expected)
				view.SharePercent = &share
			}
		}
		return nil
	})
	if err != nil {
		return FixedExpenses{}, err
	}
	return view, nil
}

// latestRates lee el tipo de cambio más reciente que el Titular registró para cada moneda.
func latestRates(ctx context.Context, tx pgx.Tx, spaceID string) (map[string]*big.Rat, error) {
	const query = `
		SELECT DISTINCT ON (currency)
			currency,
			rate::text
		FROM exchange_rates
		WHERE space_id = $1
		ORDER BY
			currency,
			rate_date DESC`
	rows, err := tx.Query(ctx, query, spaceID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los tipos de cambio: %w", err)
	}
	defer rows.Close()
	rates := map[string]*big.Rat{}
	for rows.Next() {
		var currency, text string
		if err := rows.Scan(&currency, &text); err != nil {
			return nil, fmt.Errorf("finanzas: no se pudo leer un tipo de cambio: %w", err)
		}
		if rate, ok := new(big.Rat).SetString(text); ok {
			rates[currency] = rate
		}
	}
	return rates, rows.Err()
}

// convertToBase pasa un importe a la moneda base con el tipo de cambio más reciente de su
// moneda, redondeado al centavo. Devuelve false si no hay tipo de cambio.
func convertToBase(cents int64, currency string, base string, rates map[string]*big.Rat) (int64, bool) {
	if currency == base {
		return cents, true
	}
	rate, ok := rates[currency]
	if !ok {
		return 0, false
	}
	value := new(big.Rat).Mul(new(big.Rat).SetInt64(cents), rate)
	half := new(big.Rat).SetFrac64(1, 2)
	value.Add(value, half)
	return new(big.Int).Div(value.Num(), value.Denom()).Int64(), true
}

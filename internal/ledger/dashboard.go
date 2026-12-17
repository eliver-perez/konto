package ledger

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Reglas del tablero principal (sección 12.5).
const (
	// TrendMonths es cuántos meses lleva la evolución del gasto por categoría.
	TrendMonths = 6
	// trendCategories es cuántas categorías se dibujan en la evolución (las de más gasto).
	trendCategories = 5
	// maxDashboardDays es el rango más largo que se puede pedir con fechas.
	maxDashboardDays = 366
)

// Alcance del tablero: todo, solo negocio o solo personal.
const (
	ScopeBusiness = "business"
	ScopePersonal = "personal"
)

// DashboardFilter son los filtros globales del tablero (sección 12.5): un mes (AAAA-MM; vacío
// es el mes en curso) o un rango de fechas (From y To, AAAA-MM-DD, los dos incluidos), y además
// una persona, una cuenta y negocio o personal. Vacío es sin filtro.
type DashboardFilter struct {
	Month     string
	From      string
	To        string
	PersonID  string
	AccountID string
	Scope     string
}

// Dashboard es el tablero principal del espacio (sección 12.5): ingresos, gastos y diferencia del
// periodo con la comparación contra el periodo anterior del mismo largo, el gasto por categoría y
// su evolución de seis meses, el gasto por persona y por cuenta, negocio contra personal, y lo
// facturado. Todo va en la moneda base del espacio; los CFDI, en pesos. Las transferencias y los
// pagos de tarjeta no cuentan como gasto ni como ingreso (sección 8.1).
type Dashboard struct {
	// Month es el mes, AAAA-MM, si se pidió un mes; vacío si se pidió un rango.
	Month string `json:"month"`
	// From y To son el periodo, los dos incluidos.
	From     string `json:"from"`
	To       string `json:"to"`
	Currency string `json:"currency"`
	// PersonID, AccountID y Scope son los filtros aplicados.
	PersonID  string `json:"person_id"`
	AccountID string `json:"account_id"`
	Scope     string `json:"scope"`
	// IncomeCents es la suma de los ingresos del periodo.
	IncomeCents int64 `json:"income_cents"`
	// ExpenseCents es la suma de los gastos menos las devoluciones del periodo.
	ExpenseCents int64 `json:"expense_cents"`
	// DifferenceCents es ingresos menos gastos.
	DifferenceCents int64 `json:"difference_cents"`
	// UnrecordedCents es el neto de los ajustes de saldo: positivo si salió dinero sin registro,
	// negativo si entró. Va aparte: es la fuga de la sección 12.4, no un gasto.
	UnrecordedCents int64 `json:"unrecorded_cents"`
	// Previous son los totales del periodo anterior del mismo largo (el mes anterior si se pidió
	// un mes).
	Previous DashboardTotals `json:"previous"`
	// ByCategory es el gasto neto por categoría principal, de mayor a menor. Las subcategorías se
	// suman en su categoría.
	ByCategory []CategorySpend `json:"by_category"`
	// Trend es la evolución del gasto de los seis meses que terminan en el del periodo.
	Trend DashboardTrend `json:"trend"`
	// ByPerson y ByAccount son el gasto neto por persona y por cuenta, de mayor a menor.
	ByPerson  []GroupSpend `json:"by_person"`
	ByAccount []GroupSpend `json:"by_account"`
	// Business separa los gastos y los ingresos de negocio de los personales.
	Business BusinessSplit `json:"business"`
	// Invoiced es lo facturado en el periodo y lo que falta por cobrar de las facturas emitidas.
	Invoiced InvoicedSummary `json:"invoiced"`
	// Unconverted es cuántos movimientos quedaron fuera por estar en otra moneda sin tipo de
	// cambio registrado.
	Unconverted int `json:"unconverted"`
}

// CategorySpend es el gasto neto de un periodo en una categoría principal.
type CategorySpend struct {
	CategoryID  string `json:"category_id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Icon        string `json:"icon"`
	AmountCents int64  `json:"amount_cents"`
	Count       int    `json:"count"`
}

// DashboardTotals son los totales de un periodo.
type DashboardTotals struct {
	From            string `json:"from"`
	To              string `json:"to"`
	IncomeCents     int64  `json:"income_cents"`
	ExpenseCents    int64  `json:"expense_cents"`
	DifferenceCents int64  `json:"difference_cents"`
}

// DashboardTrend es el gasto de seis meses: el total de cada mes y las cinco categorías con más
// gasto en esos meses, cada una con su importe mes por mes.
type DashboardTrend struct {
	Months     []string      `json:"months"`
	TotalCents []int64       `json:"total_cents"`
	Series     []TrendSeries `json:"series"`
}

// TrendSeries es una categoría en la evolución del gasto.
type TrendSeries struct {
	CategoryID   string  `json:"category_id"`
	Name         string  `json:"name"`
	Color        string  `json:"color"`
	AmountsCents []int64 `json:"amounts_cents"`
}

// GroupSpend es el gasto neto de una persona o una cuenta en el periodo.
type GroupSpend struct {
	// ID es la persona o la cuenta; vacío para los gastos sin persona.
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	AmountCents int64  `json:"amount_cents"`
	Count       int    `json:"count"`
}

// BusinessSplit son los gastos netos y los ingresos de negocio y personales del periodo.
type BusinessSplit struct {
	BusinessExpenseCents int64 `json:"business_expense_cents"`
	PersonalExpenseCents int64 `json:"personal_expense_cents"`
	BusinessIncomeCents  int64 `json:"business_income_cents"`
	PersonalIncomeCents  int64 `json:"personal_income_cents"`
}

// InvoicedSummary es lo facturado: las facturas emitidas en el periodo (las notas de crédito
// restan) y, de cualquier fecha, las facturas emitidas pendientes o pagadas en parte con lo que
// les falta por cobrar. Va en pesos, con el tipo de cambio de cada CFDI.
type InvoicedSummary struct {
	IssuedCount         int   `json:"issued_count"`
	IssuedTotalCents    int64 `json:"issued_total_cents"`
	PendingCount        int   `json:"pending_count"`
	PendingBalanceCents int64 `json:"pending_balance_cents"`
}

// movementScope son los filtros de persona, cuenta y negocio que se aplican a los movimientos.
type movementScope struct {
	personID  string
	accountID string
	// business es nil sin filtro; true, solo negocio; false, solo personal.
	business *bool
}

// sql devuelve las condiciones del alcance para la consulta, con sus parámetros numerados desde
// next, y los valores de esos parámetros.
func (scope movementScope) sql(next int) (string, []any) {
	var (
		clause strings.Builder
		args   []any
	)
	add := func(condition string, value any) {
		args = append(args, value)
		fmt.Fprintf(&clause, "\n\t\t  AND %s $%d", condition, next+len(args)-1)
	}
	if scope.personID != "" {
		add("t.person_id =", scope.personID)
	}
	if scope.accountID != "" {
		add("t.account_id =", scope.accountID)
	}
	if scope.business != nil {
		add("t.is_business =", *scope.business)
	}
	return clause.String(), args
}

// dashboardPeriod es el periodo del tablero ya revisado: de from (incluido) a until (excluido).
type dashboardPeriod struct {
	month string
	from  time.Time
	until time.Time
}

// readDashboardPeriod revisa el mes o el rango de fechas del filtro.
func (service *Service) readDashboardPeriod(access spaces.Access, filter DashboardFilter, problems *problems) dashboardPeriod {
	if filter.From == "" && filter.To == "" {
		start, err := service.monthStart(access, filter.Month)
		var invalid *platform.ValidationError
		switch {
		case errors.As(err, &invalid):
			problems.add("month", invalid.Fields["month"])
			return dashboardPeriod{}
		case err != nil:
			problems.addError("month", err)
			return dashboardPeriod{}
		}
		return dashboardPeriod{month: start.Format("2006-01"), from: start, until: start.AddDate(0, 1, 0)}
	}
	from, okFrom := parseDate(filter.From)
	to, okTo := parseDate(filter.To)
	switch {
	case !okFrom:
		problems.add("from", "Escribe la fecha de inicio (AAAA-MM-DD).")
	case !okTo:
		problems.add("to", "Escribe la fecha final (AAAA-MM-DD).")
	case to.Before(from):
		problems.add("to", "La fecha final va después de la de inicio.")
	case from.Before(earliestOpeningDate) || to.After(service.today(access).AddDate(1, 0, 0)):
		problems.add("from", "Las fechas están fuera de rango.")
	case to.Sub(from) >= maxDashboardDays*24*time.Hour:
		problems.add("to", fmt.Sprintf("El rango es de a lo más %d días.", maxDashboardDays))
	default:
		return dashboardPeriod{from: from, until: to.AddDate(0, 0, 1)}
	}
	return dashboardPeriod{}
}

// previousFrom es el inicio del periodo anterior, que termina justo donde empieza este: el mes
// anterior si se pidió un mes; si se pidieron meses completos (del día 1 al último día de un mes),
// el mismo número de meses completos antes; si no, los mismos días justo antes del rango.
func (period dashboardPeriod) previousFrom() time.Time {
	if period.month != "" {
		return period.from.AddDate(0, -1, 0)
	}
	if period.from.Day() == 1 && period.until.Day() == 1 {
		months := (period.until.Year()-period.from.Year())*12 + int(period.until.Month()-period.from.Month())
		return period.from.AddDate(0, -months, 0)
	}
	return period.from.Add(-period.until.Sub(period.from))
}

// readDashboardScope revisa la persona, la cuenta y el alcance del filtro.
func readDashboardScope(ctx context.Context, tx pgx.Tx, access spaces.Access, filter DashboardFilter, problems *problems) movementScope {
	var scope movementScope
	if filter.PersonID != "" {
		const query = `
			SELECT count(*)
			FROM people
			WHERE id = $1
			  AND space_id = $2`
		var found int
		if !db.IsUUID(filter.PersonID) {
			problems.add("person_id", "La persona no es del espacio.")
		} else if err := tx.QueryRow(ctx, query, filter.PersonID, access.Space.ID).Scan(&found); err != nil {
			problems.addError("person_id", fmt.Errorf("finanzas: no se pudo leer la persona: %w", err))
		} else if found == 0 {
			problems.add("person_id", "La persona no es del espacio.")
		} else {
			scope.personID = filter.PersonID
		}
	}
	if filter.AccountID != "" {
		account, err := findAccount(ctx, tx, access.Space.ID, filter.AccountID, false)
		switch {
		case errors.Is(err, platform.ErrNotFound):
			problems.add("account_id", "La cuenta no es del espacio.")
		case err != nil:
			problems.addError("account_id", err)
		default:
			scope.accountID = account.ID
		}
	}
	switch filter.Scope {
	case "":
	case ScopeBusiness, ScopePersonal:
		business := filter.Scope == ScopeBusiness
		scope.business = &business
	default:
		problems.add("scope", "Elige negocio, personal o todo.")
	}
	return scope
}

// Dashboard arma el tablero principal con sus filtros. Lo ve cualquier miembro.
func (service *Service) Dashboard(ctx context.Context, caller platform.Caller, spaceID string, filter DashboardFilter) (Dashboard, error) {
	var board Dashboard
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		period := service.readDashboardPeriod(access, filter, problems)
		scope := readDashboardScope(ctx, tx, access, filter, problems)
		if err := problems.err(); err != nil {
			return err
		}
		board = Dashboard{
			Month:     period.month,
			From:      period.from.Format(time.DateOnly),
			To:        period.until.AddDate(0, 0, -1).Format(time.DateOnly),
			Currency:  access.Space.BaseCurrency,
			PersonID:  scope.personID,
			AccountID: scope.accountID,
			Scope:     filter.Scope,
		}

		totals, err := readRangeTotals(ctx, tx, access, period.from, period.until, scope)
		if err != nil {
			return err
		}
		board.IncomeCents = totals.incomeCents
		board.ExpenseCents = totals.expenseCents
		board.DifferenceCents = board.IncomeCents - board.ExpenseCents
		board.UnrecordedCents = totals.unrecordedCents
		board.Unconverted = totals.unconverted
		if board.ByCategory, err = sortedCategories(ctx, tx, access.Space.ID, totals.byCategory); err != nil {
			return err
		}

		previousFrom := period.previousFrom()
		previous, err := readRangeTotals(ctx, tx, access, previousFrom, period.from, scope)
		if err != nil {
			return err
		}
		board.Previous = DashboardTotals{
			From:            previousFrom.Format(time.DateOnly),
			To:              period.from.AddDate(0, 0, -1).Format(time.DateOnly),
			IncomeCents:     previous.incomeCents,
			ExpenseCents:    previous.expenseCents,
			DifferenceCents: previous.incomeCents - previous.expenseCents,
		}

		if board.Trend, err = readTrend(ctx, tx, access, period.until.AddDate(0, 0, -1), scope); err != nil {
			return err
		}
		if board.ByPerson, err = readGroupSpend(ctx, tx, access, period, scope, groupPerson); err != nil {
			return err
		}
		if board.ByAccount, err = readGroupSpend(ctx, tx, access, period, scope, groupAccount); err != nil {
			return err
		}
		if board.Business, err = readBusinessSplit(ctx, tx, access, period, scope); err != nil {
			return err
		}
		board.Invoiced, err = readInvoiced(ctx, tx, access, period)
		return err
	})
	if err != nil {
		return Dashboard{}, err
	}
	return board, nil
}

// readTrend lee el gasto neto por mes y categoría principal de los seis meses que terminan en el
// mes de last, y se queda con las cinco categorías con más gasto en esos meses.
func readTrend(ctx context.Context, tx pgx.Tx, access spaces.Access, last time.Time, scope movementScope) (DashboardTrend, error) {
	end := time.Date(last.Year(), last.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
	start := end.AddDate(0, -TrendMonths, 0)
	trend := DashboardTrend{
		Months:     make([]string, TrendMonths),
		TotalCents: make([]int64, TrendMonths),
		Series:     []TrendSeries{},
	}
	for index := range TrendMonths {
		trend.Months[index] = start.AddDate(0, index, 0).Format("2006-01")
	}
	filters, args := scope.sql(5)
	query := `
		SELECT
			to_char(t.date, 'YYYY-MM'),
			coalesce(coalesce(c.parent_id, c.id)::text, ''),
			coalesce(sum(
				CASE
					WHEN t.direction = 'out' THEN ` + baseAmount("$4") + `
					ELSE -` + baseAmount("$4") + `
				END
			), 0)
		FROM transactions t
		JOIN accounts a
			ON a.id = t.account_id
		LEFT JOIN categories c
			ON c.id = t.category_id` + baseAmountJoin("$4") + `
		WHERE t.space_id = $1
		  AND t.deleted_at IS NULL
		  AND t.type IN ('expense', 'refund')
		  AND t.date >= $2
		  AND t.date < $3` + filters + `
		GROUP BY 1, 2`
	rows, err := tx.Query(ctx, query, append([]any{
		access.Space.ID,
		start.Format(time.DateOnly),
		end.Format(time.DateOnly),
		access.Space.BaseCurrency,
	}, args...)...)
	if err != nil {
		return DashboardTrend{}, fmt.Errorf("finanzas: no se pudo leer la evolución del gasto: %w", err)
	}
	defer rows.Close()
	position := map[string]int{}
	for index, month := range trend.Months {
		position[month] = index
	}
	byCategory := map[string][]int64{}
	totals := map[string]*CategorySpend{}
	for rows.Next() {
		var (
			month, categoryID string
			cents             int64
		)
		if err := rows.Scan(&month, &categoryID, &cents); err != nil {
			return DashboardTrend{}, fmt.Errorf("finanzas: no se pudo leer la evolución del gasto: %w", err)
		}
		index, ok := position[month]
		if !ok {
			continue
		}
		trend.TotalCents[index] += cents
		amounts, ok := byCategory[categoryID]
		if !ok {
			amounts = make([]int64, TrendMonths)
			byCategory[categoryID] = amounts
			totals[categoryID] = &CategorySpend{CategoryID: categoryID}
		}
		amounts[index] += cents
		totals[categoryID].AmountCents += cents
	}
	if err := rows.Err(); err != nil {
		return DashboardTrend{}, fmt.Errorf("finanzas: no se pudo leer la evolución del gasto: %w", err)
	}
	rows.Close()
	ranked, err := sortedCategories(ctx, tx, access.Space.ID, totals)
	if err != nil {
		return DashboardTrend{}, err
	}
	for _, line := range ranked {
		if line.AmountCents <= 0 || len(trend.Series) == trendCategories {
			break
		}
		trend.Series = append(trend.Series, TrendSeries{
			CategoryID:   line.CategoryID,
			Name:         line.Name,
			Color:        line.Color,
			AmountsCents: byCategory[line.CategoryID],
		})
	}
	return trend, nil
}

// Agrupaciones del gasto: por persona o por cuenta. Son constantes del código, nunca datos de
// fuera: van tal cual en la consulta.
const (
	groupPerson = `
			coalesce(t.person_id::text, ''),
			coalesce(p.name, ''),
			coalesce(p.color, '')`
	groupAccount = `
			a.id::text,
			a.name,
			''`
)

// readGroupSpend lee el gasto neto del periodo por persona o por cuenta, de mayor a menor. Un
// gasto sin persona va como «Sin persona».
func readGroupSpend(ctx context.Context, tx pgx.Tx, access spaces.Access, period dashboardPeriod, scope movementScope, group string) ([]GroupSpend, error) {
	filters, args := scope.sql(5)
	query := `
		SELECT` + group + `,
			coalesce(sum(
				CASE
					WHEN t.direction = 'out' THEN ` + baseAmount("$4") + `
					ELSE -` + baseAmount("$4") + `
				END
			), 0),
			count(*) FILTER (WHERE t.type = 'expense')
		FROM transactions t
		JOIN accounts a
			ON a.id = t.account_id
		LEFT JOIN people p
			ON p.id = t.person_id` + baseAmountJoin("$4") + `
		WHERE t.space_id = $1
		  AND t.deleted_at IS NULL
		  AND t.type IN ('expense', 'refund')
		  AND t.date >= $2
		  AND t.date < $3` + filters + `
		GROUP BY 1, 2, 3`
	rows, err := tx.Query(ctx, query, append([]any{
		access.Space.ID,
		period.from.Format(time.DateOnly),
		period.until.Format(time.DateOnly),
		access.Space.BaseCurrency,
	}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo agrupar el gasto: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (GroupSpend, error) {
		var item GroupSpend
		err := row.Scan(&item.ID, &item.Name, &item.Color, &item.AmountCents, &item.Count)
		return item, err
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo agrupar el gasto: %w", err)
	}
	for index := range list {
		if list[index].ID == "" {
			list[index].Name, list[index].Color = "Sin persona", "slate"
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].AmountCents != list[j].AmountCents {
			return list[i].AmountCents > list[j].AmountCents
		}
		return list[i].Name < list[j].Name
	})
	if list == nil {
		list = []GroupSpend{}
	}
	return list, nil
}

// readBusinessSplit suma los gastos netos y los ingresos del periodo, de negocio y personales.
func readBusinessSplit(ctx context.Context, tx pgx.Tx, access spaces.Access, period dashboardPeriod, scope movementScope) (BusinessSplit, error) {
	filters, args := scope.sql(5)
	query := `
		SELECT
			t.is_business,
			coalesce(sum(
				CASE
					WHEN t.direction = 'out' THEN ` + baseAmount("$4") + `
					ELSE -` + baseAmount("$4") + `
				END
			) FILTER (WHERE t.type IN ('expense', 'refund')), 0),
			coalesce(sum(` + baseAmount("$4") + `) FILTER (WHERE t.type = 'income'), 0)
		FROM transactions t
		JOIN accounts a
			ON a.id = t.account_id` + baseAmountJoin("$4") + `
		WHERE t.space_id = $1
		  AND t.deleted_at IS NULL
		  AND t.type IN ('expense', 'refund', 'income')
		  AND t.date >= $2
		  AND t.date < $3` + filters + `
		GROUP BY 1`
	rows, err := tx.Query(ctx, query, append([]any{
		access.Space.ID,
		period.from.Format(time.DateOnly),
		period.until.Format(time.DateOnly),
		access.Space.BaseCurrency,
	}, args...)...)
	if err != nil {
		return BusinessSplit{}, fmt.Errorf("finanzas: no se pudo separar negocio y personal: %w", err)
	}
	defer rows.Close()
	var split BusinessSplit
	for rows.Next() {
		var (
			business        bool
			expense, income int64
		)
		if err := rows.Scan(&business, &expense, &income); err != nil {
			return BusinessSplit{}, fmt.Errorf("finanzas: no se pudo separar negocio y personal: %w", err)
		}
		if business {
			split.BusinessExpenseCents, split.BusinessIncomeCents = expense, income
		} else {
			split.PersonalExpenseCents, split.PersonalIncomeCents = expense, income
		}
	}
	return split, rows.Err()
}

// readInvoiced suma lo facturado en el periodo (con los totales de la vista de CFDI) y lo que
// falta por cobrar de las facturas emitidas, de cualquier fecha.
func readInvoiced(ctx context.Context, tx pgx.Tx, access spaces.Access, period dashboardPeriod) (InvoicedSummary, error) {
	totals, err := cfdiMonthTotals(ctx, tx, access.Space.ID, period.month,
		period.from.Format(time.DateOnly), period.until.Format(time.DateOnly))
	if err != nil {
		return InvoicedSummary{}, err
	}
	summary := InvoicedSummary{
		IssuedCount:      totals.Issued.Count,
		IssuedTotalCents: totals.Issued.TotalCents,
	}
	const query = `
		SELECT
			count(*),
			coalesce(sum(round(greatest(d.total_cents - konto_cfdi_applied(d.id), 0) * d.exchange_rate)), 0)::bigint
		FROM cfdi_documents d
		WHERE d.space_id = $1
		  AND d.direction = 'issued'
		  AND d.kind = 'I'
		  AND d.status IN ('pending', 'partial')`
	err = tx.QueryRow(ctx, query, access.Space.ID).Scan(&summary.PendingCount, &summary.PendingBalanceCents)
	if err != nil {
		return InvoicedSummary{}, fmt.Errorf("finanzas: no se pudieron sumar las facturas por cobrar: %w", err)
	}
	return summary, nil
}

// rangeTotals son los totales de un rango de fechas en la moneda base: ingresos, gastos netos
// (gastos menos devoluciones) con su número y por categoría principal, el neto de los ajustes de
// saldo y cuántos movimientos quedaron fuera por no tener tipo de cambio.
type rangeTotals struct {
	incomeCents     int64
	expenseCents    int64
	expenseCount    int
	unrecordedCents int64
	byCategory      map[string]*CategorySpend
	unconverted     int
}

// readRangeTotals suma los movimientos del espacio entre from (incluido) y until (excluido), con
// los filtros de scope. Las transferencias y los pagos de tarjeta no cuentan como gasto ni como
// ingreso (sección 8.1).
func readRangeTotals(ctx context.Context, tx pgx.Tx, access spaces.Access, from time.Time, until time.Time, scope movementScope) (rangeTotals, error) {
	filters, args := scope.sql(5)
	// Por tipo y categoría principal: lo que salió menos lo que entró (en ingresos, al revés).
	query := `
		SELECT
			t.type,
			coalesce(coalesce(c.parent_id, c.id)::text, ''),
			count(*),
			coalesce(sum(
				CASE
					WHEN t.direction = 'out' THEN ` + baseAmount("$4") + `
					ELSE -` + baseAmount("$4") + `
				END
			), 0),
			count(*) FILTER (WHERE ` + baseAmount("$4") + ` IS NULL)
		FROM transactions t
		JOIN accounts a
			ON a.id = t.account_id
		LEFT JOIN categories c
			ON c.id = t.category_id` + baseAmountJoin("$4") + `
		WHERE t.space_id = $1
		  AND t.deleted_at IS NULL
		  AND t.type IN ('expense', 'refund', 'income', 'adjustment')
		  AND t.date >= $2
		  AND t.date < $3` + filters + `
		GROUP BY 1, 2`
	rows, err := tx.Query(ctx, query, append([]any{
		access.Space.ID,
		from.Format(time.DateOnly),
		until.Format(time.DateOnly),
		access.Space.BaseCurrency,
	}, args...)...)
	if err != nil {
		return rangeTotals{}, fmt.Errorf("finanzas: no se pudieron sumar los movimientos: %w", err)
	}
	defer rows.Close()
	totals := rangeTotals{byCategory: map[string]*CategorySpend{}}
	for rows.Next() {
		var (
			kind, categoryID   string
			count, unconverted int
			net                int64
		)
		if err := rows.Scan(&kind, &categoryID, &count, &net, &unconverted); err != nil {
			return rangeTotals{}, fmt.Errorf("finanzas: no se pudieron sumar los movimientos: %w", err)
		}
		totals.unconverted += unconverted
		switch kind {
		case TypeIncome:
			totals.incomeCents -= net
		case TypeAdjustment:
			totals.unrecordedCents += net
		default:
			totals.expenseCents += net
			if kind == TypeExpense {
				totals.expenseCount += count
			}
			line, ok := totals.byCategory[categoryID]
			if !ok {
				line = &CategorySpend{CategoryID: categoryID}
				totals.byCategory[categoryID] = line
			}
			line.AmountCents += net
			line.Count += count
		}
	}
	if err := rows.Err(); err != nil {
		return rangeTotals{}, fmt.Errorf("finanzas: no se pudieron sumar los movimientos: %w", err)
	}
	return totals, nil
}

// sortedCategories pone en una lista el gasto por categoría, con nombre y color, de mayor a menor.
func sortedCategories(ctx context.Context, tx pgx.Tx, spaceID string, spent map[string]*CategorySpend) ([]CategorySpend, error) {
	list := []CategorySpend{}
	if len(spent) == 0 {
		return list, nil
	}
	if err := nameCategories(ctx, tx, spaceID, spent); err != nil {
		return nil, err
	}
	for _, line := range spent {
		list = append(list, *line)
	}
	sort.Slice(list, func(i, j int) bool {
		left, right := list[i], list[j]
		if left.AmountCents != right.AmountCents {
			return left.AmountCents > right.AmountCents
		}
		return left.Name < right.Name
	})
	return list, nil
}

// nameCategories completa el nombre, el color y el icono de las categorías del tablero. Un gasto
// sin categoría (no debería haberlo: se capturan en «Sin categoría») queda como «Sin categoría».
func nameCategories(ctx context.Context, tx pgx.Tx, spaceID string, spent map[string]*CategorySpend) error {
	const query = `
		SELECT
			id,
			name,
			color,
			coalesce(icon, '')
		FROM categories
		WHERE space_id = $1
		  AND parent_id IS NULL`
	rows, err := tx.Query(ctx, query, spaceID)
	if err != nil {
		return fmt.Errorf("finanzas: no se pudieron leer las categorías del tablero: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, color, icon string
		if err := rows.Scan(&id, &name, &color, &icon); err != nil {
			return fmt.Errorf("finanzas: no se pudo leer una categoría del tablero: %w", err)
		}
		if line, ok := spent[id]; ok {
			line.Name, line.Color, line.Icon = name, color, icon
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("finanzas: no se pudieron leer las categorías del tablero: %w", err)
	}
	if line, ok := spent[""]; ok {
		line.Name, line.Color, line.Icon = "Sin categoría", "slate", "tag"
	}
	return nil
}

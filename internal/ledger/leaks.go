package ledger

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Reglas de las fugas (sección 12.4).
const (
	// leakAboveAveragePercent es cuánto arriba de su promedio de tres meses tiene que ir una
	// categoría para marcarse.
	leakAboveAveragePercent = 20
	// leakNewSeriesMonths es cuántos meses atrás (además del mes) puede empezar un recurrente
	// para contarse como nuevo: su primer cargo cae en el mes o en los dos anteriores (D-082).
	leakNewSeriesMonths = 2
)

// Motivos por los que una categoría aparece en las fugas.
const (
	LeakAboveAverage = "average"
	LeakOverBudget   = "budget"
)

// Leaks es el tablero «Fugas del mes» (sección 12.4): lo que se fue sin registrar, intereses y
// comisiones, el gasto hormiga, los recurrentes (su total mensual y los nuevos), las categorías
// arriba de su promedio o de su tope y lo que falta identificar. Todo en la moneda base.
type Leaks struct {
	Month    string `json:"month"`
	Currency string `json:"currency"`
	// UnrecordedCents es el neto de los ajustes de verificación de saldo del mes: positivo si
	// salió dinero sin registro.
	UnrecordedCents int64 `json:"unrecorded_cents"`
	UnrecordedCount int   `json:"unrecorded_count"`
	// InterestFeesCents es el gasto neto en la categoría de sistema «Intereses y comisiones».
	InterestFeesCents int64          `json:"interest_fees_cents"`
	InterestFeesCount int            `json:"interest_fees_count"`
	Ant               AntExpenses    `json:"ant"`
	Recurring         LeakRecurring  `json:"recurring"`
	Categories        []LeakCategory `json:"categories"`
	ToIdentify        LeakToIdentify `json:"to_identify"`
	Unconverted       int            `json:"unconverted"`
}

// LeakRecurring son los recurrentes en las fugas: el total mensual de los confirmados, cuántas
// sugerencias esperan revisión y los que empezaron hace poco.
type LeakRecurring struct {
	MonthlyCents   int64             `json:"monthly_cents"`
	ConfirmedCount int               `json:"confirmed_count"`
	SuggestedCount int               `json:"suggested_count"`
	New            []RecurringSeries `json:"new"`
}

// LeakCategory es una categoría que se pasó de su promedio de tres meses (más de 20 %) o de su
// tope. AverageCents y ChangePercent van si se comparó con el promedio; LimitCents, si tiene
// tope.
type LeakCategory struct {
	CategoryID    string   `json:"category_id"`
	Name          string   `json:"name"`
	Color         string   `json:"color"`
	Icon          string   `json:"icon"`
	SpentCents    int64    `json:"spent_cents"`
	AverageCents  int64    `json:"average_cents"`
	ChangePercent *int     `json:"change_percent"`
	LimitCents    *int64   `json:"limit_cents"`
	Reasons       []string `json:"reasons"`
}

// LeakToIdentify es lo que sigue «Por identificar» en el espacio, de cualquier mes: cuántos
// movimientos y su importe de salida y de entrada.
type LeakToIdentify struct {
	Count    int   `json:"count"`
	OutCents int64 `json:"out_cents"`
	InCents  int64 `json:"in_cents"`
}

// LeaksOf arma las fugas de un mes (AAAA-MM; vacío es el mes en curso). Las ve cualquier
// miembro.
func (service *Service) LeaksOf(ctx context.Context, caller platform.Caller, spaceID string, month string) (Leaks, error) {
	var report Leaks
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		start, err := service.monthStart(access, month)
		if err != nil {
			return err
		}
		report = Leaks{
			Month:      start.Format("2006-01"),
			Currency:   access.Space.BaseCurrency,
			Categories: []LeakCategory{},
		}
		if err := readUnrecorded(ctx, tx, access, start, &report); err != nil {
			return err
		}
		if report.Ant, err = antExpenses(ctx, tx, access, start); err != nil {
			return err
		}
		if err := leakCategories(ctx, tx, access, start, &report); err != nil {
			return err
		}
		if err := leakRecurring(ctx, tx, access, start, service.today(access), &report); err != nil {
			return err
		}
		return readToIdentify(ctx, tx, access, &report)
	})
	if err != nil {
		return Leaks{}, err
	}
	return report, nil
}

// readUnrecorded suma los ajustes de verificación de saldo del mes: lo que salió menos lo que
// entró sin registro.
func readUnrecorded(ctx context.Context, tx pgx.Tx, access spaces.Access, start time.Time, report *Leaks) error {
	query := `
		SELECT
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
			ON a.id = t.account_id` + baseAmountJoin("$4") + `
		WHERE t.space_id = $1
		  AND t.deleted_at IS NULL
		  AND t.type = 'adjustment'
		  AND t.date >= $2
		  AND t.date < $3`
	var unconverted int
	err := tx.QueryRow(ctx, query,
		access.Space.ID,
		start.Format(time.DateOnly),
		start.AddDate(0, 1, 0).Format(time.DateOnly),
		access.Space.BaseCurrency,
	).Scan(&report.UnrecordedCount, &report.UnrecordedCents, &unconverted)
	if err != nil {
		return fmt.Errorf("finanzas: no se pudo sumar lo que salió sin registrar: %w", err)
	}
	report.Unconverted += unconverted
	return nil
}

// leakCategories suma intereses y comisiones y busca las categorías de gasto que van más de
// 20 % arriba de su promedio de los tres meses anteriores o arriba de su tope. Las categorías
// de sistema no se comparan: «Intereses y comisiones» y lo no registrado van en su propio
// renglón, y «Sin categoría» se ve en lo que falta identificar.
func leakCategories(ctx context.Context, tx pgx.Tx, access spaces.Access, start time.Time, report *Leaks) error {
	from := start.AddDate(0, -antPreviousMonths, 0)
	spending, unconverted, err := spendingByCategory(ctx, tx, access, from, start.AddDate(0, 1, 0))
	if err != nil {
		return err
	}
	// Los movimientos sin tipo de cambio de los cuatro meses: también mueven el promedio.
	report.Unconverted += unconverted

	const query = `
		SELECT
			id,
			name,
			color,
			coalesce(icon, ''),
			coalesce(parent_id::text, ''),
			coalesce(system_key, '')
		FROM categories
		WHERE space_id = $1
		  AND kind = 'expense'`
	rows, err := tx.Query(ctx, query, access.Space.ID)
	if err != nil {
		return fmt.Errorf("finanzas: no se pudieron leer las categorías de las fugas: %w", err)
	}
	type categoryInfo struct {
		name, color, icon, parentID, systemKey string
	}
	categories := map[string]categoryInfo{}
	for rows.Next() {
		var id string
		var info categoryInfo
		if err := rows.Scan(&id, &info.name, &info.color, &info.icon, &info.parentID, &info.systemKey); err != nil {
			rows.Close()
			return fmt.Errorf("finanzas: no se pudo leer una categoría de las fugas: %w", err)
		}
		categories[id] = info
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("finanzas: no se pudieron leer las categorías de las fugas: %w", err)
	}

	// Intereses y comisiones: la categoría de sistema y lo que tenga debajo.
	for id, info := range categories {
		if info.systemKey != SystemInterestFees {
			continue
		}
		report.InterestFeesCents = spentIn(spending, start, id)
		for _, line := range spending {
			if line.month.Equal(start) && (line.categoryID == id || line.parentID == id) {
				report.InterestFeesCount += line.count
			}
		}
	}

	found := map[string]*LeakCategory{}
	// Contra el promedio: las categorías principales, con sus subcategorías sumadas.
	for id, info := range categories {
		if info.parentID != "" || info.systemKey != "" {
			continue
		}
		spent := spentIn(spending, start, id)
		if spent <= 0 {
			continue
		}
		var previous int64
		for back := 1; back <= antPreviousMonths; back++ {
			previous += spentIn(spending, start.AddDate(0, -back, 0), id)
		}
		average := (previous + antPreviousMonths/2) / antPreviousMonths
		if average <= 0 || spent*100 <= average*(100+leakAboveAveragePercent) {
			continue
		}
		change := int(((spent-average)*100 + average/2) / average)
		found[id] = &LeakCategory{
			CategoryID:    id,
			Name:          info.name,
			Color:         info.color,
			Icon:          info.icon,
			SpentCents:    spent,
			AverageCents:  average,
			ChangePercent: &change,
			Reasons:       []string{LeakAboveAverage},
		}
	}
	// Contra el tope: cualquier categoría con tope prendido que ya lo pasó.
	budgets, _, err := listBudgets(ctx, tx, access, start)
	if err != nil {
		return err
	}
	for _, budget := range budgets {
		if !budget.Active || budget.SpentCents <= budget.MonthlyLimitCents {
			continue
		}
		limit := budget.MonthlyLimitCents
		line, ok := found[budget.CategoryID]
		if !ok {
			line = &LeakCategory{
				CategoryID: budget.CategoryID,
				Name:       budget.CategoryName,
				Color:      budget.CategoryColor,
				Icon:       budget.CategoryIcon,
				SpentCents: budget.SpentCents,
				Reasons:    []string{},
			}
			found[budget.CategoryID] = line
		}
		line.LimitCents = &limit
		line.Reasons = append(line.Reasons, LeakOverBudget)
	}
	for _, line := range found {
		report.Categories = append(report.Categories, *line)
	}
	sort.Slice(report.Categories, func(i, j int) bool {
		left, right := report.Categories[i], report.Categories[j]
		if left.SpentCents != right.SpentCents {
			return left.SpentCents > right.SpentCents
		}
		return left.Name < right.Name
	})
	return nil
}

// leakRecurring suma el total mensual de los recurrentes confirmados (en la moneda base, con el
// último tipo de cambio) y junta los que empezaron hace poco: los sugeridos y confirmados, aún
// vigentes, con su primer cargo en el mes o en los dos anteriores.
func leakRecurring(ctx context.Context, tx pgx.Tx, access spaces.Access, start time.Time, today time.Time, report *Leaks) error {
	series, err := listRecurring(ctx, tx, access, today)
	if err != nil {
		return err
	}
	rates, err := latestRates(ctx, tx, access.Space.ID)
	if err != nil {
		return err
	}
	report.Recurring.New = []RecurringSeries{}
	newSince := start.AddDate(0, -leakNewSeriesMonths, 0).Format(time.DateOnly)
	until := start.AddDate(0, 1, 0).Format(time.DateOnly)
	for _, item := range series {
		if !item.Active() || item.Lapsed {
			continue
		}
		if item.Status == RecurringConfirmed {
			report.Recurring.ConfirmedCount++
			if cents, ok := convertToBase(item.MonthlyCents, item.Currency, access.Space.BaseCurrency, rates); ok {
				report.Recurring.MonthlyCents += cents
			} else {
				report.Unconverted++
			}
		} else {
			report.Recurring.SuggestedCount++
		}
		if item.FirstDate != nil && *item.FirstDate >= newSince && *item.FirstDate < until {
			report.Recurring.New = append(report.Recurring.New, item)
		}
	}
	return nil
}

// readToIdentify cuenta lo que sigue «Por identificar» en el espacio y suma su importe de
// salida y de entrada en la moneda base.
func readToIdentify(ctx context.Context, tx pgx.Tx, access spaces.Access, report *Leaks) error {
	query := `
		SELECT
			count(*),
			coalesce(sum(` + baseAmount("$2") + `) FILTER (WHERE t.direction = 'out'), 0),
			coalesce(sum(` + baseAmount("$2") + `) FILTER (WHERE t.direction = 'in'), 0),
			count(*) FILTER (WHERE ` + baseAmount("$2") + ` IS NULL)
		FROM transactions t
		JOIN accounts a
			ON a.id = t.account_id` + baseAmountJoin("$2") + `
		WHERE t.space_id = $1
		  AND t.deleted_at IS NULL
		  AND t.status = 'to_identify'`
	var unconverted int
	err := tx.QueryRow(ctx, query, access.Space.ID, access.Space.BaseCurrency).Scan(
		&report.ToIdentify.Count,
		&report.ToIdentify.OutCents,
		&report.ToIdentify.InCents,
		&unconverted,
	)
	if err != nil {
		return fmt.Errorf("finanzas: no se pudo contar lo que falta identificar: %w", err)
	}
	report.Unconverted += unconverted
	return nil
}

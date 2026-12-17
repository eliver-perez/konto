package ledger

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Límites del umbral de gasto hormiga, en centavos: de un peso a diez mil.
const (
	MinAntThresholdCents int64 = 100
	MaxAntThresholdCents int64 = 1_000_000
	// antTopGroups es cuántos comercios y categorías con más compras chicas se muestran.
	antTopGroups = 5
	// antPreviousMonths es contra cuántos meses anteriores se compara.
	antPreviousMonths = 3
)

// AnalysisSettings son los ajustes del análisis de un espacio: por ahora, el umbral de gasto
// hormiga (sección 12.3).
type AnalysisSettings struct {
	// AntThresholdCents es el importe, en la moneda base, debajo del cual un gasto es hormiga.
	AntThresholdCents int64  `json:"ant_expense_threshold_cents"`
	Currency          string `json:"currency"`
}

// AntExpenses es el gasto hormiga de un mes (sección 12.3): las compras chicas (debajo del
// umbral del espacio), su total y su número, los comercios y las categorías con más compras
// chicas, y la comparación con el promedio de los tres meses anteriores. Va en la moneda base.
type AntExpenses struct {
	Month          string `json:"month"`
	Currency       string `json:"currency"`
	ThresholdCents int64  `json:"threshold_cents"`
	TotalCents     int64  `json:"total_cents"`
	Count          int    `json:"count"`
	// PreviousAverageCents es el promedio del total de los tres meses anteriores; ChangePercent,
	// cuánto cambió el mes contra ese promedio (nulo si el promedio es cero).
	PreviousAverageCents int64 `json:"previous_average_cents"`
	ChangePercent        *int  `json:"change_percent"`
	// Merchants y Categories son los cinco con más compras chicas del mes.
	Merchants  []AntGroup `json:"merchants"`
	Categories []AntGroup `json:"categories"`
	// Unconverted es cuántos gastos en otra moneda quedaron fuera por no tener tipo de cambio.
	Unconverted int `json:"unconverted"`
}

// AntGroup es un comercio o una categoría con sus compras chicas del mes.
type AntGroup struct {
	// Key es la clave del comercio o el identificador de la categoría (vacío sin categoría).
	Key        string `json:"key"`
	Name       string `json:"name"`
	Color      string `json:"color,omitempty"`
	Count      int    `json:"count"`
	TotalCents int64  `json:"total_cents"`
}

// readAntThreshold lee el umbral de gasto hormiga del espacio.
func readAntThreshold(ctx context.Context, tx pgx.Tx, spaceID string) (int64, error) {
	const query = `
		SELECT ant_expense_threshold_cents
		FROM spaces
		WHERE id = $1`
	var threshold int64
	if err := tx.QueryRow(ctx, query, spaceID).Scan(&threshold); err != nil {
		return 0, fmt.Errorf("finanzas: no se pudo leer el umbral de gasto hormiga: %w", err)
	}
	return threshold, nil
}

// AnalysisSettingsOf devuelve los ajustes del análisis del espacio. Los ve cualquier miembro.
func (service *Service) AnalysisSettingsOf(ctx context.Context, caller platform.Caller, spaceID string) (AnalysisSettings, error) {
	var settings AnalysisSettings
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		threshold, err := readAntThreshold(ctx, tx, access.Space.ID)
		settings = AnalysisSettings{AntThresholdCents: threshold, Currency: access.Space.BaseCurrency}
		return err
	})
	return settings, err
}

// SetAnalysisSettings cambia el umbral de gasto hormiga del espacio (de $1 a $10,000). Es
// configuración del espacio: la hace su Titular y va a la bitácora como cambio del espacio.
func (service *Service) SetAnalysisSettings(ctx context.Context, caller platform.Caller, spaceID string, thresholdCents int64) (AnalysisSettings, error) {
	var settings AnalysisSettings
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		if thresholdCents < MinAntThresholdCents || thresholdCents > MaxAntThresholdCents {
			return &platform.ValidationError{Fields: map[string]string{
				"ant_expense_threshold_cents": "El umbral va de $1.00 a $10,000.00.",
			}}
		}
		current, err := readAntThreshold(ctx, tx, access.Space.ID)
		if err != nil {
			return err
		}
		settings = AnalysisSettings{AntThresholdCents: thresholdCents, Currency: access.Space.BaseCurrency}
		if current == thresholdCents {
			return nil
		}
		const save = `
			UPDATE spaces
			SET ant_expense_threshold_cents = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, save, access.Space.ID, thresholdCents); err != nil {
			return fmt.Errorf("finanzas: no se pudo guardar el umbral de gasto hormiga: %w", err)
		}
		return record(ctx, tx, access, audit.ActionSpaceUpdated, audit.EntitySpace, access.Space.ID,
			map[string]any{"ant_expense_threshold_cents": current},
			map[string]any{"ant_expense_threshold_cents": thresholdCents},
		)
	})
	if err != nil {
		return AnalysisSettings{}, err
	}
	return settings, nil
}

// AntExpensesOf arma el gasto hormiga de un mes (AAAA-MM; vacío es el mes en curso). Lo ve
// cualquier miembro.
func (service *Service) AntExpensesOf(ctx context.Context, caller platform.Caller, spaceID string, month string) (AntExpenses, error) {
	var report AntExpenses
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		start, err := service.monthStart(access, month)
		if err != nil {
			return err
		}
		report, err = antExpenses(ctx, tx, access, start)
		return err
	})
	if err != nil {
		return AntExpenses{}, err
	}
	return report, nil
}

// antExpenses calcula el gasto hormiga del mes que empieza en start. Cuenta los gastos (no las
// devoluciones ni las mensualidades de MSI) cuyo importe en la moneda base es menor al umbral.
func antExpenses(ctx context.Context, tx pgx.Tx, access spaces.Access, start time.Time) (AntExpenses, error) {
	threshold, err := readAntThreshold(ctx, tx, access.Space.ID)
	if err != nil {
		return AntExpenses{}, err
	}
	report := AntExpenses{
		Month:          start.Format("2006-01"),
		Currency:       access.Space.BaseCurrency,
		ThresholdCents: threshold,
		Merchants:      []AntGroup{},
		Categories:     []AntGroup{},
	}
	from := start.AddDate(0, -antPreviousMonths, 0)
	until := start.AddDate(0, 1, 0)

	// Las compras chicas de los cuatro meses, una fila por compra del mes y por mes de los
	// anteriores. El umbral se compara con el importe ya en la moneda base.
	query := `
		WITH small AS (
			SELECT
				t.date,
				t.merchant_key,
				t.description,
				coalesce(c.parent_id, c.id) AS category_id,
				` + baseAmount("$4") + ` AS amount
			FROM transactions t
			JOIN accounts a
				ON a.id = t.account_id
			LEFT JOIN categories c
				ON c.id = t.category_id` + baseAmountJoin("$4") + `
			WHERE t.space_id = $1
			  AND t.deleted_at IS NULL
			  AND t.type = 'expense'
			  AND t.installment_plan_id IS NULL
			  AND t.date >= $2
			  AND t.date < $3
		)
		SELECT
			date_trunc('month', date)::date >= $6 AS current_month,
			CASE WHEN date >= $6 THEN coalesce(nullif(merchant_key, ''), upper(description)) ELSE '' END,
			CASE WHEN date >= $6 THEN coalesce(category_id::text, '') ELSE '' END,
			count(*) FILTER (WHERE amount IS NOT NULL AND amount < $5),
			coalesce(sum(amount) FILTER (WHERE amount < $5), 0),
			count(*) FILTER (WHERE amount IS NULL)
		FROM small
		GROUP BY 1, 2, 3`
	rows, err := tx.Query(ctx, query,
		access.Space.ID,
		from.Format(time.DateOnly),
		until.Format(time.DateOnly),
		access.Space.BaseCurrency,
		threshold,
		start.Format(time.DateOnly),
	)
	if err != nil {
		return AntExpenses{}, fmt.Errorf("finanzas: no se pudo calcular el gasto hormiga: %w", err)
	}
	defer rows.Close()
	merchants := map[string]*AntGroup{}
	categories := map[string]*AntGroup{}
	var previous int64
	for rows.Next() {
		var (
			current               bool
			merchantKey, category string
			count, unconverted    int
			total                 int64
		)
		if err := rows.Scan(&current, &merchantKey, &category, &count, &total, &unconverted); err != nil {
			return AntExpenses{}, fmt.Errorf("finanzas: no se pudo leer el gasto hormiga: %w", err)
		}
		if !current {
			previous += total
			continue
		}
		report.Unconverted += unconverted
		if count == 0 {
			continue
		}
		report.TotalCents += total
		report.Count += count
		addAntGroup(merchants, merchantKey, merchantKey, count, total)
		addAntGroup(categories, category, "", count, total)
	}
	if err := rows.Err(); err != nil {
		return AntExpenses{}, fmt.Errorf("finanzas: no se pudo leer el gasto hormiga: %w", err)
	}
	report.PreviousAverageCents = (previous + antPreviousMonths/2) / antPreviousMonths
	if report.PreviousAverageCents > 0 {
		change := int(((report.TotalCents-report.PreviousAverageCents)*100 + report.PreviousAverageCents/2) / report.PreviousAverageCents)
		report.ChangePercent = &change
	}
	report.Merchants = topAntGroups(merchants)
	if len(categories) > 0 {
		spent := map[string]*CategorySpend{}
		for id := range categories {
			spent[id] = &CategorySpend{CategoryID: id}
		}
		if err := nameCategories(ctx, tx, access.Space.ID, spent); err != nil {
			return AntExpenses{}, err
		}
		for id, group := range categories {
			group.Name, group.Color = spent[id].Name, spent[id].Color
		}
	}
	report.Categories = topAntGroups(categories)
	return report, nil
}

// addAntGroup suma compras chicas a un comercio o una categoría.
func addAntGroup(groups map[string]*AntGroup, key string, name string, count int, total int64) {
	group, ok := groups[key]
	if !ok {
		group = &AntGroup{Key: key, Name: name}
		groups[key] = group
	}
	group.Count += count
	group.TotalCents += total
}

// topAntGroups devuelve los grupos con más compras chicas (y, a igual número, más importe),
// hasta antTopGroups.
func topAntGroups(groups map[string]*AntGroup) []AntGroup {
	list := make([]AntGroup, 0, len(groups))
	for _, group := range groups {
		list = append(list, *group)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Count != list[j].Count {
			return list[i].Count > list[j].Count
		}
		if list[i].TotalCents != list[j].TotalCents {
			return list[i].TotalCents > list[j].TotalCents
		}
		return list[i].Name < list[j].Name
	})
	if len(list) > antTopGroups {
		list = list[:antTopGroups]
	}
	return list
}

package ledger

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/insights"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Estados de una serie recurrente (sección 12.2).
const (
	RecurringSuggested = "suggested"
	RecurringConfirmed = "confirmed"
	RecurringIgnored   = "ignored"
	RecurringEnded     = "ended"
)

// Orígenes de una serie: la detectó el worker o la dio de alta el Titular.
const (
	RecurringDetected = "detected"
	RecurringManual   = "manual"
)

// MaxRecurringName es el largo máximo del nombre de una serie.
const MaxRecurringName = 100

// RecurringSeries es una serie de cargos recurrentes del espacio (sección 12.2): una suscripción
// o un servicio que se cobra solo, detectado en los movimientos, o un gasto fijo que el Titular
// dio de alta a mano (renta, colegiaturas).
type RecurringSeries struct {
	ID string `json:"id"`
	// Name es el nombre que le dio el Titular. En una sugerida suele estar vacío: la interfaz
	// muestra el comercio.
	Name        string `json:"name"`
	MerchantKey string `json:"merchant_key"`
	// AccountID es la cuenta de los cargos; nula en una manual sin cuenta.
	AccountID   *string `json:"account_id"`
	AccountName string  `json:"account_name"`
	// Currency es la moneda de los importes: la de la cuenta, o la base del espacio.
	Currency           string `json:"currency"`
	Frequency          string `json:"frequency"`
	TypicalAmountCents int64  `json:"typical_amount_cents"`
	LastAmountCents    *int64 `json:"last_amount_cents"`
	// FirstDate es el primer cargo que se le conoce; LastDate, el último.
	FirstDate        *string `json:"first_date"`
	LastDate         *string `json:"last_date"`
	NextExpectedDate *string `json:"next_expected_date"`
	// ChargeCount es cuántos cargos de los últimos 13 meses forman la serie.
	ChargeCount   int     `json:"charge_count"`
	Status        string  `json:"status"`
	Source        string  `json:"source"`
	CategoryID    *string `json:"category_id"`
	CategoryName  string  `json:"category_name"`
	CategoryColor string  `json:"category_color"`
	// MonthlyCents es lo que la serie compromete al mes, en su moneda.
	MonthlyCents int64 `json:"monthly_cents"`
	// Overdue dice si el cargo que se esperaba no llegó a tiempo (posible cancelación o cambio
	// de tarjeta); Lapsed, si dejó de cobrar hace dos periodos (ya no cuenta como vigente).
	Overdue bool `json:"overdue"`
	Lapsed  bool `json:"lapsed"`
	// PriceUp dice si el último cargo pasó del típico por más de 5 %.
	PriceUp         bool       `json:"price_up"`
	StatusChangedAt *time.Time `json:"status_changed_at"`
	CreatedAt       time.Time  `json:"created_at"`
}

// Active dice si la serie cuenta como gasto recurrente vigente: confirmada, o sugerida que no
// dejó de cobrar.
func (series RecurringSeries) Active() bool {
	return series.Status == RecurringConfirmed || (series.Status == RecurringSuggested && !series.Lapsed)
}

// RecurringCharge es un cargo de una serie: un gasto de su comercio en su cuenta.
type RecurringCharge struct {
	TransactionID string `json:"transaction_id"`
	Date          string `json:"date"`
	Description   string `json:"description"`
	AmountCents   int64  `json:"amount_cents"`
}

// RecurringDetail es una serie con sus cargos de los últimos 13 meses, del más reciente al más
// antiguo.
type RecurringDetail struct {
	RecurringSeries
	Charges []RecurringCharge `json:"charges"`
}

// RecurringInput son los datos de una serie que captura el Titular. Al confirmar una detectada
// solo cuentan el nombre y la categoría; en una manual, todos.
type RecurringInput struct {
	Name        string
	CategoryID  string
	Frequency   string
	AmountCents int64
	// NextExpectedDate es la fecha del siguiente cargo (AAAA-MM-DD).
	NextExpectedDate string
	AccountID        string
}

// RecurringDetection es el resultado de una pasada de la detección en un espacio.
type RecurringDetection struct {
	// Created son las series nuevas que se sugirieron; Reopened, las terminadas que volvieron a
	// cobrar y quedaron otra vez sugeridas; Updated, las que cambiaron sus datos.
	Created  int `json:"created"`
	Reopened int `json:"reopened"`
	Updated  int `json:"updated"`
	// Date es el día de la pasada en la zona del espacio (AAAA-MM-DD).
	Date string `json:"date"`
	// Skipped dice que la pasada diaria no corrió porque ese día ya había corrido.
	Skipped bool `json:"-"`
}

// recurringColumns son las columnas con las que se lee una serie. Va con recurringFrom y con
// scanRecurring; $2 es la moneda base del espacio.
const recurringColumns = `
			r.id,
			r.name,
			r.merchant_key,
			r.account_id::text,
			coalesce(a.name, ''),
			coalesce(a.currency, $2),
			r.frequency,
			r.typical_amount_cents,
			r.last_amount_cents,
			r.first_date,
			r.last_date,
			r.next_expected_date,
			r.charge_count,
			r.status,
			r.source,
			r.category_id::text,
			coalesce(c.name, ''),
			coalesce(c.color, ''),
			r.status_changed_at,
			r.created_at`

// recurringFrom es el origen de las consultas de series: la serie con su cuenta y su categoría.
const recurringFrom = `
		FROM recurring_series r
		LEFT JOIN accounts a
			ON a.id = r.account_id
		LEFT JOIN categories c
			ON c.id = r.category_id`

// scanRecurring lee una fila con las columnas de recurringColumns y completa lo que se calcula
// con la fecha de hoy.
func scanRecurring(row pgx.Row, today time.Time) (RecurringSeries, error) {
	var (
		series                    RecurringSeries
		firstDate, lastDate, next *time.Time
	)
	err := row.Scan(
		&series.ID,
		&series.Name,
		&series.MerchantKey,
		&series.AccountID,
		&series.AccountName,
		&series.Currency,
		&series.Frequency,
		&series.TypicalAmountCents,
		&series.LastAmountCents,
		&firstDate,
		&lastDate,
		&next,
		&series.ChargeCount,
		&series.Status,
		&series.Source,
		&series.CategoryID,
		&series.CategoryName,
		&series.CategoryColor,
		&series.StatusChangedAt,
		&series.CreatedAt,
	)
	if err != nil {
		return RecurringSeries{}, err
	}
	frequency := insights.Frequency(series.Frequency)
	series.MonthlyCents = insights.MonthlyCents(series.TypicalAmountCents, frequency)
	if lastDate != nil {
		text := lastDate.Format(time.DateOnly)
		series.LastDate = &text
		live := series.Status == RecurringSuggested || series.Status == RecurringConfirmed
		_, late := insights.Overdue(*lastDate, frequency, today)
		series.Overdue = live && late
		series.Lapsed = insights.Lapsed(*lastDate, frequency, today)
	}
	if next != nil {
		text := next.Format(time.DateOnly)
		series.NextExpectedDate = &text
	}
	if firstDate != nil {
		text := firstDate.Format(time.DateOnly)
		series.FirstDate = &text
	}
	if series.LastAmountCents != nil {
		series.PriceUp = *series.LastAmountCents*100 > series.TypicalAmountCents*(100+insights.PriceUpPercent)
	}
	return series, nil
}

// listRecurring lee las series de un espacio: primero las sugeridas, luego las confirmadas, las
// terminadas y las ignoradas; dentro de cada grupo, por nombre o comercio.
func listRecurring(ctx context.Context, tx pgx.Tx, access spaces.Access, today time.Time) ([]RecurringSeries, error) {
	query := `
		SELECT` + recurringColumns + recurringFrom + `
		WHERE r.space_id = $1
		ORDER BY
			CASE r.status
				WHEN 'suggested' THEN 1
				WHEN 'confirmed' THEN 2
				WHEN 'ended' THEN 3
				ELSE 4
			END,
			lower(coalesce(nullif(r.name, ''), r.merchant_key)),
			r.id`
	rows, err := tx.Query(ctx, query, access.Space.ID, access.Space.BaseCurrency)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los gastos recurrentes: %w", err)
	}
	defer rows.Close()
	list := []RecurringSeries{}
	for rows.Next() {
		series, err := scanRecurring(rows, today)
		if err != nil {
			return nil, fmt.Errorf("finanzas: no se pudo leer un gasto recurrente: %w", err)
		}
		list = append(list, series)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los gastos recurrentes: %w", err)
	}
	return list, nil
}

// findRecurring lee una serie del espacio; con lock, bloquea su fila para cambiarla.
func findRecurring(ctx context.Context, tx pgx.Tx, access spaces.Access, id string, today time.Time, lock bool) (RecurringSeries, error) {
	if !db.IsUUID(id) {
		return RecurringSeries{}, platform.ErrNotFound
	}
	query := `
		SELECT` + recurringColumns + recurringFrom + `
		WHERE r.space_id = $1
		  AND r.id = $3`
	if lock {
		query += `
		FOR UPDATE OF r`
	}
	series, err := scanRecurring(tx.QueryRow(ctx, query, access.Space.ID, access.Space.BaseCurrency, id), today)
	if errors.Is(err, pgx.ErrNoRows) {
		return RecurringSeries{}, platform.ErrNotFound
	}
	if err != nil {
		return RecurringSeries{}, fmt.Errorf("finanzas: no se pudo leer el gasto recurrente: %w", err)
	}
	return series, nil
}

// RecurringSeriesList devuelve las series del espacio. Las ve cualquier miembro.
func (service *Service) RecurringSeriesList(ctx context.Context, caller platform.Caller, spaceID string) ([]RecurringSeries, error) {
	var list []RecurringSeries
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		var err error
		list, err = listRecurring(ctx, tx, access, service.today(access))
		return err
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// RecurringSeriesDetail devuelve una serie con sus cargos de los últimos 13 meses. La ve
// cualquier miembro.
func (service *Service) RecurringSeriesDetail(ctx context.Context, caller platform.Caller, spaceID string, seriesID string) (RecurringDetail, error) {
	var detail RecurringDetail
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		today := service.today(access)
		series, err := findRecurring(ctx, tx, access, seriesID, today, false)
		if err != nil {
			return err
		}
		detail = RecurringDetail{RecurringSeries: series, Charges: []RecurringCharge{}}
		if series.AccountID == nil || series.MerchantKey == "" {
			return nil
		}
		query := `
			SELECT
				t.id,
				t.date,
				t.description,
				t.amount_cents
			FROM transactions t
			WHERE ` + seriesCharges("$1", "$4") + `
			  AND t.account_id = $2
			  AND t.merchant_key = $3
			ORDER BY
				t.date DESC,
				t.id DESC`
		rows, err := tx.Query(ctx, query, access.Space.ID, *series.AccountID, series.MerchantKey, lookbackStart(today))
		if err != nil {
			return fmt.Errorf("finanzas: no se pudieron leer los cargos del gasto recurrente: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var (
				charge RecurringCharge
				date   time.Time
			)
			if err := rows.Scan(&charge.TransactionID, &date, &charge.Description, &charge.AmountCents); err != nil {
				return fmt.Errorf("finanzas: no se pudo leer un cargo del gasto recurrente: %w", err)
			}
			charge.Date = date.Format(time.DateOnly)
			detail.Charges = append(detail.Charges, charge)
		}
		return rows.Err()
	})
	if err != nil {
		return RecurringDetail{}, err
	}
	return detail, nil
}

// seriesCharges es la condición de los cargos que cuentan para las series: gastos vivos del
// espacio (el parámetro spaceParam) con comercio, desde el inicio de la ventana (sinceParam),
// que no son mensualidades de MSI (esas ya están en su plan). Los parámetros son marcadores
// fijos del código, nunca datos.
func seriesCharges(spaceParam string, sinceParam string) string {
	return `t.space_id = ` + spaceParam + `
			  AND t.deleted_at IS NULL
			  AND t.type = 'expense'
			  AND t.merchant_key <> ''
			  AND t.installment_plan_id IS NULL
			  AND t.date >= ` + sinceParam
}

// lookbackStart es el primer día de la ventana de la detección: 13 meses antes de hoy.
func lookbackStart(today time.Time) time.Time {
	return today.AddDate(0, -insights.LookbackMonths, 0)
}

// chargeGroup son los cargos de un comercio en una cuenta, con la categoría que más usan.
type chargeGroup struct {
	accountID   string
	merchantKey string
	charges     []insights.Charge
	categories  map[string]int
	// lastCategory es la categoría del cargo más reciente, para desempatar.
	lastCategory string
}

// category devuelve la categoría más usada por los cargos del grupo (la del más reciente si hay
// empate), o vacío si ninguno tiene.
func (group *chargeGroup) category() string {
	best, count := "", 0
	for id, uses := range group.categories {
		if uses > count || (uses == count && id == group.lastCategory) {
			best, count = id, uses
		}
	}
	return best
}

// storedSeries es una serie como está guardada, para que la detección compare y actualice.
type storedSeries struct {
	id              string
	source          string
	status          string
	frequency       insights.Frequency
	accountID       string
	merchantKey     string
	typical         int64
	last            *int64
	firstDate       *time.Time
	lastDate        *time.Time
	next            *time.Time
	count           int
	categoryID      string
	statusChangedAt *time.Time
}

// DetectRecurring corre la detección de cargos recurrentes en un espacio (sección 12.2): junta
// los gastos de los últimos 13 meses por comercio y cuenta, sugiere las series nuevas que
// cumplen las reglas de insights.Detect y pone al día las que ya existen (importe típico,
// último cargo, siguiente esperado). Las ignoradas no se tocan; una terminada que vuelve a
// cobrar queda otra vez sugerida. A las manuales sin cargos se les adelanta la fecha del
// siguiente cargo cuando pasa.
//
// La corre el Titular desde la pantalla («Buscar ahora») y el worker a diario con
// DetectRecurringDaily. No va a la bitácora (D-081).
func (service *Service) DetectRecurring(ctx context.Context, caller platform.Caller, spaceID string) (RecurringDetection, error) {
	return service.detectRecurring(ctx, caller, spaceID, "")
}

// DetectRecurringDaily es la pasada diaria del worker, con el alcance de un Titular del
// espacio: si lastDate (AAAA-MM-DD) ya es hoy en la zona del espacio, no hace nada y devuelve
// Skipped.
func (service *Service) DetectRecurringDaily(ctx context.Context, caller platform.Caller, spaceID string, lastDate string) (RecurringDetection, error) {
	return service.detectRecurring(ctx, caller, spaceID, lastDate)
}

// detectRecurring corre la detección; lastDate es el último día en que ya corrió (vacío para
// correrla siempre).
func (service *Service) detectRecurring(ctx context.Context, caller platform.Caller, spaceID string, lastDate string) (RecurringDetection, error) {
	var result RecurringDetection
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		today := service.today(access)
		result = RecurringDetection{Date: today.Format(time.DateOnly)}
		if result.Date == lastDate {
			result.Skipped = true
			return nil
		}
		groups, err := readChargeGroups(ctx, tx, access.Space.ID, today)
		if err != nil {
			return err
		}
		stored, err := readStoredSeries(ctx, tx, access.Space.ID)
		if err != nil {
			return err
		}
		byKey := map[[2]string]storedSeries{}
		for _, series := range stored {
			if series.source == RecurringDetected {
				byKey[[2]string{series.accountID, series.merchantKey}] = series
			}
		}
		location, err := time.LoadLocation(access.Space.Timezone)
		if err != nil {
			location = time.UTC
		}
		for _, group := range groups {
			current, exists := byKey[[2]string{group.accountID, group.merchantKey}]
			if !exists {
				pattern, ok := insights.Detect(group.charges)
				if !ok {
					continue
				}
				created, err := service.suggestSeries(ctx, tx, access, group, pattern)
				if err != nil {
					return err
				}
				if created {
					result.Created++
				}
				continue
			}
			switch current.status {
			case RecurringIgnored:
				continue
			case RecurringEnded:
				pattern, ok := insights.Detect(group.charges)
				if !ok || current.statusChangedAt == nil {
					continue
				}
				endedOn := current.statusChangedAt.In(location)
				endedDate := time.Date(endedOn.Year(), endedOn.Month(), endedOn.Day(), 0, 0, 0, 0, time.UTC)
				if !pattern.LastDate.After(endedDate) {
					continue
				}
				if err := service.reopenSeries(ctx, tx, current, group, pattern); err != nil {
					return err
				}
				result.Reopened++
				continue
			}
			frequency := current.frequency
			if current.status == RecurringSuggested {
				if pattern, ok := insights.Detect(group.charges); ok {
					frequency = pattern.Frequency
				}
			}
			pattern := insights.Summarize(group.charges, frequency)
			changed, err := refreshSeries(ctx, tx, current, group, pattern)
			if err != nil {
				return err
			}
			if changed {
				result.Updated++
			}
		}
		rolled, err := rollManualSeries(ctx, tx, stored, today)
		if err != nil {
			return err
		}
		result.Updated += rolled
		return nil
	})
	if err != nil {
		return RecurringDetection{}, err
	}
	return result, nil
}

// readChargeGroups lee los cargos de los últimos 13 meses del espacio, agrupados por cuenta y
// comercio, en orden de fecha.
func readChargeGroups(ctx context.Context, tx pgx.Tx, spaceID string, today time.Time) ([]*chargeGroup, error) {
	query := `
		SELECT
			t.account_id::text,
			t.merchant_key,
			t.date,
			t.amount_cents,
			coalesce(t.category_id::text, '')
		FROM transactions t
		WHERE ` + seriesCharges("$1", "$3") + `
		  AND t.date <= $2
		ORDER BY
			t.account_id,
			t.merchant_key,
			t.date,
			t.id`
	rows, err := tx.Query(ctx, query, spaceID, today, lookbackStart(today))
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los cargos para los recurrentes: %w", err)
	}
	defer rows.Close()
	var (
		groups  []*chargeGroup
		current *chargeGroup
	)
	for rows.Next() {
		var (
			accountID, merchantKey, categoryID string
			date                               time.Time
			amount                             int64
		)
		if err := rows.Scan(&accountID, &merchantKey, &date, &amount, &categoryID); err != nil {
			return nil, fmt.Errorf("finanzas: no se pudo leer un cargo para los recurrentes: %w", err)
		}
		if current == nil || current.accountID != accountID || current.merchantKey != merchantKey {
			current = &chargeGroup{accountID: accountID, merchantKey: merchantKey, categories: map[string]int{}}
			groups = append(groups, current)
		}
		current.charges = append(current.charges, insights.Charge{Date: date, AmountCents: amount})
		if categoryID != "" {
			current.categories[categoryID]++
			current.lastCategory = categoryID
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los cargos para los recurrentes: %w", err)
	}
	return groups, nil
}

// readStoredSeries lee, con sus filas bloqueadas, las series del espacio tal como están
// guardadas.
func readStoredSeries(ctx context.Context, tx pgx.Tx, spaceID string) ([]storedSeries, error) {
	const query = `
		SELECT
			id,
			source,
			status,
			frequency,
			coalesce(account_id::text, ''),
			merchant_key,
			typical_amount_cents,
			last_amount_cents,
			first_date,
			last_date,
			next_expected_date,
			charge_count,
			coalesce(category_id::text, ''),
			status_changed_at
		FROM recurring_series
		WHERE space_id = $1
		ORDER BY id
		FOR UPDATE`
	rows, err := tx.Query(ctx, query, spaceID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer las series guardadas: %w", err)
	}
	defer rows.Close()
	var list []storedSeries
	for rows.Next() {
		var (
			series    storedSeries
			frequency string
		)
		err := rows.Scan(
			&series.id,
			&series.source,
			&series.status,
			&frequency,
			&series.accountID,
			&series.merchantKey,
			&series.typical,
			&series.last,
			&series.firstDate,
			&series.lastDate,
			&series.next,
			&series.count,
			&series.categoryID,
			&series.statusChangedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("finanzas: no se pudo leer una serie guardada: %w", err)
		}
		series.frequency = insights.Frequency(frequency)
		list = append(list, series)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer las series guardadas: %w", err)
	}
	return list, nil
}

// suggestSeries guarda una serie nueva sugerida. Si otra pasada la guardó al mismo tiempo, no
// hace nada y devuelve false.
func (service *Service) suggestSeries(ctx context.Context, tx pgx.Tx, access spaces.Access, group *chargeGroup, pattern insights.Pattern) (bool, error) {
	const insert = `
		INSERT INTO recurring_series (
			client_id,
			space_id,
			merchant_key,
			account_id,
			frequency,
			typical_amount_cents,
			last_amount_cents,
			first_date,
			last_date,
			next_expected_date,
			charge_count,
			status,
			source,
			category_id
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'suggested', 'detected', $12)
		ON CONFLICT (space_id, account_id, merchant_key) WHERE source = 'detected' DO NOTHING`
	tag, err := tx.Exec(ctx, insert,
		access.Caller.Identity.ClientID,
		access.Space.ID,
		group.merchantKey,
		group.accountID,
		string(pattern.Frequency),
		pattern.TypicalCents,
		pattern.LastCents,
		pattern.FirstDate,
		pattern.LastDate,
		pattern.NextDate,
		pattern.Count,
		nullable(group.category()),
	)
	if err != nil {
		return false, fmt.Errorf("finanzas: no se pudo sugerir un gasto recurrente: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// reopenSeries vuelve a sugerir una serie terminada que volvió a cobrar.
func (service *Service) reopenSeries(ctx context.Context, tx pgx.Tx, current storedSeries, group *chargeGroup, pattern insights.Pattern) error {
	const reopen = `
		UPDATE recurring_series
		SET
			status = 'suggested',
			status_changed_at = $2,
			frequency = $3,
			typical_amount_cents = $4,
			last_amount_cents = $5,
			last_date = $6,
			next_expected_date = $7,
			charge_count = $8,
			first_date = $9
		WHERE id = $1`
	_, err := tx.Exec(ctx, reopen,
		current.id,
		service.now(),
		string(pattern.Frequency),
		pattern.TypicalCents,
		pattern.LastCents,
		pattern.LastDate,
		pattern.NextDate,
		pattern.Count,
		pattern.FirstDate,
	)
	if err != nil {
		return fmt.Errorf("finanzas: no se pudo volver a sugerir un gasto recurrente: %w", err)
	}
	return nil
}

// refreshSeries pone al día los datos de una serie sugerida o confirmada con sus cargos. A una
// sugerida también le pone la categoría que más usan sus cargos; la de una confirmada es la que
// eligió el Titular. Solo escribe si algo cambió, y dice si cambió.
func refreshSeries(ctx context.Context, tx pgx.Tx, current storedSeries, group *chargeGroup, pattern insights.Pattern) (bool, error) {
	category := current.categoryID
	if current.status == RecurringSuggested {
		if used := group.category(); used != "" {
			category = used
		}
	}
	// El primer cargo solo se mueve hacia atrás: los que salen de la ventana de 13 meses no
	// hacen nueva a una serie vieja.
	first := pattern.FirstDate
	if current.firstDate != nil && current.firstDate.Before(first) {
		first = *current.firstDate
	}
	same := current.frequency == pattern.Frequency &&
		current.firstDate != nil && current.firstDate.Equal(first) &&
		current.typical == pattern.TypicalCents &&
		current.last != nil && *current.last == pattern.LastCents &&
		current.lastDate != nil && current.lastDate.Equal(pattern.LastDate) &&
		current.next != nil && current.next.Equal(pattern.NextDate) &&
		current.count == pattern.Count &&
		current.categoryID == category
	if same {
		return false, nil
	}
	const save = `
		UPDATE recurring_series
		SET
			frequency = $2,
			typical_amount_cents = $3,
			last_amount_cents = $4,
			last_date = $5,
			next_expected_date = $6,
			charge_count = $7,
			category_id = $8,
			first_date = $9
		WHERE id = $1`
	_, err := tx.Exec(ctx, save,
		current.id,
		string(pattern.Frequency),
		pattern.TypicalCents,
		pattern.LastCents,
		pattern.LastDate,
		pattern.NextDate,
		pattern.Count,
		nullable(category),
		first,
	)
	if err != nil {
		return false, fmt.Errorf("finanzas: no se pudo poner al día un gasto recurrente: %w", err)
	}
	return true, nil
}

// rollManualSeries adelanta la fecha del siguiente cargo de las series manuales confirmadas
// cuando ya pasó: la renta del día 5 espera el 5 del mes siguiente. Devuelve cuántas movió.
func rollManualSeries(ctx context.Context, tx pgx.Tx, stored []storedSeries, today time.Time) (int, error) {
	moved := 0
	for _, series := range stored {
		if series.source != RecurringManual || series.status != RecurringConfirmed || series.next == nil {
			continue
		}
		next := *series.next
		for next.Before(today) {
			next = insights.NextDate(next, series.frequency)
		}
		if next.Equal(*series.next) {
			continue
		}
		const roll = `
			UPDATE recurring_series
			SET next_expected_date = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, roll, series.id, next); err != nil {
			return moved, fmt.Errorf("finanzas: no se pudo adelantar un gasto fijo: %w", err)
		}
		moved++
	}
	return moved, nil
}

// CreateRecurring da de alta un gasto fijo a mano (renta, colegiaturas): nace confirmado, con
// nombre, frecuencia, importe y la fecha del siguiente cargo; la categoría y la cuenta son
// opcionales. Es configuración del espacio: la hace su Titular.
func (service *Service) CreateRecurring(ctx context.Context, caller platform.Caller, spaceID string, input RecurringInput) (RecurringSeries, error) {
	var created RecurringSeries
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		row := checkRecurring(ctx, tx, access, service.today(access), input, true, problems)
		if err := problems.err(); err != nil {
			return err
		}
		id := db.NewID()
		const insert = `
			INSERT INTO recurring_series (
				id,
				client_id,
				space_id,
				account_id,
				frequency,
				typical_amount_cents,
				next_expected_date,
				status,
				source,
				category_id,
				name,
				status_changed_at
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 'confirmed', 'manual', $8, $9, $10)`
		_, err := tx.Exec(ctx, insert,
			id,
			access.Caller.Identity.ClientID,
			access.Space.ID,
			nullable(row.accountID),
			row.frequency,
			row.amount,
			row.next,
			nullable(row.categoryID),
			row.name,
			service.now(),
		)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo dar de alta el gasto fijo: %w", err)
		}
		if err := record(ctx, tx, access, audit.ActionRecurringCreated, audit.EntityRecurringSeries, id, nil, row.fields(true)); err != nil {
			return err
		}
		created, err = findRecurring(ctx, tx, access, id, service.today(access), false)
		return err
	})
	if err != nil {
		return RecurringSeries{}, err
	}
	return created, nil
}

// UpdateRecurring cambia una serie confirmada: el nombre y la categoría; en una manual, también
// la frecuencia, el importe, la fecha del siguiente cargo y la cuenta (en una detectada esos
// datos salen de sus cargos).
func (service *Service) UpdateRecurring(ctx context.Context, caller platform.Caller, spaceID string, seriesID string, input RecurringInput) (RecurringSeries, error) {
	return service.changeRecurring(ctx, caller, spaceID, seriesID, func(tx pgx.Tx, access spaces.Access, current RecurringSeries) error {
		if current.Status != RecurringConfirmed {
			return &platform.ConflictError{Message: "Solo se cambia un gasto fijo confirmado."}
		}
		manual := current.Source == RecurringManual
		problems := newProblems()
		row := checkRecurring(ctx, tx, access, service.today(access), input, manual, problems)
		if err := problems.err(); err != nil {
			return err
		}
		before := recurringFieldsOf(current, manual)
		after := row.fields(manual)
		if _, changed := audit.Changes(before, after); changed == nil {
			return nil
		}
		if manual {
			const save = `
				UPDATE recurring_series
				SET
					name = $2,
					category_id = $3,
					frequency = $4,
					typical_amount_cents = $5,
					next_expected_date = $6,
					account_id = $7
				WHERE id = $1`
			_, err := tx.Exec(ctx, save,
				current.ID,
				row.name,
				nullable(row.categoryID),
				row.frequency,
				row.amount,
				row.next,
				nullable(row.accountID),
			)
			if err != nil {
				return fmt.Errorf("finanzas: no se pudo cambiar el gasto fijo: %w", err)
			}
		} else {
			const save = `
				UPDATE recurring_series
				SET
					name = $2,
					category_id = $3
				WHERE id = $1`
			if _, err := tx.Exec(ctx, save, current.ID, row.name, nullable(row.categoryID)); err != nil {
				return fmt.Errorf("finanzas: no se pudo cambiar el gasto fijo: %w", err)
			}
		}
		_, err := recordChanges(ctx, tx, access, audit.ActionRecurringUpdated, audit.EntityRecurringSeries, current.ID, before, after)
		return err
	})
}

// ConfirmRecurring confirma una serie sugerida con su nombre y su categoría (sección 12.2): pasa
// a los gastos fijos. Confirmar una ya confirmada solo cambia esos datos.
func (service *Service) ConfirmRecurring(ctx context.Context, caller platform.Caller, spaceID string, seriesID string, input RecurringInput) (RecurringSeries, error) {
	return service.changeRecurring(ctx, caller, spaceID, seriesID, func(tx pgx.Tx, access spaces.Access, current RecurringSeries) error {
		if current.Status != RecurringSuggested {
			return &platform.ConflictError{Message: "Solo se confirma un cargo recurrente sugerido."}
		}
		problems := newProblems()
		row := checkRecurring(ctx, tx, access, service.today(access), input, false, problems)
		if err := problems.err(); err != nil {
			return err
		}
		const confirm = `
			UPDATE recurring_series
			SET
				status = 'confirmed',
				status_changed_at = $2,
				name = $3,
				category_id = $4
			WHERE id = $1`
		if _, err := tx.Exec(ctx, confirm, current.ID, service.now(), row.name, nullable(row.categoryID)); err != nil {
			return fmt.Errorf("finanzas: no se pudo confirmar el cargo recurrente: %w", err)
		}
		after := row.fields(false)
		after["status"] = RecurringConfirmed
		return record(ctx, tx, access, audit.ActionRecurringConfirmed, audit.EntityRecurringSeries, current.ID, map[string]any{"status": current.Status}, after)
	})
}

// IgnoreRecurring ignora una serie detectada: sale de la lista de sugerencias y de los gastos
// fijos, y no se vuelve a sugerir. Una manual no se ignora: se termina.
func (service *Service) IgnoreRecurring(ctx context.Context, caller platform.Caller, spaceID string, seriesID string) (RecurringSeries, error) {
	return service.changeRecurring(ctx, caller, spaceID, seriesID, func(tx pgx.Tx, access spaces.Access, current RecurringSeries) error {
		if current.Source == RecurringManual {
			return &platform.ConflictError{Message: "Un gasto fijo dado de alta a mano no se ignora: márcalo como terminado."}
		}
		if current.Status == RecurringIgnored {
			return nil
		}
		return service.setRecurringStatus(ctx, tx, access, current, RecurringIgnored, audit.ActionRecurringIgnored)
	})
}

// EndRecurring marca una serie como terminada (se canceló la suscripción, se acabó la renta).
// Si una detectada vuelve a cobrar, la detección la sugiere otra vez.
func (service *Service) EndRecurring(ctx context.Context, caller platform.Caller, spaceID string, seriesID string) (RecurringSeries, error) {
	return service.changeRecurring(ctx, caller, spaceID, seriesID, func(tx pgx.Tx, access spaces.Access, current RecurringSeries) error {
		switch current.Status {
		case RecurringEnded:
			return nil
		case RecurringIgnored:
			return &platform.ConflictError{Message: "El cargo está ignorado: vuélvelo a abrir primero."}
		}
		return service.setRecurringStatus(ctx, tx, access, current, RecurringEnded, audit.ActionRecurringEnded)
	})
}

// RestoreRecurring vuelve a abrir una serie ignorada o terminada: la ignorada vuelve a ser
// sugerencia; la terminada vuelve a los gastos fijos si tiene nombre (si no, a sugerencia).
func (service *Service) RestoreRecurring(ctx context.Context, caller platform.Caller, spaceID string, seriesID string) (RecurringSeries, error) {
	return service.changeRecurring(ctx, caller, spaceID, seriesID, func(tx pgx.Tx, access spaces.Access, current RecurringSeries) error {
		status := RecurringSuggested
		switch current.Status {
		case RecurringIgnored:
		case RecurringEnded:
			if current.Source == RecurringManual || current.Name != "" {
				status = RecurringConfirmed
			}
		default:
			return nil
		}
		return service.setRecurringStatus(ctx, tx, access, current, status, audit.ActionRecurringRestored)
	})
}

// setRecurringStatus cambia el estado de una serie y lo anota en la bitácora.
func (service *Service) setRecurringStatus(ctx context.Context, tx pgx.Tx, access spaces.Access, current RecurringSeries, status string, action string) error {
	const save = `
		UPDATE recurring_series
		SET
			status = $2,
			status_changed_at = $3
		WHERE id = $1`
	if _, err := tx.Exec(ctx, save, current.ID, status, service.now()); err != nil {
		return fmt.Errorf("finanzas: no se pudo cambiar el estado del gasto recurrente: %w", err)
	}
	return record(ctx, tx, access, action, audit.EntityRecurringSeries, current.ID,
		map[string]any{"status": current.Status},
		map[string]any{"status": status},
	)
}

// changeRecurring es el molde de los cambios a una serie: entra como Titular, la lee con su fila
// bloqueada, corre el cambio y la devuelve como quedó.
func (service *Service) changeRecurring(ctx context.Context, caller platform.Caller, spaceID string, seriesID string, work func(tx pgx.Tx, access spaces.Access, current RecurringSeries) error) (RecurringSeries, error) {
	var updated RecurringSeries
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		today := service.today(access)
		current, err := findRecurring(ctx, tx, access, seriesID, today, true)
		if err != nil {
			return err
		}
		if err := work(tx, access, current); err != nil {
			return err
		}
		updated, err = findRecurring(ctx, tx, access, seriesID, today, false)
		return err
	})
	if err != nil {
		return RecurringSeries{}, err
	}
	return updated, nil
}

// recurringRow son los datos de una serie ya revisados.
type recurringRow struct {
	name       string
	categoryID string
	frequency  string
	amount     int64
	next       *time.Time
	accountID  string
}

// fields devuelve los datos para la bitácora; los de una manual incluyen frecuencia, importe,
// siguiente cargo y cuenta.
func (row recurringRow) fields(manual bool) map[string]any {
	fields := map[string]any{
		"name":        row.name,
		"category_id": nullable(row.categoryID),
	}
	if manual {
		fields["frequency"] = row.frequency
		fields["typical_amount_cents"] = row.amount
		fields["account_id"] = nullable(row.accountID)
		if row.next != nil {
			fields["next_expected_date"] = row.next.Format(time.DateOnly)
		}
	}
	return fields
}

// recurringFieldsOf devuelve los datos de una serie guardada con la forma de recurringRow.fields.
func recurringFieldsOf(series RecurringSeries, manual bool) map[string]any {
	fields := map[string]any{
		"name":        series.Name,
		"category_id": nullable(textOf(series.CategoryID)),
	}
	if manual {
		fields["frequency"] = series.Frequency
		fields["typical_amount_cents"] = series.TypicalAmountCents
		fields["account_id"] = nullable(textOf(series.AccountID))
		if series.NextExpectedDate != nil {
			fields["next_expected_date"] = *series.NextExpectedDate
		}
	}
	return fields
}

// checkRecurring revisa los datos de una serie. El nombre es obligatorio; la categoría, si
// viene, es de gasto, del espacio y en uso. Con full (una manual) revisa también la frecuencia,
// el importe, la fecha del siguiente cargo y la cuenta. La fecha va de un año atrás a dos
// adelante de today: la detección adelanta una serie manual de una frecuencia en otra hasta
// hoy, y una fecha muy vieja la haría dar miles de vueltas (D-085).
func checkRecurring(ctx context.Context, tx pgx.Tx, access spaces.Access, today time.Time, input RecurringInput, full bool, problems *problems) recurringRow {
	var row recurringRow
	name, ok := cleanText(input.Name, MaxRecurringName)
	switch {
	case !ok:
		problems.add("name", fmt.Sprintf("El nombre lleva a lo más %d caracteres.", MaxRecurringName))
	case name == "":
		problems.add("name", "Escribe el nombre del gasto fijo.")
	}
	row.name = name
	if input.CategoryID != "" {
		category, err := findCategory(ctx, tx, access.Space.ID, input.CategoryID, false)
		switch {
		case errors.Is(err, platform.ErrNotFound):
			problems.add("category_id", "La categoría no existe.")
		case err != nil:
			problems.addError("category_id", err)
		case category.Kind != CategoryExpense:
			problems.add("category_id", "Elige una categoría de gasto.")
		case category.ArchivedAt != nil:
			problems.add("category_id", "La categoría está archivada.")
		default:
			row.categoryID = category.ID
		}
	}
	if !full {
		return row
	}
	if !insights.Frequency(input.Frequency).Valid() {
		problems.add("frequency", "Elige cada cuánto se paga.")
	}
	row.frequency = input.Frequency
	if input.AmountCents <= 0 || !validAmount(input.AmountCents, false) {
		problems.add("amount_cents", "Escribe el importe de cada pago.")
	}
	row.amount = input.AmountCents
	if input.NextExpectedDate != "" {
		next, ok := parseDate(input.NextExpectedDate)
		switch {
		case !ok:
			problems.add("next_expected_date", "La fecha no es válida.")
		case next.Before(today.AddDate(-1, 0, 0)):
			problems.add("next_expected_date", "La fecha es de hace más de un año.")
		case next.After(today.AddDate(2, 0, 0)):
			problems.add("next_expected_date", "La fecha es de dentro de más de dos años.")
		default:
			row.next = &next
		}
	} else {
		problems.add("next_expected_date", "Elige la fecha del siguiente pago.")
	}
	if input.AccountID != "" {
		account, err := findAccount(ctx, tx, access.Space.ID, input.AccountID, false)
		switch {
		case errors.Is(err, platform.ErrNotFound):
			problems.add("account_id", "La cuenta no existe.")
		case err != nil:
			problems.addError("account_id", err)
		case account.ArchivedAt != nil:
			problems.add("account_id", "La cuenta está archivada.")
		default:
			row.accountID = account.ID
		}
	}
	return row
}

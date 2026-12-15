package ledger

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Frecuencias de una fuente de ingreso (sección 7.5).
const (
	FrequencyWeekly    = "weekly"
	FrequencyBiweekly  = "biweekly"
	FrequencyMonthly   = "monthly"
	FrequencyIrregular = "irregular"
)

// IncomeSource es una fuente de ingreso del espacio (un sueldo, unos honorarios, una renta que
// se cobra), con lo que se espera de ella y lo que propone al capturar un ingreso.
type IncomeSource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ExpectedAmountCents es lo que se espera en cada pago, en la moneda base. Nulo si no se sabe.
	ExpectedAmountCents *int64 `json:"expected_amount_cents"`
	Frequency           string `json:"frequency"`
	// ExpectedDay es el día en que se espera el pago: en la semana (1 = lunes … 7 = domingo) si
	// es semanal; el del primer pago del mes (1 a 15) si es quincenal; el del mes si es mensual.
	ExpectedDay *int `json:"expected_day"`
	IsBusiness  bool `json:"is_business"`
	// CategoryID y AccountID son la categoría de ingreso y la cuenta que se proponen al capturar.
	CategoryID   *string    `json:"category_id"`
	CategoryName string     `json:"category_name"`
	AccountID    *string    `json:"account_id"`
	AccountName  string     `json:"account_name"`
	ArchivedAt   *time.Time `json:"archived_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

// IncomeSourceInput son los datos de una fuente en el alta y en la edición (que manda todos).
type IncomeSourceInput struct {
	Name                string
	ExpectedAmountCents *int64
	Frequency           string
	ExpectedDay         *int
	IsBusiness          bool
	CategoryID          string
	AccountID           string
}

// IncomeSourceMonth es una fuente con lo esperado y lo recibido en un mes.
type IncomeSourceMonth struct {
	IncomeSource
	// ExpectedCents es lo esperado en el mes según la frecuencia. Nulo si la fuente es irregular,
	// no tiene importe esperado o está archivada.
	ExpectedCents *int64 `json:"expected_cents"`
	// ReceivedCents y ReceivedCount son la suma, en la moneda base, y el número de ingresos del
	// mes capturados con esta fuente.
	ReceivedCents int64 `json:"received_cents"`
	ReceivedCount int   `json:"received_count"`
}

// IncomeMonth es la vista de ingreso esperado contra recibido de un mes (paso 13 del prompt de
// la etapa 3). Todo va en la moneda base del espacio.
type IncomeMonth struct {
	// Month es el mes, AAAA-MM.
	Month    string `json:"month"`
	Currency string `json:"currency"`
	// Sources son las fuentes en uso y las archivadas que recibieron algo en el mes, por nombre.
	Sources []IncomeSourceMonth `json:"sources"`
	// UnassignedCents y UnassignedCount son los ingresos del mes capturados sin fuente.
	UnassignedCents int64 `json:"unassigned_cents"`
	UnassignedCount int   `json:"unassigned_count"`
	// ExpectedCents es la suma de lo esperado; ReceivedCents, de todo lo recibido (con y sin fuente).
	ExpectedCents int64 `json:"expected_cents"`
	ReceivedCents int64 `json:"received_cents"`
	// Unconverted es cuántos ingresos del mes quedaron fuera por estar en otra moneda sin tipo de
	// cambio registrado.
	Unconverted int `json:"unconverted"`
}

// incomeSourceColumns es la lista de columnas con las que se lee una fuente. Va con
// incomeSourceFrom.
const incomeSourceColumns = `
			s.id,
			s.name,
			s.expected_amount_cents,
			s.frequency,
			s.expected_day,
			s.is_business,
			coalesce(s.category_id::text, ''),
			coalesce(c.name, ''),
			coalesce(s.account_id::text, ''),
			coalesce(a.name, ''),
			s.archived_at,
			s.created_at`

// incomeSourceFrom es el origen de las consultas de fuentes: la fuente con su categoría y cuenta.
const incomeSourceFrom = `
		FROM income_sources s
		LEFT JOIN categories c
			ON c.id = s.category_id
		LEFT JOIN accounts a
			ON a.id = s.account_id`

// scanIncomeSource lee una fila con las columnas de incomeSourceColumns.
func scanIncomeSource(row pgx.Row) (IncomeSource, error) {
	var (
		source            IncomeSource
		day               *int16
		category, account string
	)
	err := row.Scan(
		&source.ID,
		&source.Name,
		&source.ExpectedAmountCents,
		&source.Frequency,
		&day,
		&source.IsBusiness,
		&category,
		&source.CategoryName,
		&account,
		&source.AccountName,
		&source.ArchivedAt,
		&source.CreatedAt,
	)
	if day != nil {
		value := int(*day)
		source.ExpectedDay = &value
	}
	source.CategoryID = textOrNil(category)
	source.AccountID = textOrNil(account)
	return source, err
}

// findIncomeSource lee una fuente del espacio. lock bloquea su fila. Devuelve
// platform.ErrNotFound si no existe en ese espacio.
func findIncomeSource(ctx context.Context, tx pgx.Tx, spaceID string, id string, lock bool) (IncomeSource, error) {
	if !db.IsUUID(id) {
		return IncomeSource{}, platform.ErrNotFound
	}
	query := `
		SELECT` + incomeSourceColumns + incomeSourceFrom + `
		WHERE s.space_id = $1
		  AND s.id = $2`
	if lock {
		query += `
		FOR UPDATE OF s`
	}
	source, err := scanIncomeSource(tx.QueryRow(ctx, query, spaceID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return IncomeSource{}, platform.ErrNotFound
	}
	if err != nil {
		return IncomeSource{}, fmt.Errorf("finanzas: no se pudo leer la fuente de ingreso: %w", err)
	}
	return source, nil
}

// listIncomeSources lee las fuentes de un espacio: primero las que están en uso y, en cada
// grupo, por nombre.
func listIncomeSources(ctx context.Context, tx pgx.Tx, spaceID string) ([]IncomeSource, error) {
	query := `
		SELECT` + incomeSourceColumns + incomeSourceFrom + `
		WHERE s.space_id = $1
		ORDER BY
			s.archived_at IS NOT NULL,
			lower(s.name),
			s.id`
	rows, err := tx.Query(ctx, query, spaceID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron listar las fuentes de ingreso: %w", err)
	}
	sources, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (IncomeSource, error) {
		return scanIncomeSource(row)
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer una fuente de ingreso: %w", err)
	}
	return sources, nil
}

// IncomeSources devuelve las fuentes de ingreso del espacio, también las archivadas. Las ve
// cualquier miembro; las administra el Titular.
func (service *Service) IncomeSources(ctx context.Context, caller platform.Caller, spaceID string) ([]IncomeSource, error) {
	var sources []IncomeSource
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		var err error
		sources, err = listIncomeSources(ctx, tx, access.Space.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return sources, nil
}

// CreateIncomeSource da de alta una fuente de ingreso. Es configuración del espacio: la hace
// su Titular.
func (service *Service) CreateIncomeSource(ctx context.Context, caller platform.Caller, spaceID string, input IncomeSourceInput) (IncomeSource, error) {
	var created IncomeSource
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		row := checkIncomeSource(ctx, tx, access.Space.ID, input, nil, problems)
		if err := problems.err(); err != nil {
			return err
		}
		id := db.NewID()
		const insert = `
			INSERT INTO income_sources (
				id,
				client_id,
				space_id,
				name,
				expected_amount_cents,
				frequency,
				expected_day,
				is_business,
				category_id,
				account_id
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
		_, err := tx.Exec(ctx, insert,
			id,
			access.Caller.Identity.ClientID,
			access.Space.ID,
			row.name,
			int64OrNil(row.expected),
			row.frequency,
			intOrNil(row.day),
			row.isBusiness,
			nullable(row.categoryID),
			nullable(row.accountID),
		)
		if err != nil {
			return err
		}
		if err := record(ctx, tx, access, audit.ActionIncomeSourceCreated, audit.EntityIncomeSource, id, nil, row.fields()); err != nil {
			return err
		}
		created, err = findIncomeSource(ctx, tx, access.Space.ID, id, false)
		return err
	})
	if err != nil {
		return IncomeSource{}, incomeSourceConflict(err)
	}
	return created, nil
}

// UpdateIncomeSource cambia una fuente en uso. Llegan todos sus datos, como en el formulario.
func (service *Service) UpdateIncomeSource(ctx context.Context, caller platform.Caller, spaceID string, sourceID string, input IncomeSourceInput) (IncomeSource, error) {
	return service.changeIncomeSource(ctx, caller, spaceID, sourceID, func(tx pgx.Tx, access spaces.Access, current IncomeSource) error {
		if current.ArchivedAt != nil {
			return &platform.ConflictError{Message: "La fuente está archivada: restáurala para cambiarla."}
		}
		problems := newProblems()
		row := checkIncomeSource(ctx, tx, access.Space.ID, input, &current, problems)
		if err := problems.err(); err != nil {
			return err
		}
		before := incomeSourceFieldsOf(current)
		after := row.fields()
		if _, changed := audit.Changes(before, after); changed == nil {
			return nil
		}
		const save = `
			UPDATE income_sources
			SET
				name = $2,
				expected_amount_cents = $3,
				frequency = $4,
				expected_day = $5,
				is_business = $6,
				category_id = $7,
				account_id = $8
			WHERE id = $1`
		_, err := tx.Exec(ctx, save,
			current.ID,
			row.name,
			int64OrNil(row.expected),
			row.frequency,
			intOrNil(row.day),
			row.isBusiness,
			nullable(row.categoryID),
			nullable(row.accountID),
		)
		if err != nil {
			return err
		}
		_, err = recordChanges(ctx, tx, access, audit.ActionIncomeSourceUpdated, audit.EntityIncomeSource, current.ID, before, after)
		return err
	})
}

// ArchiveIncomeSource archiva una fuente: deja de ofrecerse al capturar y de contar en lo
// esperado, pero sus ingresos la conservan. Archivar una ya archivada no hace nada.
func (service *Service) ArchiveIncomeSource(ctx context.Context, caller platform.Caller, spaceID string, sourceID string) (IncomeSource, error) {
	return service.changeIncomeSource(ctx, caller, spaceID, sourceID, func(tx pgx.Tx, access spaces.Access, current IncomeSource) error {
		if current.ArchivedAt != nil {
			return nil
		}
		const archive = `
			UPDATE income_sources
			SET archived_at = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, archive, current.ID, service.now()); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionIncomeSourceArchived, audit.EntityIncomeSource, current.ID, nil, nil)
	})
}

// RestoreIncomeSource vuelve a poner en uso una fuente archivada. Choca si otra fuente en uso
// ya tiene su nombre.
func (service *Service) RestoreIncomeSource(ctx context.Context, caller platform.Caller, spaceID string, sourceID string) (IncomeSource, error) {
	return service.changeIncomeSource(ctx, caller, spaceID, sourceID, func(tx pgx.Tx, access spaces.Access, current IncomeSource) error {
		if current.ArchivedAt == nil {
			return nil
		}
		const restore = `
			UPDATE income_sources
			SET archived_at = NULL
			WHERE id = $1`
		if _, err := tx.Exec(ctx, restore, current.ID); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionIncomeSourceRestored, audit.EntityIncomeSource, current.ID, nil, nil)
	})
}

// changeIncomeSource es el molde de los cambios a una fuente: entra al espacio como Titular,
// lee la fuente con su fila bloqueada, corre el cambio y la devuelve como quedó.
func (service *Service) changeIncomeSource(ctx context.Context, caller platform.Caller, spaceID string, sourceID string, work func(tx pgx.Tx, access spaces.Access, current IncomeSource) error) (IncomeSource, error) {
	var updated IncomeSource
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		current, err := findIncomeSource(ctx, tx, access.Space.ID, sourceID, true)
		if err != nil {
			return err
		}
		if err := work(tx, access, current); err != nil {
			return err
		}
		updated, err = findIncomeSource(ctx, tx, access.Space.ID, sourceID, false)
		return err
	})
	if err != nil {
		return IncomeSource{}, incomeSourceConflict(err)
	}
	return updated, nil
}

// incomeSourceConflict traduce el choque con el índice de nombres de fuentes a un error de
// validación. Devuelve el mismo error si no es ese.
func incomeSourceConflict(err error) error {
	if db.IsUniqueViolation(err, "income_sources_name_unique") {
		return &platform.ValidationError{Fields: map[string]string{"name": "Ya hay una fuente de ingreso en uso con ese nombre."}}
	}
	return err
}

// incomeSourceRow son los valores ya validados de una fuente.
type incomeSourceRow struct {
	name       string
	expected   *int64
	frequency  string
	day        *int
	isBusiness bool
	categoryID string
	accountID  string
}

// checkIncomeSource valida los datos de una fuente y los deja listos para guardarse. current
// es la fuente como está (nil en el alta): su categoría y su cuenta se aceptan aunque se hayan
// archivado. Los problemas (y una falla de la base, si la hay) se anotan en problems.
func checkIncomeSource(ctx context.Context, tx pgx.Tx, spaceID string, input IncomeSourceInput, current *IncomeSource, problems *problems) incomeSourceRow {
	row := incomeSourceRow{frequency: input.Frequency, isBusiness: input.IsBusiness}

	if name, ok := cleanText(input.Name, platform.MaxNameLength); ok {
		row.name = name
	} else {
		problems.add("name", fmt.Sprintf("Escribe el nombre de la fuente (máximo %d caracteres).", platform.MaxNameLength))
	}

	if input.ExpectedAmountCents != nil {
		if *input.ExpectedAmountCents < 0 || !validAmount(*input.ExpectedAmountCents, false) {
			problems.add("expected_amount_cents", "El importe esperado no es válido.")
		} else if *input.ExpectedAmountCents > 0 {
			row.expected = input.ExpectedAmountCents
		}
	}

	// El día esperado depende de la frecuencia.
	limit := 0
	switch input.Frequency {
	case FrequencyWeekly:
		limit = 7
	case FrequencyBiweekly:
		limit = 15
	case FrequencyMonthly:
		limit = 31
	case FrequencyIrregular:
	default:
		problems.add("frequency", "Elige la frecuencia: semanal, quincenal, mensual o irregular.")
	}
	if input.ExpectedDay != nil {
		day := *input.ExpectedDay
		switch {
		case input.Frequency == FrequencyIrregular:
			problems.add("expected_day", "Una fuente irregular no tiene día esperado.")
		case limit > 0 && (day < 1 || day > limit):
			messages := map[string]string{
				FrequencyWeekly:   "Elige el día de la semana (1 = lunes … 7 = domingo).",
				FrequencyBiweekly: "Elige el día del primer pago del mes (1 a 15).",
				FrequencyMonthly:  "Elige el día del mes (1 a 31).",
			}
			problems.add("expected_day", messages[input.Frequency])
		case limit > 0:
			row.day = &day
		}
	}

	if input.CategoryID != "" {
		category, err := findCategory(ctx, tx, spaceID, input.CategoryID, false)
		kept := current != nil && textOf(current.CategoryID) == input.CategoryID
		switch {
		case errors.Is(err, platform.ErrNotFound):
			problems.add("category_id", "Elige una categoría del espacio.")
		case err != nil:
			problems.addError("category_id", err)
		case category.Kind != CategoryIncome:
			problems.add("category_id", "Elige una categoría de ingreso.")
		case category.ArchivedAt != nil && !kept:
			problems.add("category_id", "Esa categoría está archivada.")
		default:
			row.categoryID = category.ID
		}
	}

	if input.AccountID != "" {
		account, err := findAccount(ctx, tx, spaceID, input.AccountID, false)
		kept := current != nil && textOf(current.AccountID) == input.AccountID
		switch {
		case errors.Is(err, platform.ErrNotFound):
			problems.add("account_id", "Elige una cuenta del espacio.")
		case err != nil:
			problems.addError("account_id", err)
		case account.Kind == KindCreditCard:
			problems.add("account_id", "Un ingreso no se deposita en una tarjeta de crédito.")
		case account.ArchivedAt != nil && !kept:
			problems.add("account_id", "Esa cuenta está archivada.")
		default:
			row.accountID = account.ID
		}
	}
	return row
}

// fields son los campos de la fuente que guarda la bitácora.
func (row incomeSourceRow) fields() map[string]any {
	return map[string]any{
		"name":                  row.name,
		"expected_amount_cents": int64OrNil(row.expected),
		"frequency":             row.frequency,
		"expected_day":          intOrNil(row.day),
		"is_business":           row.isBusiness,
		"category_id":           nullable(row.categoryID),
		"account_id":            nullable(row.accountID),
	}
}

// incomeSourceFieldsOf son los campos de una fuente guardada, con las mismas claves y tipos
// que incomeSourceRow.fields, para compararlos.
func incomeSourceFieldsOf(source IncomeSource) map[string]any {
	return incomeSourceRow{
		name:       source.Name,
		expected:   source.ExpectedAmountCents,
		frequency:  source.Frequency,
		day:        source.ExpectedDay,
		isBusiness: source.IsBusiness,
		categoryID: textOf(source.CategoryID),
		accountID:  textOf(source.AccountID),
	}.fields()
}

// IncomeMonth arma la vista de ingreso esperado contra recibido de un mes (AAAA-MM; vacío es
// el mes en curso en la zona del espacio). La ve cualquier miembro.
func (service *Service) IncomeMonth(ctx context.Context, caller platform.Caller, spaceID string, month string) (IncomeMonth, error) {
	var summary IncomeMonth
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		start, err := service.monthStart(access, month)
		if err != nil {
			return err
		}
		summary = IncomeMonth{
			Month:    start.Format("2006-01"),
			Currency: access.Space.BaseCurrency,
			Sources:  []IncomeSourceMonth{},
		}
		sources, err := listIncomeSources(ctx, tx, access.Space.ID)
		if err != nil {
			return err
		}

		// Lo recibido en el mes, por fuente (vacía = sin fuente), en la moneda base.
		query := `
			SELECT
				coalesce(t.income_source_id::text, ''),
				count(*),
				coalesce(sum(` + baseAmount("$4") + `), 0),
				count(*) FILTER (WHERE ` + baseAmount("$4") + ` IS NULL)
			FROM transactions t
			JOIN accounts a
				ON a.id = t.account_id` + baseAmountJoin("$4") + `
			WHERE t.space_id = $1
			  AND t.type = 'income'
			  AND t.deleted_at IS NULL
			  AND t.date >= $2
			  AND t.date < $3
			GROUP BY 1`
		end := start.AddDate(0, 1, 0)
		rows, err := tx.Query(ctx, query,
			access.Space.ID,
			start.Format(time.DateOnly),
			end.Format(time.DateOnly),
			access.Space.BaseCurrency,
		)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo sumar el ingreso del mes: %w", err)
		}
		type received struct {
			count, unconverted int
			cents              int64
		}
		bySource := map[string]received{}
		for rows.Next() {
			var (
				sourceID string
				item     received
			)
			if err := rows.Scan(&sourceID, &item.count, &item.cents, &item.unconverted); err != nil {
				rows.Close()
				return fmt.Errorf("finanzas: no se pudo leer el ingreso del mes: %w", err)
			}
			bySource[sourceID] = item
			summary.ReceivedCents += item.cents
			summary.Unconverted += item.unconverted
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("finanzas: no se pudo sumar el ingreso del mes: %w", err)
		}
		summary.UnassignedCents = bySource[""].cents
		summary.UnassignedCount = bySource[""].count

		for _, source := range sources {
			item := bySource[source.ID]
			if source.ArchivedAt != nil && item.count == 0 {
				continue
			}
			line := IncomeSourceMonth{
				IncomeSource:  source,
				ReceivedCents: item.cents,
				ReceivedCount: item.count,
			}
			if source.ArchivedAt == nil {
				line.ExpectedCents = expectedInMonth(source, start)
				if line.ExpectedCents != nil {
					summary.ExpectedCents += *line.ExpectedCents
				}
			}
			summary.Sources = append(summary.Sources, line)
		}
		return nil
	})
	if err != nil {
		return IncomeMonth{}, err
	}
	return summary, nil
}

// monthStart interpreta un mes AAAA-MM y devuelve su primer día. Vacío es el mes en curso en la
// zona del espacio. Acepta de 1990 a un año adelante.
func (service *Service) monthStart(access spaces.Access, month string) (time.Time, error) {
	today := service.today(access)
	if month == "" {
		return time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC), nil
	}
	start, err := time.Parse("2006-01", month)
	if err != nil || start.Before(earliestOpeningDate) || start.After(today.AddDate(1, 0, 0)) {
		return time.Time{}, &platform.ValidationError{Fields: map[string]string{"month": "El mes no es válido (AAAA-MM)."}}
	}
	return start, nil
}

// expectedInMonth calcula lo que se espera de una fuente en el mes que empieza en start: un
// pago si es mensual; dos si es quincenal; si es semanal, uno por cada vez que su día de la
// semana cae en el mes (o, sin día, la parte proporcional de los días del mes). Una fuente
// irregular o sin importe esperado no tiene esperado.
func expectedInMonth(source IncomeSource, start time.Time) *int64 {
	if source.ExpectedAmountCents == nil {
		return nil
	}
	amount := *source.ExpectedAmountCents
	days := start.AddDate(0, 1, -1).Day()
	var expected int64
	switch source.Frequency {
	case FrequencyMonthly:
		expected = amount
	case FrequencyBiweekly:
		expected = amount * 2
	case FrequencyWeekly:
		if source.ExpectedDay == nil {
			expected = int64(math.Round(float64(amount) * float64(days) / 7))
			break
		}
		weekday := time.Weekday(*source.ExpectedDay % 7)
		for day := 1; day <= days; day++ {
			if start.AddDate(0, 0, day-1).Weekday() == weekday {
				expected += amount
			}
		}
	default:
		return nil
	}
	return &expected
}

// incomeSourceAccount devuelve la cuenta que propone una fuente de ingreso en uso, si la cuenta
// también está en uso; vacío si no hay o si la fuente no existe (eso lo reporta la validación
// de la fuente).
func incomeSourceAccount(ctx context.Context, tx pgx.Tx, spaceID string, sourceID string) (string, error) {
	if !db.IsUUID(sourceID) {
		return "", nil
	}
	const query = `
		SELECT coalesce(a.id::text, '')
		FROM income_sources s
		LEFT JOIN accounts a
			ON a.id = s.account_id
			AND a.archived_at IS NULL
		WHERE s.space_id = $1
		  AND s.id = $2
		  AND s.archived_at IS NULL`
	var accountID string
	err := tx.QueryRow(ctx, query, spaceID, sourceID).Scan(&accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("finanzas: no se pudo leer la cuenta de la fuente de ingreso: %w", err)
	}
	return accountID, nil
}

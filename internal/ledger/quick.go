package ledger

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Captura rápida (sección 8.2).
const (
	// QuickCategoryCount es cuántas categorías ofrece la captura rápida como botones.
	QuickCategoryCount = 8
	// quickWindowDays es cuántos días hacia atrás se cuentan los usos de cada categoría.
	quickWindowDays = 180
)

// QuickCategories devuelve las categorías de gasto que la captura rápida ofrece a quien llama:
// primero las que más ha usado en los últimos 180 días (en empate, la de uso más reciente);
// luego las que más usa el espacio; al final, las del orden de la configuración. Solo categorías
// en uso y que no son de sistema; una categoría con subcategorías en uso entra solo si ya se ha
// usado directamente. La piden quienes capturan.
func (service *Service) QuickCategories(ctx context.Context, caller platform.Caller, spaceID string) ([]Category, error) {
	var categories []Category
	need := spaces.Need{Action: spaces.ActionCapture}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		since := service.today(access).AddDate(0, 0, -quickWindowDays).Format(time.DateOnly)
		const query = `
			WITH usage AS (
				SELECT
					t.category_id,
					count(*) FILTER (WHERE t.created_by = $2) AS mine,
					max(t.created_at) FILTER (WHERE t.created_by = $2) AS last_mine,
					count(*) AS everyone
				FROM transactions t
				WHERE t.space_id = $1
				  AND t.type = 'expense'
				  AND t.deleted_at IS NULL
				  AND t.date >= $3
				  AND t.category_id IS NOT NULL
				GROUP BY t.category_id
			)
			SELECT
				c.id,
				coalesce(c.parent_id::text, ''),
				c.name,
				c.kind,
				c.color,
				coalesce(c.icon, ''),
				c.is_system,
				coalesce(c.system_key, ''),
				c.sort_order,
				c.archived_at
			FROM categories c
			LEFT JOIN usage u
				ON u.category_id = c.id
			LEFT JOIN categories parent
				ON parent.id = c.parent_id
			WHERE c.space_id = $1
			  AND c.kind = 'expense'
			  AND c.archived_at IS NULL
			  AND NOT c.is_system
			  AND (
				u.category_id IS NOT NULL
				OR NOT EXISTS (
					SELECT 1
					FROM categories child
					WHERE child.parent_id = c.id
					  AND child.archived_at IS NULL
				)
			  )
			ORDER BY
				coalesce(u.mine, 0) DESC,
				u.last_mine DESC NULLS LAST,
				coalesce(u.everyone, 0) DESC,
				coalesce(parent.sort_order, c.sort_order),
				c.parent_id IS NOT NULL,
				c.sort_order,
				c.id
			LIMIT $4`
		rows, err := tx.Query(ctx, query, access.Space.ID, access.Caller.Identity.UserID, since, QuickCategoryCount)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudieron leer las categorías de la captura rápida: %w", err)
		}
		categories, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Category, error) {
			return scanCategory(row)
		})
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo leer una categoría de la captura rápida: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return categories, nil
}

// Motivos por los que se propone una fuente en la captura rápida de ingreso.
const (
	// SuggestionExpected: la fuente cuyo día esperado está más cerca de hoy y aún no recibe
	// ingreso en el mes.
	SuggestionExpected = "expected"
	// SuggestionLastUsed: la última fuente con la que quien llama capturó un ingreso.
	SuggestionLastUsed = "last_used"
	// SuggestionNone: no hay qué proponer.
	SuggestionNone = "none"
)

// IncomeSuggestion es la fuente que la captura rápida de ingreso propone a quien llama.
type IncomeSuggestion struct {
	// SourceID es la fuente propuesta; nulo si no hay.
	SourceID *string `json:"source_id"`
	// Reason dice por qué se propone: expected, last_used o none.
	Reason string `json:"reason"`
}

// SuggestedIncomeSource elige la fuente que la captura rápida de ingreso propone (paso 1 del
// prompt de la etapa 4): la fuente en uso cuyo día esperado esté más cerca de hoy y que todavía
// no tenga ingreso registrado en el mes, en la zona del espacio; si no hay ninguna, la última
// fuente en uso con la que quien llama capturó un ingreso; si nunca ha usado una, ninguna. La
// piden quienes capturan.
func (service *Service) SuggestedIncomeSource(ctx context.Context, caller platform.Caller, spaceID string) (IncomeSuggestion, error) {
	suggestion := IncomeSuggestion{Reason: SuggestionNone}
	need := spaces.Need{Action: spaces.ActionCapture}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		today := service.today(access)
		start := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		sources, err := listIncomeSources(ctx, tx, access.Space.ID)
		if err != nil {
			return err
		}

		// Las fuentes que ya recibieron algo este mes, con cualquier moneda.
		const receivedQuery = `
			SELECT DISTINCT
				t.income_source_id::text
			FROM transactions t
			WHERE t.space_id = $1
			  AND t.type = 'income'
			  AND t.deleted_at IS NULL
			  AND t.income_source_id IS NOT NULL
			  AND t.date >= $2
			  AND t.date < $3`
		rows, err := tx.Query(ctx, receivedQuery,
			access.Space.ID,
			start.Format(time.DateOnly),
			start.AddDate(0, 1, 0).Format(time.DateOnly),
		)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo revisar el ingreso del mes: %w", err)
		}
		received, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo leer el ingreso del mes: %w", err)
		}
		receivedSet := make(map[string]bool, len(received))
		for _, id := range received {
			receivedSet[id] = true
		}
		if id := closestExpectedSource(sources, receivedSet, today); id != "" {
			suggestion = IncomeSuggestion{SourceID: &id, Reason: SuggestionExpected}
			return nil
		}

		// La última fuente en uso con la que quien llama capturó un ingreso que sigue vivo.
		const lastUsedQuery = `
			SELECT
				t.income_source_id::text
			FROM transactions t
			JOIN income_sources s
				ON s.id = t.income_source_id
			WHERE t.space_id = $1
			  AND t.type = 'income'
			  AND t.created_by = $2
			  AND t.deleted_at IS NULL
			  AND s.archived_at IS NULL
			ORDER BY
				t.created_at DESC,
				t.id DESC
			LIMIT 1`
		var lastUsed string
		err = tx.QueryRow(ctx, lastUsedQuery, access.Space.ID, access.Caller.Identity.UserID).Scan(&lastUsed)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return nil
		case err != nil:
			return fmt.Errorf("finanzas: no se pudo leer la última fuente usada: %w", err)
		}
		suggestion = IncomeSuggestion{SourceID: &lastUsed, Reason: SuggestionLastUsed}
		return nil
	})
	if err != nil {
		return IncomeSuggestion{}, err
	}
	return suggestion, nil
}

// closestExpectedSource devuelve la fuente en uso, con frecuencia y día esperado, que no está
// en received y cuya fecha esperada en el mes de today queda más cerca de hoy (antes o
// después). En empate gana la que ya debió llegar, luego la de nombre menor. Vacío si ninguna
// cumple. Las irregulares y las que no tienen día no compiten: no hay fecha con qué comparar.
func closestExpectedSource(sources []IncomeSource, received map[string]bool, today time.Time) string {
	type candidate struct {
		id, name string
		distance int
		upcoming bool
	}
	var best *candidate
	for _, source := range sources {
		if source.ArchivedAt != nil || source.ExpectedDay == nil || received[source.ID] {
			continue
		}
		dates := expectedDatesInMonth(source, today)
		if len(dates) == 0 {
			continue
		}
		current := candidate{id: source.ID, name: source.Name, distance: -1}
		for _, date := range dates {
			days := int(date.Sub(today).Hours() / 24)
			distance, upcoming := days, days > 0
			if days < 0 {
				distance = -days
			}
			// Con la misma distancia, la fecha que ya pasó cuenta antes que la que viene.
			if current.distance < 0 || distance < current.distance || (distance == current.distance && !upcoming) {
				current.distance, current.upcoming = distance, upcoming
			}
		}
		if best == nil ||
			current.distance < best.distance ||
			(current.distance == best.distance && !current.upcoming && best.upcoming) ||
			(current.distance == best.distance && current.upcoming == best.upcoming && current.name < best.name) {
			chosen := current
			best = &chosen
		}
	}
	if best == nil {
		return ""
	}
	return best.id
}

// expectedDatesInMonth devuelve las fechas en que se espera un pago de la fuente en el mes de
// day: el día del mes si es mensual (el último, si el mes es más corto); ese día y quince días
// después si es quincenal; cada vez que cae su día de la semana si es semanal. Nada si es
// irregular o no tiene día.
func expectedDatesInMonth(source IncomeSource, day time.Time) []time.Time {
	if source.ExpectedDay == nil {
		return nil
	}
	start := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
	last := start.AddDate(0, 1, -1).Day()
	onDay := func(value int) time.Time {
		return start.AddDate(0, 0, min(value, last)-1)
	}
	expected := *source.ExpectedDay
	switch source.Frequency {
	case FrequencyMonthly:
		return []time.Time{onDay(expected)}
	case FrequencyBiweekly:
		return []time.Time{onDay(expected), onDay(expected + 15)}
	case FrequencyWeekly:
		weekday := time.Weekday(expected % 7)
		var dates []time.Time
		for value := 1; value <= last; value++ {
			if date := start.AddDate(0, 0, value-1); date.Weekday() == weekday {
				dates = append(dates, date)
			}
		}
		return dates
	}
	return nil
}

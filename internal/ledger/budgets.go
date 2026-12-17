package ledger

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// DefaultBudgetAlertPercent es el porcentaje del primer aviso de un tope si no se elige otro
// (sección 13.1); el segundo es siempre al 100 %.
const DefaultBudgetAlertPercent = 80

// Budget es un tope mensual de una categoría de gasto (sección 13.1), con lo gastado en el mes
// en la moneda base: la categoría y sus subcategorías, gastos menos devoluciones.
type Budget struct {
	ID            string `json:"id"`
	CategoryID    string `json:"category_id"`
	CategoryName  string `json:"category_name"`
	CategoryColor string `json:"category_color"`
	CategoryIcon  string `json:"category_icon"`
	// ParentName es el nombre de la categoría madre si el tope es de una subcategoría.
	ParentName        string `json:"parent_name"`
	MonthlyLimitCents int64  `json:"monthly_limit_cents"`
	AlertAtPercent    int    `json:"alert_at_percent"`
	Active            bool   `json:"active"`
	SpentCents        int64  `json:"spent_cents"`
	// RemainingCents es lo que queda del tope; negativo si ya se pasó.
	RemainingCents int64 `json:"remaining_cents"`
	// Percent es lo gastado como porcentaje del tope, redondeado hacia abajo (79.9 % es 79).
	Percent   int       `json:"percent"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// BudgetList es la vista de topes de un mes: cada tope con su avance y los totales de los que
// están prendidos.
type BudgetList struct {
	Month      string   `json:"month"`
	Currency   string   `json:"currency"`
	Items      []Budget `json:"items"`
	LimitCents int64    `json:"limit_cents"`
	SpentCents int64    `json:"spent_cents"`
	// Unconverted es cuántos gastos en otra moneda quedaron fuera por no tener tipo de cambio.
	Unconverted int `json:"unconverted"`
}

// BudgetInput son los datos de un tope. La categoría solo cuenta en el alta.
type BudgetInput struct {
	CategoryID        string
	MonthlyLimitCents int64
	// AlertAtPercent es el porcentaje del primer aviso; cero toma el de omisión.
	AlertAtPercent int
}

// categorySpend es el gasto neto (gastos menos devoluciones) de un mes en una categoría, con
// su categoría madre para sumar las subcategorías.
type categorySpend struct {
	month      time.Time
	categoryID string
	parentID   string
	cents      int64
	count      int
}

// spendingByCategory lee el gasto neto por mes y categoría entre from y until, en la moneda
// base. Devuelve también cuántos movimientos quedaron fuera por no tener tipo de cambio.
func spendingByCategory(ctx context.Context, tx pgx.Tx, access spaces.Access, from time.Time, until time.Time) ([]categorySpend, int, error) {
	query := `
		SELECT
			date_trunc('month', t.date)::date,
			coalesce(t.category_id::text, ''),
			coalesce(c.parent_id::text, ''),
			coalesce(sum(
				CASE
					WHEN t.direction = 'out' THEN ` + baseAmount("$4") + `
					ELSE -` + baseAmount("$4") + `
				END
			), 0),
			count(*),
			count(*) FILTER (WHERE ` + baseAmount("$4") + ` IS NULL)
		FROM transactions t
		JOIN accounts a
			ON a.id = t.account_id
		LEFT JOIN categories c
			ON c.id = t.category_id` + baseAmountJoin("$4") + `
		WHERE t.space_id = $1
		  AND t.deleted_at IS NULL
		  AND t.type IN ('expense', 'refund')
		  AND t.date >= $2
		  AND t.date < $3
		GROUP BY 1, 2, 3`
	rows, err := tx.Query(ctx, query,
		access.Space.ID,
		from.Format(time.DateOnly),
		until.Format(time.DateOnly),
		access.Space.BaseCurrency,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("finanzas: no se pudo leer el gasto por categoría: %w", err)
	}
	defer rows.Close()
	var (
		list        []categorySpend
		unconverted int
	)
	for rows.Next() {
		var (
			line    categorySpend
			skipped int
		)
		if err := rows.Scan(&line.month, &line.categoryID, &line.parentID, &line.cents, &line.count, &skipped); err != nil {
			return nil, 0, fmt.Errorf("finanzas: no se pudo leer el gasto por categoría: %w", err)
		}
		line.month = time.Date(line.month.Year(), line.month.Month(), 1, 0, 0, 0, 0, time.UTC)
		unconverted += skipped
		list = append(list, line)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("finanzas: no se pudo leer el gasto por categoría: %w", err)
	}
	return list, unconverted, nil
}

// spentIn suma el gasto de un mes en una categoría y sus subcategorías.
func spentIn(spending []categorySpend, month time.Time, categoryID string) int64 {
	var total int64
	for _, line := range spending {
		if line.month.Equal(month) && (line.categoryID == categoryID || line.parentID == categoryID) {
			total += line.cents
		}
	}
	return total
}

// listBudgets lee los topes del espacio con su avance en el mes que empieza en start: primero
// los prendidos, por categoría.
func listBudgets(ctx context.Context, tx pgx.Tx, access spaces.Access, start time.Time) ([]Budget, int, error) {
	const query = `
		SELECT
			b.id,
			b.category_id,
			c.name,
			c.color,
			coalesce(c.icon, ''),
			coalesce(parent.name, ''),
			b.monthly_limit_cents,
			b.alert_at_percent,
			b.active,
			b.created_at,
			b.updated_at
		FROM budgets b
		JOIN categories c
			ON c.id = b.category_id
		LEFT JOIN categories parent
			ON parent.id = c.parent_id
		WHERE b.space_id = $1
		ORDER BY
			b.active DESC,
			coalesce(parent.sort_order, c.sort_order),
			coalesce(parent.name, c.name),
			parent.id IS NOT NULL,
			c.sort_order,
			c.name`
	rows, err := tx.Query(ctx, query, access.Space.ID)
	if err != nil {
		return nil, 0, fmt.Errorf("finanzas: no se pudieron leer los topes: %w", err)
	}
	budgets := []Budget{}
	for rows.Next() {
		var item Budget
		err := rows.Scan(
			&item.ID,
			&item.CategoryID,
			&item.CategoryName,
			&item.CategoryColor,
			&item.CategoryIcon,
			&item.ParentName,
			&item.MonthlyLimitCents,
			&item.AlertAtPercent,
			&item.Active,
			&item.CreatedAt,
			&item.UpdatedAt,
		)
		if err != nil {
			rows.Close()
			return nil, 0, fmt.Errorf("finanzas: no se pudo leer un tope: %w", err)
		}
		budgets = append(budgets, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("finanzas: no se pudieron leer los topes: %w", err)
	}
	if len(budgets) == 0 {
		return budgets, 0, nil
	}
	spending, unconverted, err := spendingByCategory(ctx, tx, access, start, start.AddDate(0, 1, 0))
	if err != nil {
		return nil, 0, err
	}
	for index := range budgets {
		item := &budgets[index]
		item.SpentCents = spentIn(spending, start, item.CategoryID)
		item.RemainingCents = item.MonthlyLimitCents - item.SpentCents
		if item.SpentCents > 0 {
			item.Percent = int(item.SpentCents * 100 / item.MonthlyLimitCents)
		}
	}
	return budgets, unconverted, nil
}

// findBudget lee un tope del espacio con su avance en el mes en curso. Devuelve
// platform.ErrNotFound si no existe ahí.
func (service *Service) findBudget(ctx context.Context, tx pgx.Tx, access spaces.Access, budgetID string) (Budget, error) {
	today := service.today(access)
	budgets, _, err := listBudgets(ctx, tx, access, time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return Budget{}, err
	}
	for _, item := range budgets {
		if item.ID == budgetID {
			return item, nil
		}
	}
	return Budget{}, platform.ErrNotFound
}

// Budgets devuelve la vista de topes de un mes (AAAA-MM; vacío es el mes en curso). La ve
// cualquier miembro.
func (service *Service) Budgets(ctx context.Context, caller platform.Caller, spaceID string, month string) (BudgetList, error) {
	var list BudgetList
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		start, err := service.monthStart(access, month)
		if err != nil {
			return err
		}
		budgets, unconverted, err := listBudgets(ctx, tx, access, start)
		if err != nil {
			return err
		}
		list = BudgetList{
			Month:       start.Format("2006-01"),
			Currency:    access.Space.BaseCurrency,
			Items:       budgets,
			Unconverted: unconverted,
		}
		for _, item := range budgets {
			if item.Active {
				list.LimitCents += item.MonthlyLimitCents
				list.SpentCents += item.SpentCents
			}
		}
		return nil
	})
	if err != nil {
		return BudgetList{}, err
	}
	return list, nil
}

// checkBudget revisa el importe y el porcentaje de aviso de un tope y devuelve el porcentaje
// que se guarda.
func checkBudget(input BudgetInput, problems *problems) int {
	if input.MonthlyLimitCents <= 0 || !validAmount(input.MonthlyLimitCents, false) {
		problems.add("monthly_limit_cents", "Escribe el tope del mes.")
	}
	percent := input.AlertAtPercent
	if percent == 0 {
		percent = DefaultBudgetAlertPercent
	}
	if percent < 1 || percent > 99 {
		problems.add("alert_at_percent", "El primer aviso va del 1 % al 99 %.")
	}
	return percent
}

// CreateBudget pone un tope a una categoría de gasto (incluye sus subcategorías). Una categoría
// tiene a lo más un tope: si ya tuvo uno apagado, se vuelve a prender. Lo hace el Titular.
func (service *Service) CreateBudget(ctx context.Context, caller platform.Caller, spaceID string, input BudgetInput) (Budget, error) {
	var created Budget
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		category, err := findCategory(ctx, tx, access.Space.ID, input.CategoryID, false)
		switch {
		case errors.Is(err, platform.ErrNotFound):
			problems.add("category_id", "Elige una categoría del espacio.")
		case err != nil:
			problems.addError("category_id", err)
		case category.Kind != CategoryExpense:
			problems.add("category_id", "Elige una categoría de gasto.")
		case category.ArchivedAt != nil:
			problems.add("category_id", "La categoría está archivada.")
		}
		percent := checkBudget(input, problems)
		if err := problems.err(); err != nil {
			return err
		}
		const taken = `
			SELECT
				id,
				active
			FROM budgets
			WHERE space_id = $1
			  AND category_id = $2`
		var (
			existing string
			active   bool
		)
		err = tx.QueryRow(ctx, taken, access.Space.ID, category.ID).Scan(&existing, &active)
		switch {
		case err == nil && active:
			return &platform.ConflictError{Message: "Esa categoría ya tiene un tope: cámbialo en la lista."}
		case err == nil:
			return &platform.ConflictError{Message: "Esa categoría ya tuvo un tope: vuelve a prenderlo en la lista."}
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("finanzas: no se pudo revisar el tope de la categoría: %w", err)
		}
		id := db.NewID()
		const insert = `
			INSERT INTO budgets (
				id,
				client_id,
				space_id,
				category_id,
				monthly_limit_cents,
				alert_at_percent
			)
			VALUES ($1, $2, $3, $4, $5, $6)`
		_, err = tx.Exec(ctx, insert,
			id,
			access.Caller.Identity.ClientID,
			access.Space.ID,
			category.ID,
			input.MonthlyLimitCents,
			percent,
		)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo poner el tope: %w", err)
		}
		if err := record(ctx, tx, access, audit.ActionBudgetCreated, audit.EntityBudget, id, nil, map[string]any{
			"category_id":         category.ID,
			"monthly_limit_cents": input.MonthlyLimitCents,
			"alert_at_percent":    percent,
		}); err != nil {
			return err
		}
		created, err = service.findBudget(ctx, tx, access, id)
		return err
	})
	if err != nil {
		return Budget{}, err
	}
	return created, nil
}

// UpdateBudget cambia el importe y el porcentaje de aviso de un tope. Lo hace el Titular.
func (service *Service) UpdateBudget(ctx context.Context, caller platform.Caller, spaceID string, budgetID string, input BudgetInput) (Budget, error) {
	return service.changeBudget(ctx, caller, spaceID, budgetID, func(tx pgx.Tx, access spaces.Access, current Budget) error {
		problems := newProblems()
		percent := checkBudget(input, problems)
		if err := problems.err(); err != nil {
			return err
		}
		const save = `
			UPDATE budgets
			SET
				monthly_limit_cents = $2,
				alert_at_percent = $3
			WHERE id = $1`
		if _, err := tx.Exec(ctx, save, current.ID, input.MonthlyLimitCents, percent); err != nil {
			return fmt.Errorf("finanzas: no se pudo cambiar el tope: %w", err)
		}
		_, err := recordChanges(ctx, tx, access, audit.ActionBudgetUpdated, audit.EntityBudget, current.ID,
			map[string]any{"monthly_limit_cents": current.MonthlyLimitCents, "alert_at_percent": current.AlertAtPercent},
			map[string]any{"monthly_limit_cents": input.MonthlyLimitCents, "alert_at_percent": percent},
		)
		return err
	})
}

// DeactivateBudget apaga un tope: deja de contar y de avisar, pero se conserva para volver a
// prenderlo. Lo hace el Titular.
func (service *Service) DeactivateBudget(ctx context.Context, caller platform.Caller, spaceID string, budgetID string) (Budget, error) {
	return service.setBudgetActive(ctx, caller, spaceID, budgetID, false)
}

// ActivateBudget vuelve a prender un tope apagado. Lo hace el Titular.
func (service *Service) ActivateBudget(ctx context.Context, caller platform.Caller, spaceID string, budgetID string) (Budget, error) {
	return service.setBudgetActive(ctx, caller, spaceID, budgetID, true)
}

// setBudgetActive prende o apaga un tope. Devuelve un conflicto si ya estaba así.
func (service *Service) setBudgetActive(ctx context.Context, caller platform.Caller, spaceID string, budgetID string, active bool) (Budget, error) {
	return service.changeBudget(ctx, caller, spaceID, budgetID, func(tx pgx.Tx, access spaces.Access, current Budget) error {
		if current.Active == active && active {
			return &platform.ConflictError{Message: "El tope ya está prendido."}
		}
		if current.Active == active {
			return &platform.ConflictError{Message: "El tope ya está apagado."}
		}
		const save = `
			UPDATE budgets
			SET active = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, save, current.ID, active); err != nil {
			return fmt.Errorf("finanzas: no se pudo cambiar el tope: %w", err)
		}
		action := audit.ActionBudgetDeactivated
		if active {
			action = audit.ActionBudgetActivated
		}
		return record(ctx, tx, access, action, audit.EntityBudget, current.ID,
			map[string]any{"active": current.Active},
			map[string]any{"active": active},
		)
	})
}

// changeBudget es el molde de los cambios a un tope: entra como Titular, bloquea su fila, corre
// el cambio y lo devuelve como quedó.
func (service *Service) changeBudget(ctx context.Context, caller platform.Caller, spaceID string, budgetID string, work func(tx pgx.Tx, access spaces.Access, current Budget) error) (Budget, error) {
	var updated Budget
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		if !db.IsUUID(budgetID) {
			return platform.ErrNotFound
		}
		const lock = `
			SELECT id
			FROM budgets
			WHERE id = $1
			  AND space_id = $2
			FOR UPDATE`
		var id string
		err := tx.QueryRow(ctx, lock, budgetID, access.Space.ID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo leer el tope: %w", err)
		}
		current, err := service.findBudget(ctx, tx, access, id)
		if err != nil {
			return err
		}
		if err := work(tx, access, current); err != nil {
			return err
		}
		updated, err = service.findBudget(ctx, tx, access, id)
		return err
	})
	if err != nil {
		return Budget{}, err
	}
	return updated, nil
}

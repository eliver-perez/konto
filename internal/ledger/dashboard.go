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

// Dashboard es el tablero provisional de un mes (paso 16 del prompt de la etapa 3): ingresos,
// gastos y diferencia, y el gasto por categoría. Todo va en la moneda base del espacio. El
// tablero completo es de la etapa 8.
type Dashboard struct {
	// Month es el mes, AAAA-MM.
	Month    string `json:"month"`
	Currency string `json:"currency"`
	// IncomeCents es la suma de los ingresos del mes.
	IncomeCents int64 `json:"income_cents"`
	// ExpenseCents es la suma de los gastos menos las devoluciones del mes.
	ExpenseCents int64 `json:"expense_cents"`
	// DifferenceCents es ingresos menos gastos.
	DifferenceCents int64 `json:"difference_cents"`
	// UnrecordedCents es el neto de los ajustes de saldo del mes: positivo si salió dinero sin
	// registro, negativo si entró. Va aparte: es la fuga de la sección 12.4, no un gasto.
	UnrecordedCents int64 `json:"unrecorded_cents"`
	// ByCategory es el gasto neto (gastos menos devoluciones) por categoría principal, de mayor a
	// menor. Las subcategorías se suman en su categoría.
	ByCategory []CategorySpend `json:"by_category"`
	// Unconverted es cuántos movimientos del mes quedaron fuera por estar en otra moneda sin tipo
	// de cambio registrado.
	Unconverted int `json:"unconverted"`
}

// CategorySpend es el gasto neto de un mes en una categoría principal.
type CategorySpend struct {
	CategoryID  string `json:"category_id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Icon        string `json:"icon"`
	AmountCents int64  `json:"amount_cents"`
	Count       int    `json:"count"`
}

// Dashboard arma el tablero provisional de un mes (AAAA-MM; vacío es el mes en curso en la zona
// del espacio). Las transferencias y los pagos de tarjeta no cuentan como gasto ni como ingreso
// (sección 8.1). Lo ve cualquier miembro.
func (service *Service) Dashboard(ctx context.Context, caller platform.Caller, spaceID string, month string) (Dashboard, error) {
	var board Dashboard
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		start, err := service.monthStart(access, month)
		if err != nil {
			return err
		}
		board = Dashboard{
			Month:      start.Format("2006-01"),
			Currency:   access.Space.BaseCurrency,
			ByCategory: []CategorySpend{},
		}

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
			  AND t.date < $3
			GROUP BY 1, 2`
		rows, err := tx.Query(ctx, query,
			access.Space.ID,
			start.Format(time.DateOnly),
			start.AddDate(0, 1, 0).Format(time.DateOnly),
			access.Space.BaseCurrency,
		)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo armar el tablero: %w", err)
		}
		spent := map[string]*CategorySpend{}
		for rows.Next() {
			var (
				kind, categoryID   string
				count, unconverted int
				net                int64
			)
			if err := rows.Scan(&kind, &categoryID, &count, &net, &unconverted); err != nil {
				rows.Close()
				return fmt.Errorf("finanzas: no se pudo leer el tablero: %w", err)
			}
			board.Unconverted += unconverted
			switch kind {
			case TypeIncome:
				board.IncomeCents -= net
			case TypeAdjustment:
				board.UnrecordedCents += net
			default:
				board.ExpenseCents += net
				line, ok := spent[categoryID]
				if !ok {
					line = &CategorySpend{CategoryID: categoryID}
					spent[categoryID] = line
				}
				line.AmountCents += net
				line.Count += count
			}
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("finanzas: no se pudo armar el tablero: %w", err)
		}
		board.DifferenceCents = board.IncomeCents - board.ExpenseCents

		if len(spent) > 0 {
			if err := nameCategories(ctx, tx, access.Space.ID, spent); err != nil {
				return err
			}
			for _, line := range spent {
				board.ByCategory = append(board.ByCategory, *line)
			}
			sort.Slice(board.ByCategory, func(i, j int) bool {
				left, right := board.ByCategory[i], board.ByCategory[j]
				if left.AmountCents != right.AmountCents {
					return left.AmountCents > right.AmountCents
				}
				return left.Name < right.Name
			})
		}
		return nil
	})
	if err != nil {
		return Dashboard{}, err
	}
	return board, nil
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

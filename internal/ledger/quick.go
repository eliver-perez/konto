package ledger

import (
	"context"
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

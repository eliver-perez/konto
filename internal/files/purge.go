package files

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// purgeBatch es cuántos archivos vencidos se borran como máximo en una corrida del mantenimiento.
// Lo que quede se borra en la siguiente.
const purgeBatch = 1000

// PurgeExpired borra del disco los archivos cuyo delete_after ya pasó y anota deleted_at en la
// base (sección 5.6: los PDF se borran 30 días después de confirmar su importación). Lo usa
// «konto maintenance» con la conexión del rol dueño. Si un archivo ya no estaba en el disco, se
// anota igual: el resultado es el mismo. Devuelve cuántos archivos borró.
func PurgeExpired(ctx context.Context, tx pgx.Tx, store *Store, now time.Time) (int64, error) {
	const query = `
		SELECT
			id,
			path
		FROM stored_files
		WHERE deleted_at IS NULL
		  AND delete_after <= $1
		ORDER BY delete_after
		LIMIT $2
		FOR UPDATE SKIP LOCKED`
	rows, err := tx.Query(ctx, query, now, purgeBatch)
	if err != nil {
		return 0, fmt.Errorf("archivos: no se pudieron leer los vencidos: %w", err)
	}
	type expired struct {
		id   string
		path string
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (expired, error) {
		var item expired
		err := row.Scan(&item.id, &item.path)
		return item, err
	})
	if err != nil {
		return 0, fmt.Errorf("archivos: no se pudieron leer los vencidos: %w", err)
	}
	var removed int64
	for _, item := range list {
		if err := store.Remove(item.path); err != nil {
			return removed, err
		}
		const mark = `
			UPDATE stored_files
			SET deleted_at = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, mark, item.id, now); err != nil {
			return removed, fmt.Errorf("archivos: no se pudo anotar el borrado: %w", err)
		}
		removed++
	}
	return removed, nil
}

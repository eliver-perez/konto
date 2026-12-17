package files

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Barrido de archivos huérfanos (paso 8 del prompt de la etapa 8, D-078): si el proceso se cae
// entre guardar un archivo cifrado y confirmar su registro en stored_files, o a media escritura, el
// archivo se queda en el disco sin que Konto lo vea. «konto maintenance» los borra cuando ya tienen
// más de OrphanAge, para no tocar una subida que está en curso. Los nombres que no son de Konto no
// se tocan.

// OrphanAge es la edad mínima de un archivo sin registro para borrarlo. Una subida guarda el
// archivo antes de confirmar su registro, así que uno reciente puede no estar en la base todavía.
const OrphanAge = 24 * time.Hour

// orphanBatch es cuántos archivos sin registro se borran como máximo en una corrida. Lo que quede
// se borra en la siguiente.
const orphanBatch = 1000

// orphanLookup es cuántos nombres se buscan en stored_files en cada consulta.
const orphanLookup = 500

// OrphanResult dice qué borró el barrido de huérfanos.
type OrphanResult struct {
	// Removed son los archivos cifrados sin registro vivo en stored_files.
	Removed int64
	// Temporaries son los temporales de escrituras que no terminaron.
	Temporaries int64
}

// PurgeOrphans borra de la carpeta de archivos los que tienen más de OrphanAge y no tienen un
// registro vivo en stored_files (ninguno, o uno ya marcado como borrado), y los temporales de
// escrituras que no terminaron. Lo usa «konto maintenance» con la conexión del rol dueño, que ve
// stored_files de todos los clientes. Si la carpeta no existe todavía, no hay nada que borrar.
func PurgeOrphans(ctx context.Context, tx pgx.Tx, store *Store, now time.Time) (OrphanResult, error) {
	var result OrphanResult
	candidates, temporaries, err := store.oldEntries(now.Add(-OrphanAge))
	if err != nil {
		return result, err
	}
	for _, name := range temporaries {
		err := os.Remove(filepath.Join(store.dir, name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return result, fmt.Errorf("archivos: no se pudo borrar un temporal: %w", err)
		}
		result.Temporaries++
	}
	for start := 0; start < len(candidates) && result.Removed < orphanBatch; start += orphanLookup {
		names := candidates[start:min(start+orphanLookup, len(candidates))]
		known, err := registeredNames(ctx, tx, names)
		if err != nil {
			return result, err
		}
		for _, name := range names {
			if known[name] || result.Removed >= orphanBatch {
				continue
			}
			if err := store.Remove(name); err != nil {
				return result, err
			}
			result.Removed++
		}
	}
	return result, nil
}

// registeredNames dice cuáles de unos nombres de archivo tienen un registro vivo en stored_files.
func registeredNames(ctx context.Context, tx pgx.Tx, names []string) (map[string]bool, error) {
	const query = `
		SELECT path
		FROM stored_files
		WHERE path = ANY ($1::text[])
		  AND deleted_at IS NULL`
	rows, err := tx.Query(ctx, query, names)
	if err != nil {
		return nil, fmt.Errorf("archivos: no se pudieron buscar los registros: %w", err)
	}
	paths, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("archivos: no se pudieron buscar los registros: %w", err)
	}
	known := make(map[string]bool, len(paths))
	for _, path := range paths {
		known[path] = true
	}
	return known, nil
}

// oldEntries lista los archivos de la carpeta modificados antes de cutoff: los cifrados (con la
// forma de namePattern) y los temporales de writeAtomically. Lo demás (carpetas, otros nombres) no
// se toca. Sin carpeta, no hay nada.
func (store *Store) oldEntries(cutoff time.Time) ([]string, []string, error) {
	entries, err := os.ReadDir(store.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("archivos: no se pudo leer la carpeta: %w", err)
	}
	var candidates, temporaries []string
	for _, entry := range entries {
		name := entry.Name()
		sealed := namePattern.MatchString(name)
		temporary := strings.HasPrefix(name, temporaryPrefix)
		if !entry.Type().IsRegular() || (!sealed && !temporary) {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("archivos: no se pudo revisar %s: %w", name, err)
		}
		if !info.ModTime().Before(cutoff) {
			continue
		}
		if sealed {
			candidates = append(candidates, name)
		} else {
			temporaries = append(temporaries, name)
		}
	}
	return candidates, temporaries, nil
}

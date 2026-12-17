package synth

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/merchant"
)

// SeedTarget es el espacio donde se siembra una historia sintética: su cliente, el espacio y
// las cuentas que hacen de «debit» y de «card».
type SeedTarget struct {
	ClientID string
	SpaceID  string
	// Accounts lleva el identificador de cada cuenta de HistoryEntry.Account.
	Accounts map[string]string
}

// SeedHistory guarda una historia sintética en un espacio, de un jalón (COPY). Lo usan las
// pruebas del análisis y la de rendimiento, y sirve para llenar una instalación de prueba al
// revisar el tablero; corre con una conexión del rol dueño, porque la historia no es de ningún
// usuario. Las cuentas deben
// abrir antes del primer movimiento (D-058). Devuelve cuántos movimientos guardó.
func SeedHistory(ctx context.Context, tx pgx.Tx, target SeedTarget, entries []HistoryEntry) (int, error) {
	categories, err := categoriesByName(ctx, tx, target.SpaceID)
	if err != nil {
		return 0, err
	}
	rows := make([][]any, 0, len(entries))
	for _, entry := range entries {
		account, ok := target.Accounts[entry.Account]
		if !ok {
			return 0, fmt.Errorf("synth: falta la cuenta %q", entry.Account)
		}
		kind := "expense"
		direction := "out"
		if entry.Type == "income" {
			kind, direction = "income", "in"
		}
		category, ok := categories[kind+"/"+entry.Category]
		if !ok {
			return 0, fmt.Errorf("synth: el espacio no tiene la categoría %q", entry.Category)
		}
		source := "manual"
		if entry.Type == "adjustment" {
			source = "adjustment"
		}
		rows = append(rows, []any{
			target.ClientID,
			target.SpaceID,
			account,
			entry.Date,
			entry.Description,
			merchant.Key(entry.Description),
			direction,
			entry.AmountCents,
			entry.Type,
			category,
			entry.Business,
			source,
			"confirmed",
		})
	}
	columns := []string{
		"client_id",
		"space_id",
		"account_id",
		"date",
		"description",
		"merchant_key",
		"direction",
		"amount_cents",
		"type",
		"category_id",
		"is_business",
		"source",
		"status",
	}
	copied, err := tx.CopyFrom(ctx, pgx.Identifier{"transactions"}, columns, pgx.CopyFromRows(rows))
	if err != nil {
		return 0, fmt.Errorf("synth: no se pudo guardar la historia: %w", err)
	}
	return int(copied), nil
}

// categoriesByName lee las categorías en uso del espacio, por «tipo/nombre».
func categoriesByName(ctx context.Context, tx pgx.Tx, spaceID string) (map[string]string, error) {
	const query = `
		SELECT
			id::text,
			kind,
			name
		FROM categories
		WHERE space_id = $1
		  AND archived_at IS NULL`
	rows, err := tx.Query(ctx, query, spaceID)
	if err != nil {
		return nil, fmt.Errorf("synth: no se pudieron leer las categorías: %w", err)
	}
	defer rows.Close()
	categories := map[string]string{}
	for rows.Next() {
		var id, kind, name string
		if err := rows.Scan(&id, &kind, &name); err != nil {
			return nil, fmt.Errorf("synth: no se pudo leer una categoría: %w", err)
		}
		categories[kind+"/"+name] = id
	}
	return categories, rows.Err()
}

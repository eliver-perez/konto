package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/cfdi"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// maxTaxIDNameLength es el largo máximo del nombre o razón social de un RFC del espacio.
const maxTaxIDNameLength = 300

// TaxID es un RFC del espacio (secciones 7.8 y 15.3): con ellos Konto sabe si un CFDI lo emitió el
// espacio (ingreso facturado) o lo recibió (gasto facturado).
type TaxID struct {
	ID  string `json:"id"`
	RFC string `json:"rfc"`
	// Name es la razón social o el nombre, opcional, para reconocer el RFC en la lista.
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// TaxIDInput son los datos de un RFC nuevo.
type TaxIDInput struct {
	RFC  string
	Name string
}

// AddedTaxID es el RFC recién agregado y cuántos CFDI sin sentido quedaron clasificados con él.
type AddedTaxID struct {
	TaxID
	Classified int `json:"classified"`
}

// TaxIDs devuelve los RFC del espacio, en orden alfabético. Los ve cualquier miembro.
func (service *Service) TaxIDs(ctx context.Context, caller platform.Caller, spaceID string) ([]TaxID, error) {
	var items []TaxID
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		var err error
		items, err = spaceTaxIDs(ctx, tx, access.Space.ID)
		return err
	})
	return items, err
}

// spaceTaxIDs lee los RFC de un espacio.
func spaceTaxIDs(ctx context.Context, tx pgx.Tx, spaceID string) ([]TaxID, error) {
	const query = `
		SELECT
			id,
			rfc,
			name,
			created_at
		FROM space_tax_ids
		WHERE space_id = $1
		ORDER BY rfc`
	rows, err := tx.Query(ctx, query, spaceID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los RFC del espacio: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (TaxID, error) {
		var item TaxID
		err := row.Scan(&item.ID, &item.RFC, &item.Name, &item.CreatedAt)
		return item, err
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer un RFC del espacio: %w", err)
	}
	return items, nil
}

// AddTaxID agrega un RFC al espacio. Es configuración del espacio: lo hace su Titular. Los CFDI
// que se habían quedado sin sentido (ningún RFC coincidía) y que ahora coinciden se clasifican.
func (service *Service) AddTaxID(ctx context.Context, caller platform.Caller, spaceID string, input TaxIDInput) (AddedTaxID, error) {
	var added AddedTaxID
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		rfc := cfdi.NormalizeRFC(input.RFC)
		switch {
		case rfc == "":
			problems.add("rfc", "Escribe el RFC.")
		case rfc == cfdi.GenericRFCPublic || rfc == cfdi.GenericRFCForeign:
			problems.add("rfc", "Ese es un RFC genérico del SAT: escribe el RFC del espacio.")
		case !cfdi.ValidRFC(rfc):
			problems.add("rfc", "El RFC no tiene el formato del SAT: 12 caracteres (persona moral) o 13 (persona física).")
		}
		name := strings.TrimSpace(input.Name)
		if utf8.RuneCountInString(name) > maxTaxIDNameLength {
			problems.add("name", fmt.Sprintf("El nombre puede tener hasta %d caracteres.", maxTaxIDNameLength))
		}
		if err := problems.err(); err != nil {
			return err
		}
		// Con el candado de los CFDI, una subida que corre a la vez termina antes o empieza después:
		// sus CFDI se clasifican con este RFC, aquí o al subirse.
		if err := lockSpaceCFDI(ctx, tx, access.Space.ID); err != nil {
			return err
		}
		id := db.NewID()
		const insert = `
			INSERT INTO space_tax_ids (
				id,
				client_id,
				space_id,
				rfc,
				name
			)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING created_at`
		err := tx.QueryRow(ctx, insert, id, access.Caller.Identity.ClientID, access.Space.ID, rfc, name).Scan(&added.CreatedAt)
		if db.IsUniqueViolation(err, "space_tax_ids_rfc_unique") {
			problems.add("rfc", "Este RFC ya está en el espacio.")
			return problems.err()
		}
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo agregar el RFC: %w", err)
		}
		added.ID, added.RFC, added.Name = id, rfc, name
		if err := record(ctx, tx, access, audit.ActionTaxIDAdded, audit.EntityTaxID, id, nil, map[string]any{"rfc": rfc, "name": name}); err != nil {
			return err
		}
		added.Classified, err = classifyUnknownCFDI(ctx, tx, access)
		return err
	})
	return added, err
}

// RemoveTaxID quita un RFC del espacio. Los CFDI ya clasificados conservan su sentido.
func (service *Service) RemoveTaxID(ctx context.Context, caller platform.Caller, spaceID string, taxID string) error {
	return service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		if !db.IsUUID(taxID) {
			return platform.ErrNotFound
		}
		const remove = `
			DELETE FROM space_tax_ids
			WHERE space_id = $1
			  AND id = $2
			RETURNING
				rfc,
				name`
		var rfc, name string
		err := tx.QueryRow(ctx, remove, access.Space.ID, taxID).Scan(&rfc, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo quitar el RFC: %w", err)
		}
		return record(ctx, tx, access, audit.ActionTaxIDRemoved, audit.EntityTaxID, taxID, map[string]any{"rfc": rfc, "name": name}, nil)
	})
}

// classifyUnknownCFDI da sentido a los CFDI del espacio que no lo tenían y que, con los RFC de
// ahora, coinciden con uno solo de sus lados. Devuelve cuántos clasificó.
func classifyUnknownCFDI(ctx context.Context, tx pgx.Tx, access spaces.Access) (int, error) {
	const update = `
		WITH own AS (
			SELECT array_agg(rfc) AS rfcs
			FROM space_tax_ids
			WHERE space_id = $1
		)
		UPDATE cfdi_documents d
		SET direction = CASE
			WHEN d.issuer_rfc = ANY (own.rfcs) THEN 'issued'
			ELSE 'received'
		END
		FROM own
		WHERE d.space_id = $1
		  AND d.direction IS NULL
		  AND (d.issuer_rfc = ANY (own.rfcs)) <> (d.receiver_rfc = ANY (own.rfcs))`
	tag, err := tx.Exec(ctx, update, access.Space.ID)
	if err != nil {
		return 0, fmt.Errorf("finanzas: no se pudieron clasificar los CFDI: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

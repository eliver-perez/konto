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

// Plastic es un plástico de una tarjeta de crédito: el del titular o uno adicional, de una
// persona del espacio (sección 9.1). Sirve para saber quién hizo cada cargo.
type Plastic struct {
	ID           string     `json:"id"`
	AccountID    string     `json:"account_id"`
	PersonID     string     `json:"person_id"`
	PersonName   string     `json:"person_name"`
	Last4        *string    `json:"last4"`
	IsAdditional bool       `json:"is_additional"`
	Label        *string    `json:"label"`
	ArchivedAt   *time.Time `json:"archived_at"`
}

// PlasticFields son los datos de un plástico que se pueden cambiar.
type PlasticFields struct {
	PersonID string
	Last4    string
	// Label es un nombre opcional, por ejemplo «Adicional de Luis».
	Label string
}

// PlasticInput son los datos del alta de un plástico. Si es titular o adicional no cambia
// después.
type PlasticInput struct {
	PlasticFields
	IsAdditional bool
}

// plasticColumns es la lista de columnas con las que se lee un plástico, con el nombre de su
// persona. Va con plasticFrom.
const plasticColumns = `
			c.id,
			c.account_id,
			c.person_id,
			p.name,
			coalesce(c.last4, ''),
			c.is_additional,
			coalesce(c.label, ''),
			c.archived_at`

// plasticFrom es el origen de las consultas de plásticos.
const plasticFrom = `
		FROM card_plastics c
		JOIN people p
			ON p.id = c.person_id`

// scanPlastic lee una fila con las columnas de plasticColumns.
func scanPlastic(row pgx.Row) (Plastic, error) {
	var (
		plastic      Plastic
		last4, label string
	)
	err := row.Scan(
		&plastic.ID,
		&plastic.AccountID,
		&plastic.PersonID,
		&plastic.PersonName,
		&last4,
		&plastic.IsAdditional,
		&label,
		&plastic.ArchivedAt,
	)
	plastic.Last4 = textOrNil(last4)
	plastic.Label = textOrNil(label)
	return plastic, err
}

// listPlastics devuelve los plásticos de una cuenta del espacio, o de todas si accountID va
// vacío: por cuenta, primero los que están en uso, el titular antes que los adicionales.
func listPlastics(ctx context.Context, tx pgx.Tx, spaceID string, accountID string) ([]Plastic, error) {
	query := `
		SELECT` + plasticColumns + plasticFrom + `
		WHERE c.space_id = $1
		  AND ($2::uuid IS NULL OR c.account_id = $2)
		ORDER BY
			c.account_id,
			(c.archived_at IS NOT NULL),
			c.is_additional,
			lower(p.name),
			c.id`
	rows, err := tx.Query(ctx, query, spaceID, nullable(accountID))
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron listar los plásticos: %w", err)
	}
	plastics, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Plastic, error) {
		return scanPlastic(row)
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer un plástico: %w", err)
	}
	return plastics, nil
}

// checkPlastic valida los datos de un plástico. current es el plástico como está (nil en el
// alta): su persona se acepta aunque se haya archivado. prefix antecede el nombre de cada
// campo con problema, para señalar un plástico dentro del alta de una tarjeta.
func checkPlastic(ctx context.Context, tx pgx.Tx, spaceID string, fields PlasticFields, current *Plastic, problems *problems, prefix string) {
	kept := ""
	if current != nil {
		kept = current.PersonID
	}
	problems.addError(prefix+"person_id", checkPerson(ctx, tx, spaceID, fields.PersonID, kept))
	if fields.Last4 != "" && !last4Pattern.MatchString(fields.Last4) {
		problems.add(prefix+"last4", "Escribe los últimos 4 dígitos, solo números.")
	}
	if fields.Label != "" {
		if _, ok := cleanText(fields.Label, MaxLabelLength); !ok {
			problems.add(prefix+"label", fmt.Sprintf("La etiqueta tiene máximo %d caracteres.", MaxLabelLength))
		}
	}
}

// cleanLabel devuelve la etiqueta de un plástico como se guarda (ya validada por checkPlastic).
func cleanLabel(label string) string {
	cleaned, _ := cleanText(label, MaxLabelLength)
	return cleaned
}

// plasticFields son los campos de un plástico que guarda la bitácora.
func plasticFields(personID string, last4 string, label string) map[string]any {
	return map[string]any{
		"person_id": personID,
		"last4":     nullable(last4),
		"label":     nullable(label),
	}
}

// insertPlastic guarda un plástico nuevo de una tarjeta, ya validado, y deja su alta en la
// bitácora del espacio. Devuelve su identificador.
func insertPlastic(ctx context.Context, tx pgx.Tx, access spaces.Access, accountID string, input PlasticInput) (string, error) {
	id := db.NewID()
	label := cleanLabel(input.Label)
	const insert = `
		INSERT INTO card_plastics (
			id,
			client_id,
			space_id,
			account_id,
			person_id,
			last4,
			is_additional,
			label
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
	_, err := tx.Exec(ctx, insert,
		id,
		access.Caller.Identity.ClientID,
		access.Space.ID,
		accountID,
		input.PersonID,
		nullable(input.Last4),
		input.IsAdditional,
		nullable(label),
	)
	if err != nil {
		return "", err
	}
	after := plasticFields(input.PersonID, input.Last4, label)
	after["account_id"] = accountID
	after["is_additional"] = input.IsAdditional
	return id, record(ctx, tx, access, audit.ActionPlasticCreated, audit.EntityPlastic, id, nil, after)
}

// CreatePlastic agrega un plástico a una tarjeta de crédito en uso.
func (service *Service) CreatePlastic(ctx context.Context, caller platform.Caller, spaceID string, accountID string, input PlasticInput) (Plastic, error) {
	var created Plastic
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		account, err := findAccount(ctx, tx, access.Space.ID, accountID, true)
		if err != nil {
			return err
		}
		if account.Kind != KindCreditCard {
			return &platform.ConflictError{Message: "Solo las tarjetas de crédito llevan plásticos."}
		}
		if account.ArchivedAt != nil {
			return &platform.ConflictError{Message: "La tarjeta está archivada: restáurala para cambiarla."}
		}
		problems := newProblems()
		checkPlastic(ctx, tx, access.Space.ID, input.PlasticFields, nil, problems, "")
		if err := problems.err(); err != nil {
			return err
		}
		id, err := insertPlastic(ctx, tx, access, account.ID, input)
		if err != nil {
			return err
		}
		created, err = findPlastic(ctx, tx, access.Space.ID, account.ID, id, false)
		return err
	})
	if err != nil {
		return Plastic{}, accountConflict(err)
	}
	return created, nil
}

// UpdatePlastic cambia la persona, los últimos dígitos o la etiqueta de un plástico en uso.
func (service *Service) UpdatePlastic(ctx context.Context, caller platform.Caller, spaceID string, accountID string, plasticID string, fields PlasticFields) (Plastic, error) {
	return service.changePlastic(ctx, caller, spaceID, accountID, plasticID, func(tx pgx.Tx, access spaces.Access, current Plastic) error {
		if current.ArchivedAt != nil {
			return &platform.ConflictError{Message: "El plástico está archivado: restáuralo para cambiarlo."}
		}
		problems := newProblems()
		checkPlastic(ctx, tx, access.Space.ID, fields, &current, problems, "")
		if err := problems.err(); err != nil {
			return err
		}
		label := cleanLabel(fields.Label)
		before := plasticFields(current.PersonID, textOf(current.Last4), textOf(current.Label))
		after := plasticFields(fields.PersonID, fields.Last4, label)
		if _, changed := audit.Changes(before, after); changed == nil {
			return nil
		}
		const save = `
			UPDATE card_plastics
			SET
				person_id = $2,
				last4 = $3,
				label = $4
			WHERE id = $1`
		if _, err := tx.Exec(ctx, save, current.ID, fields.PersonID, nullable(fields.Last4), nullable(label)); err != nil {
			return err
		}
		_, err := recordChanges(ctx, tx, access, audit.ActionPlasticUpdated, audit.EntityPlastic, current.ID, before, after)
		return err
	})
}

// ArchivePlastic archiva un plástico (se perdió o se canceló): sus cargos conservan a quién
// se atribuyeron. Archivar uno ya archivado no hace nada.
func (service *Service) ArchivePlastic(ctx context.Context, caller platform.Caller, spaceID string, accountID string, plasticID string) (Plastic, error) {
	return service.changePlastic(ctx, caller, spaceID, accountID, plasticID, func(tx pgx.Tx, access spaces.Access, current Plastic) error {
		if current.ArchivedAt != nil {
			return nil
		}
		const archive = `
			UPDATE card_plastics
			SET archived_at = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, archive, current.ID, service.now()); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionPlasticArchived, audit.EntityPlastic, current.ID, nil, nil)
	})
}

// RestorePlastic vuelve a poner en uso un plástico archivado. Falla si es el titular y la
// tarjeta ya tiene otro titular en uso.
func (service *Service) RestorePlastic(ctx context.Context, caller platform.Caller, spaceID string, accountID string, plasticID string) (Plastic, error) {
	return service.changePlastic(ctx, caller, spaceID, accountID, plasticID, func(tx pgx.Tx, access spaces.Access, current Plastic) error {
		if current.ArchivedAt == nil {
			return nil
		}
		const restore = `
			UPDATE card_plastics
			SET archived_at = NULL
			WHERE id = $1`
		if _, err := tx.Exec(ctx, restore, current.ID); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionPlasticRestored, audit.EntityPlastic, current.ID, nil, nil)
	})
}

// changePlastic es el molde de los cambios a un plástico: entra al espacio como Titular, lee
// la tarjeta y el plástico con sus filas bloqueadas, corre el cambio y devuelve el plástico
// como quedó. Una tarjeta archivada no se toca.
func (service *Service) changePlastic(ctx context.Context, caller platform.Caller, spaceID string, accountID string, plasticID string, work func(tx pgx.Tx, access spaces.Access, current Plastic) error) (Plastic, error) {
	var updated Plastic
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		account, err := findAccount(ctx, tx, access.Space.ID, accountID, true)
		if err != nil {
			return err
		}
		if account.ArchivedAt != nil {
			return &platform.ConflictError{Message: "La tarjeta está archivada: restáurala para cambiarla."}
		}
		current, err := findPlastic(ctx, tx, access.Space.ID, account.ID, plasticID, true)
		if err != nil {
			return err
		}
		if err := work(tx, access, current); err != nil {
			return err
		}
		updated, err = findPlastic(ctx, tx, access.Space.ID, account.ID, plasticID, false)
		return err
	})
	if err != nil {
		return Plastic{}, accountConflict(err)
	}
	return updated, nil
}

// findPlastic lee un plástico de una cuenta del espacio. lock bloquea su fila. Devuelve
// platform.ErrNotFound si no existe en esa cuenta.
func findPlastic(ctx context.Context, tx pgx.Tx, spaceID string, accountID string, id string, lock bool) (Plastic, error) {
	if !db.IsUUID(id) {
		return Plastic{}, platform.ErrNotFound
	}
	query := `
		SELECT` + plasticColumns + plasticFrom + `
		WHERE c.space_id = $1
		  AND c.account_id = $2
		  AND c.id = $3`
	if lock {
		query += `
		FOR UPDATE OF c`
	}
	plastic, err := scanPlastic(tx.QueryRow(ctx, query, spaceID, accountID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Plastic{}, platform.ErrNotFound
	}
	if err != nil {
		return Plastic{}, fmt.Errorf("finanzas: no se pudo leer el plástico: %w", err)
	}
	return plastic, nil
}

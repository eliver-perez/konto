package spaces

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
)

// Lo que el titular de un cliente hace con los espacios de su cliente (configuración del
// cliente, sección 15.3): crearlos, renombrarlos, archivarlos y restaurarlos.

// ClientSpace es un espacio como lo ve el titular del cliente en la configuración del cliente.
type ClientSpace struct {
	Space
	// Members es cuántos usuarios tienen rol en el espacio, sin contar al titular del cliente.
	Members int `json:"members"`
}

// SpaceInput son los datos para crear un espacio.
type SpaceInput struct {
	Name string
	// Timezone es la zona horaria del espacio. Vacía usa la del cliente.
	Timezone string
}

// nameTaken es el error de un nombre que ya usa otro espacio en uso del cliente.
func nameTaken() error {
	return &platform.ValidationError{Fields: map[string]string{"name": "Ya tienes un espacio con ese nombre."}}
}

// All devuelve todos los espacios del cliente, los archivados al final, con el número de
// miembros de cada uno. Solo para el titular del cliente.
func (service *Service) All(ctx context.Context, caller platform.Caller) ([]ClientSpace, error) {
	var list []ClientSpace
	err := service.asClientOwner(ctx, caller, func(tx pgx.Tx) error {
		list = []ClientSpace{}
		const query = `
			SELECT` + spaceColumns + `,
				(
					SELECT count(*)
					FROM space_members m
					WHERE m.space_id = s.id
				)
			FROM spaces s
			ORDER BY
				(s.archived_at IS NOT NULL),
				lower(s.name),
				s.id`
		rows, err := tx.Query(ctx, query)
		if err != nil {
			return fmt.Errorf("espacios: no se pudieron listar los espacios del cliente: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var item ClientSpace
			err := rows.Scan(
				&item.ID,
				&item.Name,
				&item.Timezone,
				&item.BaseCurrency,
				&item.Role,
				&item.ArchivedAt,
				&item.Members,
			)
			if err != nil {
				return fmt.Errorf("espacios: no se pudo leer un espacio: %w", err)
			}
			list = append(list, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// Create crea un espacio en el cliente de quien llama, que debe ser su titular. El espacio
// nace con la persona de su titular, para que haya a quién atribuirle los movimientos.
func (service *Service) Create(ctx context.Context, caller platform.Caller, input SpaceInput) (Space, error) {
	problems := map[string]string{}
	name, ok := platform.CleanName(input.Name)
	if !ok {
		problems["name"] = fmt.Sprintf("Escribe el nombre del espacio (máximo %d caracteres).", platform.MaxNameLength)
	}
	timezone := input.Timezone
	if timezone == "" {
		timezone = caller.Identity.ClientTimezone
	}
	if timezone == "" {
		timezone = platform.DefaultTimezone
	}
	if !platform.ValidTimezone(timezone) {
		problems["timezone"] = "La zona horaria no es válida."
	}
	if len(problems) > 0 {
		return Space{}, &platform.ValidationError{Fields: problems}
	}

	var created Space
	err := service.asClientOwner(ctx, caller, func(tx pgx.Tx) error {
		// El identificador se genera aquí y no con RETURNING: la política de lectura pregunta
		// el rol con una función que todavía no ve la fila que se está insertando (D-031).
		id := db.NewID()
		const insert = `
			INSERT INTO spaces (
				id,
				client_id,
				name,
				timezone
			)
			VALUES ($1, $2, $3, $4)`
		if _, err := tx.Exec(ctx, insert, id, caller.Identity.ClientID, name, timezone); err != nil {
			return err
		}
		space, err := findSpace(ctx, tx, id)
		if err != nil {
			return err
		}
		access := Access{Caller: caller, Space: space}
		err = record(ctx, tx, access, audit.ActionSpaceCreated, audit.EntitySpace, id,
			nil,
			map[string]any{"name": name, "timezone": timezone},
		)
		if err != nil {
			return err
		}
		if _, err := ensurePerson(ctx, tx, access, caller.Identity.UserID, caller.Identity.Name); err != nil {
			return err
		}
		created = space
		return nil
	})
	if db.IsUniqueViolation(err, "spaces_name_unique") {
		return Space{}, nameTaken()
	}
	if db.ErrorCode(err) == stateDenied {
		return Space{}, platform.ErrNotClientOwner
	}
	if err != nil {
		return Space{}, err
	}
	return created, nil
}

// stateDenied es el código con el que la base rechaza lo que sus políticas o sus
// disparadores no permiten al usuario del alcance.
const stateDenied = "42501"

// changeClientSpace es el molde de las operaciones del titular del cliente sobre uno de sus
// espacios: comprueba que quien llama es el titular, lee el espacio con su fila bloqueada,
// corre la operación y devuelve el espacio como quedó.
func (service *Service) changeClientSpace(ctx context.Context, caller platform.Caller, spaceID string, work func(tx pgx.Tx, access Access) error) (Space, error) {
	var updated Space
	err := service.asClientOwner(ctx, caller, func(tx pgx.Tx) error {
		space, err := findSpace(ctx, tx, spaceID)
		if err != nil {
			return err
		}
		// El candado ordena dos cambios simultáneos al mismo espacio; después se vuelve a leer.
		if err := lockSpace(ctx, tx, space.ID); err != nil {
			return err
		}
		space, err = findSpace(ctx, tx, spaceID)
		if err != nil {
			return err
		}
		if err := work(tx, Access{Caller: caller, Space: space}); err != nil {
			return err
		}
		updated, err = findSpace(ctx, tx, spaceID)
		return err
	})
	if db.ErrorCode(err) == stateDenied {
		return Space{}, platform.ErrNotClientOwner
	}
	if err != nil {
		return Space{}, err
	}
	return updated, nil
}

// Rename cambia el nombre de un espacio. Solo el titular del cliente.
func (service *Service) Rename(ctx context.Context, caller platform.Caller, spaceID string, newName string) (Space, error) {
	name, ok := platform.CleanName(newName)
	if !ok {
		message := fmt.Sprintf("Escribe el nombre del espacio (máximo %d caracteres).", platform.MaxNameLength)
		return Space{}, &platform.ValidationError{Fields: map[string]string{"name": message}}
	}
	space, err := service.changeClientSpace(ctx, caller, spaceID, func(tx pgx.Tx, access Access) error {
		if access.Space.Name == name {
			return nil
		}
		const update = `
			UPDATE spaces
			SET name = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, update, access.Space.ID, name); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionSpaceUpdated, audit.EntitySpace, access.Space.ID,
			map[string]any{"name": access.Space.Name},
			map[string]any{"name": name},
		)
	})
	if db.IsUniqueViolation(err, "spaces_name_unique") {
		return Space{}, nameTaken()
	}
	return space, err
}

// Archive archiva un espacio: deja de existir para sus miembros y desaparece de los
// selectores, sin borrar nada. Solo el titular del cliente, que lo sigue viendo en la
// configuración del cliente y puede restaurarlo.
func (service *Service) Archive(ctx context.Context, caller platform.Caller, spaceID string) (Space, error) {
	now := service.now()
	return service.changeClientSpace(ctx, caller, spaceID, func(tx pgx.Tx, access Access) error {
		if access.Space.ArchivedAt != nil {
			return &platform.ConflictError{Message: "El espacio ya está archivado."}
		}
		const update = `
			UPDATE spaces
			SET archived_at = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, update, access.Space.ID, now); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionSpaceArchived, audit.EntitySpace, access.Space.ID,
			nil,
			map[string]any{"name": access.Space.Name},
		)
	})
}

// Restore devuelve al uso un espacio archivado: sus miembros recuperan el rol que tenían.
// Solo el titular del cliente.
func (service *Service) Restore(ctx context.Context, caller platform.Caller, spaceID string) (Space, error) {
	space, err := service.changeClientSpace(ctx, caller, spaceID, func(tx pgx.Tx, access Access) error {
		if access.Space.ArchivedAt == nil {
			return &platform.ConflictError{Message: "El espacio no está archivado."}
		}
		const update = `
			UPDATE spaces
			SET archived_at = NULL
			WHERE id = $1`
		if _, err := tx.Exec(ctx, update, access.Space.ID); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionSpaceRestored, audit.EntitySpace, access.Space.ID,
			nil,
			map[string]any{"name": access.Space.Name},
		)
	})
	if db.IsUniqueViolation(err, "spaces_name_unique") {
		return Space{}, &platform.ConflictError{Message: "Ya tienes otro espacio en uso con ese nombre: cambia el nombre de uno de los dos antes de restaurarlo."}
	}
	return space, err
}

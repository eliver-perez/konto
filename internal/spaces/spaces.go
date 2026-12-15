// Package spaces contiene los espacios de un cliente (secciones 6 y 7.2 de la
// especificación): quién tiene qué rol en cada uno, sus miembros y sus personas.
//
// Aquí vive el servicio de autorización por espacio: InSpace es la única puerta por la que
// una operación entra a un espacio. Recibe al usuario de la sesión y el espacio, obtiene su
// rol efectivo y decide con la tabla de permisos (roles.go) si la operación se permite. Las
// rutas no revisan roles por su cuenta.
//
// El rol efectivo no se calcula aquí: lo da la función konto_space_role de la base, que es la
// misma que usan las políticas de seguridad por fila (D-031). Así la aplicación y la base no
// pueden contestar distinto, y todo corre con el alcance del propio usuario: aunque una
// consulta olvidara una condición, la base no deja ver ni tocar un espacio ajeno.
//
// Los errores de validación y de conflicto son los tipos del paquete platform, para que la
// API los traduzca igual en todas partes.
package spaces

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
)

// Errores de las operaciones sobre un espacio. Sus mensajes se pueden mostrar al usuario.
var (
	// ErrForbidden indica que el rol del usuario en el espacio no permite la operación.
	ErrForbidden = errors.New("Tu rol en este espacio no permite hacer esto.")
	// ErrOwnerRoleReserved indica que la operación da o quita el rol Titular, cosa que solo
	// hace el titular del cliente (sección 6.2).
	ErrOwnerRoleReserved = errors.New("Solo el titular del cliente puede dar o quitar el rol Titular.")
	// ErrArchived indica que el espacio está archivado: no se modifica nada en él hasta que
	// el titular del cliente lo restaure.
	ErrArchived = errors.New("El espacio está archivado. El titular del cliente puede restaurarlo.")
	// ErrTwoFactorSetupRequired indica que el usuario está obligado a activar la verificación
	// en dos pasos y todavía no lo hace: mientras tanto no entra a ningún espacio. Es el
	// mismo error del paquete platform, para que la API lo traduzca en un solo lugar.
	ErrTwoFactorSetupRequired = platform.ErrTwoFactorSetupRequired
)

// Space es un espacio como lo ve un usuario que tiene rol en él.
type Space struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Timezone     string `json:"timezone"`
	BaseCurrency string `json:"base_currency"`
	// Role es el rol efectivo de quien consulta.
	Role Role `json:"role"`
	// ArchivedAt es cuándo se archivó. Nil mientras el espacio está en uso.
	ArchivedAt *time.Time `json:"archived_at"`
}

// Need es lo que una operación exige de quien entra a un espacio.
type Need struct {
	// Action es la acción de la tabla de permisos (sección 6.2) que la operación representa.
	Action Action
	// Write dice si la operación modifica algo. En un espacio archivado no se modifica nada.
	Write bool
}

// Access es la entrada concedida a un espacio: quién entra, a cuál y con qué rol.
type Access struct {
	// Caller es el usuario de la sesión.
	Caller platform.Caller
	// Space es el espacio, con el rol efectivo de quien entra.
	Space Space
}

// Service reúne las operaciones sobre los espacios.
type Service struct {
	database *db.DB
	clock    func() time.Time
}

// NewService crea el servicio de espacios. clock devuelve la hora actual; nil usa time.Now.
func NewService(database *db.DB, clock func() time.Time) *Service {
	if clock == nil {
		clock = time.Now
	}
	return &Service{database: database, clock: clock}
}

// now devuelve la hora actual en UTC, con la precisión de PostgreSQL (microsegundos).
func (service *Service) now() time.Time {
	return service.clock().UTC().Truncate(time.Microsecond)
}

// inApplication corre work en una transacción con el alcance del usuario de la sesión. Es la
// entrada de lo que no pertenece a un espacio concreto (la lista de mis espacios).
//
// Niega el paso a quien está obligado a activar la verificación en dos pasos y no lo ha
// hecho. La guardia de las rutas ya lo revisa antes (httpapi); aquí se repite para que el
// servicio no dependa de quién lo llame.
func (service *Service) inApplication(ctx context.Context, caller platform.Caller, work func(tx pgx.Tx) error) error {
	identity := caller.Identity
	if identity.PendingTwoFactor {
		return auth.ErrNotAuthenticated
	}
	if identity.MustEnableTwoFactor() {
		return ErrTwoFactorSetupRequired
	}
	return service.database.InUser(ctx, identity.ClientID, identity.UserID, work)
}

// asClientOwner corre work con el alcance del titular del cliente, después de comprobar que
// quien llama lo es. Es la entrada de lo que solo hace el titular del cliente sobre sus
// espacios: crearlos, renombrarlos, archivarlos y restaurarlos. La base lo vuelve a exigir en
// sus políticas.
func (service *Service) asClientOwner(ctx context.Context, caller platform.Caller, work func(tx pgx.Tx) error) error {
	return service.inApplication(ctx, caller, func(tx pgx.Tx) error {
		if caller.Identity.ClientID == "" || !caller.Identity.IsClientOwner {
			return platform.ErrNotClientOwner
		}
		return work(tx)
	})
}

// InSpace es el servicio de autorización por espacio: la única puerta de entrada a un
// espacio. Abre una transacción con el alcance del usuario de la sesión, obtiene su rol
// efectivo en el espacio y, si ese rol permite lo que la operación necesita, corre work
// dentro de la misma transacción.
//
// Responde:
//   - platform.ErrNotFound si el espacio no existe, es de otro cliente o el usuario no tiene
//     rol en él: desde fuera los tres casos son iguales, para no revelar qué espacios existen;
//   - ErrForbidden si tiene rol, pero no alcanza para la acción (tabla de la sección 6.2);
//   - ErrArchived si la operación modifica algo y el espacio está archivado;
//   - ErrTwoFactorSetupRequired si está obligado a activar los dos pasos y no lo ha hecho.
func (service *Service) InSpace(ctx context.Context, caller platform.Caller, spaceID string, need Need, work func(tx pgx.Tx, access Access) error) error {
	return service.inApplication(ctx, caller, func(tx pgx.Tx) error {
		space, err := findSpace(ctx, tx, spaceID)
		if err != nil {
			return err
		}
		if err := allow(space, need); err != nil {
			return err
		}
		return work(tx, Access{Caller: caller, Space: space})
	})
}

// allow decide si el rol que el usuario tiene en un espacio alcanza para lo que la operación
// necesita. Es la única comparación contra la tabla de permisos.
func allow(space Space, need Need) error {
	if !space.Role.Can(need.Action) {
		return ErrForbidden
	}
	if need.Write && space.ArchivedAt != nil {
		return ErrArchived
	}
	return nil
}

// inSpaceLocked es InSpace para los cambios a la configuración de un espacio (miembros y
// personas): además bloquea la fila del espacio hasta el final de la transacción, para que
// dos cambios simultáneos corran uno tras otro y el segundo vea lo que dejó el primero (si
// no, dos altas a la vez del mismo miembro o de la misma persona chocarían entre sí).
//
// Mientras se espera el candado pudo cambiar el rol de quien entra o archivarse el espacio,
// así que después de tomarlo se vuelve a decidir.
func (service *Service) inSpaceLocked(ctx context.Context, caller platform.Caller, spaceID string, action Action, work func(tx pgx.Tx, access Access) error) error {
	need := Need{Action: action, Write: true}
	return service.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access Access) error {
		if err := lockSpace(ctx, tx, access.Space.ID); err != nil {
			return err
		}
		space, err := findSpace(ctx, tx, access.Space.ID)
		if err != nil {
			return err
		}
		if err := allow(space, need); err != nil {
			return err
		}
		return work(tx, Access{Caller: caller, Space: space})
	})
}

// lockSpace bloquea la fila de un espacio hasta el final de la transacción. El candado es el
// mismo que toma un cambio a sus columnas (no estorba a quien solo lo referencia), y la base
// solo lo concede a quien puede modificar el espacio: su Titular.
func lockSpace(ctx context.Context, tx pgx.Tx, spaceID string) error {
	const lock = `
		SELECT id
		FROM spaces
		WHERE id = $1
		FOR NO KEY UPDATE`
	if _, err := tx.Exec(ctx, lock, spaceID); err != nil {
		return fmt.Errorf("espacios: no se pudo bloquear el espacio: %w", err)
	}
	return nil
}

// spaceColumns es la lista de columnas con las que se lee un espacio, con el rol efectivo de
// quien consulta. El rol lo da la base: es la única definición (D-031).
const spaceColumns = `
			s.id,
			s.name,
			s.timezone,
			s.base_currency,
			coalesce(konto_space_role(s.id), ''),
			s.archived_at`

// scanSpace lee una fila con las columnas de spaceColumns.
func scanSpace(row pgx.Row) (Space, error) {
	var space Space
	err := row.Scan(
		&space.ID,
		&space.Name,
		&space.Timezone,
		&space.BaseCurrency,
		&space.Role,
		&space.ArchivedAt,
	)
	return space, err
}

// findSpace lee un espacio con el rol de quien consulta. Devuelve platform.ErrNotFound si no
// existe o si la base no se lo deja ver, que es lo que pasa cuando no tiene rol en él.
func findSpace(ctx context.Context, tx pgx.Tx, id string) (Space, error) {
	if !db.IsUUID(id) {
		return Space{}, platform.ErrNotFound
	}
	const query = `
		SELECT` + spaceColumns + `
		FROM spaces s
		WHERE s.id = $1`
	space, err := scanSpace(tx.QueryRow(ctx, query, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Space{}, platform.ErrNotFound
	}
	if err != nil {
		return Space{}, fmt.Errorf("espacios: no se pudo leer el espacio: %w", err)
	}
	if !space.Role.Valid() {
		// La política de la tabla ya oculta los espacios sin rol; esto solo lo confirma.
		return Space{}, platform.ErrNotFound
	}
	return space, nil
}

// record escribe en la bitácora del espacio una acción de quien entró a él.
func record(ctx context.Context, tx pgx.Tx, access Access, action string, entity string, entityID string, before any, after any) error {
	return audit.Record(ctx, tx, audit.Entry{
		ClientID: access.Caller.Identity.ClientID,
		SpaceID:  access.Space.ID,
		UserID:   access.Caller.Identity.UserID,
		Action:   action,
		Entity:   entity,
		EntityID: entityID,
		Before:   before,
		After:    after,
		IP:       access.Caller.IP,
	})
}

// Overview es lo que la aplicación necesita para armar el selector de espacio.
type Overview struct {
	// Spaces son los espacios en uso donde el usuario tiene rol, por nombre.
	Spaces []Space `json:"spaces"`
	// LastSpaceID es el último espacio que usó, si todavía tiene rol en él. Vacío si no.
	LastSpaceID string `json:"last_space_id"`
}

// Mine devuelve los espacios en uso donde el usuario de la sesión tiene rol y cuál fue el
// último que usó. Un usuario sin rol en ningún espacio recibe la lista vacía.
func (service *Service) Mine(ctx context.Context, caller platform.Caller) (Overview, error) {
	overview := Overview{Spaces: []Space{}}
	err := service.inApplication(ctx, caller, func(tx pgx.Tx) error {
		overview = Overview{Spaces: []Space{}}
		// La base solo devuelve los espacios donde el usuario tiene rol.
		const query = `
			SELECT` + spaceColumns + `
			FROM spaces s
			WHERE s.archived_at IS NULL
			ORDER BY
				lower(s.name),
				s.id`
		rows, err := tx.Query(ctx, query)
		if err != nil {
			return fmt.Errorf("espacios: no se pudieron listar los espacios: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			space, err := scanSpace(rows)
			if err != nil {
				return fmt.Errorf("espacios: no se pudo leer un espacio: %w", err)
			}
			if space.Role.Valid() {
				overview.Spaces = append(overview.Spaces, space)
			}
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("espacios: no se pudieron listar los espacios: %w", err)
		}

		var last string
		const lastUsed = `
			SELECT coalesce(last_space_id::text, '')
			FROM users
			WHERE id = konto_user_id()`
		err = tx.QueryRow(ctx, lastUsed).Scan(&last)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("espacios: no se pudo leer el último espacio usado: %w", err)
		}
		for _, space := range overview.Spaces {
			if space.ID == last {
				overview.LastSpaceID = last
			}
		}
		return nil
	})
	if err != nil {
		return Overview{}, err
	}
	return overview, nil
}

// Get devuelve un espacio donde el usuario tiene rol.
func (service *Service) Get(ctx context.Context, caller platform.Caller, spaceID string) (Space, error) {
	var space Space
	err := service.InSpace(ctx, caller, spaceID, Need{Action: ActionView}, func(tx pgx.Tx, access Access) error {
		space = access.Space
		return nil
	})
	if err != nil {
		return Space{}, err
	}
	return space, nil
}

// Remember anota que el usuario está usando un espacio, para abrirle ese la siguiente vez
// (sección 15.3: selector de espacio). Es una preferencia suya: no queda en la bitácora.
func (service *Service) Remember(ctx context.Context, caller platform.Caller, spaceID string) error {
	// Se pide como escritura para que no se pueda «usar» un espacio archivado.
	need := Need{Action: ActionView, Write: true}
	return service.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access Access) error {
		const update = `
			UPDATE users
			SET last_space_id = $1
			WHERE id = konto_user_id()`
		if _, err := tx.Exec(ctx, update, access.Space.ID); err != nil {
			return fmt.Errorf("espacios: no se pudo guardar el último espacio usado: %w", err)
		}
		return nil
	})
}

// SetTimezone cambia la zona horaria de un espacio. Es parte de la configuración del espacio:
// la hace su Titular. Devuelve el espacio como quedó.
func (service *Service) SetTimezone(ctx context.Context, caller platform.Caller, spaceID string, timezone string) (Space, error) {
	if !platform.ValidTimezone(timezone) {
		return Space{}, &platform.ValidationError{Fields: map[string]string{"timezone": "La zona horaria no es válida."}}
	}
	var updated Space
	need := Need{Action: ActionConfigure, Write: true}
	err := service.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access Access) error {
		updated = access.Space
		if access.Space.Timezone == timezone {
			return nil
		}
		const update = `
			UPDATE spaces
			SET timezone = $2
			WHERE id = $1`
		tag, err := tx.Exec(ctx, update, access.Space.ID, timezone)
		if err != nil {
			return fmt.Errorf("espacios: no se pudo cambiar la zona horaria: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return platform.ErrNotFound
		}
		updated.Timezone = timezone
		return record(ctx, tx, access, audit.ActionSpaceUpdated, audit.EntitySpace, access.Space.ID,
			map[string]any{"timezone": access.Space.Timezone},
			map[string]any{"timezone": timezone},
		)
	})
	if err != nil {
		return Space{}, err
	}
	return updated, nil
}

// Audit devuelve una página de la bitácora de un espacio (sección 14). Solo la ve su Titular.
func (service *Service) Audit(ctx context.Context, caller platform.Caller, spaceID string, filter audit.SpaceFilter) (audit.Page, error) {
	problems := map[string]string{}
	if filter.UserID != "" && !db.IsUUID(filter.UserID) {
		problems["user_id"] = "El usuario no es válido."
	}
	if filter.Entity != "" && !contains(audit.SpaceEntities, filter.Entity) {
		problems["entity"] = "El tipo de entidad no es válido."
	}
	if filter.Action != "" && !contains(audit.SpaceActions, filter.Action) {
		problems["action"] = "La acción no es válida."
	}
	if len(problems) > 0 {
		return audit.Page{}, &platform.ValidationError{Fields: problems}
	}

	var page audit.Page
	err := service.InSpace(ctx, caller, spaceID, Need{Action: ActionViewAudit}, func(tx pgx.Tx, access Access) error {
		var err error
		page, err = audit.ListSpace(ctx, tx, access.Space.ID, filter)
		return err
	})
	if err != nil {
		return audit.Page{}, err
	}
	return page, nil
}

// contains dice si un texto está en una lista.
func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

package spaces

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
)

// Personas de un espacio (sección 7.2): a quienes se atribuyen los movimientos. Pueden estar
// ligadas a un usuario con acceso al espacio o no (por ejemplo, un hijo).

// PersonColors son las claves de la paleta de colores de las personas, en el orden en que se
// asignan solas. La interfaz tiene un color para cada clave (web/src/styles/theme.css): en la
// base se guarda la clave y no un valor CSS, porque la política de seguridad de contenido no
// admite estilos en línea (D-017). Si se agrega una clave aquí hay que agregar su color allá.
var PersonColors = []string{"blue", "green", "orange", "purple", "teal", "pink", "amber", "red", "indigo", "slate"}

// Person es una persona de un espacio.
type Person struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
	// UserID y UserName son el usuario ligado. Vacíos si la persona no tiene usuario.
	UserID   string `json:"user_id"`
	UserName string `json:"user_name"`
	// ArchivedAt es cuándo se archivó. Nil mientras la persona está en uso.
	ArchivedAt *time.Time `json:"archived_at"`
}

// PersonInput son los datos para crear una persona.
type PersonInput struct {
	Name string
	// Color es una de las claves de PersonColors. Vacío elige el menos usado en el espacio.
	Color string
	// UserID liga la persona a un usuario con acceso al espacio. Vacío la deja sin usuario.
	UserID string
}

// PersonUpdate son los cambios a una persona. Un campo en nil no se modifica.
type PersonUpdate struct {
	Name  *string
	Color *string
	// UserID liga la persona a otro usuario; el texto vacío le quita el usuario.
	UserID *string
}

// personColumns es la lista de columnas con las que se lee una persona. Va con personFrom. El
// nombre del usuario ligado sale del directorio del cliente.
const personColumns = `
			p.id,
			p.name,
			p.color,
			coalesce(p.user_id::text, ''),
			coalesce(d.name, ''),
			p.archived_at`

// personFrom es el origen de las consultas de personas.
const personFrom = `
		FROM people p
		LEFT JOIN client_directory d
			ON d.id = p.user_id`

// scanPerson lee una fila con las columnas de personColumns.
func scanPerson(row pgx.Row) (Person, error) {
	var person Person
	err := row.Scan(
		&person.ID,
		&person.Name,
		&person.Color,
		&person.UserID,
		&person.UserName,
		&person.ArchivedAt,
	)
	return person, err
}

// findPerson lee una persona del espacio. Con lock bloquea su fila hasta el final de la
// transacción. Devuelve platform.ErrNotFound si no existe en ese espacio.
func findPerson(ctx context.Context, tx pgx.Tx, spaceID string, id string, lock bool) (Person, error) {
	if !db.IsUUID(id) {
		return Person{}, platform.ErrNotFound
	}
	query := `
		SELECT` + personColumns + personFrom + `
		WHERE p.space_id = $1
		  AND p.id = $2`
	if lock {
		query += `
		FOR UPDATE OF p`
	}
	person, err := scanPerson(tx.QueryRow(ctx, query, spaceID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Person{}, platform.ErrNotFound
	}
	if err != nil {
		return Person{}, fmt.Errorf("espacios: no se pudo leer la persona: %w", err)
	}
	return person, nil
}

// validColor dice si un texto es una de las claves de la paleta.
func validColor(color string) bool {
	return contains(PersonColors, color)
}

// nextColor elige el color para una persona nueva: el menos usado entre las personas en uso
// del espacio y, si hay empate, el primero de la paleta.
func nextColor(ctx context.Context, tx pgx.Tx, spaceID string) (string, error) {
	const query = `
		SELECT
			color,
			count(*)
		FROM people
		WHERE space_id = $1
		  AND archived_at IS NULL
		GROUP BY color`
	rows, err := tx.Query(ctx, query, spaceID)
	if err != nil {
		return "", fmt.Errorf("espacios: no se pudieron contar los colores en uso: %w", err)
	}
	defer rows.Close()
	used := map[string]int{}
	for rows.Next() {
		var color string
		var count int
		if err := rows.Scan(&color, &count); err != nil {
			return "", fmt.Errorf("espacios: no se pudieron contar los colores en uso: %w", err)
		}
		used[color] = count
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("espacios: no se pudieron contar los colores en uso: %w", err)
	}
	best := PersonColors[0]
	for _, color := range PersonColors {
		if used[color] < used[best] {
			best = color
		}
	}
	return best, nil
}

// hasAccess dice si un usuario del cliente tiene acceso al espacio: es el titular del cliente
// o tiene una fila de miembro. Solo a esos usuarios se les puede ligar una persona.
func hasAccess(ctx context.Context, tx pgx.Tx, spaceID string, userID string) (bool, error) {
	if !db.IsUUID(userID) {
		return false, nil
	}
	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM client_directory d
			WHERE d.id = $2
			  AND (
					d.is_client_owner
					OR EXISTS (
						SELECT 1
						FROM space_members m
						WHERE m.space_id = $1
						  AND m.user_id = d.id
					)
			  )
		)`
	var found bool
	if err := tx.QueryRow(ctx, query, spaceID, userID).Scan(&found); err != nil {
		return false, fmt.Errorf("espacios: no se pudo revisar el acceso del usuario: %w", err)
	}
	return found, nil
}

// personConflict convierte en mensajes los choques con las reglas de la tabla people: un
// nombre repetido entre las personas en uso, o un usuario que ya tiene persona en el espacio.
// Devuelve el mismo error si no es ninguno de los dos.
func personConflict(err error) error {
	switch {
	case db.IsUniqueViolation(err, "people_name_unique"):
		return &platform.ValidationError{Fields: map[string]string{"name": "Ya hay una persona con ese nombre en este espacio."}}
	case db.IsUniqueViolation(err, "people_user_unique"):
		return &platform.ValidationError{Fields: map[string]string{"user_id": "Ese usuario ya tiene una persona en este espacio."}}
	default:
		return err
	}
}

// insertPerson guarda una persona nueva y deja su alta en la bitácora del espacio.
func insertPerson(ctx context.Context, tx pgx.Tx, access Access, name string, color string, userID string) (string, error) {
	id := db.NewID()
	const insert = `
		INSERT INTO people (
			id,
			client_id,
			space_id,
			name,
			user_id,
			color
		)
		VALUES ($1, $2, $3, $4, $5, $6)`
	_, err := tx.Exec(ctx, insert, id, access.Caller.Identity.ClientID, access.Space.ID, name, nullable(userID), color)
	if err != nil {
		return "", err
	}
	err = record(ctx, tx, access, audit.ActionPersonCreated, audit.EntityPerson, id,
		nil,
		map[string]any{"name": name, "color": color, "user_id": nullable(userID)},
	)
	if err != nil {
		return "", err
	}
	return id, nil
}

// nullable convierte un texto vacío en NULL.
func nullable(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// freeName devuelve un nombre que ninguna persona en uso del espacio tenga: el que se pide o,
// si ya está ocupado, el mismo con un número («Luis (2)»). Lo usa el alta automática de la
// persona de un miembro, que no debe fallar porque ya exista una persona con su nombre.
func freeName(ctx context.Context, tx pgx.Tx, spaceID string, wanted string) (string, error) {
	const taken = `
		SELECT EXISTS (
			SELECT 1
			FROM people
			WHERE space_id = $1
			  AND archived_at IS NULL
			  AND lower(name) = lower($2)
		)`
	candidate := wanted
	for attempt := 2; attempt <= 50; attempt++ {
		var exists bool
		if err := tx.QueryRow(ctx, taken, spaceID, candidate).Scan(&exists); err != nil {
			return "", fmt.Errorf("espacios: no se pudo revisar el nombre de la persona: %w", err)
		}
		if !exists {
			return candidate, nil
		}
		suffix := fmt.Sprintf(" (%d)", attempt)
		base := []rune(wanted)
		if limit := platform.MaxNameLength - len([]rune(suffix)); len(base) > limit {
			base = base[:limit]
		}
		candidate = string(base) + suffix
	}
	return "", &platform.ConflictError{Message: "Ya hay demasiadas personas con ese nombre en este espacio."}
}

// ensurePerson hace que un usuario con acceso al espacio tenga su persona ligada (sección
// 7.2: «al agregar un usuario a un espacio se crea su persona ligada si no existe»). Si ya
// tiene una, la deja como está, salvo que estuviera archivada: entonces la restaura, porque
// el usuario vuelve a participar en el espacio. Devuelve el identificador de la persona.
func ensurePerson(ctx context.Context, tx pgx.Tx, access Access, userID string, userName string) (string, error) {
	const existing = `
		SELECT
			id,
			name,
			archived_at IS NOT NULL
		FROM people
		WHERE space_id = $1
		  AND user_id = $2
		FOR UPDATE`
	var (
		id       string
		name     string
		archived bool
	)
	err := tx.QueryRow(ctx, existing, access.Space.ID, userID).Scan(&id, &name, &archived)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("espacios: no se pudo buscar la persona del usuario: %w", err)
	}
	if err == nil {
		if !archived {
			return id, nil
		}
		free, err := freeName(ctx, tx, access.Space.ID, name)
		if err != nil {
			return "", err
		}
		const restore = `
			UPDATE people
			SET
				archived_at = NULL,
				name = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, restore, id, free); err != nil {
			return "", fmt.Errorf("espacios: no se pudo restaurar la persona del usuario: %w", err)
		}
		return id, record(ctx, tx, access, audit.ActionPersonRestored, audit.EntityPerson, id,
			nil,
			map[string]any{"name": free},
		)
	}

	name, err = freeName(ctx, tx, access.Space.ID, userName)
	if err != nil {
		return "", err
	}
	color, err := nextColor(ctx, tx, access.Space.ID)
	if err != nil {
		return "", err
	}
	id, err = insertPerson(ctx, tx, access, name, color, userID)
	if err != nil {
		return "", fmt.Errorf("espacios: no se pudo crear la persona del usuario: %w", err)
	}
	return id, nil
}

// People devuelve las personas de un espacio: primero las que están en uso, por nombre, y
// después las archivadas. Las ve cualquier miembro del espacio.
func (service *Service) People(ctx context.Context, caller platform.Caller, spaceID string) ([]Person, error) {
	var people []Person
	err := service.InSpace(ctx, caller, spaceID, Need{Action: ActionView}, func(tx pgx.Tx, access Access) error {
		people = []Person{}
		const query = `
			SELECT` + personColumns + personFrom + `
			WHERE p.space_id = $1
			ORDER BY
				(p.archived_at IS NOT NULL),
				lower(p.name),
				p.id`
		rows, err := tx.Query(ctx, query, access.Space.ID)
		if err != nil {
			return fmt.Errorf("espacios: no se pudieron listar las personas: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			person, err := scanPerson(rows)
			if err != nil {
				return fmt.Errorf("espacios: no se pudo leer una persona: %w", err)
			}
			people = append(people, person)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return people, nil
}

// CreatePerson crea una persona en un espacio, con o sin usuario ligado. Es parte de la
// configuración del espacio: la hace su Titular.
func (service *Service) CreatePerson(ctx context.Context, caller platform.Caller, spaceID string, input PersonInput) (Person, error) {
	problems := map[string]string{}
	name, ok := platform.CleanName(input.Name)
	if !ok {
		problems["name"] = fmt.Sprintf("Escribe el nombre de la persona (máximo %d caracteres).", platform.MaxNameLength)
	}
	if input.Color != "" && !validColor(input.Color) {
		problems["color"] = "El color no es válido."
	}
	if input.UserID != "" && !db.IsUUID(input.UserID) {
		problems["user_id"] = "El usuario no es válido."
	}
	if len(problems) > 0 {
		return Person{}, &platform.ValidationError{Fields: problems}
	}

	var created Person
	err := service.inSpaceLocked(ctx, caller, spaceID, ActionConfigure, func(tx pgx.Tx, access Access) error {
		if input.UserID != "" {
			allowed, err := hasAccess(ctx, tx, access.Space.ID, input.UserID)
			if err != nil {
				return err
			}
			if !allowed {
				return &platform.ValidationError{Fields: map[string]string{"user_id": "Ese usuario no tiene acceso a este espacio."}}
			}
		}
		color := input.Color
		if color == "" {
			var err error
			color, err = nextColor(ctx, tx, access.Space.ID)
			if err != nil {
				return err
			}
		}
		id, err := insertPerson(ctx, tx, access, name, color, input.UserID)
		if err != nil {
			return err
		}
		created, err = findPerson(ctx, tx, access.Space.ID, id, false)
		return err
	})
	if err != nil {
		return Person{}, personConflict(err)
	}
	return created, nil
}

// changePerson es el molde de las operaciones sobre una persona: entra al espacio como
// Titular, lee a la persona con su fila bloqueada, corre la operación y la devuelve como quedó.
func (service *Service) changePerson(ctx context.Context, caller platform.Caller, spaceID string, personID string, work func(tx pgx.Tx, access Access, person Person) error) (Person, error) {
	var updated Person
	err := service.inSpaceLocked(ctx, caller, spaceID, ActionConfigure, func(tx pgx.Tx, access Access) error {
		person, err := findPerson(ctx, tx, access.Space.ID, personID, true)
		if err != nil {
			return err
		}
		if err := work(tx, access, person); err != nil {
			return err
		}
		updated, err = findPerson(ctx, tx, access.Space.ID, personID, false)
		return err
	})
	if err != nil {
		return Person{}, personConflict(err)
	}
	return updated, nil
}

// UpdatePerson cambia el nombre, el color o el usuario ligado de una persona. Solo se
// modifican los campos que vienen, y en la bitácora queda el antes y el después de los que
// cambiaron.
func (service *Service) UpdatePerson(ctx context.Context, caller platform.Caller, spaceID string, personID string, update PersonUpdate) (Person, error) {
	problems := map[string]string{}
	var name string
	if update.Name != nil {
		var ok bool
		name, ok = platform.CleanName(*update.Name)
		if !ok {
			problems["name"] = fmt.Sprintf("Escribe el nombre de la persona (máximo %d caracteres).", platform.MaxNameLength)
		}
	}
	if update.Color != nil && !validColor(*update.Color) {
		problems["color"] = "El color no es válido."
	}
	if update.UserID != nil && *update.UserID != "" && !db.IsUUID(*update.UserID) {
		problems["user_id"] = "El usuario no es válido."
	}
	if len(problems) > 0 {
		return Person{}, &platform.ValidationError{Fields: problems}
	}

	return service.changePerson(ctx, caller, spaceID, personID, func(tx pgx.Tx, access Access, person Person) error {
		if person.ArchivedAt != nil {
			return &platform.ConflictError{Message: "La persona está archivada: restáurala para poder cambiarla."}
		}
		next := person
		if update.Name != nil {
			next.Name = name
		}
		if update.Color != nil {
			next.Color = *update.Color
		}
		if update.UserID != nil {
			next.UserID = *update.UserID
		}
		if next.UserID != "" && next.UserID != person.UserID {
			allowed, err := hasAccess(ctx, tx, access.Space.ID, next.UserID)
			if err != nil {
				return err
			}
			if !allowed {
				return &platform.ValidationError{Fields: map[string]string{"user_id": "Ese usuario no tiene acceso a este espacio."}}
			}
		}
		before, after := audit.Changes(
			map[string]any{"name": person.Name, "color": person.Color, "user_id": nullable(person.UserID)},
			map[string]any{"name": next.Name, "color": next.Color, "user_id": nullable(next.UserID)},
		)
		if before == nil {
			return nil
		}
		const change = `
			UPDATE people
			SET
				name = $2,
				color = $3,
				user_id = $4
			WHERE id = $1`
		if _, err := tx.Exec(ctx, change, person.ID, next.Name, next.Color, nullable(next.UserID)); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionPersonUpdated, audit.EntityPerson, person.ID, before, after)
	})
}

// ArchivePerson archiva a una persona: deja de ofrecerse al capturar, pero lo que ya tiene
// atribuido se conserva con su nombre.
func (service *Service) ArchivePerson(ctx context.Context, caller platform.Caller, spaceID string, personID string) (Person, error) {
	now := service.now()
	return service.changePerson(ctx, caller, spaceID, personID, func(tx pgx.Tx, access Access, person Person) error {
		if person.ArchivedAt != nil {
			return &platform.ConflictError{Message: "La persona ya está archivada."}
		}
		const archive = `
			UPDATE people
			SET archived_at = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, archive, person.ID, now); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionPersonArchived, audit.EntityPerson, person.ID,
			nil,
			map[string]any{"name": person.Name},
		)
	})
}

// RestorePerson devuelve al uso a una persona archivada.
func (service *Service) RestorePerson(ctx context.Context, caller platform.Caller, spaceID string, personID string) (Person, error) {
	person, err := service.changePerson(ctx, caller, spaceID, personID, func(tx pgx.Tx, access Access, person Person) error {
		if person.ArchivedAt == nil {
			return &platform.ConflictError{Message: "La persona no está archivada."}
		}
		const restore = `
			UPDATE people
			SET archived_at = NULL
			WHERE id = $1`
		if _, err := tx.Exec(ctx, restore, person.ID); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionPersonRestored, audit.EntityPerson, person.ID,
			nil,
			map[string]any{"name": person.Name},
		)
	})
	var validation *platform.ValidationError
	if errors.As(err, &validation) && validation.Fields["name"] != "" {
		return Person{}, &platform.ConflictError{Message: "Ya hay otra persona en uso con ese nombre: cambia el nombre de una de las dos antes de restaurarla."}
	}
	return person, err
}

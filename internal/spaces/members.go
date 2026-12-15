package spaces

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
)

// Miembros de un espacio (secciones 6.1 y 6.2): qué usuarios del cliente tienen rol en él.
// Los administra el Titular del espacio; dar o quitar el rol Titular es solo del titular del
// cliente. La base repite las dos reglas en sus políticas (D-031).

// Member es un usuario del cliente con rol en un espacio.
type Member struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	// Status es el estado de su cuenta: «invited», «active» o «disabled». El rol solo le sirve
	// con la cuenta activa.
	Status string `json:"status"`
	// Role es su rol en el espacio. Vacío si no tiene ninguno.
	Role Role `json:"role"`
	// IsClientOwner marca al titular del cliente: es Titular de todos los espacios sin estar
	// en la lista de miembros, y su rol no se cambia ni se quita.
	IsClientOwner bool `json:"is_client_owner"`
	// PersonID y PersonName son la persona del espacio ligada a este usuario. Vacíos si no tiene.
	PersonID   string `json:"person_id"`
	PersonName string `json:"person_name"`
}

// Candidate es un usuario del cliente que todavía no tiene rol en el espacio y al que se le
// puede dar uno.
type Candidate struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Status string `json:"status"`
}

// MemberList es lo que la configuración del espacio muestra en «Miembros».
type MemberList struct {
	// Members son los usuarios con rol: primero el titular del cliente y después por nombre.
	Members []Member `json:"members"`
	// Candidates son los usuarios del cliente a los que todavía se les puede dar un rol.
	Candidates []Candidate `json:"candidates"`
	// CanGrantOwner dice si quien consulta puede dar o quitar el rol Titular: solo el titular
	// del cliente.
	CanGrantOwner bool `json:"can_grant_owner"`
}

// MemberInput son los datos para dar o cambiar el rol de un usuario en un espacio.
type MemberInput struct {
	// Role es el rol: «owner», «editor» o «viewer».
	Role string
	// PersonID solo se usa al agregar al usuario: lo liga con una persona que ya existe en el
	// espacio y que no tiene usuario, en lugar de crearle una nueva. Vacío le crea la suya.
	PersonID string
}

// memberColumns es la lista de columnas con las que se lee a un usuario del cliente junto con
// su rol y su persona en un espacio. Va con memberFrom, que espera el espacio en $1. El
// titular del cliente es Titular sin tener fila en space_members.
const memberColumns = `
			d.id,
			d.name,
			d.email,
			d.status,
			d.is_client_owner,
			CASE
				WHEN d.is_client_owner THEN 'owner'
				ELSE coalesce(m.role, '')
			END,
			coalesce(p.id::text, ''),
			coalesce(p.name, '')`

// memberFrom es el origen de las consultas de miembros: el directorio del cliente, con el rol
// y la persona de cada usuario en el espacio de $1.
const memberFrom = `
		FROM client_directory d
		LEFT JOIN space_members m
			ON m.space_id = $1
		   AND m.user_id = d.id
		LEFT JOIN people p
			ON p.space_id = $1
		   AND p.user_id = d.id`

// scanMember lee una fila con las columnas de memberColumns.
func scanMember(row pgx.Row) (Member, error) {
	var member Member
	err := row.Scan(
		&member.UserID,
		&member.Name,
		&member.Email,
		&member.Status,
		&member.IsClientOwner,
		&member.Role,
		&member.PersonID,
		&member.PersonName,
	)
	return member, err
}

// findMember lee a un usuario del cliente con su rol en el espacio (vacío si no tiene).
// Devuelve platform.ErrNotFound si el usuario no existe en el cliente.
func findMember(ctx context.Context, tx pgx.Tx, spaceID string, userID string) (Member, error) {
	if !db.IsUUID(userID) {
		return Member{}, platform.ErrNotFound
	}
	const query = `
		SELECT` + memberColumns + memberFrom + `
		WHERE d.id = $2`
	member, err := scanMember(tx.QueryRow(ctx, query, spaceID, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Member{}, platform.ErrNotFound
	}
	if err != nil {
		return Member{}, fmt.Errorf("espacios: no se pudo leer al miembro: %w", err)
	}
	return member, nil
}

// Members devuelve quién tiene rol en un espacio y a quién más del cliente se le puede dar.
// Es parte de la administración de miembros: la ve el Titular del espacio.
func (service *Service) Members(ctx context.Context, caller platform.Caller, spaceID string) (MemberList, error) {
	var list MemberList
	err := service.InSpace(ctx, caller, spaceID, Need{Action: ActionManageMembers}, func(tx pgx.Tx, access Access) error {
		list = MemberList{
			Members:       []Member{},
			Candidates:    []Candidate{},
			CanGrantOwner: caller.Identity.IsClientOwner,
		}
		const query = `
			SELECT` + memberColumns + memberFrom + `
			ORDER BY
				d.is_client_owner DESC,
				lower(d.name),
				d.id`
		rows, err := tx.Query(ctx, query, access.Space.ID)
		if err != nil {
			return fmt.Errorf("espacios: no se pudieron listar los miembros: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			member, err := scanMember(rows)
			if err != nil {
				return fmt.Errorf("espacios: no se pudo leer un miembro: %w", err)
			}
			switch {
			case member.Role != "":
				list.Members = append(list.Members, member)
			case member.Status != auth.StatusDisabled:
				list.Candidates = append(list.Candidates, Candidate{
					UserID: member.UserID,
					Name:   member.Name,
					Email:  member.Email,
					Status: member.Status,
				})
			}
		}
		return rows.Err()
	})
	if err != nil {
		return MemberList{}, err
	}
	return list, nil
}

// SetMember da a un usuario del cliente un rol en el espacio, o le cambia el que tiene.
// Devuelve al miembro como quedó.
//
// Al agregarlo se le crea su persona ligada si no la tiene (sección 7.2). Si ya tenía ese
// rol, no cambia nada. El rol Titular solo lo da o lo quita el titular del cliente.
func (service *Service) SetMember(ctx context.Context, caller platform.Caller, spaceID string, userID string, input MemberInput) (Member, error) {
	problems := map[string]string{}
	role := Role(input.Role)
	if !role.Valid() {
		problems["role"] = "El rol no es válido."
	}
	if input.PersonID != "" && !db.IsUUID(input.PersonID) {
		problems["person_id"] = "La persona no es válida."
	}
	if len(problems) > 0 {
		return Member{}, &platform.ValidationError{Fields: problems}
	}

	var saved Member
	err := service.inSpaceLocked(ctx, caller, spaceID, ActionManageMembers, func(tx pgx.Tx, access Access) error {
		current, err := findMember(ctx, tx, access.Space.ID, userID)
		if err != nil {
			return err
		}
		if current.IsClientOwner {
			return &platform.ConflictError{Message: "El titular del cliente ya es Titular de todos sus espacios: su rol no se cambia."}
		}
		if current.Status == auth.StatusDisabled {
			return &platform.ConflictError{Message: "Ese usuario tiene el acceso revocado. Para darle un rol, primero restaura su acceso en la configuración del cliente."}
		}
		if current.Role == role {
			saved = current
			return nil
		}
		if (current.Role == RoleOwner || role == RoleOwner) && !caller.Identity.IsClientOwner {
			return ErrOwnerRoleReserved
		}

		if current.Role == "" {
			if err := addMember(ctx, tx, access, current, role, input.PersonID); err != nil {
				return err
			}
		} else {
			const update = `
				UPDATE space_members
				SET role = $3
				WHERE space_id = $1
				  AND user_id = $2`
			tag, err := tx.Exec(ctx, update, access.Space.ID, current.UserID, string(role))
			if err != nil {
				return fmt.Errorf("espacios: no se pudo cambiar el rol: %w", err)
			}
			if tag.RowsAffected() == 0 {
				// La base no dejó tocar la fila: es de un Titular y quien llama no es el
				// titular del cliente. Ya se revisó arriba; esto solo lo confirma.
				return ErrOwnerRoleReserved
			}
			err = record(ctx, tx, access, audit.ActionMemberRoleChanged, audit.EntityMember, current.UserID,
				map[string]any{"role": string(current.Role)},
				map[string]any{"role": string(role)},
			)
			if err != nil {
				return err
			}
		}
		saved, err = findMember(ctx, tx, access.Space.ID, userID)
		return err
	})
	if db.ErrorCode(err) == stateDenied {
		return Member{}, ErrOwnerRoleReserved
	}
	if err != nil {
		return Member{}, err
	}
	return saved, nil
}

// addMember da de alta a un usuario como miembro del espacio, lo deja en la bitácora y le
// asegura su persona: la que ya tenía, la que se indique o una nueva con su nombre.
func addMember(ctx context.Context, tx pgx.Tx, access Access, user Member, role Role, personID string) error {
	const insert = `
		INSERT INTO space_members (
			space_id,
			user_id,
			client_id,
			role
		)
		VALUES ($1, $2, $3, $4)`
	_, err := tx.Exec(ctx, insert, access.Space.ID, user.UserID, access.Caller.Identity.ClientID, string(role))
	if err != nil {
		if db.ErrorCode(err) == stateDenied {
			return err
		}
		return fmt.Errorf("espacios: no se pudo agregar al miembro: %w", err)
	}
	err = record(ctx, tx, access, audit.ActionMemberAdded, audit.EntityMember, user.UserID,
		nil,
		map[string]any{"role": string(role)},
	)
	if err != nil {
		return err
	}

	if personID == "" || personID == user.PersonID {
		_, err := ensurePerson(ctx, tx, access, user.UserID, user.Name)
		return err
	}
	if user.PersonID != "" {
		return &platform.ValidationError{Fields: map[string]string{"person_id": "Ese usuario ya tiene una persona en este espacio."}}
	}
	return linkPerson(ctx, tx, access, personID, user.UserID)
}

// linkPerson liga a un usuario con una persona del espacio que está en uso y no tiene
// usuario: el caso de quien ya aparecía como persona antes de tener cuenta.
func linkPerson(ctx context.Context, tx pgx.Tx, access Access, personID string, userID string) error {
	invalid := func(message string) error {
		return &platform.ValidationError{Fields: map[string]string{"person_id": message}}
	}
	person, err := findPerson(ctx, tx, access.Space.ID, personID, true)
	if errors.Is(err, platform.ErrNotFound) {
		return invalid("Esa persona no existe en este espacio.")
	}
	if err != nil {
		return err
	}
	if person.ArchivedAt != nil {
		return invalid("Esa persona está archivada.")
	}
	if person.UserID != "" {
		return invalid("Esa persona ya está ligada a otro usuario.")
	}
	const link = `
		UPDATE people
		SET user_id = $2
		WHERE id = $1`
	if _, err := tx.Exec(ctx, link, person.ID, userID); err != nil {
		return fmt.Errorf("espacios: no se pudo ligar a la persona con el usuario: %w", err)
	}
	return record(ctx, tx, access, audit.ActionPersonUpdated, audit.EntityPerson, person.ID,
		map[string]any{"user_id": nil},
		map[string]any{"user_id": userID},
	)
}

// RemoveMember le quita a un usuario su rol en el espacio: deja de verlo. Su persona se
// queda, porque lo que ya tiene atribuido sigue siendo suyo. A un Titular solo lo quita el
// titular del cliente.
func (service *Service) RemoveMember(ctx context.Context, caller platform.Caller, spaceID string, userID string) error {
	err := service.inSpaceLocked(ctx, caller, spaceID, ActionManageMembers, func(tx pgx.Tx, access Access) error {
		current, err := findMember(ctx, tx, access.Space.ID, userID)
		if err != nil {
			return err
		}
		if current.IsClientOwner {
			return &platform.ConflictError{Message: "El titular del cliente es Titular de todos sus espacios: no se puede quitar."}
		}
		if current.Role == "" {
			return platform.ErrNotFound
		}
		if current.Role == RoleOwner && !caller.Identity.IsClientOwner {
			return ErrOwnerRoleReserved
		}
		const remove = `
			DELETE FROM space_members
			WHERE space_id = $1
			  AND user_id = $2`
		tag, err := tx.Exec(ctx, remove, access.Space.ID, current.UserID)
		if err != nil {
			return fmt.Errorf("espacios: no se pudo quitar al miembro: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrOwnerRoleReserved
		}
		return record(ctx, tx, access, audit.ActionMemberRemoved, audit.EntityMember, current.UserID,
			map[string]any{"role": string(current.Role)},
			nil,
		)
	})
	return err
}

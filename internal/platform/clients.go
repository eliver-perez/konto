package platform

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/notify"
)

// Client es un cliente como lo ve el superadministrador en el panel.
type Client struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Status        string    `json:"status"`
	MaxExtraUsers int       `json:"max_extra_users"`
	Require2FA    bool      `json:"require_2fa"`
	Timezone      string    `json:"timezone"`
	CreatedAt     time.Time `json:"created_at"`
	// Datos del titular. Vacíos si el cliente todavía no tiene (no debería pasar).
	OwnerID     string `json:"owner_id"`
	OwnerName   string `json:"owner_name"`
	OwnerEmail  string `json:"owner_email"`
	OwnerStatus string `json:"owner_status"`
	// UserCount es el número de usuarios del cliente, contando al titular.
	UserCount int `json:"user_count"`
}

// ClientFilter son los filtros de la lista de clientes.
type ClientFilter struct {
	// Search busca en el nombre del cliente y en el nombre y el correo de su titular.
	Search string
	// Status filtra por estado: ClientActive o ClientSuspended. Vacío no filtra.
	Status string
	// Cursor es el NextCursor de la página anterior.
	Cursor string
	// Limit es el tamaño de página. Cero usa el tamaño por omisión.
	Limit int
}

// ClientPage es una página de clientes, en orden alfabético.
type ClientPage struct {
	Items      []Client `json:"items"`
	NextCursor string   `json:"next_cursor"`
}

// ClientDetail es un cliente con sus usuarios.
type ClientDetail struct {
	Client Client `json:"client"`
	Users  []User `json:"users"`
}

// ClientInput son los datos para dar de alta un cliente con su titular.
type ClientInput struct {
	// Name es el nombre del cliente, por ejemplo «Familia Pérez».
	Name string
	// OwnerName y OwnerEmail son los datos del titular, que recibe la invitación.
	OwnerName  string
	OwnerEmail string
	// MaxExtraUsers es el límite de usuarios adicionales. Nil usa DefaultMaxExtraUsers.
	MaxExtraUsers *int
	// Timezone es la zona horaria del cliente. Vacía usa DefaultTimezone.
	Timezone string
}

// ClientUpdate son los cambios a un cliente. Un campo en nil no se modifica.
type ClientUpdate struct {
	Name          *string
	MaxExtraUsers *int
	Timezone      *string
}

// clientColumns es la lista de columnas de las consultas de cliente. Va con clientFrom.
const clientColumns = `
	c.id,
	c.name,
	c.status,
	c.max_extra_users,
	c.require_2fa,
	c.timezone,
	c.created_at,
	coalesce(o.id::text, ''),
	coalesce(o.name, ''),
	coalesce(o.email, ''),
	coalesce(o.status, ''),
	(
		SELECT count(*)
		FROM users m
		WHERE m.client_id = c.id
	)`

// clientFrom es el origen de las consultas de cliente: el cliente con su titular.
const clientFrom = `
	FROM clients c
	LEFT JOIN users o
		ON o.client_id = c.id AND o.is_client_owner`

// scanClient lee una fila con las columnas de clientColumns.
func scanClient(row pgx.Row, extra ...any) (Client, error) {
	var client Client
	destinations := []any{
		&client.ID,
		&client.Name,
		&client.Status,
		&client.MaxExtraUsers,
		&client.Require2FA,
		&client.Timezone,
		&client.CreatedAt,
		&client.OwnerID,
		&client.OwnerName,
		&client.OwnerEmail,
		&client.OwnerStatus,
		&client.UserCount,
	}
	err := row.Scan(append(destinations, extra...)...)
	return client, err
}

// ListClients devuelve una página de clientes en orden alfabético.
func (service *Service) ListClients(ctx context.Context, filter ClientFilter) (ClientPage, error) {
	after, err := decodeCursor(filter.Cursor)
	if err != nil {
		return ClientPage{}, err
	}
	limit := pageSize(filter.Limit)
	page := ClientPage{Items: []Client{}}

	err = service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		page.Items, page.NextCursor = page.Items[:0], ""
		// El nombre en minúsculas es único, así que sirve de llave de orden y de cursor.
		query := "SELECT" + clientColumns + `,
				lower(c.name)` + clientFrom + `
			WHERE (
					$1 = ''
					OR c.name ILIKE $1
					OR o.name ILIKE $1
					OR o.email ILIKE $1
			  )
			  AND ($2 = '' OR c.status = $2)
			  AND ($3 = '' OR lower(c.name) > $3)
			ORDER BY lower(c.name)
			LIMIT $4`
		rows, err := tx.Query(ctx, query, likePattern(filter.Search), filter.Status, after, limit+1)
		if err != nil {
			return fmt.Errorf("plataforma: no se pudieron consultar los clientes: %w", err)
		}
		defer rows.Close()

		var keys []string
		for rows.Next() {
			var key string
			client, err := scanClient(rows, &key)
			if err != nil {
				return fmt.Errorf("plataforma: no se pudo leer un cliente: %w", err)
			}
			page.Items = append(page.Items, client)
			keys = append(keys, key)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("plataforma: no se pudo leer la lista de clientes: %w", err)
		}
		// Se pidió una fila de más para saber si hay página siguiente.
		if len(page.Items) > limit {
			page.Items = page.Items[:limit]
			page.NextCursor = encodeCursor(keys[limit-1])
		}
		return nil
	})
	if err != nil {
		return ClientPage{}, err
	}
	return page, nil
}

// findClient lee un cliente por su identificador. lock bloquea su fila hasta el final de la
// transacción, para que dos cambios simultáneos se atiendan uno tras otro.
func findClient(ctx context.Context, tx pgx.Tx, id string, lock bool) (Client, error) {
	if !db.IsUUID(id) {
		return Client{}, ErrNotFound
	}
	query := "SELECT" + clientColumns + clientFrom + `
		WHERE c.id = $1`
	if lock {
		query += `
		FOR UPDATE OF c`
	}
	client, err := scanClient(tx.QueryRow(ctx, query, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Client{}, ErrNotFound
	}
	if err != nil {
		return Client{}, fmt.Errorf("plataforma: no se pudo leer el cliente: %w", err)
	}
	return client, nil
}

// GetClient devuelve un cliente con todos sus usuarios (primero el titular).
func (service *Service) GetClient(ctx context.Context, id string) (ClientDetail, error) {
	now := service.now()
	var detail ClientDetail
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		client, err := findClient(ctx, tx, id, false)
		if err != nil {
			return err
		}
		users, err := clientUsers(ctx, tx, client.ID, now)
		if err != nil {
			return err
		}
		detail = ClientDetail{Client: client, Users: users}
		return nil
	})
	if err != nil {
		return ClientDetail{}, err
	}
	return detail, nil
}

// CreateClient da de alta un cliente con su titular y le manda al titular su invitación.
//
// Si el correo del titular es el de un superadministrador que todavía no pertenece a ningún
// cliente, no se crea otro usuario: ese superadministrador pasa a ser el titular (sección
// 6.1: el propietario de Konto es superadministrador y titular de su propio cliente con el
// mismo usuario). Cualquier otro correo ya registrado se rechaza.
func (service *Service) CreateClient(ctx context.Context, actor Actor, input ClientInput) (Client, error) {
	problems := fieldErrors{}
	name, ok := cleanName(input.Name)
	if !ok {
		problems.add("name", fmt.Sprintf("Escribe el nombre del cliente (máximo %d caracteres).", MaxNameLength))
	}
	ownerName, ok := cleanName(input.OwnerName)
	if !ok {
		problems.add("owner_name", fmt.Sprintf("Escribe el nombre del titular (máximo %d caracteres).", MaxNameLength))
	}
	ownerEmail, ok := cleanEmail(input.OwnerEmail)
	if !ok {
		problems.add("owner_email", "Escribe un correo válido.")
	}
	maxExtraUsers := DefaultMaxExtraUsers
	if input.MaxExtraUsers != nil {
		maxExtraUsers = *input.MaxExtraUsers
	}
	if maxExtraUsers < 0 || maxExtraUsers > MaxExtraUsersLimit {
		problems.add("max_extra_users", fmt.Sprintf("El límite de usuarios adicionales va de 0 a %d.", MaxExtraUsersLimit))
	}
	timezone := input.Timezone
	if timezone == "" {
		timezone = DefaultTimezone
	}
	if !validTimezone(timezone) {
		problems.add("timezone", "La zona horaria no es válida.")
	}
	if err := problems.err(); err != nil {
		return Client{}, err
	}

	var created Client
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		const nameTaken = `
			SELECT EXISTS (
				SELECT 1
				FROM clients
				WHERE lower(name) = lower($1)
			)`
		var taken bool
		if err := tx.QueryRow(ctx, nameTaken, name).Scan(&taken); err != nil {
			return fmt.Errorf("plataforma: no se pudo revisar el nombre del cliente: %w", err)
		}
		if taken {
			return &ValidationError{Fields: map[string]string{"name": "Ya existe un cliente con ese nombre."}}
		}

		const findOwner = `
			SELECT
				id,
				is_superadmin,
				client_id IS NOT NULL
			FROM users
			WHERE email = $1
			FOR UPDATE`
		var (
			existingID   string
			isSuperadmin bool
			hasClient    bool
		)
		err := tx.QueryRow(ctx, findOwner, ownerEmail).Scan(&existingID, &isSuperadmin, &hasClient)
		ownerExists := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("plataforma: no se pudo revisar el correo del titular: %w", err)
		}
		if ownerExists && (!isSuperadmin || hasClient) {
			return &ValidationError{Fields: map[string]string{"owner_email": "Ya existe un usuario con ese correo."}}
		}

		const insertClient = `
			INSERT INTO clients (
				name,
				max_extra_users,
				timezone
			)
			VALUES ($1, $2, $3)
			RETURNING id`
		var clientID string
		if err := tx.QueryRow(ctx, insertClient, name, maxExtraUsers, timezone).Scan(&clientID); err != nil {
			return fmt.Errorf("plataforma: no se pudo crear el cliente: %w", err)
		}
		err = audit.Record(ctx, tx, audit.Entry{
			ClientID: clientID,
			UserID:   actor.UserID,
			Action:   audit.ActionClientCreated,
			Entity:   audit.EntityClient,
			EntityID: clientID,
			After: map[string]any{
				"name":            name,
				"max_extra_users": maxExtraUsers,
				"timezone":        timezone,
				"owner_email":     ownerEmail,
			},
			IP: actor.IP,
		})
		if err != nil {
			return err
		}

		if ownerExists {
			// El superadministrador sin cliente pasa a ser el titular. Conserva su nombre, su
			// contraseña y su verificación en dos pasos: no necesita invitación.
			const attach = `
				UPDATE users
				SET
					client_id = $2,
					is_client_owner = true
				WHERE id = $1`
			if _, err := tx.Exec(ctx, attach, existingID, clientID); err != nil {
				return fmt.Errorf("plataforma: no se pudo asignar el titular: %w", err)
			}
		} else {
			if err := service.inviteOwner(ctx, tx, actor, clientID, name, ownerName, ownerEmail, timezone); err != nil {
				return err
			}
		}

		created, err = findClient(ctx, tx, clientID, false)
		return err
	})
	if db.IsUniqueViolation(err, "clients_name_unique") {
		return Client{}, &ValidationError{Fields: map[string]string{"name": "Ya existe un cliente con ese nombre."}}
	}
	if db.IsUniqueViolation(err, "users_email_unique") {
		return Client{}, &ValidationError{Fields: map[string]string{"owner_email": "Ya existe un usuario con ese correo."}}
	}
	if err != nil {
		return Client{}, err
	}
	return created, nil
}

// inviteOwner crea al titular de un cliente nuevo como usuario invitado, genera su enlace de
// invitación y encola el correo.
func (service *Service) inviteOwner(ctx context.Context, tx pgx.Tx, actor Actor, clientID string, clientName string, ownerName string, ownerEmail string, timezone string) error {
	const insertOwner = `
		INSERT INTO users (
			client_id,
			email,
			name,
			is_client_owner,
			status
		)
		VALUES ($1, $2, $3, true, 'invited')
		RETURNING id`
	var ownerID string
	if err := tx.QueryRow(ctx, insertOwner, clientID, ownerEmail, ownerName).Scan(&ownerID); err != nil {
		return fmt.Errorf("plataforma: no se pudo crear al titular: %w", err)
	}
	link, _, err := service.access.IssueInvitationTx(ctx, tx, ownerID)
	if err != nil {
		return err
	}
	err = audit.Record(ctx, tx, audit.Entry{
		ClientID: clientID,
		UserID:   actor.UserID,
		Action:   audit.ActionUserInvited,
		Entity:   audit.EntityUser,
		EntityID: ownerID,
		After:    map[string]any{"email": ownerEmail, "name": ownerName, "is_client_owner": true},
		IP:       actor.IP,
	})
	if err != nil {
		return err
	}
	recipient := notify.Recipient{Email: ownerEmail, Name: ownerName, Timezone: timezone}
	return service.mail.Enqueue(ctx, tx, notify.Invitation(recipient, link, auth.InvitationLifetime, clientName))
}

// UpdateClient cambia el nombre, el límite de usuarios adicionales o la zona horaria de un
// cliente. Solo se modifican los campos que vienen en la entrada; en la bitácora queda el
// antes y el después de los que cambiaron.
func (service *Service) UpdateClient(ctx context.Context, actor Actor, id string, update ClientUpdate) (Client, error) {
	var updated Client
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		current, err := findClient(ctx, tx, id, true)
		if err != nil {
			return err
		}
		problems := fieldErrors{}
		before, after := map[string]any{}, map[string]any{}
		name, maxExtraUsers, timezone := current.Name, current.MaxExtraUsers, current.Timezone

		if update.Name != nil {
			cleaned, ok := cleanName(*update.Name)
			switch {
			case !ok:
				problems.add("name", fmt.Sprintf("Escribe el nombre del cliente (máximo %d caracteres).", MaxNameLength))
			case cleaned != current.Name:
				const nameTaken = `
					SELECT EXISTS (
						SELECT 1
						FROM clients
						WHERE lower(name) = lower($1)
						  AND id <> $2
					)`
				var taken bool
				if err := tx.QueryRow(ctx, nameTaken, cleaned, current.ID).Scan(&taken); err != nil {
					return fmt.Errorf("plataforma: no se pudo revisar el nombre del cliente: %w", err)
				}
				if taken {
					problems.add("name", "Ya existe un cliente con ese nombre.")
				} else {
					name = cleaned
					before["name"], after["name"] = current.Name, cleaned
				}
			}
		}

		if update.MaxExtraUsers != nil && *update.MaxExtraUsers != current.MaxExtraUsers {
			requested := *update.MaxExtraUsers
			// Los usuarios adicionales que ya tiene el cliente (sin el titular ni los
			// desactivados) no pueden quedar por encima del límite nuevo.
			const extraUsers = `
				SELECT count(*)
				FROM users
				WHERE client_id = $1
				  AND NOT is_client_owner
				  AND status <> 'disabled'`
			var inUse int
			if err := tx.QueryRow(ctx, extraUsers, current.ID).Scan(&inUse); err != nil {
				return fmt.Errorf("plataforma: no se pudieron contar los usuarios del cliente: %w", err)
			}
			switch {
			case requested < 0 || requested > MaxExtraUsersLimit:
				problems.add("max_extra_users", fmt.Sprintf("El límite de usuarios adicionales va de 0 a %d.", MaxExtraUsersLimit))
			case requested < inUse:
				problems.add("max_extra_users", fmt.Sprintf("El cliente ya tiene %d usuarios adicionales: el límite no puede ser menor.", inUse))
			default:
				maxExtraUsers = requested
				before["max_extra_users"], after["max_extra_users"] = current.MaxExtraUsers, requested
			}
		}

		if update.Timezone != nil && *update.Timezone != current.Timezone {
			if !validTimezone(*update.Timezone) {
				problems.add("timezone", "La zona horaria no es válida.")
			} else {
				timezone = *update.Timezone
				before["timezone"], after["timezone"] = current.Timezone, timezone
			}
		}

		if err := problems.err(); err != nil {
			return err
		}
		if len(after) == 0 {
			updated = current
			return nil
		}

		const save = `
			UPDATE clients
			SET
				name = $2,
				max_extra_users = $3,
				timezone = $4
			WHERE id = $1`
		if _, err := tx.Exec(ctx, save, current.ID, name, maxExtraUsers, timezone); err != nil {
			return fmt.Errorf("plataforma: no se pudo guardar el cliente: %w", err)
		}
		err = audit.Record(ctx, tx, audit.Entry{
			ClientID: current.ID,
			UserID:   actor.UserID,
			Action:   audit.ActionClientUpdated,
			Entity:   audit.EntityClient,
			EntityID: current.ID,
			Before:   before,
			After:    after,
			IP:       actor.IP,
		})
		if err != nil {
			return err
		}
		updated, err = findClient(ctx, tx, current.ID, false)
		return err
	})
	if db.IsUniqueViolation(err, "clients_name_unique") {
		return Client{}, &ValidationError{Fields: map[string]string{"name": "Ya existe un cliente con ese nombre."}}
	}
	if err != nil {
		return Client{}, err
	}
	return updated, nil
}

// SuspendClient suspende un cliente: sus usuarios dejan de poder entrar, se cierran sus
// sesiones y se olvidan sus dispositivos recordados. Los datos no se tocan. Los
// superadministradores que pertenezcan al cliente siguen entrando.
func (service *Service) SuspendClient(ctx context.Context, actor Actor, id string) (Client, error) {
	return service.setClientStatus(ctx, actor, id, ClientSuspended)
}

// ReactivateClient reactiva un cliente suspendido: sus usuarios pueden entrar de nuevo.
func (service *Service) ReactivateClient(ctx context.Context, actor Actor, id string) (Client, error) {
	return service.setClientStatus(ctx, actor, id, ClientActive)
}

// setClientStatus cambia el estado de un cliente y lo deja en la bitácora.
func (service *Service) setClientStatus(ctx context.Context, actor Actor, id string, status string) (Client, error) {
	now := service.now()
	var updated Client
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		current, err := findClient(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if current.Status == status {
			if status == ClientSuspended {
				return &ConflictError{Message: "El cliente ya está suspendido."}
			}
			return &ConflictError{Message: "El cliente ya está activo."}
		}

		const save = `
			UPDATE clients
			SET status = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, save, current.ID, status); err != nil {
			return fmt.Errorf("plataforma: no se pudo cambiar el estado del cliente: %w", err)
		}

		action := audit.ActionClientReactivated
		after := map[string]any{"status": status}
		if status == ClientSuspended {
			action = audit.ActionClientSuspended
			closed, err := auth.RevokeClientSessionsTx(ctx, tx, current.ID, now)
			if err != nil {
				return err
			}
			if _, err := auth.ForgetClientTrustedDevicesTx(ctx, tx, current.ID); err != nil {
				return err
			}
			after["sessions_closed"] = closed
		}
		err = audit.Record(ctx, tx, audit.Entry{
			ClientID: current.ID,
			UserID:   actor.UserID,
			Action:   action,
			Entity:   audit.EntityClient,
			EntityID: current.ID,
			Before:   map[string]any{"status": current.Status},
			After:    after,
			IP:       actor.IP,
		})
		if err != nil {
			return err
		}
		updated, err = findClient(ctx, tx, current.ID, false)
		return err
	})
	if err != nil {
		return Client{}, err
	}
	return updated, nil
}

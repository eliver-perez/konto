package platform

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/notify"
)

// Este archivo tiene las operaciones que se hacen por consola («konto admin»), con la
// conexión del rol dueño. Son las únicas que pueden crear superadministradores: el rol de la
// aplicación no tiene permiso para escribir users.is_superadmin, así que ni una falla en la
// API puede convertir a un usuario en superadministrador.

// SuperadminInput son los datos para dar de alta un superadministrador por consola.
type SuperadminInput struct {
	// Email y Name son el correo y el nombre del superadministrador.
	Email string
	Name  string
	// Operator es el usuario del sistema que corre el comando. Queda en la bitácora.
	Operator string
	// PublicURL es la dirección pública de Konto, para armar el enlace de invitación.
	PublicURL string
	// Now es la hora de la operación.
	Now time.Time
}

// SuperadminResult es el resultado de dar de alta un superadministrador.
type SuperadminResult struct {
	UserID string
	Email  string
	Name   string
	// Link es el enlace de invitación de un solo uso, y Expires su vencimiento.
	Link    string
	Expires time.Time
	// Reissued indica que el superadministrador ya existía sin haber aceptado su invitación:
	// no se creó nada, solo se generó un enlace nuevo (el anterior deja de valer).
	Reissued bool
}

// CreateSuperadmin da de alta un superadministrador y devuelve su enlace de invitación, con
// el que define su contraseña. El usuario se crea sin cliente: al dar de alta su propio
// cliente en el panel, con este mismo correo como titular, queda ligado a él.
//
// Si el correo ya es de un superadministrador que no ha aceptado su invitación, genera un
// enlace nuevo (sirve cuando el primero venció). En cualquier otro caso de correo ya
// registrado devuelve un ConflictError.
//
// tx debe ser una transacción de la conexión del rol dueño.
func CreateSuperadmin(ctx context.Context, tx pgx.Tx, input SuperadminInput) (SuperadminResult, error) {
	problems := fieldErrors{}
	email, ok := cleanEmail(input.Email)
	if !ok {
		problems.add("email", "El correo no es válido.")
	}
	name, ok := cleanName(input.Name)
	if !ok {
		problems.add("name", fmt.Sprintf("Falta el nombre (máximo %d caracteres).", MaxNameLength))
	}
	if err := problems.err(); err != nil {
		return SuperadminResult{}, err
	}

	const find = `
		SELECT
			id,
			name,
			is_superadmin,
			status
		FROM users
		WHERE email = $1
		FOR UPDATE`
	var (
		userID       string
		existingName string
		isSuperadmin bool
		status       string
		reissued     bool
	)
	err := tx.QueryRow(ctx, find, email).Scan(&userID, &existingName, &isSuperadmin, &status)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		const insert = `
			INSERT INTO users (
				email,
				name,
				is_superadmin,
				status
			)
			VALUES ($1, $2, true, 'invited')
			RETURNING id`
		if err := tx.QueryRow(ctx, insert, email, name).Scan(&userID); err != nil {
			return SuperadminResult{}, fmt.Errorf("plataforma: no se pudo crear al superadministrador: %w", err)
		}
		err = audit.Record(ctx, tx, audit.Entry{
			Action:   audit.ActionSuperadminCreated,
			Entity:   audit.EntityUser,
			EntityID: userID,
			After:    map[string]any{"email": email, "name": name, "operator": input.Operator, "via": "console"},
		})
		if err != nil {
			return SuperadminResult{}, err
		}
	case err != nil:
		return SuperadminResult{}, fmt.Errorf("plataforma: no se pudo buscar el correo: %w", err)
	case !isSuperadmin:
		return SuperadminResult{}, &ConflictError{Message: "Ya existe un usuario con ese correo y no es superadministrador."}
	case status != auth.StatusInvited:
		return SuperadminResult{}, &ConflictError{
			Message: "Ese superadministrador ya definió su contraseña. Si la olvidó, puede restablecerla desde «¿Olvidaste tu contraseña?» en la pantalla de inicio de sesión.",
		}
	default:
		name, reissued = existingName, true
		err = audit.Record(ctx, tx, audit.Entry{
			Action:   audit.ActionSuperadminLinkReissue,
			Entity:   audit.EntityUser,
			EntityID: userID,
			After:    map[string]any{"operator": input.Operator, "via": "console"},
		})
		if err != nil {
			return SuperadminResult{}, err
		}
	}

	link, expires, err := auth.IssueInvitation(ctx, tx, userID, input.PublicURL, input.Now)
	if err != nil {
		return SuperadminResult{}, err
	}
	return SuperadminResult{
		UserID:   userID,
		Email:    email,
		Name:     name,
		Link:     link,
		Expires:  expires,
		Reissued: reissued,
	}, nil
}

// ResetTwoFactorByEmail quita, por consola, la verificación en dos pasos de un usuario:
// cierra sus sesiones, olvida sus dispositivos, lo deja en la bitácora y le avisa por
// correo. Es la salida para un superadministrador que perdió su teléfono y sus códigos de
// recuperación (desde el panel nadie puede hacerlo sobre su propia cuenta).
//
// tx debe ser una transacción de la conexión del rol dueño, y mail la cola en la que se deja
// el aviso. Devuelve ErrNotFound si no hay usuario con ese correo y un ConflictError si no
// tiene la verificación activa.
func ResetTwoFactorByEmail(ctx context.Context, tx pgx.Tx, mail *notify.Queue, email string, operator string, now time.Time) (User, error) {
	email, ok := cleanEmail(email)
	if !ok {
		return User{}, &ValidationError{Fields: map[string]string{"email": "El correo no es válido."}}
	}
	const find = `
		SELECT id
		FROM users
		WHERE email = $1`
	var userID string
	err := tx.QueryRow(ctx, find, email).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("plataforma: no se pudo buscar el correo: %w", err)
	}
	user, err := findUser(ctx, tx, userID, now, true)
	if err != nil {
		return User{}, err
	}
	if !user.TwoFactorEnabled {
		return User{}, &ConflictError{Message: "El usuario no tiene activa la verificación en dos pasos."}
	}

	if err := auth.ResetTwoFactorTx(ctx, tx, user.ID, now); err != nil {
		return User{}, err
	}
	err = audit.Record(ctx, tx, audit.Entry{
		ClientID: user.ClientID,
		Action:   audit.ActionUserTwoFactorReset,
		Entity:   audit.EntityUser,
		EntityID: user.ID,
		After:    map[string]any{"operator": operator, "via": "console"},
	})
	if err != nil {
		return User{}, err
	}
	target, err := recipient(ctx, tx, user)
	if err != nil {
		return User{}, err
	}
	if err := mail.Enqueue(ctx, tx, notify.TwoFactorReset(target, now)); err != nil {
		return User{}, err
	}
	return findUser(ctx, tx, user.ID, now, false)
}

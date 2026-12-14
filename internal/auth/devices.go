package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
)

// TrustedDevice es un dispositivo recordado recién creado: lo que hay que entregarle al navegador.
type TrustedDevice struct {
	// Token es el valor de la cookie konto_trusted. En la base solo queda su hash.
	Token string
	// Expires es el momento en que el dispositivo deja de estar recordado.
	Expires time.Time
}

// TrustedDeviceInfo es un dispositivo recordado como se le muestra al usuario en Mi cuenta.
type TrustedDeviceInfo struct {
	ID         string    `json:"id"`
	Label      string    `json:"label"`
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	// Current marca el dispositivo desde el que se está consultando.
	Current bool `json:"current"`
}

// createTrustedDevice recuerda el navegador actual por 90 días: mientras el registro valga,
// en ese navegador no se pide el código de dos pasos.
func createTrustedDevice(ctx context.Context, tx pgx.Tx, userID string, info RequestInfo, now time.Time) (TrustedDevice, error) {
	token, hash := newToken()
	expires := now.Add(TrustedDeviceLifetime)
	const insert = `
		INSERT INTO trusted_devices (
			user_id,
			token_hash,
			label,
			created_at,
			expires_at,
			last_used_at
		)
		VALUES ($1, $2, $3, $4, $5, $4)`
	if _, err := tx.Exec(ctx, insert, userID, hash, DeviceLabel(info.UserAgent), now, expires); err != nil {
		return TrustedDevice{}, fmt.Errorf("acceso: no se pudo recordar el dispositivo: %w", err)
	}
	return TrustedDevice{Token: token, Expires: expires}, nil
}

// useTrustedDevice dice si la cookie konto_trusted corresponde a un dispositivo recordado
// vigente de ese usuario y, si es así, anota su uso.
func useTrustedDevice(ctx context.Context, tx pgx.Tx, userID string, token string, now time.Time) (bool, error) {
	if !validTokenFormat(token) {
		return false, nil
	}
	const update = `
		UPDATE trusted_devices
		SET last_used_at = $4
		WHERE user_id = $1
		  AND token_hash = $2
		  AND expires_at > $3`
	tag, err := tx.Exec(ctx, update, userID, hashToken(token), now, now)
	if err != nil {
		return false, fmt.Errorf("acceso: no se pudo revisar el dispositivo recordado: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// forgetTrustedDevices olvida todos los dispositivos recordados de un usuario. Pasa al
// cambiar o restablecer la contraseña, al desactivar o restablecer la verificación en dos
// pasos y al revocar el acceso (sección 5.4).
func forgetTrustedDevices(ctx context.Context, tx pgx.Tx, userID string) error {
	const remove = `
		DELETE FROM trusted_devices
		WHERE user_id = $1`
	if _, err := tx.Exec(ctx, remove, userID); err != nil {
		return fmt.Errorf("acceso: no se pudieron olvidar los dispositivos recordados: %w", err)
	}
	return nil
}

// ForgetTrustedDevicesTx olvida los dispositivos recordados de un usuario dentro de una
// transacción ajena. Lo usa el panel del superadministrador.
func ForgetTrustedDevicesTx(ctx context.Context, tx pgx.Tx, userID string) error {
	return forgetTrustedDevices(ctx, tx, userID)
}

// ForgetClientTrustedDevicesTx olvida los dispositivos recordados de todos los usuarios de un
// cliente, dentro de una transacción ajena. Lo usa el panel al suspender un cliente: es una
// forma de revocar el acceso (sección 5.4), así que al reactivarlo el primer inicio de sesión
// vuelve a pedir el código. Igual que con las sesiones, no toca a los superadministradores
// que pertenezcan a ese cliente. Devuelve cuántos olvidó.
func ForgetClientTrustedDevicesTx(ctx context.Context, tx pgx.Tx, clientID string) (int, error) {
	const remove = `
		DELETE FROM trusted_devices d
		USING users u
		WHERE u.id = d.user_id
		  AND u.client_id = $1
		  AND NOT u.is_superadmin`
	tag, err := tx.Exec(ctx, remove, clientID)
	if err != nil {
		return 0, fmt.Errorf("acceso: no se pudieron olvidar los dispositivos recordados del cliente: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// ListTrustedDevices devuelve los dispositivos recordados vigentes del usuario. currentToken
// es el valor de la cookie konto_trusted de la petición, para marcar el dispositivo actual.
func (service *Service) ListTrustedDevices(ctx context.Context, identity Identity, currentToken string) ([]TrustedDeviceInfo, error) {
	now := service.now()
	var currentHash []byte
	if validTokenFormat(currentToken) {
		currentHash = hashToken(currentToken)
	}
	devices := []TrustedDeviceInfo{}
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		const query = `
			SELECT
				id,
				label,
				created_at,
				last_used_at,
				expires_at,
				token_hash = $3 AS is_current
			FROM trusted_devices
			WHERE user_id = $1
			  AND expires_at > $2
			ORDER BY last_used_at DESC, id`
		rows, err := tx.Query(ctx, query, identity.UserID, now, currentHash)
		if err != nil {
			return fmt.Errorf("acceso: no se pudieron consultar los dispositivos recordados: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var device TrustedDeviceInfo
			var current *bool
			err := rows.Scan(
				&device.ID,
				&device.Label,
				&device.CreatedAt,
				&device.LastUsedAt,
				&device.ExpiresAt,
				&current,
			)
			if err != nil {
				return fmt.Errorf("acceso: no se pudo leer un dispositivo recordado: %w", err)
			}
			device.Current = current != nil && *current
			devices = append(devices, device)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return devices, nil
}

// DeleteTrustedDevice olvida uno de los dispositivos recordados del usuario. Devuelve
// ErrNotFound si no existe o no es suyo.
func (service *Service) DeleteTrustedDevice(ctx context.Context, identity Identity, deviceID string, info RequestInfo) error {
	if !db.IsUUID(deviceID) {
		return ErrNotFound
	}
	return service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		const remove = `
			DELETE FROM trusted_devices
			WHERE id = $1
			  AND user_id = $2
			RETURNING label`
		var label string
		err := tx.QueryRow(ctx, remove, deviceID, identity.UserID).Scan(&label)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("acceso: no se pudo olvidar el dispositivo recordado: %w", err)
		}
		return audit.Record(ctx, tx, audit.Entry{
			ClientID: identity.ClientID,
			UserID:   identity.UserID,
			Action:   audit.ActionTrustedDeviceRemoved,
			Entity:   audit.EntityUser,
			EntityID: identity.UserID,
			Before:   map[string]any{"device": label},
			IP:       info.IP,
		})
	})
}

// registerKnownDevice anota que el usuario inició sesión desde este navegador, identificado
// por la cookie konto_device. Devuelve:
//
//   - token: el valor nuevo de la cookie si el navegador no traía una válida (vacío si ya la tenía);
//   - isNew: si es la primera vez que este usuario entra desde este navegador.
//
// Esto solo sirve para el aviso de «inicio de sesión desde un dispositivo nuevo»: la cookie
// no da ningún acceso.
func registerKnownDevice(ctx context.Context, tx pgx.Tx, userID string, info RequestInfo, now time.Time) (token string, isNew bool, err error) {
	current := info.DeviceToken
	if !validTokenFormat(current) {
		token, _ = newToken()
		current = token
	}
	hash := hashToken(current)

	const touch = `
		UPDATE known_devices
		SET last_seen_at = $3
		WHERE user_id = $1
		  AND token_hash = $2`
	tag, err := tx.Exec(ctx, touch, userID, hash, now)
	if err != nil {
		return "", false, fmt.Errorf("acceso: no se pudo revisar el dispositivo: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return token, false, nil
	}

	const insert = `
		INSERT INTO known_devices (
			user_id,
			token_hash,
			label,
			created_at,
			last_seen_at
		)
		VALUES ($1, $2, $3, $4, $4)`
	if _, err := tx.Exec(ctx, insert, userID, hash, DeviceLabel(info.UserAgent), now); err != nil {
		return "", false, fmt.Errorf("acceso: no se pudo anotar el dispositivo: %w", err)
	}
	return token, true, nil
}

package auth

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/notify"
)

// userRecord es un usuario como lo necesita el acceso, con los datos de su cliente.
type userRecord struct {
	ID            string
	ClientID      string
	Email         string
	Name          string
	PasswordHash  string
	IsSuperadmin  bool
	IsClientOwner bool
	Status        string
	// TOTPSecret y TOTPPending son los secretos cifrados (en uso y en activación).
	TOTPSecret     []byte
	TOTPPending    []byte
	TOTPEnabled    bool
	TOTPLastStep   int64
	FailedAttempts int
	LockedUntil    *time.Time
	LastLoginAt    *time.Time
	// Datos del cliente. Vacíos si el usuario no tiene cliente.
	ClientName       string
	ClientStatus     string
	ClientRequire2FA bool
	ClientTimezone   string
}

// userColumns es la lista de columnas de las consultas de usuario. Va con el JOIN de userFrom.
const userColumns = `
	u.id,
	coalesce(u.client_id::text, ''),
	u.email,
	u.name,
	coalesce(u.password_hash, ''),
	u.is_superadmin,
	u.is_client_owner,
	u.status,
	u.totp_secret_enc,
	u.totp_pending_enc,
	u.totp_enabled,
	coalesce(u.totp_last_step, 0),
	u.failed_attempts,
	u.locked_until,
	u.last_login_at,
	coalesce(c.name, ''),
	coalesce(c.status, ''),
	coalesce(c.require_2fa, false),
	coalesce(c.timezone, '')`

// userFrom es el origen de las consultas de usuario: el usuario con su cliente, si tiene.
const userFrom = `
	FROM users u
	LEFT JOIN clients c
		ON c.id = u.client_id`

// scanUser lee una fila con las columnas de userColumns.
func scanUser(row pgx.Row) (*userRecord, error) {
	var user userRecord
	err := row.Scan(
		&user.ID,
		&user.ClientID,
		&user.Email,
		&user.Name,
		&user.PasswordHash,
		&user.IsSuperadmin,
		&user.IsClientOwner,
		&user.Status,
		&user.TOTPSecret,
		&user.TOTPPending,
		&user.TOTPEnabled,
		&user.TOTPLastStep,
		&user.FailedAttempts,
		&user.LockedUntil,
		&user.LastLoginAt,
		&user.ClientName,
		&user.ClientStatus,
		&user.ClientRequire2FA,
		&user.ClientTimezone,
	)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// lockUserByEmail busca a un usuario por su correo y bloquea su fila hasta el final de la
// transacción. El bloqueo hace que dos intentos de acceso simultáneos a la misma cuenta se
// atiendan uno tras otro, de modo que el contador de intentos fallidos no se puede burlar
// con peticiones en paralelo. Devuelve nil si el correo no existe.
func lockUserByEmail(ctx context.Context, tx pgx.Tx, email string) (*userRecord, error) {
	query := "SELECT" + userColumns + userFrom + `
		WHERE u.email = $1
		FOR UPDATE OF u`
	user, err := scanUser(tx.QueryRow(ctx, query, email))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("acceso: no se pudo buscar al usuario: %w", err)
	}
	return user, nil
}

// lockUserByID busca a un usuario por su identificador y bloquea su fila hasta el final de
// la transacción. Devuelve nil si no existe.
func lockUserByID(ctx context.Context, tx pgx.Tx, id string) (*userRecord, error) {
	query := "SELECT" + userColumns + userFrom + `
		WHERE u.id = $1
		FOR UPDATE OF u`
	user, err := scanUser(tx.QueryRow(ctx, query, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("acceso: no se pudo buscar al usuario: %w", err)
	}
	return user, nil
}

// canAccess dice si el usuario puede entrar: está activo y su cliente no está suspendido.
// Un superadministrador entra aunque su cliente esté suspendido: es quien puede reactivarlo.
func (user *userRecord) canAccess() bool {
	if user.Status != StatusActive {
		return false
	}
	return user.IsSuperadmin || user.ClientID == "" || user.ClientStatus == "active"
}

// twoFactorRequired dice si el usuario está obligado a tener la verificación en dos pasos.
func (user *userRecord) twoFactorRequired() bool {
	return user.IsSuperadmin || user.ClientRequire2FA
}

// isLocked dice si la cuenta está bloqueada en el instante indicado.
func (user *userRecord) isLocked(now time.Time) bool {
	return user.LockedUntil != nil && user.LockedUntil.After(now)
}

// recipient arma el destinatario de los correos para este usuario.
func (user *userRecord) recipient() notify.Recipient {
	return notify.Recipient{Email: user.Email, Name: user.Name, Timezone: user.ClientTimezone}
}

// identity arma la identidad de una sesión de este usuario.
func (user *userRecord) identity(sessionID string, csrfToken string, pending bool) Identity {
	return Identity{
		SessionID:         sessionID,
		UserID:            user.ID,
		Email:             user.Email,
		Name:              user.Name,
		ClientID:          user.ClientID,
		ClientName:        user.ClientName,
		ClientTimezone:    user.ClientTimezone,
		IsSuperadmin:      user.IsSuperadmin,
		IsClientOwner:     user.IsClientOwner,
		TwoFactorEnabled:  user.TOTPEnabled,
		TwoFactorRequired: user.twoFactorRequired(),
		PendingTwoFactor:  pending,
		CSRFToken:         csrfToken,
	}
}

// nullable convierte un texto vacío en NULL.
func nullable(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// recordAttempt anota un intento de acceso, para los límites por dirección IP y por correo.
// Devuelve el identificador de la fila.
//
// El identificador se genera aquí y no con RETURNING: Mi cuenta anota sus fallos con el
// alcance del usuario, que puede insertar sus intentos pero no leer la tabla.
func recordAttempt(ctx context.Context, tx pgx.Tx, kind string, email string, userID string, info RequestInfo, success bool, now time.Time) (string, error) {
	id := db.NewID()
	const insert = `
		INSERT INTO login_attempts (
			id,
			created_at,
			kind,
			email,
			user_id,
			ip,
			success
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`
	_, err := tx.Exec(ctx, insert, id, now, kind, email, nullable(userID), info.ipValue(), success)
	if err != nil {
		return "", fmt.Errorf("acceso: no se pudo anotar el intento: %w", err)
	}
	return id, nil
}

// reserveAttempt aparta un intento de inicio de sesión: lo deja anotado antes de verificar la
// contraseña, sin correo ni resultado. Así cuenta para el límite por dirección IP desde que
// llega, y no hasta que Argon2id termina; de otro modo, una ráfaga de peticiones simultáneas
// pasaría completa, porque ninguna vería los intentos de las demás.
//
// Mientras no se completa con noteAttempt, la fila no pertenece a ningún correo: no cuenta
// para el bloqueo simulado de los correos que no existen. Si la petición se queda a medias,
// la fila se queda así y solo cuenta para la dirección IP.
func reserveAttempt(ctx context.Context, tx pgx.Tx, kind string, info RequestInfo, now time.Time) (string, error) {
	return recordAttempt(ctx, tx, kind, "", "", info, false, now)
}

// noteAttempt deja anotado el resultado de un intento de acceso. Si el intento ya se había
// apartado (reserveAttempt), completa esa fila; con attemptID vacío anota una fila nueva.
func noteAttempt(ctx context.Context, tx pgx.Tx, attemptID string, kind string, email string, userID string, info RequestInfo, success bool, now time.Time) error {
	if attemptID == "" {
		_, err := recordAttempt(ctx, tx, kind, email, userID, info, success, now)
		return err
	}
	const update = `
		UPDATE login_attempts
		SET
			email = $2,
			user_id = $3,
			success = $4
		WHERE id = $1`
	if _, err := tx.Exec(ctx, update, attemptID, email, nullable(userID), success); err != nil {
		return fmt.Errorf("acceso: no se pudo anotar el resultado del intento: %w", err)
	}
	return nil
}

// Tipos de intento (columna kind de login_attempts).
const (
	attemptPassword     = "password"
	attemptTwoFactor    = "two_factor"
	attemptResetRequest = "password_reset_request"
)

// limitRange devuelve el bloque de direcciones al que se le aplica el límite por IP: la
// dirección sola en IPv4 y su red /64 en IPv6. En IPv6 cada equipo dispone de un /64
// completo, así que contando por dirección exacta bastaría cambiarla para no llegar nunca
// al límite. El segundo valor es falso si no se conoce la dirección.
func (info RequestInfo) limitRange() (netip.Prefix, bool) {
	if !info.IP.IsValid() {
		return netip.Prefix{}, false
	}
	address := info.IP.Unmap().WithZone("")
	bits := 32
	if address.Is6() {
		bits = 64
	}
	block, err := address.Prefix(bits)
	if err != nil {
		return netip.Prefix{}, false
	}
	return block, true
}

// ipOverLimit dice si la dirección IP ya llegó al máximo de intentos de acceso en la ventana.
// Cuenta todos los intentos, hayan acertado o no. Sin dirección conocida no hay límite que
// aplicar (solo pasa en pruebas: en producción siempre hay dirección).
//
// Antes de contar toma un candado por dirección que dura hasta el final de la transacción.
// Quien llama anota su propio intento en esa misma transacción, de modo que revisar el
// límite y ocupar un lugar es una sola operación: las peticiones simultáneas desde una
// dirección se atienden una tras otra y cada una ve los intentos de las anteriores.
func ipOverLimit(ctx context.Context, tx pgx.Tx, info RequestInfo, now time.Time) (bool, error) {
	block, known := info.limitRange()
	if !known {
		return false, nil
	}
	const serialize = `SELECT pg_advisory_xact_lock($1, $2)`
	if _, err := tx.Exec(ctx, serialize, ipLockClass, lockKey("konto-ip:"+block.String())); err != nil {
		return false, fmt.Errorf("acceso: no se pudo ordenar el intento por IP: %w", err)
	}
	const query = `
		SELECT count(*)
		FROM login_attempts
		WHERE ip <<= $1
		  AND created_at > $2`
	var count int
	if err := tx.QueryRow(ctx, query, block, now.Add(-AttemptWindow)).Scan(&count); err != nil {
		return false, fmt.Errorf("acceso: no se pudieron contar los intentos por IP: %w", err)
	}
	return count >= IPAttemptLimit, nil
}

// countEmailAttempts cuenta los intentos de un tipo para un correo dentro de la ventana.
func countEmailAttempts(ctx context.Context, tx pgx.Tx, kind string, email string, now time.Time) (int, error) {
	const query = `
		SELECT count(*)
		FROM login_attempts
		WHERE email = $1
		  AND kind = $2
		  AND created_at > $3`
	var count int
	if err := tx.QueryRow(ctx, query, email, kind, now.Add(-AttemptWindow)).Scan(&count); err != nil {
		return 0, fmt.Errorf("acceso: no se pudieron contar los intentos por correo: %w", err)
	}
	return count, nil
}

// Clases de los candados consultivos de PostgreSQL que usa el acceso. Los dos se toman
// siempre en el mismo orden (primero el de la dirección IP, luego el del correo y al final
// la fila del usuario), para que dos transacciones nunca se esperen una a la otra.
const (
	// emailLockClass ordena las operaciones sobre un mismo correo cuando no hay fila de
	// usuario que bloquear: los intentos de acceso a un correo que no existe (ver
	// failUnknownEmail) y las solicitudes de restablecimiento (ver RequestPasswordReset).
	emailLockClass = 8721
	// ipLockClass ordena los intentos que llegan desde una misma dirección IP (ver ipOverLimit).
	ipLockClass = 8722
)

// lockKey reduce un texto a la llave de 32 bits de un candado consultivo. Si dos textos
// coinciden, sus operaciones solo esperan turno entre sí: no cambia ningún resultado.
func lockKey(text string) int32 {
	sum := sha256.Sum256([]byte(text))
	return int32(binary.BigEndian.Uint32(sum[:4]))
}

// lockEmail toma el candado de un correo hasta el final de la transacción.
func lockEmail(ctx context.Context, tx pgx.Tx, email string) error {
	const serialize = `SELECT pg_advisory_xact_lock($1, $2)`
	if _, err := tx.Exec(ctx, serialize, emailLockClass, lockKey("konto-login:"+email)); err != nil {
		return fmt.Errorf("acceso: no se pudo ordenar la operación por correo: %w", err)
	}
	return nil
}

// simulatedHistoryLimit es el máximo de intentos anteriores que se repasan para calcular el
// bloqueo simulado de un correo que no existe.
const simulatedHistoryLimit = 500

// simulatedLock calcula hasta cuándo estaría bloqueada una cuenta con ese correo si
// existiera, a partir de los intentos fallidos anotados. Repite las reglas de una cuenta
// real: cada cinco fallos seguidos, 15 minutos de bloqueo y el contador vuelve a cero.
//
// Sirve para que un correo que no existe responda exactamente igual que uno que sí: de otro
// modo, bastaría fallar cinco veces y ver si llega el bloqueo para saber qué correos tienen
// cuenta. Devuelve el valor cero si nunca habría habido bloqueo.
func simulatedLock(ctx context.Context, tx pgx.Tx, email string) (time.Time, error) {
	const query = `
		SELECT recent.created_at
		FROM (
			SELECT created_at
			FROM login_attempts
			WHERE email = $1
			  AND kind = $2
			  AND user_id IS NULL
			  AND NOT success
			ORDER BY created_at DESC
			LIMIT $3
		) AS recent
		ORDER BY recent.created_at`
	rows, err := tx.Query(ctx, query, email, attemptPassword, simulatedHistoryLimit)
	if err != nil {
		return time.Time{}, fmt.Errorf("acceso: no se pudieron leer los intentos anteriores: %w", err)
	}
	attempts, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		return time.Time{}, fmt.Errorf("acceso: no se pudieron leer los intentos anteriores: %w", err)
	}

	var lockedUntil time.Time
	failures := 0
	for _, attempt := range attempts {
		// Un intento que cayó dentro de un bloqueo no cuenta: en una cuenta real ni se anota.
		if attempt.Before(lockedUntil) {
			continue
		}
		failures++
		if failures >= MaxFailedAttempts {
			lockedUntil = attempt.Add(LockDuration).UTC()
			failures = 0
		}
	}
	return lockedUntil, nil
}

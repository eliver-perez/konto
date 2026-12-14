package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Tiempos que se conservan los registros del acceso que ya no sirven, antes de borrarlos en
// el mantenimiento diario.
const (
	// deadSessionRetention es lo que se guarda una sesión cerrada o vencida.
	deadSessionRetention = 7 * 24 * time.Hour
	// deadTokenRetention es lo que se guarda un enlace de un solo uso ya usado o vencido.
	deadTokenRetention = 7 * 24 * time.Hour
	// attemptRetention es lo que se guardan los intentos de acceso (los límites solo miran
	// los últimos 15 minutos; el resto es para revisar un incidente).
	attemptRetention = 30 * 24 * time.Hour
	// knownDeviceRetention es el tiempo sin uso tras el cual un navegador deja de contarse
	// como conocido: su siguiente inicio de sesión avisa otra vez de «dispositivo nuevo».
	knownDeviceRetention = 180 * 24 * time.Hour
)

// PurgeResult dice cuántos registros borró el mantenimiento, por tabla.
type PurgeResult struct {
	Sessions       int64
	Tokens         int64
	TrustedDevices int64
	KnownDevices   int64
	LoginAttempts  int64
}

// Purge borra los registros del acceso que ya no sirven: sesiones cerradas o vencidas,
// enlaces usados o vencidos, dispositivos recordados vencidos, navegadores sin uso e
// intentos de acceso antiguos. La bitácora no se toca nunca.
//
// Lo corre «konto maintenance» con la conexión del rol dueño: el rol de la aplicación no
// tiene permiso para borrar en la mayoría de estas tablas.
func Purge(ctx context.Context, tx pgx.Tx, now time.Time) (PurgeResult, error) {
	var result PurgeResult
	now = now.UTC()

	// Una sesión está muerta si se cerró, si venció o si pasó las 12 horas sin actividad.
	const sessions = `
		DELETE FROM sessions
		WHERE revoked_at < $1
		   OR expires_at < $1
		   OR (NOT pending_2fa AND last_seen_at < $2)`
	deadline := now.Add(-deadSessionRetention)
	tag, err := tx.Exec(ctx, sessions, deadline, deadline.Add(-SessionIdleTimeout))
	if err != nil {
		return result, fmt.Errorf("mantenimiento: no se pudieron borrar las sesiones vencidas: %w", err)
	}
	result.Sessions = tag.RowsAffected()

	const tokens = `
		DELETE FROM auth_tokens
		WHERE used_at < $1
		   OR expires_at < $1`
	tag, err = tx.Exec(ctx, tokens, now.Add(-deadTokenRetention))
	if err != nil {
		return result, fmt.Errorf("mantenimiento: no se pudieron borrar los enlaces vencidos: %w", err)
	}
	result.Tokens = tag.RowsAffected()

	const trusted = `
		DELETE FROM trusted_devices
		WHERE expires_at < $1`
	tag, err = tx.Exec(ctx, trusted, now)
	if err != nil {
		return result, fmt.Errorf("mantenimiento: no se pudieron borrar los dispositivos recordados vencidos: %w", err)
	}
	result.TrustedDevices = tag.RowsAffected()

	const known = `
		DELETE FROM known_devices
		WHERE last_seen_at < $1`
	tag, err = tx.Exec(ctx, known, now.Add(-knownDeviceRetention))
	if err != nil {
		return result, fmt.Errorf("mantenimiento: no se pudieron borrar los navegadores sin uso: %w", err)
	}
	result.KnownDevices = tag.RowsAffected()

	const attempts = `
		DELETE FROM login_attempts
		WHERE created_at < $1`
	tag, err = tx.Exec(ctx, attempts, now.Add(-attemptRetention))
	if err != nil {
		return result, fmt.Errorf("mantenimiento: no se pudieron borrar los intentos de acceso antiguos: %w", err)
	}
	result.LoginAttempts = tag.RowsAffected()

	return result, nil
}

package auth

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/notify"
)

// AccountSummary es el estado de la cuenta que se muestra en Mi cuenta.
type AccountSummary struct {
	// TwoFactorEnabled dice si la verificación en dos pasos está activa.
	TwoFactorEnabled bool `json:"two_factor_enabled"`
	// TwoFactorRequired dice si el usuario está obligado a tenerla activa.
	TwoFactorRequired bool `json:"two_factor_required"`
	// RecoveryCodesRemaining es cuántos códigos de recuperación le quedan sin usar.
	RecoveryCodesRemaining int `json:"recovery_codes_remaining"`
	// PasswordChangedAt es la última vez que cambió su contraseña.
	PasswordChangedAt *time.Time `json:"password_changed_at"`
}

// TwoFactorSetup es lo que el usuario necesita para dar de alta Konto en su app autenticadora.
type TwoFactorSetup struct {
	// Secret es el secreto en base32, para capturarlo a mano.
	Secret string
	// URI es la dirección otpauth:// que codifica el código QR.
	URI string
	// QRPNG es el código QR como imagen PNG.
	QRPNG []byte
}

// Summary devuelve el estado de la cuenta del usuario.
func (service *Service) Summary(ctx context.Context, identity Identity) (AccountSummary, error) {
	var summary AccountSummary
	err := service.inAccount(ctx, identity, func(tx pgx.Tx) error {
		const query = `
			SELECT
				u.totp_enabled,
				u.is_superadmin OR coalesce(c.require_2fa, false),
				u.password_changed_at,
				(
					SELECT count(*)
					FROM user_recovery_codes r
					WHERE r.user_id = u.id
					  AND r.used_at IS NULL
				)
			FROM users u
			LEFT JOIN clients c
				ON c.id = u.client_id
			WHERE u.id = $1`
		err := tx.QueryRow(ctx, query, identity.UserID).Scan(
			&summary.TwoFactorEnabled,
			&summary.TwoFactorRequired,
			&summary.PasswordChangedAt,
			&summary.RecoveryCodesRemaining,
		)
		if err != nil {
			return fmt.Errorf("acceso: no se pudo leer el estado de la cuenta: %w", err)
		}
		return nil
	})
	if err != nil {
		return AccountSummary{}, err
	}
	return summary, nil
}

// confirmPassword comprueba la contraseña actual del usuario de una sesión, antes de un
// cambio delicado en Mi cuenta. Así, quien se encuentre una sesión abierta no puede cambiar
// la contraseña ni la verificación en dos pasos.
//
// Devuelve el hash con el que la contraseña coincidió. La verificación ocurre fuera de toda
// transacción (Argon2id tarda), así que quien llama tiene que presentar ese hash a
// lockConfirmedUser dentro de la transacción donde aplica el cambio: ahí se comprueba, con
// la fila del usuario bloqueada, que lo verificado sigue valiendo.
//
// Devuelve ErrWrongPassword si no coincide. Los fallos cuentan para el bloqueo de la cuenta;
// al quinto se bloquea y se cierran todas sus sesiones, porque la propia sesión es sospechosa.
func (service *Service) confirmPassword(ctx context.Context, identity Identity, password string, info RequestInfo) (string, error) {
	now := service.now()

	var hash string
	var failure error
	err := service.inAccount(ctx, identity, func(tx pgx.Tx) error {
		hash, failure = "", nil
		const query = `
			SELECT
				coalesce(password_hash, ''),
				locked_until
			FROM users
			WHERE id = $1`
		var lockedUntil *time.Time
		if err := tx.QueryRow(ctx, query, identity.UserID).Scan(&hash, &lockedUntil); err != nil {
			return fmt.Errorf("acceso: no se pudo leer la contraseña del usuario: %w", err)
		}
		if lockedUntil != nil && lockedUntil.After(now) {
			failure = &LockedError{Until: *lockedUntil}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if failure != nil {
		return "", failure
	}

	// Igual que en el inicio de sesión, la verificación va fuera de la transacción. Una
	// contraseña más larga que el máximo no puede ser la correcta: ni se calcula.
	matches := false
	switch {
	case utf8.RuneCountInString(password) > MaxPasswordLength:
	case hash == "":
		if err := service.hasher.Burn(ctx, password); err != nil {
			return "", err
		}
	default:
		matches, _, err = service.hasher.Verify(ctx, password, hash)
		if err != nil {
			return "", fmt.Errorf("acceso: no se pudo verificar la contraseña: %w", err)
		}
	}
	if matches {
		return hash, nil
	}

	err = service.inAccount(ctx, identity, func(tx pgx.Tx) error {
		failure = nil
		// Mientras se verificaba pudieron pasar otras peticiones: si alguna ya bloqueó la
		// cuenta o cerró la sesión, este fallo no se cuenta otra vez.
		user, stop, err := lockConfirmedUser(ctx, tx, identity, hash, now)
		if err != nil || stop != nil {
			failure = stop
			return err
		}
		failure, err = service.registerFailure(ctx, tx, user, attemptPassword, "", audit.ActionLoginFailed, true, info, now)
		return err
	})
	if err != nil {
		return "", err
	}
	if failure != nil {
		return "", failure
	}
	return "", ErrWrongPassword
}

// sessionOpen dice si la sesión de la identidad sigue abierta en este momento.
func sessionOpen(ctx context.Context, tx pgx.Tx, identity Identity, now time.Time) (bool, error) {
	if !db.IsUUID(identity.SessionID) {
		return false, nil
	}
	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM sessions
			WHERE id = $1
			  AND user_id = $2
			  AND NOT pending_2fa
			  AND revoked_at IS NULL
			  AND expires_at > $3
		)`
	var open bool
	if err := tx.QueryRow(ctx, query, identity.SessionID, identity.UserID, now).Scan(&open); err != nil {
		return false, fmt.Errorf("acceso: no se pudo revisar la sesión: %w", err)
	}
	return open, nil
}

// lockSessionUser bloquea la fila del usuario de una sesión y comprueba, ya con la fila
// bloqueada, que la operación de Mi cuenta puede seguir: la sesión sigue abierta y la cuenta
// no está bloqueada.
//
// La guardia de la ruta revisó la sesión al llegar la petición, pero entre ese momento y
// este pudo pasar otra petición que bloqueara la cuenta y cerrara las sesiones (el quinto
// fallo de una ráfaga). Como todas las operaciones de Mi cuenta pasan por esta fila, revisar
// aquí y aplicar el cambio en la misma transacción es una sola operación: ninguna petición
// simultánea se cuela después del bloqueo.
//
// Devuelve al usuario, o el motivo por el que la operación no sigue (ErrNotAuthenticated o
// un LockedError).
func lockSessionUser(ctx context.Context, tx pgx.Tx, identity Identity, now time.Time) (*userRecord, error, error) {
	user, err := lockUserByID(ctx, tx, identity.UserID)
	if err != nil {
		return nil, nil, err
	}
	if user == nil {
		return nil, ErrNotAuthenticated, nil
	}
	open, err := sessionOpen(ctx, tx, identity, now)
	if err != nil {
		return nil, nil, err
	}
	if !open {
		return nil, ErrNotAuthenticated, nil
	}
	if user.isLocked(now) {
		return nil, &LockedError{Until: *user.LockedUntil}, nil
	}
	return user, nil, nil
}

// lockConfirmedUser hace lo mismo que lockSessionUser y además comprueba que la contraseña
// del usuario sigue siendo la que confirmPassword verificó (hash). Si cambió mientras tanto,
// lo verificado ya no vale: se responde «contraseña incorrecta» sin contar un fallo.
func lockConfirmedUser(ctx context.Context, tx pgx.Tx, identity Identity, hash string, now time.Time) (*userRecord, error, error) {
	user, stop, err := lockSessionUser(ctx, tx, identity, now)
	if err != nil || stop != nil {
		return nil, stop, err
	}
	if user.PasswordHash != hash {
		return nil, ErrWrongPassword, nil
	}
	return user, nil, nil
}

// ChangePassword cambia la contraseña del usuario. Pide la contraseña actual. Al cambiarla
// se cierran todas sus sesiones (también la actual), se olvidan sus dispositivos recordados
// (sección 5.1), se anulan los enlaces de restablecimiento que tuviera pendientes y se le
// avisa por correo.
func (service *Service) ChangePassword(ctx context.Context, identity Identity, current string, next string, info RequestInfo) error {
	if err := CheckPasswordPolicy(next); err != nil {
		return err
	}
	confirmed, err := service.confirmPassword(ctx, identity, current, info)
	if err != nil {
		return err
	}
	if next == current {
		return &PolicyError{Message: "La contraseña nueva debe ser distinta de la actual."}
	}
	hash, err := service.hasher.Hash(ctx, next)
	if err != nil {
		return fmt.Errorf("acceso: no se pudo calcular el hash de la contraseña: %w", err)
	}

	now := service.now()
	var failure error
	err = service.inAccount(ctx, identity, func(tx pgx.Tx) error {
		failure = nil
		user, stop, err := lockConfirmedUser(ctx, tx, identity, confirmed, now)
		if err != nil || stop != nil {
			failure = stop
			return err
		}
		if err := setPassword(ctx, tx, user.ID, hash, now); err != nil {
			return err
		}
		if err := revokeResetLinks(ctx, tx, user.ID); err != nil {
			return err
		}
		if _, err := revokeSessions(ctx, tx, user.ID, "", now); err != nil {
			return err
		}
		if err := forgetTrustedDevices(ctx, tx, user.ID); err != nil {
			return err
		}
		err = audit.Record(ctx, tx, audit.Entry{
			ClientID: user.ClientID,
			UserID:   user.ID,
			Action:   audit.ActionPasswordChanged,
			Entity:   audit.EntityUser,
			EntityID: user.ID,
			IP:       info.IP,
		})
		if err != nil {
			return err
		}
		return service.mail.Enqueue(ctx, tx, notify.PasswordChanged(user.recipient(), now, info.ipText(), false))
	})
	if err != nil {
		return err
	}
	return failure
}

// setPassword guarda el hash de una contraseña nueva. De paso descarta una activación de dos
// pasos que estuviera a medias: la inició alguien que conocía la contraseña anterior.
//
// No toca el bloqueo ni el contador de intentos fallidos: esos solo vuelven a cero al
// completar un inicio de sesión, al aplicarse un bloqueo o cuando el administrador desbloquea.
func setPassword(ctx context.Context, tx pgx.Tx, userID string, hash string, now time.Time) error {
	const update = `
		UPDATE users
		SET
			password_hash = $2,
			password_changed_at = $3,
			totp_pending_enc = NULL
		WHERE id = $1`
	if _, err := tx.Exec(ctx, update, userID, hash, now); err != nil {
		return fmt.Errorf("acceso: no se pudo guardar la contraseña: %w", err)
	}
	return nil
}

// BeginTwoFactorSetup inicia la activación de la verificación en dos pasos: genera un secreto
// nuevo y lo deja pendiente hasta que el usuario lo confirme con un código. Pide la
// contraseña actual.
//
// Si el usuario ya tenía la verificación activa (quiere cambiar de teléfono o de app), pide
// además un código vigente: el de su app actual o uno de recuperación. Sin eso, quien tuviera
// una sesión ajena y la contraseña podría quedarse con el segundo factor sin haberlo tenido
// nunca. El secreto anterior sigue funcionando hasta que se confirme el nuevo, así que
// cambiar de teléfono no deja sin acceso.
func (service *Service) BeginTwoFactorSetup(ctx context.Context, identity Identity, password string, code string, info RequestInfo) (TwoFactorSetup, error) {
	confirmed, err := service.confirmPassword(ctx, identity, password, info)
	if err != nil {
		return TwoFactorSetup{}, err
	}
	secret, err := newTOTPSecret()
	if err != nil {
		return TwoFactorSetup{}, fmt.Errorf("acceso: %w", err)
	}
	sealed, err := service.box.Seal(secret, totpContext(identity.UserID))
	if err != nil {
		return TwoFactorSetup{}, fmt.Errorf("acceso: no se pudo cifrar el secreto: %w", err)
	}
	uri := totpURI(secret, service.issuer, identity.Email)
	image, err := qrPNG(uri)
	if err != nil {
		return TwoFactorSetup{}, fmt.Errorf("acceso: %w", err)
	}

	now := service.now()
	var failure error
	err = service.inAccount(ctx, identity, func(tx pgx.Tx) error {
		failure = nil
		user, stop, err := lockConfirmedUser(ctx, tx, identity, confirmed, now)
		if err != nil || stop != nil {
			failure = stop
			return err
		}
		if user.TOTPEnabled {
			// Un código vacío no es un intento de adivinar: se rechaza sin contarlo.
			if strings.TrimSpace(code) == "" {
				failure = ErrInvalidCode
				return nil
			}
			failure, err = service.confirmSecondFactor(ctx, tx, user, code, true, info, now)
			if err != nil || failure != nil {
				return err
			}
		}
		const update = `
			UPDATE users
			SET totp_pending_enc = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, update, user.ID, sealed); err != nil {
			return fmt.Errorf("acceso: no se pudo guardar el secreto pendiente: %w", err)
		}
		return nil
	})
	if err != nil {
		return TwoFactorSetup{}, err
	}
	if failure != nil {
		return TwoFactorSetup{}, failure
	}
	return TwoFactorSetup{Secret: encodeTOTPSecret(secret), URI: uri, QRPNG: image}, nil
}

// ConfirmTwoFactorSetup termina la activación: comprueba un código generado con el secreto
// pendiente y, si es correcto, activa la verificación en dos pasos con ese secreto.
//
// Devuelve los 10 códigos de recuperación nuevos, que solo se muestran esta vez. Los códigos
// anteriores y los dispositivos recordados dejan de valer, y se cierran las demás sesiones
// del usuario: ninguna de ellas presentó este segundo factor, y no deben heredar lo que la
// verificación en dos pasos protege (para un superadministrador, el panel).
func (service *Service) ConfirmTwoFactorSetup(ctx context.Context, identity Identity, code string, info RequestInfo) ([]string, error) {
	now := service.now()
	var codes []string
	var failure error

	err := service.inAccount(ctx, identity, func(tx pgx.Tx) error {
		codes, failure = nil, nil
		user, stop, err := lockSessionUser(ctx, tx, identity, now)
		if err != nil || stop != nil {
			failure = stop
			return err
		}
		if len(user.TOTPPending) == 0 {
			failure = ErrTwoFactorNotStarted
			return nil
		}
		secret, err := service.box.Open(user.TOTPPending, totpContext(user.ID))
		if err != nil {
			return fmt.Errorf("acceso: no se pudo abrir el secreto pendiente: %w", err)
		}
		// El secreto es nuevo, así que no hay ningún periodo ya usado que excluir.
		step, matched := verifyTOTP(secret, normalizeCode(code), now, 0)
		if !matched {
			// Los fallos cuentan para el bloqueo: sin límite, alguien con una sesión ajena
			// podría probar códigos hasta acertar y quedarse con los códigos de recuperación.
			failure, err = service.registerFailure(ctx, tx, user, attemptTwoFactor, "", audit.ActionTwoFactorFailed, true, info, now)
			if failure == nil {
				failure = ErrInvalidCode
			}
			return err
		}

		replaced := user.TOTPEnabled
		const update = `
			UPDATE users
			SET
				totp_secret_enc = totp_pending_enc,
				totp_pending_enc = NULL,
				totp_enabled = true,
				totp_last_step = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, update, user.ID, step); err != nil {
			return fmt.Errorf("acceso: no se pudo activar la verificación en dos pasos: %w", err)
		}
		codes, err = replaceRecoveryCodes(ctx, tx, user.ID, now)
		if err != nil {
			return err
		}
		if err := forgetTrustedDevices(ctx, tx, user.ID); err != nil {
			return err
		}
		closed, err := revokeSessions(ctx, tx, user.ID, identity.SessionID, now)
		if err != nil {
			return err
		}
		err = audit.Record(ctx, tx, audit.Entry{
			ClientID: user.ClientID,
			UserID:   user.ID,
			Action:   audit.ActionTwoFactorEnabled,
			Entity:   audit.EntityUser,
			EntityID: user.ID,
			After:    map[string]any{"replaced": replaced, "sessions_closed": closed},
			IP:       info.IP,
		})
		if err != nil {
			return err
		}
		return service.mail.Enqueue(ctx, tx, notify.TwoFactorEnabled(user.recipient(), now, replaced))
	})
	if err != nil {
		return nil, err
	}
	if failure != nil {
		return nil, failure
	}
	return codes, nil
}

// replaceRecoveryCodes borra los códigos de recuperación del usuario y genera 10 nuevos.
// Devuelve los códigos en claro, que solo existen en esta respuesta.
func replaceRecoveryCodes(ctx context.Context, tx pgx.Tx, userID string, now time.Time) ([]string, error) {
	const remove = `
		DELETE FROM user_recovery_codes
		WHERE user_id = $1`
	if _, err := tx.Exec(ctx, remove, userID); err != nil {
		return nil, fmt.Errorf("acceso: no se pudieron borrar los códigos de recuperación anteriores: %w", err)
	}
	plain, hashes := newRecoveryCodes()
	const insert = `
		INSERT INTO user_recovery_codes (
			user_id,
			code_hash,
			created_at
		)
		VALUES ($1, $2, $3)`
	for _, hash := range hashes {
		if _, err := tx.Exec(ctx, insert, userID, hash, now); err != nil {
			return nil, fmt.Errorf("acceso: no se pudieron guardar los códigos de recuperación: %w", err)
		}
	}
	return plain, nil
}

// confirmSecondFactor comprueba, dentro de Mi cuenta, un código de dos pasos del usuario. Los
// fallos cuentan para el bloqueo de la cuenta, igual que en el inicio de sesión.
func (service *Service) confirmSecondFactor(ctx context.Context, tx pgx.Tx, user *userRecord, code string, allowRecovery bool, info RequestInfo, now time.Time) (error, error) {
	if user.isLocked(now) {
		return &LockedError{Until: *user.LockedUntil}, nil
	}
	method, ok, err := service.checkSecondFactor(ctx, tx, user, code, allowRecovery, now)
	if err != nil {
		return nil, err
	}
	if ok {
		if method == methodRecoveryCode {
			if err := noteRecoveryCodeSpent(ctx, tx, user, info); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}
	failure, err := service.registerFailure(ctx, tx, user, attemptTwoFactor, "", audit.ActionTwoFactorFailed, true, info, now)
	if err != nil {
		return nil, err
	}
	if failure == nil {
		failure = ErrInvalidCode
	}
	return failure, nil
}

// noteRecoveryCodeSpent deja en la bitácora que se gastó un código de recuperación dentro de
// Mi cuenta (para desactivar los dos pasos o para cambiar de app autenticadora): un código
// de recuperación nunca se consume sin dejar rastro. No manda correo, a diferencia del inicio
// de sesión (noteRecoveryCodeUsed): la operación que lo pidió avisa por su cuenta al aplicarse.
func noteRecoveryCodeSpent(ctx context.Context, tx pgx.Tx, user *userRecord, info RequestInfo) error {
	remaining, err := countRecoveryCodes(ctx, tx, user.ID)
	if err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Entry{
		ClientID: user.ClientID,
		UserID:   user.ID,
		Action:   audit.ActionRecoveryCodeUsed,
		Entity:   audit.EntityUser,
		EntityID: user.ID,
		After:    map[string]any{"remaining": remaining, "context": "account"},
		IP:       info.IP,
	})
}

// DisableTwoFactor desactiva la verificación en dos pasos del usuario. Pide la contraseña
// actual y un código (de la app o de recuperación): quien solo tenga la contraseña no puede
// quitarla. No se permite a quien está obligado a tenerla (superadministradores y usuarios
// de un cliente que la exige).
func (service *Service) DisableTwoFactor(ctx context.Context, identity Identity, password string, code string, info RequestInfo) error {
	if identity.TwoFactorRequired {
		return ErrTwoFactorMandatory
	}
	confirmed, err := service.confirmPassword(ctx, identity, password, info)
	if err != nil {
		return err
	}
	now := service.now()
	var failure error
	err = service.inAccount(ctx, identity, func(tx pgx.Tx) error {
		failure = nil
		user, stop, err := lockConfirmedUser(ctx, tx, identity, confirmed, now)
		if err != nil || stop != nil {
			failure = stop
			return err
		}
		switch {
		case user.twoFactorRequired():
			failure = ErrTwoFactorMandatory
			return nil
		case !user.TOTPEnabled:
			failure = ErrTwoFactorNotEnabled
			return nil
		}
		failure, err = service.confirmSecondFactor(ctx, tx, user, code, true, info, now)
		if err != nil || failure != nil {
			return err
		}
		if err := clearTwoFactor(ctx, tx, user.ID); err != nil {
			return err
		}
		err = audit.Record(ctx, tx, audit.Entry{
			ClientID: user.ClientID,
			UserID:   user.ID,
			Action:   audit.ActionTwoFactorDisabled,
			Entity:   audit.EntityUser,
			EntityID: user.ID,
			IP:       info.IP,
		})
		if err != nil {
			return err
		}
		return service.mail.Enqueue(ctx, tx, notify.TwoFactorDisabled(user.recipient(), now))
	})
	if err != nil {
		return err
	}
	return failure
}

// clearTwoFactor quita la verificación en dos pasos de un usuario: secretos, códigos de
// recuperación y dispositivos recordados.
func clearTwoFactor(ctx context.Context, tx pgx.Tx, userID string) error {
	const update = `
		UPDATE users
		SET
			totp_enabled = false,
			totp_secret_enc = NULL,
			totp_pending_enc = NULL,
			totp_last_step = NULL
		WHERE id = $1`
	if _, err := tx.Exec(ctx, update, userID); err != nil {
		return fmt.Errorf("acceso: no se pudo quitar la verificación en dos pasos: %w", err)
	}
	const removeCodes = `
		DELETE FROM user_recovery_codes
		WHERE user_id = $1`
	if _, err := tx.Exec(ctx, removeCodes, userID); err != nil {
		return fmt.Errorf("acceso: no se pudieron borrar los códigos de recuperación: %w", err)
	}
	return forgetTrustedDevices(ctx, tx, userID)
}

// RegenerateRecoveryCodes genera 10 códigos de recuperación nuevos; los anteriores dejan de
// valer. Pide la contraseña actual y un código de la app autenticadora (no se acepta un
// código de recuperación para generar más códigos).
func (service *Service) RegenerateRecoveryCodes(ctx context.Context, identity Identity, password string, code string, info RequestInfo) ([]string, error) {
	confirmed, err := service.confirmPassword(ctx, identity, password, info)
	if err != nil {
		return nil, err
	}
	now := service.now()
	var codes []string
	var failure error
	err = service.inAccount(ctx, identity, func(tx pgx.Tx) error {
		codes, failure = nil, nil
		user, stop, err := lockConfirmedUser(ctx, tx, identity, confirmed, now)
		if err != nil || stop != nil {
			failure = stop
			return err
		}
		if !user.TOTPEnabled {
			failure = ErrTwoFactorNotEnabled
			return nil
		}
		failure, err = service.confirmSecondFactor(ctx, tx, user, code, false, info, now)
		if err != nil || failure != nil {
			return err
		}
		codes, err = replaceRecoveryCodes(ctx, tx, user.ID, now)
		if err != nil {
			return err
		}
		err = audit.Record(ctx, tx, audit.Entry{
			ClientID: user.ClientID,
			UserID:   user.ID,
			Action:   audit.ActionRecoveryCodesRegenerated,
			Entity:   audit.EntityUser,
			EntityID: user.ID,
			IP:       info.IP,
		})
		if err != nil {
			return err
		}
		return service.mail.Enqueue(ctx, tx, notify.RecoveryCodesRegenerated(user.recipient(), now))
	})
	if err != nil {
		return nil, err
	}
	if failure != nil {
		return nil, failure
	}
	return codes, nil
}

// ResetTwoFactorTx quita la verificación en dos pasos de un usuario, cierra sus sesiones y
// olvida sus dispositivos, dentro de una transacción ajena. Lo usan el panel del
// superadministrador y «konto admin reset-2fa», cuando el usuario perdió su teléfono y sus
// códigos de recuperación. Quien llama deja el registro en la bitácora y el aviso por correo.
func ResetTwoFactorTx(ctx context.Context, tx pgx.Tx, userID string, now time.Time) error {
	if err := clearTwoFactor(ctx, tx, userID); err != nil {
		return err
	}
	_, err := revokeSessions(ctx, tx, userID, "", now)
	return err
}

// UnlockTx quita el bloqueo por intentos fallidos de un usuario, dentro de una transacción
// ajena. Lo usa el panel del superadministrador.
func UnlockTx(ctx context.Context, tx pgx.Tx, userID string) error {
	const update = `
		UPDATE users
		SET
			failed_attempts = 0,
			locked_until = NULL
		WHERE id = $1`
	if _, err := tx.Exec(ctx, update, userID); err != nil {
		return fmt.Errorf("acceso: no se pudo desbloquear al usuario: %w", err)
	}
	return nil
}

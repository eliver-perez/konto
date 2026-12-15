package auth

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/notify"
)

// LoginResult es el resultado de un paso del inicio de sesión que salió bien.
type LoginResult struct {
	// Session es la sesión creada. Si TwoFactorRequired es verdadero, es la sesión intermedia
	// que solo sirve para enviar el código.
	Session Session
	// TwoFactorRequired indica que falta el código de dos pasos.
	TwoFactorRequired bool
	// DeviceToken es el valor nuevo para la cookie konto_device. Vacío si no hay que cambiarla.
	DeviceToken string
	// Trusted es el dispositivo recordado recién creado, si el usuario pidió recordarlo.
	Trusted *TrustedDevice
}

// Métodos con los que se completó un inicio de sesión (dato de la bitácora).
const (
	methodPassword      = "password"
	methodTrustedDevice = "trusted_device"
	methodTOTP          = "totp"
	methodRecoveryCode  = "recovery_code"
	methodInvitation    = "invitation"
)

// passwordSnapshot es lo que se sabe de la cuenta antes de verificar la contraseña.
type passwordSnapshot struct {
	// exists dice si el correo corresponde a un usuario.
	exists bool
	// hash es el hash guardado de su contraseña. Vacío si no tiene (invitación sin aceptar).
	hash string
	// attemptID es el intento que quedó apartado al revisar el límite por dirección IP. El
	// tercer tiempo lo completa con el resultado.
	attemptID string
}

// Login es el primer paso del inicio de sesión: correo y contraseña.
//
// Si todo está bien y el usuario no tiene verificación en dos pasos (o el navegador está
// recordado), devuelve la sesión completa. Si falta el código, devuelve una sesión
// intermedia con TwoFactorRequired.
//
// El trabajo se hace en tres tiempos: (1) una transacción corta revisa los límites, aparta
// el intento y lee el hash; (2) la contraseña se verifica fuera de toda transacción, porque
// Argon2id tarda y usa mucha memoria, y así no se retiene una conexión de la base mientras
// tanto; (3) otra transacción, con la fila del usuario bloqueada, aplica el resultado. El
// contador de intentos se revisa otra vez en el tercer tiempo: aunque lleguen muchos
// intentos a la vez, después del quinto fallo ninguno entra, ni siquiera el que traía la
// contraseña correcta.
func (service *Service) Login(ctx context.Context, email string, password string, info RequestInfo) (LoginResult, error) {
	email = NormalizeEmail(email)
	// Un texto sin forma de correo no puede ser de ninguna cuenta. Se rechaza sin anotarlo:
	// si alguien escribe por error su contraseña en el campo del correo, no debe quedar
	// guardada en la bitácora ni en la tabla de intentos.
	if !ValidEmail(email) {
		return LoginResult{}, ErrInvalidCredentials
	}
	// Ninguna cuenta tiene una contraseña más larga que el máximo: se rechaza sin gastar un
	// cálculo de Argon2id en ella, igual exista o no el correo.
	if utf8.RuneCountInString(password) > MaxPasswordLength {
		return LoginResult{}, ErrInvalidCredentials
	}
	now := service.now()

	snapshot, err := service.beforePassword(ctx, email, info, now)
	if err != nil {
		return LoginResult{}, err
	}

	matches, needsRehash := false, false
	if snapshot.hash == "" {
		// Sin cuenta o sin contraseña: se hace el mismo trabajo para tardar lo mismo.
		if err := service.hasher.Burn(ctx, password); err != nil {
			return LoginResult{}, err
		}
	} else {
		matches, needsRehash, err = service.hasher.Verify(ctx, password, snapshot.hash)
		if err != nil {
			return LoginResult{}, fmt.Errorf("acceso: no se pudo verificar la contraseña: %w", err)
		}
	}

	var newHash string
	if matches && needsRehash {
		newHash, err = service.hasher.Hash(ctx, password)
		if err != nil {
			return LoginResult{}, fmt.Errorf("acceso: no se pudo recalcular el hash: %w", err)
		}
	}

	var result LoginResult
	var failure error
	err = service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		result, failure = LoginResult{}, nil

		user, err := lockUserByEmail(ctx, tx, email)
		if err != nil {
			return err
		}
		if user == nil {
			failure, err = service.failUnknownEmail(ctx, tx, email, snapshot.attemptID, info, now)
			return err
		}
		if user.isLocked(now) {
			failure = &LockedError{Until: *user.LockedUntil}
			return nil
		}
		// Si la contraseña cambió entre el primer tiempo y este, lo verificado ya no vale.
		if user.PasswordHash != snapshot.hash {
			failure = ErrInvalidCredentials
			return nil
		}
		if !matches {
			failure, err = service.registerFailure(ctx, tx, user, attemptPassword, snapshot.attemptID, audit.ActionLoginFailed, false, info, now)
			if failure == nil {
				failure = ErrInvalidCredentials
			}
			return err
		}

		if err := noteAttempt(ctx, tx, snapshot.attemptID, attemptPassword, email, user.ID, info, true, now); err != nil {
			return err
		}
		if !user.canAccess() {
			failure, err = service.denyAccess(ctx, tx, user, info)
			return err
		}
		if newHash != "" {
			const rehash = `
				UPDATE users
				SET password_hash = $2
				WHERE id = $1`
			if _, err := tx.Exec(ctx, rehash, user.ID, newHash); err != nil {
				return fmt.Errorf("acceso: no se pudo guardar el hash recalculado: %w", err)
			}
		}

		method := methodPassword
		if user.TOTPEnabled {
			trusted, err := useTrustedDevice(ctx, tx, user.ID, info.TrustedToken, now)
			if err != nil {
				return err
			}
			if !trusted {
				session, err := service.createSession(ctx, tx, user, true, info, now)
				if err != nil {
					return err
				}
				result = LoginResult{Session: session, TwoFactorRequired: true}
				return nil
			}
			method = methodTrustedDevice
		}
		result, err = service.completeLogin(ctx, tx, user, method, false, info, now)
		return err
	})
	if err != nil {
		return LoginResult{}, err
	}
	if failure != nil {
		return LoginResult{}, failure
	}
	return result, nil
}

// beforePassword es el primer tiempo de Login: revisa el límite por dirección IP, aparta el
// intento (para que cuente desde ya en ese límite), revisa el bloqueo de la cuenta y lee el
// hash guardado.
//
// Para un correo que no existe aplica las mismas reglas con los intentos anotados (ver
// simulatedLock): al quinto fallo responde «bloqueada» por 15 minutos, igual que con una
// cuenta real. Así la respuesta no revela qué correos están registrados.
func (service *Service) beforePassword(ctx context.Context, email string, info RequestInfo, now time.Time) (passwordSnapshot, error) {
	var snapshot passwordSnapshot
	var failure error
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		snapshot, failure = passwordSnapshot{}, nil

		over, err := ipOverLimit(ctx, tx, info, now)
		if err != nil {
			return err
		}
		if over {
			failure = ErrTooManyAttempts
			return nil
		}
		snapshot.attemptID, err = reserveAttempt(ctx, tx, attemptPassword, info, now)
		if err != nil {
			return err
		}

		const query = `
			SELECT
				coalesce(password_hash, ''),
				locked_until
			FROM users
			WHERE email = $1`
		var lockedUntil *time.Time
		err = tx.QueryRow(ctx, query, email).Scan(&snapshot.hash, &lockedUntil)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			until, err := simulatedLock(ctx, tx, email)
			if err != nil {
				return err
			}
			if until.After(now) {
				failure = &LockedError{Until: until}
			}
			return nil
		case err != nil:
			return fmt.Errorf("acceso: no se pudo buscar al usuario: %w", err)
		}
		snapshot.exists = true
		if lockedUntil != nil && lockedUntil.After(now) {
			failure = &LockedError{Until: *lockedUntil}
		}
		return nil
	})
	if err != nil {
		return passwordSnapshot{}, err
	}
	if failure != nil {
		return passwordSnapshot{}, failure
	}
	return snapshot, nil
}

// failUnknownEmail anota un intento de acceso con un correo que no existe y devuelve lo
// mismo que devolvería una cuenta real: «credenciales incorrectas» en los primeros fallos y
// «bloqueada» a partir del quinto. attemptID es el intento apartado en el primer tiempo.
func (service *Service) failUnknownEmail(ctx context.Context, tx pgx.Tx, email string, attemptID string, info RequestInfo, now time.Time) (error, error) {
	// No hay fila de usuario que bloquear, así que se toma un candado por correo: los
	// intentos simultáneos se atienden uno tras otro, como pasa con una cuenta real.
	if err := lockEmail(ctx, tx, email); err != nil {
		return nil, err
	}
	until, err := simulatedLock(ctx, tx, email)
	if err != nil {
		return nil, err
	}
	if until.After(now) {
		return &LockedError{Until: until}, nil
	}

	if err := noteAttempt(ctx, tx, attemptID, attemptPassword, email, "", info, false, now); err != nil {
		return nil, err
	}
	err = audit.Record(ctx, tx, audit.Entry{
		Action: audit.ActionLoginFailed,
		After:  map[string]any{"email": email, "reason": "unknown_email"},
		IP:     info.IP,
	})
	if err != nil {
		return nil, err
	}

	until, err = simulatedLock(ctx, tx, email)
	if err != nil {
		return nil, err
	}
	if until.After(now) {
		return &LockedError{Until: until}, nil
	}
	return ErrInvalidCredentials, nil
}

// denyAccess anota que un usuario con la contraseña correcta no pudo entrar porque su cuenta
// está desactivada o su cliente suspendido, y devuelve el error que lo explica. Solo se
// llega aquí con la contraseña correcta, así que el mensaje no revela nada a un extraño.
func (service *Service) denyAccess(ctx context.Context, tx pgx.Tx, user *userRecord, info RequestInfo) (error, error) {
	failure, reason := ErrAccountDisabled, "user_"+user.Status
	if user.Status == StatusActive {
		failure, reason = ErrClientSuspended, "client_suspended"
	}
	err := audit.Record(ctx, tx, audit.Entry{
		ClientID: user.ClientID,
		UserID:   user.ID,
		Action:   audit.ActionLoginDenied,
		Entity:   audit.EntityUser,
		EntityID: user.ID,
		After:    map[string]any{"reason": reason},
		IP:       info.IP,
	})
	if err != nil {
		return nil, err
	}
	return failure, nil
}

// registerFailure anota un intento fallido (de contraseña o de código) de un usuario que sí
// existe. Al llegar a cinco seguidos bloquea la cuenta 15 minutos, lo deja en la bitácora y
// avisa al usuario por correo (sección 5.3).
//
// Devuelve un LockedError si este intento provocó el bloqueo; si no, nil y quien llama
// decide qué error mostrar. attemptID es el intento que ya se había apartado al revisar el
// límite por dirección IP; vacío anota uno nuevo. revokeAll cierra además todas las sesiones
// del usuario: se usa cuando el fallo ocurrió dentro de una sesión ya abierta (confirmar la
// contraseña en Mi cuenta), porque entonces la propia sesión es sospechosa.
func (service *Service) registerFailure(ctx context.Context, tx pgx.Tx, user *userRecord, kind string, attemptID string, action string, revokeAll bool, info RequestInfo, now time.Time) (error, error) {
	if err := noteAttempt(ctx, tx, attemptID, kind, user.Email, user.ID, info, false, now); err != nil {
		return nil, err
	}
	attempts := user.FailedAttempts + 1

	if attempts < MaxFailedAttempts {
		const update = `
			UPDATE users
			SET failed_attempts = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, update, user.ID, attempts); err != nil {
			return nil, fmt.Errorf("acceso: no se pudo anotar el intento fallido: %w", err)
		}
		err := audit.Record(ctx, tx, audit.Entry{
			ClientID: user.ClientID,
			UserID:   user.ID,
			Action:   action,
			Entity:   audit.EntityUser,
			EntityID: user.ID,
			After:    map[string]any{"failed_attempts": attempts},
			IP:       info.IP,
		})
		return nil, err
	}

	until := now.Add(LockDuration)
	const lock = `
		UPDATE users
		SET
			failed_attempts = 0,
			locked_until = $2
		WHERE id = $1`
	if _, err := tx.Exec(ctx, lock, user.ID, until); err != nil {
		return nil, fmt.Errorf("acceso: no se pudo bloquear la cuenta: %w", err)
	}

	if revokeAll {
		// El fallo ocurrió dentro de una sesión abierta: se cierran todas y se olvidan los
		// dispositivos recordados, para que el siguiente acceso pida otra vez el código.
		if _, err := revokeSessions(ctx, tx, user.ID, "", now); err != nil {
			return nil, err
		}
		if err := forgetTrustedDevices(ctx, tx, user.ID); err != nil {
			return nil, err
		}
	} else {
		// Las sesiones abiertas del usuario siguen: quien falla la contraseña desde fuera no
		// debe poder sacarlo de su sesión. Lo que no sobrevive al bloqueo es un acceso a
		// medias (contraseña dada, código pendiente).
		const revokePending = `
			UPDATE sessions
			SET revoked_at = $2
			WHERE user_id = $1
			  AND pending_2fa
			  AND revoked_at IS NULL`
		if _, err := tx.Exec(ctx, revokePending, user.ID, now); err != nil {
			return nil, fmt.Errorf("acceso: no se pudieron cerrar los accesos a medias: %w", err)
		}
	}

	err := audit.Record(ctx, tx, audit.Entry{
		ClientID: user.ClientID,
		UserID:   user.ID,
		Action:   audit.ActionLocked,
		Entity:   audit.EntityUser,
		EntityID: user.ID,
		After:    map[string]any{"locked_until": until, "last_failure": kind},
		IP:       info.IP,
	})
	if err != nil {
		return nil, err
	}
	// El aviso solo tiene sentido para quien ya puede entrar: a un usuario desactivado o que
	// no ha aceptado su invitación no se le escribe.
	if user.Status == StatusActive {
		if err := service.mail.Enqueue(ctx, tx, notify.AccountLocked(user.recipient(), until, info.ipText())); err != nil {
			return nil, err
		}
	}
	return &LockedError{Until: until, SessionClosed: revokeAll}, nil
}

// completeLogin termina un inicio de sesión que ya pasó todas las comprobaciones: crea la
// sesión, pone el contador de intentos en cero, anota el dispositivo y avisa si es nuevo.
// remember pide recordar este navegador por 90 días.
func (service *Service) completeLogin(ctx context.Context, tx pgx.Tx, user *userRecord, method string, remember bool, info RequestInfo, now time.Time) (LoginResult, error) {
	session, err := service.createSession(ctx, tx, user, false, info, now)
	if err != nil {
		return LoginResult{}, err
	}

	const update = `
		UPDATE users
		SET
			failed_attempts = 0,
			locked_until = NULL,
			last_login_at = $2
		WHERE id = $1`
	if _, err := tx.Exec(ctx, update, user.ID, now); err != nil {
		return LoginResult{}, fmt.Errorf("acceso: no se pudo anotar el inicio de sesión: %w", err)
	}

	result := LoginResult{Session: session}

	deviceToken, isNew, err := registerKnownDevice(ctx, tx, user.ID, info, now)
	if err != nil {
		return LoginResult{}, err
	}
	result.DeviceToken = deviceToken
	// El primer inicio de sesión de la vida de la cuenta no es «un dispositivo nuevo».
	if isNew && user.LastLoginAt != nil {
		message := notify.NewDevice(user.recipient(), DeviceLabel(info.UserAgent), info.ipText(), now)
		if err := service.mail.Enqueue(ctx, tx, message); err != nil {
			return LoginResult{}, err
		}
	}

	if remember {
		trusted, err := createTrustedDevice(ctx, tx, user.ID, info, now)
		if err != nil {
			return LoginResult{}, err
		}
		result.Trusted = &trusted
	}

	err = audit.Record(ctx, tx, audit.Entry{
		ClientID: user.ClientID,
		UserID:   user.ID,
		Action:   audit.ActionLogin,
		Entity:   audit.EntityUser,
		EntityID: user.ID,
		After: map[string]any{
			"method":     method,
			"device":     DeviceLabel(info.UserAgent),
			"new_device": isNew,
			"remembered": remember,
		},
		IP: info.IP,
	})
	if err != nil {
		return LoginResult{}, err
	}
	return result, nil
}

// VerifyTwoFactor es el segundo paso del inicio de sesión: el código de la app autenticadora
// o un código de recuperación. pendingToken es el valor de la cookie de la sesión intermedia
// que devolvió Login. remember pide recordar este navegador por 90 días.
//
// Al aceptar el código, la sesión intermedia se cierra y se crea una sesión nueva, con otro
// token.
func (service *Service) VerifyTwoFactor(ctx context.Context, pendingToken string, code string, remember bool, info RequestInfo) (LoginResult, error) {
	if !validTokenFormat(pendingToken) {
		return LoginResult{}, ErrNotAuthenticated
	}
	now := service.now()
	var result LoginResult
	var failure error

	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		result, failure = LoginResult{}, nil

		const findPending = `
			SELECT
				id,
				user_id
			FROM sessions
			WHERE token_hash = $1
			  AND pending_2fa
			  AND revoked_at IS NULL
			  AND expires_at > $2`
		var sessionID, userID string
		err := tx.QueryRow(ctx, findPending, hashToken(pendingToken), now).Scan(&sessionID, &userID)
		if errors.Is(err, pgx.ErrNoRows) {
			failure = ErrNotAuthenticated
			return nil
		}
		if err != nil {
			return fmt.Errorf("acceso: no se pudo leer el acceso a medias: %w", err)
		}

		over, err := ipOverLimit(ctx, tx, info, now)
		if err != nil {
			return err
		}
		if over {
			failure = ErrTooManyAttempts
			return nil
		}
		attemptID, err := reserveAttempt(ctx, tx, attemptTwoFactor, info, now)
		if err != nil {
			return err
		}

		user, err := lockUserByID(ctx, tx, userID)
		if err != nil {
			return err
		}
		if user == nil || !user.canAccess() || !user.TOTPEnabled {
			failure = ErrNotAuthenticated
			return nil
		}
		const closePending = `
			UPDATE sessions
			SET revoked_at = $2
			WHERE id = $1`
		if user.isLocked(now) {
			// Un acceso a medias no sobrevive al bloqueo. El bloqueo ya cierra los que
			// encuentra; si este quedó abierto, se cierra aquí.
			if _, err := tx.Exec(ctx, closePending, sessionID, now); err != nil {
				return fmt.Errorf("acceso: no se pudo cerrar el acceso a medias: %w", err)
			}
			failure = &LockedError{Until: *user.LockedUntil}
			return nil
		}

		method, ok, err := service.checkSecondFactor(ctx, tx, user, code, true, now)
		if err != nil {
			return err
		}
		if !ok {
			failure, err = service.registerFailure(ctx, tx, user, attemptTwoFactor, attemptID, audit.ActionTwoFactorFailed, false, info, now)
			if failure == nil {
				failure = ErrInvalidCode
			}
			return err
		}

		if err := noteAttempt(ctx, tx, attemptID, attemptTwoFactor, user.Email, user.ID, info, true, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, closePending, sessionID, now); err != nil {
			return fmt.Errorf("acceso: no se pudo cerrar el acceso a medias: %w", err)
		}

		if method == methodRecoveryCode {
			if err := service.noteRecoveryCodeUsed(ctx, tx, user, info, now); err != nil {
				return err
			}
		}
		result, err = service.completeLogin(ctx, tx, user, method, remember, info, now)
		return err
	})
	if err != nil {
		return LoginResult{}, err
	}
	if failure != nil {
		// Un acceso a medias no sobrevive al bloqueo de la cuenta (registerFailure los cierra
		// todos, y arriba se cierra el que llegue con la cuenta ya bloqueada): quien recibe
		// este error tiene que empezar otra vez desde la contraseña.
		var locked *LockedError
		if errors.As(failure, &locked) {
			locked.SessionClosed = true
		}
		return LoginResult{}, failure
	}
	return result, nil
}

// checkSecondFactor comprueba un código de dos pasos del usuario: el de su app autenticadora
// o, si allowRecovery lo permite, uno de recuperación. Si acierta, deja anotado el consumo
// (el periodo TOTP usado, o el código de recuperación gastado) y devuelve el método.
func (service *Service) checkSecondFactor(ctx context.Context, tx pgx.Tx, user *userRecord, input string, allowRecovery bool, now time.Time) (method string, ok bool, err error) {
	code := normalizeCode(input)

	if isTOTPCode(code) {
		secret, err := service.box.Open(user.TOTPSecret, totpContext(user.ID))
		if err != nil {
			return "", false, fmt.Errorf("acceso: no se pudo abrir el secreto de dos pasos del usuario (¿cambió KONTO_DATA_KEY?): %w", err)
		}
		step, matched := verifyTOTP(secret, code, now, user.TOTPLastStep)
		if !matched {
			return "", false, nil
		}
		const update = `
			UPDATE users
			SET totp_last_step = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, update, user.ID, step); err != nil {
			return "", false, fmt.Errorf("acceso: no se pudo anotar el código usado: %w", err)
		}
		user.TOTPLastStep = step
		return methodTOTP, true, nil
	}

	if !allowRecovery {
		return "", false, nil
	}
	recovery, valid := normalizeRecoveryCode(input)
	if !valid {
		return "", false, nil
	}
	const consume = `
		UPDATE user_recovery_codes
		SET used_at = $3
		WHERE user_id = $1
		  AND code_hash = $2
		  AND used_at IS NULL`
	tag, err := tx.Exec(ctx, consume, user.ID, hashRecoveryCode(recovery), now)
	if err != nil {
		return "", false, fmt.Errorf("acceso: no se pudo revisar el código de recuperación: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return "", false, nil
	}
	return methodRecoveryCode, true, nil
}

// noteRecoveryCodeUsed deja en la bitácora que se entró con un código de recuperación y
// avisa al usuario por correo, con los códigos que le quedan.
func (service *Service) noteRecoveryCodeUsed(ctx context.Context, tx pgx.Tx, user *userRecord, info RequestInfo, now time.Time) error {
	remaining, err := countRecoveryCodes(ctx, tx, user.ID)
	if err != nil {
		return err
	}
	err = audit.Record(ctx, tx, audit.Entry{
		ClientID: user.ClientID,
		UserID:   user.ID,
		Action:   audit.ActionRecoveryCodeUsed,
		Entity:   audit.EntityUser,
		EntityID: user.ID,
		After:    map[string]any{"remaining": remaining},
		IP:       info.IP,
	})
	if err != nil {
		return err
	}
	return service.mail.Enqueue(ctx, tx, notify.RecoveryCodeUsed(user.recipient(), now, info.ipText(), remaining))
}

// countRecoveryCodes cuenta los códigos de recuperación sin usar de un usuario.
func countRecoveryCodes(ctx context.Context, tx pgx.Tx, userID string) (int, error) {
	const query = `
		SELECT count(*)
		FROM user_recovery_codes
		WHERE user_id = $1
		  AND used_at IS NULL`
	var count int
	if err := tx.QueryRow(ctx, query, userID).Scan(&count); err != nil {
		return 0, fmt.Errorf("acceso: no se pudieron contar los códigos de recuperación: %w", err)
	}
	return count, nil
}

// totpContext es el contexto con el que se cifra el secreto TOTP de un usuario: lo liga a
// ese usuario, de modo que copiado a otra fila no descifra.
func totpContext(userID string) string {
	return "user:" + userID
}

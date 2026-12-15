package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/notify"
)

// LinkInfo es lo que se le muestra a quien abre un enlace de un solo uso válido.
type LinkInfo struct {
	// Kind es el tipo de enlace: TokenInvitation o TokenPasswordReset.
	Kind string
	// Email y Name son los del usuario dueño del enlace.
	Email string
	Name  string
}

// issueToken crea un enlace de un solo uso para el usuario y anula los anteriores del mismo
// tipo que no se hayan usado: solo vale el último enlace enviado. Devuelve el token en claro,
// que va en el enlace; en la base queda su hash.
func issueToken(ctx context.Context, tx pgx.Tx, userID string, kind string, lifetime time.Duration, now time.Time) (string, time.Time, error) {
	const removePrevious = `
		DELETE FROM auth_tokens
		WHERE user_id = $1
		  AND kind = $2
		  AND used_at IS NULL`
	if _, err := tx.Exec(ctx, removePrevious, userID, kind); err != nil {
		return "", time.Time{}, fmt.Errorf("acceso: no se pudieron anular los enlaces anteriores: %w", err)
	}
	token, hash := newToken()
	expires := now.Add(lifetime)
	const insert = `
		INSERT INTO auth_tokens (
			user_id,
			kind,
			token_hash,
			expires_at,
			created_at
		)
		VALUES ($1, $2, $3, $4, $5)`
	if _, err := tx.Exec(ctx, insert, userID, kind, hash, expires, now); err != nil {
		return "", time.Time{}, fmt.Errorf("acceso: no se pudo crear el enlace: %w", err)
	}
	return token, expires, nil
}

// IssueInvitation crea el enlace de invitación de un usuario dentro de una transacción ajena
// y devuelve la dirección completa y su vencimiento. No necesita el servicio de acceso: lo
// usa «konto admin create-superadmin», que trabaja con la conexión del rol dueño.
func IssueInvitation(ctx context.Context, tx pgx.Tx, userID string, publicURL string, now time.Time) (link string, expires time.Time, err error) {
	token, expires, err := issueToken(ctx, tx, userID, TokenInvitation, InvitationLifetime, now)
	if err != nil {
		return "", time.Time{}, err
	}
	return InvitationLink(publicURL, token), expires, nil
}

// IssueInvitationTx crea el enlace de invitación de un usuario con la dirección pública y el
// reloj del servicio. Lo usa el panel del superadministrador (alta de cliente y reenvío).
func (service *Service) IssueInvitationTx(ctx context.Context, tx pgx.Tx, userID string) (link string, expires time.Time, err error) {
	return IssueInvitation(ctx, tx, userID, service.publicURL, service.now())
}

// NewInvitationLink genera un enlace de invitación sin guardarlo: devuelve la dirección
// completa, el hash del token (lo único que llega a la base), el momento de emisión y el
// vencimiento.
//
// Lo usa el titular de un cliente al invitar a sus usuarios: con su alcance no puede escribir
// en auth_tokens, así que le pasa el hash a la función konto_owner_issue_invitation de la
// base, que comprueba que quien llama es el titular y que la cuenta todavía no tiene
// credenciales (D-029).
func (service *Service) NewInvitationLink() (link string, tokenHash []byte, issued time.Time, expires time.Time) {
	token, hash := newToken()
	issued = service.now()
	return InvitationLink(service.publicURL, token), hash, issued, issued.Add(InvitationLifetime)
}

// lockToken busca un enlace vigente por su token y bloquea su fila hasta el final de la
// transacción, para que no se pueda usar dos veces a la vez. Devuelve el identificador del
// enlace y el de su usuario, o ErrInvalidToken si no existe, ya se usó o venció.
func lockToken(ctx context.Context, tx pgx.Tx, token string, kind string, now time.Time) (tokenID string, userID string, err error) {
	if !validTokenFormat(token) {
		return "", "", ErrInvalidToken
	}
	const query = `
		SELECT
			id,
			user_id
		FROM auth_tokens
		WHERE token_hash = $1
		  AND kind = $2
		  AND used_at IS NULL
		  AND expires_at > $3
		FOR UPDATE`
	err = tx.QueryRow(ctx, query, hashToken(token), kind, now).Scan(&tokenID, &userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrInvalidToken
	}
	if err != nil {
		return "", "", fmt.Errorf("acceso: no se pudo leer el enlace: %w", err)
	}
	return tokenID, userID, nil
}

// markTokenUsed deja un enlace como usado: ya no vuelve a servir.
func markTokenUsed(ctx context.Context, tx pgx.Tx, tokenID string, now time.Time) error {
	const update = `
		UPDATE auth_tokens
		SET used_at = $2
		WHERE id = $1`
	if _, err := tx.Exec(ctx, update, tokenID, now); err != nil {
		return fmt.Errorf("acceso: no se pudo marcar el enlace como usado: %w", err)
	}
	return nil
}

// linkUsable dice si el usuario está en el estado que el enlace necesita: una invitación solo
// sirve a quien todavía no la acepta, y un restablecimiento solo a una cuenta activa.
func linkUsable(user *userRecord, kind string) bool {
	if user == nil {
		return false
	}
	switch kind {
	case TokenInvitation:
		return user.Status == StatusInvited
	case TokenPasswordReset:
		return user.Status == StatusActive
	default:
		return false
	}
}

// CheckLink dice si un enlace de un solo uso sigue siendo válido y de quién es, para mostrar
// el formulario correspondiente. No lo consume.
func (service *Service) CheckLink(ctx context.Context, token string, kind string) (LinkInfo, error) {
	now := service.now()
	var info LinkInfo
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		_, userID, err := lockToken(ctx, tx, token, kind, now)
		if err != nil {
			return err
		}
		user, err := lockUserByID(ctx, tx, userID)
		if err != nil {
			return err
		}
		if !linkUsable(user, kind) {
			return ErrInvalidToken
		}
		info = LinkInfo{Kind: kind, Email: user.Email, Name: user.Name}
		return nil
	})
	if err != nil {
		return LinkInfo{}, err
	}
	return info, nil
}

// AcceptInvitation termina el alta de un usuario invitado: define su contraseña con el enlace
// de invitación, activa la cuenta y deja la sesión iniciada. El enlace prueba que quien lo
// abre recibió el correo, y la cuenta todavía no tiene verificación en dos pasos, así que no
// hace falta pedir que inicie sesión aparte.
func (service *Service) AcceptInvitation(ctx context.Context, token string, password string, info RequestInfo) (LoginResult, error) {
	if err := CheckPasswordPolicy(password); err != nil {
		return LoginResult{}, err
	}
	// El enlace se revisa antes de calcular el hash, que es costoso: un enlace inválido no
	// debe poder usarse para hacer trabajar al servidor.
	if _, err := service.CheckLink(ctx, token, TokenInvitation); err != nil {
		return LoginResult{}, err
	}
	hash, err := service.hasher.Hash(ctx, password)
	if err != nil {
		return LoginResult{}, fmt.Errorf("acceso: no se pudo calcular el hash de la contraseña: %w", err)
	}

	now := service.now()
	var result LoginResult
	var failure error
	err = service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		result, failure = LoginResult{}, nil
		tokenID, userID, err := lockToken(ctx, tx, token, TokenInvitation, now)
		if err != nil {
			return err
		}
		user, err := lockUserByID(ctx, tx, userID)
		if err != nil {
			return err
		}
		if !linkUsable(user, TokenInvitation) {
			return ErrInvalidToken
		}

		const activate = `
			UPDATE users
			SET status = 'active'
			WHERE id = $1`
		if err := setPassword(ctx, tx, user.ID, hash, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, activate, user.ID); err != nil {
			return fmt.Errorf("acceso: no se pudo activar la cuenta: %w", err)
		}
		if err := markTokenUsed(ctx, tx, tokenID, now); err != nil {
			return err
		}
		err = audit.Record(ctx, tx, audit.Entry{
			ClientID: user.ClientID,
			UserID:   user.ID,
			Action:   audit.ActionInvitationAccepted,
			Entity:   audit.EntityUser,
			EntityID: user.ID,
			IP:       info.IP,
		})
		if err != nil {
			return err
		}

		user.Status = StatusActive
		user.PasswordHash = hash
		// La cuenta ya quedó activa. Si su cliente está suspendido, no se inicia sesión: el
		// usuario verá el aviso al intentar entrar.
		if !user.canAccess() {
			failure = ErrClientSuspended
			return nil
		}
		result, err = service.completeLogin(ctx, tx, user, methodInvitation, false, info, now)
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

// RequestPasswordReset atiende «¿Olvidaste tu contraseña?»: si el correo es de una cuenta
// activa, le envía un enlace de un solo uso válido 30 minutos.
//
// Nunca dice si el correo existe: siempre devuelve nil, salvo que la dirección IP haya
// rebasado el límite de intentos. Para que no se pueda llenar de correos la bandeja de
// alguien, cada cuenta recibe como mucho tres enlaces cada 15 minutos.
func (service *Service) RequestPasswordReset(ctx context.Context, email string, info RequestInfo) error {
	email = NormalizeEmail(email)
	// Lo que no tiene forma de correo no es de ninguna cuenta: no se anota ni se busca.
	if !ValidEmail(email) {
		return nil
	}
	now := service.now()
	var failure error

	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		failure = nil
		over, err := ipOverLimit(ctx, tx, info, now)
		if err != nil {
			return err
		}
		if over {
			failure = ErrTooManyAttempts
			return nil
		}
		// Las solicitudes para un mismo correo se atienden una tras otra, exista o no la
		// cuenta: si no, varias a la vez contarían las mismas anteriores y saldrían más
		// correos que el máximo.
		if err := lockEmail(ctx, tx, email); err != nil {
			return err
		}
		previous, err := countEmailAttempts(ctx, tx, attemptResetRequest, email, now)
		if err != nil {
			return err
		}
		if _, err := recordAttempt(ctx, tx, attemptResetRequest, email, "", info, true, now); err != nil {
			return err
		}
		if previous >= ResetRequestLimit {
			return nil
		}

		user, err := lockUserByEmail(ctx, tx, email)
		if err != nil {
			return err
		}
		if user == nil || !user.canAccess() {
			return nil
		}
		token, _, err := issueToken(ctx, tx, user.ID, TokenPasswordReset, PasswordResetLifetime, now)
		if err != nil {
			return err
		}
		err = audit.Record(ctx, tx, audit.Entry{
			ClientID: user.ClientID,
			UserID:   user.ID,
			Action:   audit.ActionPasswordResetRequested,
			Entity:   audit.EntityUser,
			EntityID: user.ID,
			IP:       info.IP,
		})
		if err != nil {
			return err
		}
		message := notify.PasswordReset(user.recipient(), PasswordResetLink(service.publicURL, token), PasswordResetLifetime)
		return service.mail.Enqueue(ctx, tx, message)
	})
	if err != nil {
		return err
	}
	return failure
}

// ResetPassword define una contraseña nueva con el enlace de restablecimiento. Al hacerlo se
// cierran todas las sesiones del usuario y se olvidan sus dispositivos recordados (sección
// 5.1), y se le avisa por correo.
//
// No inicia sesión: el usuario entra después con su contraseña nueva y, si la tiene, con su
// verificación en dos pasos. El enlace del correo no sustituye al segundo factor.
//
// Si la cuenta no tiene dos pasos, de paso se quita el bloqueo por intentos fallidos: quien
// recibe el enlace ya decide la contraseña, y así el usuario puede entrar enseguida. Con dos
// pasos activos el bloqueo y el contador se conservan: de otro modo, quien controlara el
// buzón podría restablecer la contraseña una y otra vez para seguir probando códigos sin que
// el bloqueo lo frenara.
func (service *Service) ResetPassword(ctx context.Context, token string, password string, info RequestInfo) error {
	if err := CheckPasswordPolicy(password); err != nil {
		return err
	}
	if _, err := service.CheckLink(ctx, token, TokenPasswordReset); err != nil {
		return err
	}
	hash, err := service.hasher.Hash(ctx, password)
	if err != nil {
		return fmt.Errorf("acceso: no se pudo calcular el hash de la contraseña: %w", err)
	}

	now := service.now()
	return service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		tokenID, userID, err := lockToken(ctx, tx, token, TokenPasswordReset, now)
		if err != nil {
			return err
		}
		user, err := lockUserByID(ctx, tx, userID)
		if err != nil {
			return err
		}
		if !linkUsable(user, TokenPasswordReset) {
			return ErrInvalidToken
		}
		if err := setPassword(ctx, tx, user.ID, hash, now); err != nil {
			return err
		}
		if !user.TOTPEnabled {
			if err := UnlockTx(ctx, tx, user.ID); err != nil {
				return err
			}
		}
		if err := markTokenUsed(ctx, tx, tokenID, now); err != nil {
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
			Action:   audit.ActionPasswordReset,
			Entity:   audit.EntityUser,
			EntityID: user.ID,
			IP:       info.IP,
		})
		if err != nil {
			return err
		}
		return service.mail.Enqueue(ctx, tx, notify.PasswordChanged(user.recipient(), now, info.ipText(), true))
	})
}

// revokeResetLinks anula los enlaces de restablecimiento de contraseña que el usuario tenga
// sin usar. Un enlace pedido antes no debe servir después de cambiar la contraseña ni de que
// el administrador cierre las sesiones por sospecha de intrusión.
func revokeResetLinks(ctx context.Context, tx pgx.Tx, userID string) error {
	const remove = `
		DELETE FROM auth_tokens
		WHERE user_id = $1
		  AND kind = $2
		  AND used_at IS NULL`
	if _, err := tx.Exec(ctx, remove, userID, TokenPasswordReset); err != nil {
		return fmt.Errorf("acceso: no se pudieron anular los enlaces de restablecimiento: %w", err)
	}
	return nil
}

// RevokeResetLinksTx anula los enlaces de restablecimiento sin usar de un usuario, dentro de
// una transacción ajena. Lo usa el panel en «cerrar sesiones». No toca una invitación
// pendiente.
func RevokeResetLinksTx(ctx context.Context, tx pgx.Tx, userID string) error {
	return revokeResetLinks(ctx, tx, userID)
}

// RevokeLinksTx anula los enlaces de un solo uso (invitación y restablecimiento) que el
// usuario tenga sin usar, dentro de una transacción ajena. Lo usa el panel al desactivar a
// un usuario: un enlace emitido antes no debe servir si después se le reactiva.
func RevokeLinksTx(ctx context.Context, tx pgx.Tx, userID string) error {
	const remove = `
		DELETE FROM auth_tokens
		WHERE user_id = $1
		  AND used_at IS NULL`
	if _, err := tx.Exec(ctx, remove, userID); err != nil {
		return fmt.Errorf("acceso: no se pudieron anular los enlaces del usuario: %w", err)
	}
	return nil
}

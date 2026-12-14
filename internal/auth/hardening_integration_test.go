package auth

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/audit"
)

// TestStaleConfirmationIsRejected comprueba que confirmar la contraseña no basta por sí solo:
// si mientras se verificaba (Argon2id tarda) la cuenta se bloqueó, la sesión se cerró o la
// contraseña cambió, la operación de Mi cuenta ya no se aplica. Es lo que impide que una
// ráfaga de peticiones simultáneas siga probando contraseñas después del quinto fallo.
func TestStaleConfirmationIsRejected(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	request := info("203.0.113.10")
	otherHash, err := f.service.hasher.Hash(f.ctx, "girasol-celeste-31")
	if err != nil {
		t.Fatalf("no se pudo calcular el hash de prueba: %v", err)
	}

	// Lo que cambia en la cuenta mientras la operación espera su turno de verificación.
	lock := func(userID string, sessionID string) {
		f.lockAccount(userID)
	}
	closeSession := func(userID string, sessionID string) {
		const revoke = `
			UPDATE sessions
			SET revoked_at = $2
			WHERE id = $1`
		f.exec(revoke, sessionID, f.clock.Now())
	}
	changePassword := func(userID string, sessionID string) {
		const replace = `
			UPDATE users
			SET password_hash = $2
			WHERE id = $1`
		f.exec(replace, userID, otherHash)
	}

	// Las operaciones que piden la contraseña actual. Cada una dice qué deja en la bitácora
	// cuando sí se aplica.
	type operation struct {
		name   string
		action string
		run    func(identity Identity, secret string) error
	}
	operations := []operation{
		{
			name:   "cambiar la contraseña",
			action: audit.ActionPasswordChanged,
			run: func(identity Identity, secret string) error {
				return f.service.ChangePassword(f.ctx, identity, testPassword, testOtherPassword, request)
			},
		},
		{
			name:   "cambiar de app autenticadora",
			action: audit.ActionTwoFactorEnabled,
			run: func(identity Identity, secret string) error {
				_, err := f.service.BeginTwoFactorSetup(f.ctx, identity, testPassword, f.nextCode(secret), request)
				return err
			},
		},
		{
			name:   "desactivar los dos pasos",
			action: audit.ActionTwoFactorDisabled,
			run: func(identity Identity, secret string) error {
				return f.service.DisableTwoFactor(f.ctx, identity, testPassword, f.nextCode(secret), request)
			},
		},
		{
			name:   "generar códigos de recuperación",
			action: audit.ActionRecoveryCodesRegenerated,
			run: func(identity Identity, secret string) error {
				_, err := f.service.RegenerateRecoveryCodes(f.ctx, identity, testPassword, f.nextCode(secret), request)
				return err
			},
		},
	}

	// Cada cambio, con el rechazo que debe provocar.
	changes := []struct {
		name     string
		apply    func(userID string, sessionID string)
		rejected func(err error) bool
	}{
		{"bloqueo", lock, isLocked},
		{"sesión cerrada", closeSession, func(err error) bool { return errors.Is(err, ErrNotAuthenticated) }},
		{"contraseña cambiada", changePassword, func(err error) bool { return errors.Is(err, ErrWrongPassword) }},
	}

	users := 0
	for _, change := range changes {
		for _, operation := range operations {
			users++
			email := fmt.Sprintf("persona%d@example.test", users)
			_, userID := f.activeUser(email)
			first := f.login(email, testPassword, request)
			secret, _ := f.enableTwoFactor(first.Session.Identity, testPassword)
			identity := f.resolve(first.Session.Token)
			applied := f.auditCount(operation.action, userID)

			// Con el calculador ocupado, la operación lee el estado de la cuenta y se queda
			// esperando su turno para verificar la contraseña. Ahí se aplica el cambio.
			release := f.holdHasher()
			done := make(chan error, 1)
			go func() {
				done <- operation.run(identity, secret)
			}()
			settle()
			change.apply(userID, identity.SessionID)
			release()

			err := <-done
			if !change.rejected(err) {
				t.Errorf("%s, %s: la operación debía rechazarse y terminó con: %v", operation.name, change.name, err)
			}
			if got := f.auditCount(operation.action, userID); got != applied {
				t.Errorf("%s, %s: la operación no debía aplicarse", operation.name, change.name)
			}
			const pendingSecrets = `
				SELECT count(*)
				FROM users
				WHERE id = $1
				  AND totp_pending_enc IS NOT NULL`
			if f.count(pendingSecrets, userID) != 0 {
				t.Errorf("%s, %s: no debía quedar un secreto pendiente", operation.name, change.name)
			}
		}
	}
}

// isLocked dice si un error es el de cuenta bloqueada.
func isLocked(err error) bool {
	var locked *LockedError
	return errors.As(err, &locked)
}

// lockAccount bloquea una cuenta directamente en la base, sin pasar por los intentos
// fallidos: deja abiertas las sesiones y los accesos a medias que tuviera.
func (f *fixture) lockAccount(userID string) {
	f.t.Helper()
	const lock = `
		UPDATE users
		SET locked_until = $2
		WHERE id = $1`
	f.exec(lock, userID, f.clock.Now().Add(LockDuration))
}

// TestPendingAccessDoesNotSurviveLock comprueba que un acceso a medias (contraseña dada,
// falta el código) se cierra si la cuenta está bloqueada cuando llega el código, aunque el
// bloqueo no lo hubiera cerrado: hay que empezar otra vez desde la contraseña.
func TestPendingAccessDoesNotSurviveLock(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	secret, _ := f.enableTwoFactor(f.login("ana@example.test", testPassword, request).Session.Identity, testPassword)
	pending := f.login("ana@example.test", testPassword, request)
	if !pending.TwoFactorRequired {
		t.Fatalf("con dos pasos activos debía pedirse el código: %+v", pending)
	}
	const openPending = `
		SELECT count(*)
		FROM sessions
		WHERE user_id = $1
		  AND pending_2fa
		  AND revoked_at IS NULL`
	if f.count(openPending, userID) != 1 {
		t.Fatal("debía haber un acceso a medias abierto")
	}

	f.lockAccount(userID)
	_, err := f.service.VerifyTwoFactor(f.ctx, pending.Session.Token, f.nextCode(secret), false, request)
	var locked *LockedError
	if !errors.As(err, &locked) || !locked.SessionClosed {
		t.Fatalf("con la cuenta bloqueada el código no se acepta y el acceso a medias se cierra: %v", err)
	}
	if f.count(openPending, userID) != 0 {
		t.Error("el acceso a medias debía quedar cerrado en la base")
	}
	_, err = f.service.VerifyTwoFactor(f.ctx, pending.Session.Token, f.nextCode(secret), false, request)
	if !errors.Is(err, ErrNotAuthenticated) {
		t.Errorf("el acceso a medias cerrado ya no sirve: %v", err)
	}
}

// TestOutsideLockKeepsTheSession comprueba que un bloqueo provocado desde fuera no saca al
// usuario de su sesión ni cuando intenta un cambio delicado: el error le avisa del bloqueo y
// dice que su sesión sigue abierta. Si el bloqueo se produce dentro de la sesión, en cambio,
// el error avisa que quedó cerrada.
func TestOutsideLockKeepsTheSession(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	session := f.login("ana@example.test", testPassword, request)
	identity := session.Session.Identity

	// Un extraño falla cinco veces la contraseña desde otra dirección.
	var outside error
	for attempt := 0; attempt < MaxFailedAttempts; attempt++ {
		_, outside = f.service.Login(f.ctx, "ana@example.test", "contraseña-equivocada", info("198.51.100.7"))
	}
	expectLocked(t, outside, "quinto fallo desde fuera")
	var locked *LockedError
	if errors.As(outside, &locked) && locked.SessionClosed {
		t.Error("un bloqueo desde fuera no cierra ninguna sesión completa")
	}

	err := f.service.ChangePassword(f.ctx, identity, testPassword, testOtherPassword, request)
	if !errors.As(err, &locked) {
		t.Fatalf("con la cuenta bloqueada no se cambia la contraseña: %v", err)
	}
	if locked.SessionClosed {
		t.Error("la sesión del usuario no debía darse por cerrada")
	}
	f.resolve(session.Session.Token)

	// Pasado el bloqueo, cinco fallos dentro de la sesión sí la cierran.
	f.clock.Advance(LockDuration)
	for attempt := 1; attempt < MaxFailedAttempts; attempt++ {
		err := f.service.ChangePassword(f.ctx, identity, "contraseña-equivocada", testOtherPassword, request)
		if !errors.Is(err, ErrWrongPassword) {
			t.Fatalf("intento %d: se esperaba «contraseña actual incorrecta»: %v", attempt, err)
		}
	}
	err = f.service.ChangePassword(f.ctx, identity, "contraseña-equivocada", testOtherPassword, request)
	if !errors.As(err, &locked) || !locked.SessionClosed {
		t.Fatalf("el quinto fallo dentro de la sesión debía bloquear y avisar que la sesión se cerró: %v", err)
	}
	f.expectNoSession(session.Session.Token, "la sesión desde la que se falló")
}

// TestEnablingTwoFactorClosesOtherSessions comprueba que al activar la verificación en dos
// pasos se cierran las demás sesiones del usuario: ninguna presentó el segundo factor.
func TestEnablingTwoFactorClosesOtherSessions(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	current := f.login("ana@example.test", testPassword, request)
	other := f.login("ana@example.test", testPassword, info("198.51.100.7"))

	f.enableTwoFactor(current.Session.Identity, testPassword)

	if !f.resolve(current.Session.Token).TwoFactorEnabled {
		t.Error("la sesión desde la que se activó debía seguir abierta, ya con dos pasos")
	}
	f.expectNoSession(other.Session.Token, "la otra sesión después de activar los dos pasos")
	const closed = `
		SELECT count(*)
		FROM audit_log
		WHERE action = $1
		  AND user_id = $2
		  AND (after ->> 'sessions_closed')::int = 1`
	if f.count(closed, audit.ActionTwoFactorEnabled, userID) != 1 {
		t.Error("la bitácora debía decir que se cerró una sesión")
	}
}

// TestTwoFactorReplacementWithRecoveryCode comprueba que quien perdió su teléfono pero
// conserva sus códigos de recuperación puede registrar una app nueva con uno de ellos, y que
// cambiar la contraseña descarta una activación que se quedó a medias.
func TestTwoFactorReplacementWithRecoveryCode(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	session := f.login("ana@example.test", testPassword, request)
	secret, codes := f.enableTwoFactor(session.Session.Identity, testPassword)
	identity := f.resolve(session.Session.Token)

	setup, err := f.service.BeginTwoFactorSetup(f.ctx, identity, testPassword, codes[0], request)
	if err != nil {
		t.Fatalf("un código de recuperación debía bastar para iniciar el cambio: %v", err)
	}
	if got, err := f.service.Summary(f.ctx, identity); err != nil || got.RecoveryCodesRemaining != len(codes)-1 {
		t.Errorf("el código de recuperación usado debía gastarse: %+v (error: %v)", got, err)
	}
	const spent = `
		SELECT count(*)
		FROM audit_log
		WHERE action = $1
		  AND user_id = $2
		  AND after ->> 'context' = 'account'
		  AND (after ->> 'remaining')::int = $3`
	if f.count(spent, audit.ActionRecoveryCodeUsed, userID, len(codes)-1) != 1 {
		t.Error("gastar un código de recuperación dentro de la sesión debía quedar en la bitácora")
	}
	if _, err := f.service.BeginTwoFactorSetup(f.ctx, identity, testPassword, codes[0], request); !errors.Is(err, ErrInvalidCode) {
		t.Errorf("un código de recuperación no sirve dos veces: %v", err)
	}

	// La activación quedó a medias. Al cambiar la contraseña se descarta.
	if err := f.service.ChangePassword(f.ctx, identity, testPassword, testOtherPassword, request); err != nil {
		t.Fatalf("no se pudo cambiar la contraseña: %v", err)
	}
	const pendingSecrets = `
		SELECT count(*)
		FROM users
		WHERE id = $1
		  AND totp_pending_enc IS NOT NULL`
	if f.count(pendingSecrets, userID) != 0 {
		t.Error("cambiar la contraseña debía descartar la activación pendiente")
	}
	again := f.loginWithCode("ana@example.test", testOtherPassword, secret, false, request)
	_, err = f.service.ConfirmTwoFactorSetup(f.ctx, again.Session.Identity, f.nextCode(setup.Secret), request)
	if !errors.Is(err, ErrTwoFactorNotStarted) {
		t.Errorf("ya no había activación que confirmar: %v", err)
	}
}

// TestPasswordResetAndLock comprueba qué hace el restablecimiento con el bloqueo por intentos
// fallidos. Sin dos pasos lo quita, para que el usuario pueda entrar. Con dos pasos conserva
// el bloqueo y el contador: el enlace del correo no sirve para seguir probando códigos.
func TestPasswordResetAndLock(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	request := info("203.0.113.10")

	// Sin dos pasos: bloqueada, restablece y entra de inmediato.
	f.activeUser("ana@example.test")
	var lockErr error
	for attempt := 0; attempt < MaxFailedAttempts; attempt++ {
		_, lockErr = f.service.Login(f.ctx, "ana@example.test", "contraseña-equivocada", request)
	}
	expectLocked(t, lockErr, "quinto fallo de contraseña")
	if err := f.service.RequestPasswordReset(f.ctx, "ana@example.test", request); err != nil {
		t.Fatalf("no se pudo pedir el restablecimiento: %v", err)
	}
	token := f.linkToken("password_reset", "ana@example.test")
	if err := f.service.ResetPassword(f.ctx, token, testOtherPassword, request); err != nil {
		t.Fatalf("no se pudo restablecer la contraseña: %v", err)
	}
	f.login("ana@example.test", testOtherPassword, request)

	// Con dos pasos: cuatro códigos equivocados, restablece y al quinto fallo se bloquea,
	// porque el contador no volvió a cero.
	other := info("198.51.100.7")
	f.activeUser("beto@example.test")
	secret, _ := f.enableTwoFactor(f.login("beto@example.test", testPassword, other).Session.Identity, testPassword)
	pending := f.login("beto@example.test", testPassword, other)
	for attempt := 1; attempt < MaxFailedAttempts; attempt++ {
		_, err := f.service.VerifyTwoFactor(f.ctx, pending.Session.Token, f.wrongCode(secret), false, other)
		if !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("código equivocado %d: se esperaba «código incorrecto»: %v", attempt, err)
		}
	}
	if err := f.service.RequestPasswordReset(f.ctx, "beto@example.test", other); err != nil {
		t.Fatalf("no se pudo pedir el restablecimiento: %v", err)
	}
	token = f.linkToken("password_reset", "beto@example.test")
	if err := f.service.ResetPassword(f.ctx, token, testOtherPassword, other); err != nil {
		t.Fatalf("no se pudo restablecer la contraseña: %v", err)
	}
	pending = f.login("beto@example.test", testOtherPassword, other)
	_, err := f.service.VerifyTwoFactor(f.ctx, pending.Session.Token, f.wrongCode(secret), false, other)
	expectLocked(t, err, "quinto código equivocado, con un restablecimiento en medio")
	var locked *LockedError
	if errors.As(err, &locked) && !locked.SessionClosed {
		t.Error("el acceso a medias no sobrevive al bloqueo: el error debía avisarlo")
	}
}

// TestPasswordChangeRevokesResetLinks comprueba que un enlace de restablecimiento pedido
// antes deja de servir cuando el usuario cambia su contraseña desde Mi cuenta.
func TestPasswordChangeRevokesResetLinks(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	if err := f.service.RequestPasswordReset(f.ctx, "ana@example.test", request); err != nil {
		t.Fatalf("no se pudo pedir el restablecimiento: %v", err)
	}
	token := f.linkToken("password_reset", "ana@example.test")

	session := f.login("ana@example.test", testPassword, request)
	if err := f.service.ChangePassword(f.ctx, session.Session.Identity, testPassword, testOtherPassword, request); err != nil {
		t.Fatalf("no se pudo cambiar la contraseña: %v", err)
	}
	if err := f.service.ResetPassword(f.ctx, token, "otra-contraseña-larga-9", request); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("el enlace pedido antes del cambio ya no debía servir: %v", err)
	}
	f.login("ana@example.test", testOtherPassword, request)
}

// TestIPLimitCountsIPv6ByNetwork comprueba que en IPv6 el límite por dirección se cuenta por
// red /64: cambiar de dirección dentro de la misma red no lo evita.
func TestIPLimitCountsIPv6ByNetwork(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.activeUser("ana@example.test")

	for attempt := 0; attempt < IPAttemptLimit; attempt++ {
		address := netip.MustParseAddr(fmt.Sprintf("2001:db8:1:2::%x", attempt+1))
		email := fmt.Sprintf("nadie%d@example.test", attempt)
		_, err := f.service.Login(f.ctx, email, "una-contraseña-cualquiera", RequestInfo{IP: address, UserAgent: testUserAgent})
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("intento %d: se esperaba «credenciales incorrectas» y llegó: %v", attempt+1, err)
		}
	}
	sameNetwork := RequestInfo{IP: netip.MustParseAddr("2001:db8:1:2:ffff:ffff:ffff:1"), UserAgent: testUserAgent}
	if _, err := f.service.Login(f.ctx, "ana@example.test", testPassword, sameNetwork); !errors.Is(err, ErrTooManyAttempts) {
		t.Errorf("otra dirección de la misma red /64 debía toparse con el límite: %v", err)
	}
	otherNetwork := RequestInfo{IP: netip.MustParseAddr("2001:db8:1:3::1"), UserAgent: testUserAgent}
	f.login("ana@example.test", testPassword, otherNetwork)
}

// TestOversizedPasswordIsNotHashed comprueba que una contraseña más larga que el máximo se
// rechaza sin calcular nada: no puede ser la de ninguna cuenta.
func TestOversizedPasswordIsNotHashed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	session := f.login("ana@example.test", testPassword, request)
	huge := strings.Repeat("a", MaxPasswordLength+1)

	// Con el calculador ocupado, cualquier verificación se quedaría esperando su turno.
	release := f.holdHasher()
	defer release()
	started := time.Now()
	if _, err := f.service.Login(f.ctx, "ana@example.test", huge, request); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("se esperaba «credenciales incorrectas»: %v", err)
	}
	err := f.service.ChangePassword(f.ctx, session.Session.Identity, huge, testOtherPassword, request)
	if !errors.Is(err, ErrWrongPassword) {
		t.Errorf("dentro de la sesión cuenta como contraseña incorrecta: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Errorf("la contraseña enorme no debía esperar turno para verificarse (tardó %s)", elapsed)
	}
	const attempts = `
		SELECT count(*)
		FROM login_attempts
		WHERE NOT success`
	if got := f.count(attempts); got != 1 {
		t.Errorf("se anotaron %d intentos fallidos y debía ser uno (el de la sesión)", got)
	}
}

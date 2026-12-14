package auth

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// TestSessionExpiry comprueba los dos vencimientos de una sesión: 12 horas sin actividad y
// 30 días de vida aunque haya actividad.
func TestSessionExpiry(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")
	request := info("203.0.113.10")

	token := f.login("ana@example.test", testPassword, request).Session.Token
	created := f.clock.Now()

	// El último uso se anota como mucho una vez por minuto.
	const lastSeen = `
		SELECT count(*)
		FROM sessions
		WHERE user_id = $1
		  AND last_seen_at = $2`
	f.clock.Advance(30 * time.Second)
	f.resolve(token)
	if f.count(lastSeen, userID, created) != 1 {
		t.Error("a los 30 segundos no debía reescribirse el último uso")
	}
	f.clock.Advance(30 * time.Second)
	f.resolve(token)
	if f.count(lastSeen, userID, f.clock.Now()) != 1 {
		t.Error("al minuto debía anotarse el último uso")
	}

	// Con actividad cada 11 horas la sesión sigue viva.
	for visit := 0; visit < 4; visit++ {
		f.clock.Advance(11 * time.Hour)
		f.resolve(token)
	}
	f.clock.Advance(SessionIdleTimeout)
	f.resolve(token)
	f.clock.Advance(SessionIdleTimeout + time.Second)
	f.expectNoSession(token, "más de 12 horas sin actividad")

	// Con actividad constante, la sesión termina a los 30 días.
	token = f.login("ana@example.test", testPassword, request).Session.Token
	start := f.clock.Now()
	for f.clock.Now().Sub(start) < SessionMaxLifetime-6*time.Hour {
		f.clock.Advance(6 * time.Hour)
		f.resolve(token)
	}
	f.clock.Advance(6 * time.Hour)
	f.expectNoSession(token, "30 días de vida")

	for _, garbage := range []string{"", "corto", strings.Repeat("A", tokenLength)} {
		f.expectNoSession(garbage, "un valor que no es de ninguna sesión")
	}
}

// TestSessionsListAndRevoke comprueba la lista de sesiones de Mi cuenta, cerrar una, cerrar
// las demás y cerrar la actual, y que nadie puede cerrar las sesiones de otra persona.
func TestSessionsListAndRevoke(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")
	f.activeUser("beto@example.test")
	request := info("203.0.113.10")
	phoneRequest := RequestInfo{
		IP:        info("198.51.100.20").IP,
		UserAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Mobile/15E148 Safari/604.1",
	}

	laptop := f.login("ana@example.test", testPassword, request)
	phone := f.login("ana@example.test", testPassword, phoneRequest)
	stranger := f.login("beto@example.test", testPassword, request)
	identity := f.resolve(laptop.Session.Token)

	sessions, err := f.service.ListSessions(f.ctx, identity)
	if err != nil || len(sessions) != 2 {
		t.Fatalf("se esperaban las 2 sesiones de Ana: %+v (error: %v)", sessions, err)
	}
	current := 0
	for _, session := range sessions {
		if session.Current {
			current++
			if session.ID != identity.SessionID {
				t.Error("la sesión marcada como actual no es la de la consulta")
			}
		}
		if session.Device == "" {
			t.Error("cada sesión debía describir su dispositivo")
		}
		if session.IP != "203.0.113.x" && session.IP != "198.51.100.x" {
			t.Errorf("la dirección IP debía mostrarse aproximada y llegó %q", session.IP)
		}
	}
	if current != 1 {
		t.Errorf("exactamente una sesión debía marcarse como actual (hay %d)", current)
	}

	// Nadie cierra sesiones ajenas.
	if err := f.service.RevokeSession(f.ctx, identity, stranger.Session.Identity.SessionID, request); !errors.Is(err, ErrNotFound) {
		t.Errorf("cerrar la sesión de otra persona debía responder «no encontrado»: %v", err)
	}
	if err := f.service.RevokeSession(f.ctx, identity, "no-es-un-identificador", request); !errors.Is(err, ErrNotFound) {
		t.Errorf("un identificador inválido debía responder «no encontrado»: %v", err)
	}
	f.resolve(stranger.Session.Token)

	if err := f.service.RevokeSession(f.ctx, identity, phone.Session.Identity.SessionID, request); err != nil {
		t.Fatalf("no se pudo cerrar la sesión del teléfono: %v", err)
	}
	f.expectNoSession(phone.Session.Token, "la sesión cerrada desde Mi cuenta")
	if err := f.service.RevokeSession(f.ctx, identity, phone.Session.Identity.SessionID, request); !errors.Is(err, ErrNotFound) {
		t.Errorf("una sesión ya cerrada no se cierra otra vez: %v", err)
	}

	second := f.login("ana@example.test", testPassword, phoneRequest)
	third := f.login("ana@example.test", testPassword, phoneRequest)
	closed, err := f.service.RevokeOtherSessions(f.ctx, identity, request)
	if err != nil || closed != 2 {
		t.Fatalf("debían cerrarse las otras 2 sesiones: %d (error: %v)", closed, err)
	}
	f.expectNoSession(second.Session.Token, "otra sesión")
	f.expectNoSession(third.Session.Token, "otra sesión")
	f.resolve(laptop.Session.Token)

	if err := f.service.Logout(f.ctx, identity, request); err != nil {
		t.Fatalf("no se pudo cerrar la sesión actual: %v", err)
	}
	f.expectNoSession(laptop.Session.Token, "la sesión cerrada")
	f.resolve(stranger.Session.Token)

	for action, want := range map[string]int{
		"auth.session_revoked":        1,
		"auth.other_sessions_revoked": 1,
		"auth.logout":                 1,
	} {
		if got := f.auditCount(action, userID); got != want {
			t.Errorf("bitácora: %d registros de %s y debían ser %d", got, action, want)
		}
	}
}

// longCommonPassword devuelve una contraseña de la lista de las más comunes que cumple el
// largo mínimo, para probar que la lista se aplica y no solo el largo.
func longCommonPassword(t *testing.T) string {
	t.Helper()
	for password := range commonPasswords() {
		if len(password) >= MinPasswordLength && len(password) <= MaxPasswordLength {
			return password
		}
	}
	t.Fatal("la lista de contraseñas comunes no trae ninguna con el largo mínimo")
	return ""
}

// TestChangePassword comprueba el cambio de contraseña desde Mi cuenta: pide la actual,
// aplica las reglas, cierra todas las sesiones y avisa por correo.
func TestChangePassword(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	session := f.login("ana@example.test", testPassword, request)
	other := f.login("ana@example.test", testPassword, request)
	identity := session.Session.Identity

	var policy *PolicyError
	rejected := map[string]string{
		"demasiado corta":     "corta",
		"de las más comunes":  strings.ToUpper(longCommonPassword(t)),
		"igual a la actual":   testPassword,
		"demasiado larga":     strings.Repeat("a", MaxPasswordLength+1),
		"de nueve caracteres": "ñandúñand",
		"vacía (sin ninguna)": "",
	}
	for reason, candidate := range rejected {
		err := f.service.ChangePassword(f.ctx, identity, testPassword, candidate, request)
		if !errors.As(err, &policy) {
			t.Errorf("una contraseña %s debía rechazarse por las reglas: %v", reason, err)
		}
	}
	if err := f.service.ChangePassword(f.ctx, identity, "contraseña-equivocada", testOtherPassword, request); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("sin la contraseña actual no se cambia: %v", err)
	}
	f.resolve(session.Session.Token)

	f.clock.Advance(time.Hour)
	if err := f.service.ChangePassword(f.ctx, identity, testPassword, testOtherPassword, request); err != nil {
		t.Fatalf("no se pudo cambiar la contraseña: %v", err)
	}
	f.expectNoSession(session.Session.Token, "la sesión actual después de cambiar la contraseña")
	f.expectNoSession(other.Session.Token, "otra sesión después de cambiar la contraseña")

	if _, err := f.service.Login(f.ctx, "ana@example.test", testPassword, request); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("la contraseña anterior debía dejar de valer: %v", err)
	}
	f.login("ana@example.test", testOtherPassword, request)

	if f.mailCount("password_changed", "ana@example.test") != 1 || f.auditCount("auth.password_changed", userID) != 1 {
		t.Error("el cambio debía avisarse por correo y quedar en la bitácora")
	}
	const changedAt = `
		SELECT count(*)
		FROM users
		WHERE id = $1
		  AND password_changed_at = $2`
	if f.count(changedAt, userID, f.clock.Now()) != 1 {
		t.Error("debía anotarse la fecha del cambio de contraseña")
	}
}

// TestFailuresInsideSessionCloseEverything comprueba que cinco fallos al confirmar la
// contraseña dentro de una sesión bloquean la cuenta y cierran todas sus sesiones: la sesión
// desde la que se falla es sospechosa.
func TestFailuresInsideSessionCloseEverything(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	session := f.login("ana@example.test", testPassword, request)
	other := f.login("ana@example.test", testPassword, request)
	identity := session.Session.Identity

	for attempt := 1; attempt < MaxFailedAttempts; attempt++ {
		err := f.service.ChangePassword(f.ctx, identity, "contraseña-equivocada", testOtherPassword, request)
		if !errors.Is(err, ErrWrongPassword) {
			t.Fatalf("intento %d: se esperaba «contraseña actual incorrecta»: %v", attempt, err)
		}
	}
	err := f.service.ChangePassword(f.ctx, identity, "contraseña-equivocada", testOtherPassword, request)
	expectLocked(t, err, "quinto fallo dentro de la sesión")

	f.expectNoSession(session.Session.Token, "la sesión desde la que se falló")
	f.expectNoSession(other.Session.Token, "las demás sesiones")
	if f.mailCount("account_locked", "ana@example.test") != 1 {
		t.Error("el bloqueo debía avisarse por correo")
	}
	// La contraseña no cambió.
	f.clock.Advance(LockDuration)
	f.login("ana@example.test", testPassword, request)
}

// issueInvitation crea el enlace de invitación de un usuario, como lo hace el panel, y
// devuelve su token.
func (f *fixture) issueInvitation(userID string) string {
	f.t.Helper()
	var link string
	err := f.database.App.InPlatform(f.ctx, func(tx pgx.Tx) error {
		var err error
		link, _, err = f.service.IssueInvitationTx(f.ctx, tx, userID)
		return err
	})
	if err != nil {
		f.t.Fatalf("no se pudo crear la invitación: %v", err)
	}
	if !strings.HasPrefix(link, testPublicURL+"/invitacion#token=") {
		f.t.Fatalf("el enlace de invitación no tiene la forma esperada: %s", link)
	}
	match := linkTokenPattern.FindStringSubmatch(link)
	if match == nil {
		f.t.Fatalf("el enlace de invitación no trae un token: %s", link)
	}
	return match[1]
}

// TestInvitationFlow recorre la invitación: el enlace muestra de quién es, define la
// contraseña, activa la cuenta, deja la sesión iniciada y no sirve dos veces.
func TestInvitationFlow(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	clientID := f.createClient("Familia Robles", false)
	userID := f.createUser(userOptions{Email: "rosa@example.test", Name: "Rosa Robles", ClientID: clientID, IsOwner: true})
	request := info("203.0.113.10")

	first := f.issueInvitation(userID)
	shown, err := f.service.CheckLink(f.ctx, first, TokenInvitation)
	if err != nil || shown.Email != "rosa@example.test" || shown.Name != "Rosa Robles" || shown.Kind != TokenInvitation {
		t.Fatalf("el enlace debía mostrar a quién invita: %+v (error: %v)", shown, err)
	}
	if _, err := f.service.CheckLink(f.ctx, first, TokenPasswordReset); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("una invitación no vale como enlace de restablecimiento: %v", err)
	}
	if err := f.service.ResetPassword(f.ctx, first, testPassword, request); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("una invitación no restablece contraseñas: %v", err)
	}

	// Antes de aceptar, la cuenta no tiene contraseña con la cual entrar.
	if _, err := f.service.Login(f.ctx, "rosa@example.test", testPassword, request); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("una cuenta invitada todavía no puede iniciar sesión: %v", err)
	}
	if err := f.service.RequestPasswordReset(f.ctx, "rosa@example.test", request); err != nil {
		t.Fatal(err)
	}
	if f.mailCount("password_reset", "rosa@example.test") != 0 {
		t.Error("a una cuenta que no ha aceptado su invitación no se le manda restablecimiento")
	}

	// Una contraseña que no cumple las reglas no consume el enlace.
	var policy *PolicyError
	if _, err := f.service.AcceptInvitation(f.ctx, first, "corta", request); !errors.As(err, &policy) {
		t.Fatalf("la contraseña debía rechazarse por las reglas: %v", err)
	}
	if _, err := f.service.CheckLink(f.ctx, first, TokenInvitation); err != nil {
		t.Fatalf("el enlace debía seguir vigente: %v", err)
	}

	// Reenviar la invitación anula el enlace anterior.
	second := f.issueInvitation(userID)
	if _, err := f.service.AcceptInvitation(f.ctx, first, testPassword, request); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("el enlace anterior debía dejar de valer: %v", err)
	}

	accepted, err := f.service.AcceptInvitation(f.ctx, second, testPassword, request)
	if err != nil {
		t.Fatalf("no se pudo aceptar la invitación: %v", err)
	}
	if accepted.TwoFactorRequired || accepted.DeviceToken == "" {
		t.Errorf("al aceptar debía quedar la sesión iniciada: %+v", accepted)
	}
	identity := f.resolve(accepted.Session.Token)
	if identity.UserID != userID || !identity.IsClientOwner || identity.ClientName != "Familia Robles" {
		t.Errorf("la sesión no es de la persona invitada: %+v", identity)
	}

	if _, err := f.service.AcceptInvitation(f.ctx, second, testOtherPassword, request); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("el enlace es de un solo uso: %v", err)
	}
	if _, err := f.service.CheckLink(f.ctx, second, TokenInvitation); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("un enlace usado ya no se muestra como válido: %v", err)
	}
	// El navegador donde se aceptó la invitación ya quedó anotado como conocido.
	browser := request
	browser.DeviceToken = accepted.DeviceToken
	f.login("rosa@example.test", testPassword, browser)

	if f.auditCount("auth.invitation_accepted", userID) != 1 {
		t.Error("aceptar la invitación debía quedar en la bitácora")
	}
	if f.mailCount("new_device", "rosa@example.test") != 0 {
		t.Error("el primer acceso de la cuenta no es «un dispositivo nuevo»")
	}
	const storedToken = `
		SELECT count(*)
		FROM auth_tokens
		WHERE user_id = $1
		  AND token_hash = $2
		  AND used_at IS NOT NULL`
	if f.count(storedToken, userID, hashToken(second)) != 1 {
		t.Error("en la base debía quedar el hash del token, marcado como usado")
	}
}

// TestInvitationExpiresAndRejectsGarbage comprueba la vigencia de 48 horas y que un valor
// inventado nunca pasa por enlace.
func TestInvitationExpiresAndRejectsGarbage(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	clientID := f.createClient("Familia Robles", false)
	userID := f.createUser(userOptions{Email: "rosa@example.test", ClientID: clientID, IsOwner: true})
	request := info("203.0.113.10")

	token := f.issueInvitation(userID)
	f.clock.Advance(InvitationLifetime - time.Second)
	if _, err := f.service.CheckLink(f.ctx, token, TokenInvitation); err != nil {
		t.Fatalf("un segundo antes de las 48 horas el enlace debía valer: %v", err)
	}
	f.clock.Advance(time.Second)
	if _, err := f.service.CheckLink(f.ctx, token, TokenInvitation); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("a las 48 horas el enlace debía vencer: %v", err)
	}
	if _, err := f.service.AcceptInvitation(f.ctx, token, testPassword, request); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("un enlace vencido no activa la cuenta: %v", err)
	}

	invented, _ := newToken()
	for _, garbage := range []string{"", "abc", invented, token + "x"} {
		if _, err := f.service.CheckLink(f.ctx, garbage, TokenInvitation); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("el valor %q no debía pasar por enlace: %v", garbage, err)
		}
	}
	if _, err := f.service.CheckLink(f.ctx, f.issueInvitation(userID), "otro_tipo"); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("un tipo de enlace desconocido no es válido: %v", err)
	}
}

// TestInvitationOfSuspendedClient comprueba que aceptar la invitación de un cliente
// suspendido deja definida la contraseña pero no inicia sesión.
func TestInvitationOfSuspendedClient(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	clientID := f.createClient("Familia Robles", false)
	userID := f.createUser(userOptions{Email: "rosa@example.test", ClientID: clientID, IsOwner: true})
	const suspend = `
		UPDATE clients
		SET status = 'suspended'
		WHERE id = $1`
	f.exec(suspend, clientID)

	_, err := f.service.AcceptInvitation(f.ctx, f.issueInvitation(userID), testPassword, info("203.0.113.10"))
	if !errors.Is(err, ErrClientSuspended) {
		t.Fatalf("debía avisarse que el cliente está suspendido: %v", err)
	}
	const sessions = `
		SELECT count(*)
		FROM sessions
		WHERE user_id = $1`
	if f.count(sessions, userID) != 0 {
		t.Error("no debía crearse ninguna sesión")
	}
	const active = `
		SELECT count(*)
		FROM users
		WHERE id = $1
		  AND status = 'active'
		  AND password_hash IS NOT NULL`
	if f.count(active, userID) != 1 {
		t.Error("la cuenta debía quedar activa y con contraseña")
	}
}

// TestInvitationIsAcceptedOnce comprueba que el mismo enlace abierto a la vez desde dos
// lugares solo se acepta una vez.
func TestInvitationIsAcceptedOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	clientID := f.createClient("Familia Robles", false)
	userID := f.createUser(userOptions{Email: "rosa@example.test", ClientID: clientID, IsOwner: true})
	token := f.issueInvitation(userID)

	const parallel = 6
	failures := make([]error, parallel)
	var group sync.WaitGroup
	for index := 0; index < parallel; index++ {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			_, failures[index] = f.service.AcceptInvitation(f.ctx, token, testPassword, info("203.0.113.10"))
		}(index)
	}
	group.Wait()

	accepted := 0
	for _, err := range failures {
		switch {
		case err == nil:
			accepted++
		case !errors.Is(err, ErrInvalidToken):
			t.Errorf("respuesta inesperada: %v", err)
		}
	}
	if accepted != 1 {
		t.Errorf("la invitación se aceptó %d veces y debía aceptarse exactamente una", accepted)
	}
}

// TestPasswordResetFlow recorre el restablecimiento: el correo trae un enlace de un solo
// uso; al usarlo se define la contraseña, se cierran las sesiones y se vuelve a pedir el
// código en los dispositivos recordados. No inicia sesión, y con dos pasos activos tampoco
// quita el bloqueo por intentos fallidos.
func TestPasswordResetFlow(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	secret, _ := f.enableTwoFactor(f.login("ana@example.test", testPassword, request).Session.Identity, testPassword)
	remembered := f.loginWithCode("ana@example.test", testPassword, secret, true, request)
	browser := request
	browser.TrustedToken = remembered.Trusted.Token

	// Un correo sin cuenta recibe la misma respuesta y ningún correo.
	if err := f.service.RequestPasswordReset(f.ctx, "nadie@example.test", request); err != nil {
		t.Fatalf("pedir el restablecimiento de un correo sin cuenta no debía fallar: %v", err)
	}
	const outbox = `
		SELECT count(*)
		FROM email_outbox
		WHERE kind = 'password_reset'`
	if f.count(outbox) != 0 {
		t.Fatal("no debía salir ningún correo para una cuenta que no existe")
	}

	if err := f.service.RequestPasswordReset(f.ctx, " ANA@example.test ", request); err != nil {
		t.Fatalf("no se pudo pedir el restablecimiento: %v", err)
	}
	if f.mailCount("password_reset", "ana@example.test") != 1 {
		t.Fatal("debía salir el correo con el enlace")
	}
	if !strings.Contains(f.lastMailText("password_reset", "ana@example.test"), testPublicURL+"/restablecer#token=") {
		t.Error("el correo debía traer el enlace de restablecimiento")
	}
	token := f.linkToken("password_reset", "ana@example.test")
	if _, err := f.service.CheckLink(f.ctx, token, TokenPasswordReset); err != nil {
		t.Fatalf("el enlace debía ser válido: %v", err)
	}
	if _, err := f.service.AcceptInvitation(f.ctx, token, testOtherPassword, request); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("un enlace de restablecimiento no vale como invitación: %v", err)
	}

	// La cuenta se bloquea por intentos fallidos. Tiene dos pasos activos, así que el
	// restablecimiento no la desbloquea: el enlace del correo no sirve para seguir probando.
	var lockErr error
	for attempt := 0; attempt < MaxFailedAttempts; attempt++ {
		_, lockErr = f.service.Login(f.ctx, "ana@example.test", "contraseña-equivocada", request)
	}
	expectLocked(t, lockErr, "quinto fallo")

	var policy *PolicyError
	if err := f.service.ResetPassword(f.ctx, token, "corta", request); !errors.As(err, &policy) {
		t.Fatalf("la contraseña debía rechazarse por las reglas: %v", err)
	}
	if err := f.service.ResetPassword(f.ctx, token, testOtherPassword, request); err != nil {
		t.Fatalf("no se pudo restablecer la contraseña: %v", err)
	}
	f.expectNoSession(remembered.Session.Token, "las sesiones después de restablecer la contraseña")
	if err := f.service.ResetPassword(f.ctx, token, "otra-contraseña-larga-9", request); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("el enlace es de un solo uso: %v", err)
	}
	_, err := f.service.Login(f.ctx, "ana@example.test", testOtherPassword, browser)
	expectLocked(t, err, "contraseña nueva con el bloqueo todavía vigente")
	f.clock.Advance(LockDuration)

	if _, err := f.service.Login(f.ctx, "ana@example.test", testPassword, browser); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("la contraseña anterior debía dejar de valer: %v", err)
	}
	// El enlace del correo no sustituye al segundo factor, y el dispositivo ya no está recordado.
	if !f.login("ana@example.test", testOtherPassword, browser).TwoFactorRequired {
		t.Error("después de restablecer la contraseña debía pedirse el código")
	}
	f.loginWithCode("ana@example.test", testOtherPassword, secret, false, request)

	if f.mailCount("password_changed", "ana@example.test") != 1 {
		t.Error("el restablecimiento debía avisarse por correo")
	}
	if f.auditCount("auth.password_reset_requested", userID) != 1 || f.auditCount("auth.password_reset", userID) != 1 {
		t.Error("la solicitud y el restablecimiento debían quedar en la bitácora")
	}
}

// TestPasswordResetLimitsAndExpiry comprueba el máximo de tres correos por cuenta cada 15
// minutos, que cada enlace nuevo anula el anterior, la vigencia de 30 minutos y que las
// cuentas que no pueden entrar no reciben enlace.
func TestPasswordResetLimitsAndExpiry(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	clientID, _ := f.activeUser("ana@example.test")
	request := info("203.0.113.10")

	ask := func(email string) {
		t.Helper()
		if err := f.service.RequestPasswordReset(f.ctx, email, request); err != nil {
			t.Fatalf("la solicitud de %s no debía fallar: %v", email, err)
		}
	}

	ask("ana@example.test")
	first := f.linkToken("password_reset", "ana@example.test")
	f.clock.Advance(time.Minute)
	ask("ana@example.test")
	second := f.linkToken("password_reset", "ana@example.test")
	if first == second {
		t.Fatal("cada solicitud debía generar un enlace distinto")
	}
	if _, err := f.service.CheckLink(f.ctx, first, TokenPasswordReset); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("solo vale el último enlace enviado: %v", err)
	}
	f.clock.Advance(time.Minute)
	ask("ana@example.test")
	f.clock.Advance(time.Minute)
	ask("ana@example.test")
	if got := f.mailCount("password_reset", "ana@example.test"); got != ResetRequestLimit {
		t.Fatalf("salieron %d correos y el máximo en 15 minutos es %d", got, ResetRequestLimit)
	}

	f.clock.Advance(AttemptWindow)
	ask("ana@example.test")
	if got := f.mailCount("password_reset", "ana@example.test"); got != ResetRequestLimit+1 {
		t.Fatalf("pasada la ventana debía salir otro correo (van %d)", got)
	}

	token := f.linkToken("password_reset", "ana@example.test")
	f.clock.Advance(PasswordResetLifetime - time.Second)
	if _, err := f.service.CheckLink(f.ctx, token, TokenPasswordReset); err != nil {
		t.Fatalf("un segundo antes de los 30 minutos el enlace debía valer: %v", err)
	}
	f.clock.Advance(time.Second)
	if err := f.service.ResetPassword(f.ctx, token, testOtherPassword, request); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("a los 30 minutos el enlace debía vencer: %v", err)
	}

	// Cuentas que no pueden entrar: desactivada y de un cliente suspendido.
	disabledID := f.createUser(userOptions{Email: "dora@example.test", ClientID: clientID, Password: testPassword})
	const disable = `
		UPDATE users
		SET status = 'disabled'
		WHERE id = $1`
	f.exec(disable, disabledID)
	ask("dora@example.test")
	if f.mailCount("password_reset", "dora@example.test") != 0 {
		t.Error("una cuenta desactivada no recibe enlace")
	}

	suspendedClient := f.createClient("Familia Suspendida", false)
	f.createUser(userOptions{Email: "saul@example.test", ClientID: suspendedClient, Password: testPassword, IsOwner: true})
	const suspend = `
		UPDATE clients
		SET status = 'suspended'
		WHERE id = $1`
	f.exec(suspend, suspendedClient)
	ask("saul@example.test")
	if f.mailCount("password_reset", "saul@example.test") != 0 {
		t.Error("una cuenta de un cliente suspendido no recibe enlace")
	}

	// Un enlace emitido antes de desactivar la cuenta deja de servir.
	f.clock.Advance(AttemptWindow)
	ask("ana@example.test")
	pending := f.linkToken("password_reset", "ana@example.test")
	const disableByEmail = `
		UPDATE users
		SET status = 'disabled'
		WHERE email = $1`
	f.exec(disableByEmail, "ana@example.test")
	if err := f.service.ResetPassword(f.ctx, pending, testOtherPassword, request); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("el enlace de una cuenta desactivada no debía servir: %v", err)
	}
}

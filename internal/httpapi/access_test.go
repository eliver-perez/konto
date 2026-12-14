package httpapi_test

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/auth"
)

// TestSecurityHeadersAndRouting comprueba que toda respuesta lleva los encabezados de seguridad y que la API
// responde sus rutas mientras lo demás pasa al frontend.
func TestSecurityHeadersAndRouting(t *testing.T) {
	t.Parallel()
	static := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("frontend"))
	})
	f := newFixtureWith(t, settings{static: static})
	b := f.newBrowser()

	expected := map[string]string{
		"X-Content-Type-Options":       "nosniff",
		"Referrer-Policy":              "same-origin",
		"X-Frame-Options":              "DENY",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Strict-Transport-Security":    "max-age=31536000",
	}
	checkHeaders := func(answer *response) {
		t.Helper()
		for name, want := range expected {
			if got := answer.header.Get(name); got != want {
				t.Errorf("%s: %s = %q, se esperaba %q", answer.summary, name, got, want)
			}
		}
		policy := answer.header.Get("Content-Security-Policy")
		if !strings.Contains(policy, "default-src 'self'") || !strings.Contains(policy, "frame-ancestors 'none'") {
			t.Errorf("%s: falta la política de contenido: %q", answer.summary, policy)
		}
		if answer.header.Get("Permissions-Policy") == "" {
			t.Errorf("%s: falta Permissions-Policy", answer.summary)
		}
		if len(answer.header.Get("X-Request-Id")) != 16 {
			t.Errorf("%s: falta el identificador de la petición", answer.summary)
		}
	}

	// El frontend y la API llevan los mismos encabezados de seguridad.
	page := b.get("/cualquier/pantalla").expect(http.StatusOK)
	checkHeaders(page)
	if string(page.body) != "frontend" {
		t.Errorf("lo que no es /api/ lo atiende el frontend: %q", page.body)
	}
	if page.header.Get("Cache-Control") == "no-store" {
		t.Errorf("la regla de no guardar en caché es solo de la API")
	}

	var health struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}
	answer := b.get("/api/v1/health").expect(http.StatusOK)
	answer.decode(&health)
	checkHeaders(answer)
	if health.Status != "ok" || health.Version == "" {
		t.Errorf("el estado del servicio no es el esperado: %+v", health)
	}
	if got := answer.header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("las respuestas de la API no se guardan en caché: %q", got)
	}

	// Una ruta de la API que no existe es un error en JSON, nunca la página del frontend.
	missing := b.get("/api/v1/no-existe")
	missing.expectError(http.StatusNotFound, "not_found")
	checkHeaders(missing)
	b.get("/api/").expectError(http.StatusNotFound, "not_found")
	b.do(http.MethodPut, "/api/v1/auth/login", map[string]string{}).expectError(http.StatusNotFound, "not_found")
	b.do(http.MethodDelete, "/api/v1/auth/session", nil).expectError(http.StatusNotFound, "not_found")

	// Sin sesión, el estado es una respuesta normal y no un error.
	state := b.session()
	if state.Authenticated || state.PendingTwoFactor || state.CSRFToken != "" || state.User != nil || state.Client != nil {
		t.Errorf("un navegador sin sesión no debe recibir datos: %+v", state)
	}
}

// TestOriginIsRequiredToModifyData comprueba que una petición que modifica datos se rechaza si no
// viene del propio Konto: es la defensa de las rutas que todavía no tienen sesión.
func TestOriginIsRequiredToModifyData(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	credentials := map[string]string{"email": "nadie@example.test", "password": testPassword}

	rejected := []struct {
		name   string
		origin string
		fetch  string
	}{
		{"sin origen", "", ""},
		{"otro sitio", "https://malo.example.test", ""},
		{"un servidor local", "http://localhost:5173", ""},
		{"origen nulo", "null", ""},
		{"sin origen y desde otro sitio", "", "cross-site"},
	}
	for _, test := range rejected {
		b := f.newBrowser()
		b.origin = test.origin
		if test.fetch != "" {
			b.headers["Sec-Fetch-Site"] = test.fetch
		}
		b.post("/api/v1/auth/login", credentials).expectError(http.StatusForbidden, "origin_not_allowed")
	}
	if attempts := f.count(`SELECT count(*) FROM login_attempts`); attempts != 0 {
		t.Errorf("una petición de otro origen no debe llegar a probar la contraseña: %d intentos", attempts)
	}

	// Desde el propio Konto la petición pasa y la rechaza el acceso, no la puerta.
	b := f.newBrowser()
	b.post("/api/v1/auth/login", credentials).expectError(http.StatusUnauthorized, "invalid_credentials")

	sameOrigin := f.newBrowser()
	sameOrigin.origin = ""
	sameOrigin.headers["Sec-Fetch-Site"] = "same-origin"
	sameOrigin.post("/api/v1/auth/login", credentials).expectError(http.StatusUnauthorized, "invalid_credentials")

	// Leer no exige origen.
	reader := f.newBrowser()
	reader.origin = ""
	reader.get("/api/v1/auth/session").expect(http.StatusOK)
}

// TestDevelopmentAcceptsLocalOriginsAndPlainCookies comprueba que en desarrollo se aceptan los
// orígenes locales y que las cookies van sin prefijo __Host- ni Secure, porque no hay HTTPS.
func TestDevelopmentAcceptsLocalOriginsAndPlainCookies(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, settings{development: true})
	b := f.newBrowser()
	b.origin = "http://127.0.0.1:8720"
	accepted := b.post("/api/v1/auth/invitation/accept", map[string]string{
		"token":    f.superadminToken(adminEmail, "Raíz Admin"),
		"password": testPassword,
	}).expect(http.StatusOK)

	cookie := accepted.setCookie("", "konto_session")
	if cookie == nil {
		t.Fatalf("en desarrollo la cookie de sesión no lleva prefijo: %v", accepted.header.Values("Set-Cookie"))
	}
	if cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Errorf("atributos inesperados de la cookie en desarrollo: %+v", cookie)
	}
	if accepted.header.Get("Strict-Transport-Security") != "" {
		t.Errorf("en desarrollo no se manda Strict-Transport-Security")
	}
	if !b.session().Authenticated {
		t.Errorf("la sesión debía quedar iniciada")
	}

	foreign := f.newBrowser()
	foreign.origin = "https://malo.example.test"
	foreign.post("/api/v1/auth/logout", nil).expectError(http.StatusForbidden, "origin_not_allowed")
}

// TestInvitationLoginAndLogout recorre el camino de un titular: aceptar la invitación del correo,
// entrar con su contraseña y cerrar sesión, con el token CSRF en cada paso.
func TestInvitationLoginAndLogout(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	client := f.createClient(admin, "Familia Pérez", "ana@example.test")

	// La titular abre el enlace del correo: primero se revisa y luego se acepta.
	token := f.mailToken("invitation", "ana@example.test")
	b := f.newBrowser()
	b.remote = "198.51.100.20:40000"
	var link struct {
		Kind  string `json:"kind"`
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	b.post("/api/v1/auth/link/check", map[string]string{"token": token, "kind": "invitation"}).
		expect(http.StatusOK).
		decode(&link)
	if link.Kind != "invitation" || link.Email != "ana@example.test" || link.Name != "Titular de Familia Pérez" {
		t.Errorf("el enlace no describe a su dueña: %+v", link)
	}
	b.post("/api/v1/auth/invitation/accept", map[string]string{"token": token, "password": "corta"}).
		expectError(http.StatusBadRequest, "validation_failed")

	accepted := b.post("/api/v1/auth/invitation/accept", map[string]string{"token": token, "password": testPassword}).
		expect(http.StatusOK)
	var state sessionState
	accepted.decode(&state)
	if !state.Authenticated || state.PendingTwoFactor || state.MustEnableTwoFactor || state.CSRFToken == "" {
		t.Fatalf("la invitación aceptada debía dejar la sesión iniciada: %+v", state)
	}
	if state.User == nil || state.User.Email != "ana@example.test" || !state.User.IsClientOwner || state.User.IsSuperadmin {
		t.Errorf("el usuario de la sesión no es la titular: %+v", state.User)
	}
	if state.Client == nil || state.Client.ID != client.ID || state.Client.Name != "Familia Pérez" || state.Client.Timezone != "America/Monterrey" {
		t.Errorf("el cliente de la sesión no es el esperado: %+v", state.Client)
	}

	// Atributos de las cookies (sección 5.2).
	session := accepted.setCookie(f.prefix, "konto_session")
	if session == nil {
		t.Fatalf("falta la cookie de sesión: %v", accepted.header.Values("Set-Cookie"))
	}
	if !session.HttpOnly || !session.Secure || session.SameSite != http.SameSiteLaxMode || session.Path != "/" || session.Domain != "" {
		t.Errorf("la cookie de sesión no tiene los atributos esperados: %+v", session)
	}
	if len(session.Value) != 43 {
		t.Errorf("el token de sesión debe ser de 32 bytes al azar: %d caracteres", len(session.Value))
	}
	if life := session.Expires.Sub(f.clock.Now()); life > auth.SessionMaxLifetime || life < auth.SessionMaxLifetime-time.Minute {
		t.Errorf("la cookie de sesión debe durar lo que la sesión: %v", life)
	}
	device := accepted.setCookie(f.prefix, "konto_device")
	if device == nil || !device.HttpOnly || !device.Secure {
		t.Errorf("falta la marca de navegador conocido o sus atributos: %+v", device)
	}
	if accepted.setCookie(f.prefix, "konto_trusted") != nil {
		t.Errorf("sin pedirlo no se recuerda el dispositivo")
	}
	if strings.Contains(string(accepted.body), session.Value) {
		t.Errorf("el token de sesión solo viaja en la cookie, no en el cuerpo")
	}

	// El enlace ya se usó.
	other := f.newBrowser()
	other.post("/api/v1/auth/link/check", map[string]string{"token": token, "kind": "invitation"}).
		expectError(http.StatusBadRequest, "invalid_link")
	other.post("/api/v1/auth/invitation/accept", map[string]string{"token": token, "password": testPassword}).
		expectError(http.StatusBadRequest, "invalid_link")

	// El estado se puede volver a pedir (al recargar la página) y trae el mismo token CSRF.
	if again := b.session(); again.CSRFToken != state.CSRFToken || !again.Authenticated {
		t.Errorf("el estado de la sesión debe conservarse: %+v", again)
	}

	// Cerrar sesión exige el token CSRF.
	csrf := b.csrf
	b.csrf = ""
	b.post("/api/v1/auth/logout", nil).expectError(http.StatusForbidden, "csrf_failed")
	b.csrf = "no-es-el-token"
	b.post("/api/v1/auth/logout", nil).expectError(http.StatusForbidden, "csrf_failed")
	b.csrf = csrf
	if !b.session().Authenticated {
		t.Fatalf("un cierre de sesión rechazado no debe cerrar nada")
	}
	closed := b.post("/api/v1/auth/logout", nil).expect(http.StatusNoContent)
	if cleared := closed.setCookie(f.prefix, "konto_session"); cleared == nil || cleared.MaxAge >= 0 {
		t.Errorf("al cerrar sesión se borra la cookie: %+v", cleared)
	}
	if b.cookie("konto_session") != "" || b.session().Authenticated {
		t.Errorf("después de cerrar sesión no debe quedar acceso")
	}
	stale := f.newBrowser()
	stale.cookies[f.prefix+"konto_session"] = session.Value
	if stale.session().Authenticated {
		t.Errorf("la sesión cerrada no debe servir desde otro navegador")
	}
	if stale.cookie("konto_session") != "" {
		t.Errorf("una cookie de sesión que ya no sirve se le quita al navegador")
	}
	// Sin sesión, cerrar sesión no es un error.
	b.post("/api/v1/auth/logout", nil).expect(http.StatusNoContent)

	// Inicio de sesión: datos incompletos, credenciales malas y acceso correcto.
	incomplete := b.post("/api/v1/auth/login", map[string]string{"email": " ", "password": ""}).
		expectError(http.StatusBadRequest, "validation_failed")
	if incomplete.Fields["email"] == "" || incomplete.Fields["password"] == "" {
		t.Errorf("deben señalarse los dos campos: %v", incomplete.Fields)
	}
	wrong := b.login("ana@example.test", "no-es-la-contraseña").expectError(http.StatusUnauthorized, "invalid_credentials")
	unknown := b.login("nadie@example.test", testPassword).expectError(http.StatusUnauthorized, "invalid_credentials")
	if wrong.Message != unknown.Message {
		t.Errorf("el mensaje no debe revelar si el correo existe: %q y %q", wrong.Message, unknown.Message)
	}
	first := b.mustLogin("Ana@Example.test ", testPassword)
	if !first.Authenticated || first.User.Email != "ana@example.test" {
		t.Fatalf("el acceso correcto debía iniciar la sesión: %+v", first)
	}

	// Entrar otra vez desde el mismo navegador reemplaza la sesión: la anterior se cierra.
	firstToken := b.cookie("konto_session")
	second := b.mustLogin("ana@example.test", testPassword)
	if b.cookie("konto_session") == firstToken || second.CSRFToken == first.CSRFToken {
		t.Errorf("un acceso nuevo debe traer otra sesión y otro token CSRF")
	}
	stale = f.newBrowser()
	stale.cookies[f.prefix+"konto_session"] = firstToken
	if stale.session().Authenticated {
		t.Errorf("la sesión reemplazada debía cerrarse")
	}
	if open := f.count(`SELECT count(*) FROM sessions s JOIN users u ON u.id = s.user_id WHERE u.email = 'ana@example.test' AND s.revoked_at IS NULL`); open != 1 {
		t.Errorf("la titular debe tener una sola sesión abierta y tiene %d", open)
	}

	// Nada de lo secreto llega al registro del servidor.
	for _, secret := range []string{testPassword, token, session.Value, firstToken, state.CSRFToken} {
		if strings.Contains(f.logs.String(), secret) {
			t.Errorf("el registro del servidor no debe traer secretos: apareció %q", secret)
		}
	}
}

// TestTwoFactorRememberDeviceAndPasswordChange recorre la verificación en dos pasos del
// superadministrador: activarla, entrar con código, recordar el dispositivo y perderlo al cambiar la contraseña.
func TestTwoFactorRememberDeviceAndPasswordChange(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	b := f.newBrowser()

	// El superadministrador acepta su invitación: entra, pero debe activar los dos pasos.
	state := b.accept(f.superadminToken(adminEmail, "Raíz Admin"))
	if !state.MustEnableTwoFactor || !state.User.IsSuperadmin || !state.User.TwoFactorRequired || state.Client != nil {
		t.Fatalf("el superadministrador nuevo debe quedar obligado a activar los dos pasos: %+v", state)
	}
	b.get("/api/v1/admin/clients").expectError(http.StatusForbidden, "two_factor_setup_required")
	b.get("/api/v1/admin/audit").expectError(http.StatusForbidden, "two_factor_setup_required")
	b.get("/api/v1/account").expect(http.StatusOK)

	// Activación: contraseña, secreto con QR y confirmación con un código.
	b.post("/api/v1/account/2fa/setup", map[string]string{"password": "equivocada-del-todo"}).
		expectError(http.StatusBadRequest, "wrong_password")
	b.post("/api/v1/account/2fa/enable", map[string]string{"code": "123456"}).
		expectError(http.StatusConflict, "two_factor_state")
	var setup struct {
		Secret string `json:"secret"`
		URI    string `json:"uri"`
		QRPNG  string `json:"qr_png"`
	}
	b.post("/api/v1/account/2fa/setup", map[string]string{"password": testPassword}).expect(http.StatusOK).decode(&setup)
	if len(setup.Secret) < 32 || !strings.HasPrefix(setup.URI, "otpauth://totp/") || !strings.HasPrefix(setup.QRPNG, "iVBORw0KGgo") {
		t.Fatalf("la activación debe traer el secreto, la dirección otpauth y el QR en PNG: %+v", setup)
	}
	secret := setup.Secret
	invalid := b.post("/api/v1/account/2fa/enable", map[string]string{"code": f.wrongCode(secret)}).
		expectError(http.StatusBadRequest, "invalid_code")
	if invalid.Fields["code"] == "" {
		t.Errorf("el error del código debe señalar su campo: %v", invalid.Fields)
	}
	var enabled struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	b.post("/api/v1/account/2fa/enable", map[string]string{"code": f.nextCode(secret)}).expect(http.StatusOK).decode(&enabled)
	if len(enabled.RecoveryCodes) != 10 {
		t.Fatalf("deben entregarse 10 códigos de recuperación: %v", enabled.RecoveryCodes)
	}
	if state = b.session(); state.MustEnableTwoFactor || !state.User.TwoFactorEnabled {
		t.Errorf("con los dos pasos activos ya no hay nada pendiente: %+v", state)
	}
	b.get("/api/v1/admin/clients").expect(http.StatusOK)
	b.logout()

	// Acceso en dos pasos: la contraseña deja una sesión intermedia que no da acceso a nada.
	pendingAnswer := b.login(adminEmail, testPassword).expect(http.StatusOK)
	pendingAnswer.decode(&state)
	if state.Authenticated || !state.PendingTwoFactor || state.User != nil || state.Client != nil || state.CSRFToken == "" {
		t.Fatalf("después de la contraseña debe faltar el código: %+v", state)
	}
	pendingCookie := pendingAnswer.setCookie(f.prefix, "konto_session")
	if pendingCookie == nil {
		t.Fatalf("falta la cookie de la sesión intermedia")
	}
	if life := pendingCookie.Expires.Sub(f.clock.Now()); life > auth.PendingSessionLifetime || life < auth.PendingSessionLifetime-time.Minute {
		t.Errorf("la sesión intermedia dura 10 minutos: %v", life)
	}
	b.get("/api/v1/account").expectError(http.StatusUnauthorized, "not_authenticated")
	b.get("/api/v1/admin/clients").expectError(http.StatusUnauthorized, "not_authenticated")
	b.post("/api/v1/account/sessions/revoke-others", nil).expectError(http.StatusUnauthorized, "not_authenticated")
	if reloaded := b.session(); !reloaded.PendingTwoFactor || reloaded.CSRFToken != state.CSRFToken {
		t.Errorf("al recargar, el acceso a medias sigue esperando el código: %+v", reloaded)
	}

	csrf := b.csrf
	b.csrf = ""
	b.sendCode(f.nextCode(secret), true).expectError(http.StatusForbidden, "csrf_failed")
	b.csrf = csrf
	b.sendCode("", true).expectError(http.StatusBadRequest, "validation_failed")
	b.sendCode(f.wrongCode(secret), true).expectError(http.StatusBadRequest, "invalid_code")

	completed := b.sendCode(f.nextCode(secret), true).expect(http.StatusOK)
	completed.decode(&state)
	if !state.Authenticated || state.PendingTwoFactor || state.User.Email != adminEmail {
		t.Fatalf("el código correcto debía completar el acceso: %+v", state)
	}
	full := completed.setCookie(f.prefix, "konto_session")
	if full == nil || full.Value == pendingCookie.Value {
		t.Errorf("al completar el acceso la sesión cambia de token")
	}
	trusted := completed.setCookie(f.prefix, "konto_trusted")
	if trusted == nil || !trusted.HttpOnly || !trusted.Secure || trusted.SameSite != http.SameSiteLaxMode || trusted.Path != "/" {
		t.Fatalf("recordar el dispositivo debe entregar su cookie con los atributos de seguridad: %+v", trusted)
	}
	if life := trusted.Expires.Sub(f.clock.Now()); life > auth.TrustedDeviceLifetime || life < auth.TrustedDeviceLifetime-time.Minute {
		t.Errorf("el dispositivo se recuerda 90 días: %v", life)
	}
	halfway := f.newBrowser()
	halfway.cookies[f.prefix+"konto_session"] = pendingCookie.Value
	if again := halfway.session(); again.PendingTwoFactor || again.Authenticated {
		t.Errorf("la sesión intermedia se cierra al completar el acceso: %+v", again)
	}

	// En el dispositivo recordado ya no se pide el código, ni siquiera semanas después.
	b.logout()
	f.clock.Advance(60 * 24 * time.Hour)
	if state = b.mustLogin(adminEmail, testPassword); !state.Authenticated || state.PendingTwoFactor {
		t.Fatalf("en un dispositivo recordado no se pide el código: %+v", state)
	}
	// Otro navegador, sin la cookie, sí lo necesita.
	elsewhere := f.newBrowser()
	elsewhere.remote = "198.51.100.30:40000"
	if other := elsewhere.mustLogin(adminEmail, testPassword); !other.PendingTwoFactor {
		t.Errorf("un navegador no recordado debe pedir el código: %+v", other)
	}

	// Cambio de contraseña: se confirma la actual, se valida la nueva y se cierra todo.
	wrong := b.post("/api/v1/account/password", map[string]string{"current_password": "no-es-la-actual", "new_password": otherPassword}).
		expectError(http.StatusBadRequest, "wrong_password")
	if wrong.Fields["current_password"] == "" {
		t.Errorf("el error debe señalar la contraseña actual: %v", wrong.Fields)
	}
	weak := b.post("/api/v1/account/password", map[string]string{"current_password": testPassword, "new_password": "corta"}).
		expectError(http.StatusBadRequest, "validation_failed")
	if weak.Fields["new_password"] == "" {
		t.Errorf("el error debe señalar la contraseña nueva: %v", weak.Fields)
	}
	trustedValue := b.cookie("konto_trusted")
	changed := b.post("/api/v1/account/password", map[string]string{"current_password": testPassword, "new_password": otherPassword}).
		expect(http.StatusNoContent)
	for _, name := range []string{"konto_session", "konto_trusted"} {
		if cleared := changed.setCookie(f.prefix, name); cleared == nil || cleared.MaxAge >= 0 {
			t.Errorf("al cambiar la contraseña se borra la cookie %s: %+v", name, cleared)
		}
	}
	if b.session().Authenticated {
		t.Errorf("al cambiar la contraseña se cierra también la sesión actual")
	}
	if f.mailCount("password_changed", adminEmail) != 1 {
		t.Errorf("el cambio de contraseña se avisa por correo")
	}

	// Con la contraseña nueva se vuelve a pedir el código, aunque el navegador conserve la
	// cookie del dispositivo recordado.
	f.clock.Advance(16 * time.Minute)
	b.login(adminEmail, testPassword).expectError(http.StatusUnauthorized, "invalid_credentials")
	b.cookies[f.prefix+"konto_trusted"] = trustedValue
	if state = b.mustLogin(adminEmail, otherPassword); !state.PendingTwoFactor {
		t.Fatalf("al cambiar la contraseña se olvidan los dispositivos recordados: %+v", state)
	}
	// Se puede entrar con un código de recuperación, que se gasta.
	b.sendCode(enabled.RecoveryCodes[0], false).expect(http.StatusOK).decode(&state)
	if !state.Authenticated {
		t.Fatalf("el código de recuperación debía completar el acceso: %+v", state)
	}
	if f.mailCount("recovery_code_used", adminEmail) != 1 {
		t.Errorf("el uso de un código de recuperación se avisa por correo")
	}
	b.logout()
	if state = b.mustLogin(adminEmail, otherPassword); !state.PendingTwoFactor {
		t.Fatalf("debía pedirse el código: %+v", state)
	}
	b.sendCode(enabled.RecoveryCodes[0], false).expectError(http.StatusBadRequest, "invalid_code")

	for _, secretValue := range []string{testPassword, otherPassword, secret, enabled.RecoveryCodes[0], trustedValue, full.Value} {
		if strings.Contains(f.logs.String(), secretValue) {
			t.Errorf("el registro del servidor no debe traer secretos: apareció %q", secretValue)
		}
	}
}

// TestLockoutAndRateLimit comprueba que cinco intentos fallidos bloquean la cuenta 15 minutos y que
// una dirección IP con demasiados intentos queda limitada.
func TestLockoutAndRateLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	f.ownerBrowser(admin, "Familia Pérez", "ana@example.test")

	// Cinco contraseñas equivocadas bloquean la cuenta 15 minutos.
	attacker := f.newBrowser()
	attacker.remote = "198.51.100.66:40000"
	for attempt := 1; attempt < auth.MaxFailedAttempts; attempt++ {
		attacker.login("ana@example.test", fmt.Sprintf("intento-fallido-%d", attempt)).
			expectError(http.StatusUnauthorized, "invalid_credentials")
	}
	fifth := attacker.login("ana@example.test", "intento-fallido-5")
	locked := fifth.expectError(http.StatusTooManyRequests, "account_locked")
	if locked.RetryAfter != 900 || fifth.header.Get("Retry-After") != "900" {
		t.Errorf("el bloqueo dura 15 minutos: retry_after=%d Retry-After=%q", locked.RetryAfter, fifth.header.Get("Retry-After"))
	}
	if f.mailCount("account_locked", "ana@example.test") != 1 || f.auditCount("auth.locked") != 1 {
		t.Errorf("el bloqueo se avisa por correo y queda en la bitácora")
	}

	// Durante el bloqueo no entra ni la contraseña correcta, desde ninguna dirección.
	f.clock.Advance(5 * time.Minute)
	owner := f.newBrowser()
	owner.remote = "198.51.100.21:40000"
	still := owner.login("ana@example.test", testPassword)
	if remaining := still.expectError(http.StatusTooManyRequests, "account_locked"); remaining.RetryAfter != 600 {
		t.Errorf("deben faltar 10 minutos de bloqueo: %d", remaining.RetryAfter)
	}
	f.clock.Advance(10*time.Minute + time.Second)
	if state := owner.mustLogin("ana@example.test", testPassword); !state.Authenticated {
		t.Fatalf("pasado el bloqueo se puede entrar: %+v", state)
	}

	// Un correo que no existe se comporta igual: a la quinta, bloqueo.
	ghost := f.newBrowser()
	ghost.remote = "198.51.100.67:40000"
	for attempt := 1; attempt < auth.MaxFailedAttempts; attempt++ {
		ghost.login("fantasma@example.test", testPassword).expectError(http.StatusUnauthorized, "invalid_credentials")
	}
	ghost.login("fantasma@example.test", testPassword).expectError(http.StatusTooManyRequests, "account_locked")

	// Límite por dirección: 20 intentos cada 15 minutos, acierten o no.
	flood := f.newBrowser()
	flood.remote = "198.51.100.68:40000"
	for attempt := 0; attempt < auth.IPAttemptLimit; attempt++ {
		flood.login(fmt.Sprintf("persona%d@example.test", attempt), testPassword).
			expectError(http.StatusUnauthorized, "invalid_credentials")
	}
	limited := flood.login("ana@example.test", testPassword)
	limited.expectError(http.StatusTooManyRequests, "too_many_attempts")
	if limited.header.Get("Retry-After") != "900" {
		t.Errorf("el límite por dirección indica cuándo reintentar: %q", limited.header.Get("Retry-After"))
	}
	flood.post("/api/v1/auth/password/forgot", map[string]string{"email": "ana@example.test"}).
		expectError(http.StatusTooManyRequests, "too_many_attempts")
	// Otra dirección no está limitada.
	owner.logout()
	owner.mustLogin("ana@example.test", testPassword)
}

// TestPasswordResetFlow recorre la recuperación de contraseña: pedir el enlace, definir la contraseña
// nueva y comprobar que las sesiones anteriores quedan cerradas.
func TestPasswordResetFlow(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	owner, _ := f.ownerBrowser(admin, "Familia Pérez", "ana@example.test")
	oldSession := owner.cookie("konto_session")

	visitor := f.newBrowser()
	visitor.remote = "198.51.100.40:40000"
	visitor.post("/api/v1/auth/password/forgot", map[string]string{"email": ""}).
		expectError(http.StatusBadRequest, "validation_failed")
	// La respuesta es la misma exista o no la cuenta.
	unknown := visitor.post("/api/v1/auth/password/forgot", map[string]string{"email": "nadie@example.test"}).expect(http.StatusNoContent)
	known := visitor.post("/api/v1/auth/password/forgot", map[string]string{"email": "ANA@example.test"}).expect(http.StatusNoContent)
	if len(unknown.body) != 0 || len(known.body) != 0 {
		t.Errorf("la respuesta no debe traer nada: %q %q", unknown.body, known.body)
	}
	if f.mailCount("password_reset", "ana@example.test") != 1 || f.mailCount("password_reset", "nadie@example.test") != 0 {
		t.Fatalf("solo la cuenta que existe recibe el correo")
	}
	token := f.mailToken("password_reset", "ana@example.test")

	// Revisión del enlace.
	var link struct {
		Kind  string `json:"kind"`
		Email string `json:"email"`
	}
	visitor.post("/api/v1/auth/link/check", map[string]string{"token": token, "kind": "password_reset"}).
		expect(http.StatusOK).
		decode(&link)
	if link.Kind != "password_reset" || link.Email != "ana@example.test" {
		t.Errorf("el enlace no describe a su dueña: %+v", link)
	}
	visitor.post("/api/v1/auth/link/check", map[string]string{"token": token, "kind": "invitation"}).
		expectError(http.StatusBadRequest, "invalid_link")
	visitor.post("/api/v1/auth/link/check", map[string]string{"token": token, "kind": "otro"}).
		expectError(http.StatusBadRequest, "validation_failed")
	visitor.post("/api/v1/auth/link/check", map[string]string{"token": "no-es-un-token", "kind": "password_reset"}).
		expectError(http.StatusBadRequest, "invalid_link")

	// Una contraseña que no cumple las reglas no gasta el enlace.
	weak := visitor.post("/api/v1/auth/password/reset", map[string]string{"token": token, "password": "123456789"}).
		expectError(http.StatusBadRequest, "validation_failed")
	if weak.Fields["password"] == "" {
		t.Errorf("el error debe señalar la contraseña: %v", weak.Fields)
	}
	visitor.post("/api/v1/auth/password/reset", map[string]string{"token": token, "password": otherPassword}).
		expect(http.StatusNoContent)
	if visitor.session().Authenticated {
		t.Errorf("restablecer la contraseña no inicia sesión")
	}

	// El enlace es de un solo uso y las sesiones anteriores se cierran.
	visitor.post("/api/v1/auth/password/reset", map[string]string{"token": token, "password": testPassword}).
		expectError(http.StatusBadRequest, "invalid_link")
	visitor.post("/api/v1/auth/link/check", map[string]string{"token": token, "kind": "password_reset"}).
		expectError(http.StatusBadRequest, "invalid_link")
	closed := owner.get("/api/v1/account")
	closed.expectError(http.StatusUnauthorized, "not_authenticated")
	if cleared := closed.setCookie(f.prefix, "konto_session"); cleared == nil || cleared.MaxAge >= 0 {
		t.Errorf("la cookie de una sesión cerrada se le quita al navegador: %+v", cleared)
	}

	visitor.login("ana@example.test", testPassword).expectError(http.StatusUnauthorized, "invalid_credentials")
	if state := visitor.mustLogin("ana@example.test", otherPassword); !state.Authenticated {
		t.Fatalf("la contraseña nueva debía servir: %+v", state)
	}
	for _, secret := range []string{token, otherPassword, oldSession} {
		if strings.Contains(f.logs.String(), secret) {
			t.Errorf("el registro del servidor no debe traer secretos: apareció %q", secret)
		}
	}
}

// TestClientIPBehindTrustedProxy comprueba que la dirección del cliente sale de X-Forwarded-For solo
// cuando la conexión viene de un proxy de confianza.
func TestClientIPBehindTrustedProxy(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, settings{trustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}})
	recorded := func(email string) string {
		t.Helper()
		var address string
		const query = `
			SELECT host(ip)
			FROM login_attempts
			WHERE email = $1`
		if err := f.database.Owner.Pool().QueryRow(f.ctx, query, email).Scan(&address); err != nil {
			t.Fatalf("no quedó el intento de %s: %v", email, err)
		}
		return address
	}

	// Detrás del proxy cuenta la dirección que el proxy anotó, no lo que diga el cliente.
	proxied := f.newBrowser()
	proxied.remote = "127.0.0.1:40000"
	proxied.headers["X-Forwarded-For"] = "1.2.3.4, 198.51.100.77"
	proxied.login("uno@example.test", testPassword).expectError(http.StatusUnauthorized, "invalid_credentials")
	if got := recorded("uno@example.test"); got != "198.51.100.77" {
		t.Errorf("detrás del proxy la dirección es la que anotó el proxy: %s", got)
	}

	// Quien se conecta directo no puede inventar su dirección.
	direct := f.newBrowser()
	direct.remote = "203.0.113.50:40000"
	direct.headers["X-Forwarded-For"] = "1.2.3.4"
	direct.login("dos@example.test", testPassword).expectError(http.StatusUnauthorized, "invalid_credentials")
	if got := recorded("dos@example.test"); got != "203.0.113.50" {
		t.Errorf("una conexión directa no puede inventar su dirección: %s", got)
	}
}

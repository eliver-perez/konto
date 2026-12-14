package httpapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/auth"
)

// sessionView es una sesión abierta como la devuelve Mi cuenta.
type sessionView struct {
	ID         string    `json:"id"`
	Device     string    `json:"device"`
	IP         string    `json:"ip"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	Current    bool      `json:"current"`
}

// deviceView es un dispositivo recordado como lo devuelve Mi cuenta.
type deviceView struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	ExpiresAt time.Time `json:"expires_at"`
	Current   bool      `json:"current"`
}

// accountView es el estado de la cuenta como lo devuelve Mi cuenta.
type accountView struct {
	TwoFactorEnabled       bool       `json:"two_factor_enabled"`
	TwoFactorRequired      bool       `json:"two_factor_required"`
	RecoveryCodesRemaining int        `json:"recovery_codes_remaining"`
	PasswordChangedAt      *time.Time `json:"password_changed_at"`
}

// sessions pide las sesiones abiertas del usuario del navegador.
func (b *browser) sessions() []sessionView {
	b.f.t.Helper()
	var list struct {
		Items []sessionView `json:"items"`
	}
	b.get("/api/v1/account/sessions").expect(http.StatusOK).decode(&list)
	return list.Items
}

// trustedDevices pide los dispositivos recordados del usuario del navegador.
func (b *browser) trustedDevices() []deviceView {
	b.f.t.Helper()
	var list struct {
		Items []deviceView `json:"items"`
	}
	b.get("/api/v1/account/trusted-devices").expect(http.StatusOK).decode(&list)
	return list.Items
}

// TestAccountRequiresSession comprueba que ninguna ruta de Mi cuenta responde sin una sesión completa.
func TestAccountRequiresSession(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	b := f.newBrowser()
	routes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/account"},
		{http.MethodPost, "/api/v1/account/password"},
		{http.MethodPost, "/api/v1/account/2fa/setup"},
		{http.MethodPost, "/api/v1/account/2fa/enable"},
		{http.MethodPost, "/api/v1/account/2fa/disable"},
		{http.MethodPost, "/api/v1/account/2fa/recovery-codes"},
		{http.MethodGet, "/api/v1/account/sessions"},
		{http.MethodDelete, "/api/v1/account/sessions/3f0c5e0e-0000-4000-8000-000000000001"},
		{http.MethodPost, "/api/v1/account/sessions/revoke-others"},
		{http.MethodGet, "/api/v1/account/trusted-devices"},
		{http.MethodDelete, "/api/v1/account/trusted-devices/3f0c5e0e-0000-4000-8000-000000000001"},
		{http.MethodPost, "/api/v1/auth/login/2fa"},
	}
	for _, route := range routes {
		b.do(route.method, route.path, nil).expectError(http.StatusUnauthorized, "not_authenticated")
	}

	// Una cookie inventada tampoco sirve, y el servidor pide borrarla.
	b.cookies[f.prefix+"konto_session"] = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	forged := b.get("/api/v1/account")
	forged.expectError(http.StatusUnauthorized, "not_authenticated")
	if cleared := forged.setCookie(f.prefix, "konto_session"); cleared == nil || cleared.MaxAge >= 0 {
		t.Errorf("una cookie de sesión inválida se le quita al navegador: %+v", cleared)
	}
}

// TestAccountSessionsAndTrustedDevices recorre Mi cuenta: el resumen, las sesiones abiertas (cerrar
// una y cerrar las demás) y los dispositivos recordados (olvidar uno).
func TestAccountSessionsAndTrustedDevices(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	first, secret := f.adminBrowser()

	var account accountView
	first.get("/api/v1/account").expect(http.StatusOK).decode(&account)
	if !account.TwoFactorEnabled || !account.TwoFactorRequired || account.RecoveryCodesRemaining != 10 || account.PasswordChangedAt == nil {
		t.Errorf("el estado de la cuenta no es el esperado: %+v", account)
	}

	// El mismo usuario entra desde otro navegador y pide que se recuerde.
	second := f.newBrowser()
	second.remote = "198.51.100.30:40000"
	second.userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"
	second.loginWithCode(adminEmail, secret, true)
	if f.mailCount("new_device", adminEmail) != 1 {
		t.Errorf("el acceso desde un navegador nuevo se avisa por correo")
	}

	list := first.sessions()
	if len(list) != 2 {
		t.Fatalf("deben verse las dos sesiones abiertas: %+v", list)
	}
	var current, other sessionView
	for _, item := range list {
		if item.Current {
			current = item
		} else {
			other = item
		}
	}
	if current.ID == "" || other.ID == "" || current.Device == "" || other.Device == "" || other.Device == current.Device {
		t.Fatalf("cada sesión debe traer su dispositivo y una sola es la actual: %+v", list)
	}
	if other.IP == "" || other.IP == "198.51.100.30" {
		t.Errorf("la dirección de una sesión se muestra aproximada, no completa: %q", other.IP)
	}

	// Cerrar la sesión de otro navegador: exige el token CSRF y un identificador propio.
	csrf := first.csrf
	first.csrf = ""
	first.do(http.MethodDelete, "/api/v1/account/sessions/"+other.ID, nil).expectError(http.StatusForbidden, "csrf_failed")
	first.csrf = csrf
	first.do(http.MethodDelete, "/api/v1/account/sessions/no-es-un-identificador", nil).expectError(http.StatusNotFound, "not_found")
	first.do(http.MethodDelete, "/api/v1/account/sessions/3f0c5e0e-0000-4000-8000-000000000001", nil).expectError(http.StatusNotFound, "not_found")
	first.do(http.MethodDelete, "/api/v1/account/sessions/"+other.ID, nil).expect(http.StatusNoContent)
	second.get("/api/v1/account").expectError(http.StatusUnauthorized, "not_authenticated")
	first.do(http.MethodDelete, "/api/v1/account/sessions/"+other.ID, nil).expectError(http.StatusNotFound, "not_found")

	// El segundo navegador quedó recordado: vuelve a entrar sin código.
	if state := second.mustLogin(adminEmail, testPassword); !state.Authenticated {
		t.Fatalf("el navegador recordado entra sin código: %+v", state)
	}
	var closed struct {
		Closed int `json:"closed"`
	}
	first.post("/api/v1/account/sessions/revoke-others", nil).expect(http.StatusOK).decode(&closed)
	if closed.Closed != 1 || len(first.sessions()) != 1 {
		t.Errorf("debía cerrarse la otra sesión y quedar solo la actual: %+v", closed)
	}
	second.get("/api/v1/account").expectError(http.StatusUnauthorized, "not_authenticated")

	// Dispositivos recordados: se ven, se marca el actual y se pueden olvidar.
	if state := second.mustLogin(adminEmail, testPassword); !state.Authenticated {
		t.Fatalf("el navegador recordado entra sin código: %+v", state)
	}
	fromSecond := second.trustedDevices()
	if len(fromSecond) != 1 || !fromSecond[0].Current || fromSecond[0].Label == "" {
		t.Fatalf("el segundo navegador debe verse como el dispositivo recordado actual: %+v", fromSecond)
	}
	if life := fromSecond[0].ExpiresAt.Sub(f.clock.Now()); life > auth.TrustedDeviceLifetime || life < auth.TrustedDeviceLifetime-time.Hour {
		t.Errorf("el dispositivo se recuerda 90 días: %v", life)
	}
	fromFirst := first.trustedDevices()
	if len(fromFirst) != 1 || fromFirst[0].Current {
		t.Fatalf("desde el primer navegador el dispositivo recordado no es el actual: %+v", fromFirst)
	}
	first.do(http.MethodDelete, "/api/v1/account/trusted-devices/no-es-un-identificador", nil).expectError(http.StatusNotFound, "not_found")
	first.do(http.MethodDelete, "/api/v1/account/trusted-devices/"+fromFirst[0].ID, nil).expect(http.StatusNoContent)
	first.do(http.MethodDelete, "/api/v1/account/trusted-devices/"+fromFirst[0].ID, nil).expectError(http.StatusNotFound, "not_found")
	if len(first.trustedDevices()) != 0 {
		t.Errorf("el dispositivo olvidado ya no debe aparecer")
	}
	second.logout()
	if state := second.mustLogin(adminEmail, testPassword); !state.PendingTwoFactor {
		t.Errorf("en un dispositivo olvidado se vuelve a pedir el código: %+v", state)
	}

	// Cerrar la sesión actual desde la lista equivale a cerrar sesión.
	own := first.sessions()
	ended := first.do(http.MethodDelete, "/api/v1/account/sessions/"+own[0].ID, nil).expect(http.StatusNoContent)
	if cleared := ended.setCookie(f.prefix, "konto_session"); cleared == nil || cleared.MaxAge >= 0 {
		t.Errorf("al cerrar la sesión actual se borra su cookie: %+v", cleared)
	}
	if first.session().Authenticated {
		t.Errorf("la sesión actual debía quedar cerrada")
	}
}

// TestTwoFactorOptionalForClientUsers comprueba que para los usuarios de un cliente los dos pasos son
// opcionales: pueden activarlos, generar códigos nuevos y desactivarlos; el superadministrador no puede.
func TestTwoFactorOptionalForClientUsers(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, adminSecret := f.adminBrowser()
	owner, _ := f.ownerBrowser(admin, "Familia Pérez", "ana@example.test")

	// Para la titular los dos pasos son opcionales: puede usar la aplicación sin ellos.
	if state := owner.session(); state.MustEnableTwoFactor || state.User.TwoFactorRequired || state.User.TwoFactorEnabled {
		t.Fatalf("a la titular no se le exigen los dos pasos: %+v", state)
	}
	owner.post("/api/v1/account/2fa/disable", map[string]string{"password": testPassword, "code": "123456"}).
		expectError(http.StatusConflict, "two_factor_state")

	secret, codes := owner.enableTwoFactor()
	if f.mailCount("two_factor_enabled", "ana@example.test") != 1 {
		t.Errorf("la activación de los dos pasos se avisa por correo")
	}
	owner.logout()
	owner.loginWithCode("ana@example.test", secret, false)

	// Códigos de recuperación nuevos: piden contraseña y código, y los anteriores dejan de valer.
	wrongPassword := owner.post("/api/v1/account/2fa/recovery-codes", map[string]string{"password": "no-es-la-contraseña", "code": f.nextCode(secret)}).
		expectError(http.StatusBadRequest, "wrong_password")
	if wrongPassword.Fields["password"] == "" {
		t.Errorf("el error debe señalar la contraseña: %v", wrongPassword.Fields)
	}
	owner.post("/api/v1/account/2fa/recovery-codes", map[string]string{"password": testPassword, "code": f.wrongCode(secret)}).
		expectError(http.StatusBadRequest, "invalid_code")
	var regenerated struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	owner.post("/api/v1/account/2fa/recovery-codes", map[string]string{"password": testPassword, "code": f.nextCode(secret)}).
		expect(http.StatusOK).
		decode(&regenerated)
	if len(regenerated.RecoveryCodes) != 10 || regenerated.RecoveryCodes[0] == codes[0] {
		t.Fatalf("deben entregarse 10 códigos nuevos: %v", regenerated.RecoveryCodes)
	}
	owner.logout()
	owner.mustLogin("ana@example.test", testPassword)
	owner.sendCode(codes[0], false).expectError(http.StatusBadRequest, "invalid_code")
	owner.sendCode(regenerated.RecoveryCodes[0], false).expect(http.StatusOK)
	var account accountView
	owner.get("/api/v1/account").expect(http.StatusOK).decode(&account)
	if !account.TwoFactorEnabled || account.TwoFactorRequired || account.RecoveryCodesRemaining != 9 {
		t.Errorf("debe quedar un código de recuperación menos: %+v", account)
	}

	// Desactivación: pide contraseña y código.
	owner.post("/api/v1/account/2fa/disable", map[string]string{"password": testPassword, "code": ""}).
		expectError(http.StatusBadRequest, "validation_failed")
	owner.post("/api/v1/account/2fa/disable", map[string]string{"password": testPassword, "code": f.nextCode(secret)}).
		expect(http.StatusNoContent)
	if f.mailCount("two_factor_disabled", "ana@example.test") != 1 {
		t.Errorf("la desactivación de los dos pasos se avisa por correo")
	}
	owner.logout()
	if state := owner.mustLogin("ana@example.test", testPassword); !state.Authenticated || state.User.TwoFactorEnabled {
		t.Errorf("sin los dos pasos se entra solo con la contraseña: %+v", state)
	}

	// Un superadministrador no puede desactivarlos: para él son obligatorios.
	admin.post("/api/v1/account/2fa/disable", map[string]string{"password": testPassword, "code": f.nextCode(adminSecret)}).
		expectError(http.StatusForbidden, "two_factor_mandatory")
	if state := admin.session(); !state.User.TwoFactorEnabled {
		t.Errorf("el superadministrador debe conservar los dos pasos: %+v", state)
	}
}

// TestWrongPasswordInsideSessionLocksAndClosesEverything comprueba que fallar cinco veces la
// contraseña dentro de una sesión abierta bloquea la cuenta y cierra todas sus sesiones.
func TestWrongPasswordInsideSessionLocksAndClosesEverything(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	owner, _ := f.ownerBrowser(admin, "Familia Pérez", "ana@example.test")
	elsewhere := f.newBrowser()
	elsewhere.remote = "198.51.100.31:40000"
	elsewhere.mustLogin("ana@example.test", testPassword)

	// Alguien que encontró la sesión abierta prueba contraseñas en Mi cuenta.
	for attempt := 1; attempt < auth.MaxFailedAttempts; attempt++ {
		owner.post("/api/v1/account/2fa/setup", map[string]string{"password": fmt.Sprintf("adivinanza-%d", attempt)}).
			expectError(http.StatusBadRequest, "wrong_password")
	}
	last := owner.post("/api/v1/account/2fa/setup", map[string]string{"password": "adivinanza-5"})
	if locked := last.expectError(http.StatusTooManyRequests, "account_locked"); !locked.SessionClosed {
		t.Errorf("el error debe avisar que la sesión quedó cerrada: %s", last.body)
	}
	if cleared := last.setCookie(f.prefix, "konto_session"); cleared == nil || cleared.MaxAge >= 0 {
		t.Errorf("al bloquearse la cuenta se le quita la sesión al navegador: %+v", cleared)
	}

	// Se cierran todas las sesiones de la cuenta, también la del otro navegador.
	if owner.session().Authenticated {
		t.Errorf("la sesión desde la que se falló debía cerrarse")
	}
	elsewhere.get("/api/v1/account").expectError(http.StatusUnauthorized, "not_authenticated")
	if f.mailCount("account_locked", "ana@example.test") != 1 {
		t.Errorf("el bloqueo se avisa por correo")
	}
	elsewhere.login("ana@example.test", testPassword).expectError(http.StatusTooManyRequests, "account_locked")
}

// TestOutsideLockKeepsBrowserSession comprueba que un bloqueo provocado desde fuera no saca
// al usuario de su sesión: los cambios delicados se rechazan mientras dura, pero el navegador
// conserva su cookie y el error no dice que la sesión se cerró.
func TestOutsideLockKeepsBrowserSession(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	owner, _ := f.ownerBrowser(admin, "Familia Pérez", "ana@example.test")

	// Un extraño falla cinco veces la contraseña desde otra dirección.
	stranger := f.newBrowser()
	stranger.remote = "198.51.100.66:40000"
	for attempt := 1; attempt < auth.MaxFailedAttempts; attempt++ {
		stranger.login("ana@example.test", fmt.Sprintf("intento-fallido-%d", attempt)).
			expectError(http.StatusUnauthorized, "invalid_credentials")
	}
	fifth := stranger.login("ana@example.test", "intento-fallido-5")
	if locked := fifth.expectError(http.StatusTooManyRequests, "account_locked"); locked.SessionClosed {
		t.Errorf("un bloqueo desde fuera no cierra ninguna sesión: %s", fifth.body)
	}
	if strings.Contains(string(fifth.body), "session_closed") {
		t.Errorf("sin sesión cerrada el aviso no debe venir en la respuesta: %s", fifth.body)
	}

	// La titular sigue dentro. Un cambio delicado se rechaza por el bloqueo, sin sacarla.
	change := owner.post("/api/v1/account/password", map[string]string{
		"current_password": testPassword,
		"new_password":     "tortuga-morada-77",
	})
	if locked := change.expectError(http.StatusTooManyRequests, "account_locked"); locked.SessionClosed || locked.RetryAfter != 900 {
		t.Errorf("el bloqueo debe avisar cuánto falta y que la sesión sigue abierta: %s", change.body)
	}
	if touched := change.setCookie(f.prefix, "konto_session"); touched != nil {
		t.Errorf("la respuesta no debe tocar la cookie de la sesión: %+v", touched)
	}
	if !owner.session().Authenticated {
		t.Errorf("la titular debe conservar su sesión")
	}
	owner.get("/api/v1/account").expect(http.StatusOK)

	// Pasado el bloqueo, el cambio se hace con normalidad.
	f.clock.Advance(auth.LockDuration + time.Second)
	owner.post("/api/v1/account/password", map[string]string{
		"current_password": testPassword,
		"new_password":     "tortuga-morada-77",
	}).expect(http.StatusNoContent)
}

// TestTwoFactorChangeAsksForCodeAndClosesOtherSessions comprueba dos reglas de la
// verificación en dos pasos en Mi cuenta: activarla cierra las demás sesiones del usuario, y
// cambiar de app autenticadora pide, además de la contraseña, un código vigente.
func TestTwoFactorChangeAsksForCodeAndClosesOtherSessions(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	owner, _ := f.ownerBrowser(admin, "Familia Pérez", "ana@example.test")
	elsewhere := f.newBrowser()
	elsewhere.remote = "198.51.100.31:40000"
	elsewhere.mustLogin("ana@example.test", testPassword)

	// Sin dos pasos activos basta la contraseña para empezar. Al activarlos, la otra sesión
	// (que entró sin segundo factor) se cierra y esta sigue.
	secret, codes := owner.enableTwoFactor()
	elsewhere.get("/api/v1/account").expectError(http.StatusUnauthorized, "not_authenticated")
	if state := owner.session(); !state.Authenticated || !state.User.TwoFactorEnabled {
		t.Fatalf("la sesión desde la que se activó debe seguir abierta: %+v", state)
	}

	// Con dos pasos activos, registrar otra app pide un código.
	missing := owner.post("/api/v1/account/2fa/setup", map[string]string{"password": testPassword}).
		expectError(http.StatusBadRequest, "validation_failed")
	if missing.Fields["code"] == "" {
		t.Errorf("el error debe señalar el código: %v", missing.Fields)
	}
	owner.post("/api/v1/account/2fa/setup", map[string]string{"password": testPassword, "code": f.wrongCode(secret)}).
		expectError(http.StatusBadRequest, "invalid_code")
	var setup struct {
		Secret string `json:"secret"`
	}
	owner.post("/api/v1/account/2fa/setup", map[string]string{"password": testPassword, "code": f.nextCode(secret)}).
		expect(http.StatusOK).
		decode(&setup)
	if setup.Secret == "" || setup.Secret == secret {
		t.Fatalf("debe entregarse un secreto nuevo: %q", setup.Secret)
	}
	var replaced struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	owner.post("/api/v1/account/2fa/enable", map[string]string{"code": f.nextCode(setup.Secret)}).
		expect(http.StatusOK).
		decode(&replaced)
	if len(replaced.RecoveryCodes) != 10 || replaced.RecoveryCodes[0] == codes[0] {
		t.Errorf("al cambiar de app se entregan códigos de recuperación nuevos: %v", replaced.RecoveryCodes)
	}

	// Desde ahora vale la app nueva; la anterior ya no.
	owner.logout()
	owner.mustLogin("ana@example.test", testPassword)
	owner.sendCode(f.nextCode(secret), false).expectError(http.StatusBadRequest, "invalid_code")
	owner.sendCode(f.nextCode(setup.Secret), false).expect(http.StatusOK)

	// También sirve un código de recuperación para iniciar el cambio (teléfono perdido).
	owner.post("/api/v1/account/2fa/setup", map[string]string{"password": testPassword, "code": replaced.RecoveryCodes[0]}).
		expect(http.StatusOK)
}

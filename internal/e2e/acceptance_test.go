package e2e

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/testdb"
)

// Datos sintéticos de la prueba. Las contraseñas solo existen en la base temporal.
const (
	superadminEmail       = "raiz@ejemplo.test"
	superadminName        = "Raíz Ejemplo"
	superadminPassword    = "tortuga-morada-lampara-41"
	superadminNewPassword = "ventana-quieta-durazno-87"

	clientName = "Familia Ejemplo"

	ownerEmail       = "ana@ejemplo.test"
	ownerName        = "Ana Ejemplo"
	ownerPassword    = "puente-salado-canica-29"
	ownerNewPassword = "cometa-lenta-guayaba-63"
)

// trustedCookieName es el nombre, en desarrollo, de la cookie del dispositivo recordado.
const trustedCookieName = "konto_trusted"

// scriptPattern reconoce el archivo de JavaScript del frontend dentro de index.html.
var scriptPattern = regexp.MustCompile(`/assets/[A-Za-z0-9_.-]+\.js`)

// clientRow es un cliente como lo devuelve el panel.
type clientRow struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	OwnerEmail  string `json:"owner_email"`
	OwnerStatus string `json:"owner_status"`
	UserCount   int    `json:"user_count"`
}

// userRow es un usuario como lo devuelve el panel.
type userRow struct {
	ID     string `json:"id"`
	Email  string `json:"email"`
	Status string `json:"status"`
	Locked bool   `json:"locked"`
}

// step anota en la salida de la prueba el criterio que se está comprobando.
func step(t *testing.T, description string) {
	t.Helper()
	t.Logf("→ %s", description)
}

// TestAcceptance recorre, con el binario compilado y una base vacía, el flujo de los
// criterios de aceptación de la etapa 1.
func TestAcceptance(t *testing.T) {
	binary := os.Getenv("KONTO_E2E_BIN")
	if binary == "" {
		t.Skip("prueba de punta a punta omitida: define KONTO_E2E_BIN con la ruta del binario, o corre scripts/e2e.sh")
	}
	if !filepath.IsAbs(binary) {
		t.Fatalf("KONTO_E2E_BIN debe ser una ruta absoluta, y vale %q", binary)
	}
	if _, err := os.Stat(binary); err != nil {
		t.Fatalf("no existe el binario de KONTO_E2E_BIN: %v", err)
	}

	database := testdb.NewEmpty(t)
	workDir := t.TempDir()
	mailDir := filepath.Join(workDir, "mail")
	address := freeAddress(t)
	baseURL := "http://" + address

	konto := program{
		binary:  binary,
		workDir: workDir,
		environment: []string{
			"PATH=" + os.Getenv("PATH"),
			"KONTO_ENV=dev",
			"KONTO_PUBLIC_URL=" + baseURL,
			"KONTO_LISTEN=" + address,
			"KONTO_DATABASE_URL=" + database.AppURL,
			"KONTO_OWNER_DATABASE_URL=" + database.OwnerURL,
			"KONTO_DATA_DIR=" + filepath.Join(workDir, "data"),
			"KONTO_DATA_KEY=" + randomDataKey(t),
			"KONTO_MAIL_DIR=" + mailDir,
		},
	}

	step(t, "konto migrate deja al día una base vacía y se puede repetir")
	if output := konto.run(t, "migrate"); !strings.Contains(output, "Base al día") {
		t.Fatalf("konto migrate no aplicó las migraciones: %q", output)
	}
	if output := konto.run(t, "migrate"); !strings.Contains(output, "ya estaba al día") {
		t.Fatalf("konto migrate por segunda vez debió decir que la base ya estaba al día: %q", output)
	}

	step(t, "konto admin create-superadmin imprime el enlace de invitación")
	created := konto.run(t, "admin", "create-superadmin", "--email", superadminEmail, "--name", superadminName)
	superadminToken := linkToken(t, created, baseURL, "/invitacion")

	konto.start(t, "api")
	konto.start(t, "worker")
	waitForHealth(t, baseURL)

	guest := newBrowser(t, baseURL)

	step(t, "el binario sirve el frontend incrustado, con los encabezados de seguridad")
	home := guest.get("/")
	if home.status == http.StatusServiceUnavailable {
		t.Fatalf("el binario no trae el frontend compilado: compílalo con scripts/build.sh")
	}
	home.expect(http.StatusOK)
	if !strings.Contains(home.text(), `<div id="root">`) {
		t.Fatalf("la página de inicio no es el frontend de Konto")
	}
	policy := home.header.Get("Content-Security-Policy")
	for _, directive := range []string{"default-src 'self'", "script-src 'self'", "style-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(policy, directive) {
			t.Fatalf("a la política de contenido le falta %q: %q", directive, policy)
		}
	}
	if got := home.header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options debe ser nosniff y vale %q", got)
	}
	script := scriptPattern.FindString(home.text())
	if script == "" {
		t.Fatalf("la página de inicio no carga el JavaScript del frontend")
	}
	asset := guest.get(script).expect(http.StatusOK)
	if cache := asset.header.Get("Cache-Control"); !strings.Contains(cache, "max-age=31536000") {
		t.Fatalf("los archivos con huella deben guardarse en caché un año: %q", cache)
	}
	if deep := guest.get("/admin/clientes").expect(http.StatusOK); !strings.Contains(deep.text(), `<div id="root">`) {
		t.Fatalf("una dirección del frontend debe recibir index.html")
	}
	guest.get("/api/v1/no-existe").expectError(http.StatusNotFound, "not_found")

	step(t, "una petición que no viene de Konto se rechaza")
	someLogin := map[string]string{"email": superadminEmail, "password": superadminPassword}
	guest.do(http.MethodPost, "/api/v1/auth/login", someLogin, map[string]string{"Origin": "http://sitio-ajeno.test"}).
		expectError(http.StatusForbidden, "origin_not_allowed")
	guest.do(http.MethodPost, "/api/v1/auth/login", someLogin, map[string]string{"Origin": ""}).
		expectError(http.StatusForbidden, "origin_not_allowed")

	step(t, "el superadministrador abre su enlace y define su contraseña")
	root := newBrowser(t, baseURL)
	superadminLink := map[string]string{"token": superadminToken, "kind": "invitation"}
	var invited struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	root.post("/api/v1/auth/link/check", superadminLink).expect(http.StatusOK).decode(&invited)
	if invited.Email != superadminEmail || invited.Name != superadminName {
		t.Fatalf("el enlace no es del superadministrador: %+v", invited)
	}
	state := root.session(http.MethodPost, "/api/v1/auth/invitation/accept",
		map[string]string{"token": superadminToken, "password": superadminPassword})
	if !state.Authenticated || state.User == nil || !state.User.IsSuperadmin {
		t.Fatalf("al aceptar la invitación debe quedar la sesión del superadministrador: %+v", state)
	}
	if !state.MustEnableTwoFactor {
		t.Fatalf("el superadministrador debe quedar obligado a activar la verificación en dos pasos")
	}
	guest.post("/api/v1/auth/link/check", superadminLink).expectError(http.StatusBadRequest, "invalid_link")

	step(t, "un superadministrador sin verificación en dos pasos no entra al panel")
	root.get("/api/v1/admin/clients").expectError(http.StatusForbidden, "two_factor_setup_required")
	root.get("/api/v1/admin/audit").expectError(http.StatusForbidden, "two_factor_setup_required")

	step(t, "activa la verificación en dos pasos y recibe sus códigos de recuperación")
	var setup struct {
		Secret string `json:"secret"`
		QRPNG  string `json:"qr_png"`
	}
	root.post("/api/v1/account/2fa/setup", map[string]string{"password": superadminPassword}).
		expect(http.StatusOK).decode(&setup)
	if image, err := base64.StdEncoding.DecodeString(setup.QRPNG); err != nil || !strings.HasPrefix(string(image), "\x89PNG") {
		t.Fatalf("el código QR debe llegar como imagen PNG en base64")
	}
	app := &authenticator{secret: setup.Secret}
	var enabled struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	root.post("/api/v1/account/2fa/enable", map[string]string{"code": app.code(t)}).
		expect(http.StatusOK).decode(&enabled)
	if len(enabled.RecoveryCodes) != 10 {
		t.Fatalf("deben entregarse 10 códigos de recuperación y llegaron %d", len(enabled.RecoveryCodes))
	}
	state = root.currentSession()
	if !state.Authenticated || state.MustEnableTwoFactor || !state.User.TwoFactorEnabled {
		t.Fatalf("con la verificación activa ya no debe quedar pendiente: %+v", state)
	}

	step(t, "entra al panel y da de alta un cliente con su titular")
	var clients struct {
		Items []clientRow `json:"items"`
	}
	root.get("/api/v1/admin/clients").expect(http.StatusOK).decode(&clients)
	if len(clients.Items) != 0 {
		t.Fatalf("la base nueva no debe tener clientes y tiene %d", len(clients.Items))
	}
	var client clientRow
	root.post("/api/v1/admin/clients", map[string]string{
		"name":        clientName,
		"owner_name":  ownerName,
		"owner_email": ownerEmail,
	}).expect(http.StatusCreated).decode(&client)
	if client.Status != "active" || client.OwnerEmail != ownerEmail || client.OwnerStatus != "invited" {
		t.Fatalf("el cliente nuevo debe quedar activo y con su titular invitado: %+v", client)
	}

	step(t, "la invitación del titular llega por correo")
	invitation := waitForMail(t, mailDir, "invitation", ownerEmail, baseURL+"/invitacion#token=")
	ownerToken := linkToken(t, invitation, baseURL, "/invitacion")

	step(t, "el titular acepta la invitación y entra a su vista, sin acceso al panel")
	owner := newBrowser(t, baseURL)
	owner.post("/api/v1/auth/link/check", map[string]string{"token": ownerToken, "kind": "invitation"}).
		expect(http.StatusOK)
	state = owner.session(http.MethodPost, "/api/v1/auth/invitation/accept",
		map[string]string{"token": ownerToken, "password": ownerPassword})
	if !state.Authenticated || state.MustEnableTwoFactor || state.User == nil || state.Client == nil {
		t.Fatalf("al aceptar la invitación debe quedar la sesión del titular: %+v", state)
	}
	if state.User.IsSuperadmin || !state.User.IsClientOwner || state.Client.Name != clientName {
		t.Fatalf("la sesión debe ser del titular de %q: %+v", clientName, state)
	}
	owner.get("/api/v1/account").expect(http.StatusOK)
	owner.get("/api/v1/admin/clients").expectError(http.StatusForbidden, "forbidden")
	owner.get("/api/v1/admin/audit").expectError(http.StatusForbidden, "forbidden")

	step(t, "al volver a entrar, el superadministrador da su código y pide recordar el dispositivo")
	superadminLogin := map[string]string{"email": superadminEmail, "password": superadminPassword}
	root.post("/api/v1/auth/logout", nil).expect(http.StatusNoContent)
	if state := root.currentSession(); state.Authenticated {
		t.Fatalf("después de cerrar sesión no debe quedar sesión")
	}
	state = root.session(http.MethodPost, "/api/v1/auth/login", superadminLogin)
	if state.Authenticated || !state.PendingTwoFactor {
		t.Fatalf("con la contraseña correcta debe pedir el código de verificación: %+v", state)
	}
	root.get("/api/v1/admin/clients").expectError(http.StatusUnauthorized, "not_authenticated")
	state = root.session(http.MethodPost, "/api/v1/auth/login/2fa",
		map[string]any{"code": app.code(t), "remember": true})
	if !state.Authenticated || state.PendingTwoFactor {
		t.Fatalf("con el código correcto debe quedar la sesión completa: %+v", state)
	}
	root.get("/api/v1/admin/clients").expect(http.StatusOK).decode(&clients)
	if len(clients.Items) != 1 || clients.Items[0].Name != clientName || clients.Items[0].UserCount != 1 {
		t.Fatalf("el panel debe mostrar al cliente nuevo con un usuario: %+v", clients.Items)
	}

	step(t, "con el dispositivo recordado ya no pide código")
	root.post("/api/v1/auth/logout", nil).expect(http.StatusNoContent)
	state = root.session(http.MethodPost, "/api/v1/auth/login", superadminLogin)
	if !state.Authenticated || state.PendingTwoFactor {
		t.Fatalf("un dispositivo recordado debe entrar solo con la contraseña: %+v", state)
	}
	var devices struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	root.get("/api/v1/account/trusted-devices").expect(http.StatusOK).decode(&devices)
	if len(devices.Items) != 1 {
		t.Fatalf("debe haber un dispositivo recordado y hay %d", len(devices.Items))
	}

	step(t, "al cambiar la contraseña se cierra la sesión y se vuelve a pedir el código")
	trusted := root.cookie(trustedCookieName)
	if trusted == "" {
		t.Fatalf("el navegador debe tener la cookie del dispositivo recordado")
	}
	root.post("/api/v1/account/password", map[string]string{
		"current_password": superadminPassword,
		"new_password":     superadminNewPassword,
	}).expect(http.StatusNoContent)
	if state := root.currentSession(); state.Authenticated {
		t.Fatalf("cambiar la contraseña debe cerrar también la sesión actual")
	}
	root.post("/api/v1/auth/login", superadminLogin).expectError(http.StatusUnauthorized, "invalid_credentials")
	// Aunque alguien conserve la cookie del dispositivo recordado, ya no sirve.
	root.setCookie(trustedCookieName, trusted)
	state = root.session(http.MethodPost, "/api/v1/auth/login",
		map[string]string{"email": superadminEmail, "password": superadminNewPassword})
	if state.Authenticated || !state.PendingTwoFactor {
		t.Fatalf("después de cambiar la contraseña debe pedir otra vez el código: %+v", state)
	}
	state = root.session(http.MethodPost, "/api/v1/auth/login/2fa",
		map[string]any{"code": app.code(t), "remember": false})
	if !state.Authenticated {
		t.Fatalf("con la contraseña nueva y el código debe quedar la sesión: %+v", state)
	}

	step(t, "cinco intentos fallidos bloquean la cuenta 15 minutos y llega el aviso por correo")
	other := newBrowser(t, baseURL)
	wrongLogin := map[string]string{"email": ownerEmail, "password": "esta-no-es-la-contraseña"}
	ownerLogin := map[string]string{"email": ownerEmail, "password": ownerPassword}
	for attempt := 1; attempt <= 4; attempt++ {
		other.post("/api/v1/auth/login", wrongLogin).expectError(http.StatusUnauthorized, "invalid_credentials")
	}
	locked := other.post("/api/v1/auth/login", wrongLogin).expectError(http.StatusTooManyRequests, "account_locked")
	if locked.RetryAfter <= 0 || locked.RetryAfter > 15*60 {
		t.Fatalf("el bloqueo debe durar 15 minutos y avisa de %d segundos", locked.RetryAfter)
	}
	other.post("/api/v1/auth/login", ownerLogin).expectError(http.StatusTooManyRequests, "account_locked")
	waitForMail(t, mailDir, "account_locked", ownerEmail, "")
	if state := owner.currentSession(); !state.Authenticated {
		t.Fatalf("quien falla la contraseña desde fuera no debe sacar al titular de su sesión abierta")
	}

	step(t, "el superadministrador ve la cuenta bloqueada y la desbloquea")
	var detail struct {
		Users []userRow `json:"users"`
	}
	root.get("/api/v1/admin/clients/" + client.ID).expect(http.StatusOK).decode(&detail)
	if len(detail.Users) != 1 || detail.Users[0].Email != ownerEmail || !detail.Users[0].Locked {
		t.Fatalf("el panel debe mostrar al titular bloqueado: %+v", detail.Users)
	}
	var unlocked userRow
	root.post("/api/v1/admin/users/"+detail.Users[0].ID+"/unlock", nil).expect(http.StatusOK).decode(&unlocked)
	if unlocked.Locked {
		t.Fatalf("después de desbloquear, la cuenta no debe seguir bloqueada")
	}
	if state := other.session(http.MethodPost, "/api/v1/auth/login", ownerLogin); !state.Authenticated {
		t.Fatalf("con la cuenta desbloqueada el titular debe poder entrar: %+v", state)
	}

	step(t, "el titular recupera su contraseña con el enlace del correo")
	guest.post("/api/v1/auth/password/forgot", map[string]string{"email": ownerEmail}).expect(http.StatusNoContent)
	reset := waitForMail(t, mailDir, "password_reset", ownerEmail, baseURL+"/restablecer#token=")
	resetToken := linkToken(t, reset, baseURL, "/restablecer")
	guest.post("/api/v1/auth/link/check", map[string]string{"token": resetToken, "kind": "password_reset"}).
		expect(http.StatusOK)
	guest.post("/api/v1/auth/password/reset", map[string]string{"token": resetToken, "password": ownerNewPassword}).
		expect(http.StatusNoContent)
	if state := owner.currentSession(); state.Authenticated {
		t.Fatalf("restablecer la contraseña debe cerrar las sesiones abiertas del titular")
	}
	guest.post("/api/v1/auth/login", ownerLogin).expectError(http.StatusUnauthorized, "invalid_credentials")
	state = guest.session(http.MethodPost, "/api/v1/auth/login",
		map[string]string{"email": ownerEmail, "password": ownerNewPassword})
	if !state.Authenticated {
		t.Fatalf("el titular debe poder entrar con su contraseña nueva: %+v", state)
	}

	step(t, "la bitácora de plataforma registra lo ocurrido")
	recorded := auditActions(t, root)
	for _, action := range []string{
		"superadmin.created",
		"auth.invitation_accepted",
		"auth.2fa_enabled",
		"client.created",
		"auth.login",
		"auth.logout",
		"auth.login_failed",
		"auth.locked",
		"user.unlocked",
		"auth.password_changed",
		"auth.password_reset_requested",
		"auth.password_reset",
	} {
		if !recorded[action] {
			t.Errorf("a la bitácora le falta la acción %q", action)
		}
	}
}

// auditActions lee toda la bitácora de plataforma, página por página, y devuelve el conjunto
// de acciones registradas.
func auditActions(t *testing.T, admin *browser) map[string]bool {
	t.Helper()
	actions := map[string]bool{}
	cursor := ""
	for page := 0; page < 50; page++ {
		var list struct {
			Items []struct {
				Action string `json:"action"`
			} `json:"items"`
			NextCursor string `json:"next_cursor"`
		}
		path := "/api/v1/admin/audit"
		if cursor != "" {
			path += "?cursor=" + url.QueryEscape(cursor)
		}
		admin.get(path).expect(http.StatusOK).decode(&list)
		for _, item := range list.Items {
			actions[item.Action] = true
		}
		if list.NextCursor == "" {
			return actions
		}
		cursor = list.NextCursor
	}
	t.Fatalf("la bitácora no terminó de paginar")
	return nil
}

// randomDataKey genera una llave maestra de cifrado para la corrida: 32 bytes en base64.
func randomDataKey(t *testing.T) string {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("no se pudo generar la llave de cifrado de la prueba: %v", err)
	}
	return base64.StdEncoding.EncodeToString(key)
}

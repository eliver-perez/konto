package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// clientPage es una página de clientes del panel.
type clientPage struct {
	Items      []clientView `json:"items"`
	NextCursor string       `json:"next_cursor"`
}

// userPage es una página de usuarios del panel.
type userPage struct {
	Items      []userView `json:"items"`
	NextCursor string     `json:"next_cursor"`
}

// auditItem es un registro de la bitácora como lo devuelve el panel.
type auditItem struct {
	ID         string          `json:"id"`
	CreatedAt  time.Time       `json:"created_at"`
	Action     string          `json:"action"`
	Entity     string          `json:"entity"`
	ActorEmail string          `json:"actor_email"`
	Target     string          `json:"target"`
	ClientName string          `json:"client_name"`
	IP         string          `json:"ip"`
	After      json.RawMessage `json:"after"`
}

// auditPage es una página de la bitácora.
type auditPage struct {
	Items      []auditItem `json:"items"`
	NextCursor string      `json:"next_cursor"`
}

// adminRoutes son todas las rutas del panel, para comprobar que ninguna queda sin guardia.
var adminRoutes = []struct {
	method string
	path   string
}{
	{http.MethodGet, "/api/v1/admin/clients"},
	{http.MethodPost, "/api/v1/admin/clients"},
	{http.MethodGet, "/api/v1/admin/clients/3f0c5e0e-0000-4000-8000-000000000001"},
	{http.MethodPatch, "/api/v1/admin/clients/3f0c5e0e-0000-4000-8000-000000000001"},
	{http.MethodPost, "/api/v1/admin/clients/3f0c5e0e-0000-4000-8000-000000000001/suspend"},
	{http.MethodPost, "/api/v1/admin/clients/3f0c5e0e-0000-4000-8000-000000000001/reactivate"},
	{http.MethodGet, "/api/v1/admin/users"},
	{http.MethodPost, "/api/v1/admin/users/3f0c5e0e-0000-4000-8000-000000000001/disable"},
	{http.MethodPost, "/api/v1/admin/users/3f0c5e0e-0000-4000-8000-000000000001/enable"},
	{http.MethodPost, "/api/v1/admin/users/3f0c5e0e-0000-4000-8000-000000000001/revoke-sessions"},
	{http.MethodPost, "/api/v1/admin/users/3f0c5e0e-0000-4000-8000-000000000001/reset-2fa"},
	{http.MethodPost, "/api/v1/admin/users/3f0c5e0e-0000-4000-8000-000000000001/resend-invitation"},
	{http.MethodPost, "/api/v1/admin/users/3f0c5e0e-0000-4000-8000-000000000001/unlock"},
	{http.MethodGet, "/api/v1/admin/audit"},
	{http.MethodGet, "/api/v1/admin/catalog"},
	{http.MethodPost, "/api/v1/admin/catalog/banks"},
	{http.MethodPatch, "/api/v1/admin/catalog/banks/3f0c5e0e-0000-4000-8000-000000000001"},
	{http.MethodPost, "/api/v1/admin/catalog/currencies"},
	{http.MethodPatch, "/api/v1/admin/catalog/currencies/MXN"},
	{http.MethodGet, "/api/v1/admin/outbox"},
	{http.MethodPost, "/api/v1/admin/outbox/3f0c5e0e-0000-4000-8000-000000000001/retry"},
	{http.MethodGet, "/api/v1/admin/system"},
	{http.MethodGet, "/api/v1/admin/profiles"},
	{http.MethodPost, "/api/v1/admin/profiles"},
	{http.MethodPost, "/api/v1/admin/profiles/import"},
	{http.MethodGet, "/api/v1/admin/profiles/3f0c5e0e-0000-4000-8000-000000000001"},
	{http.MethodPatch, "/api/v1/admin/profiles/3f0c5e0e-0000-4000-8000-000000000001"},
	{http.MethodPut, "/api/v1/admin/profiles/3f0c5e0e-0000-4000-8000-000000000001/draft"},
	{http.MethodDelete, "/api/v1/admin/profiles/3f0c5e0e-0000-4000-8000-000000000001/draft"},
	{http.MethodPost, "/api/v1/admin/profiles/3f0c5e0e-0000-4000-8000-000000000001/publish"},
	{http.MethodGet, "/api/v1/admin/profiles/3f0c5e0e-0000-4000-8000-000000000001/versions/1"},
	{http.MethodGet, "/api/v1/admin/profiles/3f0c5e0e-0000-4000-8000-000000000001/export"},
	{http.MethodPost, "/api/v1/admin/profile-tester/text"},
	{http.MethodDelete, "/api/v1/admin/profile-tester/text/0123456789abcdef0123456789abcdef"},
	{http.MethodPost, "/api/v1/admin/profile-tester/read"},
}

// TestAdminRequiresSuperadminWithTwoFactor comprueba que al panel solo entra un superadministrador
// con la verificación en dos pasos activa: ni anónimos, ni titulares, ni un superadministrador sin ella.
func TestAdminRequiresSuperadminWithTwoFactor(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	owner, _ := f.ownerBrowser(admin, "Familia Pérez", "ana@example.test")

	// Sin sesión.
	anonymous := f.newBrowser()
	for _, route := range adminRoutes {
		anonymous.do(route.method, route.path, nil).expectError(http.StatusUnauthorized, "not_authenticated")
	}
	// Un usuario de un cliente, aunque sea su titular y tenga dos pasos, no entra al panel.
	owner.enableTwoFactor()
	for _, route := range adminRoutes {
		owner.do(route.method, route.path, nil).expectError(http.StatusForbidden, "forbidden")
	}
	// Un superadministrador que todavía no activa los dos pasos tampoco.
	novice := f.newBrowser()
	novice.remote = "198.51.100.90:40000"
	novice.accept(f.superadminToken("nuevo@example.test", "Nuevo Admin"))
	for _, route := range adminRoutes {
		novice.do(route.method, route.path, nil).expectError(http.StatusForbidden, "two_factor_setup_required")
	}
	// Con todo en regla, pero sin el token CSRF, no se modifica nada.
	csrf := admin.csrf
	admin.csrf = ""
	admin.post("/api/v1/admin/clients", map[string]string{"name": "Sin Permiso", "owner_name": "X", "owner_email": "x@example.test"}).
		expectError(http.StatusForbidden, "csrf_failed")
	admin.csrf = csrf
	if total := f.count(`SELECT count(*) FROM clients`); total != 1 {
		t.Errorf("ninguna petición rechazada debió crear clientes: hay %d", total)
	}
	if total := f.count(`SELECT count(*) FROM users WHERE status = 'disabled'`); total != 0 {
		t.Errorf("ninguna petición rechazada debió desactivar usuarios: hay %d", total)
	}
}

// TestAdminClients recorre la administración de clientes: alta con titular, lista con filtros, detalle,
// edición, suspensión y reactivación, con sus validaciones.
func TestAdminClients(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()

	// Alta con titular.
	var created clientView
	answer := admin.post("/api/v1/admin/clients", map[string]any{
		"name":        "  Familia Pérez ",
		"owner_name":  "Ana Pérez",
		"owner_email": "Ana@Example.test",
	}).expect(http.StatusCreated)
	answer.decode(&created)
	if created.Name != "Familia Pérez" || created.Status != "active" || created.MaxExtraUsers != 2 || created.Timezone != "America/Monterrey" {
		t.Errorf("el cliente nuevo no tiene los valores por omisión: %+v", created)
	}
	if created.OwnerEmail != "ana@example.test" || created.OwnerName != "Ana Pérez" || created.OwnerStatus != "invited" || created.UserCount != 1 {
		t.Errorf("el cliente nuevo debe traer a su titular invitada: %+v", created)
	}
	if f.mailCount("invitation", "ana@example.test") != 1 || f.auditCount("client.created") != 1 || f.auditCount("user.invited") != 1 {
		t.Errorf("el alta manda la invitación y queda en la bitácora")
	}
	if strings.Contains(string(answer.body), "token") {
		t.Errorf("la respuesta del alta no debe traer el enlace de invitación: %s", answer.body)
	}

	// Validación en el servidor.
	empty := admin.post("/api/v1/admin/clients", map[string]any{}).expectError(http.StatusBadRequest, "validation_failed")
	for _, field := range []string{"name", "owner_name", "owner_email"} {
		if empty.Fields[field] == "" {
			t.Errorf("faltó el problema del campo %s: %v", field, empty.Fields)
		}
	}
	bad := admin.post("/api/v1/admin/clients", map[string]any{
		"name":            "Familia López",
		"owner_name":      "Luis López",
		"owner_email":     "no es un correo",
		"max_extra_users": 99,
		"timezone":        "Marte/Olimpo",
	}).expectError(http.StatusBadRequest, "validation_failed")
	for _, field := range []string{"owner_email", "max_extra_users", "timezone"} {
		if bad.Fields[field] == "" {
			t.Errorf("faltó el problema del campo %s: %v", field, bad.Fields)
		}
	}
	repeated := admin.post("/api/v1/admin/clients", map[string]any{"name": "familia pérez", "owner_name": "Otra", "owner_email": "otra@example.test"}).
		expectError(http.StatusBadRequest, "validation_failed")
	if repeated.Fields["name"] == "" {
		t.Errorf("un nombre repetido se señala en su campo: %v", repeated.Fields)
	}
	taken := admin.post("/api/v1/admin/clients", map[string]any{"name": "Familia Ruiz", "owner_name": "Otra", "owner_email": "ana@example.test"}).
		expectError(http.StatusBadRequest, "validation_failed")
	if taken.Fields["owner_email"] == "" {
		t.Errorf("un correo ya registrado se señala en su campo: %v", taken.Fields)
	}
	admin.post("/api/v1/admin/clients", `{"name":"Familia Ruiz","owner_name":"R","owner_email":"r@example.test","is_superadmin":true}`).
		expectError(http.StatusBadRequest, "invalid_json")

	// Más clientes, para la lista.
	f.createClient(admin, "Casa Gómez", "gomez@example.test")
	f.createClient(admin, "Negocio Zamora", "zamora@example.test")

	var page clientPage
	admin.get("/api/v1/admin/clients").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 3 || page.NextCursor != "" || page.Items[0].Name != "Casa Gómez" || page.Items[2].Name != "Negocio Zamora" {
		t.Fatalf("la lista debe traer los tres clientes en orden alfabético: %+v", page)
	}
	// Paginación por cursor.
	var names []string
	cursor := ""
	for round := 0; round < 5; round++ {
		var part clientPage
		admin.get("/api/v1/admin/clients?limit=2&cursor=" + url.QueryEscape(cursor)).expect(http.StatusOK).decode(&part)
		for _, item := range part.Items {
			names = append(names, item.Name)
		}
		if cursor = part.NextCursor; cursor == "" {
			break
		}
	}
	if strings.Join(names, "|") != "Casa Gómez|Familia Pérez|Negocio Zamora" {
		t.Errorf("la paginación debe recorrer todos los clientes una sola vez: %v", names)
	}
	admin.get("/api/v1/admin/clients?cursor=no-es-un-cursor").expectError(http.StatusBadRequest, "invalid_cursor")
	admin.get("/api/v1/admin/clients?limit=cero").expectError(http.StatusBadRequest, "validation_failed")
	admin.get("/api/v1/admin/clients?status=raro").expectError(http.StatusBadRequest, "validation_failed")
	// Búsqueda por nombre del cliente o por correo del titular; los comodines son texto.
	admin.get("/api/v1/admin/clients?q=" + url.QueryEscape("pérez")).expect(http.StatusOK).decode(&page)
	if len(page.Items) != 1 || page.Items[0].ID != created.ID {
		t.Errorf("la búsqueda por nombre debía encontrar a la Familia Pérez: %+v", page.Items)
	}
	admin.get("/api/v1/admin/clients?q=zamora@").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 1 || page.Items[0].Name != "Negocio Zamora" {
		t.Errorf("la búsqueda por correo del titular debía encontrar al Negocio Zamora: %+v", page.Items)
	}
	admin.get("/api/v1/admin/clients?q=" + url.QueryEscape("%")).expect(http.StatusOK).decode(&page)
	if len(page.Items) != 0 {
		t.Errorf("un comodín en la búsqueda es texto literal: %+v", page.Items)
	}

	// Detalle con usuarios.
	var detail struct {
		Client clientView `json:"client"`
		Users  []userView `json:"users"`
	}
	admin.get("/api/v1/admin/clients/" + created.ID).expect(http.StatusOK).decode(&detail)
	if detail.Client.ID != created.ID || len(detail.Users) != 1 || !detail.Users[0].IsClientOwner || detail.Users[0].Status != "invited" {
		t.Errorf("el detalle debe traer al cliente con su titular: %+v", detail)
	}
	admin.get("/api/v1/admin/clients/3f0c5e0e-0000-4000-8000-000000000001").expectError(http.StatusNotFound, "not_found")
	admin.get("/api/v1/admin/clients/no-es-un-identificador").expectError(http.StatusNotFound, "not_found")

	// Cambios: límite de usuarios, nombre y zona horaria.
	var updated clientView
	admin.do(http.MethodPatch, "/api/v1/admin/clients/"+created.ID, map[string]any{"max_extra_users": 5}).
		expect(http.StatusOK).
		decode(&updated)
	if updated.MaxExtraUsers != 5 || updated.Name != "Familia Pérez" {
		t.Errorf("solo debía cambiar el límite de usuarios: %+v", updated)
	}
	admin.do(http.MethodPatch, "/api/v1/admin/clients/"+created.ID, map[string]any{"name": "Familia Pérez Ruiz", "timezone": "America/Mexico_City"}).
		expect(http.StatusOK).
		decode(&updated)
	if updated.Name != "Familia Pérez Ruiz" || updated.Timezone != "America/Mexico_City" || updated.MaxExtraUsers != 5 {
		t.Errorf("debían cambiar el nombre y la zona horaria: %+v", updated)
	}
	invalid := admin.do(http.MethodPatch, "/api/v1/admin/clients/"+created.ID, map[string]any{"max_extra_users": -1, "name": "Casa Gómez"}).
		expectError(http.StatusBadRequest, "validation_failed")
	if invalid.Fields["max_extra_users"] == "" || invalid.Fields["name"] == "" {
		t.Errorf("deben señalarse el límite inválido y el nombre repetido: %v", invalid.Fields)
	}
	admin.do(http.MethodPatch, "/api/v1/admin/clients/3f0c5e0e-0000-4000-8000-000000000001", map[string]any{"max_extra_users": 1}).
		expectError(http.StatusNotFound, "not_found")
	if f.auditCount("client.updated") != 2 {
		t.Errorf("cada cambio queda en la bitácora: %d", f.auditCount("client.updated"))
	}

	// Suspender y reactivar: el titular pierde y recupera el acceso.
	owner := f.newBrowser()
	owner.remote = "198.51.100.20:40000"
	owner.accept(f.mailToken("invitation", "ana@example.test"))
	var suspended clientView
	admin.post("/api/v1/admin/clients/"+created.ID+"/suspend", nil).expect(http.StatusOK).decode(&suspended)
	if suspended.Status != "suspended" {
		t.Errorf("el cliente debía quedar suspendido: %+v", suspended)
	}
	admin.post("/api/v1/admin/clients/"+created.ID+"/suspend", nil).expectError(http.StatusConflict, "conflict")
	owner.get("/api/v1/account").expectError(http.StatusUnauthorized, "not_authenticated")
	owner.login("ana@example.test", testPassword).expectError(http.StatusForbidden, "client_suspended")
	admin.get("/api/v1/admin/clients?status=suspended").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 1 || page.Items[0].ID != created.ID {
		t.Errorf("el filtro por estado debía traer solo al cliente suspendido: %+v", page.Items)
	}
	admin.post("/api/v1/admin/clients/"+created.ID+"/reactivate", nil).expect(http.StatusOK).decode(&suspended)
	if suspended.Status != "active" {
		t.Errorf("el cliente debía quedar activo: %+v", suspended)
	}
	admin.post("/api/v1/admin/clients/"+created.ID+"/reactivate", nil).expectError(http.StatusConflict, "conflict")
	if state := owner.mustLogin("ana@example.test", testPassword); !state.Authenticated {
		t.Errorf("con el cliente reactivado la titular vuelve a entrar: %+v", state)
	}
}

// TestAdminUsers recorre las acciones sobre usuarios: lista con filtros, desactivar, reactivar, cerrar
// sesiones, restablecer los dos pasos, reenviar la invitación y desbloquear.
func TestAdminUsers(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	owner, client := f.ownerBrowser(admin, "Familia Pérez", "ana@example.test")
	f.createClient(admin, "Casa Gómez", "gomez@example.test")

	// Lista de toda la plataforma, ordenada por correo, con filtros.
	var page userPage
	admin.get("/api/v1/admin/users").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 3 || page.Items[0].Email != "ana@example.test" || page.Items[2].Email != adminEmail {
		t.Fatalf("la lista debe traer a los tres usuarios ordenados por correo: %+v", page.Items)
	}
	var ana, gomez, root userView
	for _, item := range page.Items {
		switch item.Email {
		case "ana@example.test":
			ana = item
		case "gomez@example.test":
			gomez = item
		case adminEmail:
			root = item
		}
	}
	if ana.Status != "active" || !ana.IsClientOwner || ana.ClientName != "Familia Pérez" || ana.ActiveSessions != 1 || ana.Locked {
		t.Errorf("los datos de la titular no son los esperados: %+v", ana)
	}
	if gomez.Status != "invited" || root.ClientID != "" || !root.IsSuperadmin || !root.TwoFactorEnabled {
		t.Errorf("los datos del invitado o del superadministrador no son los esperados: %+v %+v", gomez, root)
	}
	admin.get("/api/v1/admin/users?client_id=" + client.ID).expect(http.StatusOK).decode(&page)
	if len(page.Items) != 1 || page.Items[0].ID != ana.ID {
		t.Errorf("el filtro por cliente debía traer solo a la titular: %+v", page.Items)
	}
	admin.get("/api/v1/admin/users?status=invited").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 1 || page.Items[0].ID != gomez.ID {
		t.Errorf("el filtro por estado debía traer solo al invitado: %+v", page.Items)
	}
	admin.get("/api/v1/admin/users?q=" + url.QueryEscape("gómez")).expect(http.StatusOK).decode(&page)
	if len(page.Items) != 1 || page.Items[0].ID != gomez.ID {
		t.Errorf("la búsqueda por nombre del cliente debía traer a su titular: %+v", page.Items)
	}
	admin.get("/api/v1/admin/users?limit=2").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 2 || page.NextCursor == "" {
		t.Fatalf("la primera página debía traer dos usuarios y un cursor: %+v", page)
	}
	admin.get("/api/v1/admin/users?limit=2&cursor=" + url.QueryEscape(page.NextCursor)).expect(http.StatusOK).decode(&page)
	if len(page.Items) != 1 || page.Items[0].Email != adminEmail || page.NextCursor != "" {
		t.Errorf("la segunda página debía traer al último usuario: %+v", page)
	}
	admin.get("/api/v1/admin/users?status=raro").expectError(http.StatusBadRequest, "validation_failed")
	admin.get("/api/v1/admin/users?cursor=%25%25").expectError(http.StatusBadRequest, "invalid_cursor")

	action := func(userID string, name string) *response {
		t.Helper()
		return admin.post("/api/v1/admin/users/"+userID+"/"+name, nil)
	}
	var user userView

	// Reenviar la invitación: solo a quien no la ha aceptado. El enlace anterior deja de valer.
	oldToken := f.mailToken("invitation", "gomez@example.test")
	action(gomez.ID, "resend-invitation").expect(http.StatusOK).decode(&user)
	if user.Status != "invited" || f.mailCount("invitation", "gomez@example.test") != 2 {
		t.Errorf("la invitación debía reenviarse: %+v", user)
	}
	guest := f.newBrowser()
	guest.remote = "198.51.100.50:40000"
	guest.post("/api/v1/auth/link/check", map[string]string{"token": oldToken, "kind": "invitation"}).
		expectError(http.StatusBadRequest, "invalid_link")
	action(ana.ID, "resend-invitation").expectError(http.StatusConflict, "conflict")

	// Cerrar sesiones.
	action(ana.ID, "revoke-sessions").expect(http.StatusOK).decode(&user)
	if user.ActiveSessions != 0 {
		t.Errorf("no debían quedar sesiones abiertas: %+v", user)
	}
	owner.get("/api/v1/account").expectError(http.StatusUnauthorized, "not_authenticated")

	// Desbloquear: solo a quien está bloqueado.
	action(ana.ID, "unlock").expectError(http.StatusConflict, "conflict")
	attacker := f.newBrowser()
	attacker.remote = "198.51.100.66:40000"
	for attempt := 1; attempt <= 5; attempt++ {
		attacker.login("ana@example.test", fmt.Sprintf("intento-fallido-%d", attempt))
	}
	owner.login("ana@example.test", testPassword).expectError(http.StatusTooManyRequests, "account_locked")
	action(ana.ID, "unlock").expect(http.StatusOK).decode(&user)
	if user.Locked || f.mailCount("account_unlocked", "ana@example.test") != 1 || f.auditCount("user.unlocked") != 1 {
		t.Errorf("el desbloqueo se avisa por correo y queda en la bitácora: %+v", user)
	}
	owner.mustLogin("ana@example.test", testPassword)

	// Restablecer los dos pasos: solo a quien los tiene activos.
	action(ana.ID, "reset-2fa").expectError(http.StatusConflict, "conflict")
	secret, _ := owner.enableTwoFactor()
	action(ana.ID, "reset-2fa").expect(http.StatusOK).decode(&user)
	if user.TwoFactorEnabled || f.mailCount("two_factor_reset", "ana@example.test") != 1 || f.auditCount("user.2fa_reset") != 1 {
		t.Errorf("el restablecimiento se avisa por correo y queda en la bitácora: %+v", user)
	}
	owner.logout()
	if state := owner.mustLogin("ana@example.test", testPassword); !state.Authenticated || state.PendingTwoFactor {
		t.Errorf("sin dos pasos la titular entra solo con su contraseña: %+v (secreto anterior %s)", state, secret[:4])
	}

	// Desactivar y reactivar.
	action(ana.ID, "disable").expect(http.StatusOK).decode(&user)
	if user.Status != "disabled" || user.ActiveSessions != 0 {
		t.Errorf("la usuaria debía quedar desactivada y sin sesiones: %+v", user)
	}
	action(ana.ID, "disable").expectError(http.StatusConflict, "conflict")
	owner.get("/api/v1/account").expectError(http.StatusUnauthorized, "not_authenticated")
	owner.login("ana@example.test", testPassword).expectError(http.StatusForbidden, "account_disabled")
	action(ana.ID, "enable").expect(http.StatusOK).decode(&user)
	if user.Status != "active" {
		t.Errorf("la usuaria debía quedar activa: %+v", user)
	}
	action(ana.ID, "enable").expectError(http.StatusConflict, "conflict")
	owner.mustLogin("ana@example.test", testPassword)

	// El superadministrador no puede desactivarse ni quitarse los dos pasos desde el panel.
	action(root.ID, "disable").expectError(http.StatusConflict, "own_account")
	action(root.ID, "reset-2fa").expectError(http.StatusConflict, "own_account")
	if state := admin.session(); !state.Authenticated || !state.User.TwoFactorEnabled {
		t.Errorf("la cuenta del superadministrador no debía cambiar: %+v", state)
	}

	// Identificadores que no existen o no lo son.
	for _, name := range []string{"disable", "enable", "revoke-sessions", "reset-2fa", "resend-invitation", "unlock"} {
		action("3f0c5e0e-0000-4000-8000-000000000001", name).expectError(http.StatusNotFound, "not_found")
		action("no-es-un-identificador", name).expectError(http.StatusNotFound, "not_found")
	}
	action(ana.ID, "borrar").expectError(http.StatusNotFound, "not_found")
}

// TestAdminAudit comprueba la bitácora de plataforma: qué registra, sus filtros, la búsqueda y la
// paginación.
func TestAdminAudit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()

	client := f.createClient(admin, "Familia Pérez", "ana@example.test")
	admin.post("/api/v1/admin/clients/"+client.ID+"/suspend", nil).expect(http.StatusOK)
	admin.post("/api/v1/admin/clients/"+client.ID+"/reactivate", nil).expect(http.StatusOK)
	intruder := f.newBrowser()
	intruder.remote = "198.51.100.66:40000"
	intruder.login("fantasma@example.test", testPassword).expectError(http.StatusUnauthorized, "invalid_credentials")

	// Todo, de lo más reciente a lo más antiguo.
	var page auditPage
	admin.get("/api/v1/admin/audit").expect(http.StatusOK).decode(&page)
	if len(page.Items) < 6 || page.NextCursor != "" {
		t.Fatalf("la bitácora debe traer los eventos de acceso y de plataforma: %d registros", len(page.Items))
	}
	for index := 1; index < len(page.Items); index++ {
		if page.Items[index].CreatedAt.After(page.Items[index-1].CreatedAt) {
			t.Fatalf("la bitácora va de lo más reciente a lo más antiguo: %v", page.Items)
		}
	}
	if latest := page.Items[0]; latest.Action != "auth.login_failed" || latest.IP != "198.51.100.66" || !strings.Contains(string(latest.After), "fantasma@example.test") {
		t.Errorf("el intento fallido debe quedar con su dirección y el correo usado: %+v", latest)
	}
	if strings.Contains(string(admin.get("/api/v1/admin/audit").body), testPassword) {
		t.Errorf("la bitácora nunca guarda contraseñas")
	}

	// Por categoría.
	admin.get("/api/v1/admin/audit?category=client").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 3 {
		t.Fatalf("debían verse las tres acciones sobre el cliente: %+v", page.Items)
	}
	for _, item := range page.Items {
		if !strings.HasPrefix(item.Action, "client.") || item.ActorEmail != adminEmail || item.Target != "Familia Pérez" || item.ClientName != "Familia Pérez" || item.IP != "203.0.113.10" {
			t.Errorf("registro inesperado en la categoría de clientes: %+v", item)
		}
	}
	if page.Items[0].Action != "client.reactivated" || page.Items[2].Action != "client.created" {
		t.Errorf("el orden de las acciones no es el esperado: %+v", page.Items)
	}
	admin.get("/api/v1/admin/audit?category=superadmin").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 1 || page.Items[0].Action != "superadmin.created" {
		t.Errorf("debía verse el alta del superadministrador: %+v", page.Items)
	}
	admin.get("/api/v1/admin/audit?category=finanzas").expectError(http.StatusBadRequest, "validation_failed")

	// Por texto: quien hizo la acción, el afectado o el correo de un intento sin cuenta.
	admin.get("/api/v1/admin/audit?q=fantasma").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 1 || page.Items[0].Action != "auth.login_failed" {
		t.Errorf("la búsqueda debía encontrar el intento del correo sin cuenta: %+v", page.Items)
	}
	admin.get("/api/v1/admin/audit?category=user&q=" + url.QueryEscape("ana@")).expect(http.StatusOK).decode(&page)
	if len(page.Items) != 1 || page.Items[0].Action != "user.invited" || page.Items[0].Target != "ana@example.test" {
		t.Errorf("la búsqueda debía encontrar la invitación de la titular: %+v", page.Items)
	}

	// Por fecha: desde (incluido) y hasta (excluido), como instantes. La fecha de un registro
	// la pone la base de datos, no el reloj de la prueba: aquí se fija a mano.
	base := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	for offset, action := range []string{"client.created", "client.suspended", "client.reactivated"} {
		f.exec(`UPDATE audit_log SET created_at = $2 WHERE action = $1`, action, base.Add(time.Duration(offset)*time.Hour))
	}
	between := func(from time.Time, to time.Time) []auditItem {
		t.Helper()
		var result auditPage
		query := "?category=client&from=" + url.QueryEscape(from.Format(time.RFC3339)) + "&to=" + url.QueryEscape(to.Format(time.RFC3339))
		admin.get("/api/v1/admin/audit" + query).expect(http.StatusOK).decode(&result)
		return result.Items
	}
	if items := between(base.Add(30*time.Minute), base.Add(90*time.Minute)); len(items) != 1 || items[0].Action != "client.suspended" {
		t.Errorf("el rango de fechas debía dejar solo la suspensión: %+v", items)
	}
	if items := between(base.Add(time.Hour), base.Add(2*time.Hour)); len(items) != 1 || items[0].Action != "client.suspended" {
		t.Errorf("el inicio del rango se incluye y el final no: %+v", items)
	}
	// La zona horaria del instante se respeta: las 06:00 de Monterrey son las 12:00 UTC.
	monterrey := time.FixedZone("UTC-6", -6*60*60)
	if items := between(base.In(monterrey), base.Add(time.Minute).In(monterrey)); len(items) != 1 || items[0].Action != "client.created" {
		t.Errorf("un instante con otra zona horaria debe significar lo mismo: %+v", items)
	}
	admin.get("/api/v1/admin/audit?from=ayer").expectError(http.StatusBadRequest, "validation_failed")
	admin.get("/api/v1/admin/audit?to=2026-12-14").expectError(http.StatusBadRequest, "validation_failed")

	// Paginación por cursor.
	var actions []string
	cursor := ""
	for round := 0; round < 10; round++ {
		var part auditPage
		admin.get("/api/v1/admin/audit?category=client&limit=2&cursor=" + url.QueryEscape(cursor)).expect(http.StatusOK).decode(&part)
		for _, item := range part.Items {
			actions = append(actions, item.Action)
		}
		if cursor = part.NextCursor; cursor == "" {
			break
		}
	}
	if strings.Join(actions, "|") != "client.reactivated|client.suspended|client.created" {
		t.Errorf("la paginación debe recorrer la bitácora una sola vez: %v", actions)
	}
	admin.get("/api/v1/admin/audit?cursor=no-es-un-cursor").expectError(http.StatusBadRequest, "invalid_cursor")
	admin.get("/api/v1/admin/audit?limit=0").expectError(http.StatusBadRequest, "validation_failed")
}

// TestResendInvitationShowsLinkWithoutMailServer comprueba el alta de un cliente sin servidor
// de correo (paso 4 del prompt de la etapa 4, D-049): el superadministrador reenvía la
// invitación del titular y recibe el enlace una sola vez, sin caché y sin que quede en el
// registro; con ese enlace el titular entra. El titular, en cambio, no recibe enlaces: sus
// invitaciones esperan en la cola.
func TestResendInvitationShowsLinkWithoutMailServer(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, settings{noMailServer: true})
	admin, _ := f.adminBrowser()
	client := f.createClient(admin, "Familia Robles", "rosa@example.test")

	answer := admin.post("/api/v1/admin/users/"+client.OwnerID+"/resend-invitation", nil).expect(http.StatusOK)
	var resent struct {
		Status         string `json:"status"`
		Email          string `json:"email"`
		InvitationLink string `json:"invitation_link"`
	}
	answer.decode(&resent)
	if resent.Status != "invited" || resent.Email != "rosa@example.test" || !strings.HasPrefix(resent.InvitationLink, f.publicURL+"/invitacion#token=") {
		t.Fatalf("la respuesta debía traer al usuario y el enlace nuevo: %+v", resent)
	}
	if got := answer.header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("la respuesta con el enlace no debía guardarse en caché: %q", got)
	}
	token := tokenOf(t, resent.InvitationLink)
	if strings.Contains(f.logs.String(), token) {
		t.Error("el enlace no debía quedar en el registro del servidor")
	}
	if f.mailCount("invitation", "rosa@example.test") != 1 {
		t.Error("sin servidor de correo no debía encolarse otra invitación")
	}

	// Con el enlace copiado, el titular entra; sus propias invitaciones van a la cola.
	rosa := f.newBrowser()
	rosa.remote = "198.51.100.20:40000"
	rosa.accept(token)
	var luis userView
	rosa.post("/api/v1/client/users", map[string]string{"name": "Luis Robles", "email": "luis@example.test"}).
		expect(http.StatusCreated).decode(&luis)
	reply := rosa.post("/api/v1/client/users/"+luis.ID+"/resend-invitation", nil).expect(http.StatusOK)
	if strings.Contains(string(reply.body), "invitation_link") || strings.Contains(string(reply.body), "token") {
		t.Errorf("el titular no debía recibir el enlace: %s", reply.body)
	}
	const pending = `
		SELECT count(*)
		FROM email_outbox
		WHERE kind = 'invitation'
		  AND to_email = 'luis@example.test'
		  AND status = 'pending'`
	if f.count(pending) != 2 {
		t.Error("las invitaciones del titular debían quedar pendientes en la cola")
	}
}

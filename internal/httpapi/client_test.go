package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Pruebas de la configuración del cliente por la API (sección 15.3): usuarios, exigencia de
// dos pasos y espacios, hechas por el titular del cliente.

// ownClientView es el cliente como lo ve su titular.
type ownClientView struct {
	ID               string           `json:"id"`
	Name             string           `json:"name"`
	Timezone         string           `json:"timezone"`
	RequireTwoFactor bool             `json:"require_2fa"`
	MaxExtraUsers    int              `json:"max_extra_users"`
	ExtraUsers       int              `json:"extra_users"`
	Users            []clientUserView `json:"users"`
}

// clientUserView es un usuario del cliente como lo ve su titular.
type clientUserView struct {
	ID                  string     `json:"id"`
	Name                string     `json:"name"`
	Email               string     `json:"email"`
	Status              string     `json:"status"`
	IsClientOwner       bool       `json:"is_client_owner"`
	TwoFactorEnabled    bool       `json:"two_factor_enabled"`
	InvitationExpiresAt *time.Time `json:"invitation_expires_at"`
}

// spaceView es un espacio como lo devuelve la API.
type spaceView struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Timezone     string     `json:"timezone"`
	BaseCurrency string     `json:"base_currency"`
	Role         string     `json:"role"`
	ArchivedAt   *time.Time `json:"archived_at"`
	// Members solo viene en la lista de espacios del cliente.
	Members int `json:"members"`
}

// patch hace una petición PATCH con cuerpo JSON.
func (b *browser) patch(path string, body any) *response {
	b.f.t.Helper()
	return b.do(http.MethodPatch, path, body)
}

// put hace una petición PUT con cuerpo JSON.
func (b *browser) put(path string, body any) *response {
	b.f.t.Helper()
	return b.do(http.MethodPut, path, body)
}

// remove hace una petición DELETE.
func (b *browser) remove(path string) *response {
	b.f.t.Helper()
	return b.do(http.MethodDelete, path, nil)
}

// ownClient pide la configuración del cliente.
func (b *browser) ownClient() ownClientView {
	b.f.t.Helper()
	var client ownClientView
	b.get("/api/v1/client").expect(http.StatusOK).decode(&client)
	return client
}

// invite invita a un usuario al cliente y devuelve cómo quedó.
func (b *browser) invite(name string, email string) clientUserView {
	b.f.t.Helper()
	var user clientUserView
	b.post("/api/v1/client/users", map[string]string{"name": name, "email": email}).expect(http.StatusCreated).decode(&user)
	return user
}

// createSpace crea un espacio en el cliente del navegador.
func (b *browser) createSpace(name string) spaceView {
	b.f.t.Helper()
	var space spaceView
	b.post("/api/v1/client/spaces", map[string]string{"name": name}).expect(http.StatusCreated).decode(&space)
	return space
}

// TestClientUsers recorre lo que el titular hace con los usuarios de su cliente: verlos,
// invitarlos hasta el límite (el siguiente se rechaza con un mensaje claro), reenviar la
// invitación, revocar el acceso (que cierra las sesiones al instante) y restaurarlo.
func TestClientUsers(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	rosa, client := f.ownerBrowser(admin, "Familia Robles", "rosa@example.test")

	own := rosa.ownClient()
	if own.ID != client.ID || own.Name != "Familia Robles" || own.RequireTwoFactor || own.MaxExtraUsers != 2 || own.ExtraUsers != 0 {
		t.Errorf("la configuración del cliente no es la esperada: %+v", own)
	}
	if len(own.Users) != 1 || !own.Users[0].IsClientOwner || own.Users[0].Email != "rosa@example.test" {
		t.Errorf("el cliente debía traer a su titular: %+v", own.Users)
	}

	// Invitar: el usuario queda invitado y recibe su correo.
	answer := rosa.post("/api/v1/client/users", map[string]string{"name": " Luis  Robles ", "email": "Luis@Example.test"}).expect(http.StatusCreated)
	var luisUser clientUserView
	answer.decode(&luisUser)
	if luisUser.ID == "" || luisUser.Name != "Luis Robles" || luisUser.Email != "luis@example.test" || luisUser.Status != "invited" || luisUser.InvitationExpiresAt == nil {
		t.Errorf("el usuario invitado no es el esperado: %+v", luisUser)
	}
	if f.mailCount("invitation", "luis@example.test") != 1 || f.auditCount("user.invited") != 2 {
		t.Error("la invitación debía mandarse por correo y quedar en la bitácora")
	}
	for _, secret := range []string{"token", "password", "totp"} {
		if strings.Contains(string(answer.body), secret) {
			t.Errorf("la respuesta no debía traer nada de credenciales (%s): %s", secret, answer.body)
		}
	}

	// Validación.
	bad := rosa.post("/api/v1/client/users", map[string]string{}).expectError(http.StatusBadRequest, "validation_failed")
	if bad.Fields["name"] == "" || bad.Fields["email"] == "" {
		t.Errorf("faltaron los problemas de nombre y correo: %v", bad.Fields)
	}
	bad = rosa.post("/api/v1/client/users", map[string]string{"name": "Otro Luis", "email": "luis@example.test"}).expectError(http.StatusBadRequest, "validation_failed")
	if bad.Fields["email"] == "" {
		t.Errorf("un correo repetido debía señalarse en su campo: %v", bad.Fields)
	}
	rosa.post("/api/v1/client/users", map[string]any{"name": "X", "email": "x@example.test", "is_superadmin": true}).
		expectError(http.StatusBadRequest, "invalid_json")

	// Reenviar la invitación mientras no la acepta.
	rosa.post("/api/v1/client/users/"+luisUser.ID+"/resend-invitation", nil).expect(http.StatusOK)
	if f.mailCount("invitation", "luis@example.test") != 2 {
		t.Error("reenviar debía mandar otro correo")
	}
	luis := f.newBrowser()
	luis.remote = "198.51.100.30:40000"
	luis.accept(f.mailToken("invitation", "luis@example.test"))
	rosa.post("/api/v1/client/users/"+luisUser.ID+"/resend-invitation", nil).expectError(http.StatusConflict, "conflict")

	// El segundo usuario cabe; el tercero se rechaza con un mensaje que dice qué hacer.
	carlaUser := rosa.invite("Carla Robles", "carla@example.test")
	full := rosa.post("/api/v1/client/users", map[string]string{"name": "Ana Robles", "email": "ana@example.test"}).
		expectError(http.StatusConflict, "conflict")
	if !strings.Contains(full.Message, "2 usuarios adicionales") || !strings.Contains(full.Message, "revoca") {
		t.Errorf("el rechazo por límite debía explicar el motivo y qué hacer: %q", full.Message)
	}
	if f.mailCount("invitation", "ana@example.test") != 0 || f.count(`SELECT count(*) FROM users WHERE email = 'ana@example.test'`) != 0 {
		t.Error("el tercer usuario no debía crearse ni recibir correo")
	}
	if own = rosa.ownClient(); own.ExtraUsers != 2 || len(own.Users) != 3 {
		t.Errorf("el cliente debía tener sus 2 usuarios adicionales: %+v", own)
	}

	// Revocar: el usuario queda desactivado y su sesión se cierra en el acto.
	luis.get("/api/v1/spaces").expect(http.StatusOK)
	var revoked clientUserView
	rosa.post("/api/v1/client/users/"+luisUser.ID+"/revoke", nil).expect(http.StatusOK).decode(&revoked)
	if revoked.Status != "disabled" {
		t.Errorf("el usuario revocado debía quedar desactivado: %+v", revoked)
	}
	luis.get("/api/v1/spaces").expectError(http.StatusUnauthorized, "not_authenticated")
	luis.get("/api/v1/account").expectError(http.StatusUnauthorized, "not_authenticated")
	if state := luis.session(); state.Authenticated {
		t.Error("la sesión del usuario revocado debía quedar cerrada")
	}
	f.newBrowser().login("luis@example.test", testPassword).expectError(http.StatusForbidden, "account_disabled")
	rosa.post("/api/v1/client/users/"+luisUser.ID+"/revoke", nil).expectError(http.StatusConflict, "conflict")
	// Con un lugar libre ya cabe otra invitación.
	if own = rosa.ownClient(); own.ExtraUsers != 1 {
		t.Errorf("un usuario revocado no debía contar para el límite: %+v", own)
	}

	// Restaurar: vuelve a entrar con su misma contraseña.
	var restored clientUserView
	rosa.post("/api/v1/client/users/"+luisUser.ID+"/restore", nil).expect(http.StatusOK).decode(&restored)
	if restored.Status != "active" {
		t.Errorf("el usuario restaurado debía quedar activo: %+v", restored)
	}
	if state := f.newBrowser().mustLogin("luis@example.test", testPassword); !state.Authenticated {
		t.Error("el usuario restaurado debía poder entrar")
	}
	rosa.post("/api/v1/client/users/"+luisUser.ID+"/restore", nil).expectError(http.StatusConflict, "conflict")

	// Lo que no aplica: sobre uno mismo, sobre quien no existe o sobre alguien de otro cliente.
	rosa.post("/api/v1/client/users/"+own.Users[0].ID+"/revoke", nil).expectError(http.StatusConflict, "own_account")
	rosa.post("/api/v1/client/users/3f0c5e0e-0000-4000-8000-000000000001/revoke", nil).expectError(http.StatusNotFound, "not_found")
	rosa.post("/api/v1/client/users/no-es-un-id/revoke", nil).expectError(http.StatusNotFound, "not_found")
	saul, _ := f.ownerBrowser(admin, "Familia Soto", "saul@example.test")
	saul.post("/api/v1/client/users/"+carlaUser.ID+"/revoke", nil).expectError(http.StatusNotFound, "not_found")
	saul.post("/api/v1/client/users/"+carlaUser.ID+"/resend-invitation", nil).expectError(http.StatusNotFound, "not_found")
	if other := saul.ownClient(); other.Name != "Familia Soto" || len(other.Users) != 1 {
		t.Errorf("el titular de otro cliente debía ver solo el suyo: %+v", other)
	}
	if f.count(`SELECT count(*) FROM users WHERE email = 'carla@example.test' AND status = 'invited'`) != 1 {
		t.Error("el titular de otro cliente no debía poder tocar a Carla")
	}
}

// TestClientConfigurationIsForItsOwner comprueba que la configuración del cliente solo la usa
// su titular: ni sus demás usuarios ni el superadministrador.
func TestClientConfigurationIsForItsOwner(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	rosa, _ := f.ownerBrowser(admin, "Familia Robles", "rosa@example.test")
	luis := f.joinClient(rosa, "Luis Robles", "luis@example.test")
	casa := rosa.createSpace("Casa")
	rosaID := rosa.session().User.ID

	requests := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/client", nil},
		{http.MethodPatch, "/api/v1/client", map[string]any{"require_2fa": true}},
		{http.MethodPost, "/api/v1/client/users", map[string]string{"name": "Ana", "email": "ana@example.test"}},
		{http.MethodPost, "/api/v1/client/users/" + rosaID + "/revoke", nil},
		{http.MethodPost, "/api/v1/client/users/" + rosaID + "/restore", nil},
		{http.MethodPost, "/api/v1/client/users/" + rosaID + "/resend-invitation", nil},
		{http.MethodPost, "/api/v1/client/users/" + rosaID + "/cancel-invitation", nil},
		{http.MethodGet, "/api/v1/client/spaces", nil},
		{http.MethodPost, "/api/v1/client/spaces", map[string]string{"name": "Rancho"}},
		{http.MethodPatch, "/api/v1/client/spaces/" + casa.ID, map[string]string{"name": "Hogar"}},
		{http.MethodPost, "/api/v1/client/spaces/" + casa.ID + "/archive", nil},
		{http.MethodPost, "/api/v1/client/spaces/" + casa.ID + "/restore", nil},
	}
	for name, who := range map[string]*browser{"un usuario adicional": luis, "el superadministrador": admin} {
		for _, request := range requests {
			failure := who.do(request.method, request.path, request.body).expectError(http.StatusForbidden, "forbidden")
			if !strings.Contains(failure.Message, "titular del cliente") {
				t.Errorf("%s en %s %s: el mensaje debía decir que es del titular: %q", name, request.method, request.path, failure.Message)
			}
		}
	}
	if total := f.count(`SELECT count(*) FROM users WHERE status = 'disabled' OR email = 'ana@example.test'`); total != 0 {
		t.Errorf("ninguna petición rechazada debió cambiar usuarios: %d", total)
	}
	if total := f.count(`SELECT count(*) FROM spaces WHERE name <> 'Casa' OR archived_at IS NOT NULL`); total != 0 {
		t.Errorf("ninguna petición rechazada debió cambiar espacios: %d", total)
	}
	if total := f.count(`SELECT count(*) FROM clients WHERE require_2fa`); total != 0 {
		t.Errorf("ninguna petición rechazada debió exigir los dos pasos: %d", total)
	}
}

// TestClientRequiresTwoFactor comprueba la opción de exigir la verificación en dos pasos
// (sección 5.4): solo la activa una titular que ya los tiene (D-036); al activarla, quien no
// la tiene solo puede entrar a activarla, y al activarla recupera la aplicación.
func TestClientRequiresTwoFactor(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	rosa, _ := f.ownerBrowser(admin, "Familia Robles", "rosa@example.test")
	luis := f.joinClient(rosa, "Luis Robles", "luis@example.test")
	casa := rosa.createSpace("Casa")
	luisID := luis.session().User.ID
	rosa.put("/api/v1/spaces/"+casa.ID+"/members/"+luisID, map[string]string{"role": "editor"}).expect(http.StatusOK)
	luis.get("/api/v1/spaces/" + casa.ID).expect(http.StatusOK)

	// El dato es obligatorio y de tipo sí o no.
	missing := rosa.patch("/api/v1/client", map[string]any{}).expectError(http.StatusBadRequest, "validation_failed")
	if missing.Fields["require_2fa"] == "" {
		t.Errorf("faltó el problema del campo require_2fa: %v", missing.Fields)
	}
	rosa.patch("/api/v1/client", map[string]any{"require_2fa": "sí"}).expectError(http.StatusBadRequest, "invalid_json")
	rosa.patch("/api/v1/client", map[string]any{"require_2fa": true, "max_extra_users": 50}).expectError(http.StatusBadRequest, "invalid_json")

	// Sin sus propios dos pasos, la titular no puede exigirlos (D-036): el rechazo dice dónde
	// activarlos y no cambia nada.
	refused := rosa.patch("/api/v1/client", map[string]any{"require_2fa": true}).expectError(http.StatusConflict, "conflict")
	if !strings.Contains(refused.Message, "Mi cuenta") {
		t.Errorf("el rechazo debía decir dónde activarlos: %q", refused.Message)
	}
	if f.auditCount("client.updated") != 0 || f.count(`SELECT count(*) FROM clients WHERE require_2fa`) != 0 {
		t.Fatal("el rechazo no debía exigir nada ni dejar registro")
	}

	rosa.enableTwoFactor()
	var own ownClientView
	rosa.patch("/api/v1/client", map[string]any{"require_2fa": true}).expect(http.StatusOK).decode(&own)
	if !own.RequireTwoFactor {
		t.Fatalf("la exigencia debía quedar activa: %+v", own)
	}
	if f.auditCount("client.updated") != 1 {
		t.Error("la exigencia debía quedar en la bitácora")
	}

	// A partir de la siguiente petición, nadie sin dos pasos llega a un espacio.
	if state := luis.session(); !state.Authenticated || !state.MustEnableTwoFactor {
		t.Fatalf("la sesión de Luis debía pedirle activar los dos pasos: %+v", state)
	}
	luis.get("/api/v1/spaces").expectError(http.StatusForbidden, "two_factor_setup_required")
	luis.get("/api/v1/spaces/"+casa.ID).expectError(http.StatusForbidden, "two_factor_setup_required")
	luis.get("/api/v1/spaces/"+casa.ID+"/people").expectError(http.StatusForbidden, "two_factor_setup_required")
	// La titular ya los tenía: para ella no cambia nada.
	if state := rosa.session(); state.MustEnableTwoFactor {
		t.Fatalf("la titular ya tenía los dos pasos: %+v", state)
	}
	rosa.get("/api/v1/spaces/" + casa.ID).expect(http.StatusOK)

	// Mi cuenta sigue abierta: ahí se activan.
	luis.get("/api/v1/account").expect(http.StatusOK)
	luis.enableTwoFactor()
	if state := luis.session(); state.MustEnableTwoFactor {
		t.Fatalf("con los dos pasos activos ya no hay nada pendiente: %+v", state)
	}
	var space spaceView
	luis.get("/api/v1/spaces/" + casa.ID).expect(http.StatusOK).decode(&space)
	if space.Role != "editor" {
		t.Errorf("Luis debía recuperar su rol de Editor: %+v", space)
	}
	// Con la exigencia activa no se pueden desactivar.
	luis.post("/api/v1/account/2fa/disable", map[string]string{"password": testPassword, "code": "000000"}).
		expectError(http.StatusForbidden, "two_factor_mandatory")

	// La titular ve quién ya cumplió y después quita la exigencia.
	own = rosa.ownClient()
	if len(own.Users) != 2 || !own.Users[0].TwoFactorEnabled || !own.Users[1].TwoFactorEnabled {
		t.Errorf("la titular debía ver que los dos tienen activos los dos pasos: %+v", own.Users)
	}
	rosa.patch("/api/v1/client", map[string]any{"require_2fa": false}).expect(http.StatusOK).decode(&own)
	if own.RequireTwoFactor || f.auditCount("client.updated") != 2 {
		t.Errorf("la exigencia debía quitarse y quedar en la bitácora: %+v", own)
	}
	if state := luis.session(); state.User.TwoFactorRequired {
		t.Errorf("sin la exigencia, Luis ya no está obligado: %+v", state.User)
	}
}

// TestClientCancelsInvitations comprueba, por la API, cancelar una invitación pendiente (el
// lugar y el correo quedan libres) y el tope de invitaciones del día, que responde 429 con la
// hora en que se libera (D-036).
func TestClientCancelsInvitations(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	rosa, _ := f.ownerBrowser(admin, "Familia Robles", "rosa@example.test")

	luisUser := rosa.invite("Luis Robles", "luis@example.test")
	rosa.invite("Carla Robles", "carla@example.test")
	rosa.post("/api/v1/client/users", map[string]string{"name": "Ana Robles", "email": "ana@example.test"}).
		expectError(http.StatusConflict, "conflict")

	answer := rosa.post("/api/v1/client/users/"+luisUser.ID+"/cancel-invitation", nil).expect(http.StatusNoContent)
	if len(answer.body) != 0 {
		t.Errorf("cancelar no debía responder contenido: %s", answer.body)
	}
	own := rosa.ownClient()
	if own.ExtraUsers != 1 || len(own.Users) != 2 {
		t.Errorf("el lugar de Luis debía quedar libre: %+v", own)
	}
	if f.auditCount("user.invitation_cancelled") != 1 {
		t.Error("la cancelación debía quedar en la bitácora")
	}
	rosa.post("/api/v1/client/users/"+luisUser.ID+"/cancel-invitation", nil).expectError(http.StatusNotFound, "not_found")
	rosa.post("/api/v1/client/users/"+own.Users[0].ID+"/cancel-invitation", nil).expectError(http.StatusConflict, "conflict")
	// El correo se puede invitar de nuevo.
	luisAgain := rosa.invite("Luis Robles", "luis@example.test")

	// Van 3 envíos en el día (Luis, Carla y Luis otra vez); con 7 reenvíos se llega a 10 y el
	// siguiente se rechaza.
	for sent := 0; sent < 7; sent++ {
		rosa.post("/api/v1/client/users/"+luisAgain.ID+"/resend-invitation", nil).expect(http.StatusOK)
	}
	limited := rosa.post("/api/v1/client/users/"+luisAgain.ID+"/resend-invitation", nil).
		expectError(http.StatusTooManyRequests, "daily_limit")
	if !strings.Contains(limited.Message, "10 invitaciones") || !strings.Contains(limited.Message, "00:00") {
		t.Errorf("el rechazo debía decir el tope y la hora en que se libera: %q", limited.Message)
	}
	if limited.RetryAfter < 1 {
		t.Errorf("el rechazo debía decir en cuántos segundos se libera: %+v", limited)
	}
}

// TestClientSpaces recorre la administración de los espacios del cliente: crear, listar,
// renombrar, archivar y restaurar.
func TestClientSpaces(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	rosa, _ := f.ownerBrowser(admin, "Familia Robles", "rosa@example.test")
	luis := f.joinClient(rosa, "Luis Robles", "luis@example.test")
	luisID := luis.session().User.ID

	// Crear: nace con la zona horaria del cliente y la titular como Titular.
	answer := rosa.post("/api/v1/client/spaces", map[string]string{"name": "  Casa "}).expect(http.StatusCreated)
	var casa spaceView
	answer.decode(&casa)
	if casa.ID == "" || casa.Name != "Casa" || casa.Timezone != "America/Monterrey" || casa.BaseCurrency != "MXN" || casa.Role != "owner" || casa.ArchivedAt != nil {
		t.Errorf("el espacio nuevo no es el esperado: %+v", casa)
	}
	var negocio spaceView
	rosa.post("/api/v1/client/spaces", map[string]string{"name": "Negocio", "timezone": "America/Tijuana"}).expect(http.StatusCreated).decode(&negocio)
	if negocio.Timezone != "America/Tijuana" {
		t.Errorf("debía respetarse la zona horaria indicada: %+v", negocio)
	}

	// Validación.
	bad := rosa.post("/api/v1/client/spaces", map[string]string{"name": " ", "timezone": "Marte/Olympus"}).expectError(http.StatusBadRequest, "validation_failed")
	if bad.Fields["name"] == "" || bad.Fields["timezone"] == "" {
		t.Errorf("faltaron los problemas de nombre y zona horaria: %v", bad.Fields)
	}
	bad = rosa.post("/api/v1/client/spaces", map[string]string{"name": "casa"}).expectError(http.StatusBadRequest, "validation_failed")
	if !strings.Contains(bad.Fields["name"], "Ya tienes un espacio") {
		t.Errorf("un nombre repetido debía señalarse en su campo: %v", bad.Fields)
	}
	rosa.post("/api/v1/client/spaces", map[string]any{"name": "Rancho", "client_id": casa.ID}).expectError(http.StatusBadRequest, "invalid_json")

	// Lista del cliente, con los miembros de cada espacio.
	rosa.put("/api/v1/spaces/"+casa.ID+"/members/"+luisID, map[string]string{"role": "viewer"}).expect(http.StatusOK)
	var list struct {
		Items []spaceView `json:"items"`
	}
	rosa.get("/api/v1/client/spaces").expect(http.StatusOK).decode(&list)
	if len(list.Items) != 2 || list.Items[0].Name != "Casa" || list.Items[0].Members != 1 || list.Items[1].Name != "Negocio" || list.Items[1].Members != 0 {
		t.Errorf("la lista de espacios del cliente no es la esperada: %+v", list.Items)
	}

	// Renombrar.
	var renamed spaceView
	rosa.patch("/api/v1/client/spaces/"+negocio.ID, map[string]string{"name": "Taller"}).expect(http.StatusOK).decode(&renamed)
	if renamed.Name != "Taller" || renamed.ID != negocio.ID {
		t.Errorf("el espacio debía cambiar de nombre: %+v", renamed)
	}
	missing := rosa.patch("/api/v1/client/spaces/"+negocio.ID, map[string]string{}).expectError(http.StatusBadRequest, "validation_failed")
	if missing.Fields["name"] == "" {
		t.Errorf("faltó el problema del nombre: %v", missing.Fields)
	}
	rosa.patch("/api/v1/client/spaces/"+negocio.ID, map[string]string{"name": "CASA"}).expectError(http.StatusBadRequest, "validation_failed")
	rosa.patch("/api/v1/client/spaces/"+negocio.ID, map[string]string{"name": "Taller", "timezone": "America/Cancun"}).
		expectError(http.StatusBadRequest, "invalid_json")
	rosa.patch("/api/v1/client/spaces/3f0c5e0e-0000-4000-8000-000000000001", map[string]string{"name": "Nada"}).
		expectError(http.StatusNotFound, "not_found")

	// Archivar: sus miembros dejan de verlo; la titular lo sigue teniendo en su lista.
	luis.get("/api/v1/spaces/" + casa.ID).expect(http.StatusOK)
	var archived spaceView
	rosa.post("/api/v1/client/spaces/"+casa.ID+"/archive", nil).expect(http.StatusOK).decode(&archived)
	if archived.ArchivedAt == nil {
		t.Errorf("el espacio debía quedar archivado: %+v", archived)
	}
	rosa.post("/api/v1/client/spaces/"+casa.ID+"/archive", nil).expectError(http.StatusConflict, "conflict")
	luis.get("/api/v1/spaces/"+casa.ID).expectError(http.StatusNotFound, "not_found")
	rosa.get("/api/v1/client/spaces").expect(http.StatusOK).decode(&list)
	if len(list.Items) != 2 || list.Items[0].Name != "Taller" || list.Items[1].Name != "Casa" || list.Items[1].ArchivedAt == nil {
		t.Errorf("el espacio archivado debía ir al final de la lista del cliente: %+v", list.Items)
	}
	// En un espacio archivado no se modifica nada.
	rosa.patch("/api/v1/spaces/"+casa.ID, map[string]string{"timezone": "America/Cancun"}).expectError(http.StatusConflict, "space_archived")
	rosa.post("/api/v1/spaces/"+casa.ID+"/people", map[string]string{"name": "Beto"}).expectError(http.StatusConflict, "space_archived")
	rosa.post("/api/v1/spaces/"+casa.ID+"/select", nil).expectError(http.StatusConflict, "space_archived")

	// Restaurar: todo vuelve a como estaba.
	var restored spaceView
	rosa.post("/api/v1/client/spaces/"+casa.ID+"/restore", nil).expect(http.StatusOK).decode(&restored)
	if restored.ArchivedAt != nil {
		t.Errorf("el espacio debía quedar restaurado: %+v", restored)
	}
	rosa.post("/api/v1/client/spaces/"+casa.ID+"/restore", nil).expectError(http.StatusConflict, "conflict")
	luis.get("/api/v1/spaces/" + casa.ID).expect(http.StatusOK)

	// El titular de otro cliente no ve ni toca estos espacios.
	saul, _ := f.ownerBrowser(admin, "Familia Soto", "saul@example.test")
	saul.patch("/api/v1/client/spaces/"+casa.ID, map[string]string{"name": "Mía"}).expectError(http.StatusNotFound, "not_found")
	saul.post("/api/v1/client/spaces/"+casa.ID+"/archive", nil).expectError(http.StatusNotFound, "not_found")
	saul.get("/api/v1/client/spaces").expect(http.StatusOK).decode(&list)
	if len(list.Items) != 0 {
		t.Errorf("otro cliente no debía ver espacios ajenos: %+v", list.Items)
	}
	if f.auditCount("space.created") != 2 || f.auditCount("space.updated") != 1 || f.auditCount("space.archived") != 1 || f.auditCount("space.restored") != 1 {
		t.Error("cada cambio a los espacios debía quedar una vez en la bitácora")
	}
}

package e2e

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
)

// Datos sintéticos de la prueba de la etapa 2: los espacios y los usuarios adicionales del
// cliente. Las contraseñas solo existen en la base temporal.
const (
	homeSpace     = "Casa"
	businessSpace = "Negocio"
	// businessTimezone es una zona distinta a la del cliente, para comprobar que se guarda.
	businessTimezone = "America/Tijuana"

	betoEmail    = "beto@ejemplo.test"
	betoName     = "Beto Ejemplo"
	betoPassword = "lancha-tibia-mostaza-52"

	carlaEmail    = "carla@ejemplo.test"
	carlaName     = "Carla Ejemplo"
	carlaPassword = "farol-ancho-ciruela-74"

	// Darío es el tercer usuario adicional: el que ya no cabe en el límite del cliente.
	darioEmail = "dario@ejemplo.test"
	darioName  = "Darío Ejemplo"
)

// spaceRow es un espacio como lo ve un usuario: con el rol que tiene en él.
type spaceRow struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
	Role     string `json:"role"`
}

// spaceOverview es la respuesta de GET /spaces: los espacios del usuario y el último que usó.
type spaceOverview struct {
	Spaces      []spaceRow `json:"spaces"`
	LastSpaceID string     `json:"last_space_id"`
}

// clientUserRow es un usuario del cliente como lo ve su titular.
type clientUserRow struct {
	ID               string `json:"id"`
	Email            string `json:"email"`
	Status           string `json:"status"`
	IsClientOwner    bool   `json:"is_client_owner"`
	TwoFactorEnabled bool   `json:"two_factor_enabled"`
	RevokedByOwner   bool   `json:"revoked_by_owner"`
}

// ownClient es el cliente como lo ve su titular en la configuración del cliente.
type ownClient struct {
	RequireTwoFactor bool            `json:"require_2fa"`
	MaxExtraUsers    int             `json:"max_extra_users"`
	ExtraUsers       int             `json:"extra_users"`
	Users            []clientUserRow `json:"users"`
}

// memberRow es un miembro de un espacio.
type memberRow struct {
	UserID     string `json:"user_id"`
	Status     string `json:"status"`
	Role       string `json:"role"`
	PersonID   string `json:"person_id"`
	PersonName string `json:"person_name"`
}

// personRow es una persona de un espacio.
type personRow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Color  string `json:"color"`
	UserID string `json:"user_id"`
}

// spaceAuditRow es un renglón de la bitácora de un espacio.
type spaceAuditRow struct {
	Action     string         `json:"action"`
	Entity     string         `json:"entity"`
	ActorEmail string         `json:"actor_email"`
	Target     string         `json:"target"`
	Before     map[string]any `json:"before"`
	After      map[string]any `json:"after"`
}

// mailRow es un correo de la cola tal como está guardado en la base.
type mailRow struct {
	kind   string
	status string
	// subject, html y text son las columnas cifradas. Van nulas cuando el correo ya salió.
	subject []byte
	html    []byte
	text    []byte
	// plain es la fila completa en texto, como la vería quien consultara la tabla.
	plain string
}

// content devuelve las columnas cifradas del correo, por nombre.
func (mail mailRow) content() map[string][]byte {
	return map[string][]byte{
		"subject_enc":   mail.subject,
		"body_html_enc": mail.html,
		"body_text_enc": mail.text,
	}
}

// TestSpacesAcceptance recorre, con el binario compilado y una base vacía, los criterios de
// aceptación de la etapa 2: el titular crea espacios, invita a sus usuarios hasta el límite y
// les da un rol por espacio; cada quien ve solo sus espacios; revocar cierra las sesiones;
// exigir la verificación en dos pasos obliga a activarla; se puede cambiar de app
// autenticadora sin perder el acceso; nadie alcanza las credenciales de otro; el correo en
// cola no se puede leer en la base, y la bitácora dice quién cambió qué.
func TestSpacesAcceptance(t *testing.T) {
	deployed := newDeployment(t)
	konto, baseURL, mailDir := deployed.konto, deployed.baseURL, deployed.mailDir

	step(t, "se prepara la instalación: base al día, la API corriendo y un superadministrador con dos pasos")
	konto.run(t, "migrate")
	created := konto.run(t, "admin", "create-superadmin", "--email", superadminEmail, "--name", superadminName)
	konto.start(t, "api")
	waitForHealth(t, baseURL)
	root, _ := acceptInvitation(t, baseURL, created, superadminPassword)
	activateTwoFactor(t, root, superadminPassword)
	ownerDatabase := openDatabase(t, deployed.database.OwnerURL, "konto-e2e-owner")
	appDatabase := openDatabase(t, deployed.database.AppURL, "konto-e2e-app")

	step(t, "el correo espera cifrado en la cola: sin el worker, la invitación del titular no se puede leer en la base")
	// Frases que traería el correo si estuviera guardado en claro: el nombre del producto
	// (va en todos los asuntos), el enlace con su token y el nombre del destinatario.
	legible := []string{"Konto", baseURL, "#token=", ownerName}
	var client clientRow
	root.post("/api/v1/admin/clients", map[string]string{
		"name":        clientName,
		"owner_name":  ownerName,
		"owner_email": ownerEmail,
	}).expect(http.StatusCreated).decode(&client)
	queued := mailQueue(t, ownerDatabase, ownerEmail)
	if len(queued) != 1 || queued[0].kind != "invitation" || queued[0].status != "pending" {
		t.Fatalf("la invitación del titular debe estar pendiente en la cola: %d correo(s)", len(queued))
	}
	for column, value := range queued[0].content() {
		if len(value) == 0 {
			t.Fatalf("un correo pendiente debe traer su contenido cifrado y %s está vacío", column)
		}
	}
	expectUnreadable(t, queued[0], legible)
	for _, column := range tableColumns(t, ownerDatabase, "email_outbox") {
		if column == "subject" || column == "body_html" || column == "body_text" {
			t.Errorf("la cola de correo conserva la columna en claro %q", column)
		}
	}

	step(t, "el worker descifra el correo, lo entrega y deja de guardar su contenido")
	konto.start(t, "worker")
	invitation := waitForMail(t, mailDir, "invitation", ownerEmail, baseURL+"/invitacion#token=")
	if !strings.Contains(invitation, ownerName) {
		t.Fatalf("el correo entregado debe poder leerse y saludar a %s", ownerName)
	}
	delivered := waitForMailStatus(t, ownerDatabase, ownerEmail, "sent")
	for column, value := range delivered.content() {
		if value != nil {
			t.Errorf("un correo ya enviado no debe conservar %s", column)
		}
	}

	step(t, "el titular acepta su invitación y todavía no tiene ningún espacio")
	owner, ownerState := acceptInvitation(t, baseURL, invitation, ownerPassword)
	if !ownerState.User.IsClientOwner || ownerState.Client == nil || ownerState.Client.Name != clientName {
		t.Fatalf("la sesión debe ser del titular de %q: %+v", clientName, ownerState)
	}
	clientID, ownerID := ownerState.Client.ID, ownerState.User.ID
	expectSpaces(t, owner, ownerName, map[string]string{})

	step(t, "el titular crea dos espacios")
	var home, business spaceRow
	owner.post("/api/v1/client/spaces", map[string]string{"name": homeSpace}).
		expect(http.StatusCreated).decode(&home)
	owner.post("/api/v1/client/spaces", map[string]string{"name": businessSpace, "timezone": businessTimezone}).
		expect(http.StatusCreated).decode(&business)
	if home.Role != "owner" || business.Role != "owner" || business.Timezone != businessTimezone {
		t.Fatalf("el titular debe quedar como Titular de sus espacios, cada uno con su zona horaria: %+v, %+v", home, business)
	}
	expectSpaces(t, owner, ownerName, map[string]string{homeSpace: "owner", businessSpace: "owner"})
	repeated := owner.post("/api/v1/client/spaces", map[string]string{"name": homeSpace}).
		expectError(http.StatusBadRequest, "validation_failed")
	if repeated.Fields["name"] == "" {
		t.Fatalf("un espacio con nombre repetido debe señalar el nombre: %+v", repeated)
	}

	step(t, "invita a dos usuarios; el tercero se rechaza con un mensaje claro")
	var betoUser, carlaUser clientUserRow
	owner.post("/api/v1/client/users", map[string]string{"name": betoName, "email": betoEmail}).
		expect(http.StatusCreated).decode(&betoUser)
	owner.post("/api/v1/client/users", map[string]string{"name": carlaName, "email": carlaEmail}).
		expect(http.StatusCreated).decode(&carlaUser)
	if betoUser.Status != "invited" || carlaUser.Status != "invited" || betoUser.IsClientOwner {
		t.Fatalf("los usuarios nuevos deben quedar invitados y sin ser titulares: %+v, %+v", betoUser, carlaUser)
	}
	rejected := owner.post("/api/v1/client/users", map[string]string{"name": darioName, "email": darioEmail}).
		expectError(http.StatusConflict, "conflict")
	for _, phrase := range []string{"ya tiene sus 2 usuarios adicionales", "revoca el acceso de otro usuario"} {
		if !strings.Contains(rejected.Message, phrase) {
			t.Fatalf("el rechazo del tercer usuario debe explicar el límite y qué hacer (%q): %q", phrase, rejected.Message)
		}
	}
	var settings ownClient
	owner.get("/api/v1/client").expect(http.StatusOK).decode(&settings)
	if settings.MaxExtraUsers != 2 || settings.ExtraUsers != 2 || len(settings.Users) != 3 {
		t.Fatalf("el cliente debe tener al titular y sus 2 usuarios adicionales, sin el tercero: %+v", settings)
	}

	step(t, "las invitaciones llegan por correo y cada usuario define su contraseña")
	beto, betoState := acceptInvitation(t, baseURL,
		waitForMail(t, mailDir, "invitation", betoEmail, baseURL+"/invitacion#token="), betoPassword)
	carla, _ := acceptInvitation(t, baseURL,
		waitForMail(t, mailDir, "invitation", carlaEmail, baseURL+"/invitacion#token="), carlaPassword)
	if betoState.User.ID != betoUser.ID || betoState.User.IsClientOwner || betoState.Client.ID != clientID {
		t.Fatalf("la sesión de Beto debe ser la del usuario invitado, en el mismo cliente: %+v", betoState)
	}

	step(t, "un usuario sin rol no ve ningún espacio, ni sabe cuáles existen")
	expectSpaces(t, beto, betoName, map[string]string{})
	beto.get("/api/v1/spaces/"+home.ID).expectError(http.StatusNotFound, "not_found")

	step(t, "el titular asigna los roles: Beto es Editor en Casa y Lector en Negocio; Carla, Editora en Negocio")
	var member memberRow
	owner.put("/api/v1/spaces/"+home.ID+"/members/"+betoUser.ID, map[string]string{"role": "viewer"}).
		expect(http.StatusOK).decode(&member)
	if member.Role != "viewer" || member.PersonID == "" || member.PersonName != betoName {
		t.Fatalf("al agregar a Beto debe quedar como Lector y con su persona ligada: %+v", member)
	}
	owner.put("/api/v1/spaces/"+home.ID+"/members/"+betoUser.ID, map[string]string{"role": "editor"}).
		expect(http.StatusOK).decode(&member)
	if member.Role != "editor" {
		t.Fatalf("el cambio de rol debe dejar a Beto como Editor: %+v", member)
	}
	owner.put("/api/v1/spaces/"+business.ID+"/members/"+betoUser.ID, map[string]string{"role": "viewer"}).
		expect(http.StatusOK)
	owner.put("/api/v1/spaces/"+business.ID+"/members/"+carlaUser.ID, map[string]string{"role": "editor"}).
		expect(http.StatusOK)

	step(t, "cada usuario ve solo los espacios donde tiene rol")
	expectSpaces(t, owner, ownerName, map[string]string{homeSpace: "owner", businessSpace: "owner"})
	expectSpaces(t, beto, betoName, map[string]string{homeSpace: "editor", businessSpace: "viewer"})
	expectSpaces(t, carla, carlaName, map[string]string{businessSpace: "editor"})
	carla.get("/api/v1/spaces/"+home.ID).expectError(http.StatusNotFound, "not_found")
	carla.get("/api/v1/spaces/"+home.ID+"/people").expectError(http.StatusNotFound, "not_found")
	carla.post("/api/v1/spaces/"+home.ID+"/select", nil).expectError(http.StatusNotFound, "not_found")

	step(t, "al agregar a un usuario se crea su persona, y el rol decide lo que cada quien puede hacer")
	var people struct {
		Items []personRow `json:"items"`
	}
	beto.get("/api/v1/spaces/" + home.ID + "/people").expect(http.StatusOK).decode(&people)
	linked := map[string]string{}
	for _, person := range people.Items {
		linked[person.UserID] = person.Name
		if person.Color == "" {
			t.Errorf("la persona %q debe tener un color", person.Name)
		}
	}
	if want := map[string]string{ownerID: ownerName, betoUser.ID: betoName}; !maps.Equal(linked, want) {
		t.Fatalf("Casa debe tener una persona por cada miembro (el titular y Beto): %v", linked)
	}
	// Ni el Editor ni el Lector administran el espacio: eso es solo del Titular.
	beto.get("/api/v1/spaces/"+home.ID+"/members").expectError(http.StatusForbidden, "forbidden")
	beto.get("/api/v1/spaces/"+home.ID+"/audit").expectError(http.StatusForbidden, "forbidden")
	beto.patch("/api/v1/spaces/"+home.ID, map[string]string{"timezone": businessTimezone}).
		expectError(http.StatusForbidden, "forbidden")
	beto.put("/api/v1/spaces/"+home.ID+"/members/"+betoUser.ID, map[string]string{"role": "owner"}).
		expectError(http.StatusForbidden, "forbidden")
	beto.post("/api/v1/spaces/"+business.ID+"/people", map[string]string{"name": "Proveedor"}).
		expectError(http.StatusForbidden, "forbidden")

	step(t, "el selector recuerda el último espacio usado")
	beto.post("/api/v1/spaces/"+business.ID+"/select", nil).expect(http.StatusNoContent)
	var overview spaceOverview
	beto.get("/api/v1/spaces").expect(http.StatusOK).decode(&overview)
	if overview.LastSpaceID != business.ID {
		t.Fatalf("el último espacio usado por Beto debe ser Negocio y es %q", overview.LastSpaceID)
	}

	step(t, "la bitácora del espacio dice quién hizo cada cambio, con el valor de antes y el de después")
	history := spaceAudit(t, owner, home.ID, "")
	added := findAudit(t, history, "member.added")
	if added.ActorEmail != ownerEmail || added.Target != betoName || added.After["role"] != "viewer" {
		t.Fatalf("la bitácora debe decir que el titular agregó a Beto como Lector: %+v", added)
	}
	changed := findAudit(t, history, "member.role_changed")
	if changed.ActorEmail != ownerEmail || changed.Target != betoName ||
		changed.Before["role"] != "viewer" || changed.After["role"] != "editor" {
		t.Fatalf("la bitácora debe decir que el titular cambió a Beto de Lector a Editor: %+v", changed)
	}
	findAudit(t, history, "space.created")
	findAudit(t, history, "person.created")
	filtered := spaceAudit(t, owner, home.ID, "entity=member&action=member.role_changed&user_id="+ownerID)
	if len(filtered) != 1 || filtered[0].Action != "member.role_changed" {
		t.Fatalf("el filtro por tipo, acción y usuario debe dejar solo el cambio de rol: %+v", filtered)
	}
	if other := spaceAudit(t, owner, home.ID, "user_id="+betoUser.ID); len(other) != 0 {
		t.Fatalf("Beto no hizo ningún cambio en Casa y la bitácora le atribuye %d", len(other))
	}

	step(t, "un usuario no alcanza las credenciales de otro de su cliente, ni por la API ni con una consulta directa")
	// Por la API, a los usuarios del cliente solo los administra el titular.
	beto.get("/api/v1/client").expectError(http.StatusForbidden, "forbidden")
	beto.post("/api/v1/client/users/"+carlaUser.ID+"/revoke", nil).expectError(http.StatusForbidden, "forbidden")
	beto.post("/api/v1/client/users/"+carlaUser.ID+"/resend-invitation", nil).expectError(http.StatusForbidden, "forbidden")
	beto.patch("/api/v1/client", map[string]bool{"require_2fa": true}).expectError(http.StatusForbidden, "forbidden")
	// Y si una ruta se equivocara, la base tampoco la dejaría pasar: ni siquiera al titular.
	expectCredentialsOutOfReach(t, appDatabase, clientID, betoUser.ID, carlaUser.ID, "Beto contra Carla")
	expectCredentialsOutOfReach(t, appDatabase, clientID, betoUser.ID, ownerID, "Beto contra el titular")
	expectCredentialsOutOfReach(t, appDatabase, clientID, ownerID, betoUser.ID, "el titular contra Beto")
	if state := carla.currentSession(); !state.Authenticated {
		t.Fatalf("los intentos contra las credenciales de Carla no deben cerrar su sesión")
	}

	step(t, "revocar a un usuario cierra sus sesiones al instante")
	var revoked clientUserRow
	owner.post("/api/v1/client/users/"+carlaUser.ID+"/revoke", nil).expect(http.StatusOK).decode(&revoked)
	if revoked.Status != "disabled" || !revoked.RevokedByOwner {
		t.Fatalf("Carla debe quedar con el acceso revocado por el titular: %+v", revoked)
	}
	carla.get("/api/v1/spaces").expectError(http.StatusUnauthorized, "not_authenticated")
	if state := carla.currentSession(); state.Authenticated {
		t.Fatalf("al revocarle el acceso, la sesión de Carla debe cerrarse")
	}
	carlaLogin := map[string]string{"email": carlaEmail, "password": carlaPassword}
	newBrowser(t, baseURL).post("/api/v1/auth/login", carlaLogin).expectError(http.StatusForbidden, "account_disabled")

	step(t, "al restaurarle el acceso recupera el rol que tenía")
	var restored clientUserRow
	owner.post("/api/v1/client/users/"+carlaUser.ID+"/restore", nil).expect(http.StatusOK).decode(&restored)
	if restored.Status != "active" {
		t.Fatalf("Carla debe quedar activa otra vez: %+v", restored)
	}
	carla = signIn(t, baseURL, carlaEmail, carlaPassword, nil)
	expectSpaces(t, carla, carlaName, map[string]string{businessSpace: "editor"})

	step(t, "a quien desactiva el superadministrador, el titular no puede devolverle el acceso")
	root.post("/api/v1/admin/users/"+carlaUser.ID+"/disable", nil).expect(http.StatusOK)
	carla.get("/api/v1/spaces").expectError(http.StatusUnauthorized, "not_authenticated")
	owner.post("/api/v1/client/users/"+carlaUser.ID+"/restore", nil).expectError(http.StatusConflict, "conflict")
	owner.post("/api/v1/client/users/"+carlaUser.ID+"/revoke", nil).expectError(http.StatusConflict, "conflict")
	newBrowser(t, baseURL).post("/api/v1/auth/login", carlaLogin).expectError(http.StatusForbidden, "account_disabled")
	// Solo el panel la reactiva, y vuelve con su rol.
	root.post("/api/v1/admin/users/"+carlaUser.ID+"/enable", nil).expect(http.StatusOK)
	carla = signIn(t, baseURL, carlaEmail, carlaPassword, nil)
	expectSpaces(t, carla, carlaName, map[string]string{businessSpace: "editor"})

	step(t, "con la verificación en dos pasos obligatoria, quien no la tiene no llega a ningún espacio")
	// El titular solo la exige si él ya la tiene (D-036).
	owner.patch("/api/v1/client", map[string]bool{"require_2fa": true}).expectError(http.StatusConflict, "conflict")
	ownerApp := activateTwoFactor(t, owner, ownerPassword)
	owner.patch("/api/v1/client", map[string]bool{"require_2fa": true}).expect(http.StatusOK).decode(&settings)
	if !settings.RequireTwoFactor {
		t.Fatalf("el cliente debe quedar con la verificación en dos pasos obligatoria: %+v", settings)
	}
	if state := beto.currentSession(); !state.Authenticated || !state.MustEnableTwoFactor {
		t.Fatalf("la sesión de Beto debe seguir abierta, pero obligada a activar los dos pasos: %+v", state)
	}
	for _, path := range []string{
		"/api/v1/spaces",
		"/api/v1/spaces/" + home.ID,
		"/api/v1/spaces/" + home.ID + "/people",
		"/api/v1/spaces/" + business.ID,
	} {
		beto.get(path).expectError(http.StatusForbidden, "two_factor_setup_required")
	}
	beto.post("/api/v1/spaces/"+home.ID+"/select", nil).expectError(http.StatusForbidden, "two_factor_setup_required")
	// El titular, que ya la tenía, sigue en lo suyo.
	owner.get("/api/v1/spaces/" + home.ID + "/members").expect(http.StatusOK)
	// Mi cuenta sigue abierta: es donde se activa.
	beto.get("/api/v1/account").expect(http.StatusOK)

	step(t, "al activarla recuperan el acceso, y ya no la pueden desactivar")
	betoApp := activateTwoFactor(t, beto, betoPassword)
	expectSpaces(t, beto, betoName, map[string]string{homeSpace: "editor", businessSpace: "viewer"})
	beto.post("/api/v1/account/2fa/disable", map[string]string{"password": betoPassword, "code": "000000"}).
		expectError(http.StatusForbidden, "two_factor_mandatory")
	expectSpaces(t, signIn(t, baseURL, betoEmail, betoPassword, betoApp), betoName,
		map[string]string{homeSpace: "editor", businessSpace: "viewer"})
	owner.get("/api/v1/client").expect(http.StatusOK).decode(&settings)
	pending := map[string]bool{}
	for _, user := range settings.Users {
		pending[user.Email] = !user.TwoFactorEnabled
	}
	if want := map[string]bool{ownerEmail: false, betoEmail: false, carlaEmail: true}; !maps.Equal(pending, want) {
		t.Fatalf("el titular debe ver quién ya activó los dos pasos (solo falta Carla): %v", pending)
	}

	step(t, "se puede cambiar de app autenticadora sin perder el acceso")
	// Con la contraseña no basta: quien tenga la sesión abierta en un equipo ajeno no puede
	// llevarse el segundo factor a su propio teléfono.
	withoutCode := owner.post("/api/v1/account/2fa/setup", map[string]string{"password": ownerPassword}).
		expectError(http.StatusBadRequest, "validation_failed")
	if withoutCode.Fields["code"] == "" {
		t.Fatalf("el cambio de app autenticadora debe pedir un código de la app actual: %+v", withoutCode)
	}
	var setup struct {
		Secret string `json:"secret"`
	}
	owner.post("/api/v1/account/2fa/setup", map[string]string{"password": ownerPassword, "code": ownerApp.code(t)}).
		expect(http.StatusOK).decode(&setup)
	if setup.Secret == "" || setup.Secret == ownerApp.secret {
		t.Fatalf("el cambio debe entregar un secreto nuevo para la app autenticadora")
	}
	// Mientras el cambio no se confirme, la app anterior sigue valiendo: dejarlo a medias no
	// le quita el acceso a nadie.
	elsewhere := signIn(t, baseURL, ownerEmail, ownerPassword, ownerApp)
	newApp := &authenticator{secret: setup.Secret}
	confirmAuthenticator(t, owner, newApp)
	owner.get("/api/v1/client").expect(http.StatusOK)
	if state := elsewhere.currentSession(); state.Authenticated {
		t.Fatalf("al cambiar de app autenticadora se deben cerrar las demás sesiones")
	}
	// La app anterior ya no sirve. Se prueba con el código que mostraría en este momento, de
	// un periodo que el servidor todavía no ha usado: lo único que lo invalida es el cambio.
	oldApp := &authenticator{secret: ownerApp.secret, lastStep: newApp.lastStep}
	stale := newBrowser(t, baseURL)
	if state := stale.session(http.MethodPost, "/api/v1/auth/login",
		map[string]string{"email": ownerEmail, "password": ownerPassword}); !state.PendingTwoFactor {
		t.Fatalf("el acceso del titular debe pedir el código: %+v", state)
	}
	stale.post("/api/v1/auth/login/2fa", map[string]any{"code": oldApp.code(t), "remember": false}).
		expectError(http.StatusBadRequest, "invalid_code")
	expectSpaces(t, signIn(t, baseURL, ownerEmail, ownerPassword, newApp), ownerName,
		map[string]string{homeSpace: "owner", businessSpace: "owner"})

	step(t, "la bitácora de plataforma registra lo que el titular hizo con su cliente, y nada de sus espacios")
	recorded := auditActions(t, root)
	for _, action := range []string{
		"client.created",
		"user.invited",
		"user.access_revoked",
		"user.access_restored",
		"user.disabled",
		"user.enabled",
		"client.updated",
		"auth.2fa_enabled",
	} {
		if !recorded[action] {
			t.Errorf("a la bitácora de plataforma le falta la acción %q", action)
		}
	}
	for action := range recorded {
		for _, prefix := range []string{"space.", "member.", "person."} {
			if strings.HasPrefix(action, prefix) {
				t.Errorf("la bitácora de plataforma no debe traer lo que pasa dentro de un espacio: %q", action)
			}
		}
	}

	step(t, "en la cola de correo no queda ningún asunto ni cuerpo legible")
	everything := mailQueue(t, ownerDatabase, "")
	if len(everything) < 3 {
		t.Fatalf("la cola debe conservar el registro de los correos de la corrida y tiene %d", len(everything))
	}
	for _, mail := range everything {
		expectUnreadable(t, mail, legible)
	}
}

// expectSpaces comprueba que el usuario del navegador vea exactamente los espacios
// indicados, cada uno con su rol. want va por nombre del espacio.
func expectSpaces(t *testing.T, user *browser, who string, want map[string]string) {
	t.Helper()
	var overview spaceOverview
	user.get("/api/v1/spaces").expect(http.StatusOK).decode(&overview)
	got := map[string]string{}
	for _, space := range overview.Spaces {
		got[space.Name] = space.Role
	}
	if len(got) != len(overview.Spaces) || !maps.Equal(got, want) {
		t.Fatalf("%s debe ver los espacios %v y ve %v", who, want, got)
	}
}

// spaceAudit lee completa la bitácora de un espacio, página por página, con los filtros
// indicados (en formato de dirección, o vacío para no filtrar). Va de lo más reciente a lo
// más antiguo.
func spaceAudit(t *testing.T, user *browser, spaceID string, filters string) []spaceAuditRow {
	t.Helper()
	var rows []spaceAuditRow
	cursor := ""
	for page := 0; page < 50; page++ {
		var list struct {
			Items      []spaceAuditRow `json:"items"`
			NextCursor string          `json:"next_cursor"`
		}
		query := filters
		if cursor != "" {
			query += "&cursor=" + url.QueryEscape(cursor)
		}
		user.get("/api/v1/spaces/" + spaceID + "/audit?" + strings.TrimPrefix(query, "&")).
			expect(http.StatusOK).decode(&list)
		rows = append(rows, list.Items...)
		if list.NextCursor == "" {
			return rows
		}
		cursor = list.NextCursor
	}
	t.Fatalf("la bitácora del espacio no terminó de paginar")
	return nil
}

// findAudit devuelve el renglón más reciente de la bitácora con la acción indicada, y falla
// la prueba si no hay ninguno.
func findAudit(t *testing.T, rows []spaceAuditRow, action string) spaceAuditRow {
	t.Helper()
	for _, row := range rows {
		if row.Action == action {
			return row
		}
	}
	t.Fatalf("a la bitácora del espacio le falta la acción %q", action)
	return spaceAuditRow{}
}

// mailQueue lee de la base los correos en cola para un destinatario, o todos si recipient va
// vacío. Usa el rol dueño, que ve la tabla completa: es lo que encontraría quien tuviera un
// respaldo de la base.
func mailQueue(t *testing.T, owner *db.DB, recipient string) []mailRow {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const query = `
		SELECT
			e.kind,
			e.status,
			e.subject_enc,
			e.body_html_enc,
			e.body_text_enc,
			e::text
		FROM email_outbox e
		WHERE $1 = '' OR e.to_email = $1
		ORDER BY e.created_at, e.id`
	rows, err := owner.Pool().Query(ctx, query, recipient)
	if err != nil {
		t.Fatalf("no se pudo leer la cola de correo: %v", err)
	}
	defer rows.Close()

	var mails []mailRow
	for rows.Next() {
		var mail mailRow
		if err := rows.Scan(&mail.kind, &mail.status, &mail.subject, &mail.html, &mail.text, &mail.plain); err != nil {
			t.Fatalf("no se pudo leer un correo de la cola: %v", err)
		}
		mails = append(mails, mail)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("no se pudo leer la cola de correo: %v", err)
	}
	return mails
}

// waitForMailStatus espera a que el único correo en cola para el destinatario llegue al
// estado indicado, y lo devuelve. El worker entrega el correo y enseguida actualiza la fila:
// entre una cosa y otra pasa un instante.
func waitForMailStatus(t *testing.T, owner *db.DB, recipient string, status string) mailRow {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		mails := mailQueue(t, owner, recipient)
		if len(mails) == 1 && mails[0].status == status {
			return mails[0]
		}
		if time.Now().After(deadline) {
			t.Fatalf("el correo para %s no llegó al estado %q a los 30 segundos", recipient, status)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// expectUnreadable comprueba que un correo de la cola no deje leer ninguna de las frases: ni
// en su contenido cifrado ni en el resto de la fila.
func expectUnreadable(t *testing.T, mail mailRow, phrases []string) {
	t.Helper()
	for column, value := range mail.content() {
		if phrase, found := containsAny(string(value), phrases); found {
			t.Errorf("en la cola de correo se puede leer %q en %s (correo %s)", phrase, column, mail.kind)
		}
	}
	if phrase, found := containsAny(mail.plain, phrases); found {
		t.Errorf("en la cola de correo se puede leer %q (correo %s)", phrase, mail.kind)
	}
}

// tableColumns devuelve los nombres de las columnas de una tabla.
func tableColumns(t *testing.T, owner *db.DB, table string) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const query = `
		SELECT coalesce(array_agg(column_name::text ORDER BY ordinal_position), '{}')
		FROM information_schema.columns
		WHERE table_schema = 'public'
		  AND table_name = $1`
	var columns []string
	if err := owner.Pool().QueryRow(ctx, query, table).Scan(&columns); err != nil {
		t.Fatalf("no se pudieron leer las columnas de %s: %v", table, err)
	}
	if len(columns) == 0 {
		t.Fatalf("la tabla %s no existe", table)
	}
	return columns
}

// expectCredentialsOutOfReach comprueba, con una consulta directa con el rol de la aplicación
// y el alcance de actor, que las credenciales de victim no se pueden leer ni cambiar. Es lo
// que encontraría una ruta de la API mal programada: la base no la deja pasar.
func expectCredentialsOutOfReach(t *testing.T, app *db.DB, clientID string, actor string, victim string, label string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	err := app.InUser(ctx, clientID, actor, func(tx pgx.Tx) error {
		// Sus propias credenciales sí las ve: si lo demás sale vacío no es porque el alcance
		// esté mal puesto.
		const own = `
			SELECT
				(SELECT count(*) FROM users WHERE id = $1 AND password_hash IS NOT NULL),
				(SELECT count(*) FROM sessions WHERE user_id = $1)`
		var ownUsers, ownSessions int
		if err := tx.QueryRow(ctx, own, actor).Scan(&ownUsers, &ownSessions); err != nil {
			return fmt.Errorf("lectura de las credenciales propias: %w", err)
		}
		if ownUsers != 1 || ownSessions == 0 {
			t.Errorf("%s: quien consulta debe ver su propia cuenta y sus sesiones (%d y %d)", label, ownUsers, ownSessions)
		}

		const secrets = `
			SELECT
				password_hash,
				totp_secret_enc
			FROM users
			WHERE id = $1`
		var hash *string
		var secret []byte
		if err := tx.QueryRow(ctx, secrets, victim).Scan(&hash, &secret); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("%s: la consulta de la contraseña ajena debía quedar vacía (error: %v)", label, err)
		}
		for _, table := range []string{"sessions", "auth_tokens", "user_recovery_codes", "trusted_devices"} {
			var found int
			query := "SELECT count(*) FROM " + pgx.Identifier{table}.Sanitize() + " WHERE user_id = $1"
			if err := tx.QueryRow(ctx, query, victim).Scan(&found); err != nil {
				return fmt.Errorf("lectura de %s: %w", table, err)
			}
			if found != 0 {
				t.Errorf("%s: leyó %d fila(s) ajena(s) de %s", label, found, table)
			}
		}
		for _, statement := range []string{
			`UPDATE users SET password_hash = 'robada' WHERE id = $1`,
			`UPDATE users SET totp_secret_enc = NULL, totp_pending_enc = NULL, totp_enabled = false WHERE id = $1`,
			`UPDATE sessions SET revoked_at = now() WHERE user_id = $1`,
			`DELETE FROM user_recovery_codes WHERE user_id = $1`,
			`DELETE FROM auth_tokens WHERE user_id = $1`,
		} {
			result, err := tx.Exec(ctx, statement, victim)
			if err != nil {
				return fmt.Errorf("%s: %w", statement, err)
			}
			if result.RowsAffected() != 0 {
				t.Errorf("%s: %s\n\tcambió %d fila(s) de otro usuario", label, statement, result.RowsAffected())
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("%s: la consulta directa falló: %v", label, err)
	}
}

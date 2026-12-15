package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Pruebas de las rutas de los espacios: el selector, la configuración de cada espacio
// (zona horaria, miembros y personas) y su bitácora.

// overviewView es lo que devuelve GET /api/v1/spaces.
type overviewView struct {
	Spaces      []spaceView `json:"spaces"`
	LastSpaceID string      `json:"last_space_id"`
}

// memberView es un miembro de un espacio como lo devuelve la API.
type memberView struct {
	UserID        string `json:"user_id"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	Status        string `json:"status"`
	Role          string `json:"role"`
	IsClientOwner bool   `json:"is_client_owner"`
	PersonID      string `json:"person_id"`
	PersonName    string `json:"person_name"`
}

// memberListView es lo que devuelve GET /api/v1/spaces/{id}/members.
type memberListView struct {
	Members    []memberView `json:"members"`
	Candidates []struct {
		UserID string `json:"user_id"`
		Name   string `json:"name"`
		Email  string `json:"email"`
		Status string `json:"status"`
	} `json:"candidates"`
	CanGrantOwner bool `json:"can_grant_owner"`
}

// personView es una persona de un espacio como la devuelve la API.
type personView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Color      string     `json:"color"`
	UserID     string     `json:"user_id"`
	UserName   string     `json:"user_name"`
	ArchivedAt *time.Time `json:"archived_at"`
}

// peopleView es lo que devuelve GET /api/v1/spaces/{id}/people.
type peopleView struct {
	Items  []personView `json:"items"`
	Colors []string     `json:"colors"`
}

// spaceAuditItem es un registro de la bitácora de un espacio.
type spaceAuditItem struct {
	ID         string          `json:"id"`
	CreatedAt  time.Time       `json:"created_at"`
	Action     string          `json:"action"`
	Entity     string          `json:"entity"`
	EntityID   string          `json:"entity_id"`
	ActorID    string          `json:"actor_id"`
	ActorName  string          `json:"actor_name"`
	ActorEmail string          `json:"actor_email"`
	Target     string          `json:"target"`
	IP         string          `json:"ip"`
	Before     json.RawMessage `json:"before"`
	After      json.RawMessage `json:"after"`
}

// spaceAuditPage es una página de la bitácora de un espacio.
type spaceAuditPage struct {
	Items      []spaceAuditItem `json:"items"`
	NextCursor string           `json:"next_cursor"`
}

// family es el escenario común de las pruebas de espacios por la API: el cliente «Familia
// Robles» con Rosa de titular, Luis (Editor en «Casa» y Lector en «Negocio») y Carla
// (Titular por rol de «Negocio», sin rol en «Casa»), y aparte otro cliente con Saúl.
type family struct {
	admin, rosa, luis, carla, saul *browser
	rosaID, luisID, carlaID        string
	casa, negocio, ajeno           spaceView
}

// newFamily arma el escenario común, todo por la API.
func (f *fixture) newFamily() family {
	f.t.Helper()
	var h family
	h.admin, _ = f.adminBrowser()
	h.rosa, _ = f.ownerBrowser(h.admin, "Familia Robles", "rosa@example.test")
	h.luis = f.joinClient(h.rosa, "Luis Robles", "luis@example.test")
	h.carla = f.joinClient(h.rosa, "Carla Robles", "carla@example.test")
	h.carla.remote = "198.51.100.31:40000"
	h.rosaID = h.rosa.session().User.ID
	h.luisID = h.luis.session().User.ID
	h.carlaID = h.carla.session().User.ID
	h.casa = h.rosa.createSpace("Casa")
	h.negocio = h.rosa.createSpace("Negocio")
	h.rosa.setMember(h.casa, h.luisID, "editor")
	h.rosa.setMember(h.negocio, h.luisID, "viewer")
	h.rosa.setMember(h.negocio, h.carlaID, "owner")

	h.saul, _ = f.ownerBrowser(h.admin, "Familia Soto", "saul@example.test")
	h.saul.remote = "198.51.100.40:40000"
	h.ajeno = h.saul.createSpace("Casa")
	return h
}

// setMember da a un usuario un rol en un espacio y devuelve al miembro como quedó.
func (b *browser) setMember(space spaceView, userID string, role string) memberView {
	b.f.t.Helper()
	var member memberView
	b.put("/api/v1/spaces/"+space.ID+"/members/"+userID, map[string]string{"role": role}).expect(http.StatusOK).decode(&member)
	return member
}

// mySpaces pide los espacios del navegador, para el selector.
func (b *browser) mySpaces() overviewView {
	b.f.t.Helper()
	var overview overviewView
	b.get("/api/v1/spaces").expect(http.StatusOK).decode(&overview)
	return overview
}

// spaceNames resume una lista de espacios como «Nombre:rol» separados por espacios.
func spaceNames(overview overviewView) string {
	parts := []string{}
	for _, space := range overview.Spaces {
		parts = append(parts, space.Name+":"+space.Role)
	}
	return strings.Join(parts, " ")
}

// TestSpaceSelector comprueba el selector de espacio: cada usuario recibe solo los espacios
// donde tiene rol, con su rol, y se recuerda el último que usó.
func TestSpaceSelector(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newFamily()

	expected := []struct {
		who  *browser
		want string
	}{
		{h.rosa, "Casa:owner Negocio:owner"},
		{h.luis, "Casa:editor Negocio:viewer"},
		{h.carla, "Negocio:owner"},
		{h.saul, "Casa:owner"},
		{h.admin, ""},
	}
	for _, item := range expected {
		overview := item.who.mySpaces()
		if got := spaceNames(overview); got != item.want {
			t.Errorf("se esperaba «%s» y llegó «%s»", item.want, got)
		}
		if overview.Spaces == nil || overview.LastSpaceID != "" {
			t.Errorf("la lista debe venir como arreglo y sin último espacio: %+v", overview)
		}
	}

	// Un espacio: con rol se ve, con su rol; sin rol no existe.
	var space spaceView
	h.luis.get("/api/v1/spaces/" + h.negocio.ID).expect(http.StatusOK).decode(&space)
	if space.ID != h.negocio.ID || space.Name != "Negocio" || space.Role != "viewer" || space.Timezone != "America/Monterrey" || space.BaseCurrency != "MXN" {
		t.Errorf("el espacio no es el esperado: %+v", space)
	}
	h.carla.get("/api/v1/spaces/"+h.casa.ID).expectError(http.StatusNotFound, "not_found")
	h.saul.get("/api/v1/spaces/"+h.casa.ID).expectError(http.StatusNotFound, "not_found")
	h.luis.get("/api/v1/spaces/"+h.ajeno.ID).expectError(http.StatusNotFound, "not_found")
	h.admin.get("/api/v1/spaces/"+h.casa.ID).expectError(http.StatusNotFound, "not_found")
	h.rosa.get("/api/v1/spaces/no-es-un-id").expectError(http.StatusNotFound, "not_found")

	// Elegir un espacio lo deja como el último usado, solo para quien lo eligió.
	h.luis.post("/api/v1/spaces/"+h.negocio.ID+"/select", nil).expect(http.StatusNoContent)
	if overview := h.luis.mySpaces(); overview.LastSpaceID != h.negocio.ID {
		t.Errorf("debía recordarse «Negocio» como el último espacio de Luis: %+v", overview)
	}
	if overview := h.rosa.mySpaces(); overview.LastSpaceID != "" {
		t.Errorf("el último espacio de Luis no es el de Rosa: %+v", overview)
	}
	h.luis.post("/api/v1/spaces/"+h.casa.ID+"/select", nil).expect(http.StatusNoContent)
	if overview := h.luis.mySpaces(); overview.LastSpaceID != h.casa.ID {
		t.Errorf("el último espacio debía cambiar a «Casa»: %+v", overview)
	}
	// No se elige un espacio donde no se tiene rol.
	h.carla.post("/api/v1/spaces/"+h.casa.ID+"/select", nil).expectError(http.StatusNotFound, "not_found")
	h.luis.post("/api/v1/spaces/"+h.ajeno.ID+"/select", nil).expectError(http.StatusNotFound, "not_found")
	// Se recuerda entre sesiones: es del usuario, no del navegador.
	again := f.newBrowser()
	again.remote = "198.51.100.77:40000"
	again.mustLogin("luis@example.test", testPassword)
	if overview := again.mySpaces(); overview.LastSpaceID != h.casa.ID {
		t.Errorf("el último espacio debía recordarse en otro navegador: %+v", overview)
	}
}

// TestSpaceTimezone comprueba el cambio de zona horaria del espacio por su Titular.
func TestSpaceTimezone(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newFamily()

	var space spaceView
	h.carla.patch("/api/v1/spaces/"+h.negocio.ID, map[string]string{"timezone": "America/Tijuana"}).expect(http.StatusOK).decode(&space)
	if space.Timezone != "America/Tijuana" || space.Role != "owner" {
		t.Errorf("la zona horaria debía cambiar: %+v", space)
	}
	bad := h.carla.patch("/api/v1/spaces/"+h.negocio.ID, map[string]string{"timezone": "Marte/Olympus"}).expectError(http.StatusBadRequest, "validation_failed")
	if bad.Fields["timezone"] == "" {
		t.Errorf("faltó el problema de la zona horaria: %v", bad.Fields)
	}
	h.carla.patch("/api/v1/spaces/"+h.negocio.ID, map[string]string{}).expectError(http.StatusBadRequest, "validation_failed")
	// El nombre no se cambia por aquí: es del titular del cliente, en su configuración.
	h.carla.patch("/api/v1/spaces/"+h.negocio.ID, map[string]string{"timezone": "America/Tijuana", "name": "Mío"}).
		expectError(http.StatusBadRequest, "invalid_json")

	h.luis.patch("/api/v1/spaces/"+h.negocio.ID, map[string]string{"timezone": "America/Cancun"}).expectError(http.StatusForbidden, "forbidden")
	h.luis.patch("/api/v1/spaces/"+h.casa.ID, map[string]string{"timezone": "America/Cancun"}).expectError(http.StatusForbidden, "forbidden")
	h.carla.patch("/api/v1/spaces/"+h.casa.ID, map[string]string{"timezone": "America/Cancun"}).expectError(http.StatusNotFound, "not_found")
	h.saul.patch("/api/v1/spaces/"+h.casa.ID, map[string]string{"timezone": "America/Cancun"}).expectError(http.StatusNotFound, "not_found")
	if f.count(`SELECT count(*) FROM spaces WHERE timezone = 'America/Cancun'`) != 0 {
		t.Error("ninguna petición rechazada debió cambiar una zona horaria")
	}
}

// TestSpaceMembers recorre la administración de miembros por la API: lista, alta con su
// persona, cambio de rol y baja, con las reglas de quién puede qué.
func TestSpaceMembers(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newFamily()

	// Lista: la titular del cliente primero; candidatos aparte.
	var list memberListView
	h.rosa.get("/api/v1/spaces/" + h.casa.ID + "/members").expect(http.StatusOK).decode(&list)
	if !list.CanGrantOwner || len(list.Members) != 2 || len(list.Candidates) != 1 {
		t.Fatalf("la lista de miembros de «Casa» no es la esperada: %+v", list)
	}
	if list.Members[0].UserID != h.rosaID || !list.Members[0].IsClientOwner || list.Members[0].Role != "owner" {
		t.Errorf("la titular del cliente debía ir primero, como Titular: %+v", list.Members[0])
	}
	if list.Members[1].UserID != h.luisID || list.Members[1].Role != "editor" || list.Members[1].PersonName != "Luis Robles" || list.Members[1].Email != "luis@example.test" {
		t.Errorf("Luis debía aparecer como Editor, con su persona: %+v", list.Members[1])
	}
	if list.Candidates[0].UserID != h.carlaID {
		t.Errorf("Carla debía aparecer como candidata: %+v", list.Candidates)
	}

	// Alta: Carla entra a «Casa» como Lectora y se le crea su persona.
	member := h.rosa.setMember(h.casa, h.carlaID, "viewer")
	if member.UserID != h.carlaID || member.Role != "viewer" || member.PersonID == "" || member.PersonName != "Carla Robles" {
		t.Errorf("Carla debía quedar como Lectora, con su persona: %+v", member)
	}
	var space spaceView
	h.carla.get("/api/v1/spaces/" + h.casa.ID).expect(http.StatusOK).decode(&space)
	if space.Role != "viewer" {
		t.Errorf("Carla ya debía ver «Casa» como Lectora: %+v", space)
	}
	// Cambio de rol.
	if member = h.rosa.setMember(h.casa, h.carlaID, "editor"); member.Role != "editor" {
		t.Errorf("el rol debía cambiar a Editor: %+v", member)
	}

	// Validación y lo que no existe.
	bad := h.rosa.put("/api/v1/spaces/"+h.casa.ID+"/members/"+h.carlaID, map[string]string{"role": "admin"}).expectError(http.StatusBadRequest, "validation_failed")
	if bad.Fields["role"] == "" {
		t.Errorf("faltó el problema del rol: %v", bad.Fields)
	}
	h.rosa.put("/api/v1/spaces/"+h.casa.ID+"/members/"+h.carlaID, map[string]any{"role": "editor", "client_id": "x"}).
		expectError(http.StatusBadRequest, "invalid_json")
	h.rosa.put("/api/v1/spaces/"+h.casa.ID+"/members/3f0c5e0e-0000-4000-8000-000000000001", map[string]string{"role": "editor"}).
		expectError(http.StatusNotFound, "not_found")
	saulID := h.saul.session().User.ID
	h.rosa.put("/api/v1/spaces/"+h.casa.ID+"/members/"+saulID, map[string]string{"role": "editor"}).expectError(http.StatusNotFound, "not_found")
	h.rosa.put("/api/v1/spaces/"+h.casa.ID+"/members/"+h.rosaID, map[string]string{"role": "viewer"}).expectError(http.StatusConflict, "conflict")

	// Quién no administra miembros.
	h.luis.get("/api/v1/spaces/"+h.casa.ID+"/members").expectError(http.StatusForbidden, "forbidden")
	h.luis.put("/api/v1/spaces/"+h.casa.ID+"/members/"+h.luisID, map[string]string{"role": "owner"}).expectError(http.StatusForbidden, "forbidden")
	h.luis.remove("/api/v1/spaces/"+h.casa.ID+"/members/"+h.carlaID).expectError(http.StatusForbidden, "forbidden")
	h.saul.get("/api/v1/spaces/"+h.casa.ID+"/members").expectError(http.StatusNotFound, "not_found")
	h.saul.put("/api/v1/spaces/"+h.casa.ID+"/members/"+h.luisID, map[string]string{"role": "viewer"}).expectError(http.StatusNotFound, "not_found")

	// El rol Titular es del titular del cliente: Carla, Titular por rol de «Negocio», no lo
	// reparte ni se lo quita, y el mensaje lo explica.
	h.carla.get("/api/v1/spaces/" + h.negocio.ID + "/members").expect(http.StatusOK).decode(&list)
	if list.CanGrantOwner || len(list.Members) != 3 {
		t.Errorf("Carla debía ver a los miembros de «Negocio», sin poder dar el rol Titular: %+v", list)
	}
	reserved := h.carla.put("/api/v1/spaces/"+h.negocio.ID+"/members/"+h.luisID, map[string]string{"role": "owner"}).expectError(http.StatusForbidden, "forbidden")
	if !strings.Contains(reserved.Message, "titular del cliente") {
		t.Errorf("el rechazo debía decir que el rol Titular es del titular del cliente: %q", reserved.Message)
	}
	h.carla.remove("/api/v1/spaces/"+h.negocio.ID+"/members/"+h.carlaID).expectError(http.StatusForbidden, "forbidden")
	// Sí administra a los demás.
	if member = h.carla.setMember(h.negocio, h.luisID, "editor"); member.Role != "editor" {
		t.Errorf("Carla debía poder cambiar el rol de Luis en «Negocio»: %+v", member)
	}

	// Baja: deja de ver el espacio; su persona se conserva.
	h.rosa.remove("/api/v1/spaces/" + h.casa.ID + "/members/" + h.carlaID).expect(http.StatusNoContent)
	h.carla.get("/api/v1/spaces/"+h.casa.ID).expectError(http.StatusNotFound, "not_found")
	h.rosa.remove("/api/v1/spaces/"+h.casa.ID+"/members/"+h.carlaID).expectError(http.StatusNotFound, "not_found")
	h.rosa.remove("/api/v1/spaces/"+h.casa.ID+"/members/"+h.rosaID).expectError(http.StatusConflict, "conflict")
	if f.count(`SELECT count(*) FROM people WHERE space_id = $1 AND user_id = $2`, h.casa.ID, h.carlaID) != 1 {
		t.Error("la persona de Carla debía conservarse al quitarla del espacio")
	}
}

// TestSpacePeople recorre la administración de personas por la API: lista con la paleta de
// colores, alta, cambios, archivado y restauración. Las ve cualquier miembro; las administra
// el Titular.
func TestSpacePeople(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newFamily()

	var people peopleView
	h.luis.get("/api/v1/spaces/" + h.casa.ID + "/people").expect(http.StatusOK).decode(&people)
	// (En este accesorio la titular se llama «Titular de Familia Robles».)
	if len(people.Items) != 2 || people.Items[0].Name != "Luis Robles" || people.Items[1].Name != "Titular de Familia Robles" || people.Items[1].UserID != h.rosaID {
		t.Errorf("«Casa» debía tener a las personas de Luis y de la titular: %+v", people.Items)
	}
	if len(people.Colors) != 10 || people.Colors[0] != "blue" {
		t.Errorf("la respuesta debía traer la paleta de colores: %v", people.Colors)
	}

	// Alta, con y sin color.
	var beto personView
	h.rosa.post("/api/v1/spaces/"+h.casa.ID+"/people", map[string]string{"name": " Beto ", "color": "teal"}).expect(http.StatusCreated).decode(&beto)
	if beto.ID == "" || beto.Name != "Beto" || beto.Color != "teal" || beto.UserID != "" || beto.ArchivedAt != nil {
		t.Errorf("la persona nueva no es la esperada: %+v", beto)
	}
	var ana personView
	h.rosa.post("/api/v1/spaces/"+h.casa.ID+"/people", map[string]string{"name": "Ana"}).expect(http.StatusCreated).decode(&ana)
	if ana.Color == "" || ana.Color == "teal" {
		t.Errorf("sin color debía asignarse uno libre de la paleta: %+v", ana)
	}
	bad := h.rosa.post("/api/v1/spaces/"+h.casa.ID+"/people", map[string]string{"name": "", "color": "#fff", "user_id": "x"}).
		expectError(http.StatusBadRequest, "validation_failed")
	if bad.Fields["name"] == "" || bad.Fields["color"] == "" || bad.Fields["user_id"] == "" {
		t.Errorf("faltaron problemas de validación: %v", bad.Fields)
	}
	bad = h.rosa.post("/api/v1/spaces/"+h.casa.ID+"/people", map[string]string{"name": "beto"}).expectError(http.StatusBadRequest, "validation_failed")
	if bad.Fields["name"] == "" {
		t.Errorf("un nombre repetido debía señalarse en su campo: %v", bad.Fields)
	}
	h.rosa.post("/api/v1/spaces/"+h.casa.ID+"/people", map[string]any{"name": "Nico", "space_id": h.negocio.ID}).
		expectError(http.StatusBadRequest, "invalid_json")

	// Cambios: solo lo que viene.
	var updated personView
	h.rosa.patch("/api/v1/spaces/"+h.casa.ID+"/people/"+beto.ID, map[string]string{"name": "Beto Robles"}).expect(http.StatusOK).decode(&updated)
	if updated.Name != "Beto Robles" || updated.Color != "teal" {
		t.Errorf("debía cambiar solo el nombre: %+v", updated)
	}
	h.rosa.patch("/api/v1/spaces/"+h.casa.ID+"/people/"+beto.ID, map[string]string{"color": "amber"}).expect(http.StatusOK).decode(&updated)
	if updated.Name != "Beto Robles" || updated.Color != "amber" {
		t.Errorf("debía cambiar solo el color: %+v", updated)
	}
	// Ligarla a un usuario con acceso al espacio que no tenga ya persona: Carla no tiene
	// acceso a «Casa» y Luis ya tiene la suya.
	h.rosa.patch("/api/v1/spaces/"+h.casa.ID+"/people/"+beto.ID, map[string]string{"user_id": h.carlaID}).expectError(http.StatusBadRequest, "validation_failed")
	h.rosa.patch("/api/v1/spaces/"+h.casa.ID+"/people/"+beto.ID, map[string]string{"user_id": h.luisID}).expectError(http.StatusBadRequest, "validation_failed")
	h.rosa.patch("/api/v1/spaces/"+h.casa.ID+"/people/"+beto.ID, map[string]string{"color": "gris"}).expectError(http.StatusBadRequest, "validation_failed")
	h.rosa.patch("/api/v1/spaces/"+h.casa.ID+"/people/3f0c5e0e-0000-4000-8000-000000000001", map[string]string{"name": "Nadie"}).
		expectError(http.StatusNotFound, "not_found")
	// Una persona de «Casa» no existe en «Negocio».
	h.rosa.patch("/api/v1/spaces/"+h.negocio.ID+"/people/"+beto.ID, map[string]string{"name": "Colado"}).expectError(http.StatusNotFound, "not_found")

	// Archivar y restaurar.
	var archived personView
	h.rosa.post("/api/v1/spaces/"+h.casa.ID+"/people/"+beto.ID+"/archive", nil).expect(http.StatusOK).decode(&archived)
	if archived.ArchivedAt == nil {
		t.Errorf("la persona debía quedar archivada: %+v", archived)
	}
	h.rosa.post("/api/v1/spaces/"+h.casa.ID+"/people/"+beto.ID+"/archive", nil).expectError(http.StatusConflict, "conflict")
	h.rosa.patch("/api/v1/spaces/"+h.casa.ID+"/people/"+beto.ID, map[string]string{"name": "Beto II"}).expectError(http.StatusConflict, "conflict")
	h.rosa.get("/api/v1/spaces/" + h.casa.ID + "/people").expect(http.StatusOK).decode(&people)
	if len(people.Items) != 4 || people.Items[3].ID != beto.ID || people.Items[3].ArchivedAt == nil {
		t.Errorf("la persona archivada debía ir al final de la lista: %+v", people.Items)
	}
	var restored personView
	h.rosa.post("/api/v1/spaces/"+h.casa.ID+"/people/"+beto.ID+"/restore", nil).expect(http.StatusOK).decode(&restored)
	if restored.ArchivedAt != nil {
		t.Errorf("la persona debía quedar restaurada: %+v", restored)
	}
	h.rosa.post("/api/v1/spaces/"+h.casa.ID+"/people/"+beto.ID+"/restore", nil).expectError(http.StatusConflict, "conflict")

	// Un Editor y un Lector las ven, pero no las administran; sin rol, el espacio no existe.
	h.luis.post("/api/v1/spaces/"+h.casa.ID+"/people", map[string]string{"name": "Nico"}).expectError(http.StatusForbidden, "forbidden")
	h.luis.patch("/api/v1/spaces/"+h.casa.ID+"/people/"+beto.ID, map[string]string{"name": "Colado"}).expectError(http.StatusForbidden, "forbidden")
	h.luis.post("/api/v1/spaces/"+h.casa.ID+"/people/"+beto.ID+"/archive", nil).expectError(http.StatusForbidden, "forbidden")
	h.luis.get("/api/v1/spaces/" + h.negocio.ID + "/people").expect(http.StatusOK)
	h.luis.post("/api/v1/spaces/"+h.negocio.ID+"/people", map[string]string{"name": "Nico"}).expectError(http.StatusForbidden, "forbidden")
	h.carla.get("/api/v1/spaces/"+h.casa.ID+"/people").expectError(http.StatusNotFound, "not_found")
	h.saul.get("/api/v1/spaces/"+h.casa.ID+"/people").expectError(http.StatusNotFound, "not_found")
	h.saul.post("/api/v1/spaces/"+h.casa.ID+"/people", map[string]string{"name": "Nico"}).expectError(http.StatusNotFound, "not_found")
	if f.count(`SELECT count(*) FROM people WHERE name IN ('Nico', 'Colado', 'Nadie', 'Beto II')`) != 0 {
		t.Error("ninguna petición rechazada debió crear ni cambiar personas")
	}
}

// TestSpaceAudit comprueba la bitácora del espacio por la API: muestra quién hizo cada
// cambio, con antes y después; se filtra por fecha, usuario, tipo de entidad y acción; se
// pagina; y solo la lee el Titular del espacio.
func TestSpaceAudit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newFamily()
	h.carla.setMember(h.negocio, h.luisID, "editor")
	h.carla.post("/api/v1/spaces/"+h.negocio.ID+"/people", map[string]string{"name": "Socio"}).expect(http.StatusCreated)

	audit := func(who *browser, space spaceView, query url.Values) spaceAuditPage {
		t.Helper()
		var page spaceAuditPage
		who.get("/api/v1/spaces/" + space.ID + "/audit?" + query.Encode()).expect(http.StatusOK).decode(&page)
		return page
	}

	// «Negocio»: su alta y la persona de Rosa; Luis y su persona; Carla y su persona (por
	// Rosa); el cambio de rol y «Socio» (por Carla). Del más reciente al más antiguo.
	page := audit(h.rosa, h.negocio, url.Values{})
	if len(page.Items) != 8 || page.NextCursor != "" {
		t.Fatalf("la bitácora de «Negocio» debía tener 8 registros en una página: %d", len(page.Items))
	}
	socio, changed := page.Items[0], page.Items[1]
	if socio.Action != "person.created" || socio.Entity != "person" || socio.Target != "Socio" || socio.ActorID != h.carlaID || socio.ActorName != "Carla Robles" {
		t.Errorf("el registro más reciente debía ser el alta de «Socio» por Carla: %+v", socio)
	}
	if changed.Action != "member.role_changed" || changed.Entity != "member" || changed.EntityID != h.luisID || changed.Target != "Luis Robles" ||
		changed.ActorEmail != "carla@example.test" || string(changed.Before) != `{"role":"viewer"}` || string(changed.After) != `{"role":"editor"}` {
		t.Errorf("el cambio de rol debía traer quién, a quién, antes y después: %+v (%s → %s)", changed, changed.Before, changed.After)
	}
	if changed.IP != "198.51.100.31" || changed.CreatedAt.IsZero() {
		t.Errorf("el registro debía traer la dirección de origen y la fecha: %+v", changed)
	}
	created := page.Items[7]
	if created.Action != "space.created" || created.Target != "Negocio" || created.ActorID != h.rosaID || string(created.Before) != "null" {
		t.Errorf("el registro más antiguo debía ser el alta del espacio por Rosa: %+v", created)
	}

	// Filtros.
	if got := len(audit(h.rosa, h.negocio, url.Values{"user_id": {h.carlaID}}).Items); got != 2 {
		t.Errorf("por Carla debían salir 2 registros: %d", got)
	}
	if got := len(audit(h.rosa, h.negocio, url.Values{"entity": {"member"}}).Items); got != 3 {
		t.Errorf("de miembros debían salir 3 registros: %d", got)
	}
	if got := len(audit(h.rosa, h.negocio, url.Values{"action": {"person.created"}}).Items); got != 4 {
		t.Errorf("altas de personas debían salir 4: %d", got)
	}
	if got := len(audit(h.rosa, h.negocio, url.Values{"action": {"person.created"}, "user_id": {h.carlaID}}).Items); got != 1 {
		t.Errorf("altas de personas por Carla debía salir 1: %d", got)
	}
	// Por fecha: dos registros se mueven a días conocidos. El límite final no entra.
	f.exec("UPDATE audit_log SET created_at = '2026-03-10T06:00:00Z' WHERE space_id = $1 AND action = 'space.created'", h.negocio.ID)
	f.exec("UPDATE audit_log SET created_at = '2026-03-11T06:00:00Z' WHERE space_id = $1 AND action = 'member.role_changed'", h.negocio.ID)
	if got := len(audit(h.rosa, h.negocio, url.Values{"from": {"2026-03-10T00:00:00-06:00"}, "to": {"2026-03-11T00:00:00-06:00"}}).Items); got != 1 {
		t.Errorf("del 10 de marzo (hora de Monterrey) debía salir 1 registro: %d", got)
	}
	if got := len(audit(h.rosa, h.negocio, url.Values{"from": {"2026-03-10T00:00:00-06:00"}, "to": {"2026-03-12T00:00:00-06:00"}}).Items); got != 2 {
		t.Errorf("del 10 y el 11 de marzo debían salir 2 registros: %d", got)
	}
	if got := len(audit(h.rosa, h.negocio, url.Values{"from": {"2026-03-12T00:00:00-06:00"}}).Items); got != 6 {
		t.Errorf("desde el 12 de marzo debían salir los otros 6: %d", got)
	}

	// Páginas.
	first := audit(h.rosa, h.negocio, url.Values{"limit": {"5"}})
	if len(first.Items) != 5 || first.NextCursor == "" {
		t.Fatalf("la primera página debía traer 5 registros y cursor: %d", len(first.Items))
	}
	second := audit(h.rosa, h.negocio, url.Values{"limit": {"5"}, "cursor": {first.NextCursor}})
	if len(second.Items) != 3 || second.NextCursor != "" {
		t.Errorf("la segunda página debía traer los 3 restantes: %d", len(second.Items))
	}
	seen := map[string]bool{}
	for _, item := range append(first.Items, second.Items...) {
		if seen[item.ID] {
			t.Errorf("el registro %s salió en dos páginas", item.ID)
		}
		seen[item.ID] = true
	}

	// Parámetros que no valen.
	bad := h.rosa.get("/api/v1/spaces/"+h.negocio.ID+"/audit?user_id=luis&entity=movement&action=auth.login").
		expectError(http.StatusBadRequest, "validation_failed")
	if bad.Fields["user_id"] == "" || bad.Fields["entity"] == "" || bad.Fields["action"] == "" {
		t.Errorf("faltaron problemas de los filtros: %v", bad.Fields)
	}
	bad = h.rosa.get("/api/v1/spaces/"+h.negocio.ID+"/audit?from=ayer&to=2026-03-12&limit=0").expectError(http.StatusBadRequest, "validation_failed")
	if bad.Fields["from"] == "" || bad.Fields["to"] == "" || bad.Fields["limit"] == "" {
		t.Errorf("faltaron problemas de fechas y tamaño de página: %v", bad.Fields)
	}
	h.rosa.get("/api/v1/spaces/"+h.negocio.ID+"/audit?cursor=inventado").expectError(http.StatusBadRequest, "invalid_cursor")

	// Solo el Titular del espacio: Carla lee la de «Negocio»; Luis (Editor) no; nadie lee la
	// de un espacio donde no tiene rol; el superadministrador tampoco.
	if got := len(audit(h.carla, h.negocio, url.Values{}).Items); got != 8 {
		t.Errorf("Carla, Titular de «Negocio», debía leer su bitácora: %d", got)
	}
	h.luis.get("/api/v1/spaces/"+h.negocio.ID+"/audit").expectError(http.StatusForbidden, "forbidden")
	h.luis.get("/api/v1/spaces/"+h.casa.ID+"/audit").expectError(http.StatusForbidden, "forbidden")
	h.carla.get("/api/v1/spaces/"+h.casa.ID+"/audit").expectError(http.StatusNotFound, "not_found")
	h.saul.get("/api/v1/spaces/"+h.negocio.ID+"/audit").expectError(http.StatusNotFound, "not_found")
	h.admin.get("/api/v1/spaces/"+h.negocio.ID+"/audit").expectError(http.StatusNotFound, "not_found")

	// La bitácora de plataforma no trae nada de los espacios (sección 14).
	var platformPage auditPage
	h.admin.get("/api/v1/admin/audit?limit=200").expect(http.StatusOK).decode(&platformPage)
	for _, item := range platformPage.Items {
		if strings.HasPrefix(item.Action, "space.") || strings.HasPrefix(item.Action, "member.") || strings.HasPrefix(item.Action, "person.") {
			t.Errorf("la bitácora de plataforma no debía traer %s", item.Action)
		}
	}
	if len(platformPage.Items) == 0 {
		t.Error("la bitácora de plataforma debía traer los accesos y las altas de usuarios")
	}
}

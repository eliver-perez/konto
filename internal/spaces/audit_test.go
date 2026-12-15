package spaces_test

import (
	"strings"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Pruebas de la bitácora de un espacio (sección 14): qué guarda, cómo se filtra y quién la lee.

// actionsOf devuelve las acciones de una página de bitácora, en su orden, separadas por espacios.
func actionsOf(page audit.Page) string {
	actions := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		actions = append(actions, item.Action)
	}
	return strings.Join(actions, " ")
}

// auditOf consulta la bitácora de un espacio como quien se indique.
func (f *fixture) auditOf(who person, space spaces.Space, filter audit.SpaceFilter) audit.Page {
	f.t.Helper()
	page, err := f.spaces.Audit(f.ctx, f.as(who), space.ID, filter)
	if err != nil {
		f.t.Fatalf("%s debía poder ver la bitácora de %s: %v", who.email, space.Name, err)
	}
	return page
}

// TestSpaceAuditShowsWhoDidWhat comprueba el contenido de la bitácora de un espacio: cada
// cambio aparece con quién lo hizo, sobre qué, desde dónde y con el antes y el después, del
// más reciente al más antiguo.
func TestSpaceAuditShowsWhoDidWhat(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	beto, err := f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "Beto", Color: "teal"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID, spaces.PersonUpdate{Color: text("amber")}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.spaces.SetTimezone(f.ctx, f.as(h.rosa), h.casa.ID, "America/Tijuana"); err != nil {
		t.Fatal(err)
	}

	page := f.auditOf(h.rosa, h.casa, audit.SpaceFilter{})
	// Del más reciente al más antiguo. Agregar a Luis dejó dos registros de la misma
	// operación (el alta y su persona), que conservan el orden en que se escribieron.
	want := "space.updated person.updated person.created person.created member.added person.created space.created"
	if got := actionsOf(page); got != want {
		t.Fatalf("la bitácora de «Casa» debía ser:\n  %s\ny es:\n  %s", want, got)
	}
	if page.NextCursor != "" {
		t.Errorf("con una sola página no debía haber cursor: %q", page.NextCursor)
	}
	for _, item := range page.Items {
		if item.ActorID != h.rosa.id || item.ActorName != "Rosa Robles" || item.ActorEmail != "rosa@example.test" {
			t.Errorf("%s debía decir que lo hizo Rosa: %+v", item.Action, item)
		}
		if item.IP != "203.0.113.20" {
			t.Errorf("%s debía guardar la dirección de origen: %q", item.Action, item.IP)
		}
		if item.CreatedAt.IsZero() || item.ID == "" {
			t.Errorf("%s debía traer su fecha y su identificador: %+v", item.Action, item)
		}
	}

	// El cambio de zona horaria: sobre el espacio, con antes y después.
	timezone := page.Items[0]
	if timezone.Entity != audit.EntitySpace || timezone.EntityID != h.casa.ID || timezone.Target != "Casa" ||
		string(timezone.Before) != `{"timezone": "America/Monterrey"}` || string(timezone.After) != `{"timezone": "America/Tijuana"}` {
		t.Errorf("el cambio de zona horaria no es el esperado: %+v (%s → %s)", timezone, timezone.Before, timezone.After)
	}
	// El cambio de color de Beto: sobre la persona, solo el campo que cambió.
	color := page.Items[1]
	if color.Entity != audit.EntityPerson || color.EntityID != beto.ID || color.Target != "Beto" ||
		string(color.Before) != `{"color": "teal"}` || string(color.After) != `{"color": "amber"}` {
		t.Errorf("el cambio de color no es el esperado: %+v (%s → %s)", color, color.Before, color.After)
	}
	// El alta de Luis: sobre el miembro, con su nombre y el rol que recibió.
	added := page.Items[4]
	if added.Entity != audit.EntityMember || added.EntityID != h.luis.id || added.Target != "Luis Robles" ||
		string(added.Before) != "null" || string(added.After) != `{"role": "editor"}` {
		t.Errorf("el alta de Luis no es la esperada: %+v (%s → %s)", added, added.Before, added.After)
	}

	// En «Negocio» hay cambios de dos personas: la bitácora dice quién hizo cada uno.
	if _, err := f.spaces.SetMember(f.ctx, f.as(h.carla), h.negocio.ID, h.luis.id, spaces.MemberInput{Role: "editor"}); err != nil {
		t.Fatal(err)
	}
	page = f.auditOf(h.carla, h.negocio, audit.SpaceFilter{})
	if len(page.Items) != 7 {
		t.Fatalf("la bitácora de «Negocio» debía tener 7 registros: %s", actionsOf(page))
	}
	last := page.Items[0]
	if last.Action != audit.ActionMemberRoleChanged || last.ActorID != h.carla.id || last.ActorName != "Carla Robles" || last.Target != "Luis Robles" ||
		string(last.Before) != `{"role": "viewer"}` || string(last.After) != `{"role": "editor"}` {
		t.Errorf("el cambio de rol debía decir que lo hizo Carla: %+v (%s → %s)", last, last.Before, last.After)
	}
	for _, item := range page.Items[1:] {
		if item.ActorID != h.rosa.id {
			t.Errorf("%s en «Negocio» lo hizo Rosa: %+v", item.Action, item)
		}
	}
}

// TestSpaceAuditFilters comprueba los filtros de la sección 14: por fecha, usuario, tipo de
// entidad y acción, solos y combinados.
func TestSpaceAuditFilters(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()
	if _, err := f.spaces.SetMember(f.ctx, f.as(h.carla), h.negocio.ID, h.luis.id, spaces.MemberInput{Role: "editor"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.spaces.CreatePerson(f.ctx, f.as(h.carla), h.negocio.ID, spaces.PersonInput{Name: "Socio"}); err != nil {
		t.Fatal(err)
	}
	// «Negocio» tiene ahora: su alta y la persona de Rosa, el alta de Luis y su persona, el
	// alta de Carla y su persona (todo por Rosa); el cambio de rol y «Socio» (por Carla).

	count := func(filter audit.SpaceFilter) int {
		t.Helper()
		return len(f.auditOf(h.rosa, h.negocio, filter).Items)
	}
	if got := count(audit.SpaceFilter{}); got != 8 {
		t.Fatalf("sin filtros debían salir los 8 registros: %d", got)
	}

	// Por usuario.
	if got := count(audit.SpaceFilter{UserID: h.carla.id}); got != 2 {
		t.Errorf("por Carla debían salir 2 registros: %d", got)
	}
	if got := count(audit.SpaceFilter{UserID: h.rosa.id}); got != 6 {
		t.Errorf("por Rosa debían salir 6 registros: %d", got)
	}
	if got := count(audit.SpaceFilter{UserID: h.luis.id}); got != 0 {
		t.Errorf("Luis no hizo ningún cambio: %d", got)
	}

	// Por tipo de entidad.
	if got := count(audit.SpaceFilter{Entity: audit.EntitySpace}); got != 1 {
		t.Errorf("del espacio debía salir 1 registro: %d", got)
	}
	if got := count(audit.SpaceFilter{Entity: audit.EntityMember}); got != 3 {
		t.Errorf("de miembros debían salir 3 registros: %d", got)
	}
	if got := count(audit.SpaceFilter{Entity: audit.EntityPerson}); got != 4 {
		t.Errorf("de personas debían salir 4 registros: %d", got)
	}

	// Por acción.
	if got := count(audit.SpaceFilter{Action: audit.ActionMemberAdded}); got != 2 {
		t.Errorf("altas de miembros debían salir 2: %d", got)
	}
	if got := count(audit.SpaceFilter{Action: audit.ActionMemberRoleChanged}); got != 1 {
		t.Errorf("cambios de rol debía salir 1: %d", got)
	}
	if got := count(audit.SpaceFilter{Action: audit.ActionSpaceArchived}); got != 0 {
		t.Errorf("el espacio nunca se archivó: %d", got)
	}

	// Combinados.
	if got := count(audit.SpaceFilter{UserID: h.carla.id, Entity: audit.EntityPerson}); got != 1 {
		t.Errorf("personas creadas por Carla debía salir 1: %d", got)
	}
	if got := count(audit.SpaceFilter{UserID: h.carla.id, Action: audit.ActionMemberAdded}); got != 0 {
		t.Errorf("Carla no dio de alta a nadie: %d", got)
	}
	if got := count(audit.SpaceFilter{Entity: audit.EntityMember, Action: audit.ActionPersonCreated}); got != 0 {
		t.Errorf("una acción de personas con el tipo «miembro» no debía dar nada: %d", got)
	}

	// Por fecha: se mueven dos registros a días conocidos y se consulta por rango. El límite
	// inicial entra y el final no.
	f.exec("UPDATE audit_log SET created_at = '2026-03-10T06:00:00Z' WHERE space_id = $1 AND action = $2", h.negocio.ID, audit.ActionSpaceCreated)
	f.exec("UPDATE audit_log SET created_at = '2026-03-11T06:00:00Z' WHERE space_id = $1 AND action = $2", h.negocio.ID, audit.ActionMemberRoleChanged)
	day := func(number int, hour int) time.Time {
		return time.Date(2026, time.March, number, hour, 0, 0, 0, time.UTC)
	}
	if got := count(audit.SpaceFilter{From: day(10, 6), To: day(11, 6)}); got != 1 {
		t.Errorf("del 10 de marzo debía salir 1 registro (el límite final no entra): %d", got)
	}
	if got := count(audit.SpaceFilter{From: day(10, 6), To: day(11, 7)}); got != 2 {
		t.Errorf("del 10 y el 11 de marzo debían salir 2 registros: %d", got)
	}
	if got := count(audit.SpaceFilter{To: day(11, 0)}); got != 1 {
		t.Errorf("hasta el 11 de marzo debía salir 1 registro: %d", got)
	}
	if got := count(audit.SpaceFilter{From: day(12, 0)}); got != 6 {
		t.Errorf("desde el 12 de marzo debían salir los otros 6 registros: %d", got)
	}
	if got := count(audit.SpaceFilter{From: day(10, 0), To: day(12, 0), UserID: h.carla.id}); got != 1 {
		t.Errorf("de Carla en esos días debía salir 1 registro: %d", got)
	}

	// Filtros que no existen.
	_, err := f.spaces.Audit(f.ctx, f.as(h.rosa), h.negocio.ID, audit.SpaceFilter{UserID: "luis", Entity: "movement", Action: "auth.login"})
	expectFields(t, err, "user_id", "entity", "action")
	_, err = f.spaces.Audit(f.ctx, f.as(h.rosa), h.negocio.ID, audit.SpaceFilter{Cursor: "no-es-un-cursor"})
	expectIs(t, err, audit.ErrInvalidCursor, "un cursor inventado")
}

// TestSpaceAuditPagination comprueba que las páginas recorren todos los registros sin
// repetir ni saltarse ninguno, y que los filtros se conservan de una página a otra.
func TestSpaceAuditPagination(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()
	for _, name := range []string{"Ana", "Beto", "Coco", "Dani", "Eli"} {
		if _, err := f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	// «Casa»: 4 registros del escenario más 5 personas.
	all := f.auditOf(h.rosa, h.casa, audit.SpaceFilter{})
	if len(all.Items) != 9 || all.NextCursor != "" {
		t.Fatalf("«Casa» debía tener 9 registros en una página: %d (cursor %q)", len(all.Items), all.NextCursor)
	}

	seen := []string{}
	cursor := ""
	for pages := 1; ; pages++ {
		page := f.auditOf(h.rosa, h.casa, audit.SpaceFilter{Limit: 4, Cursor: cursor})
		for _, item := range page.Items {
			seen = append(seen, item.ID)
		}
		if page.NextCursor == "" {
			if pages != 3 || len(page.Items) != 1 {
				t.Errorf("debían ser 3 páginas (4, 4 y 1) y la última trae %d en la página %d", len(page.Items), pages)
			}
			break
		}
		if len(page.Items) != 4 {
			t.Errorf("una página intermedia debía traer 4 registros: %d", len(page.Items))
		}
		if pages > 5 {
			t.Fatal("la paginación no termina")
		}
		cursor = page.NextCursor
	}
	if len(seen) != len(all.Items) {
		t.Fatalf("las páginas debían sumar %d registros y suman %d", len(all.Items), len(seen))
	}
	for index, item := range all.Items {
		if seen[index] != item.ID {
			t.Errorf("el registro %d de las páginas no coincide con la lista completa", index+1)
		}
	}

	// Con filtro: 7 personas creadas, en páginas de 5.
	first := f.auditOf(h.rosa, h.casa, audit.SpaceFilter{Action: audit.ActionPersonCreated, Limit: 5})
	if len(first.Items) != 5 || first.NextCursor == "" {
		t.Fatalf("la primera página filtrada debía traer 5 y cursor: %d", len(first.Items))
	}
	second := f.auditOf(h.rosa, h.casa, audit.SpaceFilter{Action: audit.ActionPersonCreated, Limit: 5, Cursor: first.NextCursor})
	if len(second.Items) != 2 || second.NextCursor != "" {
		t.Errorf("la segunda página filtrada debía traer los 2 restantes: %d", len(second.Items))
	}
	for _, item := range append(first.Items, second.Items...) {
		if item.Action != audit.ActionPersonCreated {
			t.Errorf("el filtro debía conservarse entre páginas: %s", item.Action)
		}
	}
}

// TestSpaceAuditIsForTheOwnerOfTheSpace comprueba quién lee la bitácora de un espacio: su
// Titular (por rol o por ser titular del cliente) y nadie más, y que cada bitácora trae solo
// lo de su espacio.
func TestSpaceAuditIsForTheOwnerOfTheSpace(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	_, err := f.spaces.Audit(f.ctx, f.as(h.luis), h.casa.ID, audit.SpaceFilter{})
	expectIs(t, err, spaces.ErrForbidden, "un Editor leyendo la bitácora")
	_, err = f.spaces.Audit(f.ctx, f.as(h.luis), h.negocio.ID, audit.SpaceFilter{})
	expectIs(t, err, spaces.ErrForbidden, "un Lector leyendo la bitácora")
	_, err = f.spaces.Audit(f.ctx, f.as(h.carla), h.casa.ID, audit.SpaceFilter{})
	expectIs(t, err, platform.ErrNotFound, "quien no tiene rol leyendo la bitácora")
	_, err = f.spaces.Audit(f.ctx, f.as(h.saul), h.casa.ID, audit.SpaceFilter{})
	expectIs(t, err, platform.ErrNotFound, "otro cliente leyendo la bitácora")

	// Carla es Titular de «Negocio» por rol: lee esa bitácora, y solo esa.
	page := f.auditOf(h.carla, h.negocio, audit.SpaceFilter{})
	if len(page.Items) != 6 {
		t.Errorf("la bitácora de «Negocio» debía tener 6 registros: %s", actionsOf(page))
	}
	casa := f.auditOf(h.rosa, h.casa, audit.SpaceFilter{})
	if len(casa.Items) != 4 {
		t.Errorf("la bitácora de «Casa» debía tener 4 registros: %s", actionsOf(casa))
	}
	// Ninguna trae los accesos ni lo demás que no es de un espacio.
	for _, item := range append(page.Items, casa.Items...) {
		if strings.HasPrefix(item.Action, "auth.") || strings.HasPrefix(item.Action, "user.") || strings.HasPrefix(item.Action, "client.") {
			t.Errorf("la bitácora de un espacio no debía traer %s", item.Action)
		}
	}
	// El otro cliente ve la suya, con lo suyo.
	ajena := f.auditOf(h.saul, h.ajeno, audit.SpaceFilter{})
	if len(ajena.Items) != 2 || ajena.Items[0].ActorName != "Saúl Soto" {
		t.Errorf("la bitácora del otro cliente debía tener sus 2 registros: %+v", ajena.Items)
	}

	// Al perder el rol Titular, Carla deja de leerla.
	f.grant(h.rosa, h.negocio, h.carla, spaces.RoleEditor)
	_, err = f.spaces.Audit(f.ctx, f.as(h.carla), h.negocio.ID, audit.SpaceFilter{})
	expectIs(t, err, spaces.ErrForbidden, "Carla, ya Editora, leyendo la bitácora")
}

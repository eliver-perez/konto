package spaces_test

import (
	"testing"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Pruebas de los miembros de un espacio y sus roles (sección 6.2).

// memberOf busca a un usuario en la lista de miembros de un espacio, vista por quien se indique.
func (f *fixture) memberOf(viewer person, space spaces.Space, userID string) (spaces.Member, bool) {
	f.t.Helper()
	list, err := f.spaces.Members(f.ctx, f.as(viewer), space.ID)
	if err != nil {
		f.t.Fatalf("%s debía ver los miembros de %s: %v", viewer.email, space.Name, err)
	}
	for _, member := range list.Members {
		if member.UserID == userID {
			return member, true
		}
	}
	return spaces.Member{}, false
}

// TestMembersList comprueba la lista de miembros: el titular del cliente va primero como
// Titular, luego los que tienen rol, cada uno con su persona, y aparte los usuarios del
// cliente a los que todavía se les puede dar un rol. Solo la ve el Titular del espacio.
func TestMembersList(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	list, err := f.spaces.Members(f.ctx, f.as(h.rosa), h.casa.ID)
	if err != nil {
		t.Fatalf("la titular debía ver los miembros: %v", err)
	}
	if !list.CanGrantOwner {
		t.Error("la titular del cliente puede dar el rol Titular")
	}
	if len(list.Members) != 2 {
		t.Fatalf("«Casa» debía tener a Rosa y a Luis: %+v", list.Members)
	}
	rosa, luis := list.Members[0], list.Members[1]
	if rosa.UserID != h.rosa.id || !rosa.IsClientOwner || rosa.Role != spaces.RoleOwner || rosa.PersonName != "Rosa Robles" || rosa.Email != "rosa@example.test" {
		t.Errorf("la titular del cliente debía ir primero, como Titular y con su persona: %+v", rosa)
	}
	if luis.UserID != h.luis.id || luis.IsClientOwner || luis.Role != spaces.RoleEditor || luis.Status != auth.StatusActive || luis.PersonID == "" || luis.PersonName != "Luis Robles" {
		t.Errorf("Luis debía aparecer como Editor, con su persona: %+v", luis)
	}
	// Carla es del cliente y no tiene rol en «Casa»: es candidata.
	if len(list.Candidates) != 1 || list.Candidates[0].UserID != h.carla.id || list.Candidates[0].Name != "Carla Robles" {
		t.Errorf("Carla debía aparecer como candidata: %+v", list.Candidates)
	}

	// Un Titular por rol también la ve, pero no puede dar el rol Titular.
	list, err = f.spaces.Members(f.ctx, f.as(h.carla), h.negocio.ID)
	if err != nil {
		t.Fatalf("Carla, Titular de «Negocio», debía ver sus miembros: %v", err)
	}
	if list.CanGrantOwner || len(list.Members) != 3 || len(list.Candidates) != 0 {
		t.Errorf("la lista de «Negocio» para Carla no es la esperada: %+v", list)
	}
	// Orden: la titular del cliente y después por nombre (Carla, Luis).
	if list.Members[0].UserID != h.rosa.id || list.Members[1].UserID != h.carla.id || list.Members[2].UserID != h.luis.id {
		t.Errorf("el orden de los miembros no es el esperado: %+v", list.Members)
	}

	// Nadie más: ni Editor, ni Lector, ni quien no tiene rol, ni otro cliente.
	_, err = f.spaces.Members(f.ctx, f.as(h.luis), h.casa.ID)
	expectIs(t, err, spaces.ErrForbidden, "un Editor viendo los miembros")
	_, err = f.spaces.Members(f.ctx, f.as(h.luis), h.negocio.ID)
	expectIs(t, err, spaces.ErrForbidden, "un Lector viendo los miembros")
	_, err = f.spaces.Members(f.ctx, f.as(h.carla), h.casa.ID)
	expectIs(t, err, platform.ErrNotFound, "quien no tiene rol viendo los miembros")
	_, err = f.spaces.Members(f.ctx, f.as(h.saul), h.casa.ID)
	expectIs(t, err, platform.ErrNotFound, "otro cliente viendo los miembros")

	// El otro cliente no ve a nadie de este en los suyos.
	list, err = f.spaces.Members(f.ctx, f.as(h.saul), h.ajeno.ID)
	if err != nil || len(list.Members) != 1 || len(list.Candidates) != 0 {
		t.Errorf("el otro cliente debía ver solo a su titular: %+v (error: %v)", list, err)
	}
}

// TestSetMemberAddsAndChangesRoles comprueba el alta de un miembro y el cambio de su rol, con
// su persona ligada y su registro en la bitácora.
func TestSetMemberAddsAndChangesRoles(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	// Alta: Carla entra a «Casa» como Lectora.
	member, err := f.spaces.SetMember(f.ctx, f.as(h.rosa), h.casa.ID, h.carla.id, spaces.MemberInput{Role: "viewer"})
	if err != nil {
		t.Fatalf("la titular debía poder agregar a Carla: %v", err)
	}
	if member.UserID != h.carla.id || member.Role != spaces.RoleViewer || member.PersonID == "" || member.PersonName != "Carla Robles" {
		t.Errorf("Carla debía quedar como Lectora, con su persona: %+v", member)
	}
	before, after, actor := f.lastAudit(h.casa, audit.ActionMemberAdded, h.carla.id)
	if before != "" || after != `{"role": "viewer"}` || actor != h.rosa.id {
		t.Errorf("el alta debía quedar en la bitácora: %s → %s (por %s)", before, after, actor)
	}
	if got := f.auditCount(h.casa, audit.ActionPersonCreated, member.PersonID); got != 1 {
		t.Errorf("la persona de Carla debía quedar en la bitácora: %d", got)
	}
	if space, err := f.spaces.Get(f.ctx, f.as(h.carla), h.casa.ID); err != nil || space.Role != spaces.RoleViewer {
		t.Errorf("Carla ya debía ver «Casa» como Lectora: %+v (error: %v)", space, err)
	}
	// Las personas nuevas toman el color menos usado: Rosa, Luis y Carla quedan con tres distintos.
	people, err := f.spaces.People(f.ctx, f.as(h.rosa), h.casa.ID)
	if err != nil || len(people) != 3 {
		t.Fatalf("«Casa» debía tener tres personas: %+v (error: %v)", people, err)
	}
	colors := map[string]bool{}
	for _, item := range people {
		colors[item.Color] = true
	}
	if len(colors) != 3 {
		t.Errorf("cada persona debía recibir un color distinto: %+v", people)
	}

	// Cambio de rol: de Lectora a Editora.
	member, err = f.spaces.SetMember(f.ctx, f.as(h.rosa), h.casa.ID, h.carla.id, spaces.MemberInput{Role: "editor"})
	if err != nil || member.Role != spaces.RoleEditor {
		t.Fatalf("la titular debía poder cambiar el rol: %+v (error: %v)", member, err)
	}
	before, after, _ = f.lastAudit(h.casa, audit.ActionMemberRoleChanged, h.carla.id)
	if before != `{"role": "viewer"}` || after != `{"role": "editor"}` {
		t.Errorf("el cambio de rol debía guardar el antes y el después: %s → %s", before, after)
	}
	// Repetir el mismo rol no cambia ni registra nada, ni crea otra persona.
	member, err = f.spaces.SetMember(f.ctx, f.as(h.rosa), h.casa.ID, h.carla.id, spaces.MemberInput{Role: "editor"})
	if err != nil || member.Role != spaces.RoleEditor {
		t.Fatalf("repetir el rol no debía fallar: %+v (error: %v)", member, err)
	}
	if got := f.auditCount(h.casa, audit.ActionMemberRoleChanged, h.carla.id); got != 1 {
		t.Errorf("repetir el rol no debía registrar otro cambio: %d", got)
	}
	if got := f.count("SELECT count(*) FROM people WHERE space_id = $1", h.casa.ID); got != 3 {
		t.Errorf("cambiar el rol no debía crear personas: hay %d", got)
	}

	// Datos que no pasan.
	_, err = f.spaces.SetMember(f.ctx, f.as(h.rosa), h.casa.ID, h.carla.id, spaces.MemberInput{Role: "admin"})
	expectFields(t, err, "role")
	_, err = f.spaces.SetMember(f.ctx, f.as(h.rosa), h.casa.ID, h.carla.id, spaces.MemberInput{Role: ""})
	expectFields(t, err, "role")
	_, err = f.spaces.SetMember(f.ctx, f.as(h.rosa), h.casa.ID, h.carla.id, spaces.MemberInput{Role: "editor", PersonID: "x"})
	expectFields(t, err, "person_id")
	// Usuarios que no existen en el cliente: ni inventados ni de otro cliente.
	_, err = f.spaces.SetMember(f.ctx, f.as(h.rosa), h.casa.ID, "00000000-0000-4000-8000-000000000000", spaces.MemberInput{Role: "editor"})
	expectIs(t, err, platform.ErrNotFound, "dar un rol a un usuario que no existe")
	_, err = f.spaces.SetMember(f.ctx, f.as(h.rosa), h.casa.ID, "no-es-un-id", spaces.MemberInput{Role: "editor"})
	expectIs(t, err, platform.ErrNotFound, "dar un rol con un identificador inválido")
	_, err = f.spaces.SetMember(f.ctx, f.as(h.rosa), h.casa.ID, h.saul.id, spaces.MemberInput{Role: "editor"})
	expectIs(t, err, platform.ErrNotFound, "dar un rol a un usuario de otro cliente")
	if got := f.count("SELECT count(*) FROM space_members WHERE user_id = $1", h.saul.id); got != 0 {
		t.Errorf("un usuario de otro cliente no debía quedar como miembro: %d", got)
	}
	// La titular del cliente no cambia de rol.
	_, err = f.spaces.SetMember(f.ctx, f.as(h.rosa), h.casa.ID, h.rosa.id, spaces.MemberInput{Role: "viewer"})
	expectConflict(t, err, "cambiar el rol de la titular del cliente")
	_, err = f.spaces.SetMember(f.ctx, f.as(h.carla), h.negocio.ID, h.rosa.id, spaces.MemberInput{Role: "viewer"})
	expectConflict(t, err, "un Titular de espacio cambiando el rol de la titular del cliente")
}

// TestSetMemberNeedsTheOwnerOfTheSpace comprueba quién administra miembros: el Titular del
// espacio. Un Editor, un Lector, quien no tiene rol y otro cliente no pueden.
func TestSetMemberNeedsTheOwnerOfTheSpace(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	_, err := f.spaces.SetMember(f.ctx, f.as(h.luis), h.casa.ID, h.carla.id, spaces.MemberInput{Role: "viewer"})
	expectIs(t, err, spaces.ErrForbidden, "un Editor agregando a un miembro")
	_, err = f.spaces.SetMember(f.ctx, f.as(h.luis), h.casa.ID, h.luis.id, spaces.MemberInput{Role: "owner"})
	expectIs(t, err, spaces.ErrForbidden, "un Editor subiéndose el rol")
	_, err = f.spaces.SetMember(f.ctx, f.as(h.luis), h.negocio.ID, h.luis.id, spaces.MemberInput{Role: "editor"})
	expectIs(t, err, spaces.ErrForbidden, "un Lector subiéndose el rol")
	expectIs(t, f.spaces.RemoveMember(f.ctx, f.as(h.luis), h.negocio.ID, h.carla.id), spaces.ErrForbidden, "un Lector quitando a un miembro")
	_, err = f.spaces.SetMember(f.ctx, f.as(h.carla), h.casa.ID, h.carla.id, spaces.MemberInput{Role: "editor"})
	expectIs(t, err, platform.ErrNotFound, "quien no tiene rol agregándose a un espacio")
	_, err = f.spaces.SetMember(f.ctx, f.as(h.saul), h.casa.ID, h.luis.id, spaces.MemberInput{Role: "viewer"})
	expectIs(t, err, platform.ErrNotFound, "otro cliente cambiando un rol")
	expectIs(t, f.spaces.RemoveMember(f.ctx, f.as(h.saul), h.casa.ID, h.luis.id), platform.ErrNotFound, "otro cliente quitando a un miembro")

	// Nada cambió.
	if member, found := f.memberOf(h.rosa, h.casa, h.luis.id); !found || member.Role != spaces.RoleEditor {
		t.Errorf("Luis debía seguir como Editor de «Casa»: %+v", member)
	}
	if _, found := f.memberOf(h.rosa, h.casa, h.carla.id); found {
		t.Error("Carla no debía quedar como miembro de «Casa»")
	}

	// Un Titular por rol sí administra a los que no son Titulares: Carla sube a Luis a Editor
	// en «Negocio» y luego lo quita.
	member, err := f.spaces.SetMember(f.ctx, f.as(h.carla), h.negocio.ID, h.luis.id, spaces.MemberInput{Role: "editor"})
	if err != nil || member.Role != spaces.RoleEditor {
		t.Fatalf("Carla, Titular de «Negocio», debía poder cambiar el rol de Luis: %+v (error: %v)", member, err)
	}
	_, _, actor := f.lastAudit(h.negocio, audit.ActionMemberRoleChanged, h.luis.id)
	if actor != h.carla.id {
		t.Errorf("la bitácora debía decir que el cambio lo hizo Carla: %s", actor)
	}
	if err := f.spaces.RemoveMember(f.ctx, f.as(h.carla), h.negocio.ID, h.luis.id); err != nil {
		t.Fatalf("Carla debía poder quitar a Luis de «Negocio»: %v", err)
	}
}

// TestOwnerRoleIsReservedToTheClientOwner comprueba la regla de la sección 6.2: el rol Titular
// de un espacio solo lo da y lo quita el titular del cliente.
func TestOwnerRoleIsReservedToTheClientOwner(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	// Carla es Titular de «Negocio» por rol: administra miembros, pero no reparte su rol...
	_, err := f.spaces.SetMember(f.ctx, f.as(h.carla), h.negocio.ID, h.luis.id, spaces.MemberInput{Role: "owner"})
	expectIs(t, err, spaces.ErrOwnerRoleReserved, "un Titular de espacio dando el rol Titular")
	// ...ni se lo quita a sí misma, ni se va del espacio.
	_, err = f.spaces.SetMember(f.ctx, f.as(h.carla), h.negocio.ID, h.carla.id, spaces.MemberInput{Role: "editor"})
	expectIs(t, err, spaces.ErrOwnerRoleReserved, "un Titular de espacio bajándose el rol")
	expectIs(t, f.spaces.RemoveMember(f.ctx, f.as(h.carla), h.negocio.ID, h.carla.id), spaces.ErrOwnerRoleReserved, "un Titular de espacio quitándose")
	if member, found := f.memberOf(h.rosa, h.negocio, h.carla.id); !found || member.Role != spaces.RoleOwner {
		t.Errorf("Carla debía seguir como Titular de «Negocio»: %+v", member)
	}
	if member, found := f.memberOf(h.rosa, h.negocio, h.luis.id); !found || member.Role != spaces.RoleViewer {
		t.Errorf("Luis debía seguir como Lector de «Negocio»: %+v", member)
	}

	// La titular del cliente sí: da el rol Titular a Luis y se lo quita a Carla.
	member, err := f.spaces.SetMember(f.ctx, f.as(h.rosa), h.negocio.ID, h.luis.id, spaces.MemberInput{Role: "owner"})
	if err != nil || member.Role != spaces.RoleOwner {
		t.Fatalf("la titular del cliente debía poder dar el rol Titular: %+v (error: %v)", member, err)
	}
	before, after, _ := f.lastAudit(h.negocio, audit.ActionMemberRoleChanged, h.luis.id)
	if before != `{"role": "viewer"}` || after != `{"role": "owner"}` {
		t.Errorf("el cambio a Titular debía guardar el antes y el después: %s → %s", before, after)
	}
	// Entre Titulares por rol tampoco se tocan.
	_, err = f.spaces.SetMember(f.ctx, f.as(h.luis), h.negocio.ID, h.carla.id, spaces.MemberInput{Role: "viewer"})
	expectIs(t, err, spaces.ErrOwnerRoleReserved, "un Titular de espacio bajando a otro Titular")
	expectIs(t, f.spaces.RemoveMember(f.ctx, f.as(h.luis), h.negocio.ID, h.carla.id), spaces.ErrOwnerRoleReserved, "un Titular de espacio quitando a otro Titular")

	member, err = f.spaces.SetMember(f.ctx, f.as(h.rosa), h.negocio.ID, h.carla.id, spaces.MemberInput{Role: "viewer"})
	if err != nil || member.Role != spaces.RoleViewer {
		t.Fatalf("la titular del cliente debía poder quitar el rol Titular: %+v (error: %v)", member, err)
	}
	// Ya como Lectora, Carla no administra nada.
	_, err = f.spaces.Members(f.ctx, f.as(h.carla), h.negocio.ID)
	expectIs(t, err, spaces.ErrForbidden, "Carla, ya Lectora, viendo los miembros")
	// Y Luis, ya Titular, la puede quitar.
	if err := f.spaces.RemoveMember(f.ctx, f.as(h.luis), h.negocio.ID, h.carla.id); err != nil {
		t.Errorf("Luis, ya Titular, debía poder quitar a una Lectora: %v", err)
	}
	// La titular del cliente quita a un Titular por rol directamente.
	if err := f.spaces.RemoveMember(f.ctx, f.as(h.rosa), h.negocio.ID, h.luis.id); err != nil {
		t.Errorf("la titular del cliente debía poder quitar a un Titular de espacio: %v", err)
	}
	// Ni siquiera a ella se le puede quitar: no está en la lista, lo es por ser titular.
	expectConflict(t, f.spaces.RemoveMember(f.ctx, f.as(h.rosa), h.negocio.ID, h.rosa.id), "quitar a la titular del cliente")
}

// TestRemoveMember comprueba la baja de un miembro: deja de ver el espacio, queda en la
// bitácora y su persona se conserva. Si vuelve a entrar, recupera la misma persona.
func TestRemoveMember(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()
	before, found := f.memberOf(h.rosa, h.casa, h.luis.id)
	if !found {
		t.Fatal("Luis debía ser miembro de «Casa»")
	}

	if err := f.spaces.RemoveMember(f.ctx, f.as(h.rosa), h.casa.ID, h.luis.id); err != nil {
		t.Fatalf("la titular debía poder quitar a Luis: %v", err)
	}
	was, now, actor := f.lastAudit(h.casa, audit.ActionMemberRemoved, h.luis.id)
	if was != `{"role": "editor"}` || now != "" || actor != h.rosa.id {
		t.Errorf("la baja debía quedar en la bitácora: %s → %s (por %s)", was, now, actor)
	}
	_, err := f.spaces.Get(f.ctx, f.as(h.luis), h.casa.ID)
	expectIs(t, err, platform.ErrNotFound, "Luis viendo «Casa» después de la baja")
	if space, err := f.spaces.Get(f.ctx, f.as(h.luis), h.negocio.ID); err != nil || space.Role != spaces.RoleViewer {
		t.Errorf("la baja de «Casa» no debía tocar su rol en «Negocio»: %+v (error: %v)", space, err)
	}
	expectIs(t, f.spaces.RemoveMember(f.ctx, f.as(h.rosa), h.casa.ID, h.luis.id), platform.ErrNotFound, "quitar a quien ya no es miembro")
	expectIs(t, f.spaces.RemoveMember(f.ctx, f.as(h.rosa), h.casa.ID, "no-es-un-id"), platform.ErrNotFound, "quitar con un identificador inválido")

	// La persona se queda, ligada a su usuario.
	people, err := f.spaces.People(f.ctx, f.as(h.rosa), h.casa.ID)
	if err != nil || len(people) != 2 || people[0].ID != before.PersonID || people[0].UserID != h.luis.id || people[0].ArchivedAt != nil {
		t.Fatalf("la persona de Luis debía conservarse: %+v (error: %v)", people, err)
	}
	// Vuelve como candidato y, al regresar, usa la misma persona.
	list, err := f.spaces.Members(f.ctx, f.as(h.rosa), h.casa.ID)
	if err != nil || len(list.Candidates) != 2 {
		t.Fatalf("Luis debía volver a ser candidato: %+v (error: %v)", list, err)
	}
	again := f.grant(h.rosa, h.casa, h.luis, spaces.RoleViewer)
	if again.PersonID != before.PersonID {
		t.Errorf("al regresar, Luis debía conservar su persona: %+v", again)
	}
	if got := f.count("SELECT count(*) FROM people WHERE space_id = $1", h.casa.ID); got != 2 {
		t.Errorf("regresar no debía crear otra persona: hay %d", got)
	}
}

// TestMemberPersonIsCreatedOrLinked comprueba la regla de la sección 7.2 al agregar a un
// usuario: se le crea su persona si no existe; si ya hay alguien con su nombre no choca; si
// su persona estaba archivada, se restaura; y se le puede ligar una persona que ya existía.
func TestMemberPersonIsCreatedOrLinked(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	// Ya existe en «Casa» una persona sin usuario que se llama igual que Carla.
	homonym, err := f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "carla robles"})
	if err != nil {
		t.Fatal(err)
	}
	member := f.grant(h.rosa, h.casa, h.carla, spaces.RoleViewer)
	if member.PersonID == homonym.ID || member.PersonName != "Carla Robles (2)" {
		t.Errorf("la persona de Carla debía crearse aparte, sin chocar con la que ya existía: %+v", member)
	}

	// Si su persona está archivada cuando vuelve a entrar, se restaura.
	if err := f.spaces.RemoveMember(f.ctx, f.as(h.rosa), h.casa.ID, h.carla.id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.spaces.ArchivePerson(f.ctx, f.as(h.rosa), h.casa.ID, member.PersonID); err != nil {
		t.Fatal(err)
	}
	back := f.grant(h.rosa, h.casa, h.carla, spaces.RoleEditor)
	if back.PersonID != member.PersonID {
		t.Errorf("Carla debía recuperar su persona archivada: %+v", back)
	}
	if got := f.count("SELECT count(*) FROM people WHERE id = $1 AND archived_at IS NULL", member.PersonID); got != 1 {
		t.Error("la persona de Carla debía quedar restaurada")
	}
	if got := f.auditCount(h.casa, audit.ActionPersonRestored, member.PersonID); got != 1 {
		t.Errorf("la restauración debía quedar en la bitácora: %d", got)
	}

	// Ligar con una persona que ya existía: «Gil» estaba en el espacio de Vera sin usuario.
	vera := f.newClient("Familia Vega", "Vera Vega", "vera@example.test")
	gil := f.join(vera, "Gilberto Vega", "gil@example.test")
	rancho := f.createSpace(vera, "Rancho")
	apodo, err := f.spaces.CreatePerson(f.ctx, f.as(vera), rancho.ID, spaces.PersonInput{Name: "Gil"})
	if err != nil {
		t.Fatal(err)
	}
	linked, err := f.spaces.SetMember(f.ctx, f.as(vera), rancho.ID, gil.id, spaces.MemberInput{Role: "editor", PersonID: apodo.ID})
	if err != nil {
		t.Fatalf("debía poder ligarse al usuario con la persona que ya existía: %v", err)
	}
	if linked.PersonID != apodo.ID || linked.PersonName != "Gil" {
		t.Errorf("Gilberto debía quedar ligado a la persona «Gil»: %+v", linked)
	}
	if got := f.count("SELECT count(*) FROM people WHERE space_id = $1", rancho.ID); got != 2 {
		t.Errorf("ligar no debía crear otra persona: hay %d", got)
	}
	before, after, _ := f.lastAudit(rancho, audit.ActionPersonUpdated, apodo.ID)
	if before != `{"user_id": null}` || after != `{"user_id": "`+gil.id+`"}` {
		t.Errorf("la liga debía quedar en la bitácora: %s → %s", before, after)
	}

	// Lo que no se puede ligar: una persona que no existe, de otro espacio, archivada o ya
	// ligada a otro usuario. En todos los casos el alta completa se deshace.
	otro := f.join(vera, "Hugo Vega", "hugo@example.test")
	archived, err := f.spaces.CreatePerson(f.ctx, f.as(vera), rancho.ID, spaces.PersonInput{Name: "Abuela"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.spaces.ArchivePerson(f.ctx, f.as(vera), rancho.ID, archived.ID); err != nil {
		t.Fatal(err)
	}
	veraMember, found := f.memberOf(vera, rancho, vera.id)
	if !found || veraMember.PersonID == "" {
		t.Fatalf("la titular debía tener su persona en el espacio: %+v", veraMember)
	}
	for name, personID := range map[string]string{
		"una persona que no existe":            "00000000-0000-4000-8000-000000000000",
		"una persona de otro espacio":          homonym.ID,
		"una persona archivada":                archived.ID,
		"una persona ligada a otro usuario":    apodo.ID,
		"la persona de la titular del cliente": veraMember.PersonID,
	} {
		_, err := f.spaces.SetMember(f.ctx, f.as(vera), rancho.ID, otro.id, spaces.MemberInput{Role: "viewer", PersonID: personID})
		if err == nil {
			t.Fatalf("no debía poder ligarse %s", name)
		}
		expectFields(t, err, "person_id")
	}
	if got := f.count("SELECT count(*) FROM space_members WHERE user_id = $1", otro.id); got != 0 {
		t.Errorf("un alta con una persona inválida no debía dejar al usuario como miembro: %d", got)
	}
	if got := f.count("SELECT count(*) FROM audit_log WHERE space_id IS NOT NULL AND entity_id = $1", otro.id); got != 0 {
		t.Errorf("un alta deshecha no debía dejar rastro en la bitácora: %d", got)
	}
}

// TestMembersWithoutAnActiveAccount comprueba a quién se le puede dar un rol según el estado
// de su cuenta: a un invitado sí (lo usará cuando acepte); a quien tiene el acceso revocado, no.
func TestMembersWithoutAnActiveAccount(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	rosa := f.newClient("Familia Robles", "Rosa Robles", "rosa@example.test")
	casa := f.createSpace(rosa, "Casa")
	invitedID := f.invite(rosa, "Luis Robles", "luis@example.test")
	carla := f.join(rosa, "Carla Robles", "carla@example.test")

	// Un invitado aparece como candidato y se le puede dar rol antes de que acepte.
	list, err := f.spaces.Members(f.ctx, f.as(rosa), casa.ID)
	if err != nil || len(list.Candidates) != 2 {
		t.Fatalf("los dos usuarios debían ser candidatos: %+v (error: %v)", list, err)
	}
	member, err := f.spaces.SetMember(f.ctx, f.as(rosa), casa.ID, invitedID, spaces.MemberInput{Role: "editor"})
	if err != nil || member.Status != auth.StatusInvited || member.Role != spaces.RoleEditor || member.PersonName != "Luis Robles" {
		t.Fatalf("debía poder darse un rol a un invitado: %+v (error: %v)", member, err)
	}
	// Al aceptar la invitación ya ve el espacio con ese rol.
	luis := person{id: invitedID, email: "luis@example.test", session: f.acceptInvitation(f.mailToken("invitation", "luis@example.test"))}
	if space, err := f.spaces.Get(f.ctx, f.as(luis), casa.ID); err != nil || space.Role != spaces.RoleEditor {
		t.Errorf("al aceptar, Luis debía ver «Casa» como Editor: %+v (error: %v)", space, err)
	}

	// A quien tiene el acceso revocado no se le da ni se le cambia el rol, y deja de ser candidato.
	if _, err := f.platform.RevokeClientUser(f.ctx, f.as(rosa), carla.id); err != nil {
		t.Fatal(err)
	}
	_, err = f.spaces.SetMember(f.ctx, f.as(rosa), casa.ID, carla.id, spaces.MemberInput{Role: "viewer"})
	expectConflict(t, err, "dar un rol a un usuario con el acceso revocado")
	list, err = f.spaces.Members(f.ctx, f.as(rosa), casa.ID)
	if err != nil || len(list.Candidates) != 0 || len(list.Members) != 2 {
		t.Errorf("un usuario revocado sin rol no debía aparecer: %+v (error: %v)", list, err)
	}
	if _, err := f.platform.RevokeClientUser(f.ctx, f.as(rosa), luis.id); err != nil {
		t.Fatal(err)
	}
	_, err = f.spaces.SetMember(f.ctx, f.as(rosa), casa.ID, luis.id, spaces.MemberInput{Role: "viewer"})
	expectConflict(t, err, "cambiar el rol de un usuario con el acceso revocado")
	// Pero sí se le puede quitar del espacio.
	if err := f.spaces.RemoveMember(f.ctx, f.as(rosa), casa.ID, luis.id); err != nil {
		t.Errorf("debía poder quitarse a un miembro con el acceso revocado: %v", err)
	}
}

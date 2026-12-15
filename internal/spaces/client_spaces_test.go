package spaces_test

import (
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Pruebas de lo que el titular del cliente hace con sus espacios (sección 15.3, configuración
// del cliente): crear, renombrar, archivar y restaurar.

// TestClientOwnerCreatesSpaces comprueba el alta de espacios: nacen con la zona horaria del
// cliente, con su titular como Titular y con la persona del titular; todo queda en la
// bitácora del espacio.
func TestClientOwnerCreatesSpaces(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	rosa := f.newClient("Familia Robles", "Rosa Robles", "rosa@example.test")

	casa, err := f.spaces.Create(f.ctx, f.as(rosa), spaces.SpaceInput{Name: "  Casa   de   campo "})
	if err != nil {
		t.Fatalf("la titular debía poder crear un espacio: %v", err)
	}
	if casa.Name != "Casa de campo" || casa.Timezone != platform.DefaultTimezone || casa.BaseCurrency != "MXN" || casa.Role != spaces.RoleOwner || casa.ArchivedAt != nil {
		t.Errorf("el espacio nuevo no es el esperado: %+v", casa)
	}
	before, after, actor := f.lastAudit(casa, audit.ActionSpaceCreated, casa.ID)
	if before != "" || after != `{"name": "Casa de campo", "timezone": "America/Monterrey"}` || actor != rosa.id {
		t.Errorf("el alta debía quedar en la bitácora: %s → %s (por %s)", before, after, actor)
	}

	// La persona de la titular: con su nombre, el primer color y ligada a su usuario.
	people, err := f.spaces.People(f.ctx, f.as(rosa), casa.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 1 || people[0].Name != "Rosa Robles" || people[0].Color != spaces.PersonColors[0] || people[0].UserID != rosa.id || people[0].UserName != "Rosa Robles" {
		t.Fatalf("el espacio debía nacer con la persona de su titular: %+v", people)
	}
	if got := f.auditCount(casa, audit.ActionPersonCreated, people[0].ID); got != 1 {
		t.Errorf("el alta de la persona de la titular debía quedar en la bitácora: %d", got)
	}
	// Sin miembros: la titular lo es sin estar en la lista.
	if got := f.count("SELECT count(*) FROM space_members WHERE space_id = $1", casa.ID); got != 0 {
		t.Errorf("un espacio nuevo no debía tener filas de miembros: %d", got)
	}

	// La zona horaria se puede elegir al crearlo.
	norte, err := f.spaces.Create(f.ctx, f.as(rosa), spaces.SpaceInput{Name: "Negocio", Timezone: "America/Tijuana"})
	if err != nil || norte.Timezone != "America/Tijuana" {
		t.Fatalf("debía respetarse la zona horaria indicada: %+v (error: %v)", norte, err)
	}

	// Datos que no pasan.
	_, err = f.spaces.Create(f.ctx, f.as(rosa), spaces.SpaceInput{Name: "   "})
	expectFields(t, err, "name")
	_, err = f.spaces.Create(f.ctx, f.as(rosa), spaces.SpaceInput{Name: strings.Repeat("a", platform.MaxNameLength+1)})
	expectFields(t, err, "name")
	_, err = f.spaces.Create(f.ctx, f.as(rosa), spaces.SpaceInput{Name: "Rancho", Timezone: "Marte/Olympus"})
	expectFields(t, err, "timezone")
	_, err = f.spaces.Create(f.ctx, f.as(rosa), spaces.SpaceInput{Name: "", Timezone: "Marte/Olympus"})
	expectFields(t, err, "name", "timezone")
	// El nombre no se repite entre los espacios en uso del cliente, sin importar mayúsculas.
	_, err = f.spaces.Create(f.ctx, f.as(rosa), spaces.SpaceInput{Name: "CASA DE CAMPO"})
	expectFields(t, err, "name")
	if got := f.count("SELECT count(*) FROM spaces"); got != 2 {
		t.Errorf("los intentos rechazados no debían crear espacios: hay %d", got)
	}

	// Otro cliente puede usar el mismo nombre, y su espacio nace con la zona de su cliente.
	tz := "America/Cancun"
	_, err = f.platform.CreateClient(f.ctx, f.admin, platform.ClientInput{
		Name:       "Familia Soto",
		OwnerName:  "Saúl Soto",
		OwnerEmail: "saul@example.test",
		Timezone:   tz,
	})
	if err != nil {
		t.Fatal(err)
	}
	saul := person{email: "saul@example.test", session: f.acceptInvitation(f.mailToken("invitation", "saul@example.test"))}
	ajeno, err := f.spaces.Create(f.ctx, f.as(saul), spaces.SpaceInput{Name: "Casa de campo"})
	if err != nil || ajeno.Timezone != tz {
		t.Fatalf("otro cliente debía poder usar el mismo nombre, con su zona horaria: %+v (error: %v)", ajeno, err)
	}
	if _, err := f.spaces.Get(f.ctx, f.as(rosa), ajeno.ID); err == nil {
		t.Error("el espacio de otro cliente no debía verse")
	}
}

// TestOnlyTheClientOwnerManagesSpaces comprueba que crear, renombrar, archivar, restaurar y
// listar los espacios del cliente es solo de su titular: ni un Titular de espacio, ni un
// Editor, ni el superadministrador, ni el titular de otro cliente.
func TestOnlyTheClientOwnerManagesSpaces(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()
	root := person{email: adminEmail, session: f.login(adminEmail)}
	f.enableTwoFactor(root)

	for name, who := range map[string]person{
		"un Titular de espacio (Carla)":     h.carla,
		"un Editor (Luis)":                  h.luis,
		"el superadministrador sin cliente": root,
	} {
		_, err := f.spaces.Create(f.ctx, f.as(who), spaces.SpaceInput{Name: "Rancho"})
		expectIs(t, err, platform.ErrNotClientOwner, name+" creando un espacio")
		_, err = f.spaces.Rename(f.ctx, f.as(who), h.negocio.ID, "Taller")
		expectIs(t, err, platform.ErrNotClientOwner, name+" renombrando un espacio")
		_, err = f.spaces.Archive(f.ctx, f.as(who), h.negocio.ID)
		expectIs(t, err, platform.ErrNotClientOwner, name+" archivando un espacio")
		_, err = f.spaces.Restore(f.ctx, f.as(who), h.negocio.ID)
		expectIs(t, err, platform.ErrNotClientOwner, name+" restaurando un espacio")
		_, err = f.spaces.All(f.ctx, f.as(who))
		expectIs(t, err, platform.ErrNotClientOwner, name+" listando los espacios del cliente")
	}

	// El titular de otro cliente sí es titular, pero de lo suyo: los espacios ajenos no existen.
	_, err := f.spaces.Rename(f.ctx, f.as(h.saul), h.negocio.ID, "Taller")
	expectIs(t, err, platform.ErrNotFound, "otro titular renombrando un espacio ajeno")
	_, err = f.spaces.Archive(f.ctx, f.as(h.saul), h.negocio.ID)
	expectIs(t, err, platform.ErrNotFound, "otro titular archivando un espacio ajeno")
	_, err = f.spaces.Restore(f.ctx, f.as(h.saul), h.negocio.ID)
	expectIs(t, err, platform.ErrNotFound, "otro titular restaurando un espacio ajeno")

	if got := f.count("SELECT count(*) FROM spaces WHERE name IN ('Rancho', 'Taller') OR archived_at IS NOT NULL"); got != 0 {
		t.Errorf("ningún intento rechazado debía cambiar los espacios: %d", got)
	}
}

// TestClientOwnerRenamesSpaces comprueba el cambio de nombre, con su registro en la bitácora.
func TestClientOwnerRenamesSpaces(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	space, err := f.spaces.Rename(f.ctx, f.as(h.rosa), h.negocio.ID, " Taller ")
	if err != nil || space.Name != "Taller" || space.ID != h.negocio.ID {
		t.Fatalf("la titular debía poder renombrar el espacio: %+v (error: %v)", space, err)
	}
	before, after, actor := f.lastAudit(h.negocio, audit.ActionSpaceUpdated, h.negocio.ID)
	if before != `{"name": "Negocio"}` || after != `{"name": "Taller"}` || actor != h.rosa.id {
		t.Errorf("la bitácora debía guardar el antes y el después: %s → %s (por %s)", before, after, actor)
	}

	// El mismo nombre no registra nada.
	if _, err := f.spaces.Rename(f.ctx, f.as(h.rosa), h.negocio.ID, "Taller"); err != nil {
		t.Fatal(err)
	}
	if got := f.auditCount(h.negocio, audit.ActionSpaceUpdated, h.negocio.ID); got != 1 {
		t.Errorf("repetir el nombre no debía registrar otro cambio: %d", got)
	}
	// Cambiar solo mayúsculas sí es un cambio y no choca consigo mismo.
	if space, err := f.spaces.Rename(f.ctx, f.as(h.rosa), h.negocio.ID, "TALLER"); err != nil || space.Name != "TALLER" {
		t.Errorf("debía poder cambiar las mayúsculas del nombre: %+v (error: %v)", space, err)
	}

	_, err = f.spaces.Rename(f.ctx, f.as(h.rosa), h.negocio.ID, "casa")
	expectFields(t, err, "name")
	_, err = f.spaces.Rename(f.ctx, f.as(h.rosa), h.negocio.ID, "")
	expectFields(t, err, "name")
	_, err = f.spaces.Rename(f.ctx, f.as(h.rosa), "00000000-0000-4000-8000-000000000000", "Otro")
	expectIs(t, err, platform.ErrNotFound, "renombrar un espacio que no existe")

	// Los miembros ven el nombre nuevo.
	if space, err := f.spaces.Get(f.ctx, f.as(h.carla), h.negocio.ID); err != nil || space.Name != "TALLER" {
		t.Errorf("Carla debía ver el nombre nuevo: %+v (error: %v)", space, err)
	}
}

// TestClientOwnerArchivesAndRestoresSpaces comprueba el archivado: el espacio no se borra,
// libera su nombre, la titular lo sigue viendo en su lista y puede restaurarlo.
func TestClientOwnerArchivesAndRestoresSpaces(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	archived, err := f.spaces.Archive(f.ctx, f.as(h.rosa), h.negocio.ID)
	if err != nil || archived.ArchivedAt == nil || !archived.ArchivedAt.Equal(f.clock.Now()) {
		t.Fatalf("la titular debía poder archivar el espacio: %+v (error: %v)", archived, err)
	}
	if got := f.auditCount(h.negocio, audit.ActionSpaceArchived, h.negocio.ID); got != 1 {
		t.Errorf("el archivado debía quedar en la bitácora: %d", got)
	}
	_, err = f.spaces.Archive(f.ctx, f.as(h.rosa), h.negocio.ID)
	expectConflict(t, err, "archivar un espacio ya archivado")

	// Nada se borró: miembros y personas siguen ahí.
	if got := f.count("SELECT count(*) FROM space_members WHERE space_id = $1", h.negocio.ID); got != 2 {
		t.Errorf("archivar no debía quitar miembros: quedan %d", got)
	}

	// La lista del cliente lo muestra al final, con sus miembros; el selector ya no.
	all, err := f.spaces.All(f.ctx, f.as(h.rosa))
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Name != "Casa" || all[0].Members != 1 || all[0].ArchivedAt != nil ||
		all[1].Name != "Negocio" || all[1].Members != 2 || all[1].ArchivedAt == nil || all[1].Role != spaces.RoleOwner {
		t.Errorf("la lista del cliente no es la esperada: %+v", all)
	}
	overview, err := f.spaces.Mine(f.ctx, f.as(h.rosa))
	if err != nil || len(overview.Spaces) != 1 || overview.Spaces[0].Name != "Casa" {
		t.Errorf("el selector no debía ofrecer el espacio archivado: %+v (error: %v)", overview, err)
	}

	// Archivado se puede renombrar, y su nombre queda libre para otro espacio.
	nuevo, err := f.spaces.Create(f.ctx, f.as(h.rosa), spaces.SpaceInput{Name: "Negocio"})
	if err != nil {
		t.Fatalf("el nombre de un espacio archivado debía quedar libre: %v", err)
	}
	_, err = f.spaces.Restore(f.ctx, f.as(h.rosa), h.negocio.ID)
	expectConflict(t, err, "restaurar un espacio cuyo nombre ya usa otro")
	if _, err := f.spaces.Rename(f.ctx, f.as(h.rosa), h.negocio.ID, "Negocio viejo"); err != nil {
		t.Fatalf("un espacio archivado debía poder renombrarse: %v", err)
	}
	restored, err := f.spaces.Restore(f.ctx, f.as(h.rosa), h.negocio.ID)
	if err != nil || restored.ArchivedAt != nil || restored.Name != "Negocio viejo" {
		t.Fatalf("la titular debía poder restaurar el espacio: %+v (error: %v)", restored, err)
	}
	if got := f.auditCount(h.negocio, audit.ActionSpaceRestored, h.negocio.ID); got != 1 {
		t.Errorf("la restauración debía quedar en la bitácora: %d", got)
	}
	_, err = f.spaces.Restore(f.ctx, f.as(h.rosa), h.negocio.ID)
	expectConflict(t, err, "restaurar un espacio que no está archivado")
	_, err = f.spaces.Restore(f.ctx, f.as(h.rosa), nuevo.ID)
	expectConflict(t, err, "restaurar un espacio en uso")

	all, err = f.spaces.All(f.ctx, f.as(h.rosa))
	if err != nil || len(all) != 3 || all[0].Name != "Casa" || all[1].Name != "Negocio" || all[1].Members != 0 || all[2].Name != "Negocio viejo" {
		t.Errorf("la lista del cliente debía tener los tres espacios en uso, por nombre: %+v (error: %v)", all, err)
	}
}

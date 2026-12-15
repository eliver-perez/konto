package spaces_test

import (
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Pruebas de las personas de un espacio (sección 7.2).

// text devuelve un puntero a un texto, para los campos opcionales de un cambio.
func text(value string) *string {
	return &value
}

// TestPeopleList comprueba quién ve a las personas de un espacio: cualquiera con rol en él,
// y nadie más.
func TestPeopleList(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	// «Negocio» tiene a sus tres usuarios: cada uno con su persona, por nombre.
	for _, who := range []person{h.rosa, h.carla, h.luis} {
		people, err := f.spaces.People(f.ctx, f.as(who), h.negocio.ID)
		if err != nil {
			t.Fatalf("%s debía ver las personas de «Negocio»: %v", who.email, err)
		}
		if len(people) != 3 || people[0].Name != "Carla Robles" || people[1].Name != "Luis Robles" || people[2].Name != "Rosa Robles" {
			t.Errorf("%s debía ver a las tres personas por nombre: %+v", who.email, people)
		}
	}
	_, err := f.spaces.People(f.ctx, f.as(h.carla), h.casa.ID)
	expectIs(t, err, platform.ErrNotFound, "quien no tiene rol viendo las personas")
	_, err = f.spaces.People(f.ctx, f.as(h.saul), h.casa.ID)
	expectIs(t, err, platform.ErrNotFound, "otro cliente viendo las personas")
}

// TestCreatePerson comprueba el alta de personas: con o sin usuario ligado, con el color que
// se pida o el menos usado, y con su registro en la bitácora. Es cosa del Titular.
func TestCreatePerson(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	// Sin usuario y sin color: toma el menos usado. En «Casa» ya están Rosa (primer color) y
	// Luis (segundo), así que le toca el tercero.
	beto, err := f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "  Beto  "})
	if err != nil {
		t.Fatalf("la titular debía poder crear una persona: %v", err)
	}
	if beto.Name != "Beto" || beto.Color != spaces.PersonColors[2] || beto.UserID != "" || beto.UserName != "" || beto.ArchivedAt != nil {
		t.Errorf("la persona nueva no es la esperada: %+v", beto)
	}
	before, after, actor := f.lastAudit(h.casa, audit.ActionPersonCreated, beto.ID)
	if before != "" || after != `{"name": "Beto", "color": "`+spaces.PersonColors[2]+`", "user_id": null}` || actor != h.rosa.id {
		t.Errorf("el alta debía quedar en la bitácora: %s → %s (por %s)", before, after, actor)
	}

	// Con color elegido.
	ana, err := f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "Ana", Color: "pink"})
	if err != nil || ana.Color != "pink" {
		t.Fatalf("debía respetarse el color elegido: %+v (error: %v)", ana, err)
	}

	// Un Titular por rol también las administra.
	if _, err := f.spaces.CreatePerson(f.ctx, f.as(h.carla), h.negocio.ID, spaces.PersonInput{Name: "Socio"}); err != nil {
		t.Errorf("Carla, Titular de «Negocio», debía poder crear una persona: %v", err)
	}

	// Datos que no pasan.
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: ""})
	expectFields(t, err, "name")
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: strings.Repeat("ñ", platform.MaxNameLength+1)})
	expectFields(t, err, "name")
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "Nico", Color: "#ff0000"})
	expectFields(t, err, "color")
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "Nico", Color: "fucsia"})
	expectFields(t, err, "color")
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "", Color: "x", UserID: "y"})
	expectFields(t, err, "name", "color", "user_id")
	// El nombre no se repite entre las personas en uso del espacio, sin importar mayúsculas.
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "BETO"})
	expectFields(t, err, "name")
	// En otro espacio sí puede haber otro Beto.
	if _, err := f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.negocio.ID, spaces.PersonInput{Name: "Beto"}); err != nil {
		t.Errorf("el mismo nombre debía poder usarse en otro espacio: %v", err)
	}

	// Con usuario: solo alguien con acceso al espacio, y una persona por usuario.
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "Carla", UserID: h.carla.id})
	expectFields(t, err, "user_id")
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "Saúl", UserID: h.saul.id})
	expectFields(t, err, "user_id")
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "Luis otra vez", UserID: h.luis.id})
	expectFields(t, err, "user_id")

	// No son del Titular: Editor, Lector, sin rol y otro cliente.
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.luis), h.casa.ID, spaces.PersonInput{Name: "Nico"})
	expectIs(t, err, spaces.ErrForbidden, "un Editor creando una persona")
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.luis), h.negocio.ID, spaces.PersonInput{Name: "Nico"})
	expectIs(t, err, spaces.ErrForbidden, "un Lector creando una persona")
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.carla), h.casa.ID, spaces.PersonInput{Name: "Nico"})
	expectIs(t, err, platform.ErrNotFound, "quien no tiene rol creando una persona")
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.saul), h.casa.ID, spaces.PersonInput{Name: "Nico"})
	expectIs(t, err, platform.ErrNotFound, "otro cliente creando una persona")

	if got := f.count("SELECT count(*) FROM people WHERE space_id = $1", h.casa.ID); got != 4 {
		t.Errorf("«Casa» debía quedar con cuatro personas (Rosa, Luis, Beto y Ana): hay %d", got)
	}
}

// TestPersonColorsCycleThroughThePalette comprueba que los colores automáticos recorren la
// paleta completa antes de repetirse.
func TestPersonColorsCycleThroughThePalette(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	rosa := f.newClient("Familia Robles", "Rosa Robles", "rosa@example.test")
	casa := f.createSpace(rosa, "Casa")

	// La titular ya tomó el primer color; las siguientes personas van tomando el resto.
	for index := 1; index < len(spaces.PersonColors); index++ {
		created, err := f.spaces.CreatePerson(f.ctx, f.as(rosa), casa.ID, spaces.PersonInput{Name: "Persona " + strings.Repeat("i", index)})
		if err != nil {
			t.Fatal(err)
		}
		if created.Color != spaces.PersonColors[index] {
			t.Errorf("la persona %d debía tomar el color %q y tomó %q", index+1, spaces.PersonColors[index], created.Color)
		}
	}
	// Con la paleta agotada, vuelve a empezar por el primero.
	extra, err := f.spaces.CreatePerson(f.ctx, f.as(rosa), casa.ID, spaces.PersonInput{Name: "Una más"})
	if err != nil || extra.Color != spaces.PersonColors[0] {
		t.Errorf("con la paleta agotada debía repetirse el primer color: %+v (error: %v)", extra, err)
	}
	// Todas las claves de la paleta cumplen la forma que exige la base.
	if got := f.count("SELECT count(DISTINCT color) FROM people WHERE space_id = $1", casa.ID); got != len(spaces.PersonColors) {
		t.Errorf("debían estar en uso los %d colores de la paleta: hay %d", len(spaces.PersonColors), got)
	}
}

// TestUpdatePerson comprueba los cambios a una persona: solo se modifica lo que viene, y la
// bitácora guarda el antes y el después de lo que de verdad cambió.
func TestUpdatePerson(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()
	beto, err := f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "Beto", Color: "teal"})
	if err != nil {
		t.Fatal(err)
	}

	// Solo el nombre.
	updated, err := f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID, spaces.PersonUpdate{Name: text(" Beto  Robles ")})
	if err != nil || updated.Name != "Beto Robles" || updated.Color != "teal" || updated.UserID != "" {
		t.Fatalf("debía cambiar solo el nombre: %+v (error: %v)", updated, err)
	}
	before, after, actor := f.lastAudit(h.casa, audit.ActionPersonUpdated, beto.ID)
	if before != `{"name": "Beto"}` || after != `{"name": "Beto Robles"}` || actor != h.rosa.id {
		t.Errorf("la bitácora debía guardar solo el campo que cambió: %s → %s (por %s)", before, after, actor)
	}

	// Nombre igual y color distinto: solo el color queda registrado.
	updated, err = f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID, spaces.PersonUpdate{Name: text("Beto Robles"), Color: text("amber")})
	if err != nil || updated.Color != "amber" {
		t.Fatalf("debía cambiar el color: %+v (error: %v)", updated, err)
	}
	before, after, _ = f.lastAudit(h.casa, audit.ActionPersonUpdated, beto.ID)
	if before != `{"color": "teal"}` || after != `{"color": "amber"}` {
		t.Errorf("la bitácora debía guardar solo el color: %s → %s", before, after)
	}

	// Sin cambios (o sin campos) no pasa ni se registra nada.
	for _, change := range []spaces.PersonUpdate{{}, {Name: text("Beto Robles"), Color: text("amber"), UserID: text("")}} {
		if _, err := f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID, change); err != nil {
			t.Fatalf("un cambio vacío no debía fallar: %v", err)
		}
	}
	if got := f.auditCount(h.casa, audit.ActionPersonUpdated, beto.ID); got != 2 {
		t.Errorf("los cambios vacíos no debían registrarse: hay %d registros", got)
	}

	// Ligarla a un usuario con acceso al espacio que todavía no tiene persona, y soltarla.
	f.grant(h.rosa, h.casa, h.carla, spaces.RoleViewer)
	carla, found := f.memberOf(h.rosa, h.casa, h.carla.id)
	if !found {
		t.Fatal("Carla debía ser miembro de «Casa»")
	}
	// Carla ya tiene su persona: no se le puede ligar otra.
	_, err = f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID, spaces.PersonUpdate{UserID: text(h.carla.id)})
	expectFields(t, err, "user_id")
	// Se suelta la persona de Carla y entonces Beto sí se puede ligar a su usuario.
	loose, err := f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.casa.ID, carla.PersonID, spaces.PersonUpdate{UserID: text("")})
	if err != nil || loose.UserID != "" || loose.UserName != "" {
		t.Fatalf("debía poder quitarse el usuario de una persona: %+v (error: %v)", loose, err)
	}
	before, after, _ = f.lastAudit(h.casa, audit.ActionPersonUpdated, carla.PersonID)
	if before != `{"user_id": "`+h.carla.id+`"}` || after != `{"user_id": null}` {
		t.Errorf("soltar al usuario debía quedar en la bitácora: %s → %s", before, after)
	}
	linked, err := f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID, spaces.PersonUpdate{UserID: text(h.carla.id)})
	if err != nil || linked.UserID != h.carla.id || linked.UserName != "Carla Robles" {
		t.Fatalf("debía poder ligarse la persona a Carla: %+v (error: %v)", linked, err)
	}

	// Lo que no pasa.
	_, err = f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID, spaces.PersonUpdate{Name: text(""), Color: text("gris"), UserID: text("x")})
	expectFields(t, err, "name", "color", "user_id")
	_, err = f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID, spaces.PersonUpdate{Name: text("rosa robles")})
	expectFields(t, err, "name")
	_, err = f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID, spaces.PersonUpdate{UserID: text(h.saul.id)})
	expectFields(t, err, "user_id")
	_, err = f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.casa.ID, "00000000-0000-4000-8000-000000000000", spaces.PersonUpdate{Name: text("Nadie")})
	expectIs(t, err, platform.ErrNotFound, "cambiar una persona que no existe")
	// Una persona de otro espacio del mismo cliente tampoco existe aquí.
	_, err = f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.negocio.ID, beto.ID, spaces.PersonUpdate{Name: text("Colado")})
	expectIs(t, err, platform.ErrNotFound, "cambiar una persona desde otro espacio")
	_, err = f.spaces.UpdatePerson(f.ctx, f.as(h.luis), h.casa.ID, beto.ID, spaces.PersonUpdate{Name: text("Colado")})
	expectIs(t, err, spaces.ErrForbidden, "un Editor cambiando una persona")
	_, err = f.spaces.UpdatePerson(f.ctx, f.as(h.saul), h.casa.ID, beto.ID, spaces.PersonUpdate{Name: text("Colado")})
	expectIs(t, err, platform.ErrNotFound, "otro cliente cambiando una persona")

	final, err := f.spaces.People(f.ctx, f.as(h.rosa), h.casa.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range final {
		if item.Name == "Colado" || item.Name == "Nadie" {
			t.Errorf("un intento rechazado cambió a una persona: %+v", item)
		}
	}
}

// TestArchiveAndRestorePerson comprueba el archivado de personas: no se borran, liberan su
// nombre, van al final de la lista y no se modifican hasta restaurarlas.
func TestArchiveAndRestorePerson(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()
	beto, err := f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "Beto"})
	if err != nil {
		t.Fatal(err)
	}

	archived, err := f.spaces.ArchivePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID)
	if err != nil || archived.ArchivedAt == nil || !archived.ArchivedAt.Equal(f.clock.Now()) {
		t.Fatalf("la titular debía poder archivar a la persona: %+v (error: %v)", archived, err)
	}
	if got := f.auditCount(h.casa, audit.ActionPersonArchived, beto.ID); got != 1 {
		t.Errorf("el archivado debía quedar en la bitácora: %d", got)
	}
	_, err = f.spaces.ArchivePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID)
	expectConflict(t, err, "archivar a una persona ya archivada")
	_, err = f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID, spaces.PersonUpdate{Name: text("Beto II")})
	expectConflict(t, err, "cambiar a una persona archivada")

	// Sigue en la lista, al final.
	people, err := f.spaces.People(f.ctx, f.as(h.luis), h.casa.ID)
	if err != nil || len(people) != 3 || people[2].ID != beto.ID || people[2].ArchivedAt == nil {
		t.Errorf("la persona archivada debía ir al final de la lista: %+v (error: %v)", people, err)
	}

	// Su nombre queda libre; si alguien lo toma, no se puede restaurar hasta resolverlo.
	otro, err := f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.casa.ID, spaces.PersonInput{Name: "Beto"})
	if err != nil {
		t.Fatalf("el nombre de una persona archivada debía quedar libre: %v", err)
	}
	_, err = f.spaces.RestorePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID)
	expectConflict(t, err, "restaurar a una persona cuyo nombre ya usa otra")
	if _, err := f.spaces.UpdatePerson(f.ctx, f.as(h.rosa), h.casa.ID, otro.ID, spaces.PersonUpdate{Name: text("Beto chico")}); err != nil {
		t.Fatal(err)
	}
	restored, err := f.spaces.RestorePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID)
	if err != nil || restored.ArchivedAt != nil || restored.Name != "Beto" {
		t.Fatalf("la titular debía poder restaurar a la persona: %+v (error: %v)", restored, err)
	}
	if got := f.auditCount(h.casa, audit.ActionPersonRestored, beto.ID); got != 1 {
		t.Errorf("la restauración debía quedar en la bitácora: %d", got)
	}
	_, err = f.spaces.RestorePerson(f.ctx, f.as(h.rosa), h.casa.ID, beto.ID)
	expectConflict(t, err, "restaurar a una persona que no está archivada")

	// No son del Titular.
	_, err = f.spaces.ArchivePerson(f.ctx, f.as(h.luis), h.casa.ID, beto.ID)
	expectIs(t, err, spaces.ErrForbidden, "un Editor archivando a una persona")
	_, err = f.spaces.RestorePerson(f.ctx, f.as(h.luis), h.casa.ID, beto.ID)
	expectIs(t, err, spaces.ErrForbidden, "un Editor restaurando a una persona")
	_, err = f.spaces.ArchivePerson(f.ctx, f.as(h.saul), h.casa.ID, beto.ID)
	expectIs(t, err, platform.ErrNotFound, "otro cliente archivando a una persona")
	_, err = f.spaces.ArchivePerson(f.ctx, f.as(h.rosa), h.negocio.ID, beto.ID)
	expectIs(t, err, platform.ErrNotFound, "archivar a una persona desde otro espacio")
	_, err = f.spaces.ArchivePerson(f.ctx, f.as(h.rosa), h.casa.ID, "no-es-un-id")
	expectIs(t, err, platform.ErrNotFound, "archivar con un identificador inválido")
}

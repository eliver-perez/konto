package platform_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/platform"
)

// TestCreateSuperadminFromConsole comprueba el alta de superadministradores por consola: el
// enlace de un solo uso, el reenvío mientras no se acepta y los rechazos.
func TestCreateSuperadminFromConsole(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	first := f.createSuperadmin("  Otra@Example.TEST ", "  Otra   Admin  ")
	if first.Email != "otra@example.test" || first.Name != "Otra Admin" || first.Reissued {
		t.Errorf("el alta no normalizó los datos: %+v", first)
	}
	if !strings.HasPrefix(first.Link, testPublicURL+"/invitacion#token=") {
		t.Errorf("el enlace no tiene la forma esperada: %s", first.Link)
	}
	if want := f.clock.Now().Add(auth.InvitationLifetime); !first.Expires.Equal(want) {
		t.Errorf("el enlace vence en %v y debía vencer en %v", first.Expires, want)
	}
	const created = `
		SELECT count(*)
		FROM users
		WHERE id = $1
		  AND is_superadmin
		  AND client_id IS NULL
		  AND status = 'invited'
		  AND password_hash IS NULL`
	if f.count(created, first.UserID) != 1 {
		t.Error("el superadministrador debía quedar invitado, sin cliente y sin contraseña")
	}
	if f.auditCount("superadmin.created", first.UserID) != 1 {
		t.Error("el alta debía quedar en la bitácora")
	}
	if f.mailCount("invitation", "otra@example.test") != 0 {
		t.Error("el enlace del superadministrador se entrega por consola, no por correo")
	}

	// Repetir el comando antes de aceptar genera un enlace nuevo y anula el anterior.
	second := f.createSuperadmin("otra@example.test", "Nombre Distinto")
	if !second.Reissued || second.UserID != first.UserID || second.Name != "Otra Admin" || second.Link == first.Link {
		t.Errorf("el segundo comando debía reenviar el enlace del mismo usuario: %+v", second)
	}
	if _, err := f.access.CheckLink(f.ctx, tokenOf(t, first.Link), auth.TokenInvitation); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("el primer enlace debía dejar de valer: %v", err)
	}
	if f.auditCount("superadmin.invitation_reissued", first.UserID) != 1 {
		t.Error("el reenvío debía quedar en la bitácora")
	}

	session := f.acceptInvitation(tokenOf(t, second.Link))
	identity := session.Session.Identity
	if !identity.IsSuperadmin || identity.ClientID != "" || !identity.MustEnableTwoFactor() {
		t.Errorf("la identidad del superadministrador nuevo no es la esperada: %+v", identity)
	}

	// Ya con contraseña, el comando no genera más enlaces.
	_, err := f.tryCreateSuperadmin("otra@example.test", "Otra Admin")
	expectConflict(t, err, "superadministrador ya activo")

	f.createClient("Familia Robles", "rosa@example.test")
	_, err = f.tryCreateSuperadmin("rosa@example.test", "Rosa Robles")
	expectConflict(t, err, "correo de un usuario normal")

	_, err = f.tryCreateSuperadmin("sin-arroba", "")
	expectFields(t, err, "email", "name")
	_, err = f.tryCreateSuperadmin("bien@example.test", strings.Repeat("a", platform.MaxNameLength+1))
	expectFields(t, err, "name")
}

// TestApplicationRoleCannotCreateSuperadmins comprueba que el alta de superadministradores
// solo funciona con la conexión del rol dueño: con la de la aplicación la base la rechaza.
func TestApplicationRoleCannotCreateSuperadmins(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	err := f.database.App.InPlatform(f.ctx, func(tx pgx.Tx) error {
		_, err := platform.CreateSuperadmin(f.ctx, tx, platform.SuperadminInput{
			Email:     "intruso@example.test",
			Name:      "Intruso",
			PublicURL: testPublicURL,
			Now:       f.clock.Now(),
		})
		return err
	})
	if err == nil {
		t.Fatal("el rol de la aplicación no debía poder crear superadministradores")
	}
	const superadmins = `
		SELECT count(*)
		FROM users
		WHERE is_superadmin`
	if f.count(superadmins) != 1 {
		t.Error("solo debía existir el superadministrador de la prueba")
	}
}

// TestCreateClientInvitesOwner comprueba el alta de un cliente con su titular: la invitación
// llega por correo, el titular define su contraseña y entra a su cliente.
func TestCreateClientInvitesOwner(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	client, err := f.platform.CreateClient(f.ctx, f.admin, platform.ClientInput{
		Name:       "  Familia   Robles ",
		OwnerName:  "Rosa Robles",
		OwnerEmail: " Rosa@Example.TEST ",
	})
	if err != nil {
		t.Fatalf("no se pudo crear el cliente: %v", err)
	}
	if client.Name != "Familia Robles" || client.Status != platform.ClientActive {
		t.Errorf("cliente inesperado: %+v", client)
	}
	if client.MaxExtraUsers != platform.DefaultMaxExtraUsers || client.Timezone != platform.DefaultTimezone || client.Require2FA {
		t.Errorf("los valores por omisión del cliente no son los esperados: %+v", client)
	}
	if client.OwnerEmail != "rosa@example.test" || client.OwnerName != "Rosa Robles" || client.OwnerStatus != auth.StatusInvited || client.UserCount != 1 {
		t.Errorf("el titular no quedó como invitado: %+v", client)
	}
	if f.auditCount("client.created", client.ID) != 1 || f.auditCount("user.invited", client.OwnerID) != 1 {
		t.Error("el alta del cliente y la invitación debían quedar en la bitácora")
	}
	if f.mailCount("invitation", "rosa@example.test") != 1 {
		t.Fatal("debía encolarse el correo de invitación del titular")
	}

	session := f.acceptInvitation(f.mailToken("invitation", "rosa@example.test"))
	identity := session.Session.Identity
	if identity.ClientID != client.ID || identity.ClientName != "Familia Robles" || !identity.IsClientOwner || identity.IsSuperadmin {
		t.Errorf("el titular no entró a su cliente: %+v", identity)
	}

	// Rechazos: nombre repetido (sin distinguir mayúsculas), correo ya registrado y datos inválidos.
	_, err = f.platform.CreateClient(f.ctx, f.admin, platform.ClientInput{Name: "FAMILIA ROBLES", OwnerName: "Otra", OwnerEmail: "otra@example.test"})
	expectFields(t, err, "name")
	_, err = f.platform.CreateClient(f.ctx, f.admin, platform.ClientInput{Name: "Familia Soto", OwnerName: "Rosa", OwnerEmail: "rosa@example.test"})
	expectFields(t, err, "owner_email")
	tooMany := platform.MaxExtraUsersLimit + 1
	_, err = f.platform.CreateClient(f.ctx, f.admin, platform.ClientInput{
		Name:          " ",
		OwnerName:     "",
		OwnerEmail:    "sin-arroba",
		MaxExtraUsers: &tooMany,
		Timezone:      "Marte/Olympus",
	})
	expectFields(t, err, "name", "owner_name", "owner_email", "max_extra_users", "timezone")
	const clients = `
		SELECT count(*)
		FROM clients`
	if f.count(clients) != 1 {
		t.Error("los intentos rechazados no debían crear clientes")
	}

	zero := 0
	custom, err := f.platform.CreateClient(f.ctx, f.admin, platform.ClientInput{
		Name:          "Familia Soto",
		OwnerName:     "Saúl Soto",
		OwnerEmail:    "saul@example.test",
		MaxExtraUsers: &zero,
		Timezone:      "America/Tijuana",
	})
	if err != nil || custom.MaxExtraUsers != 0 || custom.Timezone != "America/Tijuana" {
		t.Errorf("no se respetaron el límite y la zona horaria indicados: %+v (error: %v)", custom, err)
	}
}

// TestSuperadminBecomesOwnerOfOwnClient comprueba que el superadministrador puede dar de
// alta su propio cliente con su mismo correo: queda como titular con el mismo usuario.
func TestSuperadminBecomesOwnerOfOwnClient(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	client, err := f.platform.CreateClient(f.ctx, f.admin, platform.ClientInput{
		Name:       "Familia Admin",
		OwnerName:  "Nombre Que No Se Usa",
		OwnerEmail: adminEmail,
	})
	if err != nil {
		t.Fatalf("no se pudo crear el cliente propio: %v", err)
	}
	if client.OwnerID != f.admin.UserID || client.OwnerName != "Raíz Admin" || client.OwnerStatus != auth.StatusActive {
		t.Errorf("el superadministrador debía quedar como titular con su mismo usuario: %+v", client)
	}
	if f.mailCount("invitation", adminEmail) != 0 {
		t.Error("el superadministrador ya tiene contraseña: no necesita invitación")
	}
	const users = `
		SELECT count(*)
		FROM users
		WHERE email = $1`
	if f.count(users, adminEmail) != 1 {
		t.Error("no debía crearse un segundo usuario con el mismo correo")
	}

	identity := f.login(adminEmail).Session.Identity
	if !identity.IsSuperadmin || !identity.IsClientOwner || identity.ClientID != client.ID {
		t.Errorf("la identidad debía ser de superadministrador y titular a la vez: %+v", identity)
	}

	// Ya con cliente, su correo no puede ser titular de otro.
	_, err = f.platform.CreateClient(f.ctx, f.admin, platform.ClientInput{Name: "Otro Cliente", OwnerName: "Raíz", OwnerEmail: adminEmail})
	expectFields(t, err, "owner_email")
}

// TestUpdateClient comprueba los cambios a un cliente, sus validaciones y la bitácora.
func TestUpdateClient(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client := f.createClient("Familia Robles", "rosa@example.test")
	f.createClient("Familia Soto", "saul@example.test")

	name, limit, zone := "Familia Robles Garza", 5, "America/Mexico_City"
	updated, err := f.platform.UpdateClient(f.ctx, f.admin, client.ID, platform.ClientUpdate{Name: &name, MaxExtraUsers: &limit, Timezone: &zone})
	if err != nil {
		t.Fatalf("no se pudo actualizar el cliente: %v", err)
	}
	if updated.Name != name || updated.MaxExtraUsers != limit || updated.Timezone != zone {
		t.Errorf("el cliente no quedó con los cambios: %+v", updated)
	}
	const changes = `
		SELECT count(*)
		FROM audit_log
		WHERE action = 'client.updated'
		  AND entity_id = $1
		  AND before ->> 'name' = 'Familia Robles'
		  AND after ->> 'name' = 'Familia Robles Garza'
		  AND (before ->> 'max_extra_users')::int = 2
		  AND (after ->> 'max_extra_users')::int = 5`
	if f.count(changes, client.ID) != 1 {
		t.Error("la bitácora debía guardar el antes y el después de lo que cambió")
	}

	// Mandar los mismos valores no cambia nada ni deja registro.
	if _, err := f.platform.UpdateClient(f.ctx, f.admin, client.ID, platform.ClientUpdate{Name: &name, MaxExtraUsers: &limit}); err != nil {
		t.Fatalf("repetir los mismos valores no debía fallar: %v", err)
	}
	if f.auditCount("client.updated", client.ID) != 1 {
		t.Error("un cambio sin diferencias no debía quedar en la bitácora")
	}

	taken := "familia soto"
	_, err = f.platform.UpdateClient(f.ctx, f.admin, client.ID, platform.ClientUpdate{Name: &taken})
	expectFields(t, err, "name")
	negative, badZone := -1, "No/Existe"
	_, err = f.platform.UpdateClient(f.ctx, f.admin, client.ID, platform.ClientUpdate{MaxExtraUsers: &negative, Timezone: &badZone})
	expectFields(t, err, "max_extra_users", "timezone")

	// El límite no puede quedar por debajo de los usuarios adicionales que ya existen.
	const addUsers = `
		INSERT INTO users (
			client_id,
			email,
			name
		)
		VALUES
			($1, 'uno@example.test', 'Uno'),
			($1, 'dos@example.test', 'Dos'),
			($1, 'tres@example.test', 'Tres')`
	f.exec(addUsers, client.ID)
	two, three := 2, 3
	_, err = f.platform.UpdateClient(f.ctx, f.admin, client.ID, platform.ClientUpdate{MaxExtraUsers: &two})
	expectFields(t, err, "max_extra_users")
	if _, err := f.platform.UpdateClient(f.ctx, f.admin, client.ID, platform.ClientUpdate{MaxExtraUsers: &three}); err != nil {
		t.Errorf("el límite igual a los usuarios adicionales existentes debía aceptarse: %v", err)
	}

	if _, err := f.platform.UpdateClient(f.ctx, f.admin, "11111111-1111-1111-1111-111111111111", platform.ClientUpdate{Name: &name}); !errors.Is(err, platform.ErrNotFound) {
		t.Errorf("un cliente inexistente debía responder «no encontrado»: %v", err)
	}
}

// TestSuspendAndReactivateClient comprueba que suspender un cliente saca a sus usuarios y
// olvida sus dispositivos recordados, y que reactivarlo les devuelve el acceso, sin afectar a
// los superadministradores ni a otros clientes.
func TestSuspendAndReactivateClient(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client, ownerSession := f.activeClient("Familia Robles", "rosa@example.test")
	other, otherSession := f.activeClient("Familia Soto", "saul@example.test")

	// Un superadministrador que pertenece al cliente conserva su sesión.
	const attachAdmin = `
		UPDATE users
		SET client_id = $2
		WHERE id = $1`
	f.exec(attachAdmin, f.admin.UserID, client.ID)
	adminSession := f.login(adminEmail)

	// Cada quien tiene un dispositivo recordado.
	const trust = `
		INSERT INTO trusted_devices (
			user_id,
			token_hash,
			expires_at
		)
		VALUES ($1, $2, now() + interval '90 days')`
	f.exec(trust, client.OwnerID, []byte{1})
	f.exec(trust, f.admin.UserID, []byte{2})
	f.exec(trust, other.OwnerID, []byte{3})
	const trusted = `
		SELECT count(*)
		FROM trusted_devices
		WHERE user_id = $1`

	suspended, err := f.platform.SuspendClient(f.ctx, f.admin, client.ID)
	if err != nil || suspended.Status != platform.ClientSuspended {
		t.Fatalf("no se pudo suspender el cliente: %+v (error: %v)", suspended, err)
	}
	if f.sessionValid(ownerSession.Session.Token) {
		t.Error("la sesión del titular debía cerrarse al suspender su cliente")
	}
	if f.count(trusted, client.OwnerID) != 0 {
		t.Error("los dispositivos recordados de los usuarios del cliente debían olvidarse")
	}
	if f.count(trusted, f.admin.UserID) != 1 || f.count(trusted, other.OwnerID) != 1 {
		t.Error("los dispositivos del superadministrador y de otros clientes no debían tocarse")
	}
	if _, err := f.access.Login(f.ctx, "rosa@example.test", testPassword, f.request); !errors.Is(err, auth.ErrClientSuspended) {
		t.Errorf("el titular de un cliente suspendido no debía poder entrar: %v", err)
	}
	if !f.sessionValid(adminSession.Session.Token) {
		t.Error("el superadministrador debía conservar su sesión")
	}
	if !f.sessionValid(otherSession.Session.Token) {
		t.Error("los usuarios de otros clientes no debían verse afectados")
	}
	if f.auditCount("client.suspended", client.ID) != 1 {
		t.Error("la suspensión debía quedar en la bitácora")
	}

	_, err = f.platform.SuspendClient(f.ctx, f.admin, client.ID)
	expectConflict(t, err, "suspender dos veces")
	_, err = f.platform.ReactivateClient(f.ctx, f.admin, other.ID)
	expectConflict(t, err, "reactivar un cliente activo")

	reactivated, err := f.platform.ReactivateClient(f.ctx, f.admin, client.ID)
	if err != nil || reactivated.Status != platform.ClientActive {
		t.Fatalf("no se pudo reactivar el cliente: %+v (error: %v)", reactivated, err)
	}
	f.login("rosa@example.test")
	if f.sessionValid(ownerSession.Session.Token) {
		t.Error("reactivar el cliente no revive las sesiones que se cerraron")
	}
	if f.auditCount("client.reactivated", client.ID) != 1 {
		t.Error("la reactivación debía quedar en la bitácora")
	}

	for _, id := range []string{"11111111-1111-1111-1111-111111111111", "no-es-un-identificador"} {
		if _, err := f.platform.SuspendClient(f.ctx, f.admin, id); !errors.Is(err, platform.ErrNotFound) {
			t.Errorf("suspender %q debía responder «no encontrado»: %v", id, err)
		}
	}
}

// TestListClients comprueba el orden alfabético, la paginación, la búsqueda y el filtro de estado.
func TestListClients(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	names := []string{"Zapata", "álvarez", "Bravo", "castro", "Domínguez", "Estrada", "Fuentes"}
	ids := map[string]string{}
	for index, name := range names {
		client := f.createClient(name, fmt.Sprintf("titular%d@example.test", index))
		ids[name] = client.ID
	}
	if _, err := f.platform.SuspendClient(f.ctx, f.admin, ids["Bravo"]); err != nil {
		t.Fatal(err)
	}

	var listed []string
	cursor := ""
	pages := 0
	for {
		page, err := f.platform.ListClients(f.ctx, platform.ClientFilter{Limit: 3, Cursor: cursor})
		if err != nil {
			t.Fatalf("no se pudo listar: %v", err)
		}
		pages++
		for _, client := range page.Items {
			listed = append(listed, client.Name)
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
		if pages > len(names) {
			t.Fatal("la paginación no termina")
		}
	}
	if len(listed) != len(names) || pages != 3 {
		t.Fatalf("se listaron %d clientes en %d páginas: %v", len(listed), pages, listed)
	}
	seen := map[string]bool{}
	for _, name := range listed {
		if seen[name] {
			t.Errorf("el cliente %s salió dos veces", name)
		}
		seen[name] = true
	}
	// El orden no distingue mayúsculas: «Bravo» va antes que «castro».
	position := map[string]int{}
	for index, name := range listed {
		position[name] = index
	}
	if !(position["Bravo"] < position["castro"] && position["castro"] < position["Domínguez"] && position["Fuentes"] < position["Zapata"]) {
		t.Errorf("el orden alfabético no es el esperado: %v", listed)
	}

	search := func(filter platform.ClientFilter) []string {
		t.Helper()
		page, err := f.platform.ListClients(f.ctx, filter)
		if err != nil {
			t.Fatalf("no se pudo listar con %+v: %v", filter, err)
		}
		found := []string{}
		for _, client := range page.Items {
			found = append(found, client.Name)
		}
		return found
	}
	if found := search(platform.ClientFilter{Search: "titular3@"}); len(found) != 1 || found[0] != "castro" {
		t.Errorf("la búsqueda por correo del titular devolvió %v", found)
	}
	if found := search(platform.ClientFilter{Search: "ESTRA"}); len(found) != 1 || found[0] != "Estrada" {
		t.Errorf("la búsqueda por nombre devolvió %v", found)
	}
	if found := search(platform.ClientFilter{Search: "%"}); len(found) != 0 {
		t.Errorf("el comodín se busca como texto y devolvió %v", found)
	}
	if found := search(platform.ClientFilter{Status: platform.ClientSuspended}); len(found) != 1 || found[0] != "Bravo" {
		t.Errorf("el filtro de suspendidos devolvió %v", found)
	}
	if found := search(platform.ClientFilter{Status: platform.ClientActive}); len(found) != len(names)-1 {
		t.Errorf("el filtro de activos devolvió %v", found)
	}

	if _, err := f.platform.ListClients(f.ctx, platform.ClientFilter{Cursor: "###"}); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Errorf("un cursor inválido debía rechazarse: %v", err)
	}
}

// TestGetClientAndListUsers comprueba el detalle de un cliente y la lista de usuarios con
// sus filtros y con el estado de cada cuenta.
func TestGetClientAndListUsers(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client, _ := f.activeClient("Familia Robles", "rosa@example.test")
	f.createClient("Familia Soto", "saul@example.test")
	const addUser = `
		INSERT INTO users (
			client_id,
			email,
			name,
			status
		)
		VALUES ($1, 'ana@example.test', 'Ana Robles', 'disabled')`
	f.exec(addUser, client.ID)
	f.login("rosa@example.test")

	detail, err := f.platform.GetClient(f.ctx, client.ID)
	if err != nil {
		t.Fatalf("no se pudo leer el cliente: %v", err)
	}
	if detail.Client.UserCount != 2 || len(detail.Users) != 2 {
		t.Fatalf("el cliente debía traer a sus 2 usuarios: %+v", detail)
	}
	owner := detail.Users[0]
	if owner.Email != "rosa@example.test" || !owner.IsClientOwner || owner.Status != auth.StatusActive {
		t.Errorf("el titular debía ir primero: %+v", owner)
	}
	if owner.ActiveSessions != 2 || owner.LastLoginAt == nil || owner.Locked || owner.InvitationExpiresAt != nil {
		t.Errorf("el estado del titular no es el esperado: %+v", owner)
	}
	if _, err := f.platform.GetClient(f.ctx, "11111111-1111-1111-1111-111111111111"); !errors.Is(err, platform.ErrNotFound) {
		t.Errorf("un cliente inexistente debía responder «no encontrado»: %v", err)
	}

	emails := func(filter platform.UserFilter) []string {
		t.Helper()
		page, err := f.platform.ListUsers(f.ctx, filter)
		if err != nil {
			t.Fatalf("no se pudo listar con %+v: %v", filter, err)
		}
		found := []string{}
		for _, user := range page.Items {
			found = append(found, user.Email)
		}
		return found
	}
	all := emails(platform.UserFilter{})
	want := []string{"ana@example.test", "raiz@example.test", "rosa@example.test", "saul@example.test"}
	if strings.Join(all, ",") != strings.Join(want, ",") {
		t.Errorf("la lista completa debía ir por correo: %v", all)
	}
	if found := emails(platform.UserFilter{ClientID: client.ID}); len(found) != 2 {
		t.Errorf("el filtro por cliente devolvió %v", found)
	}
	if found := emails(platform.UserFilter{ClientID: "no-es-un-identificador"}); len(found) != 0 {
		t.Errorf("un cliente inválido no tiene usuarios: %v", found)
	}
	if found := emails(platform.UserFilter{Status: auth.StatusInvited}); len(found) != 1 || found[0] != "saul@example.test" {
		t.Errorf("el filtro de invitados devolvió %v", found)
	}
	if found := emails(platform.UserFilter{Search: "soto"}); len(found) != 1 || found[0] != "saul@example.test" {
		t.Errorf("la búsqueda por nombre del cliente devolvió %v", found)
	}
	if found := emails(platform.UserFilter{Search: "ROBLES", Status: auth.StatusDisabled}); len(found) != 1 || found[0] != "ana@example.test" {
		t.Errorf("búsqueda y estado juntos devolvieron %v", found)
	}

	// Paginación de dos en dos.
	first, err := f.platform.ListUsers(f.ctx, platform.UserFilter{Limit: 2})
	if err != nil || len(first.Items) != 2 || first.NextCursor == "" {
		t.Fatalf("la primera página debía traer 2 usuarios y continuación: %+v (error: %v)", first, err)
	}
	second, err := f.platform.ListUsers(f.ctx, platform.UserFilter{Limit: 2, Cursor: first.NextCursor})
	if err != nil || len(second.Items) != 2 || second.NextCursor != "" || second.Items[0].Email != "rosa@example.test" {
		t.Fatalf("la segunda página debía traer los 2 restantes: %+v (error: %v)", second, err)
	}

	// El invitado muestra hasta cuándo vale su enlace.
	invited := second.Items[1]
	if invited.Status != auth.StatusInvited || invited.InvitationExpiresAt == nil {
		t.Errorf("el usuario invitado debía mostrar el vencimiento de su invitación: %+v", invited)
	}
	if want := f.clock.Now().Add(auth.InvitationLifetime); invited.InvitationExpiresAt != nil && !invited.InvitationExpiresAt.Equal(want) {
		t.Errorf("la invitación vence en %v y debía vencer en %v", invited.InvitationExpiresAt, want)
	}
}

// TestDisableAndEnableUser comprueba que desactivar a un usuario lo saca de inmediato y que
// reactivarlo lo devuelve al estado que le corresponde.
func TestDisableAndEnableUser(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client, session := f.activeClient("Familia Robles", "rosa@example.test")
	invited := f.createClient("Familia Soto", "saul@example.test")
	oldInvitation := f.mailToken("invitation", "saul@example.test")

	disabled, err := f.platform.DisableUser(f.ctx, f.admin, client.OwnerID)
	if err != nil || disabled.Status != auth.StatusDisabled || disabled.ActiveSessions != 0 {
		t.Fatalf("no se pudo desactivar al usuario: %+v (error: %v)", disabled, err)
	}
	if f.sessionValid(session.Session.Token) {
		t.Error("la sesión del usuario desactivado debía cerrarse")
	}
	if _, err := f.access.Login(f.ctx, "rosa@example.test", testPassword, f.request); !errors.Is(err, auth.ErrAccountDisabled) {
		t.Errorf("un usuario desactivado no debía poder entrar: %v", err)
	}
	if f.auditCount("user.disabled", client.OwnerID) != 1 {
		t.Error("la desactivación debía quedar en la bitácora")
	}
	_, err = f.platform.DisableUser(f.ctx, f.admin, client.OwnerID)
	expectConflict(t, err, "desactivar dos veces")
	if _, err := f.platform.DisableUser(f.ctx, f.admin, f.admin.UserID); !errors.Is(err, platform.ErrSelf) {
		t.Errorf("un superadministrador no puede desactivarse a sí mismo: %v", err)
	}

	enabled, err := f.platform.EnableUser(f.ctx, f.admin, client.OwnerID)
	if err != nil || enabled.Status != auth.StatusActive {
		t.Fatalf("quien ya tenía contraseña vuelve a «activo»: %+v (error: %v)", enabled, err)
	}
	f.login("rosa@example.test")
	_, err = f.platform.EnableUser(f.ctx, f.admin, client.OwnerID)
	expectConflict(t, err, "reactivar a un usuario activo")

	// Desactivar a un invitado anula su enlace; al reactivarlo vuelve a «invitado».
	if _, err := f.platform.DisableUser(f.ctx, f.admin, invited.OwnerID); err != nil {
		t.Fatal(err)
	}
	back, err := f.platform.EnableUser(f.ctx, f.admin, invited.OwnerID)
	if err != nil || back.Status != auth.StatusInvited || back.InvitationExpiresAt != nil {
		t.Fatalf("quien no había aceptado vuelve a «invitado» y sin enlace vigente: %+v (error: %v)", back, err)
	}
	if _, err := f.access.CheckLink(f.ctx, oldInvitation, auth.TokenInvitation); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("el enlace anterior a la desactivación no debía servir: %v", err)
	}

	for _, id := range []string{"11111111-1111-1111-1111-111111111111", "no-es-un-identificador"} {
		if _, err := f.platform.DisableUser(f.ctx, f.admin, id); !errors.Is(err, platform.ErrNotFound) {
			t.Errorf("desactivar %q debía responder «no encontrado»: %v", id, err)
		}
	}
}

// TestRevokeUserSessions comprueba «cerrar sesiones»: salen todas las sesiones del usuario,
// se olvidan sus dispositivos recordados y se anula el enlace de restablecimiento que tuviera
// pendiente (si alguien más lo pidió, ya no le sirve).
func TestRevokeUserSessions(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client, first := f.activeClient("Familia Robles", "rosa@example.test")
	second := f.login("rosa@example.test")
	const trust = `
		INSERT INTO trusted_devices (
			user_id,
			token_hash,
			expires_at
		)
		VALUES ($1, '\x01', now() + interval '90 days')`
	f.exec(trust, client.OwnerID)
	// Alguien pidió antes un enlace para restablecer la contraseña de la cuenta.
	if err := f.access.RequestPasswordReset(f.ctx, "rosa@example.test", f.request); err != nil {
		t.Fatalf("no se pudo pedir el restablecimiento: %v", err)
	}
	resetToken := f.mailToken("password_reset", "rosa@example.test")

	user, err := f.platform.RevokeUserSessions(f.ctx, f.admin, client.OwnerID)
	if err != nil || user.ActiveSessions != 0 {
		t.Fatalf("no se pudieron cerrar las sesiones: %+v (error: %v)", user, err)
	}
	if f.sessionValid(first.Session.Token) || f.sessionValid(second.Session.Token) {
		t.Error("todas las sesiones del usuario debían cerrarse")
	}
	err = f.access.ResetPassword(f.ctx, resetToken, "otra-contraseña-larga-9", f.request)
	if !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("el enlace de restablecimiento pendiente debía anularse: %v", err)
	}
	const trusted = `
		SELECT count(*)
		FROM trusted_devices
		WHERE user_id = $1`
	if f.count(trusted, client.OwnerID) != 0 {
		t.Error("los dispositivos recordados debían olvidarse")
	}
	const recorded = `
		SELECT count(*)
		FROM audit_log
		WHERE action = 'user.sessions_revoked'
		  AND entity_id = $1
		  AND user_id = $2
		  AND (after ->> 'sessions_closed')::int = 2`
	if f.count(recorded, client.OwnerID, f.admin.UserID) != 1 {
		t.Error("la bitácora debía decir quién cerró las sesiones y cuántas")
	}
	f.login("rosa@example.test")
}

// TestResetUserTwoFactor comprueba que el superadministrador puede quitar la verificación en
// dos pasos de un usuario (no la propia), que queda en la bitácora y que se avisa por correo.
func TestResetUserTwoFactor(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client, session := f.activeClient("Familia Robles", "rosa@example.test")

	_, err := f.platform.ResetUserTwoFactor(f.ctx, f.admin, client.OwnerID)
	expectConflict(t, err, "usuario sin dos pasos")

	f.enableTwoFactor(session.Session.Identity)
	if !f.login("rosa@example.test").TwoFactorRequired {
		t.Fatal("con dos pasos activos debía pedirse el código")
	}

	user, err := f.platform.ResetUserTwoFactor(f.ctx, f.admin, client.OwnerID)
	if err != nil || user.TwoFactorEnabled || user.ActiveSessions != 0 {
		t.Fatalf("no se restableció la verificación en dos pasos: %+v (error: %v)", user, err)
	}
	if f.sessionValid(session.Session.Token) {
		t.Error("las sesiones del usuario debían cerrarse")
	}
	if f.login("rosa@example.test").TwoFactorRequired {
		t.Error("después del restablecimiento ya no debía pedirse el código")
	}
	if f.mailCount("two_factor_reset", "rosa@example.test") != 1 || f.auditCount("user.2fa_reset", client.OwnerID) != 1 {
		t.Error("el restablecimiento debía avisarse por correo y quedar en la bitácora")
	}
	const leftovers = `
		SELECT count(*)
		FROM user_recovery_codes
		WHERE user_id = $1`
	if f.count(leftovers, client.OwnerID) != 0 {
		t.Error("los códigos de recuperación debían borrarse")
	}

	// Sobre la propia cuenta solo se puede por consola.
	adminSession := f.login(adminEmail)
	f.enableTwoFactor(adminSession.Session.Identity)
	if _, err := f.platform.ResetUserTwoFactor(f.ctx, f.admin, f.admin.UserID); !errors.Is(err, platform.ErrSelf) {
		t.Errorf("un superadministrador no puede quitarse los dos pasos desde el panel: %v", err)
	}
	var reset platform.User
	err = f.database.Owner.InPlatform(f.ctx, func(tx pgx.Tx) error {
		var err error
		reset, err = platform.ResetTwoFactorByEmail(f.ctx, tx, f.mail, " RAIZ@example.test ", "pruebas", f.clock.Now())
		return err
	})
	if err != nil || reset.TwoFactorEnabled {
		t.Fatalf("el restablecimiento por consola debía funcionar: %+v (error: %v)", reset, err)
	}
	if f.sessionValid(adminSession.Session.Token) {
		t.Error("el restablecimiento por consola debía cerrar las sesiones")
	}
	if f.mailCount("two_factor_reset", adminEmail) != 1 {
		t.Error("el restablecimiento por consola también se avisa por correo")
	}
	err = f.database.Owner.InPlatform(f.ctx, func(tx pgx.Tx) error {
		_, err := platform.ResetTwoFactorByEmail(f.ctx, tx, f.mail, "nadie@example.test", "pruebas", f.clock.Now())
		return err
	})
	if !errors.Is(err, platform.ErrNotFound) {
		t.Errorf("un correo sin cuenta debía responder «no encontrado»: %v", err)
	}
}

// TestResendInvitation comprueba el reenvío de la invitación: enlace nuevo por correo y el
// anterior deja de valer.
func TestResendInvitation(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client := f.createClient("Familia Robles", "rosa@example.test")
	first := f.mailToken("invitation", "rosa@example.test")

	f.clock.Advance(auth.InvitationLifetime + time.Hour)
	expired, err := f.platform.GetClient(f.ctx, client.ID)
	if err != nil || expired.Users[0].InvitationExpiresAt != nil {
		t.Fatalf("una invitación vencida no debía mostrarse como vigente: %+v (error: %v)", expired.Users, err)
	}

	user, shown, err := f.platform.ResendInvitation(f.ctx, f.admin, client.OwnerID)
	if err != nil || user.InvitationExpiresAt == nil || shown != "" {
		t.Fatalf("no se pudo reenviar la invitación, o se mostró el enlace con servidor de correo: %+v %q (error: %v)", user, shown, err)
	}
	if f.mailCount("invitation", "rosa@example.test") != 2 || f.auditCount("user.invitation_resent", client.OwnerID) != 1 {
		t.Error("el reenvío debía encolar otro correo y quedar en la bitácora")
	}
	second := f.mailToken("invitation", "rosa@example.test")
	if second == first {
		t.Fatal("el reenvío debía generar un enlace distinto")
	}
	if _, err := f.access.CheckLink(f.ctx, first, auth.TokenInvitation); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("el enlace anterior debía dejar de valer: %v", err)
	}
	f.acceptInvitation(second)

	_, _, err = f.platform.ResendInvitation(f.ctx, f.admin, client.OwnerID)
	expectConflict(t, err, "invitación ya aceptada")
	if _, err := f.platform.DisableUser(f.ctx, f.admin, client.OwnerID); err != nil {
		t.Fatal(err)
	}
	_, _, err = f.platform.ResendInvitation(f.ctx, f.admin, client.OwnerID)
	expectConflict(t, err, "usuario desactivado")
}

// TestResendInvitationWithoutMailServer comprueba el reenvío sin servidor de correo (paso 4 del
// prompt de la etapa 4, D-049): el enlace nuevo se devuelve para copiarlo y no se encola nada;
// la invitación de la alta, que llevaba el enlace anterior, se anula en la cola; y en la
// bitácora queda que el enlace se mostró.
func TestResendInvitationWithoutMailServer(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.platform.WithoutMailServer()
	client := f.createClient("Familia Robles", "rosa@example.test")
	first := f.mailToken("invitation", "rosa@example.test")

	_, shown, err := f.platform.ResendInvitation(f.ctx, f.admin, client.OwnerID)
	if err != nil || shown == "" {
		t.Fatalf("sin servidor de correo debía devolverse el enlace: %q (error: %v)", shown, err)
	}
	const cancelled = `
		SELECT count(*)
		FROM email_outbox
		WHERE kind = 'invitation'
		  AND to_email = 'rosa@example.test'
		  AND status = 'failed'
		  AND error = 'Anulado: se generó otro enlace de invitación.'
		  AND subject_enc IS NULL`
	if f.mailCount("invitation", "rosa@example.test") != 1 || f.count(cancelled) != 1 {
		t.Error("no debía encolarse otra invitación, y la de la alta debía quedar anulada")
	}
	if f.auditCount("user.invitation_link_shown", client.OwnerID) != 1 || f.auditCount("user.invitation_resent", client.OwnerID) != 0 {
		t.Error("en la bitácora debía quedar que se mostró el enlace")
	}
	if _, err := f.access.CheckLink(f.ctx, first, auth.TokenInvitation); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("el enlace anterior debía dejar de valer: %v", err)
	}
	f.acceptInvitation(tokenOf(t, shown))
}

// TestUnlockUser comprueba que el superadministrador puede quitar un bloqueo por intentos
// fallidos antes de los 15 minutos, con su registro y su aviso.
func TestUnlockUser(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client, _ := f.activeClient("Familia Robles", "rosa@example.test")

	_, err := f.platform.UnlockUser(f.ctx, f.admin, client.OwnerID)
	expectConflict(t, err, "usuario sin bloqueo")

	var lockErr error
	for attempt := 0; attempt < auth.MaxFailedAttempts; attempt++ {
		_, lockErr = f.access.Login(f.ctx, "rosa@example.test", "contraseña-equivocada", f.request)
	}
	var locked *auth.LockedError
	if !errors.As(lockErr, &locked) {
		t.Fatalf("cinco fallos debían bloquear la cuenta: %v", lockErr)
	}
	listed, err := f.platform.GetClient(f.ctx, client.ID)
	if err != nil || !listed.Users[0].Locked || listed.Users[0].LockedUntil == nil {
		t.Fatalf("el panel debía mostrar la cuenta bloqueada: %+v (error: %v)", listed.Users, err)
	}

	user, err := f.platform.UnlockUser(f.ctx, f.admin, client.OwnerID)
	if err != nil || user.Locked || user.LockedUntil != nil {
		t.Fatalf("no se pudo desbloquear: %+v (error: %v)", user, err)
	}
	f.login("rosa@example.test")
	if f.mailCount("account_unlocked", "rosa@example.test") != 1 || f.auditCount("user.unlocked", client.OwnerID) != 1 {
		t.Error("el desbloqueo debía avisarse por correo y quedar en la bitácora")
	}

	// Un bloqueo que ya pasó no se muestra ni se puede «desbloquear».
	for attempt := 0; attempt < auth.MaxFailedAttempts; attempt++ {
		_, _ = f.access.Login(f.ctx, "rosa@example.test", "contraseña-equivocada", f.request)
	}
	f.clock.Advance(auth.LockDuration)
	_, err = f.platform.UnlockUser(f.ctx, f.admin, client.OwnerID)
	expectConflict(t, err, "bloqueo ya vencido")
}

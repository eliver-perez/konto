package spaces_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// enter intenta entrar a un espacio para una acción y devuelve el error del servicio de
// autorización. Con write pide una operación que modifica.
func (f *fixture) enter(who person, spaceID string, action spaces.Action, write bool) error {
	f.t.Helper()
	need := spaces.Need{Action: action, Write: write}
	return f.spaces.InSpace(f.ctx, f.as(who), spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		return nil
	})
}

// TestInSpaceFollowsThePermissionTable recorre la tabla de la sección 6.2 contra la base: cada
// usuario del escenario entra a cada espacio para cada acción, y el servicio de autorización
// contesta lo que la tabla dice para el rol que tiene ahí.
func TestInSpaceFollowsThePermissionTable(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	// Rol que cada quien tiene en cada espacio. Vacío es «sin rol».
	type seat struct {
		who   person
		space spaces.Space
		role  spaces.Role
	}
	seats := []seat{
		{h.rosa, h.casa, spaces.RoleOwner},
		{h.rosa, h.negocio, spaces.RoleOwner},
		{h.luis, h.casa, spaces.RoleEditor},
		{h.luis, h.negocio, spaces.RoleViewer},
		{h.carla, h.negocio, spaces.RoleOwner},
		{h.carla, h.casa, ""},
		{h.saul, h.casa, ""},
		{h.saul, h.negocio, ""},
		{h.rosa, h.ajeno, ""},
		{h.luis, h.ajeno, ""},
		{h.saul, h.ajeno, spaces.RoleOwner},
	}
	for _, seat := range seats {
		for _, row := range permissionTable {
			context := fmt.Sprintf("%s en %s (%s), «%s»", seat.who.email, seat.space.Name, seat.space.ID, row.name)
			err := f.enter(seat.who, seat.space.ID, row.action, false)
			switch {
			case seat.role == "":
				// Sin rol el espacio no existe para el usuario, sea cual sea la acción.
				expectIs(t, err, platform.ErrNotFound, context)
			case row.allowedBy(seat.role):
				if err != nil {
					t.Errorf("%s: debía permitirse y llegó: %v", context, err)
				}
			default:
				expectIs(t, err, spaces.ErrForbidden, context)
			}
		}
	}
}

// TestInSpaceGivesTheEffectiveRole comprueba que quien entra recibe su rol efectivo y los
// datos del espacio, y que un identificador que no existe o no es válido se contesta igual
// que un espacio ajeno.
func TestInSpaceGivesTheEffectiveRole(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	roles := []struct {
		who   person
		space spaces.Space
		want  spaces.Role
	}{
		{h.rosa, h.casa, spaces.RoleOwner},
		{h.luis, h.casa, spaces.RoleEditor},
		{h.luis, h.negocio, spaces.RoleViewer},
		{h.carla, h.negocio, spaces.RoleOwner},
	}
	for _, item := range roles {
		space, err := f.spaces.Get(f.ctx, f.as(item.who), item.space.ID)
		if err != nil {
			t.Fatalf("%s debía ver %s: %v", item.who.email, item.space.Name, err)
		}
		if space.Role != item.want || space.ID != item.space.ID || space.Name != item.space.Name {
			t.Errorf("%s en %s: se esperaba el rol %q y llegó %+v", item.who.email, item.space.Name, item.want, space)
		}
		if space.BaseCurrency != "MXN" || space.Timezone != platform.DefaultTimezone || space.ArchivedAt != nil {
			t.Errorf("el espacio no trae sus datos: %+v", space)
		}
	}

	for _, id := range []string{"", "casa", "00000000-0000-4000-8000-000000000000", h.casa.ID + "x"} {
		_, err := f.spaces.Get(f.ctx, f.as(h.rosa), id)
		expectIs(t, err, platform.ErrNotFound, fmt.Sprintf("el espacio %q", id))
	}
}

// TestInSpaceRunsWithTheUserScope comprueba que lo que corre dentro de InSpace lo hace con el
// alcance del propio usuario: la base solo le muestra los espacios donde tiene rol, aunque la
// consulta no ponga ninguna condición.
func TestInSpaceRunsWithTheUserScope(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	visible := func(who person, through spaces.Space) int {
		t.Helper()
		var total int
		need := spaces.Need{Action: spaces.ActionView}
		err := f.spaces.InSpace(f.ctx, f.as(who), through.ID, need, func(tx pgx.Tx, access spaces.Access) error {
			return tx.QueryRow(f.ctx, "SELECT count(*) FROM spaces").Scan(&total)
		})
		if err != nil {
			t.Fatalf("%s debía entrar a %s: %v", who.email, through.Name, err)
		}
		return total
	}
	if got := visible(h.rosa, h.casa); got != 2 {
		t.Errorf("la titular debía ver sus 2 espacios y ve %d", got)
	}
	if got := visible(h.luis, h.casa); got != 2 {
		t.Errorf("Luis debía ver los 2 espacios donde tiene rol y ve %d", got)
	}
	if got := visible(h.carla, h.negocio); got != 1 {
		t.Errorf("Carla debía ver solo «Negocio» y ve %d", got)
	}
	if got := visible(h.saul, h.ajeno); got != 1 {
		t.Errorf("el titular de otro cliente debía ver solo su espacio y ve %d", got)
	}
}

// TestArchivedSpace comprueba el archivado: para sus miembros el espacio deja de existir; su
// titular del cliente lo sigue viendo, pero nada se modifica en él hasta restaurarlo.
func TestArchivedSpace(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	if _, err := f.spaces.Archive(f.ctx, f.as(h.rosa), h.negocio.ID); err != nil {
		t.Fatalf("la titular debía poder archivar el espacio: %v", err)
	}

	for _, who := range []person{h.luis, h.carla} {
		expectIs(t, f.enter(who, h.negocio.ID, spaces.ActionView, false), platform.ErrNotFound, who.email+" en un espacio archivado")
	}
	if err := f.enter(h.rosa, h.negocio.ID, spaces.ActionViewAudit, false); err != nil {
		t.Errorf("la titular del cliente debía seguir consultando el espacio archivado: %v", err)
	}
	expectIs(t, f.enter(h.rosa, h.negocio.ID, spaces.ActionConfigure, true), spaces.ErrArchived, "modificar un espacio archivado")
	expectIs(t, f.spaces.Remember(f.ctx, f.as(h.rosa), h.negocio.ID), spaces.ErrArchived, "usar un espacio archivado")
	_, err := f.spaces.SetTimezone(f.ctx, f.as(h.rosa), h.negocio.ID, "America/Tijuana")
	expectIs(t, err, spaces.ErrArchived, "cambiar la zona horaria de un espacio archivado")
	_, err = f.spaces.CreatePerson(f.ctx, f.as(h.rosa), h.negocio.ID, spaces.PersonInput{Name: "Beto"})
	expectIs(t, err, spaces.ErrArchived, "crear una persona en un espacio archivado")
	_, err = f.spaces.SetMember(f.ctx, f.as(h.rosa), h.negocio.ID, h.luis.id, spaces.MemberInput{Role: "editor"})
	expectIs(t, err, spaces.ErrArchived, "cambiar un rol en un espacio archivado")
	expectIs(t, f.spaces.RemoveMember(f.ctx, f.as(h.rosa), h.negocio.ID, h.luis.id), spaces.ErrArchived, "quitar a un miembro de un espacio archivado")

	// Al restaurarlo, cada quien recupera el rol que tenía.
	if _, err := f.spaces.Restore(f.ctx, f.as(h.rosa), h.negocio.ID); err != nil {
		t.Fatalf("la titular debía poder restaurar el espacio: %v", err)
	}
	if space, err := f.spaces.Get(f.ctx, f.as(h.luis), h.negocio.ID); err != nil || space.Role != spaces.RoleViewer {
		t.Errorf("Luis debía recuperar su rol de Lector: %+v (error: %v)", space, err)
	}
	if space, err := f.spaces.Get(f.ctx, f.as(h.carla), h.negocio.ID); err != nil || space.Role != spaces.RoleOwner {
		t.Errorf("Carla debía recuperar su rol de Titular: %+v (error: %v)", space, err)
	}
}

// TestTwoFactorRequirementClosesTheSpaces comprueba la exigencia de dos pasos (sección 5.4):
// cuando el cliente la activa, quien no los tiene no entra a ningún espacio ni ve la lista
// hasta activarlos; quien ya los tiene sigue igual.
func TestTwoFactorRequirementClosesTheSpaces(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()
	f.enableTwoFactor(h.rosa)

	if _, err := f.platform.SetRequireTwoFactor(f.ctx, f.as(h.rosa), true); err != nil {
		t.Fatalf("la titular debía poder exigir los dos pasos: %v", err)
	}

	// Luis no los tiene: ninguna entrada, sea cual sea la acción.
	for _, row := range permissionTable {
		err := f.enter(h.luis, h.casa.ID, row.action, false)
		expectIs(t, err, spaces.ErrTwoFactorSetupRequired, "Luis sin dos pasos, «"+row.name+"»")
	}
	_, err := f.spaces.Mine(f.ctx, f.as(h.luis))
	expectIs(t, err, spaces.ErrTwoFactorSetupRequired, "la lista de espacios de Luis sin dos pasos")
	_, err = f.spaces.Members(f.ctx, f.as(h.carla), h.negocio.ID)
	expectIs(t, err, spaces.ErrTwoFactorSetupRequired, "los miembros de «Negocio» para Carla sin dos pasos")

	// La base tampoco se los muestra, aunque alguien se saltara la revisión de la aplicación.
	identity := f.as(h.luis).Identity
	var visible int
	err = f.database.App.InUser(f.ctx, identity.ClientID, identity.UserID, func(tx pgx.Tx) error {
		return tx.QueryRow(f.ctx, "SELECT count(*) FROM spaces").Scan(&visible)
	})
	if err != nil || visible != 0 {
		t.Errorf("la base no debía mostrarle espacios a Luis sin dos pasos: ve %d (error: %v)", visible, err)
	}

	// Rosa ya los tiene: sigue entrando.
	if err := f.enter(h.rosa, h.casa.ID, spaces.ActionConfigure, true); err != nil {
		t.Errorf("la titular con dos pasos debía seguir entrando: %v", err)
	}

	// En cuanto Luis los activa, recupera sus espacios con el mismo rol.
	f.enableTwoFactor(h.luis)
	overview, err := f.spaces.Mine(f.ctx, f.as(h.luis))
	if err != nil || len(overview.Spaces) != 2 {
		t.Fatalf("Luis con dos pasos debía recuperar sus 2 espacios: %+v (error: %v)", overview, err)
	}
	expectIs(t, f.enter(h.luis, h.casa.ID, spaces.ActionConfigure, false), spaces.ErrForbidden, "Luis con dos pasos sigue siendo Editor")

	// Si el cliente deja de exigirlos, Carla (que nunca los activó) vuelve a entrar.
	if _, err := f.platform.SetRequireTwoFactor(f.ctx, f.as(h.rosa), false); err != nil {
		t.Fatal(err)
	}
	if err := f.enter(h.carla, h.negocio.ID, spaces.ActionManageMembers, false); err != nil {
		t.Errorf("sin la exigencia, Carla debía volver a entrar: %v", err)
	}
}

// TestPendingTwoFactorSessionEntersNowhere comprueba que la sesión intermedia (contraseña
// correcta, falta el código) no entra a ningún espacio.
func TestPendingTwoFactorSessionEntersNowhere(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()
	f.enableTwoFactor(h.rosa)

	pending := f.login(h.rosa.email)
	if !pending.TwoFactorRequired {
		t.Fatal("con los dos pasos activos, el inicio de sesión debía quedar pendiente del código")
	}
	half := person{id: h.rosa.id, email: h.rosa.email, session: pending}
	expectIs(t, f.enter(half, h.casa.ID, spaces.ActionView, false), auth.ErrNotAuthenticated, "la sesión intermedia")
	_, err := f.spaces.Mine(f.ctx, f.as(half))
	expectIs(t, err, auth.ErrNotAuthenticated, "la lista de espacios con la sesión intermedia")
	_, err = f.spaces.All(f.ctx, f.as(half))
	expectIs(t, err, auth.ErrNotAuthenticated, "los espacios del cliente con la sesión intermedia")
}

// TestRevokedUserLosesTheSpaces comprueba que al revocar el acceso de un usuario sus roles
// dejan de servirle en el acto (sus sesiones se cierran), y que al restaurarlo los recupera
// sin que haya que volver a asignarlos.
func TestRevokedUserLosesTheSpaces(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	// Se guarda quién era Luis antes de revocarlo: es lo que tendría una petición en curso.
	stale := f.as(h.luis)
	if _, err := f.platform.RevokeClientUser(f.ctx, f.as(h.rosa), h.luis.id); err != nil {
		t.Fatalf("la titular debía poder revocar el acceso: %v", err)
	}
	if _, err := f.access.ResolveSession(f.ctx, h.luis.session.Session.Token, f.request); !errors.Is(err, auth.ErrNotAuthenticated) {
		t.Errorf("la sesión de Luis debía quedar cerrada al revocarlo: %v", err)
	}
	// Aun con la identidad de antes, la base ya no le reconoce ningún rol.
	need := spaces.Need{Action: spaces.ActionView}
	err := f.spaces.InSpace(f.ctx, stale, h.casa.ID, need, func(tx pgx.Tx, access spaces.Access) error {
		return nil
	})
	expectIs(t, err, platform.ErrNotFound, "un usuario revocado con una identidad vieja")

	// Sigue en la lista de miembros, marcado como revocado, para que el Titular decida.
	list, err := f.spaces.Members(f.ctx, f.as(h.rosa), h.casa.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Members) != 2 || list.Members[1].UserID != h.luis.id || list.Members[1].Status != auth.StatusDisabled || list.Members[1].Role != spaces.RoleEditor {
		t.Errorf("Luis debía seguir como miembro, con el acceso revocado: %+v", list.Members)
	}

	if _, err := f.platform.RestoreClientUser(f.ctx, f.as(h.rosa), h.luis.id); err != nil {
		t.Fatalf("la titular debía poder restaurar el acceso: %v", err)
	}
	back := person{id: h.luis.id, email: h.luis.email, session: f.login(h.luis.email)}
	overview, err := f.spaces.Mine(f.ctx, f.as(back))
	if err != nil || len(overview.Spaces) != 2 {
		t.Fatalf("Luis debía recuperar sus 2 espacios: %+v (error: %v)", overview, err)
	}
	if overview.Spaces[0].Name != "Casa" || overview.Spaces[0].Role != spaces.RoleEditor || overview.Spaces[1].Role != spaces.RoleViewer {
		t.Errorf("Luis debía recuperar los mismos roles: %+v", overview.Spaces)
	}
}

// TestMineListsOnlySpacesWithRole comprueba el selector de espacio: cada usuario recibe solo
// los espacios en uso donde tiene rol, y se recuerda el último que usó.
func TestMineListsOnlySpacesWithRole(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	names := func(overview spaces.Overview) string {
		text := ""
		for _, space := range overview.Spaces {
			text += space.Name + ":" + string(space.Role) + " "
		}
		return text
	}
	expectations := []struct {
		who  person
		want string
	}{
		{h.rosa, "Casa:owner Negocio:owner "},
		{h.luis, "Casa:editor Negocio:viewer "},
		{h.carla, "Negocio:owner "},
		{h.saul, "Casa:owner "},
	}
	for _, item := range expectations {
		overview, err := f.spaces.Mine(f.ctx, f.as(item.who))
		if err != nil {
			t.Fatalf("%s debía ver su lista de espacios: %v", item.who.email, err)
		}
		if got := names(overview); got != item.want {
			t.Errorf("%s debía ver «%s» y ve «%s»", item.who.email, item.want, got)
		}
		if overview.LastSpaceID != "" {
			t.Errorf("%s todavía no usa ningún espacio: %q", item.who.email, overview.LastSpaceID)
		}
	}

	// Un usuario del cliente sin rol en ningún espacio recibe la lista vacía, no un error.
	nobody := f.newClient("Familia Vega", "Vera Vega", "vera@example.test")
	guest := f.join(nobody, "Gil Vega", "gil@example.test")
	overview, err := f.spaces.Mine(f.ctx, f.as(guest))
	if err != nil || overview.Spaces == nil || len(overview.Spaces) != 0 {
		t.Errorf("un usuario sin espacios debía recibir la lista vacía: %+v (error: %v)", overview, err)
	}
	// Lo mismo el superadministrador sin cliente, una vez que tiene sus dos pasos.
	root := person{email: adminEmail, session: f.login(adminEmail)}
	_, err = f.spaces.Mine(f.ctx, f.as(root))
	expectIs(t, err, spaces.ErrTwoFactorSetupRequired, "el superadministrador sin dos pasos")
	f.enableTwoFactor(root)
	overview, err = f.spaces.Mine(f.ctx, f.as(root))
	if err != nil || len(overview.Spaces) != 0 {
		t.Errorf("el superadministrador sin cliente no tiene espacios: %+v (error: %v)", overview, err)
	}

	// Luis usa «Negocio»: se recuerda para él y para nadie más.
	if err := f.spaces.Remember(f.ctx, f.as(h.luis), h.negocio.ID); err != nil {
		t.Fatalf("Luis debía poder marcar el espacio que usa: %v", err)
	}
	overview, err = f.spaces.Mine(f.ctx, f.as(h.luis))
	if err != nil || overview.LastSpaceID != h.negocio.ID {
		t.Errorf("debía recordarse «Negocio» como el último espacio de Luis: %+v (error: %v)", overview, err)
	}
	overview, err = f.spaces.Mine(f.ctx, f.as(h.rosa))
	if err != nil || overview.LastSpaceID != "" {
		t.Errorf("el último espacio de Luis no es el de Rosa: %+v (error: %v)", overview, err)
	}
	// No se puede «usar» un espacio donde no se tiene rol.
	expectIs(t, f.spaces.Remember(f.ctx, f.as(h.carla), h.casa.ID), platform.ErrNotFound, "Carla marcando «Casa»")
	expectIs(t, f.spaces.Remember(f.ctx, f.as(h.luis), h.ajeno.ID), platform.ErrNotFound, "Luis marcando un espacio ajeno")

	// Si pierde el rol en el último espacio, deja de ofrecérsele.
	if err := f.spaces.RemoveMember(f.ctx, f.as(h.rosa), h.negocio.ID, h.luis.id); err != nil {
		t.Fatal(err)
	}
	overview, err = f.spaces.Mine(f.ctx, f.as(h.luis))
	if err != nil || overview.LastSpaceID != "" || names(overview) != "Casa:editor " {
		t.Errorf("sin rol en «Negocio», Luis solo debía ver «Casa» y sin último espacio: %+v (error: %v)", overview, err)
	}
	// Recordar el último espacio es una preferencia: no deja rastro en la bitácora.
	if got := f.count("SELECT count(*) FROM audit_log WHERE user_id = $1 AND space_id IS NOT NULL", h.luis.id); got != 0 {
		t.Errorf("elegir espacio no debía quedar en la bitácora: %d registros", got)
	}
}

// TestSetTimezone comprueba el cambio de zona horaria: lo hace el Titular del espacio (por
// rol o por ser titular del cliente), queda en la bitácora con el antes y el después, y
// repetir el mismo valor no registra nada.
func TestSetTimezone(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newHousehold()

	space, err := f.spaces.SetTimezone(f.ctx, f.as(h.carla), h.negocio.ID, "America/Tijuana")
	if err != nil || space.Timezone != "America/Tijuana" {
		t.Fatalf("Carla, Titular de «Negocio», debía poder cambiar la zona horaria: %+v (error: %v)", space, err)
	}
	before, after, actor := f.lastAudit(h.negocio, audit.ActionSpaceUpdated, h.negocio.ID)
	if before != `{"timezone": "America/Monterrey"}` || after != `{"timezone": "America/Tijuana"}` || actor != h.carla.id {
		t.Errorf("la bitácora debía guardar el antes y el después: %s → %s (por %s)", before, after, actor)
	}

	if _, err := f.spaces.SetTimezone(f.ctx, f.as(h.carla), h.negocio.ID, "America/Tijuana"); err != nil {
		t.Fatal(err)
	}
	if got := f.auditCount(h.negocio, audit.ActionSpaceUpdated, h.negocio.ID); got != 1 {
		t.Errorf("repetir la misma zona horaria no debía registrar otro cambio: %d", got)
	}

	_, err = f.spaces.SetTimezone(f.ctx, f.as(h.carla), h.negocio.ID, "Marte/Olympus")
	expectFields(t, err, "timezone")
	_, err = f.spaces.SetTimezone(f.ctx, f.as(h.luis), h.negocio.ID, "America/Cancun")
	expectIs(t, err, spaces.ErrForbidden, "un Lector cambiando la zona horaria")
	_, err = f.spaces.SetTimezone(f.ctx, f.as(h.luis), h.casa.ID, "America/Cancun")
	expectIs(t, err, spaces.ErrForbidden, "un Editor cambiando la zona horaria")
	_, err = f.spaces.SetTimezone(f.ctx, f.as(h.carla), h.casa.ID, "America/Cancun")
	expectIs(t, err, platform.ErrNotFound, "quien no tiene rol cambiando la zona horaria")
	_, err = f.spaces.SetTimezone(f.ctx, f.as(h.saul), h.casa.ID, "America/Cancun")
	expectIs(t, err, platform.ErrNotFound, "otro cliente cambiando la zona horaria")

	current, err := f.spaces.Get(f.ctx, f.as(h.rosa), h.casa.ID)
	if err != nil || current.Timezone != platform.DefaultTimezone {
		t.Errorf("«Casa» debía conservar su zona horaria: %+v (error: %v)", current, err)
	}
}

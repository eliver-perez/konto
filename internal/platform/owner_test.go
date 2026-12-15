package platform_test

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
)

// Pruebas de lo que el titular de un cliente hace sobre el suyo (sección 6.3): invitar hasta
// el límite, reenviar la invitación, revocar y restaurar el acceso y exigir los dos pasos.

// callerOf arma, con una sesión abierta, a quien hace una operación sobre su cliente. La
// identidad se vuelve a leer de la base, como hace la API en cada petición.
func (f *fixture) callerOf(session auth.LoginResult) platform.Caller {
	f.t.Helper()
	identity, err := f.access.ResolveSession(f.ctx, session.Session.Token, f.request)
	if err != nil {
		f.t.Fatalf("la sesión debía seguir abierta: %v", err)
	}
	return platform.Caller{Identity: identity, IP: netip.MustParseAddr("203.0.113.20")}
}

// invite invita a un usuario al cliente de quien llama.
func (f *fixture) invite(owner platform.Caller, name string, email string) platform.ClientUser {
	f.t.Helper()
	user, err := f.platform.InviteClientUser(f.ctx, owner, platform.ClientUserInput{Name: name, Email: email})
	if err != nil {
		f.t.Fatalf("no se pudo invitar a %s: %v", email, err)
	}
	return user
}

// joined invita a un usuario y hace que acepte su invitación. Devuelve al usuario y su sesión.
func (f *fixture) joined(owner platform.Caller, name string, email string) (platform.ClientUser, auth.LoginResult) {
	f.t.Helper()
	user := f.invite(owner, name, email)
	session := f.acceptInvitation(f.mailToken("invitation", email))
	return user, session
}

// TestOwnerSeesOwnClient comprueba la configuración del cliente: su titular ve el cliente con
// sus usuarios y cuántos cuentan para el límite; nadie más la ve.
func TestOwnerSeesOwnClient(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client, session := f.activeClient("Familia Robles", "rosa@example.test")
	owner := f.callerOf(session)
	_, luisSession := f.joined(owner, "Luis Robles", "luis@example.test")
	f.invite(owner, "Ana Robles", "ana@example.test")

	own, err := f.platform.OwnClient(f.ctx, owner)
	if err != nil {
		t.Fatalf("la titular debía ver su cliente: %v", err)
	}
	if own.ID != client.ID || own.Name != "Familia Robles" || own.RequireTwoFactor || own.MaxExtraUsers != 2 || own.ExtraUsers != 2 {
		t.Errorf("el cliente no es el esperado: %+v", own)
	}
	if len(own.Users) != 3 || !own.Users[0].IsClientOwner || own.Users[0].Email != "rosa@example.test" {
		t.Fatalf("se esperaban tres usuarios, con la titular primero: %+v", own.Users)
	}
	// Después de la titular van por nombre: Ana (invitada, con enlace vigente) y Luis (activo).
	ana, luis := own.Users[1], own.Users[2]
	if ana.Email != "ana@example.test" || ana.Status != auth.StatusInvited || ana.InvitationExpiresAt == nil {
		t.Errorf("Ana debía estar invitada y con su enlace vigente: %+v", ana)
	}
	if luis.Email != "luis@example.test" || luis.Status != auth.StatusActive || luis.InvitationExpiresAt != nil {
		t.Errorf("Luis debía estar activo y sin invitación pendiente: %+v", luis)
	}

	// Ni un usuario adicional, ni el titular de otro cliente, ni el superadministrador ven
	// esta configuración.
	_, otherSession := f.activeClient("Familia Soto", "saul@example.test")
	other, err := f.platform.OwnClient(f.ctx, f.callerOf(otherSession))
	if err != nil || other.Name != "Familia Soto" || len(other.Users) != 1 {
		t.Errorf("el titular de otro cliente debía ver solo el suyo: %+v (error: %v)", other, err)
	}
	// (El superadministrador siempre está obligado a los dos pasos: sin ellos no pasa de ahí.)
	rootSession := f.login(adminEmail)
	if _, err := f.platform.OwnClient(f.ctx, f.callerOf(rootSession)); !errors.Is(err, platform.ErrTwoFactorSetupRequired) {
		t.Errorf("el superadministrador sin dos pasos no debía pasar: %v", err)
	}
	f.enableTwoFactor(f.callerOf(rootSession).Identity)
	for name, caller := range map[string]platform.Caller{
		"un usuario adicional":              f.callerOf(luisSession),
		"el superadministrador sin cliente": f.callerOf(rootSession),
	} {
		if _, err := f.platform.OwnClient(f.ctx, caller); !errors.Is(err, platform.ErrNotClientOwner) {
			t.Errorf("%s no debía ver la configuración del cliente: %v", name, err)
		}
	}

	// Una invitación que ya venció no cuenta como pendiente: hay que reenviarla. (Con el
	// reloj adelantado las sesiones también vencieron: la titular vuelve a entrar.)
	f.clock.Advance(auth.InvitationLifetime + 1)
	own, err = f.platform.OwnClient(f.ctx, f.callerOf(f.login("rosa@example.test")))
	if err != nil {
		t.Fatal(err)
	}
	if own.Users[1].Email != "ana@example.test" || own.Users[1].InvitationExpiresAt != nil {
		t.Errorf("una invitación vencida no debía mostrarse como vigente: %+v", own.Users[1])
	}
}

// TestOwnerInvitesUsersUpToTheLimit comprueba el alta de usuarios por el titular: cada uno
// recibe su invitación y puede entrar, y al llegar al límite la siguiente se rechaza con un
// mensaje que dice qué hacer.
func TestOwnerInvitesUsersUpToTheLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client, session := f.activeClient("Familia Robles", "rosa@example.test")
	owner := f.callerOf(session)

	luis := f.invite(owner, "  Luis   Robles ", " LUIS@example.test ")
	if luis.Name != "Luis Robles" || luis.Email != "luis@example.test" || luis.Status != auth.StatusInvited || luis.IsClientOwner || luis.InvitationExpiresAt == nil {
		t.Fatalf("el usuario invitado no quedó como se esperaba: %+v", luis)
	}
	// La invitación llega por correo y sirve para entrar al cliente correcto, sin ser titular.
	accepted := f.acceptInvitation(f.mailToken("invitation", "luis@example.test"))
	identity := accepted.Session.Identity
	if identity.ClientID != client.ID || identity.IsClientOwner || identity.IsSuperadmin || identity.Email != "luis@example.test" {
		t.Errorf("el usuario invitado entró con una identidad inesperada: %+v", identity)
	}
	// Queda en la bitácora a nombre de la titular, con el correo invitado y sin el enlace.
	const recorded = `
		SELECT count(*)
		FROM audit_log
		WHERE action = 'user.invited'
		  AND entity_id = $1
		  AND user_id = $2
		  AND client_id = $3
		  AND space_id IS NULL
		  AND after ->> 'email' = 'luis@example.test'
		  AND host(ip) = '203.0.113.20'
		  AND after::text NOT LIKE '%token%'`
	if f.count(recorded, luis.ID, owner.Identity.UserID, client.ID) != 1 {
		t.Error("la invitación debía quedar en la bitácora a nombre de la titular")
	}

	f.invite(owner, "Ana Robles", "ana@example.test")

	// El tercero ya no cabe: el límite por omisión es de dos usuarios adicionales.
	_, err := f.platform.InviteClientUser(f.ctx, owner, platform.ClientUserInput{Name: "Beto Robles", Email: "beto@example.test"})
	var conflict *platform.ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(conflict.Message, "2 usuarios adicionales") || !strings.Contains(conflict.Message, "revoca el acceso") {
		t.Fatalf("la tercera invitación debía rechazarse con un mensaje claro: %v", err)
	}
	if f.count(`SELECT count(*) FROM users WHERE email = 'beto@example.test'`) != 0 || f.mailCount("invitation", "beto@example.test") != 0 {
		t.Error("una invitación rechazada no debía crear al usuario ni mandar correo")
	}

	// Con el cliente lleno ni siquiera se dice si un correo ya tiene cuenta: el motivo es el límite.
	_, err = f.platform.InviteClientUser(f.ctx, owner, platform.ClientUserInput{Name: "Repetido", Email: adminEmail})
	expectConflict(t, err, "invitar con el cliente lleno a un correo que ya tiene cuenta")

	// Cuando el superadministrador sube el límite, cabe uno más.
	limit := 4
	if _, err := f.platform.UpdateClient(f.ctx, f.admin, client.ID, platform.ClientUpdate{MaxExtraUsers: &limit}); err != nil {
		t.Fatal(err)
	}
	f.invite(owner, "Beto Robles", "beto@example.test")

	// Datos que no cumplen las reglas.
	_, err = f.platform.InviteClientUser(f.ctx, owner, platform.ClientUserInput{Name: "  ", Email: "sin-arroba"})
	expectFields(t, err, "name", "email")
	// Un correo que ya tiene cuenta, en este cliente o en otro, se rechaza sin decir de quién es.
	f.activeClient("Familia Soto", "saul@example.test")
	for _, taken := range []string{"luis@example.test", "saul@example.test", adminEmail} {
		_, err = f.platform.InviteClientUser(f.ctx, owner, platform.ClientUserInput{Name: "Repetido", Email: taken})
		expectFields(t, err, "email")
	}
	own, err := f.platform.OwnClient(f.ctx, owner)
	if err != nil || own.ExtraUsers != 3 || own.MaxExtraUsers != 4 {
		t.Errorf("los intentos rechazados no debían ocupar lugar: %+v (error: %v)", own, err)
	}

	// Solo el titular invita.
	_, err = f.platform.InviteClientUser(f.ctx, f.callerOf(accepted), platform.ClientUserInput{Name: "Carla", Email: "carla@example.test"})
	if !errors.Is(err, platform.ErrNotClientOwner) {
		t.Errorf("un usuario adicional no debía poder invitar: %v", err)
	}
}

// TestOwnerResendsInvitation comprueba el reenvío: el enlace nuevo sustituye al anterior y
// solo aplica a quien todavía no acepta.
func TestOwnerResendsInvitation(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, session := f.activeClient("Familia Robles", "rosa@example.test")
	owner := f.callerOf(session)
	luis := f.invite(owner, "Luis Robles", "luis@example.test")
	first := f.mailToken("invitation", "luis@example.test")

	f.clock.Advance(auth.InvitationLifetime + 1)
	resent, err := f.platform.ResendClientInvitation(f.ctx, owner, luis.ID)
	if err != nil || resent.InvitationExpiresAt == nil {
		t.Fatalf("no se pudo reenviar la invitación: %+v (error: %v)", resent, err)
	}
	second := f.mailToken("invitation", "luis@example.test")
	if second == first {
		t.Fatal("el reenvío debía traer un enlace nuevo")
	}
	if _, err := f.access.CheckLink(f.ctx, first, auth.TokenInvitation); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("el enlace anterior ya no debía servir: %v", err)
	}
	if f.auditCount("user.invitation_resent", luis.ID) != 1 {
		t.Error("el reenvío debía quedar en la bitácora")
	}
	f.acceptInvitation(second)

	_, err = f.platform.ResendClientInvitation(f.ctx, owner, luis.ID)
	expectConflict(t, err, "reenviar la invitación a quien ya la aceptó")

	// El usuario de otro cliente no existe para esta titular, ni un identificador inventado.
	other, otherSession := f.activeClient("Familia Soto", "saul@example.test")
	pending := f.invite(f.callerOf(otherSession), "Sara Soto", "sara@example.test")
	for _, id := range []string{pending.ID, other.OwnerID, "11111111-1111-1111-1111-111111111111", "no-es-un-identificador"} {
		if _, err := f.platform.ResendClientInvitation(f.ctx, owner, id); !errors.Is(err, platform.ErrNotFound) {
			t.Errorf("reenviar la invitación de %q debía responder «no encontrado»: %v", id, err)
		}
	}
	if f.mailCount("invitation", "sara@example.test") != 1 {
		t.Error("la titular de otro cliente no debía provocar correos a un usuario ajeno")
	}
}

// TestOwnerRevokesAndRestoresAccess comprueba el criterio de la etapa: revocar a un usuario
// cierra sus sesiones al instante. Y que restaurarle el acceso lo deja como estaba.
func TestOwnerRevokesAndRestoresAccess(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client, session := f.activeClient("Familia Robles", "rosa@example.test")
	owner := f.callerOf(session)
	luis, luisSession := f.joined(owner, "Luis Robles", "luis@example.test")
	second := f.login("luis@example.test")
	f.exec(`
		INSERT INTO trusted_devices (user_id, token_hash, expires_at)
		VALUES ($1, '\x0102', now() + interval '90 days')`, luis.ID)

	revoked, err := f.platform.RevokeClientUser(f.ctx, owner, luis.ID)
	if err != nil || revoked.Status != auth.StatusDisabled {
		t.Fatalf("no se pudo revocar el acceso: %+v (error: %v)", revoked, err)
	}
	for name, token := range map[string]string{"la primera": luisSession.Session.Token, "la segunda": second.Session.Token} {
		if f.sessionValid(token) {
			t.Errorf("%s sesión del usuario revocado debía cerrarse al instante", name)
		}
	}
	if _, err := f.access.Login(f.ctx, "luis@example.test", testPassword, f.request); !errors.Is(err, auth.ErrAccountDisabled) {
		t.Errorf("un usuario con el acceso revocado no debía poder entrar: %v", err)
	}
	if f.count(`SELECT count(*) FROM trusted_devices WHERE user_id = $1`, luis.ID) != 0 {
		t.Error("al revocar el acceso se olvidan los dispositivos recordados")
	}
	const recorded = `
		SELECT count(*)
		FROM audit_log
		WHERE action = 'user.access_revoked'
		  AND entity_id = $1
		  AND user_id = $2
		  AND before ->> 'status' = 'active'
		  AND after ->> 'status' = 'disabled'
		  AND (after ->> 'sessions_closed')::int = 2`
	if f.count(recorded, luis.ID, owner.Identity.UserID) != 1 {
		t.Error("la revocación debía quedar en la bitácora con las sesiones que cerró")
	}
	// Ya no cuenta para el límite.
	own, err := f.platform.OwnClient(f.ctx, owner)
	if err != nil || own.ExtraUsers != 0 {
		t.Errorf("un usuario revocado no cuenta para el límite: %+v (error: %v)", own, err)
	}

	_, err = f.platform.RevokeClientUser(f.ctx, owner, luis.ID)
	expectConflict(t, err, "revocar dos veces")
	if _, err := f.platform.RevokeClientUser(f.ctx, owner, owner.Identity.UserID); !errors.Is(err, platform.ErrSelf) {
		t.Errorf("la titular no puede revocarse a sí misma: %v", err)
	}
	other, otherSession := f.activeClient("Familia Soto", "saul@example.test")
	for _, id := range []string{other.OwnerID, "11111111-1111-1111-1111-111111111111", "no-es-un-identificador"} {
		if _, err := f.platform.RevokeClientUser(f.ctx, owner, id); !errors.Is(err, platform.ErrNotFound) {
			t.Errorf("revocar a %q debía responder «no encontrado»: %v", id, err)
		}
	}
	if !f.sessionValid(otherSession.Session.Token) {
		t.Error("la sesión del titular de otro cliente no debía tocarse")
	}
	// Un usuario adicional no revoca a nadie, ni a la titular.
	_, anaSession := f.joined(owner, "Ana Robles", "ana@example.test")
	if _, err := f.platform.RevokeClientUser(f.ctx, f.callerOf(anaSession), client.OwnerID); !errors.Is(err, platform.ErrNotClientOwner) {
		t.Errorf("un usuario adicional no debía poder revocar: %v", err)
	}
	if !f.sessionValid(session.Session.Token) {
		t.Error("la sesión de la titular debía seguir abierta")
	}

	// Restaurar: vuelve a «activo» con su misma contraseña y cuenta otra vez para el límite.
	restored, err := f.platform.RestoreClientUser(f.ctx, owner, luis.ID)
	if err != nil || restored.Status != auth.StatusActive {
		t.Fatalf("no se pudo restaurar el acceso: %+v (error: %v)", restored, err)
	}
	f.login("luis@example.test")
	if f.auditCount("user.access_restored", luis.ID) != 1 {
		t.Error("la restauración debía quedar en la bitácora")
	}
	_, err = f.platform.RestoreClientUser(f.ctx, owner, luis.ID)
	expectConflict(t, err, "restaurar a quien no está revocado")
}

// TestOwnerRestoreRespectsTheLimitAndReinvites comprueba que restaurar el acceso respeta el
// límite de usuarios y que a quien nunca aceptó su invitación se le manda una nueva.
func TestOwnerRestoreRespectsTheLimitAndReinvites(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, session := f.activeClient("Familia Robles", "rosa@example.test")
	owner := f.callerOf(session)

	// Luis nunca aceptó: se le revoca y su enlace deja de servir.
	luis := f.invite(owner, "Luis Robles", "luis@example.test")
	stale := f.mailToken("invitation", "luis@example.test")
	if _, err := f.platform.RevokeClientUser(f.ctx, owner, luis.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.access.CheckLink(f.ctx, stale, auth.TokenInvitation); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("el enlace de un usuario revocado no debía servir: %v", err)
	}

	// Con su lugar libre entran otros dos: el cliente queda lleno.
	f.invite(owner, "Ana Robles", "ana@example.test")
	beto := f.invite(owner, "Beto Robles", "beto@example.test")
	_, err := f.platform.RestoreClientUser(f.ctx, owner, luis.ID)
	var conflict *platform.ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(conflict.Message, "2 usuarios adicionales") {
		t.Fatalf("restaurar con el cliente lleno debía rechazarse por el límite: %v", err)
	}

	// Al liberar un lugar, Luis vuelve a «invitado» y recibe una invitación nueva.
	if _, err := f.platform.RevokeClientUser(f.ctx, owner, beto.ID); err != nil {
		t.Fatal(err)
	}
	restored, err := f.platform.RestoreClientUser(f.ctx, owner, luis.ID)
	if err != nil || restored.Status != auth.StatusInvited || restored.InvitationExpiresAt == nil {
		t.Fatalf("quien no había aceptado vuelve a «invitado» con un enlace nuevo: %+v (error: %v)", restored, err)
	}
	fresh := f.mailToken("invitation", "luis@example.test")
	if fresh == stale {
		t.Fatal("la restauración debía mandar un enlace nuevo")
	}
	f.acceptInvitation(fresh)
}

// TestOwnerCannotRevokeASuperadmin comprueba que la cuenta de un superadministrador que es
// usuario de un cliente no la administra el titular de ese cliente.
func TestOwnerCannotRevokeASuperadmin(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, session := f.activeClient("Familia Robles", "rosa@example.test")
	owner := f.callerOf(session)
	luis, luisSession := f.joined(owner, "Luis Robles", "luis@example.test")
	f.exec(`
		UPDATE users
		SET is_superadmin = true
		WHERE id = $1`, luis.ID)

	_, err := f.platform.RevokeClientUser(f.ctx, owner, luis.ID)
	var conflict *platform.ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(conflict.Message, "la administra Konto") {
		t.Fatalf("revocar a un superadministrador debía rechazarse con su motivo: %v", err)
	}
	if !f.sessionValid(luisSession.Session.Token) {
		t.Error("la sesión del superadministrador no debía cerrarse")
	}
}

// TestOwnerRequiresTwoFactor comprueba la exigencia de dos pasos: solo la activa una titular
// que ya los tiene (D-036) y, al activarla, los usuarios del cliente que no los tengan quedan
// obligados a activarlos.
func TestOwnerRequiresTwoFactor(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client, session := f.activeClient("Familia Robles", "rosa@example.test")
	owner := f.callerOf(session)
	_, luisSession := f.joined(owner, "Luis Robles", "luis@example.test")
	_, otherSession := f.activeClient("Familia Soto", "saul@example.test")

	// Sin sus propios dos pasos, la titular no puede exigirlos: ni con el servicio ni llamando
	// directamente a la función de la base.
	_, err := f.platform.SetRequireTwoFactor(f.ctx, owner, true)
	expectConflict(t, err, "exigir los dos pasos sin tenerlos")
	if !strings.Contains(err.Error(), "Mi cuenta") {
		t.Errorf("el rechazo debía decir dónde activarlos: %v", err)
	}
	err = f.database.App.InUser(f.ctx, client.ID, owner.Identity.UserID, func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, `SELECT konto_owner_set_require_2fa(true)`)
		return err
	})
	if code := db.ErrorCode(err); code != "KT005" {
		t.Errorf("la base debía rechazar la exigencia de una titular sin dos pasos con KT005, y llegó %q (%v)", code, err)
	}
	own, err := f.platform.OwnClient(f.ctx, owner)
	if err != nil || own.RequireTwoFactor || f.auditCount("client.updated", client.ID) != 0 {
		t.Fatalf("el rechazo no debía cambiar nada: %+v (error: %v)", own, err)
	}
	// Quitarla (aunque no esté puesta) no exige nada.
	if _, err := f.platform.SetRequireTwoFactor(f.ctx, owner, false); err != nil {
		t.Errorf("dejar la exigencia apagada siempre se puede: %v", err)
	}

	f.enableTwoFactor(owner.Identity)
	owner = f.callerOf(session)
	if f.callerOf(luisSession).Identity.MustEnableTwoFactor() {
		t.Fatal("sin la exigencia, nadie está obligado a activar los dos pasos")
	}
	own, err = f.platform.SetRequireTwoFactor(f.ctx, owner, true)
	if err != nil || !own.RequireTwoFactor {
		t.Fatalf("con sus dos pasos activos, la titular debía poder exigirlos: %+v (error: %v)", own, err)
	}
	// La obligación aplica desde la siguiente petición de cada sesión ya abierta.
	if !f.callerOf(luisSession).Identity.MustEnableTwoFactor() {
		t.Error("con la exigencia activa, un usuario sin dos pasos debía quedar obligado a activarlos")
	}
	if f.callerOf(session).Identity.MustEnableTwoFactor() {
		t.Error("la titular ya los tiene: no debía quedar nada pendiente para ella")
	}
	if f.callerOf(otherSession).Identity.MustEnableTwoFactor() {
		t.Error("la exigencia de un cliente no debía alcanzar a otro")
	}
	// Quien los activa deja de estar obligado.
	f.enableTwoFactor(f.callerOf(luisSession).Identity)
	if f.callerOf(luisSession).Identity.MustEnableTwoFactor() {
		t.Error("con los dos pasos activos ya no hay nada pendiente")
	}
	own, err = f.platform.OwnClient(f.ctx, owner)
	if err != nil || !own.Users[1].TwoFactorEnabled || !own.Users[0].TwoFactorEnabled {
		t.Errorf("la titular debía ver quién tiene activos los dos pasos: %+v (error: %v)", own.Users, err)
	}

	const recorded = `
		SELECT count(*)
		FROM audit_log
		WHERE action = 'client.updated'
		  AND entity_id = $1
		  AND user_id = $2
		  AND before = '{"require_2fa": false}'
		  AND after = '{"require_2fa": true}'`
	if f.count(recorded, client.ID, owner.Identity.UserID) != 1 {
		t.Error("la exigencia debía quedar en la bitácora con su antes y su después")
	}
	// Repetir lo mismo no cambia nada ni deja otro registro.
	if _, err := f.platform.SetRequireTwoFactor(f.ctx, owner, true); err != nil {
		t.Fatal(err)
	}
	if f.auditCount("client.updated", client.ID) != 1 {
		t.Error("exigir los dos pasos cuando ya se exigían no debía dejar otro registro")
	}

	if _, err := f.platform.SetRequireTwoFactor(f.ctx, f.callerOf(luisSession), false); !errors.Is(err, platform.ErrNotClientOwner) {
		t.Errorf("un usuario adicional no debía poder quitar la exigencia: %v", err)
	}

	// Si después el administrador de Konto le quita los dos pasos a la titular (perdió su
	// teléfono), la exigencia la alcanza como a los demás: mientras no los active de nuevo no
	// administra su cliente, ni siquiera para quitar la exigencia.
	if _, err := f.platform.ResetUserTwoFactor(f.ctx, f.admin, owner.Identity.UserID); err != nil {
		t.Fatal(err)
	}
	session = f.login("rosa@example.test")
	obliged := f.callerOf(session)
	if !obliged.Identity.MustEnableTwoFactor() {
		t.Fatal("sin sus dos pasos y con la exigencia activa, la titular debía quedar obligada")
	}
	if _, err := f.platform.OwnClient(f.ctx, obliged); !errors.Is(err, platform.ErrTwoFactorSetupRequired) {
		t.Errorf("la titular sin dos pasos no debía ver la configuración del cliente: %v", err)
	}
	if _, err := f.platform.SetRequireTwoFactor(f.ctx, obliged, false); !errors.Is(err, platform.ErrTwoFactorSetupRequired) {
		t.Errorf("la titular sin dos pasos no debía poder quitar la exigencia: %v", err)
	}
	if _, err := f.platform.InviteClientUser(f.ctx, obliged, platform.ClientUserInput{Name: "Ana Robles", Email: "ana@example.test"}); !errors.Is(err, platform.ErrTwoFactorSetupRequired) {
		t.Errorf("la titular sin dos pasos no debía poder invitar: %v", err)
	}
	// La sesión intermedia (contraseña correcta, falta el código) tampoco administra nada.
	f.enableTwoFactor(obliged.Identity)
	pending := f.login("rosa@example.test")
	if !pending.TwoFactorRequired {
		t.Fatal("con los dos pasos activos, el inicio de sesión debía quedar pendiente del código")
	}
	if _, err := f.platform.OwnClient(f.ctx, f.callerOf(pending)); !errors.Is(err, auth.ErrNotAuthenticated) {
		t.Errorf("la sesión intermedia no debía ver la configuración del cliente: %v", err)
	}

	// Ya con sus dos pasos, la titular quita la exigencia.
	own, err = f.platform.SetRequireTwoFactor(f.ctx, f.callerOf(session), false)
	if err != nil || own.RequireTwoFactor {
		t.Fatalf("no se pudo quitar la exigencia: %+v (error: %v)", own, err)
	}
	if f.callerOf(luisSession).Identity.TwoFactorRequired {
		t.Error("sin la exigencia, los usuarios ya no están obligados")
	}
}

// expectPlatformDecision comprueba que una operación del titular se rechazó porque al usuario
// lo desactivó el superadministrador en el panel.
func expectPlatformDecision(t *testing.T, err error, context string) {
	t.Helper()
	var conflict *platform.ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(conflict.Message, "administrador de Konto") {
		t.Errorf("%s: debía rechazarse porque lo desactivó la plataforma, y llegó: %v", context, err)
	}
}

// findOwnClientUser busca a un usuario en la configuración del cliente, como la ve su titular.
func (f *fixture) findOwnClientUser(owner platform.Caller, id string) platform.ClientUser {
	f.t.Helper()
	client, err := f.platform.OwnClient(f.ctx, owner)
	if err != nil {
		f.t.Fatalf("la titular debía ver su cliente: %v", err)
	}
	for _, user := range client.Users {
		if user.ID == id {
			return user
		}
	}
	f.t.Fatalf("el usuario %s no aparece en su cliente", id)
	return platform.ClientUser{}
}

// TestOwnerCannotUndoWhatThePlatformDisabled comprueba que el titular solo deshace lo que él
// hizo: a quien desactivó el superadministrador en el panel no le restaura el acceso, ni le
// reenvía la invitación, ni se lo revoca otra vez. Si el panel desactiva a quien el titular
// ya había revocado, desde ese momento también decide la plataforma.
func TestOwnerCannotUndoWhatThePlatformDisabled(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, session := f.activeClient("Familia Robles", "rosa@example.test")
	owner := f.callerOf(session)
	luis, _ := f.joined(owner, "Luis Robles", "luis@example.test")
	eva := f.invite(owner, "Eva Robles", "eva@example.test")

	// El panel desactiva a Luis (activo) y a Eva (invitada).
	for _, id := range []string{luis.ID, eva.ID} {
		if _, err := f.platform.DisableUser(f.ctx, f.admin, id); err != nil {
			t.Fatal(err)
		}
	}
	if seen := f.findOwnClientUser(owner, luis.ID); seen.Status != auth.StatusDisabled || seen.RevokedByOwner {
		t.Errorf("la titular debía ver a Luis desactivado y no revocado por ella: %+v", seen)
	}
	_, err := f.platform.RestoreClientUser(f.ctx, owner, luis.ID)
	expectPlatformDecision(t, err, "restaurar a quien desactivó el panel")
	_, err = f.platform.RevokeClientUser(f.ctx, owner, luis.ID)
	expectPlatformDecision(t, err, "revocar a quien desactivó el panel")
	_, err = f.platform.RestoreClientUser(f.ctx, owner, eva.ID)
	expectPlatformDecision(t, err, "restaurar a una invitada que desactivó el panel")
	_, err = f.platform.ResendClientInvitation(f.ctx, owner, eva.ID)
	expectPlatformDecision(t, err, "reenviar la invitación a quien desactivó el panel")
	if _, err := f.access.Login(f.ctx, "luis@example.test", testPassword, f.request); !errors.Is(err, auth.ErrAccountDisabled) {
		t.Errorf("Luis debía seguir sin poder entrar: %v", err)
	}

	// El panel lo reactiva.
	back, err := f.platform.EnableUser(f.ctx, f.admin, luis.ID)
	if err != nil || back.Status != auth.StatusActive {
		t.Fatalf("el panel debía poder reactivarlo: %+v (error: %v)", back, err)
	}

	// La titular le revoca el acceso y el panel lo desactiva encima: la marca de la titular
	// se quita, queda en la bitácora y ella ya no puede restaurarlo.
	revoked, err := f.platform.RevokeClientUser(f.ctx, owner, luis.ID)
	if err != nil || !revoked.RevokedByOwner {
		t.Fatalf("revocar debía dejar la marca de la titular: %+v (error: %v)", revoked, err)
	}
	taken, err := f.platform.DisableUser(f.ctx, f.admin, luis.ID)
	if err != nil || taken.Status != auth.StatusDisabled || taken.RevokedByOwner {
		t.Fatalf("el panel debía poder desactivar a quien la titular había revocado: %+v (error: %v)", taken, err)
	}
	const takeover = `
		SELECT count(*)
		FROM audit_log
		WHERE action = 'user.disabled'
		  AND entity_id = $1
		  AND before ->> 'revoked_by_owner' = 'true'
		  AND after ->> 'revoked_by_owner' = 'false'`
	if got := f.count(takeover, luis.ID); got != 1 {
		t.Errorf("la bitácora debía decir que el panel quitó la marca de la titular: %d registro(s)", got)
	}
	_, err = f.platform.RestoreClientUser(f.ctx, owner, luis.ID)
	expectPlatformDecision(t, err, "restaurar a quien el panel desactivó después de la titular")
	_, err = f.platform.DisableUser(f.ctx, f.admin, luis.ID)
	expectConflict(t, err, "desactivar otra vez a quien ya desactivó el panel")
}

// TestEnableUserRespectsTheClientLimit comprueba que el panel, al reactivar a un usuario
// adicional, respeta el límite de su cliente igual que el titular al restaurar: el límite vale
// por cualquier camino. El titular del cliente no cuenta.
func TestEnableUserRespectsTheClientLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client, session := f.activeClient("Familia Robles", "rosa@example.test")
	owner := f.callerOf(session)
	luis, _ := f.joined(owner, "Luis Robles", "luis@example.test")
	if _, err := f.platform.RevokeClientUser(f.ctx, owner, luis.ID); err != nil {
		t.Fatal(err)
	}
	f.invite(owner, "Ana Robles", "ana@example.test")
	f.invite(owner, "Beto Robles", "beto@example.test")

	_, err := f.platform.EnableUser(f.ctx, f.admin, luis.ID)
	var conflict *platform.ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(conflict.Message, "2 de 2") {
		t.Fatalf("reactivar con el cliente lleno debía rechazarse por el límite: %v", err)
	}
	if got := f.count(`SELECT count(*) FROM users WHERE id = $1 AND status = 'disabled' AND revoked_by_owner`, luis.ID); got != 1 {
		t.Error("el rechazo no debía cambiar nada del usuario")
	}

	// El titular no cuenta para el límite.
	if _, err := f.platform.DisableUser(f.ctx, f.admin, client.OwnerID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.platform.EnableUser(f.ctx, f.admin, client.OwnerID); err != nil {
		t.Errorf("reactivar al titular no debía chocar con el límite: %v", err)
	}

	// Con un lugar más, sí cabe.
	f.exec(`UPDATE clients SET max_extra_users = 3 WHERE id = $1`, client.ID)
	back, err := f.platform.EnableUser(f.ctx, f.admin, luis.ID)
	if err != nil || back.Status != auth.StatusActive || back.RevokedByOwner {
		t.Fatalf("con lugar libre debía reactivarse y quedar sin la marca de la titular: %+v (error: %v)", back, err)
	}
}

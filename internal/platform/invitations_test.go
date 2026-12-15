package platform_test

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
)

// Pruebas de los ajustes de la etapa 3 a las invitaciones del titular (D-036): cancelar una
// invitación pendiente y el tope de invitaciones al día.

// TestOwnerCancelsInvitation comprueba que cancelar una invitación pendiente borra la cuenta
// invitada: el enlace deja de servir, el lugar se libera, el correo queda libre para el mismo
// cliente o para otro, y lo que apuntaba a la cuenta se resuelve sin perder nada.
func TestOwnerCancelsInvitation(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	client, session := f.activeClient("Familia Robles", "rosa@example.test")
	owner := f.callerOf(session)
	_, otherSession := f.activeClient("Familia Soto", "saul@example.test")
	otherOwner := f.callerOf(otherSession)

	ana := f.invite(owner, "Ana Robles", "ana@example.test")
	luis, luisSession := f.joined(owner, "Luis Robles", "luis@example.test")
	token := f.mailToken("invitation", "ana@example.test")
	if _, err := f.platform.InviteClientUser(f.ctx, owner, platform.ClientUserInput{Name: "Eva Robles", Email: "eva@example.test"}); err == nil {
		t.Fatal("con el límite lleno (2 de 2) no debía poder invitar a nadie más")
	}

	// Lo que puede apuntar a una cuenta invitada: un rol y una persona en un espacio, y un
	// intento de acceso con su correo, que queda en la bitácora a su nombre.
	spaceID := db.NewID()
	f.exec(`INSERT INTO spaces (id, client_id, name) VALUES ($1, $2, 'Casa')`, spaceID, client.ID)
	f.exec(`INSERT INTO space_members (space_id, user_id, client_id, role) VALUES ($1, $2, $3, 'editor')`, spaceID, ana.ID, client.ID)
	personID := db.NewID()
	f.exec(`INSERT INTO people (id, client_id, space_id, name, user_id, color) VALUES ($1, $2, $3, 'Ana', $4, 'blue')`, personID, client.ID, spaceID, ana.ID)
	if _, err := f.access.Login(f.ctx, "ana@example.test", "no-es-su-contraseña", f.request); err == nil {
		t.Fatal("una cuenta invitada no tiene contraseña con la cual entrar")
	}
	if f.count(`SELECT count(*) FROM audit_log WHERE user_id = $1`, ana.ID) == 0 {
		t.Fatal("el intento de acceso debía quedar en la bitácora a nombre de la cuenta invitada")
	}

	// Nadie más que la titular cancela, y solo invitaciones pendientes de su cliente.
	if err := f.platform.CancelClientInvitation(f.ctx, f.callerOf(luisSession), ana.ID); !errors.Is(err, platform.ErrNotClientOwner) {
		t.Errorf("un usuario adicional no debía poder cancelar invitaciones: %v", err)
	}
	if err := f.platform.CancelClientInvitation(f.ctx, otherOwner, ana.ID); !errors.Is(err, platform.ErrNotFound) {
		t.Errorf("el titular de otro cliente no debía encontrar la invitación: %v", err)
	}
	expectConflict(t, f.platform.CancelClientInvitation(f.ctx, owner, luis.ID), "cancelar a quien ya aceptó")
	expectConflict(t, f.platform.CancelClientInvitation(f.ctx, owner, owner.Identity.UserID), "cancelar a la titular")
	if err := f.platform.CancelClientInvitation(f.ctx, owner, db.NewID()); !errors.Is(err, platform.ErrNotFound) {
		t.Errorf("una cuenta que no existe debía responder no encontrado: %v", err)
	}
	// La base tampoco cancela a quien ya aceptó, aunque se le llame directamente.
	err := f.database.App.InUser(f.ctx, client.ID, owner.Identity.UserID, func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, `SELECT konto_owner_cancel_invitation($1)`, luis.ID)
		return err
	})
	if code := db.ErrorCode(err); code != "KT003" {
		t.Errorf("la base debía rechazar con KT003 cancelar a quien ya aceptó, y llegó %q (%v)", code, err)
	}

	if err := f.platform.CancelClientInvitation(f.ctx, owner, ana.ID); err != nil {
		t.Fatalf("la titular debía poder cancelar la invitación pendiente: %v", err)
	}
	if f.count(`SELECT count(*) FROM users WHERE id = $1`, ana.ID) != 0 {
		t.Error("la cuenta invitada debía dejar de existir")
	}
	if _, err := f.access.AcceptInvitation(f.ctx, token, testPassword, f.request); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("el enlace de una invitación cancelada no debía servir: %v", err)
	}
	if f.count(`SELECT count(*) FROM space_members WHERE user_id = $1`, ana.ID) != 0 {
		t.Error("sus roles en los espacios debían quitarse")
	}
	if f.count(`SELECT count(*) FROM people WHERE id = $1 AND user_id IS NULL AND archived_at IS NULL`, personID) != 1 {
		t.Error("su persona debía conservarse, sin usuario ligado")
	}
	if f.count(`SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'auth.login_failed' AND user_id IS NULL`, ana.ID) == 0 {
		t.Error("el intento de acceso debía conservarse en la bitácora, sin usuario")
	}
	const recorded = `
		SELECT count(*)
		FROM audit_log
		WHERE action = 'user.invitation_cancelled'
		  AND entity_id = $1
		  AND user_id = $2
		  AND space_id IS NULL
		  AND before ->> 'email' = 'ana@example.test'
		  AND before ->> 'name' = 'Ana Robles'`
	if f.count(recorded, ana.ID, owner.Identity.UserID) != 1 {
		t.Error("la cancelación debía quedar en la bitácora de plataforma con el correo y el nombre")
	}
	own, err := f.platform.OwnClient(f.ctx, owner)
	if err != nil || own.ExtraUsers != 1 || len(own.Users) != 2 {
		t.Fatalf("el lugar de la invitación cancelada debía liberarse: %+v (error: %v)", own, err)
	}
	if err := f.platform.CancelClientInvitation(f.ctx, owner, ana.ID); !errors.Is(err, platform.ErrNotFound) {
		t.Errorf("cancelar dos veces debía responder no encontrado: %v", err)
	}

	// El correo queda libre: otro cliente puede invitarlo y, ya cancelado allá, otra vez este.
	moved := f.invite(otherOwner, "Ana Robles", "ana@example.test")
	if err := f.platform.CancelClientInvitation(f.ctx, otherOwner, moved.ID); err != nil {
		t.Fatal(err)
	}
	again := f.invite(owner, "Ana Robles", "ana@example.test")
	if again.ID == ana.ID || f.count(`SELECT count(*) FROM users WHERE email = 'ana@example.test' AND client_id = $1`, client.ID) != 1 {
		t.Error("el correo debía poder invitarse de nuevo como una cuenta nueva")
	}
	f.acceptInvitation(f.mailToken("invitation", "ana@example.test"))
}

// TestOwnerCannotCancelRevokedOrPlatformAccounts comprueba que cancelar solo aplica a una
// invitación pendiente: no a quien tiene el acceso revocado, aunque nunca la haya aceptado, ni
// a quien desactivó la plataforma.
func TestOwnerCannotCancelRevokedOrPlatformAccounts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, session := f.activeClient("Familia Robles", "rosa@example.test")
	owner := f.callerOf(session)
	ana := f.invite(owner, "Ana Robles", "ana@example.test")
	luis := f.invite(owner, "Luis Robles", "luis@example.test")

	if _, err := f.platform.RevokeClientUser(f.ctx, owner, ana.ID); err != nil {
		t.Fatal(err)
	}
	expectConflict(t, f.platform.CancelClientInvitation(f.ctx, owner, ana.ID), "cancelar a quien tiene el acceso revocado")
	if _, err := f.platform.DisableUser(f.ctx, f.admin, luis.ID); err != nil {
		t.Fatal(err)
	}
	expectPlatformDecision(t, f.platform.CancelClientInvitation(f.ctx, owner, luis.ID), "cancelar a quien desactivó la plataforma")
}

// sendInvitations envía invitaciones hasta llegar a total en el día: invita a un usuario y le
// reenvía la invitación las veces que haga falta. Devuelve al usuario invitado.
func (f *fixture) sendInvitations(owner platform.Caller, email string, total int) platform.ClientUser {
	f.t.Helper()
	user := f.invite(owner, "Invitado", email)
	for sent := 1; sent < total; sent++ {
		if _, err := f.platform.ResendClientInvitation(f.ctx, owner, user.ID); err != nil {
			f.t.Fatalf("el envío %d del día debía pasar: %v", sent+1, err)
		}
	}
	return user
}

// expectDailyLimit comprueba que una operación se rechazó por el tope de invitaciones del día
// y que el mensaje dice cuándo se libera (when, como se le escribe al usuario).
func expectDailyLimit(t *testing.T, err error, until time.Time, when string, context string) {
	t.Helper()
	var limit *platform.LimitError
	if !errors.As(err, &limit) {
		t.Fatalf("%s: se esperaba el tope de invitaciones del día y llegó: %v", context, err)
	}
	if !limit.Until.Equal(until) {
		t.Errorf("%s: el tope debía liberarse a las %v y dice %v", context, until, limit.Until)
	}
	if !strings.Contains(limit.Message, "10 invitaciones") || !strings.Contains(limit.Message, when) {
		t.Errorf("%s: el mensaje debía decir el tope y la hora en que se libera: %q", context, limit.Message)
	}
}

// TestOwnerDailyInvitationLimit comprueba el tope de 10 invitaciones al día por cliente: los
// reenvíos cuentan, cancelar no devuelve el envío, el día es el de la zona horaria del cliente
// y otro cliente no se ve afectado.
func TestOwnerDailyInvitationLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	// El reloj de la prueba marca el 14 dic 2026 a las 18:00 UTC: las 12:00 en Monterrey.
	client, session := f.activeClient("Familia Robles", "rosa@example.test")
	owner := f.callerOf(session)
	_, otherSession := f.activeClient("Familia Soto", "saul@example.test")
	midnight := time.Date(2026, time.December, 15, 6, 0, 0, 0, time.UTC)
	const local = "15 dic 2026, 00:00 (hora de America/Monterrey)"

	ana := f.sendInvitations(owner, "ana@example.test", platform.DailyInvitationLimit)
	_, err := f.platform.ResendClientInvitation(f.ctx, owner, ana.ID)
	expectDailyLimit(t, err, midnight, local, "el reenvío número 11")
	if f.mailCount("invitation", "ana@example.test") != platform.DailyInvitationLimit {
		t.Error("el envío rechazado no debía encolar el correo")
	}
	_, err = f.platform.InviteClientUser(f.ctx, owner, platform.ClientUserInput{Name: "Luis Robles", Email: "luis@example.test"})
	expectDailyLimit(t, err, midnight, local, "una invitación nueva después del tope")
	if f.count(`SELECT count(*) FROM users WHERE email = 'luis@example.test'`) != 0 {
		t.Error("la invitación rechazada no debía crear la cuenta")
	}
	// Cancelar no devuelve el envío al tope.
	if err := f.platform.CancelClientInvitation(f.ctx, owner, ana.ID); err != nil {
		t.Fatal(err)
	}
	_, err = f.platform.InviteClientUser(f.ctx, owner, platform.ClientUserInput{Name: "Luis Robles", Email: "luis@example.test"})
	expectDailyLimit(t, err, midnight, local, "invitar después de cancelar")

	// El tope es de cada cliente.
	f.invite(f.callerOf(otherSession), "Sara Soto", "sara@example.test")

	// El día es el del cliente: a las 23:59 de Monterrey sigue el tope, a las 00:00 se libera.
	f.clock.Advance(midnight.Add(-time.Minute).Sub(f.clock.Now()))
	_, err = f.platform.InviteClientUser(f.ctx, owner, platform.ClientUserInput{Name: "Luis Robles", Email: "luis@example.test"})
	expectDailyLimit(t, err, midnight, local, "un minuto antes de la medianoche del cliente")
	f.clock.Advance(time.Minute)
	f.invite(owner, "Luis Robles", "luis@example.test")

	// Con otra zona horaria cambian los días. En Tokio ya son las 15:00 del 15 dic, y los diez
	// envíos de ayer en Monterrey (las 03:00 del 15 dic en Tokio) caen en su mismo día.
	f.exec(`UPDATE clients SET timezone = 'Asia/Tokyo' WHERE id = $1`, client.ID)
	_, err = f.platform.InviteClientUser(f.ctx, owner, platform.ClientUserInput{Name: "Eva Robles", Email: "eva@example.test"})
	expectDailyLimit(t, err, time.Date(2026, time.December, 15, 15, 0, 0, 0, time.UTC), "16 dic 2026, 00:00 (hora de Asia/Tokyo)", "el mismo momento en el día de Tokio")
}

// TestDailyInvitationLimitUnderConcurrency comprueba que dos envíos simultáneos no rebasan el
// tope: la base los cuenta uno después del otro.
func TestDailyInvitationLimitUnderConcurrency(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, session := f.activeClient("Familia Robles", "rosa@example.test")
	owner := f.callerOf(session)
	ana := f.sendInvitations(owner, "ana@example.test", platform.DailyInvitationLimit-2)
	luis := f.invite(owner, "Luis Robles", "luis@example.test")

	// Queda un solo envío en el día y se piden dos a la vez, para usuarios distintos.
	var wait sync.WaitGroup
	results := make([]error, 2)
	for index, id := range []string{ana.ID, luis.ID} {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, results[index] = f.platform.ResendClientInvitation(f.ctx, owner, id)
		}()
	}
	wait.Wait()
	passed, limited := 0, 0
	for _, err := range results {
		var limit *platform.LimitError
		switch {
		case err == nil:
			passed++
		case errors.As(err, &limit):
			limited++
		default:
			t.Errorf("error inesperado: %v", err)
		}
	}
	if passed != 1 || limited != 1 {
		t.Errorf("de dos envíos simultáneos con un lugar libre debía pasar uno y llegar al tope el otro: %d y %d", passed, limited)
	}
}

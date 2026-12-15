package auth

import (
	"errors"
	"testing"
)

// TestAccountRunsInUserScope comprueba que Mi cuenta trabaja con el alcance del usuario de la
// sesión (D-029) y no con el de plataforma: entre dos usuarios del mismo cliente nadie toca
// las sesiones del otro, y una identidad cuyo cliente no es el del usuario no ve ni cambia
// nada, porque la base ya no encuentra ni su propia fila.
func TestAccountRunsInUserScope(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	clientID, _ := f.activeUser("ana@example.test")
	f.createUser(userOptions{Email: "luis@example.test", ClientID: clientID, Password: testPassword})
	otherClientID, _ := f.activeUser("beto@example.test")
	request := info("203.0.113.10")

	anaLogin := f.login("ana@example.test", testPassword, request)
	luisLogin := f.login("luis@example.test", testPassword, request)
	ana := f.resolve(anaLogin.Session.Token)
	luis := f.resolve(luisLogin.Session.Token)

	// La titular no cierra las sesiones de su usuario desde Mi cuenta, ni él las de ella.
	if err := f.service.RevokeSession(f.ctx, ana, luis.SessionID, request); !errors.Is(err, ErrNotFound) {
		t.Errorf("la titular no debía poder cerrar la sesión de su usuario: %v", err)
	}
	if err := f.service.RevokeSession(f.ctx, luis, ana.SessionID, request); !errors.Is(err, ErrNotFound) {
		t.Errorf("el usuario no debía poder cerrar la sesión de la titular: %v", err)
	}
	if closed, err := f.service.RevokeOtherSessions(f.ctx, ana, request); err != nil || closed != 0 {
		t.Errorf("«cerrar las demás sesiones» de la titular no debía alcanzar a nadie más: cerró %d (error: %v)", closed, err)
	}
	f.resolve(luisLogin.Session.Token)
	f.resolve(anaLogin.Session.Token)

	// Una identidad con el usuario de una persona y la sesión de otra no pasa: la sesión no
	// es de ese usuario.
	mixed := luis
	mixed.SessionID = ana.SessionID
	if err := f.service.ChangePassword(f.ctx, mixed, testPassword, testOtherPassword, request); !errors.Is(err, ErrNotAuthenticated) {
		t.Errorf("cambiar la contraseña con la sesión de otra persona debía rechazarse: %v", err)
	}

	// Una identidad con otro cliente es un alcance que no corresponde a nadie: no ve nada.
	forged := ana
	forged.ClientID = otherClientID
	if sessions, err := f.service.ListSessions(f.ctx, forged); err != nil || len(sessions) != 0 {
		t.Errorf("con un alcance que no es el suyo no debía ver sesiones: %d (error: %v)", len(sessions), err)
	}
	if _, err := f.service.Summary(f.ctx, forged); err == nil {
		t.Error("con un alcance que no es el suyo no debía poder leer el estado de la cuenta")
	}
	if err := f.service.ChangePassword(f.ctx, forged, testPassword, testOtherPassword, request); err == nil {
		t.Error("con un alcance que no es el suyo no debía poder cambiar la contraseña")
	}
	if _, err := f.service.BeginTwoFactorSetup(f.ctx, forged, testPassword, "", request); err == nil {
		t.Error("con un alcance que no es el suyo no debía poder iniciar los dos pasos")
	}

	// Nada de lo anterior cambió las contraseñas ni dejó secretos pendientes.
	f.login("ana@example.test", testPassword, request)
	f.login("luis@example.test", testPassword, request)
	const pending = `
		SELECT count(*)
		FROM users
		WHERE totp_pending_enc IS NOT NULL`
	if got := f.count(pending); got != 0 {
		t.Errorf("quedaron %d secretos de dos pasos pendientes", got)
	}
}

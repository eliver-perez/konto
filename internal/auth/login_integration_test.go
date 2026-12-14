package auth

import (
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"testing"
	"time"
)

// TestLoginCreatesSession comprueba el inicio de sesión sin verificación en dos pasos: crea
// la sesión, la identidad trae los datos del usuario y de su cliente, y queda en la bitácora.
func TestLoginCreatesSession(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	clientID, userID := f.activeUser("ana@example.test")

	// El correo se acepta con espacios y mayúsculas.
	result := f.login("  Ana@Example.TEST ", testPassword, info("203.0.113.10"))
	if result.TwoFactorRequired {
		t.Fatal("sin verificación en dos pasos no debía pedirse el código")
	}
	if !validTokenFormat(result.Session.Token) {
		t.Errorf("el token de sesión no tiene la forma esperada: %q", result.Session.Token)
	}
	if result.DeviceToken == "" {
		t.Error("el primer inicio de sesión debía entregar la cookie del dispositivo")
	}
	if result.Trusted != nil {
		t.Error("nadie pidió recordar el dispositivo")
	}
	if want := f.clock.Now().Add(SessionMaxLifetime); !result.Session.Expires.Equal(want) {
		t.Errorf("la sesión vence en %v y debía vencer en %v", result.Session.Expires, want)
	}

	identity := f.resolve(result.Session.Token)
	if identity.UserID != userID || identity.Email != "ana@example.test" {
		t.Errorf("la identidad es de otro usuario: %+v", identity)
	}
	if identity.ClientID != clientID || identity.ClientName != "Familia de ana@example.test" {
		t.Errorf("la identidad no trae el cliente del usuario: %+v", identity)
	}
	if identity.ClientTimezone != "America/Monterrey" {
		t.Errorf("zona horaria del cliente: %q", identity.ClientTimezone)
	}
	if !identity.IsClientOwner || identity.IsSuperadmin {
		t.Errorf("los papeles del usuario no coinciden: %+v", identity)
	}
	if identity.TwoFactorEnabled || identity.TwoFactorRequired || identity.PendingTwoFactor || identity.MustEnableTwoFactor() {
		t.Errorf("la identidad no debía hablar de dos pasos: %+v", identity)
	}
	if identity.SessionID != result.Session.Identity.SessionID {
		t.Error("la sesión resuelta no es la que se creó")
	}
	if identity.CSRFToken == "" || identity.CSRFToken != result.Session.Identity.CSRFToken {
		t.Error("el token CSRF de la sesión no coincide con el entregado al crearla")
	}
	if identity.CSRFToken == result.Session.Token {
		t.Error("el token CSRF no puede ser el mismo valor que la cookie de sesión")
	}

	const storedSession = `
		SELECT count(*)
		FROM sessions
		WHERE user_id = $1
		  AND token_hash = $2`
	if f.count(storedSession, userID, hashToken(result.Session.Token)) != 1 {
		t.Error("en la base debía quedar el hash del token de sesión")
	}
	if f.auditCount("auth.login", userID) != 1 {
		t.Error("el inicio de sesión debía quedar en la bitácora")
	}
	if f.mailCount("new_device", "ana@example.test") != 0 {
		t.Error("el primer inicio de sesión de la cuenta no debía avisar de un dispositivo nuevo")
	}
	const loggedIn = `
		SELECT count(*)
		FROM users
		WHERE id = $1
		  AND last_login_at = $2`
	if f.count(loggedIn, userID, f.clock.Now()) != 1 {
		t.Error("debía anotarse la fecha del último inicio de sesión")
	}
}

// TestWrongPasswordLocksAccount comprueba el criterio de aceptación: cinco intentos fallidos
// bloquean la cuenta 15 minutos, llega el correo y queda en la bitácora.
func TestWrongPasswordLocksAccount(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")
	request := info("203.0.113.10")

	for attempt := 1; attempt < MaxFailedAttempts; attempt++ {
		_, err := f.service.Login(f.ctx, "ana@example.test", "contraseña-equivocada", request)
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("intento %d: se esperaba «credenciales incorrectas» y llegó: %v", attempt, err)
		}
	}
	if f.mailCount("account_locked", "ana@example.test") != 0 {
		t.Fatal("antes del quinto fallo no debía haber correo de bloqueo")
	}

	_, err := f.service.Login(f.ctx, "ana@example.test", "contraseña-equivocada", request)
	until := expectLocked(t, err, "quinto fallo")
	if want := f.clock.Now().Add(LockDuration); !until.Equal(want) {
		t.Errorf("el bloqueo termina en %v y debía terminar en %v", until, want)
	}

	// Durante el bloqueo no entra ni la contraseña correcta.
	_, err = f.service.Login(f.ctx, "ana@example.test", testPassword, request)
	expectLocked(t, err, "contraseña correcta durante el bloqueo")

	if f.mailCount("account_locked", "ana@example.test") != 1 {
		t.Error("el bloqueo debía avisarse con un solo correo")
	}
	if got := f.auditCount("auth.login_failed", userID); got != MaxFailedAttempts-1 {
		t.Errorf("bitácora: %d intentos fallidos anotados, se esperaban %d", got, MaxFailedAttempts-1)
	}
	if f.auditCount("auth.locked", userID) != 1 {
		t.Error("el bloqueo debía quedar en la bitácora")
	}

	f.clock.Advance(LockDuration - time.Second)
	_, err = f.service.Login(f.ctx, "ana@example.test", testPassword, request)
	expectLocked(t, err, "un segundo antes de terminar el bloqueo")

	f.clock.Advance(time.Second)
	f.login("ana@example.test", testPassword, request)

	const clean = `
		SELECT count(*)
		FROM users
		WHERE id = $1
		  AND failed_attempts = 0
		  AND locked_until IS NULL`
	if f.count(clean, userID) != 1 {
		t.Error("al entrar debían quedar en cero los intentos fallidos y sin bloqueo")
	}
}

// TestSuccessfulLoginResetsFailedAttempts comprueba que el bloqueo es por intentos fallidos
// seguidos: un inicio de sesión correcto pone el contador en cero.
func TestSuccessfulLoginResetsFailedAttempts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.activeUser("ana@example.test")
	request := info("203.0.113.10")

	fail := func(times int) error {
		var err error
		for attempt := 0; attempt < times; attempt++ {
			_, err = f.service.Login(f.ctx, "ana@example.test", "contraseña-equivocada", request)
		}
		return err
	}

	if err := fail(MaxFailedAttempts - 1); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("cuatro fallos no debían bloquear: %v", err)
	}
	f.login("ana@example.test", testPassword, request)
	if err := fail(MaxFailedAttempts - 1); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("después de entrar, cuatro fallos más no debían bloquear: %v", err)
	}
	expectLocked(t, fail(1), "quinto fallo seguido")
}

// loginOutcome resume la respuesta de un intento de acceso, para comparar dos cuentas.
func loginOutcome(err error) string {
	var locked *LockedError
	switch {
	case err == nil:
		return "entró"
	case errors.As(err, &locked):
		return "bloqueada hasta " + locked.Until.UTC().Format(time.RFC3339)
	case errors.Is(err, ErrInvalidCredentials):
		return "credenciales incorrectas"
	default:
		return "otro error: " + err.Error()
	}
}

// TestUnknownEmailBehavesLikeARealAccount comprueba que un correo sin cuenta responde igual
// que uno con cuenta ante la misma serie de intentos fallidos: no se puede averiguar qué
// correos están registrados viendo cuándo llega (o termina) el bloqueo.
func TestUnknownEmailBehavesLikeARealAccount(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.activeUser("real@example.test")

	// Pausas entre intentos: cinco fallos espaciados, intentos durante el bloqueo, el instante
	// exacto en que termina y una segunda tanda que vuelve a bloquear.
	pauses := []time.Duration{
		0, 3 * time.Minute, 3 * time.Minute, 3 * time.Minute, 3 * time.Minute,
		5 * time.Minute, 5 * time.Minute, 5 * time.Minute,
		time.Minute, time.Minute, time.Minute, time.Minute, time.Minute,
	}
	sawLock := false
	for step, pause := range pauses {
		f.clock.Advance(pause)
		_, realErr := f.service.Login(f.ctx, "real@example.test", "contraseña-equivocada", info("203.0.113.10"))
		_, ghostErr := f.service.Login(f.ctx, "fantasma@example.test", "contraseña-equivocada", info("198.51.100.20"))
		real, ghost := loginOutcome(realErr), loginOutcome(ghostErr)
		if real != ghost {
			t.Errorf("paso %d: la cuenta real respondió %q y el correo inexistente %q", step+1, real, ghost)
		}
		if real != "credenciales incorrectas" {
			sawLock = true
		}
	}
	if !sawLock {
		t.Error("la serie de intentos debía provocar al menos un bloqueo")
	}

	if f.mailCount("account_locked", "fantasma@example.test") != 0 {
		t.Error("a un correo sin cuenta no se le escribe")
	}
	const ghostUsers = `
		SELECT count(*)
		FROM users
		WHERE email = $1`
	if f.count(ghostUsers, "fantasma@example.test") != 0 {
		t.Error("un intento de acceso no debe crear usuarios")
	}
}

// TestLoginIgnoresTextThatIsNotAnEmail comprueba que lo escrito en el campo del correo solo
// se guarda si tiene forma de correo: una contraseña escrita ahí por error no queda en la base.
func TestLoginIgnoresTextThatIsNotAnEmail(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	const typedByMistake = "mi-contraseña-secreta-99"
	_, err := f.service.Login(f.ctx, typedByMistake, "ana@example.test", info("203.0.113.10"))
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("se esperaba «credenciales incorrectas» y llegó: %v", err)
	}
	if err := f.service.RequestPasswordReset(f.ctx, typedByMistake, info("203.0.113.10")); err != nil {
		t.Fatalf("la solicitud de restablecimiento no debía fallar: %v", err)
	}

	const attempts = `
		SELECT count(*)
		FROM login_attempts`
	if f.count(attempts) != 0 {
		t.Error("no debía anotarse ningún intento")
	}
	const auditRows = `
		SELECT count(*)
		FROM audit_log`
	if f.count(auditRows) != 0 {
		t.Error("no debía quedar nada en la bitácora")
	}
}

// TestLoginLimitPerIP comprueba el límite de 20 intentos por dirección IP cada 15 minutos.
func TestLoginLimitPerIP(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.activeUser("ana@example.test")
	attacker := info("198.51.100.7")

	for attempt := 0; attempt < IPAttemptLimit; attempt++ {
		email := fmt.Sprintf("nadie%d@example.test", attempt)
		_, err := f.service.Login(f.ctx, email, "una-contraseña-cualquiera", attacker)
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("intento %d: se esperaba «credenciales incorrectas» y llegó: %v", attempt+1, err)
		}
	}

	// Rebasado el límite, desde esa dirección no entra ni la contraseña correcta.
	_, err := f.service.Login(f.ctx, "ana@example.test", testPassword, attacker)
	if !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("se esperaba el límite por dirección IP y llegó: %v", err)
	}
	// La misma dirección escrita como «IPv4 dentro de IPv6» es la misma dirección.
	mapped := RequestInfo{IP: netip.MustParseAddr("::ffff:198.51.100.7"), UserAgent: testUserAgent}
	_, err = f.service.Login(f.ctx, "ana@example.test", testPassword, mapped)
	if !errors.Is(err, ErrTooManyAttempts) {
		t.Errorf("la dirección en forma IPv6 debía contar como la misma: %v", err)
	}
	if err := f.service.RequestPasswordReset(f.ctx, "ana@example.test", attacker); !errors.Is(err, ErrTooManyAttempts) {
		t.Errorf("el límite también aplica a pedir el restablecimiento: %v", err)
	}

	// Desde otra dirección la cuenta sigue funcionando: el límite no la bloquea.
	f.login("ana@example.test", testPassword, info("203.0.113.10"))

	f.clock.Advance(AttemptWindow + time.Second)
	f.login("ana@example.test", testPassword, attacker)
}

// TestDisabledUserAndSuspendedClient comprueba que un usuario desactivado o de un cliente
// suspendido no entra (y sus sesiones dejan de valer), y que el motivo solo se dice a quien
// trae la contraseña correcta.
func TestDisabledUserAndSuspendedClient(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	clientID, userID := f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	session := f.login("ana@example.test", testPassword, request)

	const setUserStatus = `
		UPDATE users
		SET status = $2
		WHERE id = $1`
	const setClientStatus = `
		UPDATE clients
		SET status = $2
		WHERE id = $1`

	f.exec(setUserStatus, userID, StatusDisabled)
	f.expectNoSession(session.Session.Token, "usuario desactivado")
	if _, err := f.service.Login(f.ctx, "ana@example.test", testPassword, request); !errors.Is(err, ErrAccountDisabled) {
		t.Errorf("con la contraseña correcta debía decirse que la cuenta está desactivada: %v", err)
	}
	if _, err := f.service.Login(f.ctx, "ana@example.test", "contraseña-equivocada", request); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("con la contraseña incorrecta no se revela el estado de la cuenta: %v", err)
	}
	if f.auditCount("auth.login_denied", userID) != 1 {
		t.Error("el acceso denegado debía quedar en la bitácora")
	}

	f.exec(setUserStatus, userID, StatusActive)
	f.exec(setClientStatus, clientID, "suspended")
	f.expectNoSession(session.Session.Token, "cliente suspendido")
	if _, err := f.service.Login(f.ctx, "ana@example.test", testPassword, request); !errors.Is(err, ErrClientSuspended) {
		t.Errorf("debía decirse que el cliente está suspendido: %v", err)
	}

	// Un superadministrador entra aunque su cliente esté suspendido: es quien lo reactiva.
	f.createUser(userOptions{
		Email:        "raiz@example.test",
		ClientID:     clientID,
		Password:     testPassword,
		IsSuperadmin: true,
	})
	admin := f.login("raiz@example.test", testPassword, request)
	identity := f.resolve(admin.Session.Token)
	if !identity.IsSuperadmin || !identity.TwoFactorRequired || !identity.MustEnableTwoFactor() {
		t.Errorf("un superadministrador sin dos pasos debe quedar obligado a activarlos: %+v", identity)
	}
}

// TestConcurrentWrongPasswords comprueba que el contador de intentos no se puede burlar con
// peticiones simultáneas: de doce intentos fallidos a la vez, cuatro se anotan como fallo,
// uno bloquea la cuenta y los demás se encuentran el bloqueo.
func TestConcurrentWrongPasswords(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")

	for _, email := range []string{"ana@example.test", "fantasma@example.test"} {
		const parallel = 12
		failures := make([]error, parallel)
		var group sync.WaitGroup
		for index := 0; index < parallel; index++ {
			group.Add(1)
			go func(index int) {
				defer group.Done()
				_, failures[index] = f.service.Login(f.ctx, email, "contraseña-equivocada", RequestInfo{UserAgent: testUserAgent})
			}(index)
		}
		group.Wait()

		invalid, locked := 0, 0
		for _, err := range failures {
			var lockedError *LockedError
			switch {
			case errors.Is(err, ErrInvalidCredentials):
				invalid++
			case errors.As(err, &lockedError):
				locked++
			default:
				t.Errorf("%s: respuesta inesperada: %v", email, err)
			}
		}
		if invalid != MaxFailedAttempts-1 || locked != parallel-MaxFailedAttempts+1 {
			t.Errorf("%s: %d «credenciales incorrectas» y %d «bloqueada»; se esperaban %d y %d",
				email, invalid, locked, MaxFailedAttempts-1, parallel-MaxFailedAttempts+1)
		}
		const recorded = `
			SELECT count(*)
			FROM login_attempts
			WHERE email = $1
			  AND NOT success`
		if got := f.count(recorded, email); got != MaxFailedAttempts {
			t.Errorf("%s: se anotaron %d intentos fallidos y debían ser %d", email, got, MaxFailedAttempts)
		}
	}

	if f.auditCount("auth.locked", userID) != 1 {
		t.Error("la cuenta debía bloquearse una sola vez")
	}
	if f.mailCount("account_locked", "ana@example.test") != 1 {
		t.Error("debía salir un solo correo de bloqueo")
	}
}

// TestPasswordHashIsUpgradedOnLogin comprueba que un hash calculado con parámetros anteriores
// se sigue aceptando y se recalcula con los actuales al iniciar sesión.
func TestPasswordHashIsUpgradedOnLogin(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")

	older := fastParams
	older.Memory = 32
	oldHash, err := NewHasher(older).Hash(f.ctx, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	const setHash = `
		UPDATE users
		SET password_hash = $2
		WHERE id = $1`
	f.exec(setHash, userID, oldHash)

	f.login("ana@example.test", testPassword, info("203.0.113.10"))

	const readHash = `
		SELECT password_hash
		FROM users
		WHERE id = $1`
	var stored string
	if err := f.database.Owner.Pool().QueryRow(f.ctx, readHash, userID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == oldHash {
		t.Fatal("el hash debía recalcularse con los parámetros actuales")
	}
	params, _, _, err := decodeHash(stored)
	if err != nil || params != fastParams {
		t.Errorf("el hash recalculado no usa los parámetros actuales: %+v (error: %v)", params, err)
	}
	f.login("ana@example.test", testPassword, info("203.0.113.10"))
}

// TestNewDeviceNotice comprueba el aviso por correo de un inicio de sesión desde un
// navegador nuevo, y que el navegador ya conocido no lo provoca.
func TestNewDeviceNotice(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.activeUser("ana@example.test")
	browser := info("203.0.113.10")

	first := f.login("ana@example.test", testPassword, browser)
	browser.DeviceToken = first.DeviceToken

	second := f.login("ana@example.test", testPassword, browser)
	if second.DeviceToken != "" {
		t.Error("un navegador que ya trae su cookie no necesita una nueva")
	}
	if f.mailCount("new_device", "ana@example.test") != 0 {
		t.Fatal("el navegador de siempre no debía provocar el aviso")
	}

	other := f.login("ana@example.test", testPassword, info("198.51.100.20"))
	if other.DeviceToken == "" {
		t.Error("el navegador nuevo debía recibir su cookie")
	}
	if f.mailCount("new_device", "ana@example.test") != 1 {
		t.Fatal("el navegador nuevo debía provocar un aviso")
	}

	// Una cookie con un valor inventado se trata como un navegador nuevo.
	forged := info("198.51.100.30")
	forged.DeviceToken = "valor-inventado"
	f.login("ana@example.test", testPassword, forged)
	if f.mailCount("new_device", "ana@example.test") != 2 {
		t.Error("una cookie de dispositivo inválida debía tratarse como navegador nuevo")
	}
}

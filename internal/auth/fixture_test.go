package auth

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/notify/notifytest"
	"github.com/eliver-perez/konto/internal/testdb"
)

// Datos sintéticos de las pruebas de integración del acceso.
const (
	testPassword      = "bicicleta-naranja-42"
	testOtherPassword = "tortuga-morada-77"
	testUserAgent     = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Safari/605.1.15"
	testPublicURL     = "https://konto.example.test"
)

// linkTokenPattern extrae el token de un enlace de invitación o de restablecimiento.
var linkTokenPattern = regexp.MustCompile(`#token=([A-Za-z0-9_-]{43})`)

// fakeClock es un reloj que las pruebas adelantan a mano, para probar vencimientos sin esperar.
type fakeClock struct {
	mutex   sync.Mutex
	current time.Time
}

// Now devuelve la hora del reloj.
func (clock *fakeClock) Now() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	return clock.current
}

// Advance adelanta el reloj.
func (clock *fakeClock) Advance(duration time.Duration) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.current = clock.current.Add(duration)
}

// fixture reúne lo que necesita una prueba de integración del acceso: una base temporal, el
// servicio conectado a ella con el rol de la aplicación y un reloj que la prueba controla.
type fixture struct {
	t        *testing.T
	ctx      context.Context
	database *testdb.Database
	service  *Service
	// mail es la cola de correo del servicio: con ella las pruebas descifran lo encolado.
	mail  *notify.Queue
	clock *fakeClock
}

// newFixture crea la base temporal y el servicio. La prueba se omite si no hay base local.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	database := testdb.New(t)
	clock := &fakeClock{current: time.Date(2026, time.December, 14, 18, 0, 0, 0, time.UTC)}
	dataKey := bytes.Repeat([]byte{7}, 32)
	mail, err := notify.NewQueue(dataKey)
	if err != nil {
		t.Fatalf("no se pudo crear la cola de correo: %v", err)
	}
	service, err := NewService(Options{
		Database:   database.App,
		DataKey:    dataKey,
		Mail:       mail,
		PublicURL:  testPublicURL,
		Issuer:     "Konto (pruebas)",
		HashParams: fastParams,
		Clock:      clock.Now,
	})
	if err != nil {
		t.Fatalf("no se pudo crear el servicio de acceso: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return &fixture{t: t, ctx: ctx, database: database, service: service, mail: mail, clock: clock}
}

// userOptions describe a un usuario de prueba.
type userOptions struct {
	Email    string
	Name     string
	ClientID string
	// Password vacío crea al usuario como invitado (sin contraseña).
	Password     string
	IsSuperadmin bool
	IsOwner      bool
}

// createClient da de alta un cliente de prueba y devuelve su identificador.
func (f *fixture) createClient(name string, require2FA bool) string {
	f.t.Helper()
	const insert = `
		INSERT INTO clients (
			name,
			require_2fa
		)
		VALUES ($1, $2)
		RETURNING id`
	var id string
	if err := f.database.Owner.Pool().QueryRow(f.ctx, insert, name, require2FA).Scan(&id); err != nil {
		f.t.Fatalf("no se pudo crear el cliente de prueba: %v", err)
	}
	return id
}

// createUser da de alta un usuario de prueba y devuelve su identificador. Usa la conexión
// del dueño porque es la única que puede crear superadministradores.
func (f *fixture) createUser(options userOptions) string {
	f.t.Helper()
	status := StatusInvited
	var hash any
	var changedAt any
	if options.Password != "" {
		encoded, err := f.service.hasher.Hash(f.ctx, options.Password)
		if err != nil {
			f.t.Fatalf("no se pudo calcular el hash de prueba: %v", err)
		}
		status, hash, changedAt = StatusActive, encoded, f.clock.Now()
	}
	name := options.Name
	if name == "" {
		name = "Persona de Prueba"
	}
	const insert = `
		INSERT INTO users (
			client_id,
			email,
			name,
			password_hash,
			is_superadmin,
			is_client_owner,
			status,
			password_changed_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id`
	var id string
	err := f.database.Owner.Pool().QueryRow(f.ctx, insert,
		nullable(options.ClientID),
		options.Email,
		name,
		hash,
		options.IsSuperadmin,
		options.IsOwner,
		status,
		changedAt,
	).Scan(&id)
	if err != nil {
		f.t.Fatalf("no se pudo crear el usuario de prueba %s: %v", options.Email, err)
	}
	return id
}

// activeUser crea un cliente con un usuario activo (su titular) y devuelve los dos identificadores.
func (f *fixture) activeUser(email string) (clientID string, userID string) {
	f.t.Helper()
	clientID = f.createClient("Familia de "+email, false)
	userID = f.createUser(userOptions{Email: email, ClientID: clientID, Password: testPassword, IsOwner: true})
	return clientID, userID
}

// info arma los datos de una petición que llega desde la dirección indicada.
func info(ip string) RequestInfo {
	return RequestInfo{IP: netip.MustParseAddr(ip), UserAgent: testUserAgent}
}

// exec ejecuta una sentencia con la conexión del dueño (para preparar o alterar datos).
func (f *fixture) exec(sql string, arguments ...any) {
	f.t.Helper()
	if _, err := f.database.Owner.Pool().Exec(f.ctx, sql, arguments...); err != nil {
		f.t.Fatalf("no se pudo ejecutar la preparación de la prueba: %v", err)
	}
}

// count devuelve el resultado de una consulta de conteo hecha con la conexión del dueño.
func (f *fixture) count(sql string, arguments ...any) int {
	f.t.Helper()
	var total int
	if err := f.database.Owner.Pool().QueryRow(f.ctx, sql, arguments...).Scan(&total); err != nil {
		f.t.Fatalf("no se pudo contar: %v", err)
	}
	return total
}

// mailCount cuenta los correos encolados de un tipo para un destinatario.
func (f *fixture) mailCount(kind string, to string) int {
	f.t.Helper()
	const query = `
		SELECT count(*)
		FROM email_outbox
		WHERE kind = $1
		  AND to_email = $2`
	return f.count(query, kind, to)
}

// lastMailText devuelve el texto del correo más reciente de un tipo para un destinatario. En
// la cola está cifrado: se lee con la cola del servicio.
func (f *fixture) lastMailText(kind string, to string) string {
	f.t.Helper()
	return notifytest.LastText(f.ctx, f.t, f.database.Owner.Pool(), f.mail, kind, to)
}

// linkToken saca el token del enlace que trae el correo más reciente de un tipo.
func (f *fixture) linkToken(kind string, to string) string {
	f.t.Helper()
	match := linkTokenPattern.FindStringSubmatch(f.lastMailText(kind, to))
	if match == nil {
		f.t.Fatalf("el correo %s para %s no trae un enlace con token", kind, to)
	}
	return match[1]
}

// auditCount cuenta los registros de bitácora de una acción hechos por (o sobre) un usuario.
func (f *fixture) auditCount(action string, userID string) int {
	f.t.Helper()
	const query = `
		SELECT count(*)
		FROM audit_log
		WHERE action = $1
		  AND user_id = $2`
	return f.count(query, action, userID)
}

// login inicia sesión y falla la prueba si no sale bien.
func (f *fixture) login(email string, password string, request RequestInfo) LoginResult {
	f.t.Helper()
	result, err := f.service.Login(f.ctx, email, password, request)
	if err != nil {
		f.t.Fatalf("el inicio de sesión de %s debía salir bien: %v", email, err)
	}
	return result
}

// resolve convierte un token de sesión en identidad y falla la prueba si la sesión no vale.
func (f *fixture) resolve(token string) Identity {
	f.t.Helper()
	identity, err := f.service.ResolveSession(f.ctx, token, info("203.0.113.10"))
	if err != nil {
		f.t.Fatalf("la sesión debía ser válida: %v", err)
	}
	return identity
}

// expectNoSession comprueba que un token de sesión ya no da acceso.
func (f *fixture) expectNoSession(token string, context string) {
	f.t.Helper()
	_, err := f.service.ResolveSession(f.ctx, token, info("203.0.113.10"))
	if !errors.Is(err, ErrNotAuthenticated) {
		f.t.Errorf("%s: la sesión no debía valer (error: %v)", context, err)
	}
}

// codeNow devuelve el código que mostraría ahora la app autenticadora del usuario.
func (f *fixture) codeNow(secret string) string {
	f.t.Helper()
	code, err := CodeForSecret(secret, f.clock.Now())
	if err != nil {
		f.t.Fatalf("no se pudo calcular el código de prueba: %v", err)
	}
	return code
}

// nextCode adelanta el reloj al siguiente periodo de 30 segundos y devuelve su código. Hace
// falta porque un código ya aceptado no se acepta otra vez.
func (f *fixture) nextCode(secret string) string {
	f.t.Helper()
	f.clock.Advance(30 * time.Second)
	return f.codeNow(secret)
}

// wrongCode devuelve un código de seis dígitos que no es válido para el secreto en ninguno de
// los tres periodos que se aceptan alrededor de la hora actual.
func (f *fixture) wrongCode(secret string) string {
	f.t.Helper()
	valid := map[string]bool{}
	for _, shift := range []time.Duration{-30 * time.Second, 0, 30 * time.Second} {
		code, err := CodeForSecret(secret, f.clock.Now().Add(shift))
		if err != nil {
			f.t.Fatalf("no se pudo calcular el código de prueba: %v", err)
		}
		valid[code] = true
	}
	for _, candidate := range []string{"000000", "111111", "222222", "333333"} {
		if !valid[candidate] {
			return candidate
		}
	}
	f.t.Fatal("no se encontró un código incorrecto de prueba")
	return ""
}

// enableTwoFactor activa la verificación en dos pasos del usuario de la sesión y devuelve el
// secreto (lo que guardaría su app autenticadora) y sus códigos de recuperación.
func (f *fixture) enableTwoFactor(identity Identity, password string) (secret string, recoveryCodes []string) {
	f.t.Helper()
	request := info("203.0.113.10")
	setup, err := f.service.BeginTwoFactorSetup(f.ctx, identity, password, "", request)
	if err != nil {
		f.t.Fatalf("no se pudo iniciar la activación de dos pasos: %v", err)
	}
	codes, err := f.service.ConfirmTwoFactorSetup(f.ctx, identity, f.codeNow(setup.Secret), request)
	if err != nil {
		f.t.Fatalf("no se pudo confirmar la activación de dos pasos: %v", err)
	}
	return setup.Secret, codes
}

// loginWithCode hace el inicio de sesión completo de un usuario con dos pasos: contraseña y
// código de su app. remember pide recordar el dispositivo.
func (f *fixture) loginWithCode(email string, password string, secret string, remember bool, request RequestInfo) LoginResult {
	f.t.Helper()
	first := f.login(email, password, request)
	if !first.TwoFactorRequired {
		f.t.Fatalf("el inicio de sesión de %s debía pedir el código de dos pasos", email)
	}
	result, err := f.service.VerifyTwoFactor(f.ctx, first.Session.Token, f.nextCode(secret), remember, request)
	if err != nil {
		f.t.Fatalf("el código de dos pasos de %s debía aceptarse: %v", email, err)
	}
	return result
}

// expectLocked comprueba que un error es el de cuenta bloqueada y devuelve hasta cuándo.
func expectLocked(t *testing.T, err error, context string) time.Time {
	t.Helper()
	var locked *LockedError
	if !errors.As(err, &locked) {
		t.Fatalf("%s: se esperaba el bloqueo de la cuenta y llegó: %v", context, err)
	}
	return locked.Until
}

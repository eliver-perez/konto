package platform_test

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/notify/notifytest"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/testdb"
)

// Datos sintéticos de las pruebas de plataforma.
const (
	testPassword  = "bicicleta-naranja-42"
	testPublicURL = "https://konto.example.test"
	testUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Safari/605.1.15"
	adminEmail    = "raiz@example.test"
)

// linkTokenPattern extrae el token de un enlace de invitación.
var linkTokenPattern = regexp.MustCompile(`#token=([A-Za-z0-9_-]{43})`)

// fastHash son parámetros de Argon2id mínimos, para que las pruebas no tarden.
var fastHash = auth.HashParams{Memory: 64, Time: 1, Threads: 1, SaltLength: 16, KeyLength: 32}

// fakeClock es un reloj que las pruebas adelantan a mano.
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

// fixture reúne lo que necesita una prueba de plataforma: la base temporal, los servicios de
// acceso y de plataforma, un reloj propio y un superadministrador activo que hace de actor.
type fixture struct {
	t        *testing.T
	ctx      context.Context
	database *testdb.Database
	access   *auth.Service
	platform *platform.Service
	// mail es la cola de correo de los servicios: con ella las pruebas descifran lo encolado.
	mail  *notify.Queue
	clock *fakeClock
	// admin es el superadministrador que opera el panel en la prueba.
	admin   platform.Actor
	request auth.RequestInfo
}

// newFixture crea la base, los servicios y el superadministrador. La prueba se omite si no
// hay base local.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	database := testdb.New(t)
	clock := &fakeClock{current: time.Date(2026, time.December, 14, 18, 0, 0, 0, time.UTC)}
	dataKey := bytes.Repeat([]byte{7}, 32)
	mail, err := notify.NewQueue(dataKey)
	if err != nil {
		t.Fatalf("no se pudo crear la cola de correo: %v", err)
	}
	access, err := auth.NewService(auth.Options{
		Database:   database.App,
		DataKey:    dataKey,
		Mail:       mail,
		PublicURL:  testPublicURL,
		HashParams: fastHash,
		Clock:      clock.Now,
	})
	if err != nil {
		t.Fatalf("no se pudo crear el servicio de acceso: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)

	f := &fixture{
		t:        t,
		ctx:      ctx,
		database: database,
		access:   access,
		platform: platform.NewService(database.App, access, mail, clock.Now),
		mail:     mail,
		clock:    clock,
		request:  auth.RequestInfo{IP: netip.MustParseAddr("203.0.113.10"), UserAgent: testUserAgent},
	}
	result := f.createSuperadmin(adminEmail, "Raíz Admin")
	f.acceptInvitation(tokenOf(t, result.Link))
	f.admin = platform.Actor{UserID: result.UserID, IP: netip.MustParseAddr("203.0.113.10")}
	return f
}

// createSuperadmin da de alta un superadministrador como lo hace «konto admin», con la
// conexión del rol dueño.
func (f *fixture) createSuperadmin(email string, name string) platform.SuperadminResult {
	f.t.Helper()
	result, err := f.tryCreateSuperadmin(email, name)
	if err != nil {
		f.t.Fatalf("no se pudo crear al superadministrador %s: %v", email, err)
	}
	return result
}

// tryCreateSuperadmin es createSuperadmin devolviendo el error, para probar los rechazos.
func (f *fixture) tryCreateSuperadmin(email string, name string) (platform.SuperadminResult, error) {
	var result platform.SuperadminResult
	err := f.database.Owner.InPlatform(f.ctx, func(tx pgx.Tx) error {
		var err error
		result, err = platform.CreateSuperadmin(f.ctx, tx, platform.SuperadminInput{
			Email:     email,
			Name:      name,
			Operator:  "pruebas",
			PublicURL: testPublicURL,
			Now:       f.clock.Now(),
		})
		return err
	})
	return result, err
}

// tokenOf saca el token de un enlace o de un texto que lo contiene.
func tokenOf(t *testing.T, text string) string {
	t.Helper()
	match := linkTokenPattern.FindStringSubmatch(text)
	if match == nil {
		t.Fatalf("el texto no trae un enlace con token: %s", text)
	}
	return match[1]
}

// acceptInvitation define la contraseña de prueba con un enlace de invitación.
func (f *fixture) acceptInvitation(token string) auth.LoginResult {
	f.t.Helper()
	result, err := f.access.AcceptInvitation(f.ctx, token, testPassword, f.request)
	if err != nil {
		f.t.Fatalf("no se pudo aceptar la invitación: %v", err)
	}
	return result
}

// createClient da de alta un cliente con su titular desde el panel.
func (f *fixture) createClient(name string, ownerEmail string) platform.Client {
	f.t.Helper()
	client, err := f.platform.CreateClient(f.ctx, f.admin, platform.ClientInput{
		Name:       name,
		OwnerName:  "Titular de " + name,
		OwnerEmail: ownerEmail,
	})
	if err != nil {
		f.t.Fatalf("no se pudo crear el cliente %s: %v", name, err)
	}
	return client
}

// activeClient da de alta un cliente y hace que su titular acepte la invitación. Devuelve el
// cliente y la sesión del titular.
func (f *fixture) activeClient(name string, ownerEmail string) (platform.Client, auth.LoginResult) {
	f.t.Helper()
	client := f.createClient(name, ownerEmail)
	session := f.acceptInvitation(f.mailToken("invitation", ownerEmail))
	return client, session
}

// login inicia sesión con la contraseña de prueba.
func (f *fixture) login(email string) auth.LoginResult {
	f.t.Helper()
	result, err := f.access.Login(f.ctx, email, testPassword, f.request)
	if err != nil {
		f.t.Fatalf("el inicio de sesión de %s debía salir bien: %v", email, err)
	}
	return result
}

// enableTwoFactor activa la verificación en dos pasos del usuario de la sesión y devuelve su secreto.
func (f *fixture) enableTwoFactor(identity auth.Identity) string {
	f.t.Helper()
	setup, err := f.access.BeginTwoFactorSetup(f.ctx, identity, testPassword, "", f.request)
	if err != nil {
		f.t.Fatalf("no se pudo iniciar la activación de dos pasos: %v", err)
	}
	code, err := auth.CodeForSecret(setup.Secret, f.clock.Now())
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.access.ConfirmTwoFactorSetup(f.ctx, identity, code, f.request); err != nil {
		f.t.Fatalf("no se pudo confirmar la activación de dos pasos: %v", err)
	}
	return setup.Secret
}

// sessionValid dice si un token de sesión todavía da acceso.
func (f *fixture) sessionValid(token string) bool {
	f.t.Helper()
	_, err := f.access.ResolveSession(f.ctx, token, f.request)
	if err != nil && !errors.Is(err, auth.ErrNotAuthenticated) {
		f.t.Fatalf("no se pudo revisar la sesión: %v", err)
	}
	return err == nil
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

// exec ejecuta una sentencia con la conexión del dueño.
func (f *fixture) exec(sql string, arguments ...any) {
	f.t.Helper()
	if _, err := f.database.Owner.Pool().Exec(f.ctx, sql, arguments...); err != nil {
		f.t.Fatalf("no se pudo ejecutar la preparación de la prueba: %v", err)
	}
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

// mailToken saca el token del enlace del correo más reciente de un tipo para un destinatario.
func (f *fixture) mailToken(kind string, to string) string {
	f.t.Helper()
	return tokenOf(f.t, notifytest.LastText(f.ctx, f.t, f.database.Owner.Pool(), f.mail, kind, to))
}

// auditCount cuenta los registros de bitácora de una acción sobre una entidad.
func (f *fixture) auditCount(action string, entityID string) int {
	f.t.Helper()
	const query = `
		SELECT count(*)
		FROM audit_log
		WHERE action = $1
		  AND entity_id = $2`
	return f.count(query, action, entityID)
}

// expectFields comprueba que un error es de validación y que señala exactamente esos campos.
func expectFields(t *testing.T, err error, fields ...string) {
	t.Helper()
	var validation *platform.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("se esperaba un error de validación en %v y llegó: %v", fields, err)
	}
	if len(validation.Fields) != len(fields) {
		t.Fatalf("se esperaban problemas en %v y llegaron en %v", fields, validation.Fields)
	}
	for _, field := range fields {
		if validation.Fields[field] == "" {
			t.Errorf("faltó el problema del campo %q: %v", field, validation.Fields)
		}
	}
}

// expectConflict comprueba que un error es de operación que no aplica en el estado actual.
func expectConflict(t *testing.T, err error, context string) {
	t.Helper()
	var conflict *platform.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("%s: se esperaba un conflicto de estado y llegó: %v", context, err)
	}
	if conflict.Message == "" {
		t.Errorf("%s: el conflicto debe explicar el motivo", context)
	}
}

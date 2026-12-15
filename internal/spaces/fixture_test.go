package spaces_test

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
	"github.com/eliver-perez/konto/internal/spaces"
	"github.com/eliver-perez/konto/internal/testdb"
)

// Datos sintéticos de las pruebas de espacios.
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

// fixture reúne lo que necesita una prueba de espacios: la base temporal, los servicios de
// acceso, de plataforma y de espacios, un reloj propio y un superadministrador que da de
// alta a los clientes.
type fixture struct {
	t        *testing.T
	ctx      context.Context
	database *testdb.Database
	access   *auth.Service
	platform *platform.Service
	spaces   *spaces.Service
	mail     *notify.Queue
	clock    *fakeClock
	admin    platform.Actor
	request  auth.RequestInfo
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
		spaces:   spaces.NewService(database.App, clock.Now),
		mail:     mail,
		clock:    clock,
		request:  auth.RequestInfo{IP: netip.MustParseAddr("203.0.113.10"), UserAgent: testUserAgent},
	}
	f.admin = platform.Actor{UserID: f.createSuperadmin(adminEmail, "Raíz Admin"), IP: netip.MustParseAddr("203.0.113.10")}
	return f
}

// createSuperadmin da de alta un superadministrador como lo hace «konto admin», con la
// conexión del rol dueño, y acepta su invitación. Devuelve su identificador.
func (f *fixture) createSuperadmin(email string, name string) string {
	f.t.Helper()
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
	if err != nil {
		f.t.Fatalf("no se pudo crear al superadministrador %s: %v", email, err)
	}
	f.acceptInvitation(tokenOf(f.t, result.Link))
	return result.UserID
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

// mailToken saca el token del enlace del correo más reciente de un tipo para un destinatario.
func (f *fixture) mailToken(kind string, to string) string {
	f.t.Helper()
	return tokenOf(f.t, notifytest.LastText(f.ctx, f.t, f.database.Owner.Pool(), f.mail, kind, to))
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

// callerOf arma, con una sesión abierta, a quien hace una operación. La identidad se vuelve a
// leer de la base, como hace la API en cada petición.
func (f *fixture) callerOf(session auth.LoginResult) platform.Caller {
	f.t.Helper()
	identity, err := f.access.ResolveSession(f.ctx, session.Session.Token, f.request)
	if err != nil {
		f.t.Fatalf("la sesión debía seguir abierta: %v", err)
	}
	return platform.Caller{Identity: identity, IP: netip.MustParseAddr("203.0.113.20")}
}

// person es un usuario de las pruebas: su identificador y la sesión con la que opera.
type person struct {
	id      string
	email   string
	session auth.LoginResult
}

// newClient da de alta un cliente desde el panel y hace que su titular acepte la invitación.
func (f *fixture) newClient(name string, ownerName string, ownerEmail string) person {
	f.t.Helper()
	_, err := f.platform.CreateClient(f.ctx, f.admin, platform.ClientInput{
		Name:       name,
		OwnerName:  ownerName,
		OwnerEmail: ownerEmail,
	})
	if err != nil {
		f.t.Fatalf("no se pudo crear el cliente %s: %v", name, err)
	}
	session := f.acceptInvitation(f.mailToken("invitation", ownerEmail))
	return person{id: f.callerOf(session).Identity.UserID, email: ownerEmail, session: session}
}

// invite invita a un usuario al cliente del titular, sin que acepte todavía. Devuelve su
// identificador.
func (f *fixture) invite(owner person, name string, email string) string {
	f.t.Helper()
	user, err := f.platform.InviteClientUser(f.ctx, f.as(owner), platform.ClientUserInput{Name: name, Email: email})
	if err != nil {
		f.t.Fatalf("no se pudo invitar a %s: %v", email, err)
	}
	return user.ID
}

// join invita a un usuario al cliente del titular y hace que acepte su invitación.
func (f *fixture) join(owner person, name string, email string) person {
	f.t.Helper()
	id := f.invite(owner, name, email)
	session := f.acceptInvitation(f.mailToken("invitation", email))
	return person{id: id, email: email, session: session}
}

// as devuelve a un usuario de la prueba como quien llama a una operación, con su identidad
// recién leída de la base.
func (f *fixture) as(who person) platform.Caller {
	f.t.Helper()
	return f.callerOf(who.session)
}

// enableTwoFactor activa la verificación en dos pasos de un usuario de la prueba.
func (f *fixture) enableTwoFactor(who person) {
	f.t.Helper()
	identity := f.as(who).Identity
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
}

// createSpace crea un espacio con el titular del cliente.
func (f *fixture) createSpace(owner person, name string) spaces.Space {
	f.t.Helper()
	space, err := f.spaces.Create(f.ctx, f.as(owner), spaces.SpaceInput{Name: name})
	if err != nil {
		f.t.Fatalf("no se pudo crear el espacio %s: %v", name, err)
	}
	return space
}

// grant da a un usuario un rol en un espacio, operando como quien se indique.
func (f *fixture) grant(by person, space spaces.Space, to person, role spaces.Role) spaces.Member {
	f.t.Helper()
	member, err := f.spaces.SetMember(f.ctx, f.as(by), space.ID, to.id, spaces.MemberInput{Role: string(role)})
	if err != nil {
		f.t.Fatalf("no se pudo dar el rol %s en %s a %s: %v", role, space.Name, to.email, err)
	}
	return member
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

// auditCount cuenta los registros de la bitácora de un espacio con una acción sobre una entidad.
func (f *fixture) auditCount(space spaces.Space, action string, entityID string) int {
	f.t.Helper()
	const query = `
		SELECT count(*)
		FROM audit_log
		WHERE space_id = $1
		  AND action = $2
		  AND entity_id = $3`
	return f.count(query, space.ID, action, entityID)
}

// lastAudit devuelve el antes y el después (JSON) del registro más reciente de la bitácora de
// un espacio con una acción sobre una entidad, y quién lo hizo.
func (f *fixture) lastAudit(space spaces.Space, action string, entityID string) (before string, after string, userID string) {
	f.t.Helper()
	const query = `
		SELECT
			coalesce(before::text, ''),
			coalesce(after::text, ''),
			coalesce(user_id::text, '')
		FROM audit_log
		WHERE space_id = $1
		  AND action = $2
		  AND entity_id = $3
		ORDER BY created_at DESC, id DESC
		LIMIT 1`
	err := f.database.Owner.Pool().QueryRow(f.ctx, query, space.ID, action, entityID).Scan(&before, &after, &userID)
	if err != nil {
		f.t.Fatalf("no se encontró el registro %s de %s en la bitácora: %v", action, entityID, err)
	}
	return before, after, userID
}

// household es el escenario común de las pruebas: el cliente «Familia Robles» con sus tres
// usuarios y sus dos espacios, y otro cliente aparte.
//
//	Rosa   titular del cliente: Titular de todos los espacios.
//	Luis   Editor en «Casa» y Lector en «Negocio».
//	Carla  Titular (por rol) de «Negocio»; sin rol en «Casa».
//	Saúl   titular de otro cliente, con su propio espacio.
type household struct {
	rosa, luis, carla, saul person
	casa, negocio, ajeno    spaces.Space
}

// newHousehold arma el escenario común.
func (f *fixture) newHousehold() household {
	f.t.Helper()
	var h household
	h.rosa = f.newClient("Familia Robles", "Rosa Robles", "rosa@example.test")
	h.luis = f.join(h.rosa, "Luis Robles", "luis@example.test")
	h.carla = f.join(h.rosa, "Carla Robles", "carla@example.test")
	h.casa = f.createSpace(h.rosa, "Casa")
	h.negocio = f.createSpace(h.rosa, "Negocio")
	f.grant(h.rosa, h.casa, h.luis, spaces.RoleEditor)
	f.grant(h.rosa, h.negocio, h.luis, spaces.RoleViewer)
	f.grant(h.rosa, h.negocio, h.carla, spaces.RoleOwner)

	h.saul = f.newClient("Familia Soto", "Saúl Soto", "saul@example.test")
	h.ajeno = f.createSpace(h.saul, "Casa")
	return h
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

// expectIs comprueba que un error es el esperado.
func expectIs(t *testing.T, err error, want error, context string) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s: se esperaba «%v» y llegó: %v", context, want, err)
	}
}

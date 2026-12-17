package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/extract"
	"github.com/eliver-perez/konto/internal/files"
	"github.com/eliver-perez/konto/internal/httpapi"
	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/notify/notifytest"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/profiles"
	"github.com/eliver-perez/konto/internal/spaces"
	"github.com/eliver-perez/konto/internal/system"
	"github.com/eliver-perez/konto/internal/testdb"
)

// Datos sintéticos de las pruebas de la API.
const (
	testPassword   = "bicicleta-naranja-42"
	otherPassword  = "tortuga-morada-77-lenta"
	productionURL  = "https://konto.example.test"
	developmentURL = "http://localhost:5173"
	testUserAgent  = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Safari/605.1.15"
	adminEmail     = "raiz@example.test"
	browserAddress = "203.0.113.10:51000"
)

// linkTokenPattern extrae el token de un enlace de invitación o de restablecimiento.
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

// logBuffer junta lo que el servidor escribe en su registro, para revisar que no se le
// escapen secretos.
type logBuffer struct {
	mutex  sync.Mutex
	buffer bytes.Buffer
}

// Write agrega una línea al registro.
func (logs *logBuffer) Write(data []byte) (int, error) {
	logs.mutex.Lock()
	defer logs.mutex.Unlock()
	return logs.buffer.Write(data)
}

// String devuelve todo lo registrado.
func (logs *logBuffer) String() string {
	logs.mutex.Lock()
	defer logs.mutex.Unlock()
	return logs.buffer.String()
}

// settings son las variantes del servidor que una prueba puede pedir.
type settings struct {
	// development arma el servidor como en la Mac: cookies sin Secure y origen local.
	development bool
	// trustedProxies son los proxies de los que se acepta X-Forwarded-For.
	trustedProxies []netip.Prefix
	// static atiende lo que no es /api/.
	static http.Handler
	// probe agrega la ruta de sondeo de httpapi.NewWithProbe.
	probe bool
	// noMailServer arma los servicios como si no hubiera servidor de correo (D-049).
	noMailServer bool
	// dataDir es KONTO_DATA_DIR para el estado del sistema; vacío usa una carpeta temporal.
	dataDir string
}

// fixture reúne lo que necesita una prueba de la API: la base temporal, los servicios, un
// reloj propio y el manejador HTTP completo, armado como en el programa real.
type fixture struct {
	t        *testing.T
	ctx      context.Context
	database *testdb.Database
	access   *auth.Service
	platform *platform.Service
	// mail es la cola de correo de los servicios: con ella las pruebas descifran lo encolado.
	mail      *notify.Queue
	clock     *fakeClock
	handler   http.Handler
	publicURL string
	logs      *logBuffer
	// prefix es el prefijo de los nombres de las cookies: «__Host-» fuera de desarrollo.
	prefix string
	// files es el almacén de archivos subidos de la API y dataKey su llave maestra.
	files   *files.Store
	dataKey []byte
}

// newFixture arma el servidor como en producción. La prueba se omite si no hay base local.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	return newFixtureWith(t, settings{})
}

// newFixtureWith arma el servidor con las variantes pedidas.
func newFixtureWith(t *testing.T, options settings) *fixture {
	t.Helper()
	database := testdb.New(t)
	clock := &fakeClock{current: time.Date(2026, time.December, 14, 18, 0, 0, 0, time.UTC)}
	publicURL, prefix := productionURL, "__Host-"
	if options.development {
		publicURL, prefix = developmentURL, ""
	}
	dataKey := bytes.Repeat([]byte{7}, 32)
	mail, err := notify.NewQueue(dataKey)
	if err != nil {
		t.Fatalf("no se pudo crear la cola de correo: %v", err)
	}
	access, err := auth.NewService(auth.Options{
		Database:   database.App,
		DataKey:    dataKey,
		Mail:       mail,
		PublicURL:  publicURL,
		HashParams: fastHash,
		Clock:      clock.Now,
	})
	if err != nil {
		t.Fatalf("no se pudo crear el servicio de acceso: %v", err)
	}
	logs := &logBuffer{}
	services := platform.NewService(database.App, access, mail, clock.Now)
	if options.noMailServer {
		services.WithoutMailServer()
	}
	build := httpapi.New
	if options.probe {
		build = httpapi.NewWithProbe
	}
	spacesService := spaces.NewService(database.App, clock.Now)
	systemSettings := system.Settings{Env: "test", DataDir: options.dataDir, MailDelivery: "smtp", SMTPServer: "smtp.example.test:587"}
	if systemSettings.DataDir == "" {
		systemSettings.DataDir = t.TempDir()
	}
	if options.noMailServer {
		systemSettings.MailDelivery, systemSettings.SMTPServer = "none", ""
	}
	store, err := files.NewStore(t.TempDir(), dataKey)
	if err != nil {
		t.Fatalf("no se pudo crear el almacén de archivos: %v", err)
	}
	handler, err := build(httpapi.Options{
		Access:   access,
		Platform: services,
		Spaces:   spacesService,
		Ledger:   ledger.NewService(spacesService, clock.Now),
		Files:    store,
		Profiles: profiles.NewService(profiles.Options{
			Database: database.App,
			Extract:  extract.Options{TempDir: t.TempDir()},
			Clock:    clock.Now,
		}),
		System:         system.New(systemSettings, database.App, clock.Now),
		Database:       database.App,
		Logger:         slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		PublicURL:      publicURL,
		Development:    options.development,
		TrustedProxies: options.trustedProxies,
		Static:         options.static,
		Clock:          clock.Now,
	})
	if err != nil {
		t.Fatalf("no se pudo armar la API: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)

	return &fixture{
		files:     store,
		dataKey:   dataKey,
		t:         t,
		ctx:       ctx,
		database:  database,
		access:    access,
		platform:  services,
		mail:      mail,
		clock:     clock,
		handler:   handler,
		publicURL: publicURL,
		logs:      logs,
		prefix:    prefix,
	}
}

// browser imita a un navegador: guarda las cookies que le entrega el servidor, manda el
// encabezado Origin y, como hace el frontend, el token CSRF de la última sesión que vio.
type browser struct {
	f *fixture
	// cookies son las cookies guardadas, por nombre.
	cookies map[string]string
	// csrf es el token que se manda en X-CSRF-Token. Vacío no manda el encabezado.
	csrf string
	// origin es el valor del encabezado Origin en las peticiones que modifican datos. Vacío
	// no lo manda.
	origin string
	// remote es la dirección desde la que se conecta.
	remote string
	// userAgent identifica al navegador.
	userAgent string
	// contentType es el tipo del cuerpo de las peticiones.
	contentType string
	// headers son encabezados adicionales para todas las peticiones.
	headers map[string]string
}

// newBrowser devuelve un navegador sin cookies que abre Konto en su dirección pública.
func (f *fixture) newBrowser() *browser {
	return &browser{
		f:           f,
		cookies:     map[string]string{},
		origin:      f.publicURL,
		remote:      browserAddress,
		userAgent:   testUserAgent,
		contentType: "application/json",
		headers:     map[string]string{},
	}
}

// response es la respuesta del servidor a una petición de prueba.
type response struct {
	t       *testing.T
	summary string
	status  int
	header  http.Header
	body    []byte
	cookies []*http.Cookie
}

// apiError es el contenido de un error de la API.
type apiError struct {
	Code          string            `json:"code"`
	Message       string            `json:"message"`
	Fields        map[string]string `json:"fields"`
	RetryAfter    int               `json:"retry_after"`
	SessionClosed bool              `json:"session_closed"`
	RequestID     string            `json:"request_id"`
}

// do hace una petición. body puede ser nil, un texto (se manda tal cual) o cualquier valor
// (se manda como JSON).
func (b *browser) do(method string, path string, body any) *response {
	b.f.t.Helper()
	var reader io.Reader
	switch typed := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(typed)
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			b.f.t.Fatalf("no se pudo preparar el cuerpo de la petición: %v", err)
		}
		reader = bytes.NewReader(encoded)
	}

	request := httptest.NewRequest(method, path, reader).WithContext(b.f.ctx)
	request.RemoteAddr = b.remote
	request.Header.Set("User-Agent", b.userAgent)
	if body != nil && b.contentType != "" {
		request.Header.Set("Content-Type", b.contentType)
	}
	if method != http.MethodGet && method != http.MethodHead && b.origin != "" {
		request.Header.Set("Origin", b.origin)
	}
	if b.csrf != "" {
		request.Header.Set("X-CSRF-Token", b.csrf)
	}
	for name, value := range b.cookies {
		request.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	for name, value := range b.headers {
		request.Header.Set(name, value)
	}

	recorder := httptest.NewRecorder()
	b.f.handler.ServeHTTP(recorder, request)
	result := recorder.Result()
	defer result.Body.Close()
	content, err := io.ReadAll(result.Body)
	if err != nil {
		b.f.t.Fatalf("no se pudo leer la respuesta: %v", err)
	}

	answer := &response{
		t:       b.f.t,
		summary: method + " " + path,
		status:  result.StatusCode,
		header:  result.Header,
		body:    content,
		cookies: result.Cookies(),
	}
	for _, cookie := range answer.cookies {
		if cookie.MaxAge < 0 || cookie.Value == "" {
			delete(b.cookies, cookie.Name)
		} else {
			b.cookies[cookie.Name] = cookie.Value
		}
	}
	// Como el frontend: el token CSRF es el del último estado de sesión recibido.
	var state struct {
		CSRFToken *string `json:"csrf_token"`
	}
	if json.Unmarshal(content, &state) == nil && state.CSRFToken != nil {
		b.csrf = *state.CSRFToken
	}
	return answer
}

// get hace una petición GET.
func (b *browser) get(path string) *response {
	b.f.t.Helper()
	return b.do(http.MethodGet, path, nil)
}

// post hace una petición POST con cuerpo JSON (o sin cuerpo si body es nil).
func (b *browser) post(path string, body any) *response {
	b.f.t.Helper()
	return b.do(http.MethodPost, path, body)
}

// cookie devuelve el valor guardado de una cookie de Konto, por su nombre sin prefijo.
func (b *browser) cookie(name string) string {
	return b.cookies[b.f.prefix+name]
}

// expect comprueba el estado de la respuesta y la devuelve.
func (answer *response) expect(status int) *response {
	answer.t.Helper()
	if answer.status != status {
		answer.t.Fatalf("%s: se esperaba el estado %d y llegó %d: %s", answer.summary, status, answer.status, answer.body)
	}
	return answer
}

// decode lee el cuerpo JSON de la respuesta sobre destination.
func (answer *response) decode(destination any) {
	answer.t.Helper()
	if err := json.Unmarshal(answer.body, destination); err != nil {
		answer.t.Fatalf("%s: la respuesta no es el JSON esperado: %v: %s", answer.summary, err, answer.body)
	}
}

// expectError comprueba que la respuesta es un error de la API con ese estado y ese código,
// y devuelve su contenido.
func (answer *response) expectError(status int, code string) apiError {
	answer.t.Helper()
	var body struct {
		Error apiError `json:"error"`
	}
	if err := json.Unmarshal(answer.body, &body); err != nil {
		answer.t.Fatalf("%s: se esperaba un error en JSON y llegó: %d %s", answer.summary, answer.status, answer.body)
	}
	if answer.status != status || body.Error.Code != code {
		answer.t.Fatalf("%s: se esperaba %d %s y llegó %d: %s", answer.summary, status, code, answer.status, answer.body)
	}
	if body.Error.Message == "" {
		answer.t.Errorf("%s: el error debe traer un mensaje para el usuario", answer.summary)
	}
	if content := answer.header.Get("Content-Type"); content != "application/json; charset=utf-8" {
		answer.t.Errorf("%s: el error debe ser JSON y su tipo es %q", answer.summary, content)
	}
	return body.Error
}

// setCookie devuelve la cookie de Konto que esta respuesta entregó o borró, por su nombre
// sin prefijo, o nil si la respuesta no la toca.
func (answer *response) setCookie(prefix string, name string) *http.Cookie {
	for _, cookie := range answer.cookies {
		if cookie.Name == prefix+name {
			return cookie
		}
	}
	return nil
}

// sessionState es el estado de sesión que devuelve la API.
type sessionState struct {
	Authenticated       bool   `json:"authenticated"`
	PendingTwoFactor    bool   `json:"pending_two_factor"`
	MustEnableTwoFactor bool   `json:"must_enable_two_factor"`
	CSRFToken           string `json:"csrf_token"`
	User                *struct {
		ID                string `json:"id"`
		Email             string `json:"email"`
		Name              string `json:"name"`
		IsSuperadmin      bool   `json:"is_superadmin"`
		IsClientOwner     bool   `json:"is_client_owner"`
		TwoFactorEnabled  bool   `json:"two_factor_enabled"`
		TwoFactorRequired bool   `json:"two_factor_required"`
	} `json:"user"`
	Client *struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Timezone string `json:"timezone"`
	} `json:"client"`
}

// session pide el estado de la sesión del navegador.
func (b *browser) session() sessionState {
	b.f.t.Helper()
	var state sessionState
	b.get("/api/v1/auth/session").expect(http.StatusOK).decode(&state)
	return state
}

// login manda el correo y la contraseña.
func (b *browser) login(email string, password string) *response {
	b.f.t.Helper()
	return b.post("/api/v1/auth/login", map[string]string{"email": email, "password": password})
}

// mustLogin inicia sesión y devuelve el estado resultante.
func (b *browser) mustLogin(email string, password string) sessionState {
	b.f.t.Helper()
	var state sessionState
	b.login(email, password).expect(http.StatusOK).decode(&state)
	return state
}

// sendCode manda el código del segundo paso.
func (b *browser) sendCode(code string, remember bool) *response {
	b.f.t.Helper()
	return b.post("/api/v1/auth/login/2fa", map[string]any{"code": code, "remember": remember})
}

// loginWithCode inicia sesión con contraseña y código de la app autenticadora.
func (b *browser) loginWithCode(email string, secret string, remember bool) sessionState {
	b.f.t.Helper()
	if state := b.mustLogin(email, testPassword); !state.PendingTwoFactor {
		b.f.t.Fatalf("se esperaba que el acceso de %s pidiera el código: %+v", email, state)
	}
	var state sessionState
	b.sendCode(b.f.nextCode(secret), remember).expect(http.StatusOK).decode(&state)
	if !state.Authenticated {
		b.f.t.Fatalf("el código correcto debía completar el acceso: %+v", state)
	}
	return state
}

// logout cierra la sesión del navegador.
func (b *browser) logout() {
	b.f.t.Helper()
	b.post("/api/v1/auth/logout", nil).expect(http.StatusNoContent)
}

// accept acepta una invitación con la contraseña de prueba: el navegador queda con la sesión
// iniciada.
func (b *browser) accept(token string) sessionState {
	b.f.t.Helper()
	var state sessionState
	b.post("/api/v1/auth/invitation/accept", map[string]string{"token": token, "password": testPassword}).
		expect(http.StatusOK).
		decode(&state)
	if !state.Authenticated {
		b.f.t.Fatalf("aceptar la invitación debía iniciar la sesión: %+v", state)
	}
	return state
}

// enableTwoFactor activa la verificación en dos pasos por la API, como en Mi cuenta.
// Devuelve el secreto y los códigos de recuperación.
func (b *browser) enableTwoFactor() (secret string, recoveryCodes []string) {
	b.f.t.Helper()
	var setup struct {
		Secret string `json:"secret"`
		URI    string `json:"uri"`
		QRPNG  string `json:"qr_png"`
	}
	b.post("/api/v1/account/2fa/setup", map[string]string{"password": testPassword}).
		expect(http.StatusOK).
		decode(&setup)
	var enabled struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	b.post("/api/v1/account/2fa/enable", map[string]string{"code": b.f.nextCode(setup.Secret)}).
		expect(http.StatusOK).
		decode(&enabled)
	return setup.Secret, enabled.RecoveryCodes
}

// nextCode devuelve un código válido de la app autenticadora. Antes adelanta el reloj un
// periodo, porque un código ya usado no se acepta dos veces.
func (f *fixture) nextCode(secret string) string {
	f.t.Helper()
	f.clock.Advance(30 * time.Second)
	code, err := auth.CodeForSecret(secret, f.clock.Now())
	if err != nil {
		f.t.Fatalf("no se pudo calcular el código: %v", err)
	}
	return code
}

// wrongCode devuelve un código de seis dígitos que no es el vigente.
func (f *fixture) wrongCode(secret string) string {
	f.t.Helper()
	code, err := auth.CodeForSecret(secret, f.clock.Now().Add(-24*time.Hour))
	if err != nil {
		f.t.Fatalf("no se pudo calcular el código: %v", err)
	}
	return code
}

// superadminToken da de alta un superadministrador como lo hace «konto admin», con la
// conexión del rol dueño, y devuelve el token de su invitación.
func (f *fixture) superadminToken(email string, name string) string {
	f.t.Helper()
	var result platform.SuperadminResult
	err := f.database.Owner.InPlatform(f.ctx, func(tx pgx.Tx) error {
		var err error
		result, err = platform.CreateSuperadmin(f.ctx, tx, platform.SuperadminInput{
			Email:     email,
			Name:      name,
			Operator:  "pruebas",
			PublicURL: f.publicURL,
			Now:       f.clock.Now(),
		})
		return err
	})
	if err != nil {
		f.t.Fatalf("no se pudo crear al superadministrador %s: %v", email, err)
	}
	return tokenOf(f.t, result.Link)
}

// adminBrowser devuelve un navegador con la sesión de un superadministrador que ya tiene
// activa la verificación en dos pasos, y el secreto de su app autenticadora.
func (f *fixture) adminBrowser() (*browser, string) {
	f.t.Helper()
	b := f.newBrowser()
	b.accept(f.superadminToken(adminEmail, "Raíz Admin"))
	secret, _ := b.enableTwoFactor()
	return b, secret
}

// clientView es un cliente como lo devuelve el panel.
type clientView struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Status        string `json:"status"`
	MaxExtraUsers int    `json:"max_extra_users"`
	Timezone      string `json:"timezone"`
	OwnerID       string `json:"owner_id"`
	OwnerName     string `json:"owner_name"`
	OwnerEmail    string `json:"owner_email"`
	OwnerStatus   string `json:"owner_status"`
	UserCount     int    `json:"user_count"`
}

// userView es un usuario como lo devuelve el panel.
type userView struct {
	ID               string     `json:"id"`
	ClientID         string     `json:"client_id"`
	ClientName       string     `json:"client_name"`
	Email            string     `json:"email"`
	Name             string     `json:"name"`
	Status           string     `json:"status"`
	IsSuperadmin     bool       `json:"is_superadmin"`
	IsClientOwner    bool       `json:"is_client_owner"`
	TwoFactorEnabled bool       `json:"two_factor_enabled"`
	Locked           bool       `json:"locked"`
	LockedUntil      *time.Time `json:"locked_until"`
	ActiveSessions   int        `json:"active_sessions"`
}

// createClient da de alta un cliente con su titular desde el panel.
func (f *fixture) createClient(admin *browser, name string, ownerEmail string) clientView {
	f.t.Helper()
	var client clientView
	admin.post("/api/v1/admin/clients", map[string]any{
		"name":        name,
		"owner_name":  "Titular de " + name,
		"owner_email": ownerEmail,
	}).expect(http.StatusCreated).decode(&client)
	return client
}

// ownerBrowser da de alta un cliente y devuelve un navegador con la sesión de su titular,
// que acepta la invitación que le llegó por correo.
func (f *fixture) ownerBrowser(admin *browser, name string, ownerEmail string) (*browser, clientView) {
	f.t.Helper()
	client := f.createClient(admin, name, ownerEmail)
	b := f.newBrowser()
	b.remote = "198.51.100.20:40000"
	b.accept(f.mailToken("invitation", ownerEmail))
	return b, client
}

// joinClient hace que el titular invite a un usuario a su cliente desde la configuración del
// cliente y devuelve un navegador con la sesión de ese usuario, que acepta su invitación.
func (f *fixture) joinClient(owner *browser, name string, email string) *browser {
	f.t.Helper()
	owner.post("/api/v1/client/users", map[string]string{"name": name, "email": email}).expect(http.StatusCreated)
	b := f.newBrowser()
	b.remote = "198.51.100.30:40000"
	b.accept(f.mailToken("invitation", email))
	return b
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

// count devuelve el resultado de una consulta de conteo hecha con la conexión del dueño.
func (f *fixture) count(sql string, arguments ...any) int {
	f.t.Helper()
	var total int
	if err := f.database.Owner.Pool().QueryRow(f.ctx, sql, arguments...).Scan(&total); err != nil {
		f.t.Fatalf("no se pudo contar: %v", err)
	}
	return total
}

// exec ejecuta una sentencia con la conexión del dueño, para preparar datos de una prueba.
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

// auditCount cuenta los registros de bitácora de una acción.
func (f *fixture) auditCount(action string) int {
	f.t.Helper()
	const query = `
		SELECT count(*)
		FROM audit_log
		WHERE action = $1`
	return f.count(query, action)
}

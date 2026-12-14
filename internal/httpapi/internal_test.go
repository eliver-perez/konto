package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/auth"
)

// Estas pruebas no usan la base de datos: revisan las piezas del middleware una por una.

// bareServer arma un servidor sin servicios, suficiente para probar el middleware.
func bareServer(development bool, origin string, proxies ...string) *Server {
	server := &Server{
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		origin:      origin,
		development: development,
		clock:       time.Now,
	}
	for _, proxy := range proxies {
		server.trustedProxies = append(server.trustedProxies, netip.MustParsePrefix(proxy))
	}
	return server
}

// TestOriginOf comprueba cómo se normaliza un origen: minúsculas y sin el puerto por omisión.
func TestOriginOf(t *testing.T) {
	cases := map[string]string{
		"https://konto.example.test":      "https://konto.example.test",
		"https://Konto.Example.test":      "https://konto.example.test",
		"https://konto.example.test:443":  "https://konto.example.test",
		"https://konto.example.test:8443": "https://konto.example.test:8443",
		"http://localhost:5173":           "http://localhost:5173",
		"http://127.0.0.1:80":             "http://127.0.0.1",
	}
	for address, want := range cases {
		got, err := originOf(address)
		if err != nil {
			t.Errorf("originOf(%q) no debía fallar: %v", address, err)
			continue
		}
		if got != want {
			t.Errorf("originOf(%q) = %q, se esperaba %q", address, got, want)
		}
	}
	for _, address := range []string{"", "konto.example.test", "ftp://konto.example.test", "https://"} {
		if _, err := originOf(address); err == nil {
			t.Errorf("originOf(%q) debía fallar", address)
		}
	}
}

// TestOriginAllowed comprueba qué peticiones se consideran del propio Konto, en producción y en
// desarrollo, según Origin y Sec-Fetch-Site.
func TestOriginAllowed(t *testing.T) {
	production := bareServer(false, "https://konto.example.test")
	development := bareServer(true, "http://localhost:5173")

	cases := []struct {
		name    string
		server  *Server
		origin  string
		fetch   string
		allowed bool
	}{
		{"el propio Konto", production, "https://konto.example.test", "", true},
		{"el propio Konto en mayúsculas", production, "HTTPS://KONTO.EXAMPLE.TEST", "", true},
		{"otro sitio", production, "https://malo.example.test", "", false},
		{"un subdominio", production, "https://x.konto.example.test", "", false},
		{"el mismo dominio por http", production, "http://konto.example.test", "", false},
		{"otro puerto", production, "https://konto.example.test:8443", "", false},
		{"origen nulo", production, "null", "", false},
		{"servidor local en producción", production, "http://localhost:5173", "", false},
		{"sin origen ni Sec-Fetch-Site", production, "", "", false},
		{"sin origen, misma procedencia", production, "", "same-origin", true},
		{"sin origen, mismo sitio", production, "", "same-site", false},
		{"sin origen, otro sitio", production, "", "cross-site", false},
		{"Vite en desarrollo", development, "http://localhost:5173", "", true},
		{"la API directa en desarrollo", development, "http://127.0.0.1:8720", "", true},
		{"IPv6 local en desarrollo", development, "http://[::1]:5173", "", true},
		{"otro sitio en desarrollo", development, "https://malo.example.test", "", false},
		{"local con https en desarrollo", development, "https://localhost:5173", "", false},
		{"dominio que empieza con localhost", development, "http://localhost.malo.example.test", "", false},
	}
	for _, test := range cases {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		if test.origin != "" {
			request.Header.Set("Origin", test.origin)
		}
		if test.fetch != "" {
			request.Header.Set("Sec-Fetch-Site", test.fetch)
		}
		if got := test.server.originAllowed(request); got != test.allowed {
			t.Errorf("%s: originAllowed = %v, se esperaba %v", test.name, got, test.allowed)
		}
	}
}

// TestClientIP comprueba de dónde sale la dirección del cliente con y sin proxies de confianza.
func TestClientIP(t *testing.T) {
	direct := bareServer(false, "https://konto.example.test")
	proxied := bareServer(false, "https://konto.example.test", "127.0.0.1/32", "10.0.0.0/8")

	cases := []struct {
		name      string
		server    *Server
		remote    string
		forwarded []string
		want      string
	}{
		{"conexión directa", direct, "203.0.113.9:4000", nil, "203.0.113.9"},
		{"sin proxies de confianza se ignora el encabezado", direct, "203.0.113.9:4000", []string{"198.51.100.1"}, "203.0.113.9"},
		{"un extraño no puede inventar su dirección", proxied, "203.0.113.9:4000", []string{"198.51.100.1"}, "203.0.113.9"},
		{"detrás del proxy", proxied, "127.0.0.1:4000", []string{"198.51.100.1"}, "198.51.100.1"},
		{"lo que está a la izquierda no cuenta", proxied, "127.0.0.1:4000", []string{"1.2.3.4, 198.51.100.1"}, "198.51.100.1"},
		{"dos proxies de confianza", proxied, "127.0.0.1:4000", []string{"198.51.100.1, 10.1.2.3"}, "198.51.100.1"},
		{"varios encabezados", proxied, "127.0.0.1:4000", []string{"1.2.3.4", "198.51.100.1"}, "198.51.100.1"},
		{"todo es de confianza", proxied, "127.0.0.1:4000", []string{"10.1.2.3"}, "10.1.2.3"},
		{"proxy sin encabezado", proxied, "127.0.0.1:4000", nil, "127.0.0.1"},
		{"valor que no es dirección", proxied, "127.0.0.1:4000", []string{"198.51.100.1, basura"}, "127.0.0.1"},
		{"basura a la izquierda", proxied, "127.0.0.1:4000", []string{"basura, 10.1.2.3"}, "10.1.2.3"},
		{"IPv4 envuelta en IPv6", direct, "[::ffff:203.0.113.9]:4000", nil, "203.0.113.9"},
		{"proxy con IPv4 envuelta", proxied, "[::ffff:127.0.0.1]:4000", []string{"198.51.100.1"}, "198.51.100.1"},
		{"IPv6", direct, "[2001:db8::1]:4000", nil, "2001:db8::1"},
		{"IPv6 detrás del proxy", proxied, "127.0.0.1:4000", []string{"2001:db8::7"}, "2001:db8::7"},
	}
	for _, test := range cases {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = test.remote
		for _, value := range test.forwarded {
			request.Header.Add("X-Forwarded-For", value)
		}
		if got := test.server.clientIP(request).String(); got != test.want {
			t.Errorf("%s: clientIP = %s, se esperaba %s", test.name, got, test.want)
		}
	}

	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "no es una dirección"
	if got := direct.clientIP(request); got.IsValid() {
		t.Errorf("una dirección remota ilegible debe dar la dirección cero, y dio %s", got)
	}
}

// TestSecurityHeadersByEnvironment comprueba los encabezados de seguridad de cada entorno: HSTS solo
// fuera de desarrollo.
func TestSecurityHeadersByEnvironment(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	always := map[string]string{
		"Content-Security-Policy":      contentSecurityPolicy,
		"X-Content-Type-Options":       "nosniff",
		"Referrer-Policy":              "same-origin",
		"Permissions-Policy":           permissionsPolicy,
		"X-Frame-Options":              "DENY",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
	}
	for _, development := range []bool{false, true} {
		server := bareServer(development, "https://konto.example.test")
		recorder := httptest.NewRecorder()
		server.securityHeaders(next).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
		for name, want := range always {
			if got := recorder.Header().Get(name); got != want {
				t.Errorf("desarrollo=%v: %s = %q, se esperaba %q", development, name, got, want)
			}
		}
		hsts := recorder.Header().Get("Strict-Transport-Security")
		if development && hsts != "" {
			t.Errorf("en desarrollo no debe mandarse Strict-Transport-Security, y llegó %q", hsts)
		}
		if !development && hsts != strictTransportSecurity {
			t.Errorf("fuera de desarrollo falta Strict-Transport-Security: %q", hsts)
		}
	}
}

// TestContentSecurityPolicyIsStrict comprueba que la política de contenido no admite código en línea
// ni de otros dominios.
func TestContentSecurityPolicyIsStrict(t *testing.T) {
	// La política no debe abrir la puerta a scripts ni estilos en línea o de otros dominios.
	for _, forbidden := range []string{"unsafe-inline", "unsafe-eval", "http:", "https:", "*"} {
		if strings.Contains(contentSecurityPolicy, forbidden) {
			t.Errorf("la política de contenido no debe incluir %q: %s", forbidden, contentSecurityPolicy)
		}
	}
	for _, required := range []string{"default-src 'self'", "script-src 'self'", "style-src 'self'", "frame-ancestors 'none'", "object-src 'none'", "base-uri 'self'", "form-action 'self'"} {
		if !strings.Contains(contentSecurityPolicy, required) {
			t.Errorf("a la política de contenido le falta %q: %s", required, contentSecurityPolicy)
		}
	}
}

// TestBusyAndLockedResponses comprueba dos respuestas que el frontend distingue por su
// contenido. Con demasiadas contraseñas en fila para verificarse se responde 503 con el
// tiempo de espera, no un error interno. Y un bloqueo solo dice que la sesión quedó cerrada
// cuando de verdad se cerró.
func TestBusyAndLockedResponses(t *testing.T) {
	now := time.Date(2026, time.December, 14, 18, 0, 0, 0, time.UTC)
	server := bareServer(false, "https://konto.example.test")
	server.clock = func() time.Time { return now }
	answer := func(err error) (*httptest.ResponseRecorder, errorDetail) {
		t.Helper()
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		server.writeServiceError(recorder, request, err, passwordField{})
		var body errorBody
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatalf("la respuesta debe ser JSON: %v: %s", err, recorder.Body.String())
		}
		return recorder, body.Error
	}

	// El error puede llegar envuelto por el servicio que lo recibió.
	busy, detail := answer(fmt.Errorf("acceso: no se pudo verificar la contraseña: %w", auth.ErrBusy))
	if busy.Code != http.StatusServiceUnavailable || detail.Code != codeUnavailable {
		t.Errorf("con el servidor ocupado se responde 503 unavailable: %d %+v", busy.Code, detail)
	}
	if busy.Header().Get("Retry-After") != "5" || detail.Message == "" || detail.RequestID != "" {
		t.Errorf("la respuesta dice cuándo reintentar y no es un error interno: %q %+v", busy.Header().Get("Retry-After"), detail)
	}

	closed, detail := answer(&auth.LockedError{Until: now.Add(10 * time.Minute), SessionClosed: true})
	if closed.Code != http.StatusTooManyRequests || detail.Code != codeAccountLocked {
		t.Errorf("un bloqueo responde 429 account_locked: %d %+v", closed.Code, detail)
	}
	if !detail.SessionClosed || detail.RetryAfter != 600 || closed.Header().Get("Retry-After") != "600" {
		t.Errorf("el bloqueo que cerró la sesión lo avisa, con el tiempo que falta: %+v", detail)
	}

	open, detail := answer(&auth.LockedError{Until: now.Add(10 * time.Minute)})
	if detail.SessionClosed || strings.Contains(open.Body.String(), "session_closed") {
		t.Errorf("un bloqueo que no cerró la sesión no debe decirlo: %s", open.Body.String())
	}
}

// TestRecovererAnswersWithAPIError comprueba que un pánico se convierte en un error 500 con el
// formato de la API y que su detalle queda en el registro, no en la respuesta.
func TestRecovererAnswersWithAPIError(t *testing.T) {
	var logs bytes.Buffer
	server := bareServer(false, "https://konto.example.test")
	server.logger = slog.New(slog.NewJSONHandler(&logs, nil))

	handler := server.requestLog(server.recoverer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("algo salió mal: secreto-interno")
	})))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/algo", nil))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("un pánico debe responder 500, y respondió %d", recorder.Code)
	}
	var body errorBody
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("la respuesta debe ser JSON: %v: %s", err, recorder.Body.String())
	}
	if body.Error.Code != codeInternal || body.Error.RequestID == "" {
		t.Errorf("el error debe ser internal_error con identificador de petición: %+v", body.Error)
	}
	if body.Error.RequestID != recorder.Header().Get("X-Request-Id") {
		t.Errorf("el identificador del cuerpo y el del encabezado deben coincidir")
	}
	if strings.Contains(recorder.Body.String(), "secreto-interno") {
		t.Errorf("el detalle del pánico no debe salir al usuario: %s", recorder.Body.String())
	}
	if !strings.Contains(logs.String(), "secreto-interno") || !strings.Contains(logs.String(), body.Error.RequestID) {
		t.Errorf("el pánico debe quedar en el registro con su identificador: %s", logs.String())
	}
}

// TestRecovererKeepsStartedResponse comprueba que un pánico después de empezar a responder no
// escribe un segundo cuerpo encima de la respuesta.
func TestRecovererKeepsStartedResponse(t *testing.T) {
	server := bareServer(false, "https://konto.example.test")
	handler := server.requestLog(server.recoverer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("mitad"))
		panic("tarde")
	})))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/algo", nil))
	if recorder.Code != http.StatusAccepted || recorder.Body.String() != "mitad" {
		t.Errorf("una respuesta ya empezada no se debe reescribir: %d %q", recorder.Code, recorder.Body.String())
	}
}

// TestRequestLogOmitsQueryAndHeaders comprueba que el registro de peticiones nunca anota parámetros
// ni encabezados, que pueden traer tokens.
func TestRequestLogOmitsQueryAndHeaders(t *testing.T) {
	var logs bytes.Buffer
	server := bareServer(false, "https://konto.example.test")
	server.logger = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	handler := server.requestLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	request := httptest.NewRequest(http.MethodGet, "/api/v1/algo?token=valor-secreto", nil)
	request.RemoteAddr = "203.0.113.9:4000"
	request.Header.Set("Cookie", "konto_session=cookie-secreta")
	request.Header.Set("X-Request-Id", "impuesto-por-el-cliente")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	var entry map[string]any
	if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
		t.Fatalf("el registro debe traer una línea JSON: %v: %s", err, logs.String())
	}
	if entry["path"] != "/api/v1/algo" || entry["method"] != "GET" || entry["status"] != float64(http.StatusTeapot) || entry["ip"] != "203.0.113.9" {
		t.Errorf("el registro no describe la petición: %v", entry)
	}
	for _, secret := range []string{"valor-secreto", "cookie-secreta"} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("el registro no debe traer %q: %s", secret, logs.String())
		}
	}
	id := recorder.Header().Get("X-Request-Id")
	if len(id) != 16 || id == "impuesto-por-el-cliente" {
		t.Errorf("el identificador de la petición lo pone el servidor: %q", id)
	}
}

// TestDecodeJSONIsStrict comprueba que el cuerpo de una petición debe ser JSON, de tipo correcto, sin
// campos desconocidos y de tamaño limitado.
func TestDecodeJSONIsStrict(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}
	cases := []struct {
		name        string
		contentType string
		body        string
		status      int
		code        string
	}{
		{"correcto", "application/json", `{"name":"a"}`, 0, ""},
		{"con charset", "application/json; charset=utf-8", `{"name":"a"}`, 0, ""},
		{"sin tipo", "", `{"name":"a"}`, http.StatusUnsupportedMediaType, codeUnsupportedMedia},
		{"formulario", "application/x-www-form-urlencoded", `name=a`, http.StatusUnsupportedMediaType, codeUnsupportedMedia},
		{"texto", "text/plain", `{"name":"a"}`, http.StatusUnsupportedMediaType, codeUnsupportedMedia},
		{"campo desconocido", "application/json", `{"name":"a","otro":1}`, http.StatusBadRequest, codeInvalidJSON},
		{"tipo equivocado", "application/json", `{"name":7}`, http.StatusBadRequest, codeInvalidJSON},
		{"mal formado", "application/json", `{"name":`, http.StatusBadRequest, codeInvalidJSON},
		{"vacío", "application/json", ``, http.StatusBadRequest, codeInvalidJSON},
		{"datos de más", "application/json", `{"name":"a"}{"name":"b"}`, http.StatusBadRequest, codeInvalidJSON},
		{"demasiado grande", "application/json", `{"name":"` + strings.Repeat("a", maxBodyBytes) + `"}`, http.StatusRequestEntityTooLarge, codeBodyTooLarge},
	}
	for _, test := range cases {
		request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(test.body))
		if test.contentType != "" {
			request.Header.Set("Content-Type", test.contentType)
		}
		recorder := httptest.NewRecorder()
		var destination payload
		ok := decodeJSON(recorder, request, &destination)
		if test.status == 0 {
			if !ok || destination.Name != "a" {
				t.Errorf("%s: debía aceptarse: ok=%v %+v %s", test.name, ok, destination, recorder.Body.String())
			}
			continue
		}
		if ok {
			t.Errorf("%s: debía rechazarse", test.name)
			continue
		}
		var body errorBody
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Errorf("%s: el rechazo debe ser JSON: %v", test.name, err)
			continue
		}
		if recorder.Code != test.status || body.Error.Code != test.code || body.Error.Message == "" {
			t.Errorf("%s: se esperaba %d %s y llegó %d %+v", test.name, test.status, test.code, recorder.Code, body.Error)
		}
	}
}

// TestFieldCheck comprueba el validador de campos: junta los problemas y responde un solo error con
// el mensaje de cada campo.
func TestFieldCheck(t *testing.T) {
	var check fieldCheck
	check.text("name", "  Ana  ")
	check.secret("password", "   ")
	check.oneOf("status", "active", "", "active")
	recorder := httptest.NewRecorder()
	if !check.ok(recorder) || recorder.Body.Len() != 0 {
		t.Fatalf("no debía haber problemas: %v", check.fields)
	}

	check = fieldCheck{}
	check.text("name", "   ")
	check.secret("password", "")
	check.oneOf("status", "raro", "", "active")
	check.add("name", "segundo mensaje")
	recorder = httptest.NewRecorder()
	if check.ok(recorder) {
		t.Fatal("debía haber problemas")
	}
	var body errorBody
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != http.StatusBadRequest || body.Error.Code != codeValidation || len(body.Error.Fields) != 3 {
		t.Errorf("se esperaban tres campos con problema: %d %+v", recorder.Code, body.Error)
	}
	if body.Error.Fields["name"] != "Este dato es obligatorio." {
		t.Errorf("de un campo se conserva el primer mensaje: %q", body.Error.Fields["name"])
	}
}

// TestQueryHelpers comprueba la lectura de los parámetros de búsqueda, límite y fechas de las listas.
func TestQueryHelpers(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/?q=%20%20hola%20&limit=25&from=2026-12-01T06:00:00Z", nil)
	var check fieldCheck
	if got := querySearch(request); got != "hola" {
		t.Errorf("querySearch = %q", got)
	}
	if got := queryLimit(request, &check); got != 25 {
		t.Errorf("queryLimit = %d", got)
	}
	want := time.Date(2026, time.December, 1, 6, 0, 0, 0, time.UTC)
	if got := queryInstant(request, "from", &check); !got.Equal(want) {
		t.Errorf("queryInstant = %v", got)
	}
	if got := queryInstant(request, "to", &check); !got.IsZero() {
		t.Errorf("un instante ausente es el valor cero: %v", got)
	}
	if len(check.fields) != 0 {
		t.Errorf("no debía haber problemas: %v", check.fields)
	}

	long := httptest.NewRequest(http.MethodGet, "/?q="+strings.Repeat("ñ", 300), nil)
	if got := []rune(querySearch(long)); len(got) != maxSearchLength {
		t.Errorf("la búsqueda se recorta a %d caracteres, y quedó de %d", maxSearchLength, len(got))
	}

	for _, raw := range []string{"0", "-1", "abc", "1001", "1.5"} {
		check = fieldCheck{}
		bad := httptest.NewRequest(http.MethodGet, "/?limit="+raw, nil)
		if got := queryLimit(bad, &check); got != 0 || check.fields["limit"] == "" {
			t.Errorf("limit=%s debía rechazarse: %d %v", raw, got, check.fields)
		}
	}
	check = fieldCheck{}
	bad := httptest.NewRequest(http.MethodGet, "/?from=2026-12-01", nil)
	if got := queryInstant(bad, "from", &check); !got.IsZero() || check.fields["from"] == "" {
		t.Errorf("una fecha sin hora debía rechazarse: %v %v", got, check.fields)
	}
}

// TestCookieNamesByEnvironment comprueba el nombre y los atributos de las cookies en producción
// (__Host-, Secure) y en desarrollo.
func TestCookieNamesByEnvironment(t *testing.T) {
	production := bareServer(false, "https://konto.example.test")
	development := bareServer(true, "http://localhost:5173")

	recorder := httptest.NewRecorder()
	production.setCookie(recorder, sessionCookie, "valor", time.Now().Add(time.Hour))
	cookie := recorder.Result().Cookies()[0]
	if cookie.Name != "__Host-konto_session" || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Domain != "" {
		t.Errorf("la cookie de producción no tiene los atributos esperados: %+v", cookie)
	}

	recorder = httptest.NewRecorder()
	development.setCookie(recorder, sessionCookie, "valor", time.Now().Add(time.Hour))
	cookie = recorder.Result().Cookies()[0]
	if cookie.Name != "konto_session" || cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Errorf("la cookie de desarrollo no tiene los atributos esperados: %+v", cookie)
	}

	recorder = httptest.NewRecorder()
	production.clearCookie(recorder, trustedCookie)
	cookie = recorder.Result().Cookies()[0]
	if cookie.Name != "__Host-konto_trusted" || cookie.Value != "" || cookie.MaxAge >= 0 || !cookie.Secure || cookie.Path != "/" {
		t.Errorf("el borrado de una cookie debe llevar su mismo nombre y atributos: %+v", cookie)
	}

	// Una cookie con el nombre de desarrollo no cuenta en producción, y al revés.
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.AddCookie(&http.Cookie{Name: "konto_session", Value: "plantada"})
	if got := production.cookieValue(request, sessionCookie); got != "" {
		t.Errorf("producción no debe leer la cookie sin prefijo: %q", got)
	}
	if got := development.cookieValue(request, sessionCookie); got != "plantada" {
		t.Errorf("desarrollo lee la cookie sin prefijo: %q", got)
	}
}

package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"
)

// browser hace el papel de un navegador frente a la API: guarda las cookies, manda el
// encabezado Origin y repite el token CSRF de la sesión, igual que el frontend.
type browser struct {
	t       *testing.T
	baseURL string
	client  *http.Client
	// csrf es el token de la sesión vigente. Sale de las respuestas que describen la sesión.
	csrf string
}

// newBrowser crea un navegador sin cookies: equivale a una ventana privada nueva.
func newBrowser(t *testing.T, baseURL string) *browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("no se pudo crear el almacén de cookies: %v", err)
	}
	return &browser{
		t:       t,
		baseURL: baseURL,
		client:  &http.Client{Jar: jar, Timeout: 30 * time.Second},
	}
}

// response es lo que contestó el servidor a una petición.
type response struct {
	t      *testing.T
	label  string
	status int
	header http.Header
	body   []byte
}

// apiError es el formato único de error de la API.
type apiError struct {
	Code       string            `json:"code"`
	Message    string            `json:"message"`
	Fields     map[string]string `json:"fields"`
	RetryAfter int               `json:"retry_after"`
}

// sessionState es la descripción de la sesión que devuelve la API.
type sessionState struct {
	Authenticated       bool   `json:"authenticated"`
	PendingTwoFactor    bool   `json:"pending_two_factor"`
	MustEnableTwoFactor bool   `json:"must_enable_two_factor"`
	CSRFToken           string `json:"csrf_token"`
	User                *struct {
		ID               string `json:"id"`
		Email            string `json:"email"`
		Name             string `json:"name"`
		IsSuperadmin     bool   `json:"is_superadmin"`
		IsClientOwner    bool   `json:"is_client_owner"`
		TwoFactorEnabled bool   `json:"two_factor_enabled"`
	} `json:"user"`
	Client *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"client"`
}

// do manda una petición como la mandaría el frontend. headers permite cambiar u omitir
// (con valor vacío) un encabezado, para probar lo que el servidor rechaza.
func (b *browser) do(method string, path string, payload any, headers map[string]string) response {
	b.t.Helper()

	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			b.t.Fatalf("no se pudo armar el cuerpo de %s %s: %v", method, path, err)
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequest(method, b.baseURL+path, body)
	if err != nil {
		b.t.Fatalf("no se pudo armar la petición %s %s: %v", method, path, err)
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		request.Header.Set("Origin", b.baseURL)
		if b.csrf != "" {
			request.Header.Set("X-CSRF-Token", b.csrf)
		}
	}
	for name, value := range headers {
		if value == "" {
			request.Header.Del(name)
		} else {
			request.Header.Set(name, value)
		}
	}

	answer, err := b.client.Do(request)
	if err != nil {
		b.t.Fatalf("%s %s: el servidor no respondió: %v", method, path, err)
	}
	defer answer.Body.Close()
	content, err := io.ReadAll(answer.Body)
	if err != nil {
		b.t.Fatalf("%s %s: no se pudo leer la respuesta: %v", method, path, err)
	}
	return response{
		t:      b.t,
		label:  method + " " + path,
		status: answer.StatusCode,
		header: answer.Header,
		body:   content,
	}
}

// get manda un GET.
func (b *browser) get(path string) response {
	b.t.Helper()
	return b.do(http.MethodGet, path, nil, nil)
}

// post manda un POST con cuerpo JSON (o sin cuerpo si payload es nil).
func (b *browser) post(path string, payload any) response {
	b.t.Helper()
	return b.do(http.MethodPost, path, payload, nil)
}

// put manda un PUT con cuerpo JSON.
func (b *browser) put(path string, payload any) response {
	b.t.Helper()
	return b.do(http.MethodPut, path, payload, nil)
}

// patch manda un PATCH con cuerpo JSON.
func (b *browser) patch(path string, payload any) response {
	b.t.Helper()
	return b.do(http.MethodPatch, path, payload, nil)
}

// session manda una petición cuya respuesta describe la sesión, comprueba que sea 200 y
// guarda el token CSRF nuevo, como hace el frontend.
func (b *browser) session(method string, path string, payload any) sessionState {
	b.t.Helper()
	var state sessionState
	b.do(method, path, payload, nil).expect(http.StatusOK).decode(&state)
	b.csrf = state.CSRFToken
	return state
}

// currentSession pregunta al servidor por la sesión de este navegador.
func (b *browser) currentSession() sessionState {
	b.t.Helper()
	return b.session(http.MethodGet, "/api/v1/auth/session", nil)
}

// address devuelve la dirección del servidor, que es la que identifica a sus cookies.
func (b *browser) address() *url.URL {
	b.t.Helper()
	address, err := url.Parse(b.baseURL)
	if err != nil {
		b.t.Fatalf("la dirección del servidor no es válida: %v", err)
	}
	return address
}

// cookie devuelve el valor de una cookie de este navegador, o vacío si no la tiene.
func (b *browser) cookie(name string) string {
	b.t.Helper()
	for _, cookie := range b.client.Jar.Cookies(b.address()) {
		if cookie.Name == name {
			return cookie.Value
		}
	}
	return ""
}

// setCookie pone una cookie en este navegador, como haría quien la copió de otro lado.
func (b *browser) setCookie(name string, value string) {
	b.t.Helper()
	b.client.Jar.SetCookies(b.address(), []*http.Cookie{{Name: name, Value: value, Path: "/"}})
}

// expect falla la prueba si el estado HTTP no es el esperado. Devuelve la misma respuesta
// para encadenar.
func (r response) expect(status int) response {
	r.t.Helper()
	if r.status != status {
		r.t.Fatalf("%s: se esperaba el estado %d y llegó %d: %s", r.label, status, r.status, r.summary())
	}
	return r
}

// expectError falla la prueba si la respuesta no es el error esperado (estado y código).
func (r response) expectError(status int, code string) apiError {
	r.t.Helper()
	r.expect(status)
	var envelope struct {
		Error apiError `json:"error"`
	}
	r.decode(&envelope)
	if envelope.Error.Code != code {
		r.t.Fatalf("%s: se esperaba el error %q y llegó %q", r.label, code, envelope.Error.Code)
	}
	return envelope.Error
}

// decode interpreta el cuerpo JSON de la respuesta.
func (r response) decode(target any) {
	r.t.Helper()
	if err := json.Unmarshal(r.body, target); err != nil {
		r.t.Fatalf("%s: la respuesta no es el JSON esperado: %v", r.label, err)
	}
}

// text devuelve el cuerpo de la respuesta como texto.
func (r response) text() string {
	return string(r.body)
}

// summary describe una respuesta inesperada sin volcarla completa: solo el código y el
// mensaje del error de la API, que nunca llevan secretos.
func (r response) summary() string {
	var envelope struct {
		Error apiError `json:"error"`
	}
	if err := json.Unmarshal(r.body, &envelope); err == nil && envelope.Error.Code != "" {
		return envelope.Error.Code + ": " + envelope.Error.Message
	}
	return "(" + strings.TrimSpace(r.header.Get("Content-Type")) + ")"
}

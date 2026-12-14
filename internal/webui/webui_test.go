package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// sampleDist imita la carpeta web/dist que genera Vite.
func sampleDist() fstest.MapFS {
	return fstest.MapFS{
		"index.html":                    {Data: []byte("<!doctype html><title>Konto</title>")},
		"favicon.svg":                   {Data: []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"/>")},
		"theme-init.js":                 {Data: []byte("document.documentElement.dataset.theme = 'light';")},
		"assets/index-abc123.js":        {Data: []byte("console.log('konto');")},
		"assets/index-def456.css":       {Data: []byte("body{margin:0}")},
		"assets/nunito-sans-x1y2.woff2": {Data: []byte{0x77, 0x4f, 0x46, 0x32}},
		"assets/datos.desconocido":      {Data: []byte("algo")},
	}
}

// get hace una petición al manejador y devuelve la respuesta.
func get(t *testing.T, handler http.Handler, method string, target string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, target, nil)
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

// TestServesFilesWithTypeAndCache comprueba que los archivos del frontend salen con su tipo y su
// caché: un año para los que llevan huella en el nombre y sin caché para los demás.
func TestServesFilesWithTypeAndCache(t *testing.T) {
	handler, err := New(sampleDist())
	if err != nil {
		t.Fatal(err)
	}
	if !handler.Compiled() {
		t.Errorf("con index.html el frontend está compilado")
	}

	cases := []struct {
		target      string
		contentType string
		cache       string
		body        string
	}{
		{"/assets/index-abc123.js", "text/javascript; charset=utf-8", cacheForever, "console.log('konto');"},
		{"/assets/index-def456.css", "text/css; charset=utf-8", cacheForever, "body{margin:0}"},
		{"/assets/nunito-sans-x1y2.woff2", "font/woff2", cacheForever, "wOF2"},
		{"/assets/datos.desconocido", "application/octet-stream", cacheForever, "algo"},
		{"/favicon.svg", "image/svg+xml", cacheRevalidate, "<svg xmlns=\"http://www.w3.org/2000/svg\"/>"},
		{"/theme-init.js", "text/javascript; charset=utf-8", cacheRevalidate, "document.documentElement.dataset.theme = 'light';"},
		{"/", "text/html; charset=utf-8", cacheRevalidate, "<!doctype html><title>Konto</title>"},
		{"/index.html", "text/html; charset=utf-8", cacheRevalidate, "<!doctype html><title>Konto</title>"},
	}
	for _, test := range cases {
		answer := get(t, handler, http.MethodGet, test.target, nil)
		if answer.Code != http.StatusOK || answer.Body.String() != test.body {
			t.Errorf("%s: %d %q", test.target, answer.Code, answer.Body.String())
		}
		if got := answer.Header().Get("Content-Type"); got != test.contentType {
			t.Errorf("%s: tipo %q, se esperaba %q", test.target, got, test.contentType)
		}
		if got := answer.Header().Get("Cache-Control"); got != test.cache {
			t.Errorf("%s: caché %q, se esperaba %q", test.target, got, test.cache)
		}
		if etag := answer.Header().Get("ETag"); !strings.HasPrefix(etag, `"`) || len(etag) != 26 {
			t.Errorf("%s: falta la huella del archivo: %q", test.target, etag)
		}
	}
}

// TestApplicationRoutesReceiveIndex comprueba que las direcciones de la aplicación reciben
// index.html, para que el frontend resuelva la ruta, y que un archivo que no existe es 404.
func TestApplicationRoutesReceiveIndex(t *testing.T) {
	handler, err := New(sampleDist())
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"/entrar", "/admin/clientes", "/admin/clientes/3f0c5e0e-0000-4000-8000-000000000001", "/cuenta/", "/movimientos?mes=2026-12", "//doble//diagonal"} {
		answer := get(t, handler, http.MethodGet, target, nil)
		if answer.Code != http.StatusOK || !strings.Contains(answer.Body.String(), "<title>Konto</title>") {
			t.Errorf("%s debía recibir index.html: %d %q", target, answer.Code, answer.Body.String())
		}
		if got := answer.Header().Get("Cache-Control"); got != cacheRevalidate {
			t.Errorf("%s: index.html no se guarda sin revalidar: %q", target, got)
		}
	}
	// Un archivo que no existe es un 404, no la página: si no, el navegador intentaría usar
	// index.html como script o como imagen.
	for _, target := range []string{"/assets/no-existe.js", "/logo.png", "/favicon.ico", "/.env", "/assets/../secreto.txt"} {
		answer := get(t, handler, http.MethodGet, target, nil)
		if answer.Code != http.StatusNotFound || strings.Contains(answer.Body.String(), "<title>") {
			t.Errorf("%s debía responder 404: %d %q", target, answer.Code, answer.Body.String())
		}
	}
}

// TestConditionalAndHeadRequests comprueba las peticiones condicionales (ETag, 304) y las HEAD.
func TestConditionalAndHeadRequests(t *testing.T) {
	handler, err := New(sampleDist())
	if err != nil {
		t.Fatal(err)
	}
	first := get(t, handler, http.MethodGet, "/", nil)
	etag := first.Header().Get("ETag")

	unchanged := get(t, handler, http.MethodGet, "/entrar", map[string]string{"If-None-Match": etag})
	if unchanged.Code != http.StatusNotModified || unchanged.Body.Len() != 0 {
		t.Errorf("con la misma huella se responde 304 sin contenido: %d %q", unchanged.Code, unchanged.Body.String())
	}
	changed := get(t, handler, http.MethodGet, "/", map[string]string{"If-None-Match": `"otra-huella"`})
	if changed.Code != http.StatusOK || changed.Body.Len() == 0 {
		t.Errorf("con otra huella se manda el archivo: %d", changed.Code)
	}

	head := get(t, handler, http.MethodHead, "/assets/index-abc123.js", nil)
	if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Length") != "21" {
		t.Errorf("HEAD responde los encabezados sin contenido: %d %q %v", head.Code, head.Body.String(), head.Header())
	}

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		answer := get(t, handler, method, "/", nil)
		if answer.Code != http.StatusMethodNotAllowed || answer.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s no se permite sobre el frontend: %d", method, answer.Code)
		}
	}
}

// TestPlaceholderWhenFrontendIsNotCompiled comprueba que sin frontend compilado se muestra la
// página que lo explica, con estado 503.
func TestPlaceholderWhenFrontendIsNotCompiled(t *testing.T) {
	handler, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	if handler.Compiled() {
		t.Errorf("sin carpeta compilada el frontend no está compilado")
	}
	for _, target := range []string{"/", "/entrar", "/admin/clientes"} {
		answer := get(t, handler, http.MethodGet, target, nil)
		if answer.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: la página de frontend no compilado responde 503 y respondió %d", target, answer.Code)
		}
		body := answer.Body.String()
		if !strings.Contains(body, "El frontend no está compilado") || !strings.Contains(body, "scripts/build.sh") || !strings.Contains(body, "scripts/dev.sh") {
			t.Errorf("%s: la página debe explicar qué hacer: %q", target, body)
		}
		if got := answer.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
			t.Errorf("%s: tipo %q", target, got)
		}
		if got := answer.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: la página provisional no se guarda en caché: %q", target, got)
		}
		// La política de contenido no permite estilos ni scripts en línea.
		if strings.Contains(body, "<style") || strings.Contains(body, "style=") || strings.Contains(body, "<script") {
			t.Errorf("%s: la página no debe traer estilos ni scripts en línea", target)
		}
	}
	styles := get(t, handler, http.MethodGet, "/sin-frontend.css", nil)
	if styles.Code != http.StatusOK || styles.Header().Get("Content-Type") != "text/css; charset=utf-8" || styles.Body.Len() == 0 {
		t.Errorf("la hoja de estilos de la página provisional debe servirse: %d %q", styles.Code, styles.Header().Get("Content-Type"))
	}
	head := get(t, handler, http.MethodHead, "/", nil)
	if head.Code != http.StatusServiceUnavailable || head.Body.Len() != 0 {
		t.Errorf("HEAD sobre la página provisional no trae contenido: %d %q", head.Code, head.Body.String())
	}
}

// TestNewRejectsDistWithoutIndex comprueba que una carpeta compilada sin index.html se rechaza.
func TestNewRejectsDistWithoutIndex(t *testing.T) {
	if _, err := New(fstest.MapFS{"assets/app.js": {Data: []byte("x")}}); err == nil {
		t.Errorf("una carpeta compilada sin index.html debe rechazarse")
	}
}

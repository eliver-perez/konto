package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/platform"
)

// TestUndeclaredAccessIsAnApplicationRoute comprueba que una ruta que no declare su tipo de
// acceso queda como ruta de la aplicación: con sesión completa y con la revisión de dos
// pasos. Olvidar la declaración nunca deja una ruta abierta ni exenta.
func TestUndeclaredAccessIsAnApplicationRoute(t *testing.T) {
	var undeclared route
	if undeclared.access != accessApp {
		t.Fatalf("el tipo de acceso por omisión debe ser el de la aplicación y es %d", undeclared.access)
	}
	for name, exempt := range map[string]access{"pública": accessPublic, "intermedia": accessPending, "Mi cuenta": accessAccount, "panel": accessAdmin} {
		if exempt == accessApp {
			t.Errorf("el acceso de una ruta %s no puede ser el valor por omisión", name)
		}
	}
}

// TestRouteTableIsWellFormed comprueba la tabla real: sin rutas repetidas, todas bajo
// /api/v1/ y cada una con el manejador que corresponde a su tipo de acceso.
func TestRouteTableIsWellFormed(t *testing.T) {
	table := (&Server{}).routes()
	if err := checkRoutes(table); err != nil {
		t.Fatalf("la tabla de rutas debía estar bien formada: %v", err)
	}
	if len(table) < 50 {
		t.Errorf("la tabla debía traer todas las rutas de la API y trae %d", len(table))
	}
	// Las rutas de un espacio y las del cliente son de la aplicación: ninguna puede quedar
	// con otro tipo de acceso.
	for _, entry := range table {
		isApp := strings.HasPrefix(entry.path, "/api/v1/spaces") || strings.HasPrefix(entry.path, "/api/v1/client")
		if isApp && entry.access != accessApp {
			t.Errorf("%s %s debía ser una ruta de la aplicación", entry.method, entry.path)
		}
		if strings.HasPrefix(entry.path, "/api/v1/admin/") && entry.access != accessAdmin {
			t.Errorf("%s %s debía ser una ruta del panel", entry.method, entry.path)
		}
	}
}

// TestCheckRoutesRejectsMalformedTables comprueba que los errores de programación en la tabla
// de rutas detienen el arranque en lugar de dejar una ruta sin atender o repetida.
func TestCheckRoutesRejectsMalformedTables(t *testing.T) {
	open := func(w http.ResponseWriter, r *http.Request) {}
	closed := func(w http.ResponseWriter, r *http.Request, session sessionState) {}
	panel := func(w http.ResponseWriter, r *http.Request, actor platform.Actor) {}
	cases := map[string][]route{
		"sin método":                        {{path: "/api/v1/x", handle: closed}},
		"fuera de /api/v1/":                 {app("GET", "/x", closed)},
		"repetida":                          {app("GET", "/api/v1/x", closed), app("GET", "/api/v1/x", closed)},
		"pública sin manejador":             {{method: "GET", path: "/api/v1/x", access: accessPublic}},
		"pública con manejador de sesión":   {{method: "GET", path: "/api/v1/x", access: accessPublic, open: open, handle: closed}},
		"con sesión sin manejador":          {{method: "GET", path: "/api/v1/x", access: accessAccount}},
		"con sesión y manejador abierto":    {{method: "GET", path: "/api/v1/x", access: accessApp, open: open}},
		"sin declarar y sin manejador":      {{method: "GET", path: "/api/v1/x"}},
		"del panel fuera de /api/v1/admin/": {admin("GET", "/api/v1/plataforma/x", panel)},
		"bajo /api/v1/admin/ sin ser panel": {app("GET", "/api/v1/admin/x", closed)},
		"del panel sin su manejador":        {{method: "GET", path: "/api/v1/admin/x", access: accessAdmin, handle: closed}},
		"con sesión y manejador del panel":  {{method: "GET", path: "/api/v1/x", access: accessApp, handle: closed, panel: panel}},
	}
	for name, table := range cases {
		if err := checkRoutes(table); err == nil {
			t.Errorf("una tabla con una ruta %s debía rechazarse", name)
		}
	}
	good := []route{public("GET", "/api/v1/a", open), app("GET", "/api/v1/b", closed), app("POST", "/api/v1/b", closed), admin("GET", "/api/v1/admin/c", panel)}
	if err := checkRoutes(good); err != nil {
		t.Errorf("una tabla correcta no debía rechazarse: %v", err)
	}
}

package httpapi_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/httpapi"
)

// twoFactorExempt son las únicas rutas que NO responden two_factor_setup_required a quien
// está obligado a activar la verificación en dos pasos: las que no tienen sesión, el segundo
// paso del inicio de sesión y Mi cuenta, que es donde se activa.
//
// La lista está escrita a mano a propósito. Una ruta nueva que no esté aquí tiene que pasar
// por la revisión; si alguien la declara exenta en la tabla de rutas, esta prueba falla hasta
// que la agregue aquí, a la vista de quien revise el cambio.
var twoFactorExempt = []string{
	"GET /api/v1/health",
	"GET /api/v1/auth/session",
	"POST /api/v1/auth/login",
	"POST /api/v1/auth/login/2fa",
	"POST /api/v1/auth/logout",
	"POST /api/v1/auth/password/forgot",
	"POST /api/v1/auth/password/reset",
	"POST /api/v1/auth/link/check",
	"POST /api/v1/auth/invitation/accept",
	"GET /api/v1/account",
	"POST /api/v1/account/password",
	"POST /api/v1/account/2fa/setup",
	"POST /api/v1/account/2fa/enable",
	"POST /api/v1/account/2fa/disable",
	"POST /api/v1/account/2fa/recovery-codes",
	"GET /api/v1/account/sessions",
	"DELETE /api/v1/account/sessions/{id}",
	"POST /api/v1/account/sessions/revoke-others",
	"GET /api/v1/account/trusted-devices",
	"DELETE /api/v1/account/trusted-devices/{id}",
}

// sessionless son las rutas que se atienden sin sesión.
var sessionless = []string{
	"GET /api/v1/health",
	"GET /api/v1/auth/session",
	"POST /api/v1/auth/login",
	"POST /api/v1/auth/logout",
	"POST /api/v1/auth/password/forgot",
	"POST /api/v1/auth/password/reset",
	"POST /api/v1/auth/link/check",
	"POST /api/v1/auth/invitation/accept",
}

// pathParameter encuentra los parámetros de la dirección de una ruta, como {space_id}.
var pathParameter = regexp.MustCompile(`\{[a-z_]+\}`)

// concretePath devuelve la dirección de una ruta con sus parámetros sustituidos por un
// identificador con forma válida que no existe.
func concretePath(route httpapi.RouteInfo) string {
	return pathParameter.ReplaceAllString(route.Path, "3f0c5e0e-0000-4000-8000-000000000001")
}

// call hace la petición de una ruta con un cuerpo JSON vacío si el método lo lleva.
func (b *browser) call(route httpapi.RouteInfo) *response {
	b.f.t.Helper()
	var body any
	if route.Method != http.MethodGet && route.Method != http.MethodDelete {
		body = map[string]any{}
	}
	return b.do(route.Method, concretePath(route), body)
}

// listed dice si una ruta está en una lista de «MÉTODO dirección».
func listed(list []string, route httpapi.RouteInfo) bool {
	for _, item := range list {
		if item == route.Method+" "+route.Path {
			return true
		}
	}
	return false
}

// TestRoutesRequireTwoFactorSetup recorre TODAS las rutas registradas en la API con dos
// usuarios obligados a activar la verificación en dos pasos que todavía no lo hacen (un
// usuario de un cliente que la exige y un superadministrador): toda ruta que no esté en la
// lista de exentas responde two_factor_setup_required, sin llegar a su manejador.
//
// La prueba no lleva su propia lista de rutas protegidas: usa la tabla del servidor. Por eso
// una ruta nueva queda cubierta sola, y no hay forma de agregarla sin pasar por aquí.
func TestRoutesRequireTwoFactorSetup(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	rosa, _ := f.ownerBrowser(admin, "Familia Robles", "rosa@example.test")
	luis := f.joinClient(rosa, "Luis Robles", "luis@example.test")

	// Sin la exigencia, Luis usa la aplicación sin dos pasos.
	luis.get("/api/v1/spaces").expect(http.StatusOK)

	// La titular activa sus dos pasos y los exige a su cliente.
	rosa.enableTwoFactor()
	rosa.do(http.MethodPatch, "/api/v1/client", map[string]any{"require_2fa": true}).expect(http.StatusOK)
	if state := luis.session(); !state.MustEnableTwoFactor || !state.User.TwoFactorRequired {
		t.Fatalf("con la exigencia activa, la sesión de Luis debía pedirle activar los dos pasos: %+v", state)
	}
	// Un superadministrador que todavía no activa los suyos.
	novice := f.newBrowser()
	novice.remote = "198.51.100.90:40000"
	novice.accept(f.superadminToken("nuevo@example.test", "Nuevo Admin"))

	routes := httpapi.Routes()
	if len(routes) < 50 {
		t.Fatalf("la tabla de rutas debía traer toda la API: trae %d rutas", len(routes))
	}
	protected := 0
	for _, route := range routes {
		if listed(twoFactorExempt, route) {
			continue
		}
		protected++
		// El superadministrador obligado no pasa por ninguna.
		novice.call(route).expectError(http.StatusForbidden, "two_factor_setup_required")
		// El usuario del cliente tampoco; al panel no entra de ninguna forma.
		if strings.HasPrefix(route.Path, "/api/v1/admin/") {
			luis.call(route).expectError(http.StatusForbidden, "forbidden")
		} else {
			luis.call(route).expectError(http.StatusForbidden, "two_factor_setup_required")
		}
	}
	if protected < 38 {
		t.Errorf("debían revisarse todas las rutas del panel, del cliente y de los espacios: se revisaron %d", protected)
	}
	// Todas las exentas existen: la lista no guarda rutas que ya no están.
	for _, item := range twoFactorExempt {
		found := false
		for _, route := range routes {
			if route.Method+" "+route.Path == item {
				found = true
			}
		}
		if !found {
			t.Errorf("la ruta exenta %q ya no existe: quítala de la lista", item)
		}
	}
	// Ningún rechazo cambió nada.
	if total := f.count(`SELECT count(*) FROM spaces`); total != 0 {
		t.Errorf("ninguna petición rechazada debió crear espacios: hay %d", total)
	}
	if total := f.count(`SELECT count(*) FROM clients WHERE NOT require_2fa`); total != 0 {
		t.Errorf("ninguna petición rechazada debió quitar la exigencia: %d", total)
	}

	// Quien ya tiene los dos pasos sigue usando la aplicación.
	rosa.get("/api/v1/client").expect(http.StatusOK)
	rosa.get("/api/v1/spaces").expect(http.StatusOK)

	// Luis solo puede entrar a Mi cuenta, que es donde los activa; al activarlos se le abre
	// la aplicación.
	luis.get("/api/v1/account").expect(http.StatusOK)
	luis.enableTwoFactor()
	if state := luis.session(); state.MustEnableTwoFactor || !state.User.TwoFactorEnabled {
		t.Fatalf("con los dos pasos activos ya no hay nada pendiente: %+v", state)
	}
	luis.get("/api/v1/spaces").expect(http.StatusOK)
	luis.get("/api/v1/client").expectError(http.StatusForbidden, "forbidden")
}

// TestGuardProtectsARouteThatChecksNothing comprueba que la revisión está en un solo lugar:
// una ruta agregada sin declarar nada y con un manejador que no revisa nada queda protegida
// por la guardia. Sin sesión, con la sesión intermedia, sin el token CSRF o estando obligado a
// activar los dos pasos, no se llega al manejador.
func TestGuardProtectsARouteThatChecksNothing(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, settings{probe: true})
	probe := strings.Replace(httpapi.ProbePath, "{id}", "3f0c5e0e-0000-4000-8000-000000000001", 1)
	admin, _ := f.adminBrowser()
	rosa, _ := f.ownerBrowser(admin, "Familia Robles", "rosa@example.test")
	luis := f.joinClient(rosa, "Luis Robles", "luis@example.test")

	// Con una sesión completa y sin nada pendiente, la ruta responde.
	luis.get(probe).expect(http.StatusNoContent)
	luis.post(probe, nil).expect(http.StatusNoContent)

	// Sin sesión y con la sesión intermedia.
	f.newBrowser().get(probe).expectError(http.StatusUnauthorized, "not_authenticated")
	half := f.newBrowser()
	half.remote = "198.51.100.91:40000"
	half.mustLogin(adminEmail, testPassword)
	half.get(probe).expectError(http.StatusUnauthorized, "not_authenticated")

	// Sin el token CSRF no se modifica nada.
	csrf := luis.csrf
	luis.csrf = ""
	luis.post(probe, nil).expectError(http.StatusForbidden, "csrf_failed")
	luis.csrf = csrf

	// Obligado a activar los dos pasos: la guardia lo detiene, aunque el manejador no revise.
	rosa.enableTwoFactor()
	rosa.do(http.MethodPatch, "/api/v1/client", map[string]any{"require_2fa": true}).expect(http.StatusOK)
	luis.get(probe).expectError(http.StatusForbidden, "two_factor_setup_required")
	luis.post(probe, nil).expectError(http.StatusForbidden, "two_factor_setup_required")
	novice := f.newBrowser()
	novice.remote = "198.51.100.90:40000"
	novice.accept(f.superadminToken("nuevo@example.test", "Nuevo Admin"))
	novice.get(probe).expectError(http.StatusForbidden, "two_factor_setup_required")

	// Quien ya los tiene pasa, y Luis también en cuanto los activa.
	rosa.get(probe).expect(http.StatusNoContent)
	luis.enableTwoFactor()
	luis.get(probe).expect(http.StatusNoContent)
}

// TestRoutesRequireASession recorre todas las rutas de la API sin sesión y con la sesión
// intermedia de dos pasos: salvo las que se atienden sin sesión, todas responden
// not_authenticated. Ninguna ruta queda sin guardia.
func TestRoutesRequireASession(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()

	anonymous := f.newBrowser()
	// La sesión intermedia: contraseña correcta, falta el código.
	half := f.newBrowser()
	half.remote = "198.51.100.91:40000"
	if state := half.mustLogin(adminEmail, testPassword); !state.PendingTwoFactor {
		t.Fatalf("el acceso del superadministrador debía quedar pendiente del código: %+v", state)
	}

	for _, route := range httpapi.Routes() {
		if listed(sessionless, route) {
			continue
		}
		anonymous.call(route).expectError(http.StatusUnauthorized, "not_authenticated")
		if route.Method+" "+route.Path == "POST /api/v1/auth/login/2fa" {
			// Es la única ruta que la sesión intermedia sí puede usar.
			continue
		}
		half.call(route).expectError(http.StatusUnauthorized, "not_authenticated")
	}

	// Con sesión completa pero sin el token CSRF, ninguna ruta que modifica datos pasa.
	full, _ := f.ownerBrowser(admin, "Familia Robles", "rosa@example.test")
	full.csrf = ""
	for _, route := range httpapi.Routes() {
		if listed(sessionless, route) || route.Method == http.MethodGet || route.Method+" "+route.Path == "POST /api/v1/auth/login/2fa" {
			continue
		}
		full.call(route).expectError(http.StatusForbidden, "csrf_failed")
	}
	// Y con el token, pero desde otro sitio, tampoco.
	full.session()
	full.origin = "https://otro-sitio.example.test"
	for _, route := range httpapi.Routes() {
		if route.Method == http.MethodGet {
			continue
		}
		full.call(route).expectError(http.StatusForbidden, "origin_not_allowed")
	}
}

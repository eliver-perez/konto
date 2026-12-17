// Package httpapi es la API HTTP de Konto (sección 3.6 de la especificación): JSON sobre
// HTTPS con el prefijo /api/v1/, errores con formato único y paginación por cursor.
//
// Aquí vive todo lo que protege una petición antes de llegar a la lógica: encabezados de
// seguridad (sección 5.5), origen de la petición, sesión por cookie y token CSRF (sección
// 5.2). Los manejadores solo traducen entre HTTP y los servicios de acceso, de plataforma y
// de espacios. Las rutas y lo que cada una exige están en una sola tabla (routes.go).
package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/files"
	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/profiles"
	"github.com/eliver-perez/konto/internal/spaces"
	"github.com/eliver-perez/konto/internal/system"
	"github.com/eliver-perez/konto/internal/version"
)

// Options son las dependencias y los ajustes de la API.
type Options struct {
	// Access es el servicio de acceso (sesiones, contraseñas, dos pasos).
	Access *auth.Service
	// Platform es el servicio del panel del superadministrador y de la configuración del
	// cliente por su titular.
	Platform *platform.Service
	// Spaces es el servicio de los espacios, con su autorización por rol.
	Spaces *spaces.Service
	// Ledger es el servicio de lo financiero de un espacio (cuentas, categorías, movimientos).
	// Entra a cada espacio por la autorización del servicio de espacios.
	Ledger *ledger.Service
	// Files es el almacén de archivos subidos, cifrados (estados de cuenta en PDF).
	Files *files.Store
	// Profiles son los perfiles de lectura y su probador, del panel del superadministrador.
	Profiles *profiles.Service
	// Database es la conexión de la aplicación. Aquí solo se usa para consultar la bitácora
	// y para comprobar que la base responde.
	Database *db.DB
	// Logger es el registro de eventos del servidor.
	Logger *slog.Logger
	// PublicURL es la dirección pública de Konto. De ella sale el origen que se acepta en las
	// peticiones que modifican datos.
	PublicURL string
	// Development indica que el programa corre en la Mac: las cookies no llevan Secure, no se
	// manda Strict-Transport-Security y se acepta el origen del servidor de Vite.
	Development bool
	// TrustedProxies son las direcciones desde las que se acepta X-Forwarded-For.
	TrustedProxies []netip.Prefix
	// System arma el estado del sistema del panel y dice cómo se entrega el correo.
	System *system.Reporter
	// Static atiende todo lo que no es /api/: el frontend incrustado. Nil responde 404.
	Static http.Handler
	// Clock devuelve la hora actual. Nil usa time.Now.
	Clock func() time.Time
}

// Server es la API con sus dependencias.
type Server struct {
	access         *auth.Service
	platform       *platform.Service
	spaces         *spaces.Service
	ledger         *ledger.Service
	files          *files.Store
	profiles       *profiles.Service
	system         *system.Reporter
	database       *db.DB
	logger         *slog.Logger
	origin         string
	development    bool
	trustedProxies []netip.Prefix
	static         http.Handler
	clock          func() time.Time
}

// New arma la API completa y devuelve el manejador HTTP que la sirve.
func New(options Options) (http.Handler, error) {
	server, err := newServer(options)
	if err != nil {
		return nil, err
	}
	return server.handler(server.routes())
}

// newServer comprueba las dependencias y arma el servidor, todavía sin registrar rutas.
func newServer(options Options) (*Server, error) {
	if options.Access == nil || options.Platform == nil || options.Spaces == nil || options.Ledger == nil ||
		options.Files == nil || options.Profiles == nil || options.Database == nil || options.Logger == nil ||
		options.System == nil {
		return nil, errors.New("httpapi: faltan dependencias (acceso, plataforma, espacios, finanzas, archivos, perfiles, base, registro o estado del sistema)")
	}
	origin, err := originOf(options.PublicURL)
	if err != nil {
		return nil, err
	}
	clock := options.Clock
	if clock == nil {
		clock = time.Now
	}
	server := &Server{
		access:         options.Access,
		platform:       options.Platform,
		spaces:         options.Spaces,
		ledger:         options.Ledger,
		files:          options.Files,
		profiles:       options.Profiles,
		system:         options.System,
		database:       options.Database,
		logger:         options.Logger,
		origin:         origin,
		development:    options.Development,
		trustedProxies: options.TrustedProxies,
		static:         options.Static,
		clock:          clock,
	}
	return server, nil
}

// originOf devuelve el origen (esquema, dominio y puerto) de una dirección, escrito como lo
// manda el navegador en el encabezado Origin: en minúsculas y sin el puerto cuando es el
// habitual del esquema.
func originOf(address string) (string, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", errors.New("httpapi: la dirección pública (KONTO_PUBLIC_URL) no es válida")
	}
	host := strings.ToLower(parsed.Host)
	if parsed.Scheme == "https" {
		host = strings.TrimSuffix(host, ":443")
	} else {
		host = strings.TrimSuffix(host, ":80")
	}
	return parsed.Scheme + "://" + host, nil
}

// handler registra las rutas de una tabla (la de routes.go), cada una con su guardia, y las
// envuelve con el middleware.
func (server *Server) handler(table []route) (http.Handler, error) {
	if err := checkRoutes(table); err != nil {
		return nil, err
	}
	api := http.NewServeMux()
	for _, entry := range table {
		api.HandleFunc(entry.method+" "+entry.path, server.guard(entry))
	}
	// Cualquier otra ruta bajo /api/ es un error en JSON, nunca la página del frontend.
	api.HandleFunc("/api/", server.handleUnknownRoute)

	root := http.NewServeMux()
	root.Handle("/api/", server.apiGate(api))
	if server.static != nil {
		root.Handle("/", server.static)
	} else {
		root.HandleFunc("/", http.NotFound)
	}
	return server.requestLog(server.securityHeaders(server.recoverer(root))), nil
}

// handleHealth dice si el servidor está en pie y la base responde. Lo usan scripts/dev.sh y
// la supervisión del servidor.
func (server *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := server.database.Pool().Ping(ctx); err != nil {
		server.logger.Error("la base de datos no responde", "error", err)
		writeError(w, http.StatusServiceUnavailable, codeUnavailable, "El servicio no está disponible en este momento.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": version.Number})
}

// handleUnknownRoute responde a las rutas de la API que no existen, o que existen con otro método.
func (server *Server) handleUnknownRoute(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, codeNotFound, "La ruta no existe.")
}

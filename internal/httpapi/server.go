// Package httpapi es la API HTTP de Konto (sección 3.6 de la especificación): JSON sobre
// HTTPS con el prefijo /api/v1/, errores con formato único y paginación por cursor.
//
// Aquí vive todo lo que protege una petición antes de llegar a la lógica: encabezados de
// seguridad (sección 5.5), origen de la petición, sesión por cookie y token CSRF (sección
// 5.2). Los manejadores solo traducen entre HTTP y los servicios de acceso y de plataforma.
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
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/version"
)

// Options son las dependencias y los ajustes de la API.
type Options struct {
	// Access es el servicio de acceso (sesiones, contraseñas, dos pasos).
	Access *auth.Service
	// Platform es el servicio del panel del superadministrador.
	Platform *platform.Service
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
	// Static atiende todo lo que no es /api/: el frontend incrustado. Nil responde 404.
	Static http.Handler
	// Clock devuelve la hora actual. Nil usa time.Now.
	Clock func() time.Time
}

// Server es la API con sus dependencias.
type Server struct {
	access         *auth.Service
	platform       *platform.Service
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
	if options.Access == nil || options.Platform == nil || options.Database == nil || options.Logger == nil {
		return nil, errors.New("httpapi: faltan dependencias (acceso, plataforma, base o registro)")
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
		database:       options.Database,
		logger:         options.Logger,
		origin:         origin,
		development:    options.Development,
		trustedProxies: options.TrustedProxies,
		static:         options.Static,
		clock:          clock,
	}
	return server.handler(), nil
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

// handler registra las rutas y las envuelve con el middleware.
//
// Cada ruta declara lo que exige con su guardia: ninguna (pública), pending (la sesión
// intermedia de dos pasos), account (una sesión completa, para lo de la propia cuenta) o
// admin (superadministrador con dos pasos activos).
func (server *Server) handler() http.Handler {
	api := http.NewServeMux()

	api.HandleFunc("GET /api/v1/health", server.handleHealth)

	// Acceso.
	api.HandleFunc("GET /api/v1/auth/session", server.handleSession)
	api.HandleFunc("POST /api/v1/auth/login", server.handleLogin)
	api.HandleFunc("POST /api/v1/auth/login/2fa", server.pending(server.handleLoginTwoFactor))
	api.HandleFunc("POST /api/v1/auth/logout", server.handleLogout)
	api.HandleFunc("POST /api/v1/auth/password/forgot", server.handleForgotPassword)
	api.HandleFunc("POST /api/v1/auth/password/reset", server.handleResetPassword)
	api.HandleFunc("POST /api/v1/auth/link/check", server.handleCheckLink)
	api.HandleFunc("POST /api/v1/auth/invitation/accept", server.handleAcceptInvitation)

	// Mi cuenta.
	api.HandleFunc("GET /api/v1/account", server.account(server.handleAccount))
	api.HandleFunc("POST /api/v1/account/password", server.account(server.handleChangePassword))
	api.HandleFunc("POST /api/v1/account/2fa/setup", server.account(server.handleTwoFactorSetup))
	api.HandleFunc("POST /api/v1/account/2fa/enable", server.account(server.handleTwoFactorEnable))
	api.HandleFunc("POST /api/v1/account/2fa/disable", server.account(server.handleTwoFactorDisable))
	api.HandleFunc("POST /api/v1/account/2fa/recovery-codes", server.account(server.handleRecoveryCodes))
	api.HandleFunc("GET /api/v1/account/sessions", server.account(server.handleListSessions))
	api.HandleFunc("DELETE /api/v1/account/sessions/{id}", server.account(server.handleRevokeSession))
	api.HandleFunc("POST /api/v1/account/sessions/revoke-others", server.account(server.handleRevokeOtherSessions))
	api.HandleFunc("GET /api/v1/account/trusted-devices", server.account(server.handleListTrustedDevices))
	api.HandleFunc("DELETE /api/v1/account/trusted-devices/{id}", server.account(server.handleDeleteTrustedDevice))

	// Panel del superadministrador.
	api.HandleFunc("GET /api/v1/admin/clients", server.admin(server.handleListClients))
	api.HandleFunc("POST /api/v1/admin/clients", server.admin(server.handleCreateClient))
	api.HandleFunc("GET /api/v1/admin/clients/{id}", server.admin(server.handleGetClient))
	api.HandleFunc("PATCH /api/v1/admin/clients/{id}", server.admin(server.handleUpdateClient))
	api.HandleFunc("POST /api/v1/admin/clients/{id}/suspend", server.admin(server.handleClientAction(server.platform.SuspendClient)))
	api.HandleFunc("POST /api/v1/admin/clients/{id}/reactivate", server.admin(server.handleClientAction(server.platform.ReactivateClient)))
	api.HandleFunc("GET /api/v1/admin/users", server.admin(server.handleListUsers))
	api.HandleFunc("POST /api/v1/admin/users/{id}/disable", server.admin(server.handleUserAction(server.platform.DisableUser)))
	api.HandleFunc("POST /api/v1/admin/users/{id}/enable", server.admin(server.handleUserAction(server.platform.EnableUser)))
	api.HandleFunc("POST /api/v1/admin/users/{id}/revoke-sessions", server.admin(server.handleUserAction(server.platform.RevokeUserSessions)))
	api.HandleFunc("POST /api/v1/admin/users/{id}/reset-2fa", server.admin(server.handleUserAction(server.platform.ResetUserTwoFactor)))
	api.HandleFunc("POST /api/v1/admin/users/{id}/resend-invitation", server.admin(server.handleUserAction(server.platform.ResendInvitation)))
	api.HandleFunc("POST /api/v1/admin/users/{id}/unlock", server.admin(server.handleUserAction(server.platform.UnlockUser)))
	api.HandleFunc("GET /api/v1/admin/audit", server.admin(server.handleListAudit))

	// Cualquier otra ruta bajo /api/ es un error en JSON, nunca la página del frontend.
	api.HandleFunc("/api/", server.handleUnknownRoute)

	root := http.NewServeMux()
	root.Handle("/api/", server.apiGate(api))
	if server.static != nil {
		root.Handle("/", server.static)
	} else {
		root.HandleFunc("/", http.NotFound)
	}
	return server.requestLog(server.securityHeaders(server.recoverer(root)))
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

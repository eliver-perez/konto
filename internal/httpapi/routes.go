package httpapi

import (
	"fmt"
	"net/http"
	"strings"
)

// access es lo que una ruta exige de quien la llama. Lo declara cada ruta en la tabla de
// routes y lo hace cumplir, para todas, la función guard: ningún manejador revisa la sesión
// por su cuenta.
type access int

// Tipos de acceso de una ruta.
//
// accessApp es a propósito el valor cero: una ruta que no declare nada queda como ruta de la
// aplicación, que es la más estricta de las que usa un usuario normal (exige sesión completa
// y la revisión de dos pasos). Para quedar exenta de esa revisión una ruta tiene que pedirlo
// por su nombre, y la prueba TestRoutesRequireTwoFactorSetup lleva la lista de las exentas.
const (
	// accessApp es una ruta de la aplicación (cliente, espacios y todo lo de las etapas
	// siguientes): sesión completa y, si el usuario está obligado a tener la verificación en
	// dos pasos, tenerla activa.
	accessApp access = iota
	// accessPublic es una ruta sin sesión: el estado del servidor y el acceso.
	accessPublic
	// accessPending es el segundo paso del inicio de sesión: exige la sesión intermedia que
	// se entrega después de la contraseña correcta.
	accessPending
	// accessAccount es Mi cuenta: sesión completa. Es la única con sesión completa que deja
	// pasar a quien todavía tiene que activar la verificación en dos pasos, porque aquí se activa.
	accessAccount
	// accessAdmin es el panel: superadministrador con la verificación en dos pasos activa
	// (sección 5.4).
	accessAdmin
)

// route es una ruta de la API: su dirección, lo que exige y quién la atiende.
type route struct {
	// method y path son el método HTTP y la dirección, con sus parámetros entre llaves.
	method string
	path   string
	// access es lo que la ruta exige de quien la llama.
	access access
	// open atiende una ruta pública (accessPublic).
	open http.HandlerFunc
	// handle atiende una ruta con sesión que no es del panel: recibe la sesión ya comprobada
	// por guard.
	handle sessionHandler
	// panel atiende una ruta del panel (accessAdmin): recibe al superadministrador ya
	// comprobado por guard.
	panel panelHandler
}

// public declara una ruta sin sesión.
func public(method string, path string, handler http.HandlerFunc) route {
	return route{method: method, path: path, access: accessPublic, open: handler}
}

// pending declara la ruta del segundo paso del inicio de sesión.
func pending(method string, path string, handler sessionHandler) route {
	return route{method: method, path: path, access: accessPending, handle: handler}
}

// account declara una ruta de Mi cuenta.
func account(method string, path string, handler sessionHandler) route {
	return route{method: method, path: path, access: accessAccount, handle: handler}
}

// admin declara una ruta del panel del superadministrador. Su manejador es de otro tipo que el
// de las demás rutas con sesión (panelHandler), así que no se puede declarar con app().
func admin(method string, path string, handler panelHandler) route {
	return route{method: method, path: path, access: accessAdmin, panel: handler}
}

// app declara una ruta de la aplicación. Es lo que corresponde a cualquier ruta nueva que
// use un usuario de un cliente.
func app(method string, path string, handler sessionHandler) route {
	return route{method: method, path: path, access: accessApp, handle: handler}
}

// routes es la tabla de todas las rutas de la API. Es el único lugar donde se registran: una
// ruta que no esté aquí no existe.
//
// Las rutas de un espacio (/api/v1/spaces/{space_id}/…) no revisan roles: cada una llama a
// una operación del servicio de espacios, que entra por su función única de autorización
// (spaces.InSpace) con la acción de la tabla de permisos que le corresponde.
func (server *Server) routes() []route {
	return []route{
		public("GET", "/api/v1/health", server.handleHealth),

		// Acceso.
		public("GET", "/api/v1/auth/session", server.handleSession),
		public("POST", "/api/v1/auth/login", server.handleLogin),
		pending("POST", "/api/v1/auth/login/2fa", server.handleLoginTwoFactor),
		public("POST", "/api/v1/auth/logout", server.handleLogout),
		public("POST", "/api/v1/auth/password/forgot", server.handleForgotPassword),
		public("POST", "/api/v1/auth/password/reset", server.handleResetPassword),
		public("POST", "/api/v1/auth/link/check", server.handleCheckLink),
		public("POST", "/api/v1/auth/invitation/accept", server.handleAcceptInvitation),

		// Mi cuenta.
		account("GET", "/api/v1/account", server.handleAccount),
		account("POST", "/api/v1/account/password", server.handleChangePassword),
		account("POST", "/api/v1/account/2fa/setup", server.handleTwoFactorSetup),
		account("POST", "/api/v1/account/2fa/enable", server.handleTwoFactorEnable),
		account("POST", "/api/v1/account/2fa/disable", server.handleTwoFactorDisable),
		account("POST", "/api/v1/account/2fa/recovery-codes", server.handleRecoveryCodes),
		account("GET", "/api/v1/account/sessions", server.handleListSessions),
		account("DELETE", "/api/v1/account/sessions/{id}", server.handleRevokeSession),
		account("POST", "/api/v1/account/sessions/revoke-others", server.handleRevokeOtherSessions),
		account("GET", "/api/v1/account/trusted-devices", server.handleListTrustedDevices),
		account("DELETE", "/api/v1/account/trusted-devices/{id}", server.handleDeleteTrustedDevice),

		// Panel del superadministrador.
		admin("GET", "/api/v1/admin/clients", server.handleListClients),
		admin("POST", "/api/v1/admin/clients", server.handleCreateClient),
		admin("GET", "/api/v1/admin/clients/{id}", server.handleGetClient),
		admin("PATCH", "/api/v1/admin/clients/{id}", server.handleUpdateClient),
		admin("POST", "/api/v1/admin/clients/{id}/suspend", server.handleClientAction(server.platform.SuspendClient)),
		admin("POST", "/api/v1/admin/clients/{id}/reactivate", server.handleClientAction(server.platform.ReactivateClient)),
		admin("GET", "/api/v1/admin/users", server.handleListUsers),
		admin("POST", "/api/v1/admin/users/{id}/disable", server.handleUserAction(server.platform.DisableUser)),
		admin("POST", "/api/v1/admin/users/{id}/enable", server.handleUserAction(server.platform.EnableUser)),
		admin("POST", "/api/v1/admin/users/{id}/revoke-sessions", server.handleUserAction(server.platform.RevokeUserSessions)),
		admin("POST", "/api/v1/admin/users/{id}/reset-2fa", server.handleUserAction(server.platform.ResetUserTwoFactor)),
		admin("POST", "/api/v1/admin/users/{id}/resend-invitation", server.handleUserAction(server.platform.ResendInvitation)),
		admin("POST", "/api/v1/admin/users/{id}/unlock", server.handleUserAction(server.platform.UnlockUser)),
		admin("GET", "/api/v1/admin/audit", server.handleListAudit),

		// Configuración del cliente (su titular): usuarios, exigir dos pasos y espacios.
		app("GET", "/api/v1/client", server.handleOwnClient),
		app("PATCH", "/api/v1/client", server.handleUpdateOwnClient),
		app("POST", "/api/v1/client/users", server.handleInviteClientUser),
		app("POST", "/api/v1/client/users/{user_id}/resend-invitation", server.handleClientUserAction(server.platform.ResendClientInvitation)),
		app("POST", "/api/v1/client/users/{user_id}/revoke", server.handleClientUserAction(server.platform.RevokeClientUser)),
		app("POST", "/api/v1/client/users/{user_id}/restore", server.handleClientUserAction(server.platform.RestoreClientUser)),
		app("GET", "/api/v1/client/spaces", server.handleClientSpaces),
		app("POST", "/api/v1/client/spaces", server.handleCreateSpace),
		app("PATCH", "/api/v1/client/spaces/{space_id}", server.handleRenameSpace),
		app("POST", "/api/v1/client/spaces/{space_id}/archive", server.handleClientSpaceAction(server.spaces.Archive)),
		app("POST", "/api/v1/client/spaces/{space_id}/restore", server.handleClientSpaceAction(server.spaces.Restore)),

		// Espacios: el selector y la configuración de cada espacio.
		app("GET", "/api/v1/spaces", server.handleMySpaces),
		app("GET", "/api/v1/spaces/{space_id}", server.handleGetSpace),
		app("PATCH", "/api/v1/spaces/{space_id}", server.handleUpdateSpace),
		app("POST", "/api/v1/spaces/{space_id}/select", server.handleSelectSpace),
		app("GET", "/api/v1/spaces/{space_id}/members", server.handleListMembers),
		app("PUT", "/api/v1/spaces/{space_id}/members/{user_id}", server.handleSetMember),
		app("DELETE", "/api/v1/spaces/{space_id}/members/{user_id}", server.handleRemoveMember),
		app("GET", "/api/v1/spaces/{space_id}/people", server.handleListPeople),
		app("POST", "/api/v1/spaces/{space_id}/people", server.handleCreatePerson),
		app("PATCH", "/api/v1/spaces/{space_id}/people/{person_id}", server.handleUpdatePerson),
		app("POST", "/api/v1/spaces/{space_id}/people/{person_id}/archive", server.handlePersonAction(server.spaces.ArchivePerson)),
		app("POST", "/api/v1/spaces/{space_id}/people/{person_id}/restore", server.handlePersonAction(server.spaces.RestorePerson)),
		app("GET", "/api/v1/spaces/{space_id}/audit", server.handleSpaceAudit),
	}
}

// guard envuelve el manejador de una ruta con lo que su tipo de acceso exige. Es el único
// lugar donde se decide si una petición con sesión pasa:
//
//  1. La sesión: intermedia para accessPending y completa para las demás; y el token CSRF
//     si la petición modifica datos.
//  2. La revisión de dos pasos (sección 5.4, D-016): quien está obligado a activar la
//     verificación en dos pasos y no lo ha hecho recibe two_factor_setup_required en toda
//     ruta con sesión completa, salvo las de Mi cuenta, que es donde se activa. La regla está
//     escrita como excepción y no como lista de rutas protegidas: una ruta nueva queda
//     protegida sin que nadie tenga que acordarse.
//  3. El panel exige además ser superadministrador, y solo a sus manejadores se les entrega
//     el autor de la operación (platform.Actor).
func (server *Server) guard(entry route) http.HandlerFunc {
	if entry.access == accessPublic {
		return entry.open
	}
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := server.requireSession(w, r, entry.access == accessPending)
		if !ok {
			return
		}
		identity := session.identity
		if entry.access == accessAdmin && !identity.IsSuperadmin {
			writeError(w, http.StatusForbidden, codeForbidden, "No tienes permiso para entrar a esta sección.")
			return
		}
		exempt := entry.access == accessPending || entry.access == accessAccount
		// El panel pide los dos pasos activos sin más condición, aunque para un
		// superadministrador «obligado y sin activar» ya dice lo mismo.
		missing := identity.MustEnableTwoFactor() || (entry.access == accessAdmin && !identity.TwoFactorEnabled)
		if !exempt && missing {
			writeError(w, http.StatusForbidden, codeTwoFactorSetup, "Activa la verificación en dos pasos para continuar.")
			return
		}
		if entry.access == accessAdmin {
			entry.panel(w, r, server.actor(r, session))
			return
		}
		entry.handle(w, r, session)
	}
}

// checkRoutes revisa que la tabla de rutas esté bien formada: cada ruta con su método, su
// dirección bajo /api/v1/ y el manejador que corresponde a su tipo de acceso, y ninguna
// repetida. Además, las rutas del panel son exactamente las que están bajo /api/v1/admin/:
// una ruta del panel no puede quedar con otra dirección ni una dirección del panel con otro
// tipo de acceso. Un error aquí es de programación y detiene el arranque.
func checkRoutes(table []route) error {
	seen := map[string]bool{}
	for _, entry := range table {
		name := entry.method + " " + entry.path
		if entry.method == "" || !strings.HasPrefix(entry.path, "/api/v1/") {
			return fmt.Errorf("httpapi: la ruta %q no tiene método o no está bajo /api/v1/", name)
		}
		if seen[name] {
			return fmt.Errorf("httpapi: la ruta %q está repetida", name)
		}
		seen[name] = true
		if (entry.access == accessAdmin) != strings.HasPrefix(entry.path, "/api/v1/admin/") {
			return fmt.Errorf("httpapi: la ruta %q debe ser del panel si y solo si está bajo /api/v1/admin/", name)
		}
		switch entry.access {
		case accessPublic:
			if entry.open == nil || entry.handle != nil || entry.panel != nil {
				return fmt.Errorf("httpapi: la ruta pública %q debe tener solo el manejador sin sesión", name)
			}
		case accessAdmin:
			if entry.panel == nil || entry.open != nil || entry.handle != nil {
				return fmt.Errorf("httpapi: la ruta del panel %q debe tener solo el manejador del panel", name)
			}
		default:
			if entry.handle == nil || entry.open != nil || entry.panel != nil {
				return fmt.Errorf("httpapi: la ruta %q debe tener solo el manejador con sesión", name)
			}
		}
	}
	return nil
}

package httpapi

import (
	"errors"
	"net/http"

	"github.com/eliver-perez/konto/internal/auth"
)

// sessionUser es el usuario de la sesión como lo ve el frontend.
type sessionUser struct {
	ID                string `json:"id"`
	Email             string `json:"email"`
	Name              string `json:"name"`
	IsSuperadmin      bool   `json:"is_superadmin"`
	IsClientOwner     bool   `json:"is_client_owner"`
	TwoFactorEnabled  bool   `json:"two_factor_enabled"`
	TwoFactorRequired bool   `json:"two_factor_required"`
}

// sessionClient es el cliente del usuario de la sesión.
type sessionClient struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
}

// sessionResponse es el estado de la sesión del navegador. Con él, el frontend decide qué
// pantalla mostrar: el inicio de sesión, el código de dos pasos, la activación obligatoria
// de dos pasos o la aplicación.
type sessionResponse struct {
	// Authenticated dice si hay una sesión completa.
	Authenticated bool `json:"authenticated"`
	// PendingTwoFactor dice si la contraseña ya se aceptó y falta el código de dos pasos.
	PendingTwoFactor bool `json:"pending_two_factor"`
	// MustEnableTwoFactor dice si el usuario tiene que activar la verificación en dos pasos
	// antes de usar la aplicación.
	MustEnableTwoFactor bool `json:"must_enable_two_factor"`
	// CSRFToken es el valor que el frontend manda en X-CSRF-Token al modificar datos.
	CSRFToken string `json:"csrf_token"`
	// User y Client solo vienen con una sesión completa.
	User   *sessionUser   `json:"user"`
	Client *sessionClient `json:"client"`
}

// describeSession arma el estado de la sesión para el frontend. identity en nil es un
// navegador sin sesión.
func describeSession(identity *auth.Identity) sessionResponse {
	if identity == nil {
		return sessionResponse{}
	}
	// Mientras falta el código de dos pasos no se entrega ningún dato de la cuenta.
	if identity.PendingTwoFactor {
		return sessionResponse{PendingTwoFactor: true, CSRFToken: identity.CSRFToken}
	}
	response := sessionResponse{
		Authenticated:       true,
		MustEnableTwoFactor: identity.MustEnableTwoFactor(),
		CSRFToken:           identity.CSRFToken,
		User: &sessionUser{
			ID:                identity.UserID,
			Email:             identity.Email,
			Name:              identity.Name,
			IsSuperadmin:      identity.IsSuperadmin,
			IsClientOwner:     identity.IsClientOwner,
			TwoFactorEnabled:  identity.TwoFactorEnabled,
			TwoFactorRequired: identity.TwoFactorRequired,
		},
	}
	if identity.ClientID != "" {
		response.Client = &sessionClient{
			ID:       identity.ClientID,
			Name:     identity.ClientName,
			Timezone: identity.ClientTimezone,
		}
	}
	return response
}

// handleSession devuelve el estado de la sesión del navegador. Es lo primero que pide el
// frontend al cargar. Sin sesión responde 200 con authenticated en falso, no un error.
func (server *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	session, err := server.readSession(r)
	if err != nil {
		server.writeInternalError(w, r, err)
		return
	}
	if session == nil {
		server.forgetSessionCookie(w, r)
		writeJSON(w, http.StatusOK, describeSession(nil))
		return
	}
	writeJSON(w, http.StatusOK, describeSession(&session.identity))
}

// handleLogin es el primer paso del inicio de sesión: correo y contraseña. Si la cuenta
// tiene verificación en dos pasos y el navegador no está recordado, la respuesta trae
// pending_two_factor y la cookie es la de la sesión intermedia.
func (server *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	check.text("email", input.Email)
	check.secret("password", input.Password)
	if !check.ok(w) {
		return
	}

	previous, err := server.readSession(r)
	if err != nil {
		server.writeInternalError(w, r, err)
		return
	}
	result, err := server.access.Login(r.Context(), input.Email, input.Password, server.requestInfo(r))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	server.startSession(w, r, result, previous)
	writeJSON(w, http.StatusOK, describeSession(&result.Session.Identity))
}

// handleLoginTwoFactor es el segundo paso: el código de la app autenticadora o uno de
// recuperación. remember pide recordar este navegador por 90 días.
func (server *Server) handleLoginTwoFactor(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Code     string `json:"code"`
		Remember bool   `json:"remember"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	check.secret("code", input.Code)
	if !check.ok(w) {
		return
	}

	result, err := server.access.VerifyTwoFactor(r.Context(), session.token, input.Code, input.Remember, server.requestInfo(r))
	if err != nil {
		// Con la cuenta bloqueada o el acceso a medias vencido, la cookie ya no sirve: hay
		// que empezar otra vez desde la contraseña.
		var locked *auth.LockedError
		if errors.As(err, &locked) || errors.Is(err, auth.ErrNotAuthenticated) {
			server.clearCookie(w, sessionCookie)
		}
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	// La sesión intermedia ya la cerró el servicio al aceptar el código.
	server.startSession(w, r, result, nil)
	writeJSON(w, http.StatusOK, describeSession(&result.Session.Identity))
}

// handleLogout cierra la sesión del navegador. Se puede llamar sin sesión: el resultado es
// el mismo, el navegador se queda sin ella.
func (server *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	session, err := server.readSession(r)
	if err != nil {
		server.writeInternalError(w, r, err)
		return
	}
	if session != nil {
		if !validCSRF(r, session.identity.CSRFToken) {
			writeError(w, http.StatusForbidden, codeCSRF, "La petición no es válida. Recarga la página e inténtalo de nuevo.")
			return
		}
		if err := server.access.Logout(r.Context(), session.identity, server.requestInfo(r)); err != nil {
			server.writeInternalError(w, r, err)
			return
		}
	}
	server.forgetSessionCookie(w, r)
	writeNoContent(w)
}

// handleForgotPassword atiende «¿Olvidaste tu contraseña?». Responde lo mismo exista o no
// la cuenta, para que no se pueda averiguar qué correos están registrados.
func (server *Server) handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	check.text("email", input.Email)
	if !check.ok(w) {
		return
	}
	if err := server.access.RequestPasswordReset(r.Context(), input.Email, server.requestInfo(r)); err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeNoContent(w)
}

// handleResetPassword define una contraseña nueva con el enlace del correo. No inicia
// sesión: el usuario entra después con su contraseña nueva.
func (server *Server) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	check.secret("token", input.Token)
	check.secret("password", input.Password)
	if !check.ok(w) {
		return
	}
	if err := server.access.ResetPassword(r.Context(), input.Token, input.Password, server.requestInfo(r)); err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	// Las cookies de este navegador no se tocan: no se sabe si son del mismo usuario. Si lo
	// son, su sesión ya quedó cerrada y la cookie se borra en la siguiente petición.
	writeNoContent(w)
}

// handleCheckLink dice si un enlace de invitación o de restablecimiento sigue siendo válido
// y de quién es, para mostrar el formulario. No lo consume.
func (server *Server) handleCheckLink(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token string `json:"token"`
		Kind  string `json:"kind"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	check.secret("token", input.Token)
	check.oneOf("kind", input.Kind, auth.TokenInvitation, auth.TokenPasswordReset)
	if !check.ok(w) {
		return
	}
	link, err := server.access.CheckLink(r.Context(), input.Token, input.Kind)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"kind":  link.Kind,
		"email": link.Email,
		"name":  link.Name,
	})
}

// handleAcceptInvitation acepta una invitación: el usuario define su contraseña y queda con
// la sesión iniciada.
func (server *Server) handleAcceptInvitation(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	check.secret("token", input.Token)
	check.secret("password", input.Password)
	if !check.ok(w) {
		return
	}

	previous, err := server.readSession(r)
	if err != nil {
		server.writeInternalError(w, r, err)
		return
	}
	result, err := server.access.AcceptInvitation(r.Context(), input.Token, input.Password, server.requestInfo(r))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	server.startSession(w, r, result, previous)
	writeJSON(w, http.StatusOK, describeSession(&result.Session.Identity))
}

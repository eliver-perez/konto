package httpapi

import (
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/eliver-perez/konto/internal/auth"
)

// writeAccountError responde a un error de una operación de Mi cuenta.
//
// Si la operación bloqueó la cuenta (varios intentos fallidos al confirmar la contraseña o
// el código), el servicio ya cerró todas las sesiones del usuario: aquí se le quitan al
// navegador las cookies que dejaron de servir. En cambio, si la cuenta ya estaba bloqueada
// porque alguien falló su contraseña desde fuera, la sesión sigue abierta y las cookies no
// se tocan: un extraño no debe poder sacar al usuario de su sesión.
func (server *Server) writeAccountError(w http.ResponseWriter, r *http.Request, err error, fields passwordField) {
	var locked *auth.LockedError
	closedByLock := errors.As(err, &locked) && locked.SessionClosed
	if closedByLock || errors.Is(err, auth.ErrNotAuthenticated) {
		server.clearCookie(w, sessionCookie)
		server.clearCookie(w, trustedCookie)
	}
	server.writeServiceError(w, r, err, fields)
}

// handleAccount devuelve el estado de la cuenta: verificación en dos pasos, códigos de
// recuperación que quedan y la fecha del último cambio de contraseña.
func (server *Server) handleAccount(w http.ResponseWriter, r *http.Request, session sessionState) {
	summary, err := server.access.Summary(r.Context(), session.identity)
	if err != nil {
		server.writeAccountError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// handleChangePassword cambia la contraseña. Al cambiarla se cierran todas las sesiones del
// usuario, también esta: el frontend lo manda al inicio de sesión.
func (server *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	check.secret("current_password", input.CurrentPassword)
	check.secret("new_password", input.NewPassword)
	if !check.ok(w) {
		return
	}
	fields := passwordField{policy: "new_password", current: "current_password"}
	err := server.access.ChangePassword(r.Context(), session.identity, input.CurrentPassword, input.NewPassword, server.requestInfo(r))
	if err != nil {
		server.writeAccountError(w, r, err, fields)
		return
	}
	server.clearCookie(w, sessionCookie)
	server.clearCookie(w, trustedCookie)
	writeNoContent(w)
}

// handleTwoFactorSetup inicia la activación de la verificación en dos pasos. Pide la
// contraseña y devuelve el secreto, para capturarlo a mano, y el código QR como imagen PNG
// en base64. Si la cuenta ya la tiene activa (cambio de teléfono), pide además un código
// vigente, de la app o de recuperación.
func (server *Server) handleTwoFactorSetup(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	check.secret("password", input.Password)
	if session.identity.TwoFactorEnabled {
		check.secret("code", input.Code)
	}
	if !check.ok(w) {
		return
	}
	setup, err := server.access.BeginTwoFactorSetup(r.Context(), session.identity, input.Password, input.Code, server.requestInfo(r))
	if err != nil {
		server.writeAccountError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"secret": setup.Secret,
		"uri":    setup.URI,
		"qr_png": base64.StdEncoding.EncodeToString(setup.QRPNG),
	})
}

// handleTwoFactorEnable confirma la activación con un código de la app autenticadora y
// devuelve los códigos de recuperación, que solo se muestran esta vez.
func (server *Server) handleTwoFactorEnable(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	check.secret("code", input.Code)
	if !check.ok(w) {
		return
	}
	codes, err := server.access.ConfirmTwoFactorSetup(r.Context(), session.identity, input.Code, server.requestInfo(r))
	if err != nil {
		server.writeAccountError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"recovery_codes": codes})
}

// handleTwoFactorDisable desactiva la verificación en dos pasos. Pide la contraseña y un
// código. Quien está obligado a tenerla activa no puede desactivarla.
func (server *Server) handleTwoFactorDisable(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	check.secret("password", input.Password)
	check.secret("code", input.Code)
	if !check.ok(w) {
		return
	}
	err := server.access.DisableTwoFactor(r.Context(), session.identity, input.Password, input.Code, server.requestInfo(r))
	if err != nil {
		server.writeAccountError(w, r, err, passwordField{})
		return
	}
	// Al desactivarla se olvidan los dispositivos recordados: la cookie ya no sirve.
	server.clearCookie(w, trustedCookie)
	writeNoContent(w)
}

// handleRecoveryCodes genera códigos de recuperación nuevos; los anteriores dejan de valer.
// Pide la contraseña y un código.
func (server *Server) handleRecoveryCodes(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	check.secret("password", input.Password)
	check.secret("code", input.Code)
	if !check.ok(w) {
		return
	}
	codes, err := server.access.RegenerateRecoveryCodes(r.Context(), session.identity, input.Password, input.Code, server.requestInfo(r))
	if err != nil {
		server.writeAccountError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"recovery_codes": codes})
}

// handleListSessions devuelve las sesiones abiertas del usuario.
func (server *Server) handleListSessions(w http.ResponseWriter, r *http.Request, session sessionState) {
	sessions, err := server.access.ListSessions(r.Context(), session.identity)
	if err != nil {
		server.writeAccountError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string][]auth.SessionInfo{"items": sessions})
}

// handleRevokeSession cierra una de las sesiones del usuario. Si es la de este navegador,
// equivale a cerrar sesión.
func (server *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request, session sessionState) {
	id := r.PathValue("id")
	if err := server.access.RevokeSession(r.Context(), session.identity, id, server.requestInfo(r)); err != nil {
		server.writeAccountError(w, r, err, passwordField{})
		return
	}
	if id == session.identity.SessionID {
		server.clearCookie(w, sessionCookie)
	}
	writeNoContent(w)
}

// handleRevokeOtherSessions cierra todas las sesiones del usuario menos la de este navegador.
func (server *Server) handleRevokeOtherSessions(w http.ResponseWriter, r *http.Request, session sessionState) {
	closed, err := server.access.RevokeOtherSessions(r.Context(), session.identity, server.requestInfo(r))
	if err != nil {
		server.writeAccountError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"closed": closed})
}

// handleListTrustedDevices devuelve los dispositivos recordados del usuario.
func (server *Server) handleListTrustedDevices(w http.ResponseWriter, r *http.Request, session sessionState) {
	devices, err := server.access.ListTrustedDevices(r.Context(), session.identity, server.cookieValue(r, trustedCookie))
	if err != nil {
		server.writeAccountError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string][]auth.TrustedDeviceInfo{"items": devices})
}

// handleDeleteTrustedDevice olvida un dispositivo recordado: la próxima vez que se entre
// desde él se pedirá el código de dos pasos.
func (server *Server) handleDeleteTrustedDevice(w http.ResponseWriter, r *http.Request, session sessionState) {
	err := server.access.DeleteTrustedDevice(r.Context(), session.identity, r.PathValue("id"), server.requestInfo(r))
	if err != nil {
		server.writeAccountError(w, r, err, passwordField{})
		return
	}
	writeNoContent(w)
}

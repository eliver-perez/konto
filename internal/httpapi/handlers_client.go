package httpapi

import (
	"context"
	"net/http"

	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Configuración del cliente (sección 15.3): lo que su titular hace sobre sus usuarios y sus
// espacios. Que quien llama sea el titular lo comprueban los servicios (y, debajo, la base):
// aquí solo se traduce entre HTTP y ellos.

// handleOwnClient devuelve el cliente de la sesión con sus usuarios y cuántos caben todavía.
func (server *Server) handleOwnClient(w http.ResponseWriter, r *http.Request, session sessionState) {
	client, err := server.platform.OwnClient(r.Context(), server.caller(r, session))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, client)
}

// handleUpdateOwnClient cambia lo que el titular decide sobre su cliente. Por ahora, una sola
// cosa: exigir la verificación en dos pasos a todos sus usuarios (sección 5.4).
func (server *Server) handleUpdateOwnClient(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		RequireTwoFactor *bool `json:"require_2fa"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	if input.RequireTwoFactor == nil {
		check.add("require_2fa", "Este dato es obligatorio.")
	}
	if !check.ok(w) {
		return
	}
	client, err := server.platform.SetRequireTwoFactor(r.Context(), server.caller(r, session), *input.RequireTwoFactor)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, client)
}

// handleInviteClientUser da de alta a un usuario adicional del cliente, que recibe su
// invitación por correo. Si el cliente ya llegó a su límite responde 409 con el motivo.
func (server *Server) handleInviteClientUser(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	user, err := server.platform.InviteClientUser(r.Context(), server.caller(r, session), platform.ClientUserInput{
		Name:  input.Name,
		Email: input.Email,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, user)
}

// clientUserAction es una operación del titular sobre un usuario de su cliente que no
// necesita más datos que su identificador: reenviar la invitación, revocar el acceso y
// restaurarlo.
type clientUserAction func(ctx context.Context, caller platform.Caller, id string) (platform.ClientUser, error)

// handleClientUserAction arma el manejador de una operación sobre un usuario del cliente.
// Responde con el usuario como quedó.
func (server *Server) handleClientUserAction(action clientUserAction) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session sessionState) {
		user, err := action(r.Context(), server.caller(r, session), r.PathValue("user_id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, user)
	}
}

// handleCancelClientInvitation cancela la invitación pendiente de un usuario del cliente. La
// cuenta invitada deja de existir, así que responde sin contenido.
func (server *Server) handleCancelClientInvitation(w http.ResponseWriter, r *http.Request, session sessionState) {
	err := server.platform.CancelClientInvitation(r.Context(), server.caller(r, session), r.PathValue("user_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeNoContent(w)
}

// handleClientSpaces devuelve todos los espacios del cliente, archivados incluidos, con
// cuántos miembros tiene cada uno.
func (server *Server) handleClientSpaces(w http.ResponseWriter, r *http.Request, session sessionState) {
	list, err := server.spaces.All(r.Context(), server.caller(r, session))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

// handleCreateSpace crea un espacio en el cliente. La zona horaria es opcional: sin ella se
// usa la del cliente.
func (server *Server) handleCreateSpace(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Name     string `json:"name"`
		Timezone string `json:"timezone"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	space, err := server.spaces.Create(r.Context(), server.caller(r, session), spaces.SpaceInput{
		Name:     input.Name,
		Timezone: input.Timezone,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, space)
}

// handleRenameSpace cambia el nombre de un espacio del cliente.
func (server *Server) handleRenameSpace(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Name *string `json:"name"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	if input.Name == nil {
		check.add("name", "Este dato es obligatorio.")
	}
	if !check.ok(w) {
		return
	}
	space, err := server.spaces.Rename(r.Context(), server.caller(r, session), r.PathValue("space_id"), *input.Name)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, space)
}

// clientSpaceAction es una operación del titular del cliente sobre uno de sus espacios que no
// necesita más datos que su identificador: archivarlo y restaurarlo.
type clientSpaceAction func(ctx context.Context, caller platform.Caller, spaceID string) (spaces.Space, error)

// handleClientSpaceAction arma el manejador de una operación sobre un espacio del cliente.
// Responde con el espacio como quedó.
func (server *Server) handleClientSpaceAction(action clientSpaceAction) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session sessionState) {
		space, err := action(r.Context(), server.caller(r, session), r.PathValue("space_id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, space)
	}
}

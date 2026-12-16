package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/platform"
)

// auditCategories son los grupos de acciones por los que se puede filtrar la bitácora de
// plataforma: el prefijo de la acción (auth.login, client.created, etcétera).
var auditCategories = []string{"", "auth", "client", "user", "superadmin", "catalog", "mail"}

// handleListClients devuelve una página de clientes. Parámetros: q (búsqueda), status,
// cursor y limit.
func (server *Server) handleListClients(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	query := r.URL.Query()
	var check fieldCheck
	status := query.Get("status")
	check.oneOf("status", status, "", platform.ClientActive, platform.ClientSuspended)
	limit := queryLimit(r, &check)
	if !check.ok(w) {
		return
	}
	page, err := server.platform.ListClients(r.Context(), platform.ClientFilter{
		Search: querySearch(r),
		Status: status,
		Cursor: query.Get("cursor"),
		Limit:  limit,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// handleCreateClient da de alta un cliente con su titular, que recibe la invitación por correo.
func (server *Server) handleCreateClient(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	var input struct {
		Name          string `json:"name"`
		OwnerName     string `json:"owner_name"`
		OwnerEmail    string `json:"owner_email"`
		MaxExtraUsers *int   `json:"max_extra_users"`
		Timezone      string `json:"timezone"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	client, err := server.platform.CreateClient(r.Context(), actor, platform.ClientInput{
		Name:          input.Name,
		OwnerName:     input.OwnerName,
		OwnerEmail:    input.OwnerEmail,
		MaxExtraUsers: input.MaxExtraUsers,
		Timezone:      input.Timezone,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, client)
}

// handleGetClient devuelve un cliente con sus usuarios.
func (server *Server) handleGetClient(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	detail, err := server.platform.GetClient(r.Context(), r.PathValue("id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleUpdateClient cambia el nombre, el límite de usuarios adicionales o la zona horaria
// de un cliente. Solo se modifican los campos que vienen en la petición.
func (server *Server) handleUpdateClient(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	var input struct {
		Name          *string `json:"name"`
		MaxExtraUsers *int    `json:"max_extra_users"`
		Timezone      *string `json:"timezone"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	client, err := server.platform.UpdateClient(r.Context(), actor, r.PathValue("id"), platform.ClientUpdate{
		Name:          input.Name,
		MaxExtraUsers: input.MaxExtraUsers,
		Timezone:      input.Timezone,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, client)
}

// clientAction es una operación del panel sobre un cliente que no necesita más datos que su
// identificador: suspender y reactivar.
type clientAction func(ctx context.Context, actor platform.Actor, id string) (platform.Client, error)

// handleClientAction arma el manejador de una operación sobre un cliente. Responde con el
// cliente como quedó.
func (server *Server) handleClientAction(action clientAction) panelHandler {
	return func(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
		client, err := action(r.Context(), actor, r.PathValue("id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, client)
	}
}

// handleListUsers devuelve una página de usuarios de toda la plataforma. Parámetros: q
// (búsqueda), client_id, status, cursor y limit.
func (server *Server) handleListUsers(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	query := r.URL.Query()
	var check fieldCheck
	status := query.Get("status")
	check.oneOf("status", status, "", auth.StatusInvited, auth.StatusActive, auth.StatusDisabled)
	limit := queryLimit(r, &check)
	if !check.ok(w) {
		return
	}
	page, err := server.platform.ListUsers(r.Context(), platform.UserFilter{
		Search:   querySearch(r),
		ClientID: query.Get("client_id"),
		Status:   status,
		Cursor:   query.Get("cursor"),
		Limit:    limit,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// userAction es una operación del panel sobre un usuario que no necesita más datos que su
// identificador: desactivar, reactivar, cerrar sesiones, restablecer la verificación en dos
// pasos, reenviar la invitación y desbloquear.
type userAction func(ctx context.Context, actor platform.Actor, id string) (platform.User, error)

// handleUserAction arma el manejador de una operación sobre un usuario. Responde con el
// usuario como quedó.
func (server *Server) handleUserAction(action userAction) panelHandler {
	return func(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
		user, err := action(r.Context(), actor, r.PathValue("id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, user)
	}
}

// resentInvitation es la respuesta de reenviar una invitación desde el panel: el usuario como
// quedó y, solo si no hay servidor de correo, el enlace nuevo para copiarlo (D-049).
type resentInvitation struct {
	platform.User
	InvitationLink string `json:"invitation_link,omitempty"`
}

// handleResendInvitation genera una invitación nueva para un usuario. Sin servidor de correo
// la respuesta trae el enlace, que no se vuelve a mostrar: no queda en el registro del servidor
// (que no anota cuerpos) y la respuesta no se guarda en caché.
func (server *Server) handleResendInvitation(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	user, link, err := server.platform.ResendInvitation(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, resentInvitation{User: user, InvitationLink: link})
}

// handleListAudit devuelve una página de la bitácora de plataforma, de lo más reciente a lo
// más antiguo. Parámetros: category, q (búsqueda), from y to (instantes en formato RFC 3339:
// desde from incluido hasta to excluido), cursor y limit.
//
// Las fechas llegan como instantes y no como días: el frontend calcula dónde empieza y
// termina cada día en la zona horaria de quien consulta.
func (server *Server) handleListAudit(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	query := r.URL.Query()
	var check fieldCheck
	category := query.Get("category")
	check.oneOf("category", category, auditCategories...)
	filter := audit.Filter{
		Category: category,
		Search:   querySearch(r),
		From:     queryInstant(r, "from", &check),
		To:       queryInstant(r, "to", &check),
		Cursor:   query.Get("cursor"),
		Limit:    queryLimit(r, &check),
	}
	if !check.ok(w) {
		return
	}

	var page audit.Page
	err := server.database.InPlatform(r.Context(), func(tx pgx.Tx) error {
		var err error
		page, err = audit.ListPlatform(r.Context(), tx, filter)
		return err
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// queryInstant lee un parámetro que es un instante en formato RFC 3339 y anota el problema
// si no lo es. Vacío devuelve el valor cero: sin límite.
func queryInstant(r *http.Request, name string, check *fieldCheck) time.Time {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return time.Time{}
	}
	instant, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		check.add(name, "La fecha no es válida.")
		return time.Time{}
	}
	return instant
}

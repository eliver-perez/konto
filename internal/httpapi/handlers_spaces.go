package httpapi

import (
	"context"
	"net/http"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Rutas de los espacios: el selector, la configuración de cada espacio (zona horaria,
// miembros y personas) y su bitácora.
//
// Ningún manejador revisa roles. Cada uno llama a una operación del servicio de espacios, y
// es el servicio el que entra al espacio por su función única de autorización con la acción
// de la tabla de permisos que le corresponde (sección 6.2).

// handleMySpaces devuelve los espacios donde el usuario tiene rol y el último que usó: lo que
// necesita el selector de espacio de la barra superior.
func (server *Server) handleMySpaces(w http.ResponseWriter, r *http.Request, session sessionState) {
	overview, err := server.spaces.Mine(r.Context(), server.caller(r, session))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

// handleGetSpace devuelve un espacio con el rol que el usuario tiene en él.
func (server *Server) handleGetSpace(w http.ResponseWriter, r *http.Request, session sessionState) {
	space, err := server.spaces.Get(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, space)
}

// handleUpdateSpace cambia la configuración propia de un espacio. Por ahora, su zona horaria.
// (El nombre lo cambia el titular del cliente, en la configuración del cliente.)
func (server *Server) handleUpdateSpace(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Timezone *string `json:"timezone"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	if input.Timezone == nil {
		check.add("timezone", "Este dato es obligatorio.")
	}
	if !check.ok(w) {
		return
	}
	space, err := server.spaces.SetTimezone(r.Context(), server.caller(r, session), r.PathValue("space_id"), *input.Timezone)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, space)
}

// handleSelectSpace anota que el usuario está usando un espacio, para abrirle ese la
// siguiente vez.
func (server *Server) handleSelectSpace(w http.ResponseWriter, r *http.Request, session sessionState) {
	err := server.spaces.Remember(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeNoContent(w)
}

// handleListMembers devuelve quién tiene rol en el espacio y a quién más del cliente se le
// puede dar.
func (server *Server) handleListMembers(w http.ResponseWriter, r *http.Request, session sessionState) {
	list, err := server.spaces.Members(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// handleSetMember da a un usuario del cliente un rol en el espacio, o le cambia el que tiene.
// person_id es opcional y solo cuenta al agregarlo: lo liga con una persona que ya existía.
func (server *Server) handleSetMember(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Role     string `json:"role"`
		PersonID string `json:"person_id"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	member, err := server.spaces.SetMember(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("user_id"), spaces.MemberInput{
		Role:     input.Role,
		PersonID: input.PersonID,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, member)
}

// handleRemoveMember le quita a un usuario su rol en el espacio.
func (server *Server) handleRemoveMember(w http.ResponseWriter, r *http.Request, session sessionState) {
	err := server.spaces.RemoveMember(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("user_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeNoContent(w)
}

// handleListPeople devuelve las personas del espacio y las claves de color que se pueden elegir.
func (server *Server) handleListPeople(w http.ResponseWriter, r *http.Request, session sessionState) {
	people, err := server.spaces.People(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": people, "colors": spaces.PersonColors})
}

// handleCreatePerson crea una persona en el espacio. El color y el usuario ligado son opcionales.
func (server *Server) handleCreatePerson(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Name   string `json:"name"`
		Color  string `json:"color"`
		UserID string `json:"user_id"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	person, err := server.spaces.CreatePerson(r.Context(), server.caller(r, session), r.PathValue("space_id"), spaces.PersonInput{
		Name:   input.Name,
		Color:  input.Color,
		UserID: input.UserID,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, person)
}

// handleUpdatePerson cambia el nombre, el color o el usuario ligado de una persona. Solo se
// modifican los campos que vienen en la petición; user_id vacío le quita el usuario.
func (server *Server) handleUpdatePerson(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Name   *string `json:"name"`
		Color  *string `json:"color"`
		UserID *string `json:"user_id"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	person, err := server.spaces.UpdatePerson(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("person_id"), spaces.PersonUpdate{
		Name:   input.Name,
		Color:  input.Color,
		UserID: input.UserID,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, person)
}

// personAction es una operación sobre una persona que no necesita más datos que su
// identificador: archivarla y restaurarla.
type personAction func(ctx context.Context, caller platform.Caller, spaceID string, personID string) (spaces.Person, error)

// handlePersonAction arma el manejador de una operación sobre una persona. Responde con la
// persona como quedó.
func (server *Server) handlePersonAction(action personAction) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session sessionState) {
		person, err := action(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("person_id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, person)
	}
}

// handleSpaceAudit devuelve una página de la bitácora del espacio, de lo más reciente a lo
// más antiguo (sección 14). Parámetros: from y to (instantes RFC 3339: desde from incluido
// hasta to excluido), user_id, entity, action, cursor y limit.
//
// Como en la bitácora de plataforma, las fechas llegan como instantes: el frontend calcula
// dónde empieza y termina cada día, aquí en la zona horaria del espacio (D-020).
func (server *Server) handleSpaceAudit(w http.ResponseWriter, r *http.Request, session sessionState) {
	query := r.URL.Query()
	var check fieldCheck
	filter := audit.SpaceFilter{
		UserID: query.Get("user_id"),
		Entity: query.Get("entity"),
		Action: query.Get("action"),
		From:   queryInstant(r, "from", &check),
		To:     queryInstant(r, "to", &check),
		Cursor: query.Get("cursor"),
		Limit:  queryLimit(r, &check),
	}
	if !check.ok(w) {
		return
	}
	page, err := server.spaces.Audit(r.Context(), server.caller(r, session), r.PathValue("space_id"), filter)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, page)
}

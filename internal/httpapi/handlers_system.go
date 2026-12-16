package httpapi

import (
	"net/http"

	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/platform"
)

// outboxResponse es la cola de correo del panel con la forma de entregar el correo, para
// avisar cuando no hay servidor configurado (D-051).
type outboxResponse struct {
	platform.OutboxView
	// Delivery es smtp, folder o none.
	Delivery string `json:"delivery"`
}

// handleOutbox devuelve los correos de la cola en un estado. Parámetro: status (pending, sent
// o failed; vacío es pending). Solo trae lo que está en claro: nunca el asunto ni los cuerpos.
func (server *Server) handleOutbox(w http.ResponseWriter, r *http.Request, _ platform.Actor) {
	status := r.URL.Query().Get("status")
	if status == "" {
		status = notify.StatusPending
	}
	view, err := server.platform.Outbox(r.Context(), status)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, outboxResponse{OutboxView: view, Delivery: server.system.MailDelivery()})
}

// handleRetryMail vuelve a poner en la cola un correo fallido que sigue vigente y devuelve cómo
// quedó.
func (server *Server) handleRetryMail(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	item, err := server.platform.RetryMail(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// handleSystemStatus devuelve el estado del sistema: versión, esquema, entorno, correo,
// herramientas para leer PDF, espacio en disco y último respaldo correcto.
func (server *Server) handleSystemStatus(w http.ResponseWriter, r *http.Request, _ platform.Actor) {
	status, err := server.system.Report(r.Context())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, status)
}

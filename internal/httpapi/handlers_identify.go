package httpapi

import (
	"net/http"

	"github.com/eliver-perez/konto/internal/ledger"
)

// Manejadores de la bandeja «Por identificar» (sección 15.3): completar la categoría y la
// persona de los movimientos importados, uno por uno o por lote. La lista es la de movimientos
// con ?status=to_identify.

// handleIdentifyTransaction completa la categoría o la persona de un movimiento. Lo que venga
// vacío no cambia.
func (server *Server) handleIdentifyTransaction(w http.ResponseWriter, r *http.Request, session sessionState) {
	var body struct {
		CategoryID string `json:"category_id"`
		PersonID   string `json:"person_id"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	item, err := server.ledger.IdentifyTransaction(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("transaction_id"), ledger.IdentifyInput{
		CategoryID: body.CategoryID,
		PersonID:   body.PersonID,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// handleIdentifyTransactions identifica varios movimientos con la misma categoría o persona y
// responde cuántos cambió y cuántos omitió.
func (server *Server) handleIdentifyTransactions(w http.ResponseWriter, r *http.Request, session sessionState) {
	var body struct {
		TransactionIDs []string `json:"transaction_ids"`
		CategoryID     string   `json:"category_id"`
		PersonID       string   `json:"person_id"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	result, err := server.ledger.IdentifyTransactions(r.Context(), server.caller(r, session), r.PathValue("space_id"), ledger.IdentifyBatch{
		TransactionIDs: body.TransactionIDs,
		CategoryID:     body.CategoryID,
		PersonID:       body.PersonID,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

package httpapi

import (
	"context"
	"net/http"

	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/platform"
)

// Rutas de los gastos recurrentes (sección 12.2, etapa 8): la lista y el detalle los ve
// cualquier miembro; confirmar, ignorar, terminar, volver a abrir, dar de alta a mano y buscar
// ahora son del Titular. El servicio decide los permisos con spaces.InSpace.

// recurringBody son los datos de un gasto fijo: al confirmar una sugerencia cuentan el nombre y
// la categoría; en uno manual, todos.
type recurringBody struct {
	Name             string `json:"name"`
	CategoryID       string `json:"category_id"`
	Frequency        string `json:"frequency"`
	AmountCents      int64  `json:"amount_cents"`
	NextExpectedDate string `json:"next_expected_date"`
	AccountID        string `json:"account_id"`
}

// input convierte el cuerpo en los datos que recibe el servicio.
func (body recurringBody) input() ledger.RecurringInput {
	return ledger.RecurringInput{
		Name:             body.Name,
		CategoryID:       body.CategoryID,
		Frequency:        body.Frequency,
		AmountCents:      body.AmountCents,
		NextExpectedDate: body.NextExpectedDate,
		AccountID:        body.AccountID,
	}
}

// handleListRecurring devuelve las series del espacio: sugeridas, confirmadas, terminadas e
// ignoradas.
func (server *Server) handleListRecurring(w http.ResponseWriter, r *http.Request, session sessionState) {
	list, err := server.ledger.RecurringSeriesList(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

// handleGetRecurring devuelve una serie con sus cargos de los últimos 13 meses.
func (server *Server) handleGetRecurring(w http.ResponseWriter, r *http.Request, session sessionState) {
	detail, err := server.ledger.RecurringSeriesDetail(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("series_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleCreateRecurring da de alta un gasto fijo a mano.
func (server *Server) handleCreateRecurring(w http.ResponseWriter, r *http.Request, session sessionState) {
	var body recurringBody
	if !decodeJSON(w, r, &body) {
		return
	}
	series, err := server.ledger.CreateRecurring(r.Context(), server.caller(r, session), r.PathValue("space_id"), body.input())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, series)
}

// handleDetectRecurring corre la detección de recurrentes en el espacio en ese momento, sin
// esperar la pasada diaria del worker.
func (server *Server) handleDetectRecurring(w http.ResponseWriter, r *http.Request, session sessionState) {
	result, err := server.ledger.DetectRecurring(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// recurringChange es la firma de un cambio con datos a una serie: cambiarla o confirmarla.
type recurringChange func(ctx context.Context, caller platform.Caller, spaceID string, seriesID string, input ledger.RecurringInput) (ledger.RecurringSeries, error)

// handleRecurringChange arma el manejador de un cambio con datos a una serie.
func (server *Server) handleRecurringChange(change recurringChange) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session sessionState) {
		var body recurringBody
		if !decodeJSON(w, r, &body) {
			return
		}
		series, err := change(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("series_id"), body.input())
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, series)
	}
}

// recurringAction es la firma de un cambio de estado de una serie: ignorarla, terminarla o
// volverla a abrir.
type recurringAction func(ctx context.Context, caller platform.Caller, spaceID string, seriesID string) (ledger.RecurringSeries, error)

// handleRecurringAction arma el manejador de un cambio de estado de una serie.
func (server *Server) handleRecurringAction(action recurringAction) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session sessionState) {
		series, err := action(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("series_id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, series)
	}
}

// handleFixedExpenses devuelve la vista «Gastos fijos»: los confirmados, los MSI vigentes, las
// sugerencias por revisar y el total mensual comprometido frente al ingreso esperado.
func (server *Server) handleFixedExpenses(w http.ResponseWriter, r *http.Request, session sessionState) {
	view, err := server.ledger.FixedExpensesView(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, view)
}

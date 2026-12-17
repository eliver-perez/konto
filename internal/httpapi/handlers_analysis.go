package httpapi

import (
	"context"
	"net/http"

	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/platform"
)

// Rutas del análisis del mes y de los topes (secciones 12.3, 12.4 y 13.1, etapa 8): el gasto
// hormiga, las fugas y los topes los ve cualquier miembro; el umbral de gasto hormiga y los
// topes los cambia el Titular. El servicio decide los
// permisos con spaces.InSpace.

// handleGetAnalysisSettings devuelve los ajustes del análisis del espacio (el umbral hormiga).
func (server *Server) handleGetAnalysisSettings(w http.ResponseWriter, r *http.Request, session sessionState) {
	settings, err := server.ledger.AnalysisSettingsOf(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

// handleUpdateAnalysisSettings cambia el umbral de gasto hormiga del espacio.
func (server *Server) handleUpdateAnalysisSettings(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		AntThresholdCents *int64 `json:"ant_expense_threshold_cents"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	var check fieldCheck
	if input.AntThresholdCents == nil {
		check.add("ant_expense_threshold_cents", "Este dato es obligatorio.")
	}
	if !check.ok(w) {
		return
	}
	settings, err := server.ledger.SetAnalysisSettings(r.Context(), server.caller(r, session), r.PathValue("space_id"), *input.AntThresholdCents)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

// handleAntExpenses devuelve el gasto hormiga de un mes. Parámetro: month (AAAA-MM; sin él, el
// mes en curso).
func (server *Server) handleAntExpenses(w http.ResponseWriter, r *http.Request, session sessionState) {
	report, err := server.ledger.AntExpensesOf(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.URL.Query().Get("month"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// handleLeaks devuelve las fugas de un mes. Parámetro: month (AAAA-MM; sin él, el mes en curso).
func (server *Server) handleLeaks(w http.ResponseWriter, r *http.Request, session sessionState) {
	report, err := server.ledger.LeaksOf(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.URL.Query().Get("month"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// budgetBody son los datos de un tope: la categoría (solo en el alta), el tope del mes y el
// porcentaje del primer aviso (cero o ausente toma el 80 %).
type budgetBody struct {
	CategoryID        string `json:"category_id"`
	MonthlyLimitCents int64  `json:"monthly_limit_cents"`
	AlertAtPercent    int    `json:"alert_at_percent"`
}

// input convierte el cuerpo en los datos que recibe el servicio.
func (body budgetBody) input() ledger.BudgetInput {
	return ledger.BudgetInput{
		CategoryID:        body.CategoryID,
		MonthlyLimitCents: body.MonthlyLimitCents,
		AlertAtPercent:    body.AlertAtPercent,
	}
}

// handleListBudgets devuelve los topes con su avance en un mes. Parámetro: month (AAAA-MM).
func (server *Server) handleListBudgets(w http.ResponseWriter, r *http.Request, session sessionState) {
	list, err := server.ledger.Budgets(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.URL.Query().Get("month"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// handleCreateBudget pone un tope a una categoría.
func (server *Server) handleCreateBudget(w http.ResponseWriter, r *http.Request, session sessionState) {
	var body budgetBody
	if !decodeJSON(w, r, &body) {
		return
	}
	created, err := server.ledger.CreateBudget(r.Context(), server.caller(r, session), r.PathValue("space_id"), body.input())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

// handleUpdateBudget cambia el tope del mes y el porcentaje del primer aviso.
func (server *Server) handleUpdateBudget(w http.ResponseWriter, r *http.Request, session sessionState) {
	var body budgetBody
	if !decodeJSON(w, r, &body) {
		return
	}
	updated, err := server.ledger.UpdateBudget(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("budget_id"), body.input())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// handleBudgetAction arma el manejador de una acción sin cuerpo sobre un tope: apagarlo o
// volver a prenderlo.
func (server *Server) handleBudgetAction(action func(context.Context, platform.Caller, string, string) (ledger.Budget, error)) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session sessionState) {
		updated, err := action(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("budget_id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, updated)
	}
}

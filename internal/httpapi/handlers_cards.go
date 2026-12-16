package httpapi

import (
	"net/http"

	"github.com/eliver-perez/konto/internal/ledger"
)

// Manejadores de las tarjetas de crédito (sección 9): lista con el estado de cada una, pantalla
// de la tarjeta, datos del estado de cuenta de un periodo, abonos sin cuenta de origen y planes
// de meses sin intereses con su vista de compromisos.

// handleListCards devuelve las tarjetas del espacio con su resumen.
func (server *Server) handleListCards(w http.ResponseWriter, r *http.Request, session sessionState) {
	cards, err := server.ledger.Cards(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": cards})
}

// handleGetCard devuelve la pantalla de una tarjeta: resumen, periodos y planes de MSI.
func (server *Server) handleGetCard(w http.ResponseWriter, r *http.Request, session sessionState) {
	card, err := server.ledger.Card(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("account_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, card)
}

// handleUpdateCardPeriod captura o corrige los datos del estado de cuenta de un periodo
// cortado. Un importe en null queda sin capturar.
func (server *Server) handleUpdateCardPeriod(w http.ResponseWriter, r *http.Request, session sessionState) {
	var body struct {
		StatementBalanceCents  *int64 `json:"statement_balance_cents"`
		MinimumPaymentCents    *int64 `json:"minimum_payment_cents"`
		NoInterestPaymentCents *int64 `json:"no_interest_payment_cents"`
		InterestChargedCents   *int64 `json:"interest_charged_cents"`
		FeesChargedCents       *int64 `json:"fees_charged_cents"`
		Notes                  string `json:"notes"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	period, err := server.ledger.UpdateCardPeriod(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("account_id"), r.PathValue("period_id"), ledger.CardPeriodInput{
		StatementBalanceCents:  body.StatementBalanceCents,
		MinimumPaymentCents:    body.MinimumPaymentCents,
		NoInterestPaymentCents: body.NoInterestPaymentCents,
		InterestChargedCents:   body.InterestChargedCents,
		FeesChargedCents:       body.FeesChargedCents,
		Notes:                  body.Notes,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, period)
}

// handleCreateCardCredit captura un abono a la tarjeta sin cuenta de origen. El pago desde una
// cuenta de Konto es una transferencia (POST /transfers).
func (server *Server) handleCreateCardCredit(w http.ResponseWriter, r *http.Request, session sessionState) {
	var body struct {
		Date        string `json:"date"`
		AmountCents int64  `json:"amount_cents"`
		Description string `json:"description"`
		Notes       string `json:"notes"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	item, err := server.ledger.CreateCardCredit(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("account_id"), ledger.CardCreditInput{
		Date:        body.Date,
		AmountCents: body.AmountCents,
		Description: body.Description,
		Notes:       body.Notes,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

// handleListInstallmentPlans devuelve los planes de MSI de una tarjeta.
func (server *Server) handleListInstallmentPlans(w http.ResponseWriter, r *http.Request, session sessionState) {
	plans, err := server.ledger.InstallmentPlans(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("account_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": plans})
}

// handleCreateInstallmentPlan da de alta una compra a meses sin intereses en una tarjeta.
func (server *Server) handleCreateInstallmentPlan(w http.ResponseWriter, r *http.Request, session sessionState) {
	var body struct {
		Date                 string `json:"date"`
		Description          string `json:"description"`
		Notes                string `json:"notes"`
		TotalCents           int64  `json:"total_cents"`
		Months               int    `json:"months"`
		FirstStatementOffset int    `json:"first_statement_offset"`
		CategoryID           string `json:"category_id"`
		PersonID             string `json:"person_id"`
		PlasticID            string `json:"plastic_id"`
		IsBusiness           *bool  `json:"is_business"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	plan, err := server.ledger.CreateInstallmentPlan(r.Context(), server.caller(r, session), r.PathValue("space_id"), ledger.InstallmentPlanInput{
		AccountID:            r.PathValue("account_id"),
		Date:                 body.Date,
		Description:          body.Description,
		Notes:                body.Notes,
		TotalCents:           body.TotalCents,
		Months:               body.Months,
		FirstStatementOffset: body.FirstStatementOffset,
		CategoryID:           body.CategoryID,
		PersonID:             body.PersonID,
		PlasticID:            body.PlasticID,
		IsBusiness:           body.IsBusiness,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

// handleCancelInstallmentPlan cancela un plan de MSI y responde con el plan como quedó.
func (server *Server) handleCancelInstallmentPlan(w http.ResponseWriter, r *http.Request, session sessionState) {
	plan, err := server.ledger.CancelInstallmentPlan(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("plan_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// handleDeleteInstallmentPlan borra un plan de MSI con su compra y sus mensualidades.
func (server *Server) handleDeleteInstallmentPlan(w http.ResponseWriter, r *http.Request, session sessionState) {
	err := server.ledger.DeleteInstallmentPlan(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("plan_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeNoContent(w)
}

// handleInstallmentCommitments devuelve la vista de compromisos de MSI del espacio.
func (server *Server) handleInstallmentCommitments(w http.ResponseWriter, r *http.Request, session sessionState) {
	commitments, err := server.ledger.InstallmentCommitments(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, commitments)
}

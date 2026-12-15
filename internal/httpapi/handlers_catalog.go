package httpapi

import (
	"net/http"

	"github.com/eliver-perez/konto/internal/platform"
)

// handleCatalog devuelve el catálogo de bancos y monedas a un usuario de la aplicación, para
// los formularios de cuentas y movimientos. Trae también lo inactivo, marcado.
func (server *Server) handleCatalog(w http.ResponseWriter, r *http.Request, session sessionState) {
	catalog, err := server.platform.ClientCatalog(r.Context(), server.caller(r, session))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, catalog)
}

// handlePanelCatalog devuelve el catálogo completo al panel del superadministrador.
func (server *Server) handlePanelCatalog(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	catalog, err := server.platform.PanelCatalog(r.Context())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, catalog)
}

// handleCreateBank da de alta un banco en el catálogo.
func (server *Server) handleCreateBank(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	var input struct {
		Name      string `json:"name"`
		ShortName string `json:"short_name"`
		Active    *bool  `json:"active"`
		SortOrder *int   `json:"sort_order"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	bank, err := server.platform.CreateBank(r.Context(), actor, platform.BankInput{
		Name:      input.Name,
		ShortName: input.ShortName,
		Active:    input.Active,
		SortOrder: input.SortOrder,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, bank)
}

// handleUpdateBank cambia un banco del catálogo. Solo se modifican los campos que vienen en
// la petición; para desactivarlo se manda active en false.
func (server *Server) handleUpdateBank(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	var input struct {
		Name      *string `json:"name"`
		ShortName *string `json:"short_name"`
		Active    *bool   `json:"active"`
		SortOrder *int    `json:"sort_order"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	bank, err := server.platform.UpdateBank(r.Context(), actor, r.PathValue("id"), platform.BankUpdate{
		Name:      input.Name,
		ShortName: input.ShortName,
		Active:    input.Active,
		SortOrder: input.SortOrder,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, bank)
}

// handleCreateCurrency da de alta una moneda en el catálogo.
func (server *Server) handleCreateCurrency(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	var input struct {
		Code      string `json:"code"`
		Name      string `json:"name"`
		Symbol    string `json:"symbol"`
		Decimals  *int   `json:"decimals"`
		Active    *bool  `json:"active"`
		SortOrder *int   `json:"sort_order"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	currency, err := server.platform.CreateCurrency(r.Context(), actor, platform.CurrencyInput{
		Code:      input.Code,
		Name:      input.Name,
		Symbol:    input.Symbol,
		Decimals:  input.Decimals,
		Active:    input.Active,
		SortOrder: input.SortOrder,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, currency)
}

// handleUpdateCurrency cambia una moneda del catálogo. El código no cambia.
func (server *Server) handleUpdateCurrency(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	var input struct {
		Name      *string `json:"name"`
		Symbol    *string `json:"symbol"`
		Decimals  *int    `json:"decimals"`
		Active    *bool   `json:"active"`
		SortOrder *int    `json:"sort_order"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	currency, err := server.platform.UpdateCurrency(r.Context(), actor, r.PathValue("code"), platform.CurrencyUpdate{
		Name:      input.Name,
		Symbol:    input.Symbol,
		Decimals:  input.Decimals,
		Active:    input.Active,
		SortOrder: input.SortOrder,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, currency)
}

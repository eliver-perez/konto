package httpapi

import (
	"context"
	"net/http"

	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/platform"
)

// accountFieldsBody son los datos de una cuenta como llegan en el alta y en la edición.
type accountFieldsBody struct {
	Name                string `json:"name"`
	BankID              string `json:"bank_id"`
	BankOtherName       string `json:"bank_other_name"`
	Last4               string `json:"last4"`
	OpeningBalanceCents int64  `json:"opening_balance_cents"`
	OpeningDate         string `json:"opening_date"`
	OwnerPersonID       string `json:"owner_person_id"`
	Color               string `json:"color"`
	CreditLimitCents    *int64 `json:"credit_limit_cents"`
	StatementDay        int    `json:"statement_day"`
	PaymentDueRule      string `json:"payment_due_rule"`
	PaymentDueDays      int    `json:"payment_due_days"`
	PaymentDueDay       int    `json:"payment_due_day"`
}

// fields convierte el cuerpo en los datos que recibe el servicio.
func (body accountFieldsBody) fields() ledger.AccountFields {
	return ledger.AccountFields{
		Name:                body.Name,
		BankID:              body.BankID,
		BankOtherName:       body.BankOtherName,
		Last4:               body.Last4,
		OpeningBalanceCents: body.OpeningBalanceCents,
		OpeningDate:         body.OpeningDate,
		OwnerPersonID:       body.OwnerPersonID,
		Color:               body.Color,
		CreditLimitCents:    body.CreditLimitCents,
		StatementDay:        body.StatementDay,
		PaymentDueRule:      body.PaymentDueRule,
		PaymentDueDays:      body.PaymentDueDays,
		PaymentDueDay:       body.PaymentDueDay,
	}
}

// plasticFieldsBody son los datos de un plástico como llegan en el alta y en la edición.
type plasticFieldsBody struct {
	PersonID string `json:"person_id"`
	Last4    string `json:"last4"`
	Label    string `json:"label"`
}

// fields convierte el cuerpo en los datos que recibe el servicio.
func (body plasticFieldsBody) fields() ledger.PlasticFields {
	return ledger.PlasticFields{PersonID: body.PersonID, Last4: body.Last4, Label: body.Label}
}

// plasticInputBody es el alta de un plástico: sus datos y si es adicional.
type plasticInputBody struct {
	plasticFieldsBody
	IsAdditional bool `json:"is_additional"`
}

// input convierte el cuerpo en los datos que recibe el servicio.
func (body plasticInputBody) input() ledger.PlasticInput {
	return ledger.PlasticInput{PlasticFields: body.fields(), IsAdditional: body.IsAdditional}
}

// handleListAccounts devuelve las cuentas del espacio con sus plásticos.
func (server *Server) handleListAccounts(w http.ResponseWriter, r *http.Request, session sessionState) {
	accounts, err := server.ledger.Accounts(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": accounts})
}

// handleGetAccount devuelve una cuenta del espacio con sus plásticos.
func (server *Server) handleGetAccount(w http.ResponseWriter, r *http.Request, session sessionState) {
	account, err := server.ledger.Account(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("account_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, account)
}

// handleCreateAccount da de alta una cuenta y, si es tarjeta, sus plásticos.
func (server *Server) handleCreateAccount(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		accountFieldsBody
		Kind     string             `json:"kind"`
		Currency string             `json:"currency"`
		Plastics []plasticInputBody `json:"plastics"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	plastics := make([]ledger.PlasticInput, 0, len(input.Plastics))
	for _, plastic := range input.Plastics {
		plastics = append(plastics, plastic.input())
	}
	account, err := server.ledger.CreateAccount(r.Context(), server.caller(r, session), r.PathValue("space_id"), ledger.AccountInput{
		Kind:          input.Kind,
		Currency:      input.Currency,
		AccountFields: input.fields(),
		Plastics:      plastics,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, account)
}

// handleUpdateAccount cambia los datos de una cuenta. Llegan todos, como en el formulario; la
// clase y la moneda no cambian.
func (server *Server) handleUpdateAccount(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input accountFieldsBody
	if !decodeJSON(w, r, &input) {
		return
	}
	account, err := server.ledger.UpdateAccount(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("account_id"), input.fields())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, account)
}

// accountAction es una operación sobre una cuenta que no necesita más datos: archivar y
// restaurar.
type accountAction func(ctx context.Context, caller platform.Caller, spaceID string, accountID string) (ledger.Account, error)

// handleAccountAction arma el manejador de una operación sobre una cuenta. Responde con la
// cuenta como quedó.
func (server *Server) handleAccountAction(action accountAction) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session sessionState) {
		account, err := action(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("account_id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, account)
	}
}

// handleCreatePlastic agrega un plástico a una tarjeta.
func (server *Server) handleCreatePlastic(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input plasticInputBody
	if !decodeJSON(w, r, &input) {
		return
	}
	plastic, err := server.ledger.CreatePlastic(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("account_id"), input.input())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, plastic)
}

// handleUpdatePlastic cambia la persona, los últimos dígitos o la etiqueta de un plástico.
func (server *Server) handleUpdatePlastic(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input plasticFieldsBody
	if !decodeJSON(w, r, &input) {
		return
	}
	plastic, err := server.ledger.UpdatePlastic(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("account_id"), r.PathValue("plastic_id"), input.fields())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, plastic)
}

// plasticAction es una operación sobre un plástico que no necesita más datos: archivar y
// restaurar.
type plasticAction func(ctx context.Context, caller platform.Caller, spaceID string, accountID string, plasticID string) (ledger.Plastic, error)

// handlePlasticAction arma el manejador de una operación sobre un plástico. Responde con el
// plástico como quedó.
func (server *Server) handlePlasticAction(action plasticAction) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session sessionState) {
		plastic, err := action(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("account_id"), r.PathValue("plastic_id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, plastic)
	}
}

// categoryFieldsBody son los datos de una categoría como llegan en el alta y en la edición.
type categoryFieldsBody struct {
	Name      string `json:"name"`
	ParentID  string `json:"parent_id"`
	Color     string `json:"color"`
	Icon      string `json:"icon"`
	SortOrder *int   `json:"sort_order"`
}

// fields convierte el cuerpo en los datos que recibe el servicio.
func (body categoryFieldsBody) fields() ledger.CategoryFields {
	return ledger.CategoryFields{
		Name:      body.Name,
		ParentID:  body.ParentID,
		Color:     body.Color,
		Icon:      body.Icon,
		SortOrder: body.SortOrder,
	}
}

// handleListCategories devuelve las categorías del espacio, de gasto y de ingreso.
func (server *Server) handleListCategories(w http.ResponseWriter, r *http.Request, session sessionState) {
	categories, err := server.ledger.Categories(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": categories})
}

// handleCreateCategory da de alta una categoría o subcategoría.
func (server *Server) handleCreateCategory(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		categoryFieldsBody
		Kind string `json:"kind"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	category, err := server.ledger.CreateCategory(r.Context(), server.caller(r, session), r.PathValue("space_id"), ledger.CategoryInput{
		Kind:           input.Kind,
		CategoryFields: input.fields(),
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, category)
}

// handleUpdateCategory cambia los datos de una categoría. Llegan todos, como en el formulario;
// el tipo no cambia.
func (server *Server) handleUpdateCategory(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input categoryFieldsBody
	if !decodeJSON(w, r, &input) {
		return
	}
	category, err := server.ledger.UpdateCategory(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("category_id"), input.fields())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, category)
}

// categoryAction es una operación sobre una categoría que no necesita más datos: archivar y
// restaurar.
type categoryAction func(ctx context.Context, caller platform.Caller, spaceID string, categoryID string) (ledger.Category, error)

// handleCategoryAction arma el manejador de una operación sobre una categoría. Responde con la
// categoría como quedó.
func (server *Server) handleCategoryAction(action categoryAction) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session sessionState) {
		category, err := action(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("category_id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, category)
	}
}

// transactionBody son los datos de un movimiento como llegan en la captura y en la edición.
type transactionBody struct {
	Type                string `json:"type"`
	AccountID           string `json:"account_id"`
	Date                string `json:"date"`
	Description         string `json:"description"`
	Notes               string `json:"notes"`
	AmountCents         int64  `json:"amount_cents"`
	Currency            string `json:"currency"`
	OriginalAmountCents int64  `json:"original_amount_cents"`
	CategoryID          string `json:"category_id"`
	PersonID            string `json:"person_id"`
	PlasticID           string `json:"plastic_id"`
	IncomeSourceID      string `json:"income_source_id"`
	IsBusiness          *bool  `json:"is_business"`
	Source              string `json:"source"`
}

// input convierte el cuerpo en los datos que recibe el servicio.
func (body transactionBody) input() ledger.TransactionInput {
	return ledger.TransactionInput{
		Type:                body.Type,
		AccountID:           body.AccountID,
		Date:                body.Date,
		Description:         body.Description,
		Notes:               body.Notes,
		AmountCents:         body.AmountCents,
		Currency:            body.Currency,
		OriginalAmountCents: body.OriginalAmountCents,
		CategoryID:          body.CategoryID,
		PersonID:            body.PersonID,
		PlasticID:           body.PlasticID,
		IncomeSourceID:      body.IncomeSourceID,
		IsBusiness:          body.IsBusiness,
		Source:              body.Source,
	}
}

// handleListTransactions devuelve una página de movimientos del espacio. Parámetros: from y to
// (AAAA-MM-DD, incluidos), account_id, category_id (con sus subcategorías), person_id, type,
// is_business (true o false), source, status, q (texto o importe), cursor y limit.
func (server *Server) handleListTransactions(w http.ResponseWriter, r *http.Request, session sessionState) {
	query := r.URL.Query()
	var check fieldCheck
	limit := queryLimit(r, &check)
	var business *bool
	switch query.Get("is_business") {
	case "":
	case "true":
		value := true
		business = &value
	case "false":
		value := false
		business = &value
	default:
		check.add("is_business", "El valor no es válido.")
	}
	if !check.ok(w) {
		return
	}
	page, err := server.ledger.Transactions(r.Context(), server.caller(r, session), r.PathValue("space_id"), ledger.TransactionFilter{
		From:       query.Get("from"),
		To:         query.Get("to"),
		AccountID:  query.Get("account_id"),
		CategoryID: query.Get("category_id"),
		PersonID:   query.Get("person_id"),
		Type:       query.Get("type"),
		IsBusiness: business,
		Source:     query.Get("source"),
		Status:     query.Get("status"),
		Search:     query.Get("q"),
		Cursor:     query.Get("cursor"),
		Limit:      limit,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// handleGetTransaction devuelve un movimiento con su historia.
func (server *Server) handleGetTransaction(w http.ResponseWriter, r *http.Request, session sessionState) {
	detail, err := server.ledger.Transaction(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("transaction_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleCreateTransaction captura un gasto, un ingreso o una devolución.
func (server *Server) handleCreateTransaction(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input transactionBody
	if !decodeJSON(w, r, &input) {
		return
	}
	item, err := server.ledger.CreateTransaction(r.Context(), server.caller(r, session), r.PathValue("space_id"), input.input())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

// handleUpdateTransaction cambia un movimiento. Llegan todos sus datos, como en el formulario.
func (server *Server) handleUpdateTransaction(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input transactionBody
	if !decodeJSON(w, r, &input) {
		return
	}
	item, err := server.ledger.UpdateTransaction(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("transaction_id"), input.input())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// transactionAction es una operación sobre un movimiento que no necesita más datos: borrar y
// restaurar.
type transactionAction func(ctx context.Context, caller platform.Caller, spaceID string, transactionID string) (ledger.Transaction, error)

// handleTransactionAction arma el manejador de una operación sobre un movimiento. Responde con
// el movimiento como quedó.
func (server *Server) handleTransactionAction(action transactionAction) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session sessionState) {
		item, err := action(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("transaction_id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, item)
	}
}

// handleListExchangeRates devuelve los tipos de cambio del espacio.
func (server *Server) handleListExchangeRates(w http.ResponseWriter, r *http.Request, session sessionState) {
	rates, err := server.ledger.ExchangeRates(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": rates})
}

// handleSetExchangeRate registra el tipo de cambio de una moneda en un día, o reemplaza el que
// ya había.
func (server *Server) handleSetExchangeRate(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Currency string `json:"currency"`
		RateDate string `json:"rate_date"`
		Rate     string `json:"rate"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	rate, err := server.ledger.SetExchangeRate(r.Context(), server.caller(r, session), r.PathValue("space_id"), ledger.ExchangeRateInput{
		Currency: input.Currency,
		RateDate: input.RateDate,
		Rate:     input.Rate,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, rate)
}

// handleDeleteExchangeRate borra un tipo de cambio del espacio.
func (server *Server) handleDeleteExchangeRate(w http.ResponseWriter, r *http.Request, session sessionState) {
	err := server.ledger.DeleteExchangeRate(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("rate_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeNoContent(w)
}

// transferBody son los datos de una transferencia como llegan en el alta y en la edición.
type transferBody struct {
	FromAccountID string `json:"from_account_id"`
	ToAccountID   string `json:"to_account_id"`
	Date          string `json:"date"`
	AmountCents   int64  `json:"amount_cents"`
	ToAmountCents int64  `json:"to_amount_cents"`
	Description   string `json:"description"`
	Notes         string `json:"notes"`
}

// input convierte el cuerpo en los datos que recibe el servicio.
func (body transferBody) input() ledger.TransferInput {
	return ledger.TransferInput{
		FromAccountID: body.FromAccountID,
		ToAccountID:   body.ToAccountID,
		Date:          body.Date,
		AmountCents:   body.AmountCents,
		ToAmountCents: body.ToAmountCents,
		Description:   body.Description,
		Notes:         body.Notes,
	}
}

// handleCreateTransfer captura una transferencia, un pago de tarjeta o un retiro de efectivo.
func (server *Server) handleCreateTransfer(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input transferBody
	if !decodeJSON(w, r, &input) {
		return
	}
	transfer, err := server.ledger.CreateTransfer(r.Context(), server.caller(r, session), r.PathValue("space_id"), input.input())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, transfer)
}

// handleGetTransfer devuelve una transferencia con sus dos patas.
func (server *Server) handleGetTransfer(w http.ResponseWriter, r *http.Request, session sessionState) {
	transfer, err := server.ledger.Transfer(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("transfer_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, transfer)
}

// handleUpdateTransfer cambia una transferencia. Llegan todos sus datos, como en el formulario.
func (server *Server) handleUpdateTransfer(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input transferBody
	if !decodeJSON(w, r, &input) {
		return
	}
	transfer, err := server.ledger.UpdateTransfer(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("transfer_id"), input.input())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, transfer)
}

// transferAction es una operación sobre una transferencia que no necesita más datos: borrar y
// restaurar.
type transferAction func(ctx context.Context, caller platform.Caller, spaceID string, transferID string) (ledger.Transfer, error)

// handleTransferAction arma el manejador de una operación sobre una transferencia. Responde con
// la transferencia como quedó.
func (server *Server) handleTransferAction(action transferAction) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session sessionState) {
		transfer, err := action(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("transfer_id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, transfer)
	}
}

// ruleBody son los datos de una regla de categorización como llegan en el alta, en la edición
// y en la prueba.
type ruleBody struct {
	MatchType  string `json:"match_type"`
	Pattern    string `json:"pattern"`
	AccountID  string `json:"account_id"`
	CategoryID string `json:"category_id"`
	PersonID   string `json:"person_id"`
	IsBusiness *bool  `json:"is_business"`
	Priority   *int   `json:"priority"`
}

// input convierte el cuerpo en los datos que recibe el servicio.
func (body ruleBody) input() ledger.RuleInput {
	return ledger.RuleInput{
		MatchType:  body.MatchType,
		Pattern:    body.Pattern,
		AccountID:  body.AccountID,
		CategoryID: body.CategoryID,
		PersonID:   body.PersonID,
		IsBusiness: body.IsBusiness,
		Priority:   body.Priority,
	}
}

// handleListRules devuelve las reglas de categorización del espacio en el orden en que se
// prueban.
func (server *Server) handleListRules(w http.ResponseWriter, r *http.Request, session sessionState) {
	rules, err := server.ledger.Rules(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": rules})
}

// handleCreateRule da de alta una regla de categorización.
func (server *Server) handleCreateRule(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input ruleBody
	if !decodeJSON(w, r, &input) {
		return
	}
	rule, err := server.ledger.CreateRule(r.Context(), server.caller(r, session), r.PathValue("space_id"), input.input())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, rule)
}

// handleUpdateRule cambia una regla. Llegan todos sus datos, como en el formulario.
func (server *Server) handleUpdateRule(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input ruleBody
	if !decodeJSON(w, r, &input) {
		return
	}
	rule, err := server.ledger.UpdateRule(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("rule_id"), input.input())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

// handleDeleteRule borra una regla. Los movimientos que ya categorizó no cambian.
func (server *Server) handleDeleteRule(w http.ResponseWriter, r *http.Request, session sessionState) {
	err := server.ledger.DeleteRule(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("rule_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeNoContent(w)
}

// handleMoveRule sube o baja una regla un lugar. Recibe {"direction": "up"} o "down" y
// responde con la lista completa, ya en el orden nuevo.
func (server *Server) handleMoveRule(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		Direction string `json:"direction"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Direction != "up" && input.Direction != "down" {
		server.writeServiceError(w, r, &platform.ValidationError{Fields: map[string]string{
			"direction": "Indica si la regla sube o baja.",
		}}, passwordField{})
		return
	}
	rules, err := server.ledger.MoveRule(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("rule_id"), input.Direction == "up")
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": rules})
}

// handleTestRule prueba una regla, guardada o no, contra los movimientos recientes del espacio
// y devuelve los que coinciden. No cambia nada.
func (server *Server) handleTestRule(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input ruleBody
	if !decodeJSON(w, r, &input) {
		return
	}
	result, err := server.ledger.TestRule(r.Context(), server.caller(r, session), r.PathValue("space_id"), input.input())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleLearnRule crea (o actualiza) la regla aprendida de un movimiento, para que los futuros
// de su mismo comercio se propongan en su categoría («¿aplicar a futuros?»). Recibe
// {"transaction_id": "..."}.
func (server *Server) handleLearnRule(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		TransactionID string `json:"transaction_id"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	rule, err := server.ledger.LearnRule(r.Context(), server.caller(r, session), r.PathValue("space_id"), input.TransactionID)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

// incomeSourceBody son los datos de una fuente de ingreso como llegan en el alta y en la
// edición.
type incomeSourceBody struct {
	Name                string `json:"name"`
	ExpectedAmountCents *int64 `json:"expected_amount_cents"`
	Frequency           string `json:"frequency"`
	ExpectedDay         *int   `json:"expected_day"`
	IsBusiness          bool   `json:"is_business"`
	CategoryID          string `json:"category_id"`
	AccountID           string `json:"account_id"`
}

// input convierte el cuerpo en los datos que recibe el servicio.
func (body incomeSourceBody) input() ledger.IncomeSourceInput {
	return ledger.IncomeSourceInput{
		Name:                body.Name,
		ExpectedAmountCents: body.ExpectedAmountCents,
		Frequency:           body.Frequency,
		ExpectedDay:         body.ExpectedDay,
		IsBusiness:          body.IsBusiness,
		CategoryID:          body.CategoryID,
		AccountID:           body.AccountID,
	}
}

// handleListIncomeSources devuelve las fuentes de ingreso del espacio, también las archivadas.
func (server *Server) handleListIncomeSources(w http.ResponseWriter, r *http.Request, session sessionState) {
	sources, err := server.ledger.IncomeSources(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": sources})
}

// handleCreateIncomeSource da de alta una fuente de ingreso.
func (server *Server) handleCreateIncomeSource(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input incomeSourceBody
	if !decodeJSON(w, r, &input) {
		return
	}
	source, err := server.ledger.CreateIncomeSource(r.Context(), server.caller(r, session), r.PathValue("space_id"), input.input())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, source)
}

// handleUpdateIncomeSource cambia una fuente. Llegan todos sus datos, como en el formulario.
func (server *Server) handleUpdateIncomeSource(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input incomeSourceBody
	if !decodeJSON(w, r, &input) {
		return
	}
	source, err := server.ledger.UpdateIncomeSource(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("source_id"), input.input())
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, source)
}

// incomeSourceAction es una operación sobre una fuente que no necesita más datos: archivar y
// restaurar.
type incomeSourceAction func(ctx context.Context, caller platform.Caller, spaceID string, sourceID string) (ledger.IncomeSource, error)

// handleIncomeSourceAction arma el manejador de una operación sobre una fuente. Responde con la
// fuente como quedó.
func (server *Server) handleIncomeSourceAction(action incomeSourceAction) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session sessionState) {
		source, err := action(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("source_id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, source)
	}
}

// handleIncomeMonth devuelve el ingreso esperado contra el recibido de un mes. Parámetro:
// month (AAAA-MM; sin él, el mes en curso).
func (server *Server) handleIncomeMonth(w http.ResponseWriter, r *http.Request, session sessionState) {
	summary, err := server.ledger.IncomeMonth(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.URL.Query().Get("month"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// handleAccountBalance devuelve el saldo calculado de una cuenta al final de un día. Parámetro:
// date (AAAA-MM-DD; sin él, hoy).
func (server *Server) handleAccountBalance(w http.ResponseWriter, r *http.Request, session sessionState) {
	balance, err := server.ledger.AccountBalance(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("account_id"), r.URL.Query().Get("date"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, balance)
}

// handleListBalanceChecks devuelve las verificaciones de saldo de una cuenta, las más recientes
// primero.
func (server *Server) handleListBalanceChecks(w http.ResponseWriter, r *http.Request, session sessionState) {
	checks, err := server.ledger.BalanceChecks(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("account_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": checks})
}

// handleCheckBalance registra una verificación de saldo y, si se pide, el ajuste por la
// diferencia. Recibe {"check_date": "AAAA-MM-DD", "real_balance_cents": 0, "adjust": true}.
func (server *Server) handleCheckBalance(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input struct {
		CheckDate        string `json:"check_date"`
		RealBalanceCents int64  `json:"real_balance_cents"`
		Adjust           bool   `json:"adjust"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	check, err := server.ledger.CheckBalance(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("account_id"), ledger.BalanceCheckInput{
		CheckDate:        input.CheckDate,
		RealBalanceCents: input.RealBalanceCents,
		Adjust:           input.Adjust,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, check)
}

// handleDashboard devuelve el tablero principal. Parámetros: month (AAAA-MM; sin él, el mes en
// curso) o from y to (AAAA-MM-DD, los dos incluidos), y los filtros person_id, account_id y scope
// (business o personal).
func (server *Server) handleDashboard(w http.ResponseWriter, r *http.Request, session sessionState) {
	query := r.URL.Query()
	filter := ledger.DashboardFilter{
		Month:     query.Get("month"),
		From:      query.Get("from"),
		To:        query.Get("to"),
		PersonID:  query.Get("person_id"),
		AccountID: query.Get("account_id"),
		Scope:     query.Get("scope"),
	}
	board, err := server.ledger.Dashboard(r.Context(), server.caller(r, session), r.PathValue("space_id"), filter)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, board)
}

// handleSuggestedIncomeSource devuelve la fuente que la captura rápida de ingreso propone a quien
// llama (paso 1 del prompt de la etapa 4), y por qué.
func (server *Server) handleSuggestedIncomeSource(w http.ResponseWriter, r *http.Request, session sessionState) {
	suggestion, err := server.ledger.SuggestedIncomeSource(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, suggestion)
}

// handleQuickCategories devuelve las categorías que la captura rápida ofrece como botones a
// quien llama: las que más usa.
func (server *Server) handleQuickCategories(w http.ResponseWriter, r *http.Request, session sessionState) {
	categories, err := server.ledger.QuickCategories(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": categories})
}

package httpapi

import (
	"fmt"
	"net/http"
	"strings"
)

// access es lo que una ruta exige de quien la llama. Lo declara cada ruta en la tabla de
// routes y lo hace cumplir, para todas, la función guard: ningún manejador revisa la sesión
// por su cuenta.
type access int

// Tipos de acceso de una ruta.
//
// accessApp es a propósito el valor cero: una ruta que no declare nada queda como ruta de la
// aplicación, que es la más estricta de las que usa un usuario normal (exige sesión completa
// y la revisión de dos pasos). Para quedar exenta de esa revisión una ruta tiene que pedirlo
// por su nombre, y la prueba TestRoutesRequireTwoFactorSetup lleva la lista de las exentas.
const (
	// accessApp es una ruta de la aplicación (cliente, espacios y todo lo de las etapas
	// siguientes): sesión completa y, si el usuario está obligado a tener la verificación en
	// dos pasos, tenerla activa.
	accessApp access = iota
	// accessPublic es una ruta sin sesión: el estado del servidor y el acceso.
	accessPublic
	// accessPending es el segundo paso del inicio de sesión: exige la sesión intermedia que
	// se entrega después de la contraseña correcta.
	accessPending
	// accessAccount es Mi cuenta: sesión completa. Es la única con sesión completa que deja
	// pasar a quien todavía tiene que activar la verificación en dos pasos, porque aquí se activa.
	accessAccount
	// accessAdmin es el panel: superadministrador con la verificación en dos pasos activa
	// (sección 5.4).
	accessAdmin
)

// route es una ruta de la API: su dirección, lo que exige y quién la atiende.
type route struct {
	// method y path son el método HTTP y la dirección, con sus parámetros entre llaves.
	method string
	path   string
	// access es lo que la ruta exige de quien la llama.
	access access
	// open atiende una ruta pública (accessPublic).
	open http.HandlerFunc
	// handle atiende una ruta con sesión que no es del panel: recibe la sesión ya comprobada
	// por guard.
	handle sessionHandler
	// panel atiende una ruta del panel (accessAdmin): recibe al superadministrador ya
	// comprobado por guard.
	panel panelHandler
}

// public declara una ruta sin sesión.
func public(method string, path string, handler http.HandlerFunc) route {
	return route{method: method, path: path, access: accessPublic, open: handler}
}

// pending declara la ruta del segundo paso del inicio de sesión.
func pending(method string, path string, handler sessionHandler) route {
	return route{method: method, path: path, access: accessPending, handle: handler}
}

// account declara una ruta de Mi cuenta.
func account(method string, path string, handler sessionHandler) route {
	return route{method: method, path: path, access: accessAccount, handle: handler}
}

// admin declara una ruta del panel del superadministrador. Su manejador es de otro tipo que el
// de las demás rutas con sesión (panelHandler), así que no se puede declarar con app().
func admin(method string, path string, handler panelHandler) route {
	return route{method: method, path: path, access: accessAdmin, panel: handler}
}

// app declara una ruta de la aplicación. Es lo que corresponde a cualquier ruta nueva que
// use un usuario de un cliente.
func app(method string, path string, handler sessionHandler) route {
	return route{method: method, path: path, access: accessApp, handle: handler}
}

// routes es la tabla de todas las rutas de la API. Es el único lugar donde se registran: una
// ruta que no esté aquí no existe.
//
// Las rutas de un espacio (/api/v1/spaces/{space_id}/…) no revisan roles: cada una llama a
// una operación del servicio de espacios o del financiero, que entran por la función única de
// autorización (spaces.InSpace) con la acción de la tabla de permisos que le corresponde.
func (server *Server) routes() []route {
	return []route{
		public("GET", "/api/v1/health", server.handleHealth),

		// Acceso.
		public("GET", "/api/v1/auth/session", server.handleSession),
		public("POST", "/api/v1/auth/login", server.handleLogin),
		pending("POST", "/api/v1/auth/login/2fa", server.handleLoginTwoFactor),
		public("POST", "/api/v1/auth/logout", server.handleLogout),
		public("POST", "/api/v1/auth/password/forgot", server.handleForgotPassword),
		public("POST", "/api/v1/auth/password/reset", server.handleResetPassword),
		public("POST", "/api/v1/auth/link/check", server.handleCheckLink),
		public("POST", "/api/v1/auth/invitation/accept", server.handleAcceptInvitation),

		// Mi cuenta.
		account("GET", "/api/v1/account", server.handleAccount),
		account("POST", "/api/v1/account/password", server.handleChangePassword),
		account("POST", "/api/v1/account/2fa/setup", server.handleTwoFactorSetup),
		account("POST", "/api/v1/account/2fa/enable", server.handleTwoFactorEnable),
		account("POST", "/api/v1/account/2fa/disable", server.handleTwoFactorDisable),
		account("POST", "/api/v1/account/2fa/recovery-codes", server.handleRecoveryCodes),
		account("GET", "/api/v1/account/sessions", server.handleListSessions),
		account("DELETE", "/api/v1/account/sessions/{id}", server.handleRevokeSession),
		account("POST", "/api/v1/account/sessions/revoke-others", server.handleRevokeOtherSessions),
		account("GET", "/api/v1/account/trusted-devices", server.handleListTrustedDevices),
		account("DELETE", "/api/v1/account/trusted-devices/{id}", server.handleDeleteTrustedDevice),

		// Panel del superadministrador.
		admin("GET", "/api/v1/admin/clients", server.handleListClients),
		admin("POST", "/api/v1/admin/clients", server.handleCreateClient),
		admin("GET", "/api/v1/admin/clients/{id}", server.handleGetClient),
		admin("PATCH", "/api/v1/admin/clients/{id}", server.handleUpdateClient),
		admin("POST", "/api/v1/admin/clients/{id}/suspend", server.handleClientAction(server.platform.SuspendClient)),
		admin("POST", "/api/v1/admin/clients/{id}/reactivate", server.handleClientAction(server.platform.ReactivateClient)),
		admin("GET", "/api/v1/admin/users", server.handleListUsers),
		admin("POST", "/api/v1/admin/users/{id}/disable", server.handleUserAction(server.platform.DisableUser)),
		admin("POST", "/api/v1/admin/users/{id}/enable", server.handleUserAction(server.platform.EnableUser)),
		admin("POST", "/api/v1/admin/users/{id}/revoke-sessions", server.handleUserAction(server.platform.RevokeUserSessions)),
		admin("POST", "/api/v1/admin/users/{id}/reset-2fa", server.handleUserAction(server.platform.ResetUserTwoFactor)),
		admin("POST", "/api/v1/admin/users/{id}/resend-invitation", server.handleResendInvitation),
		admin("POST", "/api/v1/admin/users/{id}/unlock", server.handleUserAction(server.platform.UnlockUser)),
		admin("GET", "/api/v1/admin/audit", server.handleListAudit),
		admin("GET", "/api/v1/admin/catalog", server.handlePanelCatalog),
		admin("POST", "/api/v1/admin/catalog/banks", server.handleCreateBank),
		admin("PATCH", "/api/v1/admin/catalog/banks/{id}", server.handleUpdateBank),
		admin("POST", "/api/v1/admin/catalog/currencies", server.handleCreateCurrency),
		admin("PATCH", "/api/v1/admin/catalog/currencies/{code}", server.handleUpdateCurrency),
		admin("GET", "/api/v1/admin/outbox", server.handleOutbox),
		admin("POST", "/api/v1/admin/outbox/{id}/retry", server.handleRetryMail),
		admin("GET", "/api/v1/admin/system", server.handleSystemStatus),
		// Perfiles de lectura y su probador (secciones 10.3, 10.8 y 16).
		admin("GET", "/api/v1/admin/profiles", server.handleListProfiles),
		admin("POST", "/api/v1/admin/profiles", server.handleCreateProfile),
		admin("POST", "/api/v1/admin/profiles/import", server.handleImportProfile),
		admin("GET", "/api/v1/admin/profiles/{id}", server.handleGetProfile),
		admin("PATCH", "/api/v1/admin/profiles/{id}", server.handleUpdateProfile),
		admin("PUT", "/api/v1/admin/profiles/{id}/draft", server.handleSaveProfileDraft),
		admin("DELETE", "/api/v1/admin/profiles/{id}/draft", server.handleDiscardProfileDraft),
		admin("POST", "/api/v1/admin/profiles/{id}/publish", server.handlePublishProfile),
		admin("GET", "/api/v1/admin/profiles/{id}/versions/{version}", server.handleGetProfileVersion),
		admin("GET", "/api/v1/admin/profiles/{id}/export", server.handleExportProfile),
		admin("POST", "/api/v1/admin/profile-tester/text", server.handleExtractTestText),
		admin("DELETE", "/api/v1/admin/profile-tester/text/{token}", server.handleForgetTestText),
		admin("POST", "/api/v1/admin/profile-tester/read", server.handleTestRules),

		// Catálogo de bancos y monedas, para los formularios de cuentas y movimientos.
		app("GET", "/api/v1/catalog", server.handleCatalog),

		// Configuración del cliente (su titular): usuarios, exigir dos pasos y espacios.
		app("GET", "/api/v1/client", server.handleOwnClient),
		app("PATCH", "/api/v1/client", server.handleUpdateOwnClient),
		app("POST", "/api/v1/client/users", server.handleInviteClientUser),
		app("POST", "/api/v1/client/users/{user_id}/resend-invitation", server.handleClientUserAction(server.platform.ResendClientInvitation)),
		app("POST", "/api/v1/client/users/{user_id}/revoke", server.handleClientUserAction(server.platform.RevokeClientUser)),
		app("POST", "/api/v1/client/users/{user_id}/restore", server.handleClientUserAction(server.platform.RestoreClientUser)),
		app("POST", "/api/v1/client/users/{user_id}/cancel-invitation", server.handleCancelClientInvitation),
		app("GET", "/api/v1/client/spaces", server.handleClientSpaces),
		app("POST", "/api/v1/client/spaces", server.handleCreateSpace),
		app("PATCH", "/api/v1/client/spaces/{space_id}", server.handleRenameSpace),
		app("POST", "/api/v1/client/spaces/{space_id}/archive", server.handleClientSpaceAction(server.spaces.Archive)),
		app("POST", "/api/v1/client/spaces/{space_id}/restore", server.handleClientSpaceAction(server.spaces.Restore)),

		// Espacios: el selector y la configuración de cada espacio.
		app("GET", "/api/v1/spaces", server.handleMySpaces),
		app("GET", "/api/v1/spaces/{space_id}", server.handleGetSpace),
		app("PATCH", "/api/v1/spaces/{space_id}", server.handleUpdateSpace),
		app("POST", "/api/v1/spaces/{space_id}/select", server.handleSelectSpace),
		app("GET", "/api/v1/spaces/{space_id}/members", server.handleListMembers),
		app("PUT", "/api/v1/spaces/{space_id}/members/{user_id}", server.handleSetMember),
		app("DELETE", "/api/v1/spaces/{space_id}/members/{user_id}", server.handleRemoveMember),
		app("GET", "/api/v1/spaces/{space_id}/people", server.handleListPeople),
		app("POST", "/api/v1/spaces/{space_id}/people", server.handleCreatePerson),
		app("PATCH", "/api/v1/spaces/{space_id}/people/{person_id}", server.handleUpdatePerson),
		app("POST", "/api/v1/spaces/{space_id}/people/{person_id}/archive", server.handlePersonAction(server.spaces.ArchivePerson)),
		app("POST", "/api/v1/spaces/{space_id}/people/{person_id}/restore", server.handlePersonAction(server.spaces.RestorePerson)),
		app("GET", "/api/v1/spaces/{space_id}/audit", server.handleSpaceAudit),

		// Cuentas y tarjetas de un espacio, con sus plásticos (sección 7.4).
		app("GET", "/api/v1/spaces/{space_id}/accounts", server.handleListAccounts),
		app("POST", "/api/v1/spaces/{space_id}/accounts", server.handleCreateAccount),
		app("GET", "/api/v1/spaces/{space_id}/accounts/{account_id}", server.handleGetAccount),
		app("PUT", "/api/v1/spaces/{space_id}/accounts/{account_id}", server.handleUpdateAccount),
		app("POST", "/api/v1/spaces/{space_id}/accounts/{account_id}/archive", server.handleAccountAction(server.ledger.ArchiveAccount)),
		app("POST", "/api/v1/spaces/{space_id}/accounts/{account_id}/restore", server.handleAccountAction(server.ledger.RestoreAccount)),
		app("POST", "/api/v1/spaces/{space_id}/accounts/{account_id}/plastics", server.handleCreatePlastic),
		app("PUT", "/api/v1/spaces/{space_id}/accounts/{account_id}/plastics/{plastic_id}", server.handleUpdatePlastic),
		app("POST", "/api/v1/spaces/{space_id}/accounts/{account_id}/plastics/{plastic_id}/archive", server.handlePlasticAction(server.ledger.ArchivePlastic)),
		app("POST", "/api/v1/spaces/{space_id}/accounts/{account_id}/plastics/{plastic_id}/restore", server.handlePlasticAction(server.ledger.RestorePlastic)),

		// Categorías de un espacio (sección 7.5).
		app("GET", "/api/v1/spaces/{space_id}/categories", server.handleListCategories),
		app("POST", "/api/v1/spaces/{space_id}/categories", server.handleCreateCategory),
		app("PUT", "/api/v1/spaces/{space_id}/categories/{category_id}", server.handleUpdateCategory),
		app("POST", "/api/v1/spaces/{space_id}/categories/{category_id}/archive", server.handleCategoryAction(server.ledger.ArchiveCategory)),
		app("POST", "/api/v1/spaces/{space_id}/categories/{category_id}/restore", server.handleCategoryAction(server.ledger.RestoreCategory)),

		// Movimientos de un espacio (secciones 7.5 y 8), transferencias (dos patas que se
		// capturan, cambian y borran juntas) y tipos de cambio manuales.
		app("GET", "/api/v1/spaces/{space_id}/transactions", server.handleListTransactions),
		app("POST", "/api/v1/spaces/{space_id}/transactions", server.handleCreateTransaction),
		app("GET", "/api/v1/spaces/{space_id}/transactions/{transaction_id}", server.handleGetTransaction),
		app("PUT", "/api/v1/spaces/{space_id}/transactions/{transaction_id}", server.handleUpdateTransaction),
		app("DELETE", "/api/v1/spaces/{space_id}/transactions/{transaction_id}", server.handleTransactionAction(server.ledger.DeleteTransaction)),
		app("POST", "/api/v1/spaces/{space_id}/transactions/{transaction_id}/restore", server.handleTransactionAction(server.ledger.RestoreTransaction)),
		app("POST", "/api/v1/spaces/{space_id}/transactions/identify", server.handleIdentifyTransactions),
		app("POST", "/api/v1/spaces/{space_id}/transactions/{transaction_id}/identify", server.handleIdentifyTransaction),
		app("POST", "/api/v1/spaces/{space_id}/transfers", server.handleCreateTransfer),
		app("GET", "/api/v1/spaces/{space_id}/transfers/{transfer_id}", server.handleGetTransfer),
		app("PUT", "/api/v1/spaces/{space_id}/transfers/{transfer_id}", server.handleUpdateTransfer),
		app("DELETE", "/api/v1/spaces/{space_id}/transfers/{transfer_id}", server.handleTransferAction(server.ledger.DeleteTransfer)),
		app("POST", "/api/v1/spaces/{space_id}/transfers/{transfer_id}/restore", server.handleTransferAction(server.ledger.RestoreTransfer)),
		app("GET", "/api/v1/spaces/{space_id}/exchange-rates", server.handleListExchangeRates),
		app("POST", "/api/v1/spaces/{space_id}/exchange-rates", server.handleSetExchangeRate),
		app("DELETE", "/api/v1/spaces/{space_id}/exchange-rates/{rate_id}", server.handleDeleteExchangeRate),
		app("GET", "/api/v1/spaces/{space_id}/rules", server.handleListRules),
		app("POST", "/api/v1/spaces/{space_id}/rules", server.handleCreateRule),
		app("POST", "/api/v1/spaces/{space_id}/rules/test", server.handleTestRule),
		app("POST", "/api/v1/spaces/{space_id}/rules/learn", server.handleLearnRule),
		app("PUT", "/api/v1/spaces/{space_id}/rules/{rule_id}", server.handleUpdateRule),
		app("DELETE", "/api/v1/spaces/{space_id}/rules/{rule_id}", server.handleDeleteRule),
		app("POST", "/api/v1/spaces/{space_id}/rules/{rule_id}/move", server.handleMoveRule),
		app("GET", "/api/v1/spaces/{space_id}/income-sources", server.handleListIncomeSources),
		app("GET", "/api/v1/spaces/{space_id}/income-sources/suggested", server.handleSuggestedIncomeSource),
		app("POST", "/api/v1/spaces/{space_id}/income-sources", server.handleCreateIncomeSource),
		app("PUT", "/api/v1/spaces/{space_id}/income-sources/{source_id}", server.handleUpdateIncomeSource),
		app("POST", "/api/v1/spaces/{space_id}/income-sources/{source_id}/archive", server.handleIncomeSourceAction(server.ledger.ArchiveIncomeSource)),
		app("POST", "/api/v1/spaces/{space_id}/income-sources/{source_id}/restore", server.handleIncomeSourceAction(server.ledger.RestoreIncomeSource)),
		app("GET", "/api/v1/spaces/{space_id}/income", server.handleIncomeMonth),
		app("GET", "/api/v1/spaces/{space_id}/accounts/{account_id}/balance", server.handleAccountBalance),
		app("GET", "/api/v1/spaces/{space_id}/accounts/{account_id}/balance-checks", server.handleListBalanceChecks),
		app("POST", "/api/v1/spaces/{space_id}/accounts/{account_id}/balance-checks", server.handleCheckBalance),
		app("GET", "/api/v1/spaces/{space_id}/dashboard", server.handleDashboard),

		// Gastos recurrentes (sección 12.2, etapa 8, D-081): los ve cualquier miembro; los
		// confirma, ignora, termina, vuelve a abrir y da de alta el Titular.
		app("GET", "/api/v1/spaces/{space_id}/fixed-expenses", server.handleFixedExpenses),
		app("GET", "/api/v1/spaces/{space_id}/recurring", server.handleListRecurring),
		app("POST", "/api/v1/spaces/{space_id}/recurring", server.handleCreateRecurring),
		app("POST", "/api/v1/spaces/{space_id}/recurring/detect", server.handleDetectRecurring),
		app("GET", "/api/v1/spaces/{space_id}/recurring/{series_id}", server.handleGetRecurring),
		app("PUT", "/api/v1/spaces/{space_id}/recurring/{series_id}", server.handleRecurringChange(server.ledger.UpdateRecurring)),
		app("POST", "/api/v1/spaces/{space_id}/recurring/{series_id}/confirm", server.handleRecurringChange(server.ledger.ConfirmRecurring)),
		app("POST", "/api/v1/spaces/{space_id}/recurring/{series_id}/ignore", server.handleRecurringAction(server.ledger.IgnoreRecurring)),
		app("POST", "/api/v1/spaces/{space_id}/recurring/{series_id}/end", server.handleRecurringAction(server.ledger.EndRecurring)),
		app("POST", "/api/v1/spaces/{space_id}/recurring/{series_id}/restore", server.handleRecurringAction(server.ledger.RestoreRecurring)),

		// Gasto hormiga y fugas del mes (secciones 12.3 y 12.4, etapa 8): los ve cualquier
		// miembro; el umbral hormiga lo cambia el Titular.
		app("GET", "/api/v1/spaces/{space_id}/analysis-settings", server.handleGetAnalysisSettings),
		app("PUT", "/api/v1/spaces/{space_id}/analysis-settings", server.handleUpdateAnalysisSettings),
		app("GET", "/api/v1/spaces/{space_id}/ant-expenses", server.handleAntExpenses),
		app("GET", "/api/v1/spaces/{space_id}/leaks", server.handleLeaks),

		// Topes por categoría (sección 13.1, etapa 8): los ve cualquier miembro; los pone, cambia,
		// apaga y vuelve a prender el Titular.
		app("GET", "/api/v1/spaces/{space_id}/budgets", server.handleListBudgets),
		app("POST", "/api/v1/spaces/{space_id}/budgets", server.handleCreateBudget),
		app("PUT", "/api/v1/spaces/{space_id}/budgets/{budget_id}", server.handleUpdateBudget),
		app("POST", "/api/v1/spaces/{space_id}/budgets/{budget_id}/deactivate", server.handleBudgetAction(server.ledger.DeactivateBudget)),
		app("POST", "/api/v1/spaces/{space_id}/budgets/{budget_id}/activate", server.handleBudgetAction(server.ledger.ActivateBudget)),

		// Tarjetas de crédito (sección 9): periodos con su estado, datos del estado de cuenta,
		// abonos sin cuenta de origen y meses sin intereses.
		app("GET", "/api/v1/spaces/{space_id}/cards", server.handleListCards),
		app("GET", "/api/v1/spaces/{space_id}/cards/{account_id}", server.handleGetCard),
		app("PUT", "/api/v1/spaces/{space_id}/cards/{account_id}/periods/{period_id}", server.handleUpdateCardPeriod),
		app("POST", "/api/v1/spaces/{space_id}/cards/{account_id}/credits", server.handleCreateCardCredit),
		app("GET", "/api/v1/spaces/{space_id}/cards/{account_id}/installment-plans", server.handleListInstallmentPlans),
		app("POST", "/api/v1/spaces/{space_id}/cards/{account_id}/installment-plans", server.handleCreateInstallmentPlan),
		app("POST", "/api/v1/spaces/{space_id}/installment-plans/{plan_id}/cancel", server.handleCancelInstallmentPlan),
		app("DELETE", "/api/v1/spaces/{space_id}/installment-plans/{plan_id}", server.handleDeleteInstallmentPlan),
		app("GET", "/api/v1/spaces/{space_id}/installment-commitments", server.handleInstallmentCommitments),

		// Importación de estados de cuenta (sección 10): subir el PDF a la cola, la lista de
		// importaciones con su estado, el detalle y los perfiles de lectura que se pueden elegir.
		app("GET", "/api/v1/spaces/{space_id}/imports", server.handleListImports),
		app("POST", "/api/v1/spaces/{space_id}/imports", server.handleUploadStatement),
		app("GET", "/api/v1/spaces/{space_id}/imports/{import_id}", server.handleGetImport),
		app("GET", "/api/v1/spaces/{space_id}/imports/{import_id}/lines", server.handleListImportLines),
		app("PUT", "/api/v1/spaces/{space_id}/imports/{import_id}/summary", server.handleUpdateImportSummary),
		app("PUT", "/api/v1/spaces/{space_id}/imports/{import_id}/lines/{line_id}", server.handleUpdateImportLine),
		app("POST", "/api/v1/spaces/{space_id}/imports/{import_id}/lines/batch", server.handleUpdateImportLines),
		app("POST", "/api/v1/spaces/{space_id}/imports/{import_id}/rematch", server.handleRematchImport),
		app("POST", "/api/v1/spaces/{space_id}/imports/{import_id}/confirm", server.handleConfirmImport),
		app("POST", "/api/v1/spaces/{space_id}/imports/{import_id}/discard", server.handleDiscardImport),
		app("GET", "/api/v1/spaces/{space_id}/import-profiles", server.handleListImportProfiles),

		// CFDI (sección 11): los RFC del espacio, que deciden si un CFDI se emitió o se recibió; la
		// subida de XML o ZIP, la lista con sus totales del mes, el detalle, el XML original y la
		// liga con los movimientos.
		app("GET", "/api/v1/spaces/{space_id}/tax-ids", server.handleListTaxIDs),
		app("POST", "/api/v1/spaces/{space_id}/tax-ids", server.handleAddTaxID),
		app("DELETE", "/api/v1/spaces/{space_id}/tax-ids/{tax_id}", server.handleRemoveTaxID),
		app("GET", "/api/v1/spaces/{space_id}/cfdi", server.handleListCFDI),
		app("POST", "/api/v1/spaces/{space_id}/cfdi", server.handleUploadCFDI),
		app("GET", "/api/v1/spaces/{space_id}/cfdi/{cfdi_id}", server.handleGetCFDI),
		app("GET", "/api/v1/spaces/{space_id}/cfdi/{cfdi_id}/xml", server.handleDownloadCFDI),
		app("PUT", "/api/v1/spaces/{space_id}/cfdi/{cfdi_id}/direction", server.handleSetCFDIDirection),
		app("POST", "/api/v1/spaces/{space_id}/cfdi/{cfdi_id}/link", server.handleLinkCFDI),
		app("POST", "/api/v1/spaces/{space_id}/cfdi/{cfdi_id}/unlink", server.handleUnlinkCFDI),
		app("POST", "/api/v1/spaces/{space_id}/cfdi/{cfdi_id}/transaction", server.handleCreateCFDITransaction),
		app("POST", "/api/v1/spaces/{space_id}/cfdi/{cfdi_id}/ignore", server.handleCFDIAction(server.ledger.IgnoreCFDI)),
		app("POST", "/api/v1/spaces/{space_id}/cfdi/{cfdi_id}/restore", server.handleCFDIAction(server.ledger.RestoreCFDI)),
		// Reparto de un movimiento entre varias facturas (etapa 8, D-079): la propuesta y el guardado.
		app("GET", "/api/v1/spaces/{space_id}/transactions/{transaction_id}/cfdi-allocation", server.handleCFDIAllocation),
		app("PUT", "/api/v1/spaces/{space_id}/transactions/{transaction_id}/cfdi-links", server.handleSetCFDIAllocation),

		// «Mis avisos» (sección 13.2): cada usuario activa o desactiva los avisos de cada uno de
		// sus espacios. Son rutas de la aplicación, no de Mi cuenta: tocan los espacios, así que
		// piden los dos pasos activos a quien está obligado.
		app("GET", "/api/v1/account/notifications", server.handleListNotificationPrefs),
		app("PUT", "/api/v1/account/notifications/{space_id}/{kind}", server.handleSetNotificationPref),
		app("GET", "/api/v1/spaces/{space_id}/categories/quick", server.handleQuickCategories),
	}
}

// guard envuelve el manejador de una ruta con lo que su tipo de acceso exige. Es el único
// lugar donde se decide si una petición con sesión pasa:
//
//  1. La sesión: intermedia para accessPending y completa para las demás; y el token CSRF
//     si la petición modifica datos.
//  2. La revisión de dos pasos (sección 5.4, D-016): quien está obligado a activar la
//     verificación en dos pasos y no lo ha hecho recibe two_factor_setup_required en toda
//     ruta con sesión completa, salvo las de Mi cuenta, que es donde se activa. La regla está
//     escrita como excepción y no como lista de rutas protegidas: una ruta nueva queda
//     protegida sin que nadie tenga que acordarse.
//  3. El panel exige además ser superadministrador, y solo a sus manejadores se les entrega
//     el autor de la operación (platform.Actor).
func (server *Server) guard(entry route) http.HandlerFunc {
	if entry.access == accessPublic {
		return entry.open
	}
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := server.requireSession(w, r, entry.access == accessPending)
		if !ok {
			return
		}
		identity := session.identity
		if entry.access == accessAdmin && !identity.IsSuperadmin {
			writeError(w, http.StatusForbidden, codeForbidden, "No tienes permiso para entrar a esta sección.")
			return
		}
		exempt := entry.access == accessPending || entry.access == accessAccount
		// El panel pide los dos pasos activos sin más condición, aunque para un
		// superadministrador «obligado y sin activar» ya dice lo mismo.
		missing := identity.MustEnableTwoFactor() || (entry.access == accessAdmin && !identity.TwoFactorEnabled)
		if !exempt && missing {
			writeError(w, http.StatusForbidden, codeTwoFactorSetup, "Activa la verificación en dos pasos para continuar.")
			return
		}
		if entry.access == accessAdmin {
			entry.panel(w, r, server.actor(r, session))
			return
		}
		entry.handle(w, r, session)
	}
}

// checkRoutes revisa que la tabla de rutas esté bien formada: cada ruta con su método, su
// dirección bajo /api/v1/ y el manejador que corresponde a su tipo de acceso, y ninguna
// repetida. Además, las rutas del panel son exactamente las que están bajo /api/v1/admin/:
// una ruta del panel no puede quedar con otra dirección ni una dirección del panel con otro
// tipo de acceso. Un error aquí es de programación y detiene el arranque.
func checkRoutes(table []route) error {
	seen := map[string]bool{}
	for _, entry := range table {
		name := entry.method + " " + entry.path
		if entry.method == "" || !strings.HasPrefix(entry.path, "/api/v1/") {
			return fmt.Errorf("httpapi: la ruta %q no tiene método o no está bajo /api/v1/", name)
		}
		if seen[name] {
			return fmt.Errorf("httpapi: la ruta %q está repetida", name)
		}
		seen[name] = true
		if (entry.access == accessAdmin) != strings.HasPrefix(entry.path, "/api/v1/admin/") {
			return fmt.Errorf("httpapi: la ruta %q debe ser del panel si y solo si está bajo /api/v1/admin/", name)
		}
		switch entry.access {
		case accessPublic:
			if entry.open == nil || entry.handle != nil || entry.panel != nil {
				return fmt.Errorf("httpapi: la ruta pública %q debe tener solo el manejador sin sesión", name)
			}
		case accessAdmin:
			if entry.panel == nil || entry.open != nil || entry.handle != nil {
				return fmt.Errorf("httpapi: la ruta del panel %q debe tener solo el manejador del panel", name)
			}
		default:
			if entry.handle == nil || entry.open != nil || entry.panel != nil {
				return fmt.Errorf("httpapi: la ruta %q debe tener solo el manejador con sesión", name)
			}
		}
	}
	return nil
}

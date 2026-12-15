package e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Datos sintéticos de la prueba de la etapa 3. Los importes van en centavos.
const (
	ledgerClientName = "Familia Finanzas"
	ledgerOwnerEmail = "rosa@ejemplo.test"
	ledgerOwnerName  = "Rosa Ejemplo"
	ledgerOwnerPass  = "nopal-dorado-vereda-38"

	ledgerEditorEmail = "luis@ejemplo.test"
	ledgerEditorName  = "Luis Ejemplo"
	ledgerEditorPass  = "canela-rapida-tejado-51"

	ledgerSpaceName = "Casa"
	// ledgerTimezone es la del cliente: los días de los movimientos se cuentan en ella.
	ledgerTimezone = "America/Monterrey"
)

// ledgerAccount es una cuenta como la devuelve la API, con su saldo a hoy.
type ledgerAccount struct {
	ID           string          `json:"id"`
	Kind         string          `json:"kind"`
	Name         string          `json:"name"`
	Currency     string          `json:"currency"`
	BalanceCents int64           `json:"balance_cents"`
	Plastics     []ledgerPlastic `json:"plastics"`
}

// ledgerPlastic es un plástico de una tarjeta.
type ledgerPlastic struct {
	ID           string `json:"id"`
	PersonID     string `json:"person_id"`
	PersonName   string `json:"person_name"`
	IsAdditional bool   `json:"is_additional"`
}

// ledgerCategory es una categoría del espacio.
type ledgerCategory struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Kind      string  `json:"kind"`
	IsSystem  bool    `json:"is_system"`
	SystemKey *string `json:"system_key"`
}

// ledgerTransaction es un movimiento como lo devuelve la API.
type ledgerTransaction struct {
	ID                  string  `json:"id"`
	AccountID           string  `json:"account_id"`
	Type                string  `json:"type"`
	Direction           string  `json:"direction"`
	AmountCents         int64   `json:"amount_cents"`
	OriginalCurrency    *string `json:"original_currency"`
	OriginalAmountCents *int64  `json:"original_amount_cents"`
	ExchangeRate        *string `json:"exchange_rate"`
	CategoryName        string  `json:"category_name"`
	PersonID            *string `json:"person_id"`
	PersonName          string  `json:"person_name"`
	PlasticID           *string `json:"plastic_id"`
	Source              string  `json:"source"`
	TransferID          *string `json:"transfer_id"`
}

// ledgerTransfer es una transferencia con sus dos patas.
type ledgerTransfer struct {
	ID   string            `json:"id"`
	Kind string            `json:"kind"`
	From ledgerTransaction `json:"from"`
	To   ledgerTransaction `json:"to"`
}

// ledgerDashboard es el tablero provisional de un mes.
type ledgerDashboard struct {
	Month           string `json:"month"`
	IncomeCents     int64  `json:"income_cents"`
	ExpenseCents    int64  `json:"expense_cents"`
	DifferenceCents int64  `json:"difference_cents"`
	UnrecordedCents int64  `json:"unrecorded_cents"`
	ByCategory      []struct {
		Name        string `json:"name"`
		AmountCents int64  `json:"amount_cents"`
	} `json:"by_category"`
}

// ledgerBalanceCheck es una verificación de saldo.
type ledgerBalanceCheck struct {
	RealBalanceCents        int64   `json:"real_balance_cents"`
	ComputedBalanceCents    int64   `json:"computed_balance_cents"`
	DifferenceCents         int64   `json:"difference_cents"`
	AdjustmentTransactionID *string `json:"adjustment_transaction_id"`
}

// TestLedgerAcceptance recorre la etapa 3 contra el binario real: los ajustes del titular de
// la parte A y los criterios de aceptación de cuentas, tarjetas, movimientos, transferencias,
// monedas, saldos, verificación y tablero. Lo que solo se ve en la pantalla (las tarjetas del
// celular, la captura con una mano) se revisa en Chrome y en las pruebas del frontend.
func TestLedgerAcceptance(t *testing.T) {
	deployed := newDeployment(t)
	konto, baseURL, mailDir := deployed.konto, deployed.baseURL, deployed.mailDir

	step(t, "se prepara la instalación con un superadministrador y un cliente con su titular")
	konto.run(t, "migrate")
	created := konto.run(t, "admin", "create-superadmin", "--email", superadminEmail, "--name", superadminName)
	konto.start(t, "api")
	konto.start(t, "worker")
	waitForHealth(t, baseURL)
	root, _ := acceptInvitation(t, baseURL, created, superadminPassword)
	activateTwoFactor(t, root, superadminPassword)
	var client clientRow
	root.post("/api/v1/admin/clients", map[string]string{
		"name":        ledgerClientName,
		"owner_name":  ledgerOwnerName,
		"owner_email": ledgerOwnerEmail,
		"timezone":    ledgerTimezone,
	}).expect(http.StatusCreated).decode(&client)
	owner, _ := acceptInvitation(t, baseURL,
		waitForMail(t, mailDir, "invitation", ledgerOwnerEmail, baseURL+"/invitacion#token="), ledgerOwnerPass)

	step(t, "parte A: sin los dos pasos activos, el titular no puede exigirlos a su equipo")
	refused := owner.patch("/api/v1/client", map[string]bool{"require_2fa": true}).
		expectError(http.StatusConflict, "conflict")
	if !strings.Contains(refused.Message, "primero actívala en tu cuenta") {
		t.Fatalf("el rechazo debe decir que primero los active: %q", refused.Message)
	}
	activateTwoFactor(t, owner, ledgerOwnerPass)
	owner.patch("/api/v1/client", map[string]bool{"require_2fa": true}).expect(http.StatusOK)
	owner.patch("/api/v1/client", map[string]bool{"require_2fa": false}).expect(http.StatusOK)

	step(t, "parte A: con 2 de 2 usuarios no cabe otro; cancelar una invitación libera el lugar y el correo")
	var luis, extra clientUserRow
	owner.post("/api/v1/client/users", map[string]string{"name": ledgerEditorName, "email": ledgerEditorEmail}).
		expect(http.StatusCreated).decode(&luis)
	owner.post("/api/v1/client/users", map[string]string{"name": "Invitado 1", "email": "invitado1@ejemplo.test"}).
		expect(http.StatusCreated).decode(&extra)
	var settings ownClient
	owner.get("/api/v1/client").expect(http.StatusOK).decode(&settings)
	if settings.ExtraUsers != 2 || settings.MaxExtraUsers != 2 {
		t.Fatalf("el cliente debe tener 2 de 2 usuarios adicionales: %+v", settings)
	}
	owner.post("/api/v1/client/users", map[string]string{"name": "Sobra", "email": "sobra@ejemplo.test"}).
		expectError(http.StatusConflict, "conflict")
	owner.post("/api/v1/client/users/"+extra.ID+"/cancel-invitation", nil).expect(http.StatusNoContent)
	owner.get("/api/v1/client").expect(http.StatusOK).decode(&settings)
	if settings.ExtraUsers != 1 {
		t.Fatalf("cancelar la invitación debe liberar el lugar: %+v", settings)
	}

	step(t, "parte A: el titular envía hasta 10 invitaciones al día; la 11.ª se rechaza y dice cuándo puede seguir")
	// Ya van 2 (Luis e Invitado 1). Cada vuelta invita (cuenta) y cancela (libera el lugar).
	for number := 2; number <= 8; number++ {
		email := fmt.Sprintf("invitado%d@ejemplo.test", number)
		owner.post("/api/v1/client/users", map[string]string{"name": "Invitado", "email": email}).
			expect(http.StatusCreated).decode(&extra)
		owner.post("/api/v1/client/users/"+extra.ID+"/cancel-invitation", nil).expect(http.StatusNoContent)
	}
	// El correo de una invitación cancelada se puede volver a usar: es la décima del día.
	owner.post("/api/v1/client/users", map[string]string{"name": "Invitado 1", "email": "invitado1@ejemplo.test"}).
		expect(http.StatusCreated).decode(&extra)
	owner.post("/api/v1/client/users/"+extra.ID+"/cancel-invitation", nil).expect(http.StatusNoContent)
	limited := owner.post("/api/v1/client/users", map[string]string{"name": "Once", "email": "once@ejemplo.test"}).
		expectError(http.StatusTooManyRequests, "daily_limit")
	if !strings.Contains(limited.Message, "10 invitaciones") {
		t.Fatalf("el rechazo de la 11.ª invitación debe decir el límite: %q", limited.Message)
	}

	step(t, "el titular crea el espacio, que nace con el efectivo y las categorías iniciales; Luis entra como Editor")
	var home spaceRow
	owner.post("/api/v1/client/spaces", map[string]string{"name": ledgerSpaceName}).
		expect(http.StatusCreated).decode(&home)
	space := "/api/v1/spaces/" + home.ID
	editor, _ := acceptInvitation(t, baseURL,
		waitForMail(t, mailDir, "invitation", ledgerEditorEmail, baseURL+"/invitacion#token="), ledgerEditorPass)
	var member memberRow
	owner.put(space+"/members/"+luis.ID, map[string]string{"role": "editor"}).
		expect(http.StatusOK).decode(&member)
	var people struct {
		Items []personRow `json:"items"`
	}
	owner.get(space + "/people").expect(http.StatusOK).decode(&people)
	rosaPerson, luisPerson := "", member.PersonID
	for _, person := range people.Items {
		if person.Name == ledgerOwnerName {
			rosaPerson = person.ID
		}
	}
	if rosaPerson == "" || luisPerson == "" {
		t.Fatalf("Rosa y Luis deben tener su persona en el espacio: %+v, %+v", people.Items, member)
	}
	accounts := ledgerAccounts(t, owner, space)
	cash, ok := accounts["Efectivo"]
	if !ok || cash.Kind != "cash" || cash.BalanceCents != 0 {
		t.Fatalf("el espacio debe nacer con su efectivo en cero: %+v", accounts)
	}
	categories := ledgerCategories(t, owner, space)
	groceries := categories.expense("Supermercado")
	salary := categories.income("Sueldo u honorarios")

	step(t, "cuenta de débito y tarjeta con el plástico titular de Rosa y un adicional de Luis")
	today := time.Now().In(mustLocation(t, ledgerTimezone)).Format(time.DateOnly)
	opening := time.Now().In(mustLocation(t, ledgerTimezone)).AddDate(0, 0, -30).Format(time.DateOnly)
	var payroll, card ledgerAccount
	owner.post(space+"/accounts", map[string]any{
		"kind": "debit", "name": "Nómina", "last4": "4321", "currency": "MXN",
		"opening_balance_cents": 1_000_000, "opening_date": opening,
	}).expect(http.StatusCreated).decode(&payroll)
	owner.post(space+"/accounts", map[string]any{
		"kind": "credit_card", "name": "Oro", "last4": "1111", "currency": "MXN",
		"opening_balance_cents": 0, "opening_date": opening,
		"credit_limit_cents": 5_000_000, "statement_day": 5,
		"payment_due_rule": "days_after_statement", "payment_due_days": 20,
		"plastics": []map[string]any{{"person_id": rosaPerson, "last4": "1111"}},
	}).expect(http.StatusCreated).decode(&card)
	var additional ledgerPlastic
	owner.post(space+"/accounts/"+card.ID+"/plastics", map[string]any{
		"person_id": luisPerson, "last4": "2222", "is_additional": true,
	}).expect(http.StatusCreated).decode(&additional)
	if !additional.IsAdditional || additional.PersonID != luisPerson {
		t.Fatalf("el plástico adicional debe quedar ligado a Luis: %+v", additional)
	}
	// Un Editor no da de alta cuentas.
	editor.post(space+"/accounts", map[string]any{"kind": "cash", "name": "Caja chica", "opening_date": opening}).
		expectError(http.StatusForbidden, "forbidden")

	step(t, "se capturan un ingreso, un retiro de efectivo, gastos, un pago de tarjeta y una compra en dólares")
	var income, groceriesExpense, cardExpense, usdExpense ledgerTransaction
	owner.post(space+"/transactions", map[string]any{
		"type": "income", "account_id": payroll.ID, "date": today, "amount_cents": 1_500_000,
		"description": "NOMINA QUINCENA", "category_id": salary,
	}).expect(http.StatusCreated).decode(&income)
	var withdrawal, payment ledgerTransfer
	owner.post(space+"/transfers", map[string]any{
		"from_account_id": payroll.ID, "to_account_id": cash.ID, "date": today, "amount_cents": 200_000,
	}).expect(http.StatusCreated).decode(&withdrawal)
	owner.post(space+"/transactions", map[string]any{
		"type": "expense", "account_id": cash.ID, "date": today, "amount_cents": 35_050,
		"description": "SUPER DEL BARRIO", "category_id": groceries,
	}).expect(http.StatusCreated).decode(&groceriesExpense)
	editor.post(space+"/transactions", map[string]any{
		"type": "expense", "account_id": card.ID, "date": today, "amount_cents": 120_000,
		"description": "GASOLINERA CENTRO", "plastic_id": additional.ID,
	}).expect(http.StatusCreated).decode(&cardExpense)
	owner.post(space+"/transfers", map[string]any{
		"from_account_id": payroll.ID, "to_account_id": card.ID, "date": today, "amount_cents": 120_000,
	}).expect(http.StatusCreated).decode(&payment)
	owner.post(space+"/transactions", map[string]any{
		"type": "expense", "account_id": card.ID, "date": today, "amount_cents": 86_250,
		"currency": "USD", "original_amount_cents": 5_000, "description": "TIENDA EN LINEA",
		"category_id": groceries,
	}).expect(http.StatusCreated).decode(&usdExpense)

	if withdrawal.Kind != "cash_withdrawal" || payment.Kind != "card_payment" {
		t.Fatalf("las cuentas deciden la clase: retiro %q, pago %q", withdrawal.Kind, payment.Kind)
	}
	if cardExpense.PersonID == nil || *cardExpense.PersonID != luisPerson || cardExpense.CategoryName != "Sin categoría" {
		t.Fatalf("el cargo con el plástico de Luis debe ser de Luis y, sin regla, quedar sin categoría: %+v", cardExpense)
	}
	if usdExpense.OriginalCurrency == nil || *usdExpense.OriginalCurrency != "USD" ||
		usdExpense.OriginalAmountCents == nil || *usdExpense.OriginalAmountCents != 5_000 ||
		usdExpense.ExchangeRate == nil || *usdExpense.ExchangeRate != "17.250000" || usdExpense.AmountCents != 86_250 {
		t.Fatalf("la compra en dólares debe guardar los dos importes y el tipo de cambio: %+v", usdExpense)
	}

	step(t, "los saldos de las tres cuentas cuadran con lo capturado")
	accounts = ledgerAccounts(t, owner, space)
	expectBalance(t, accounts, "Nómina", 1_000_000+1_500_000-200_000-120_000)
	expectBalance(t, accounts, "Efectivo", 200_000-35_050)
	expectBalance(t, accounts, "Oro", 120_000-120_000+86_250)

	step(t, "el tablero no cuenta las transferencias ni el pago de tarjeta como gasto")
	board := ledgerBoard(t, owner, space)
	if board.IncomeCents != 1_500_000 || board.ExpenseCents != 35_050+120_000+86_250 ||
		board.DifferenceCents != 1_500_000-(35_050+120_000+86_250) || board.UnrecordedCents != 0 {
		t.Fatalf("el tablero debe sumar solo ingresos y gastos: %+v", board)
	}

	step(t, "el Editor no cambia lo que capturó otro, pero sí lo suyo")
	editor.put(space+"/transactions/"+groceriesExpense.ID, map[string]any{
		"type": "expense", "account_id": cash.ID, "date": today, "amount_cents": 1,
	}).expectError(http.StatusForbidden, "forbidden")
	editor.put(space+"/transactions/"+cardExpense.ID, map[string]any{
		"type": "expense", "account_id": card.ID, "date": today, "amount_cents": 120_000,
		"description": "GASOLINERA CENTRO", "plastic_id": additional.ID, "person_id": luisPerson,
		"category_id": categories.expense("Transporte"),
	}).expect(http.StatusOK)

	step(t, "verificar el efectivo con diferencia crea un ajuste «Sin registrar» y el saldo cuadra")
	var check ledgerBalanceCheck
	editor.post(space+"/accounts/"+cash.ID+"/balance-checks", map[string]any{
		"check_date": today, "real_balance_cents": 160_000, "adjust": true,
	}).expect(http.StatusCreated).decode(&check)
	if check.ComputedBalanceCents != 164_950 || check.DifferenceCents != -4_950 || check.AdjustmentTransactionID == nil {
		t.Fatalf("la verificación debe registrar la diferencia y su ajuste: %+v", check)
	}
	var adjustment ledgerTransaction
	owner.get(space + "/transactions/" + *check.AdjustmentTransactionID).expect(http.StatusOK).decode(&adjustment)
	if adjustment.Type != "adjustment" || adjustment.Direction != "out" || adjustment.AmountCents != 4_950 ||
		adjustment.CategoryName != "Sin registrar" || adjustment.Source != "adjustment" {
		t.Fatalf("el ajuste debe ser una salida «Sin registrar» por la diferencia: %+v", adjustment)
	}
	expectBalance(t, ledgerAccounts(t, owner, space), "Efectivo", 160_000)
	board = ledgerBoard(t, owner, space)
	if board.UnrecordedCents != 4_950 || board.ExpenseCents != 35_050+120_000+86_250 {
		t.Fatalf("el ajuste va aparte como dinero sin registrar, no como gasto: %+v", board)
	}

	step(t, "borrar una pata del retiro borra las dos y los saldos vuelven; restaurarla los repone")
	owner.do(http.MethodDelete, space+"/transactions/"+withdrawal.From.ID, nil, nil).expect(http.StatusOK)
	accounts = ledgerAccounts(t, owner, space)
	expectBalance(t, accounts, "Nómina", 1_000_000+1_500_000-120_000)
	expectBalance(t, accounts, "Efectivo", 160_000-200_000)
	owner.post(space+"/transactions/"+withdrawal.To.ID+"/restore", nil).expect(http.StatusOK)
	expectBalance(t, ledgerAccounts(t, owner, space), "Efectivo", 160_000)
}

// ledgerCategoryList son las categorías del espacio, para buscarlas por nombre.
type ledgerCategoryList []ledgerCategory

// expense devuelve el identificador de la categoría de gasto con ese nombre.
func (list ledgerCategoryList) expense(name string) string {
	return list.find("expense", name)
}

// income devuelve el identificador de la categoría de ingreso con ese nombre.
func (list ledgerCategoryList) income(name string) string {
	return list.find("income", name)
}

// find busca una categoría por tipo y nombre; vacío si no existe (la llamada que la use falla).
func (list ledgerCategoryList) find(kind string, name string) string {
	for _, category := range list {
		if category.Kind == kind && category.Name == name {
			return category.ID
		}
	}
	return ""
}

// ledgerCategories lee las categorías del espacio y comprueba que traiga las que usa la prueba.
func ledgerCategories(t *testing.T, user *browser, space string) ledgerCategoryList {
	t.Helper()
	var list struct {
		Items ledgerCategoryList `json:"items"`
	}
	user.get(space + "/categories").expect(http.StatusOK).decode(&list)
	for _, wanted := range []struct{ kind, name string }{
		{"expense", "Supermercado"}, {"expense", "Transporte"}, {"income", "Sueldo u honorarios"},
	} {
		if list.Items.find(wanted.kind, wanted.name) == "" {
			t.Fatalf("las categorías iniciales deben traer %q (%s)", wanted.name, wanted.kind)
		}
	}
	return list.Items
}

// ledgerAccounts lee las cuentas del espacio por nombre.
func ledgerAccounts(t *testing.T, user *browser, space string) map[string]ledgerAccount {
	t.Helper()
	var list struct {
		Items []ledgerAccount `json:"items"`
	}
	user.get(space + "/accounts").expect(http.StatusOK).decode(&list)
	byName := map[string]ledgerAccount{}
	for _, account := range list.Items {
		byName[account.Name] = account
	}
	return byName
}

// expectBalance comprueba el saldo a hoy de una cuenta.
func expectBalance(t *testing.T, accounts map[string]ledgerAccount, name string, want int64) {
	t.Helper()
	account, ok := accounts[name]
	if !ok {
		t.Fatalf("no existe la cuenta %q", name)
	}
	if account.BalanceCents != want {
		t.Fatalf("el saldo de %s debe ser %d centavos y es %d", name, want, account.BalanceCents)
	}
}

// ledgerBoard lee el tablero del mes en curso.
func ledgerBoard(t *testing.T, user *browser, space string) ledgerDashboard {
	t.Helper()
	var board ledgerDashboard
	user.get(space + "/dashboard").expect(http.StatusOK).decode(&board)
	return board
}

// mustLocation carga una zona horaria o detiene la prueba.
func mustLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	location, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("no se pudo cargar la zona %s: %v", name, err)
	}
	return location
}

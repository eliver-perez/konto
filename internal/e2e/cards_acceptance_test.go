package e2e

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// cardView es la pantalla de una tarjeta como la devuelve la API, con lo que revisa la prueba.
type cardView struct {
	ID                   string      `json:"id"`
	BalanceCents         int64       `json:"balance_cents"`
	AvailableCreditCents *int64      `json:"available_credit_cents"`
	PaymentPeriod        *periodView `json:"payment_period"`
	Plans                []planView  `json:"plans"`
}

// periodView es un periodo de tarjeta con su estado calculado.
type periodView struct {
	ID                string `json:"id"`
	StatementDate     string `json:"statement_date"`
	DueDate           string `json:"due_date"`
	Status            string `json:"status"`
	ChargesCents      int64  `json:"charges_cents"`
	InstallmentsCents int64  `json:"installments_cents"`
	TargetCents       int64  `json:"target_cents"`
	TargetEstimated   bool   `json:"target_estimated"`
	PaidCents         int64  `json:"paid_cents"`
	RemainingCents    int64  `json:"remaining_cents"`
	DaysToDue         int    `json:"days_to_due"`
}

// planView es un plan de meses sin intereses con su calendario.
type planView struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	ChargedCount int    `json:"charged_count"`
	Installments []struct {
		AmountCents int64 `json:"amount_cents"`
		Charged     bool  `json:"charged"`
	} `json:"installments"`
}

// TestCardsAcceptance recorre la parte de tarjetas de la etapa 5 contra el binario real, con
// el reloj de verdad: las fechas se arman alrededor de hoy para que el último corte haya sido
// hace 7 días y su límite de pago llegue en 3. Revisa el periodo, la compra a 12 MSI (gasto
// completo en su mes y mensualidades que no vuelven a contar), el pago en dos partes y el aviso
// de pago, que sale una sola vez por umbral y respeta «Mis avisos».
func TestCardsAcceptance(t *testing.T) {
	deployed := newDeployment(t)
	konto, baseURL, mailDir := deployed.konto, deployed.baseURL, deployed.mailDir

	step(t, "se prepara un cliente con su titular, el espacio «Casa» y Luis como Editor")
	konto.run(t, "migrate")
	created := konto.run(t, "admin", "create-superadmin", "--email", superadminEmail, "--name", superadminName)
	konto.start(t, "api")
	// El worker manda los correos y revisa los avisos al arrancar: se arranca cuando ya hay datos.
	stopWorker := konto.start(t, "worker")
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
	var luis clientUserRow
	owner.post("/api/v1/client/users", map[string]string{"name": ledgerEditorName, "email": ledgerEditorEmail}).
		expect(http.StatusCreated).decode(&luis)
	var home spaceRow
	owner.post("/api/v1/client/spaces", map[string]string{"name": ledgerSpaceName}).
		expect(http.StatusCreated).decode(&home)
	space := "/api/v1/spaces/" + home.ID
	editor, _ := acceptInvitation(t, baseURL,
		waitForMail(t, mailDir, "invitation", ledgerEditorEmail, baseURL+"/invitacion#token="), ledgerEditorPass)
	owner.put(space+"/members/"+luis.ID, map[string]string{"role": "editor"}).expect(http.StatusOK)
	// Ya salieron las invitaciones. El worker se detiene hasta que existan las tarjetas, para que
	// la revisión de avisos que hace al arrancar las encuentre.
	stopWorker()
	var people struct {
		Items []personRow `json:"items"`
	}
	owner.get(space + "/people").expect(http.StatusOK).decode(&people)
	rosaPerson := ""
	for _, person := range people.Items {
		if person.Name == ledgerOwnerName {
			rosaPerson = person.ID
		}
	}
	categories := ledgerCategories(t, owner, space)

	// Fechas alrededor de hoy en la zona del cliente: corte hace 7 días y 10 días para pagar.
	now := time.Now().In(mustLocation(t, ledgerTimezone))
	day := func(offset int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()+offset, 0, 0, 0, 0, time.UTC)
	}
	date := func(offset int) string { return day(offset).Format(time.DateOnly) }
	statement := day(-7)

	step(t, "una tarjeta con corte hace 7 días: un cargo y una compra de $12,000 a 12 MSI en ese periodo")
	var payroll, card ledgerAccount
	owner.post(space+"/accounts", map[string]any{
		"kind": "debit", "name": "Nómina", "currency": "MXN",
		"opening_balance_cents": 1_000_000, "opening_date": date(-60),
	}).expect(http.StatusCreated).decode(&payroll)
	owner.post(space+"/accounts", map[string]any{
		"kind": "credit_card", "name": "Oro", "last4": "1111", "currency": "MXN",
		"opening_balance_cents": 0, "opening_date": date(-60),
		"credit_limit_cents": 5_000_000, "statement_day": statement.Day(),
		"payment_due_rule": "days_after_statement", "payment_due_days": 10,
		"plastics": []map[string]any{{"person_id": rosaPerson, "last4": "1111"}},
	}).expect(http.StatusCreated).decode(&card)
	cards := space + "/cards/" + card.ID
	owner.post(space+"/transactions", map[string]any{
		"type": "expense", "account_id": card.ID, "date": date(-10), "amount_cents": 300_000,
		"description": "SUPER DEL BARRIO", "category_id": categories.expense("Supermercado"),
	}).expect(http.StatusCreated)
	var plan planView
	editor.post(cards+"/installment-plans", map[string]any{
		"date": date(-9), "description": "PANTALLA 55", "total_cents": 1_200_000, "months": 12,
		"first_statement_offset": 0, "category_id": categories.expense("Transporte"),
	}).expect(http.StatusCreated).decode(&plan)
	if len(plan.Installments) != 12 || plan.ChargedCount != 1 {
		t.Fatalf("el plan debe tener 12 mensualidades y la primera ya cargada en el corte: %+v", plan)
	}
	for _, installment := range plan.Installments {
		if installment.AmountCents != 100_000 {
			t.Fatalf("cada mensualidad debe ser de $1,000: %+v", plan.Installments)
		}
	}

	step(t, "la compra cuenta $12,000 de gasto en su mes y las mensualidades no vuelven a sumar")
	purchaseMonth := day(-9).Format("2006-01")
	nextMonth := time.Date(day(-9).Year(), day(-9).Month()+1, 1, 0, 0, 0, 0, time.UTC).Format("2006-01")
	if amount := categoryAmount(t, owner, space, purchaseMonth, "Transporte"); amount != 1_200_000 {
		t.Fatalf("en %s, «Transporte» debe sumar solo la compra ($12,000) y suma %d", purchaseMonth, amount)
	}
	if amount := categoryAmount(t, owner, space, nextMonth, "Transporte"); amount != 0 {
		t.Fatalf("en %s, las mensualidades no deben sumar como gasto y suman %d", nextMonth, amount)
	}
	expectBalance(t, ledgerAccounts(t, owner, space), "Oro", 300_000+1_200_000)

	step(t, "el periodo cortado estima la meta con el cargo y la mensualidad; luego se capturan sus datos")
	var view cardView
	owner.get(cards).expect(http.StatusOK).decode(&view)
	period := view.PaymentPeriod
	if period == nil || period.StatementDate != statement.Format(time.DateOnly) || period.DueDate != date(3) ||
		period.Status != "pending" || !period.TargetEstimated || period.TargetCents != 400_000 ||
		period.InstallmentsCents != 100_000 || period.DaysToDue != 3 {
		t.Fatalf("el último corte debe estar pendiente con meta estimada de $4,000: %+v", period)
	}
	editor.put(cards+"/periods/"+period.ID, map[string]any{
		"no_interest_payment_cents": 400_000, "minimum_payment_cents": 40_000, "statement_balance_cents": 1_500_000,
	}).expect(http.StatusOK)

	step(t, "Rosa paga una parte desde la nómina; Luis pide el aviso solo un día antes")
	owner.post(space+"/transfers", map[string]any{
		"from_account_id": payroll.ID, "to_account_id": card.ID, "date": date(0), "amount_cents": 150_000,
	}).expect(http.StatusCreated)
	editor.put("/api/v1/account/notifications/"+home.ID+"/payment_due", map[string]any{
		"enabled": true, "days_before": []int{1},
	}).expect(http.StatusOK)
	owner.get(cards).expect(http.StatusOK).decode(&view)
	if view.PaymentPeriod.Status != "pending" || view.PaymentPeriod.PaidCents != 150_000 ||
		view.PaymentPeriod.RemainingCents != 250_000 || view.PaymentPeriod.TargetEstimated {
		t.Fatalf("con el pago parcial faltan $2,500 para no generar intereses: %+v", view.PaymentPeriod)
	}

	step(t, "al arrancar, el worker manda a Rosa el aviso de pago de «Oro» con el enlace a la tarjeta")
	stopWorker = konto.start(t, "worker")
	link := baseURL + "/tarjetas/" + card.ID + "?espacio=" + home.ID
	alert := waitForMail(t, mailDir, "payment_due", ledgerOwnerEmail, link)
	for _, want := range []string{"Pago de tu tarjeta Oro", "faltan 3 días", "$2,500.00"} {
		if !strings.Contains(alert, want) {
			t.Fatalf("el aviso debe decir %q:\n%s", want, alert)
		}
	}

	step(t, "al reiniciar el worker no se repite el aviso de «Oro»; sí sale el de otra tarjeta nueva")
	stopWorker()
	var blue ledgerAccount
	owner.post(space+"/accounts", map[string]any{
		"kind": "credit_card", "name": "Azul", "currency": "MXN", "opening_date": date(-60),
		"statement_day": statement.Day(), "payment_due_rule": "days_after_statement", "payment_due_days": 10,
		"plastics": []map[string]any{{"person_id": rosaPerson, "last4": "2222"}},
	}).expect(http.StatusCreated).decode(&blue)
	owner.post(space+"/transactions", map[string]any{
		"type": "expense", "account_id": blue.ID, "date": date(-8), "amount_cents": 50_000,
		"description": "FARMACIA",
	}).expect(http.StatusCreated)
	konto.start(t, "worker")
	waitForMail(t, mailDir, "payment_due", ledgerOwnerEmail, "Pago de tu tarjeta Azul")
	if count := mailsContaining(t, mailDir, "payment_due", ledgerOwnerEmail, "Pago de tu tarjeta Oro"); count != 1 {
		t.Fatalf("el aviso de «Oro» debe salir una sola vez por umbral y salió %d veces", count)
	}
	if count := mailsContaining(t, mailDir, "payment_due", ledgerEditorEmail, ""); count != 0 {
		t.Fatalf("Luis pidió el aviso un día antes: no debe recibir ninguno a 3 días y recibió %d", count)
	}

	step(t, "un abono desde fuera de Konto completa el pago: el periodo queda «Pagado sin intereses»")
	owner.post(cards+"/credits", map[string]any{"date": date(0), "amount_cents": 250_000}).
		expect(http.StatusCreated)
	owner.get(cards).expect(http.StatusOK).decode(&view)
	if view.PaymentPeriod.Status != "paid" || view.PaymentPeriod.RemainingCents != 0 {
		t.Fatalf("dos pagos que suman la meta dejan el periodo pagado sin intereses: %+v", view.PaymentPeriod)
	}
	if view.AvailableCreditCents == nil || *view.AvailableCreditCents != 5_000_000-(1_500_000-400_000) {
		t.Fatalf("el crédito disponible es el límite menos la deuda: %+v", view)
	}
}

// categoryAmount devuelve lo que suma una categoría en el tablero de un mes (AAAA-MM).
func categoryAmount(t *testing.T, user *browser, space string, month string, name string) int64 {
	t.Helper()
	var board ledgerDashboard
	user.get(space + "/dashboard?month=" + month).expect(http.StatusOK).decode(&board)
	for _, category := range board.ByCategory {
		if category.Name == name {
			return category.AmountCents
		}
	}
	return 0
}

// mailsContaining cuenta los correos de un tipo y destinatario cuyo texto incluye un fragmento.
func mailsContaining(t *testing.T, directory string, kind string, recipient string, fragment string) int {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf("no se pudo leer la carpeta de correos: %v", err)
	}
	marker := "_" + kind + "_" + recipient + "_"
	count := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".txt") || !strings.Contains(entry.Name(), marker) {
			continue
		}
		content, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil {
			t.Fatalf("no se pudo leer un correo: %v", err)
		}
		if strings.Contains(string(content), fragment) {
			count++
		}
	}
	return count
}

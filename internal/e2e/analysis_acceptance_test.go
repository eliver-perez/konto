package e2e

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestAnalysisAcceptance recorre el análisis de la etapa 8 contra el binario real: tres cargos
// mensuales del mismo comercio se detectan como recurrente y salen en «Fugas del mes» como nuevos;
// un tope de Supermercado llega al 85 % y, al arrancar, el worker manda a la titular un solo aviso
// del tope y el aviso del recurrente nuevo. Al reiniciar el worker el aviso del tope no se repite,
// y el tablero principal suma el gasto en su categoría.
func TestAnalysisAcceptance(t *testing.T) {
	deployed := newDeployment(t)
	konto, baseURL, mailDir := deployed.konto, deployed.baseURL, deployed.mailDir

	step(t, "se prepara un cliente con su titular y el espacio «Casa»")
	konto.run(t, "migrate")
	created := konto.run(t, "admin", "create-superadmin", "--email", superadminEmail, "--name", superadminName)
	konto.start(t, "api")
	// El worker manda la invitación y se detiene: los avisos del análisis se revisan al arrancar,
	// así que se vuelve a arrancar cuando ya están los datos.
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
	stopWorker()
	var home spaceRow
	owner.post("/api/v1/client/spaces", map[string]string{"name": ledgerSpaceName}).
		expect(http.StatusCreated).decode(&home)
	space := "/api/v1/spaces/" + home.ID
	categories := ledgerCategories(t, owner, space)

	// Fechas alrededor de hoy en la zona del cliente.
	now := time.Now().In(mustLocation(t, ledgerTimezone))
	date := func(offset int) string {
		return time.Date(now.Year(), now.Month(), now.Day()+offset, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	}
	month := now.Format("2006-01")

	step(t, "tres cargos mensuales de NETFLIX se detectan como recurrente nuevo")
	var payroll ledgerAccount
	owner.post(space+"/accounts", map[string]any{
		"kind": "debit", "name": "Nómina", "currency": "MXN", "opening_balance_cents": 2_000_000,
		"opening_date": date(-120),
	}).expect(http.StatusCreated).decode(&payroll)
	for _, offset := range []int{-60, -30, 0} {
		owner.post(space+"/transactions", map[string]any{
			"type": "expense", "account_id": payroll.ID, "date": date(offset), "amount_cents": 21_900,
			"description": "NETFLIX.COM", "category_id": categories.expense("Suscripciones"),
		}).expect(http.StatusCreated)
	}
	var detection struct {
		Created int `json:"created"`
	}
	owner.post(space+"/recurring/detect", nil).expect(http.StatusOK).decode(&detection)
	var series struct {
		Items []struct {
			MerchantKey string `json:"merchant_key"`
			Frequency   string `json:"frequency"`
			Status      string `json:"status"`
		} `json:"items"`
	}
	owner.get(space + "/recurring").expect(http.StatusOK).decode(&series)
	if detection.Created != 1 || len(series.Items) != 1 || !strings.Contains(series.Items[0].MerchantKey, "NETFLIX") ||
		series.Items[0].Frequency != "monthly" || series.Items[0].Status != "suggested" {
		t.Fatalf("los tres cargos debían dar una serie mensual sugerida: %+v %+v", detection, series.Items)
	}
	var leaks struct {
		Recurring struct {
			New []struct {
				MerchantKey string `json:"merchant_key"`
			} `json:"new"`
		} `json:"recurring"`
	}
	owner.get(space + "/leaks").expect(http.StatusOK).decode(&leaks)
	if len(leaks.Recurring.New) != 1 {
		t.Errorf("la serie debía salir como recurrente nuevo en «Fugas del mes»: %+v", leaks.Recurring)
	}

	step(t, "un tope de $1,000 para Supermercado llega al 85 % con una compra de $850")
	owner.post(space+"/budgets", map[string]any{
		"category_id": categories.expense("Supermercado"), "monthly_limit_cents": 100_000,
	}).expect(http.StatusCreated)
	owner.post(space+"/transactions", map[string]any{
		"type": "expense", "account_id": payroll.ID, "date": date(0), "amount_cents": 85_000,
		"description": "SUPER DEL BARRIO", "category_id": categories.expense("Supermercado"),
	}).expect(http.StatusCreated)
	var budgets struct {
		Items []struct {
			Percent    int   `json:"percent"`
			SpentCents int64 `json:"spent_cents"`
		} `json:"items"`
	}
	owner.get(space + "/budgets?month=" + month).expect(http.StatusOK).decode(&budgets)
	if len(budgets.Items) != 1 || budgets.Items[0].Percent != 85 || budgets.Items[0].SpentCents != 85_000 {
		t.Fatalf("el tope debía ir en 85 %%: %+v", budgets.Items)
	}
	if amount := categoryAmount(t, owner, space, month, "Supermercado"); amount != 85_000 {
		t.Errorf("el tablero debía sumar $850 en Supermercado y suma %d", amount)
	}

	step(t, "al arrancar, el worker manda a Rosa el aviso del tope y el del recurrente nuevo")
	stopWorker = konto.start(t, "worker")
	alert := waitForMail(t, mailDir, "budget_alert", ledgerOwnerEmail, "Supermercado")
	for _, want := range []string{"85 %", "Supermercado", baseURL + "/topes?espacio=" + home.ID} {
		if !strings.Contains(alert, want) {
			t.Errorf("el aviso del tope debía decir %q:\n%s", want, alert)
		}
	}
	recurring := waitForMail(t, mailDir, "recurring_alert", ledgerOwnerEmail, "$219.00")
	if !strings.Contains(recurring, "por confirmar") {
		t.Errorf("el aviso debía decir que el recurrente nuevo está por confirmar:\n%s", recurring)
	}

	step(t, "al reiniciar el worker el aviso del tope no se repite en el mes")
	stopWorker()
	konto.start(t, "worker")
	// La pasada nueva no tiene nada que mandar, así que no hay correo que esperar: se le da un
	// margen para correr y después se cuentan los correos.
	time.Sleep(3 * time.Second)
	if count := mailsContaining(t, mailDir, "budget_alert", ledgerOwnerEmail, "Supermercado"); count != 1 {
		t.Fatalf("el aviso del 80 %% debe salir una sola vez en el mes y salió %d veces", count)
	}
	if count := mailsContaining(t, mailDir, "recurring_alert", ledgerOwnerEmail, "$219.00"); count != 1 {
		t.Fatalf("el aviso del recurrente nuevo debe salir una sola vez y salió %d veces", count)
	}
}

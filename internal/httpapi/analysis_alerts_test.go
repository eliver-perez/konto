package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/alerts"
	"github.com/eliver-perez/konto/internal/merchant"
	"github.com/eliver-perez/konto/internal/notify/notifytest"
	"github.com/eliver-perez/konto/internal/synth"
)

// runBudgets corre la revisión de topes del worker y devuelve cuántos correos encoló.
func runBudgets(t *testing.T, f *fixture, job *alerts.AnalysisJob) int {
	t.Helper()
	result, err := job.RunBudgets(f.ctx)
	if err != nil || result.Failed != 0 {
		t.Fatalf("la revisión de topes falló: %v (%d con error)", err, result.Failed)
	}
	return result.Sent
}

// runDaily corre la pasada diaria del worker y devuelve cuántos correos encoló.
func runDaily(t *testing.T, f *fixture, job *alerts.AnalysisJob) int {
	t.Helper()
	result, err := job.RunDaily(f.ctx)
	if err != nil || result.Failed != 0 {
		t.Fatalf("la pasada diaria falló: %v (%d con error)", err, result.Failed)
	}
	return result.Sent
}

// lastMail devuelve el texto del correo más reciente de un tipo para un destinatario.
func (f *fixture) lastMail(kind string, to string) string {
	f.t.Helper()
	return notifytest.LastText(f.ctx, f.t, f.database.Owner.Pool(), f.mail, kind, to)
}

// TestBudgetAlerts comprueba los avisos de topes (sección 13.1): al llegar al primer porcentaje
// y al 100 %, una sola vez por mes y umbral, solo a los Titulares que no lo desactivaron, y de
// nuevo el mes siguiente.
func TestBudgetAlerts(t *testing.T) {
	f := newFixture(t)
	s := f.newLedgerScenario()
	s.rosa.setMember(s.casa, s.carlaID, "owner")
	s.carla.put("/api/v1/account/notifications/"+s.casa.ID+"/budget", map[string]any{"enabled": false}).expect(http.StatusOK)
	market := s.category(t, "Supermercado")
	s.rosa.post(s.base+"/budgets", map[string]any{"category_id": market, "monthly_limit_cents": 100000}).expect(http.StatusCreated)
	spend := func(date string, cents int64) {
		s.rosa.capture(s, map[string]any{
			"type":         "expense",
			"account_id":   s.debit.ID,
			"amount_cents": cents,
			"date":         date,
			"category_id":  market,
		})
	}
	job := f.analysisJob()

	spend("2026-12-03", 70000)
	if sent := runBudgets(t, f, job); sent != 0 {
		t.Fatalf("al 70 %% no toca aviso: %d", sent)
	}
	spend("2026-12-10", 15000)
	if sent := runBudgets(t, f, job); sent != 1 {
		t.Fatalf("al 85 %% sale un aviso, solo para Rosa: %d", sent)
	}
	if sent := runBudgets(t, f, job); sent != 0 {
		t.Fatalf("el aviso del 80 %% sale una sola vez en el mes: %d", sent)
	}
	text := f.lastMail("budget_alert", "rosa@example.test")
	for _, part := range []string{"85 %", "«Supermercado»", "diciembre de 2026", "$1,000.00 MXN", "$150.00 MXN"} {
		if !strings.Contains(text, part) {
			t.Errorf("el aviso del 80 %% debía decir %q:\n%s", part, text)
		}
	}

	spend("2026-12-12", 20000)
	if sent := runBudgets(t, f, job); sent != 1 {
		t.Fatalf("al pasar el tope sale el aviso del 100 %%: %d", sent)
	}
	text = f.lastMail("budget_alert", "rosa@example.test")
	if !strings.Contains(text, "llegaste al tope") || !strings.Contains(text, "Te pasaste por") {
		t.Errorf("el aviso del 100 %% debía decir que se pasó:\n%s", text)
	}
	if f.mailCount("budget_alert", "carla@example.test") != 0 || f.mailCount("budget_alert", "luis@example.test") != 0 {
		t.Error("Carla lo desactivó y Luis es Editor: no reciben avisos de topes")
	}

	// En enero el tope vuelve a empezar: el gasto del 2 de enero cruza el 80 % otra vez.
	spend("2027-01-02", 90000)
	f.clock.Advance(20 * 24 * time.Hour)
	if sent := runBudgets(t, f, job); sent != 1 {
		t.Fatalf("en enero el aviso del 80 %% vuelve a salir: %d", sent)
	}
	if got := f.mailCount("budget_alert", "rosa@example.test"); got != 3 {
		t.Errorf("Rosa debía tener tres avisos de topes: %d", got)
	}
}

// TestRecurringAlerts comprueba los avisos de recurrentes (sección 13.2): las series nuevas en
// un solo correo, la que subió de precio y la que no llegó, cada una una vez, solo a Titulares.
func TestRecurringAlerts(t *testing.T) {
	f := newFixture(t)
	s := f.newHistoryScenario(0)
	job := f.analysisJob()
	// recurringMails corre la pasada diaria (que el lunes también manda resúmenes semanales) y
	// devuelve cuántos avisos de recurrentes nuevos encoló para Rosa.
	before := 0
	recurringMails := func() int {
		t.Helper()
		runDaily(t, f, job)
		total := f.mailCount("recurring_alert", "rosa@example.test")
		sent := total - before
		before = total
		return sent
	}

	// La primera pasada detecta las siete series y avisa en un solo correo por espacio.
	if sent := recurringMails(); sent != 1 {
		t.Fatalf("la detección debía mandar un correo de recurrentes nuevos: %d", sent)
	}
	text := f.lastMail("recurring_alert", "rosa@example.test")
	if !strings.Contains(text, "Netflix Com") || !strings.Contains(text, "nuevo, mensual de $219.00 MXN por confirmar") {
		t.Errorf("el correo debía listar las series nuevas:\n%s", text)
	}
	if sent := recurringMails(); sent != 0 {
		t.Fatalf("las series nuevas se avisan una vez: %d", sent)
	}

	// Netflix confirmado sube de precio en su último cargo.
	netflix := s.rosa.recurring(s.ledgerScenario)[merchant.Key(synth.MerchantNetflix)]
	s.rosa.post(s.base+"/recurring/"+netflix.ID+"/confirm", map[string]any{"name": "Netflix"}).expect(http.StatusOK)
	if _, err := f.database.Owner.Pool().Exec(f.ctx, `
		UPDATE transactions
		SET amount_cents = 23900
		WHERE space_id = $1
		  AND merchant_key = $2
		  AND date = '2026-12-12'`, s.casa.ID, merchant.Key(synth.MerchantNetflix)); err != nil {
		t.Fatalf("no se pudo subir el precio del último cargo: %v", err)
	}
	s.rosa.detect(s.ledgerScenario)
	if sent := recurringMails(); sent != 1 {
		t.Fatalf("el aumento de precio debía avisarse: %d", sent)
	}
	text = f.lastMail("recurring_alert", "rosa@example.test")
	if !strings.Contains(text, "Netflix") || !strings.Contains(text, "subió de $219.00 MXN a $239.00 MXN") {
		t.Errorf("el correo debía decir el aumento:\n%s", text)
	}

	// Un mes después, el cargo de enero no llegó: aviso de cargo faltante, una vez.
	f.clock.Advance(35 * 24 * time.Hour)
	if sent := recurringMails(); sent != 1 {
		t.Fatalf("el cargo que no llegó debía avisarse: %d", sent)
	}
	text = f.lastMail("recurring_alert", "rosa@example.test")
	if !strings.Contains(text, "no llegó el cargo") || !strings.Contains(text, "12 ene 2027") {
		t.Errorf("el correo debía decir el cargo que no llegó:\n%s", text)
	}
	if sent := recurringMails(); sent != 0 {
		t.Fatalf("el cargo faltante se avisa una vez: %d", sent)
	}
	if f.mailCount("recurring_alert", "luis@example.test") != 0 {
		t.Error("Luis es Editor: no recibe avisos de recurrentes")
	}
}

// TestWeeklySummary comprueba el resumen semanal (sección 13.2): sale los lunes desde las 7 de la
// mañana en la zona del espacio, una vez por semana, a los Titulares y a los Editores que lo
// pidieron, con los gastos de la semana que terminó.
func TestWeeklySummary(t *testing.T) {
	f := newFixture(t)
	s := f.newCardScenario()
	s.luis.put("/api/v1/account/notifications/"+s.casa.ID+"/weekly_summary", map[string]any{"enabled": true}).expect(http.StatusOK)
	market := s.category(t, "Supermercado")
	for _, purchase := range []struct {
		date  string
		cents int64
	}{
		{"2026-12-07", 50000},
		{"2026-12-13", 30000},
		{"2026-12-14", 99000},
	} {
		s.rosa.capture(s.ledgerScenario, map[string]any{
			"type":         "expense",
			"account_id":   s.debit.ID,
			"amount_cents": purchase.cents,
			"date":         purchase.date,
			"category_id":  market,
		})
	}
	job := f.analysisJob()

	// Lunes 14 de diciembre, mediodía en Monterrey: Rosa (Casa y Negocio), Carla (Negocio), Luis
	// (Casa, porque lo pidió) y Saúl, de otro cliente, el de su espacio.
	if sent := runDaily(t, f, job); sent != 5 {
		t.Fatalf("debían salir cinco resúmenes: %d", sent)
	}
	if sent := runDaily(t, f, job); sent != 0 {
		t.Fatalf("el resumen sale una vez por semana: %d", sent)
	}
	text := f.lastMail("weekly_summary", "luis@example.test")
	for _, part := range []string{"«Casa»", "del 07 dic 2026 al 13 dic 2026", "$800.00 MXN en 2 movimientos", "Supermercado"} {
		if !strings.Contains(text, part) {
			t.Errorf("el resumen debía decir %q:\n%s", part, text)
		}
	}
	if f.mailCount("weekly_summary", "carla@example.test") != 1 || f.mailCount("weekly_summary", "rosa@example.test") != 2 ||
		f.mailCount("weekly_summary", "saul@example.test") != 1 {
		t.Error("Carla recibe el de Negocio, Rosa los dos y Saúl el suyo")
	}

	// El martes no sale nada; el lunes siguiente, a las 6 de la mañana todavía no, a las 7 sí.
	f.clock.Advance(24 * time.Hour)
	if sent := runDaily(t, f, job); sent != 0 {
		t.Fatalf("el martes no sale el resumen: %d", sent)
	}
	f.clock.Advance(5*24*time.Hour + 18*time.Hour)
	if sent := runDaily(t, f, job); sent != 0 {
		t.Fatalf("a las 6 de la mañana del lunes todavía no sale: %d", sent)
	}
	f.clock.Advance(time.Hour)
	if sent := runDaily(t, f, job); sent != 5 {
		t.Fatalf("a las 7 de la mañana del lunes sale el de la semana nueva: %d", sent)
	}
}

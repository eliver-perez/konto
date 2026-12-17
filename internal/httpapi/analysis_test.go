package httpapi_test

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/merchant"
	"github.com/eliver-perez/konto/internal/synth"
)

// antGroupView es un comercio o una categoría del gasto hormiga como lo devuelve la API.
type antGroupView struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Count      int    `json:"count"`
	TotalCents int64  `json:"total_cents"`
}

// antView es el gasto hormiga de un mes como lo devuelve la API.
type antView struct {
	Month                string         `json:"month"`
	ThresholdCents       int64          `json:"threshold_cents"`
	TotalCents           int64          `json:"total_cents"`
	Count                int            `json:"count"`
	PreviousAverageCents int64          `json:"previous_average_cents"`
	ChangePercent        *int           `json:"change_percent"`
	Merchants            []antGroupView `json:"merchants"`
	Categories           []antGroupView `json:"categories"`
	Unconverted          int            `json:"unconverted"`
}

// antExpected calcula, con la misma historia sintética, el gasto hormiga esperado: el total y
// el número de compras chicas del mes, por comercio, y el total de los tres meses anteriores.
func antExpected(entries []synth.HistoryEntry, month string, threshold int64) (total int64, count int, previous int64, merchants map[string]int) {
	merchants = map[string]int{}
	previousMonths := map[string]bool{}
	start, _ := time.Parse("2006-01", month)
	for back := 1; back <= 3; back++ {
		previousMonths[start.AddDate(0, -back, 0).Format("2006-01")] = true
	}
	for _, entry := range entries {
		if entry.Type != "expense" || entry.AmountCents >= threshold {
			continue
		}
		switch entryMonth := entry.Date.Format("2006-01"); {
		case entryMonth == month:
			total += entry.AmountCents
			count++
			merchants[merchant.Key(entry.Description)]++
		case previousMonths[entryMonth]:
			previous += entry.AmountCents
		}
	}
	return total, count, previous, merchants
}

// TestAntExpenses comprueba el gasto hormiga (sección 12.3): las compras debajo del umbral del
// mes, sin mensualidades de MSI, sus comercios y categorías con más compras y la comparación
// con los tres meses anteriores; y que el umbral lo cambia solo el Titular, con bitácora.
func TestAntExpenses(t *testing.T) {
	f := newFixture(t)
	s := f.newHistoryScenario(0)
	entries := synth.History(synth.HistoryOptions{End: f.clock.Now(), Months: 13, Seed: 8})

	// Una compra a meses chica por mensualidad: sus cargos no son gasto hormiga.
	s.rosa.post(s.base+"/cards/"+s.platinum.ID+"/installment-plans", map[string]any{
		"date":        "2026-12-08",
		"description": "Audífonos",
		"total_cents": 120000,
		"months":      12,
		"category_id": s.category(t, "Hogar y muebles"),
	}).expect(http.StatusCreated)

	var report antView
	s.carla.get(s.base + "/ant-expenses").expect(http.StatusOK).decode(&report)
	total, count, previous, merchants := antExpected(entries, "2026-12", 20000)
	if report.Month != "2026-12" || report.ThresholdCents != 20000 || report.TotalCents != total || report.Count != count {
		t.Fatalf("el gasto hormiga de diciembre no cuadra: %+v (esperado %d en %d compras)", report, total, count)
	}
	if count == 0 {
		t.Fatal("la historia sintética debía tener compras chicas en diciembre")
	}
	if want := (previous + 1) / 3; report.PreviousAverageCents != want {
		t.Errorf("el promedio de los tres meses anteriores debía ser %d: %d", want, report.PreviousAverageCents)
	}
	if want := int(((total-report.PreviousAverageCents)*100 + report.PreviousAverageCents/2) / report.PreviousAverageCents); report.ChangePercent == nil || *report.ChangePercent != want {
		t.Errorf("el cambio contra el promedio debía ser %d %%: %v", want, report.ChangePercent)
	}
	if len(report.Merchants) == 0 || len(report.Merchants) > 5 || len(report.Categories) == 0 || len(report.Categories) > 5 {
		t.Fatalf("debía mostrar hasta cinco comercios y categorías: %+v", report)
	}
	top := report.Merchants[0]
	for key, purchases := range merchants {
		if purchases > top.Count {
			t.Errorf("%s tiene más compras chicas (%d) que el primero de la lista: %+v", key, purchases, top)
		}
	}
	if merchants[top.Key] != top.Count {
		t.Errorf("las compras de %s no cuadran: %d contra %d", top.Key, top.Count, merchants[top.Key])
	}
	for _, category := range report.Categories {
		if category.Name == "" || category.Name == "Café y antojos" {
			t.Errorf("las categorías se agrupan en la principal, con su nombre: %+v", category)
		}
	}

	// Noviembre completo, con el mes en el parámetro.
	var november antView
	s.rosa.get(s.base + "/ant-expenses?month=2026-11").expect(http.StatusOK).decode(&november)
	if total, count, _, _ := antExpected(entries, "2026-11", 20000); november.TotalCents != total || november.Count != count {
		t.Errorf("el gasto hormiga de noviembre no cuadra: %+v (esperado %d en %d compras)", november, total, count)
	}
	s.rosa.get(s.base+"/ant-expenses?month=2026-13").expectError(http.StatusBadRequest, "validation_failed")

	// El umbral: lo ven todos, lo cambia solo el Titular, dentro de sus límites.
	settings := s.base + "/analysis-settings"
	var current struct {
		AntThresholdCents int64  `json:"ant_expense_threshold_cents"`
		Currency          string `json:"currency"`
	}
	s.carla.get(settings).expect(http.StatusOK).decode(&current)
	if current.AntThresholdCents != 20000 || current.Currency != "MXN" {
		t.Errorf("el umbral por omisión es de $200: %+v", current)
	}
	s.luis.put(settings, map[string]any{"ant_expense_threshold_cents": 10000}).expectError(http.StatusForbidden, "forbidden")
	s.rosa.put(settings, map[string]any{"ant_expense_threshold_cents": 50}).expectError(http.StatusBadRequest, "validation_failed")
	s.rosa.put(settings, map[string]any{}).expectError(http.StatusBadRequest, "validation_failed")
	s.rosa.put(settings, map[string]any{"ant_expense_threshold_cents": 10000}).expect(http.StatusOK).decode(&current)
	if current.AntThresholdCents != 10000 {
		t.Errorf("el umbral debía quedar en $100: %+v", current)
	}
	s.rosa.put(settings, map[string]any{"ant_expense_threshold_cents": 10000}).expect(http.StatusOK)
	if got := f.auditCount("space.updated"); got != 1 {
		t.Errorf("el cambio de umbral va una vez a la bitácora: %d", got)
	}
	s.rosa.get(s.base + "/ant-expenses").expect(http.StatusOK).decode(&report)
	if total, count, _, _ := antExpected(entries, "2026-12", 10000); report.ThresholdCents != 10000 || report.TotalCents != total || report.Count != count {
		t.Errorf("con el umbral nuevo el gasto hormiga no cuadra: %+v (esperado %d en %d compras)", report, total, count)
	}
	s.saul.get(s.base+"/ant-expenses").expectError(http.StatusNotFound, "not_found")
	s.saul.get(settings).expectError(http.StatusNotFound, "not_found")
}

// leakCategoryView es una categoría de las fugas como la devuelve la API.
type leakCategoryView struct {
	CategoryID    string   `json:"category_id"`
	Name          string   `json:"name"`
	SpentCents    int64    `json:"spent_cents"`
	AverageCents  int64    `json:"average_cents"`
	ChangePercent *int     `json:"change_percent"`
	LimitCents    *int64   `json:"limit_cents"`
	Reasons       []string `json:"reasons"`
}

// leaksView es el tablero de fugas como lo devuelve la API.
type leaksView struct {
	Month             string `json:"month"`
	UnrecordedCents   int64  `json:"unrecorded_cents"`
	UnrecordedCount   int    `json:"unrecorded_count"`
	InterestFeesCents int64  `json:"interest_fees_cents"`
	InterestFeesCount int    `json:"interest_fees_count"`
	Ant               antView
	Recurring         struct {
		MonthlyCents   int64           `json:"monthly_cents"`
		ConfirmedCount int             `json:"confirmed_count"`
		SuggestedCount int             `json:"suggested_count"`
		New            []recurringView `json:"new"`
	} `json:"recurring"`
	Categories []leakCategoryView `json:"categories"`
	ToIdentify struct {
		Count    int   `json:"count"`
		OutCents int64 `json:"out_cents"`
		InCents  int64 `json:"in_cents"`
	} `json:"to_identify"`
	Unconverted int `json:"unconverted"`
}

// sumEntries suma los movimientos sintéticos de un mes que cumplen una condición y dice cuántos son.
func sumEntries(entries []synth.HistoryEntry, month string, keep func(synth.HistoryEntry) bool) (int64, int) {
	var (
		total int64
		count int
	)
	for _, entry := range entries {
		if entry.Date.Format("2006-01") == month && keep(entry) {
			total += entry.AmountCents
			count++
		}
	}
	return total, count
}

// TestLeaks comprueba el tablero «Fugas del mes» (sección 12.4): lo que salió sin registrar,
// intereses y comisiones, el gasto hormiga, los recurrentes con los nuevos, las categorías
// arriba de su promedio o de su tope y lo que falta identificar.
func TestLeaks(t *testing.T) {
	f := newFixture(t)
	s := f.newHistoryScenario(0)
	entries := synth.History(synth.HistoryOptions{End: f.clock.Now(), Months: 13, Seed: 8})

	// Septiembre: hubo ajuste de saldo; los intereses dependen de la historia.
	var september leaksView
	s.carla.get(s.base + "/leaks?month=2026-09").expect(http.StatusOK).decode(&september)
	unrecorded, adjustments := sumEntries(entries, "2026-09", func(entry synth.HistoryEntry) bool { return entry.Type == "adjustment" })
	interest, charges := sumEntries(entries, "2026-09", func(entry synth.HistoryEntry) bool { return entry.Category == "Intereses y comisiones" })
	if adjustments == 0 || september.UnrecordedCents != unrecorded || september.UnrecordedCount != adjustments {
		t.Errorf("lo no registrado de septiembre debía ser %d en %d ajustes: %+v", unrecorded, adjustments, september)
	}
	if september.InterestFeesCents != interest || september.InterestFeesCount != charges {
		t.Errorf("los intereses de septiembre debían ser %d en %d cargos: %+v", interest, charges, september)
	}
	if total, count, _, _ := antExpected(entries, "2026-09", 20000); september.Ant.TotalCents != total || september.Ant.Count != count {
		t.Errorf("el gasto hormiga de septiembre no cuadra: %+v", september.Ant)
	}

	// Diciembre: un súper muy por arriba del promedio, un tope chico en café y antojos, dos
	// movimientos por identificar y los recurrentes detectados (Disney empezó en octubre).
	s.rosa.post(s.base+"/transactions", map[string]any{
		"account_id":   s.oldDebit.ID,
		"date":         "2026-12-10",
		"description":  "Despensa de fin de año",
		"type":         "expense",
		"amount_cents": 3000000,
		"category_id":  s.category(t, "Supermercado"),
		"person_id":    s.rosaPerson,
	}).expect(http.StatusCreated)
	coffee := s.category(t, "Café y antojos")
	s.rosa.post(s.base+"/budgets", map[string]any{"category_id": coffee, "monthly_limit_cents": 10000}).expect(http.StatusCreated)
	if _, err := f.database.Owner.Pool().Exec(f.ctx, `
		UPDATE transactions
		SET status = 'to_identify'
		WHERE space_id = $1
		  AND description = 'STARBUCKS'
		  AND date >= '2026-12-01'`, s.casa.ID); err != nil {
		t.Fatalf("no se pudieron dejar movimientos por identificar: %v", err)
	}
	s.rosa.detect(s.ledgerScenario)
	netflix := s.rosa.recurring(s.ledgerScenario)[merchant.Key(synth.MerchantNetflix)]
	s.rosa.post(s.base+"/recurring/"+netflix.ID+"/confirm", map[string]any{"name": "Netflix"}).expect(http.StatusOK)

	var december leaksView
	s.carla.get(s.base + "/leaks").expect(http.StatusOK).decode(&december)
	if december.Month != "2026-12" || december.UnrecordedCount != 0 {
		t.Errorf("diciembre aún no tiene ajuste de saldo: %+v", december)
	}
	if december.Recurring.ConfirmedCount != 1 || december.Recurring.MonthlyCents != 21900 || december.Recurring.SuggestedCount != 6 {
		t.Errorf("los recurrentes del mes no cuadran: %+v", december.Recurring)
	}
	if len(december.Recurring.New) != 1 || december.Recurring.New[0].MerchantKey != merchant.Key(synth.MerchantDisney) {
		t.Errorf("el único recurrente nuevo es Disney: %+v", december.Recurring.New)
	}
	starbucks, pending := sumEntries(entries, "2026-12", func(entry synth.HistoryEntry) bool { return entry.Description == "STARBUCKS" })
	if december.ToIdentify.Count != pending || december.ToIdentify.OutCents != starbucks || december.ToIdentify.InCents != 0 {
		t.Errorf("por identificar debían ser %d por %d: %+v", pending, starbucks, december.ToIdentify)
	}
	byName := map[string]leakCategoryView{}
	for _, line := range december.Categories {
		byName[line.Name] = line
	}
	market := byName["Supermercado"]
	var previous int64
	for _, month := range []string{"2026-09", "2026-10", "2026-11"} {
		total, _ := sumEntries(entries, month, func(entry synth.HistoryEntry) bool { return entry.Category == "Supermercado" })
		previous += total
	}
	spent, _ := sumEntries(entries, "2026-12", func(entry synth.HistoryEntry) bool { return entry.Category == "Supermercado" })
	if market.AverageCents != (previous+1)/3 || market.SpentCents != spent+3000000 || market.ChangePercent == nil || len(market.Reasons) != 1 || market.Reasons[0] != "average" {
		t.Errorf("el súper debía marcarse arriba de su promedio %d: %+v", (previous+1)/3, market)
	}
	coffeeSpent, _ := sumEntries(entries, "2026-12", func(entry synth.HistoryEntry) bool { return entry.Category == "Café y antojos" })
	snacks := byName["Café y antojos"]
	if snacks.LimitCents == nil || *snacks.LimitCents != 10000 || snacks.SpentCents != coffeeSpent || !slices.Equal(snacks.Reasons, []string{"budget"}) {
		t.Errorf("café y antojos debía marcarse arriba de su tope: %+v", snacks)
	}
	s.saul.get(s.base+"/leaks").expectError(http.StatusNotFound, "not_found")
}

// budgetView es un tope como lo devuelve la API.
type budgetView struct {
	ID                string `json:"id"`
	CategoryID        string `json:"category_id"`
	CategoryName      string `json:"category_name"`
	ParentName        string `json:"parent_name"`
	MonthlyLimitCents int64  `json:"monthly_limit_cents"`
	AlertAtPercent    int    `json:"alert_at_percent"`
	Active            bool   `json:"active"`
	SpentCents        int64  `json:"spent_cents"`
	RemainingCents    int64  `json:"remaining_cents"`
	Percent           int    `json:"percent"`
}

// budgetListView es la vista de topes como la devuelve la API.
type budgetListView struct {
	Month      string       `json:"month"`
	Items      []budgetView `json:"items"`
	LimitCents int64        `json:"limit_cents"`
	SpentCents int64        `json:"spent_cents"`
}

// TestBudgets comprueba los topes (sección 13.1): lo gastado incluye las subcategorías y resta
// las devoluciones, solo el Titular los pone y cambia, una categoría tiene un solo tope, y se
// apagan en lugar de borrarse, con bitácora.
func TestBudgets(t *testing.T) {
	f := newFixture(t)
	s := f.newHistoryScenario(0)
	entries := synth.History(synth.HistoryOptions{End: f.clock.Now(), Months: 13, Seed: 8})
	outside := s.category(t, "Comida fuera")
	coffee := s.category(t, "Café y antojos")

	s.luis.post(s.base+"/budgets", map[string]any{"category_id": outside, "monthly_limit_cents": 500000}).
		expectError(http.StatusForbidden, "forbidden")
	failure := s.rosa.post(s.base+"/budgets", map[string]any{"category_id": s.category(t, "Sueldo u honorarios"), "monthly_limit_cents": 0, "alert_at_percent": 100}).
		expectError(http.StatusBadRequest, "validation_failed")
	for _, field := range []string{"category_id", "monthly_limit_cents", "alert_at_percent"} {
		if failure.Fields[field] == "" {
			t.Errorf("faltó el problema de %s: %+v", field, failure.Fields)
		}
	}
	var created budgetView
	s.rosa.post(s.base+"/budgets", map[string]any{"category_id": outside, "monthly_limit_cents": 500000}).
		expect(http.StatusCreated).decode(&created)
	s.rosa.post(s.base+"/budgets", map[string]any{"category_id": outside, "monthly_limit_cents": 900000}).
		expectError(http.StatusConflict, "conflict")

	// Una devolución en un restaurante baja lo gastado de toda la categoría.
	s.rosa.post(s.base+"/transactions", map[string]any{
		"account_id":   s.oldCard.ID,
		"date":         "2026-12-12",
		"description":  "Devolución restaurante",
		"type":         "refund",
		"amount_cents": 20000,
		"category_id":  s.category(t, "Restaurantes"),
		"person_id":    s.rosaPerson,
	}).expect(http.StatusCreated)
	spent, _ := sumEntries(entries, "2026-12", func(entry synth.HistoryEntry) bool {
		return entry.Category == "Restaurantes" || entry.Category == "Comida a domicilio" || entry.Category == "Café y antojos"
	})
	spent -= 20000

	var list budgetListView
	s.carla.get(s.base + "/budgets").expect(http.StatusOK).decode(&list)
	if list.Month != "2026-12" || len(list.Items) != 1 {
		t.Fatalf("debía haber un tope: %+v", list)
	}
	item := list.Items[0]
	if item.CategoryName != "Comida fuera" || item.AlertAtPercent != 80 || !item.Active || item.SpentCents != spent ||
		item.RemainingCents != 500000-spent || item.Percent != int(spent*100/500000) || list.SpentCents != spent || list.LimitCents != 500000 {
		t.Errorf("el avance del tope no cuadra (gastado %d): %+v", spent, list)
	}

	// Cambios, apagado y prendido.
	var updated budgetView
	s.luis.put(s.base+"/budgets/"+created.ID, map[string]any{"monthly_limit_cents": 600000}).expectError(http.StatusForbidden, "forbidden")
	s.rosa.put(s.base+"/budgets/"+created.ID, map[string]any{"monthly_limit_cents": 600000, "alert_at_percent": 90}).
		expect(http.StatusOK).decode(&updated)
	if updated.MonthlyLimitCents != 600000 || updated.AlertAtPercent != 90 {
		t.Errorf("el tope debía cambiar: %+v", updated)
	}
	s.rosa.post(s.base+"/budgets/"+created.ID+"/deactivate", nil).expect(http.StatusOK).decode(&updated)
	s.rosa.post(s.base+"/budgets/"+created.ID+"/deactivate", nil).expectError(http.StatusConflict, "conflict")
	s.rosa.post(s.base+"/budgets", map[string]any{"category_id": outside, "monthly_limit_cents": 900000}).
		expectError(http.StatusConflict, "conflict")
	s.carla.get(s.base + "/budgets").expect(http.StatusOK).decode(&list)
	if updated.Active || list.LimitCents != 0 || list.SpentCents != 0 {
		t.Errorf("un tope apagado no cuenta en los totales: %+v", list)
	}
	s.rosa.post(s.base+"/budgets/"+created.ID+"/activate", nil).expect(http.StatusOK)

	// Un tope de subcategoría muestra su categoría madre; noviembre se pide por parámetro.
	var snacks budgetView
	s.rosa.post(s.base+"/budgets", map[string]any{"category_id": coffee, "monthly_limit_cents": 100000, "alert_at_percent": 50}).
		expect(http.StatusCreated).decode(&snacks)
	if snacks.ParentName != "Comida fuera" || snacks.AlertAtPercent != 50 {
		t.Errorf("el tope de la subcategoría no cuadra: %+v", snacks)
	}
	s.carla.get(s.base + "/budgets?month=2026-11").expect(http.StatusOK).decode(&list)
	november, _ := sumEntries(entries, "2026-11", func(entry synth.HistoryEntry) bool { return entry.Category == "Café y antojos" })
	for _, item := range list.Items {
		if item.ID == snacks.ID && item.SpentCents != november {
			t.Errorf("lo gastado en noviembre en café y antojos debía ser %d: %+v", november, item)
		}
	}
	s.rosa.put(s.base+"/budgets/"+snacks.ID+"x", map[string]any{"monthly_limit_cents": 1}).expectError(http.StatusNotFound, "not_found")
	s.saul.get(s.base+"/budgets").expectError(http.StatusNotFound, "not_found")

	for action, count := range map[string]int{
		"budget.created":     2,
		"budget.updated":     1,
		"budget.deactivated": 1,
		"budget.activated":   1,
	} {
		if got := f.auditCount(action); got != count {
			t.Errorf("la bitácora debía tener %d de %s y tiene %d", count, action, got)
		}
	}
}

// boardView es el tablero principal como lo devuelve la API.
type boardView struct {
	Month           string `json:"month"`
	From            string `json:"from"`
	To              string `json:"to"`
	IncomeCents     int64  `json:"income_cents"`
	ExpenseCents    int64  `json:"expense_cents"`
	DifferenceCents int64  `json:"difference_cents"`
	Previous        struct {
		From         string `json:"from"`
		To           string `json:"to"`
		IncomeCents  int64  `json:"income_cents"`
		ExpenseCents int64  `json:"expense_cents"`
	} `json:"previous"`
	ByCategory []struct {
		Name        string `json:"name"`
		AmountCents int64  `json:"amount_cents"`
	} `json:"by_category"`
	Trend struct {
		Months     []string `json:"months"`
		TotalCents []int64  `json:"total_cents"`
		Series     []struct {
			Name         string  `json:"name"`
			AmountsCents []int64 `json:"amounts_cents"`
		} `json:"series"`
	} `json:"trend"`
	ByPerson  []groupView `json:"by_person"`
	ByAccount []groupView `json:"by_account"`
	Business  struct {
		BusinessExpenseCents int64 `json:"business_expense_cents"`
		PersonalExpenseCents int64 `json:"personal_expense_cents"`
		BusinessIncomeCents  int64 `json:"business_income_cents"`
		PersonalIncomeCents  int64 `json:"personal_income_cents"`
	} `json:"business"`
	Invoiced struct {
		IssuedCount  int `json:"issued_count"`
		PendingCount int `json:"pending_count"`
	} `json:"invoiced"`
}

// groupView es el gasto de una persona o una cuenta en el tablero.
type groupView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	AmountCents int64  `json:"amount_cents"`
	Count       int    `json:"count"`
}

// TestDashboard comprueba el tablero principal (sección 12.5): totales del mes y del anterior,
// evolución de seis meses, gasto por persona y por cuenta, negocio contra personal, y los
// filtros globales de rango, persona, cuenta y negocio.
func TestDashboard(t *testing.T) {
	f := newFixture(t)
	s := f.newHistoryScenario(0)
	entries := synth.History(synth.HistoryOptions{End: f.clock.Now(), Months: 13, Seed: 8})
	of := func(kind string) func(synth.HistoryEntry) bool {
		return func(entry synth.HistoryEntry) bool { return entry.Type == kind }
	}
	s.rosa.capture(s.ledgerScenario, map[string]any{
		"type":         "expense",
		"account_id":   s.oldCard.ID,
		"amount_cents": 45000,
		"date":         "2026-12-13",
		"category_id":  s.category(t, "Regalos"),
		"person_id":    s.rosaPerson,
	})

	var board boardView
	s.carla.get(s.base + "/dashboard").expect(http.StatusOK).decode(&board)
	income, _ := sumEntries(entries, "2026-12", of("income"))
	expense, _ := sumEntries(entries, "2026-12", of("expense"))
	expense += 45000
	if board.Month != "2026-12" || board.From != "2026-12-01" || board.To != "2026-12-31" ||
		board.IncomeCents != income || board.ExpenseCents != expense || board.DifferenceCents != income-expense {
		t.Fatalf("los totales de diciembre no cuadran (ingresos %d, gastos %d): %+v", income, expense, board)
	}
	previousIncome, _ := sumEntries(entries, "2026-11", of("income"))
	previousExpense, _ := sumEntries(entries, "2026-11", of("expense"))
	if board.Previous.From != "2026-11-01" || board.Previous.To != "2026-11-30" ||
		board.Previous.IncomeCents != previousIncome || board.Previous.ExpenseCents != previousExpense {
		t.Errorf("el mes anterior no cuadra: %+v", board.Previous)
	}
	if !slices.Equal(board.Trend.Months, []string{"2026-07", "2026-08", "2026-09", "2026-10", "2026-11", "2026-12"}) ||
		len(board.Trend.Series) != 5 {
		t.Fatalf("la evolución debía tener seis meses y cinco categorías: %+v", board.Trend)
	}
	for index, month := range board.Trend.Months {
		want, _ := sumEntries(entries, month, of("expense"))
		if month == "2026-12" {
			want += 45000
		}
		if board.Trend.TotalCents[index] != want {
			t.Errorf("el gasto de %s en la evolución debía ser %d: %d", month, want, board.Trend.TotalCents[index])
		}
	}
	if len(board.ByPerson) != 2 || board.ByPerson[0].Name != "Sin persona" || board.ByPerson[1].AmountCents != 45000 {
		t.Errorf("el gasto por persona no cuadra: %+v", board.ByPerson)
	}
	card, _ := sumEntries(entries, "2026-12", func(entry synth.HistoryEntry) bool { return entry.Type == "expense" && entry.Account == "card" })
	accounts := map[string]int64{}
	for _, line := range board.ByAccount {
		accounts[line.ID] = line.AmountCents
	}
	if accounts[s.oldCard.ID] != card+45000 || accounts[s.oldDebit.ID] != expense-card-45000 {
		t.Errorf("el gasto por cuenta no cuadra: %+v", board.ByAccount)
	}
	businessExpense, _ := sumEntries(entries, "2026-12", func(entry synth.HistoryEntry) bool { return entry.Type == "expense" && entry.Business })
	businessIncome, _ := sumEntries(entries, "2026-12", func(entry synth.HistoryEntry) bool { return entry.Type == "income" && entry.Business })
	if board.Business.BusinessExpenseCents != businessExpense || board.Business.PersonalExpenseCents != expense-businessExpense ||
		board.Business.BusinessIncomeCents != businessIncome || board.Business.PersonalIncomeCents != income-businessIncome {
		t.Errorf("negocio y personal no cuadran: %+v", board.Business)
	}
	if board.Invoiced.IssuedCount != 0 || board.Invoiced.PendingCount != 0 {
		t.Errorf("sin CFDI no hay nada facturado: %+v", board.Invoiced)
	}

	// Filtros: cuenta, persona, negocio y rango de fechas.
	s.rosa.get(s.base + "/dashboard?account_id=" + s.oldCard.ID).expect(http.StatusOK).decode(&board)
	if board.ExpenseCents != card+45000 || len(board.ByAccount) != 1 {
		t.Errorf("con la cuenta solo cuentan sus gastos: %+v", board)
	}
	s.rosa.get(s.base + "/dashboard?person_id=" + s.rosaPerson).expect(http.StatusOK).decode(&board)
	if board.ExpenseCents != 45000 || board.IncomeCents != 0 || len(board.ByCategory) != 1 || board.ByCategory[0].Name != "Regalos" {
		t.Errorf("con la persona solo cuenta su gasto: %+v", board)
	}
	s.rosa.get(s.base + "/dashboard?scope=business").expect(http.StatusOK).decode(&board)
	if board.ExpenseCents != businessExpense || board.IncomeCents != businessIncome || board.Business.PersonalExpenseCents != 0 {
		t.Errorf("con negocio solo cuenta lo de negocio: %+v", board)
	}
	s.rosa.get(s.base + "/dashboard?from=2026-12-01&to=2026-12-07").expect(http.StatusOK).decode(&board)
	week, _ := sumEntries(entries, "2026-12", func(entry synth.HistoryEntry) bool { return entry.Type == "expense" && entry.Date.Day() <= 7 })
	if board.Month != "" || board.ExpenseCents != week || board.Previous.From != "2026-11-24" || board.Previous.To != "2026-11-30" {
		t.Errorf("el rango de una semana no cuadra (gasto %d): %+v", week, board)
	}
	// Meses completos se comparan con los mismos meses completos de antes, no con los mismos días.
	s.rosa.get(s.base + "/dashboard?from=2026-11-01&to=2026-12-31").expect(http.StatusOK).decode(&board)
	if board.Previous.From != "2026-09-01" || board.Previous.To != "2026-10-31" {
		t.Errorf("noviembre y diciembre se comparan con septiembre y octubre: %+v", board.Previous)
	}
	for _, query := range []string{
		"person_id=" + s.oldCard.ID,
		"account_id=" + s.rosaPerson,
		"scope=todo",
		"from=2026-12-01",
		"from=2026-12-07&to=2026-12-01",
		"from=2025-01-01&to=2026-12-01",
		"month=2026-13",
	} {
		s.rosa.get(s.base+"/dashboard?"+query).expectError(http.StatusBadRequest, "validation_failed")
	}
	s.saul.get(s.base+"/dashboard").expectError(http.StatusNotFound, "not_found")
}

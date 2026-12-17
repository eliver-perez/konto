package httpapi_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/eliver-perez/konto/internal/db"
)

// cardPeriodView es un periodo de tarjeta como lo devuelve la API.
type cardPeriodView struct {
	ID                       string  `json:"id"`
	PeriodStart              string  `json:"period_start"`
	StatementDate            string  `json:"statement_date"`
	DueDate                  string  `json:"due_date"`
	StatementBalanceCents    *int64  `json:"statement_balance_cents"`
	MinimumPaymentCents      *int64  `json:"minimum_payment_cents"`
	MinimumPaymentSource     string  `json:"minimum_payment_source"`
	NoInterestPaymentCents   *int64  `json:"no_interest_payment_cents"`
	NoInterestPaymentSource  string  `json:"no_interest_payment_source"`
	Source                   *string `json:"source"`
	Notes                    string  `json:"notes"`
	Status                   string  `json:"status"`
	ChargesCents             int64   `json:"charges_cents"`
	InstallmentsCents        int64   `json:"installments_cents"`
	DebtAtStatementCents     int64   `json:"debt_at_statement_cents"`
	TargetCents              int64   `json:"target_cents"`
	TargetEstimated          bool    `json:"target_estimated"`
	PaidCents                int64   `json:"paid_cents"`
	PaidBeforeStatementCents int64   `json:"paid_before_statement_cents"`
	RemainingCents           int64   `json:"remaining_cents"`
	DaysToStatement          int     `json:"days_to_statement"`
	DaysToDue                int     `json:"days_to_due"`
}

// installmentView es una mensualidad de un plan de MSI como la devuelve la API.
type installmentView struct {
	ID          string `json:"id"`
	Number      int    `json:"number"`
	Date        string `json:"date"`
	AmountCents int64  `json:"amount_cents"`
	Charged     bool   `json:"charged"`
	Cancelled   bool   `json:"cancelled"`
}

// planView es un plan de MSI como lo devuelve la API.
type planView struct {
	ID             string            `json:"id"`
	AccountID      string            `json:"account_id"`
	PurchaseID     string            `json:"purchase_id"`
	Description    string            `json:"description"`
	PurchaseDate   string            `json:"purchase_date"`
	CategoryName   string            `json:"category_name"`
	TotalCents     int64             `json:"total_cents"`
	Months         int               `json:"months"`
	MonthlyCents   int64             `json:"monthly_cents"`
	Status         string            `json:"status"`
	ChargedCount   int               `json:"charged_count"`
	RemainingCount int               `json:"remaining_count"`
	RemainingCents int64             `json:"remaining_cents"`
	NextDate       *string           `json:"next_date"`
	LastDate       string            `json:"last_date"`
	CanEdit        bool              `json:"can_edit"`
	Installments   []installmentView `json:"installments"`
}

// cardView es una tarjeta con su resumen y, en la pantalla de la tarjeta, sus periodos y planes.
type cardView struct {
	ledgerAccountView
	AvailableCreditCents     *int64           `json:"available_credit_cents"`
	CurrentPeriod            *cardPeriodView  `json:"current_period"`
	PaymentPeriod            *cardPeriodView  `json:"payment_period"`
	InstallmentsMonthlyCents int64            `json:"installments_monthly_cents"`
	Periods                  []cardPeriodView `json:"periods"`
	Plans                    []planView       `json:"plans"`
}

// commitmentsView es la vista de compromisos de MSI como la devuelve la API.
type commitmentsView struct {
	Plans []planView `json:"plans"`
	Cards []struct {
		AccountID    string `json:"account_id"`
		MonthlyCents int64  `json:"monthly_cents"`
		PlansCount   int    `json:"plans_count"`
		EndsOn       string `json:"ends_on"`
	} `json:"cards"`
	Months []struct {
		Month   string `json:"month"`
		Amounts []struct {
			Currency string `json:"currency"`
			Cents    int64  `json:"cents"`
		} `json:"amounts"`
	} `json:"months"`
}

// cardScenario es el escenario de tarjetas: el de movimientos más la tarjeta «Platino», con
// corte el día 5, 20 días para pagar, límite de $50,000 e inicio el 1 de octubre. Con el reloj de
// las pruebas (14 de diciembre) sus periodos son: septiembre 6 a octubre 5 (vencido), octubre 6 a
// noviembre 5 (vencido), noviembre 6 a diciembre 5 (cortado, se paga a más tardar el 25 de
// diciembre) y diciembre 6 a enero 5 (en curso). Carla es Lectora de «Casa».
type cardScenario struct {
	ledgerScenario
	platinum ledgerAccountView
}

// newCardScenario arma el escenario de tarjetas por la API.
func (f *fixture) newCardScenario() cardScenario {
	f.t.Helper()
	s := cardScenario{ledgerScenario: f.newLedgerScenario()}
	s.rosa.setMember(s.casa, s.carlaID, "viewer")
	s.rosa.put(s.base+"/accounts/"+s.debit.ID, map[string]any{
		"name":                  "Nómina",
		"opening_balance_cents": 1000000,
		"opening_date":          "2026-10-01",
	}).expect(http.StatusOK)
	s.rosa.post(s.base+"/accounts", map[string]any{
		"kind":               "credit_card",
		"name":               "Platino",
		"opening_date":       "2026-10-01",
		"credit_limit_cents": 5000000,
		"statement_day":      5,
		"payment_due_rule":   "days_after_statement",
		"payment_due_days":   20,
		"plastics": []map[string]any{
			{"person_id": s.rosaPerson},
		},
	}).expect(http.StatusCreated).decode(&s.platinum)
	return s
}

// card pide la pantalla de una tarjeta.
func (b *browser) card(s cardScenario, accountID string) cardView {
	b.f.t.Helper()
	var card cardView
	b.get(s.base + "/cards/" + accountID).expect(http.StatusOK).decode(&card)
	return card
}

// periodEnding busca en la pantalla de una tarjeta el periodo con ese corte.
func periodEnding(t *testing.T, card cardView, statement string) cardPeriodView {
	t.Helper()
	for _, period := range card.Periods {
		if period.StatementDate == statement {
			return period
		}
	}
	t.Fatalf("no se encontró el periodo con corte %s: %+v", statement, card.Periods)
	return cardPeriodView{}
}

// payCard paga la tarjeta: con una transferencia desde la cuenta de débito si fromDebit, o con un
// abono sin cuenta de origen.
func (b *browser) payCard(s cardScenario, fromDebit bool, date string, cents int64) {
	b.f.t.Helper()
	if fromDebit {
		b.post(s.base+"/transfers", map[string]any{
			"from_account_id": s.debit.ID,
			"to_account_id":   s.platinum.ID,
			"date":            date,
			"amount_cents":    cents,
		}).expect(http.StatusCreated)
		return
	}
	b.post(s.base+"/cards/"+s.platinum.ID+"/credits", map[string]any{
		"date":         date,
		"amount_cents": cents,
	}).expect(http.StatusCreated)
}

// TestCardPeriodsAndPayments comprueba los periodos de una tarjeta, la captura de su estado de
// cuenta, la asociación de pagos (transferencias y abonos) y cada estado calculado: vencido,
// pago parcial, pendiente, pagado sin intereses en dos abonos y en curso (sección 9.2, D-060).
func TestCardPeriodsAndPayments(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	charge := func(date string, cents int64) {
		s.rosa.capture(s.ledgerScenario, map[string]any{
			"type":         "expense",
			"account_id":   s.platinum.ID,
			"amount_cents": cents,
			"date":         date,
		})
	}
	charge("2026-10-03", 50000)
	charge("2026-10-10", 300000)
	charge("2026-11-20", 100000)
	charge("2026-12-10", 40000)

	// Sin datos capturados, la meta se estima con Konto; sin pago ni mínimo, vencido.
	card := s.rosa.card(s, s.platinum.ID)
	if len(card.Periods) != 4 {
		t.Fatalf("debía haber cuatro periodos hasta hoy: %+v", card.Periods)
	}
	first := periodEnding(t, card, "2026-10-05")
	if first.PeriodStart != "2026-09-06" || first.DueDate != "2026-10-25" || first.Status != "overdue" ||
		first.TargetCents != 50000 || !first.TargetEstimated {
		t.Errorf("el primer periodo debía quedar vencido con meta estimada de $500: %+v", first)
	}
	if card.Periods[0].StatementDate != "2027-01-05" || card.Periods[0].Status != "open" ||
		card.Periods[0].ChargesCents != 40000 || card.Periods[0].DaysToStatement != 22 || card.Periods[0].DaysToDue != 42 {
		t.Errorf("el periodo en curso no quedó como se esperaba: %+v", card.Periods[0])
	}

	// El estado de cuenta de octubre: lo captura el Editor; el Lector no puede.
	october := periodEnding(t, card, "2026-11-05")
	statement := map[string]any{
		"statement_balance_cents":   350000,
		"minimum_payment_cents":     35000,
		"no_interest_payment_cents": 350000,
		"interest_charged_cents":    0,
		"notes":                     "Estado de cuenta de octubre",
	}
	s.carla.put(s.base+"/cards/"+s.platinum.ID+"/periods/"+october.ID, statement).expectError(http.StatusForbidden, "forbidden")
	var updated cardPeriodView
	s.luis.put(s.base+"/cards/"+s.platinum.ID+"/periods/"+october.ID, statement).expect(http.StatusOK).decode(&updated)
	if updated.TargetCents != 350000 || updated.TargetEstimated || updated.Status != "overdue" || updated.Notes != "Estado de cuenta de octubre" {
		t.Errorf("el periodo de octubre debía quedar con meta capturada y vencido: %+v", updated)
	}
	if f.auditCount("card_period.updated") != 1 {
		t.Errorf("la captura del estado de cuenta debía quedar en la bitácora")
	}

	// Un pago de al menos el mínimo, después del límite: pago parcial.
	s.rosa.payCard(s, true, "2026-11-10", 100000)
	october = periodEnding(t, s.rosa.card(s, s.platinum.ID), "2026-11-05")
	if october.Status != "partial" || october.PaidCents != 100000 || october.RemainingCents != 250000 {
		t.Errorf("el periodo de octubre debía quedar con pago parcial: %+v", october)
	}

	// Noviembre: un abono antes del corte se muestra aparte y no cuenta para el estado.
	s.rosa.payCard(s, false, "2026-12-01", 20000)
	november := periodEnding(t, s.rosa.card(s, s.platinum.ID), "2026-12-05")
	s.rosa.put(s.base+"/cards/"+s.platinum.ID+"/periods/"+november.ID, map[string]any{
		"minimum_payment_cents":     25000,
		"no_interest_payment_cents": 250000,
	}).expect(http.StatusOK)
	november = periodEnding(t, s.rosa.card(s, s.platinum.ID), "2026-12-05")
	if november.Status != "pending" || november.PaidCents != 0 || november.PaidBeforeStatementCents != 20000 ||
		november.DaysToDue != 11 || november.DebtAtStatementCents != 330000 {
		t.Errorf("el periodo de noviembre debía quedar pendiente: %+v", november)
	}

	// Pagado en dos partes (un abono y una transferencia) que suman el pago para no generar
	// intereses: «Pagado sin intereses».
	s.rosa.payCard(s, false, "2026-12-08", 150000)
	november = periodEnding(t, s.rosa.card(s, s.platinum.ID), "2026-12-05")
	if november.Status != "pending" || november.PaidCents != 150000 {
		t.Errorf("con el primer abono el periodo debía seguir pendiente: %+v", november)
	}
	s.rosa.payCard(s, true, "2026-12-12", 100000)
	card = s.rosa.card(s, s.platinum.ID)
	november = periodEnding(t, card, "2026-12-05")
	if november.Status != "paid" || november.PaidCents != 250000 || november.RemainingCents != 0 {
		t.Errorf("con los dos pagos el periodo debía quedar pagado sin intereses: %+v", november)
	}

	// El resumen: saldo, crédito disponible, periodo en curso y el último cortado.
	if card.BalanceCents != 120000 || card.AvailableCreditCents == nil || *card.AvailableCreditCents != 4880000 {
		t.Errorf("el saldo o el crédito disponible no son los esperados: %d %v", card.BalanceCents, card.AvailableCreditCents)
	}
	if card.CurrentPeriod == nil || card.CurrentPeriod.StatementDate != "2027-01-05" ||
		card.PaymentPeriod == nil || card.PaymentPeriod.Status != "paid" {
		t.Errorf("el resumen de la tarjeta no es el esperado: %+v %+v", card.CurrentPeriod, card.PaymentPeriod)
	}
	var list struct {
		Items []cardView `json:"items"`
	}
	s.carla.get(s.base + "/cards").expect(http.StatusOK).decode(&list)
	if len(list.Items) != 2 || list.Items[1].Name != "Platino" || list.Items[1].PaymentPeriod == nil || list.Items[1].PaymentPeriod.Status != "paid" {
		t.Errorf("la lista de tarjetas debía traer las dos con su estado: %+v", list.Items)
	}

	// Un periodo que no ha cortado no admite datos; los importes se validan.
	s.rosa.put(s.base+"/cards/"+s.platinum.ID+"/periods/"+card.Periods[0].ID, statement).expectError(http.StatusConflict, "conflict")
	failure := s.rosa.put(s.base+"/cards/"+s.platinum.ID+"/periods/"+october.ID, map[string]any{"minimum_payment_cents": -1}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["minimum_payment_cents"] == "" {
		t.Errorf("un mínimo negativo debía rechazarse: %+v", failure.Fields)
	}

	// El abono es un movimiento de la tarjeta, sin transferencia: se borra, pero no se edita.
	page := s.rosa.list(s.ledgerScenario, "account_id="+s.platinum.ID+"&type=transfer")
	var credit transactionView
	for _, item := range page.Items {
		if item.TransferID == nil && item.Date == "2026-12-01" {
			credit = item
		}
	}
	if credit.ID == "" || credit.Type != "card_payment" || credit.Direction != "in" || credit.Description != "Abono a la tarjeta" {
		t.Fatalf("el abono debía aparecer en la lista: %+v", page.Items)
	}
	s.rosa.put(s.base+"/transactions/"+credit.ID, map[string]any{"type": "expense", "account_id": s.platinum.ID, "amount_cents": 1}).
		expectError(http.StatusConflict, "conflict")
	s.luis.remove(s.base+"/transactions/"+credit.ID).expectError(http.StatusForbidden, "forbidden")
	s.rosa.remove(s.base + "/transactions/" + credit.ID).expect(http.StatusOK)

	// Una cuenta que no es tarjeta no tiene pantalla de tarjeta.
	s.rosa.get(s.base+"/cards/"+s.debit.ID).expectError(http.StatusNotFound, "not_found")
}

// TestCardPaymentSources comprueba el origen del pago mínimo y del pago para no generar
// intereses (D-062): sin estado de cuenta los dos son estimados; corregir uno lo pasa a manual y
// deja el otro estimado; cambiar solo las notas no cambia el origen; borrar un monto confirmado
// se rechaza, y ni la base ni un cambio de la tarjeta lo regresan a estimado. El reemplazo por el
// estado de cuenta (origen statement) se prueba con la importación.
func TestCardPaymentSources(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	s.rosa.capture(s.ledgerScenario, map[string]any{
		"type":         "expense",
		"account_id":   s.platinum.ID,
		"amount_cents": 1_234_550,
		"date":         "2026-11-20",
	})
	path := func(period cardPeriodView) string {
		return s.base + "/cards/" + s.platinum.ID + "/periods/" + period.ID
	}

	november := periodEnding(t, s.rosa.card(s, s.platinum.ID), "2026-12-05")
	if november.NoInterestPaymentSource != "estimated" || november.MinimumPaymentSource != "estimated" ||
		november.NoInterestPaymentCents == nil || *november.NoInterestPaymentCents != 1_234_600 ||
		november.MinimumPaymentCents == nil || *november.MinimumPaymentCents != 62_500 || !november.TargetEstimated {
		t.Fatalf("sin estado de cuenta los dos pagos debían estimarse: %+v", november)
	}

	// El usuario corrige el pago para no generar intereses: pasa a manual; el mínimo se sigue
	// estimando, ahora con el monto confirmado.
	var updated cardPeriodView
	s.luis.put(path(november), map[string]any{"no_interest_payment_cents": 1_000_000}).expect(http.StatusOK).decode(&updated)
	if updated.NoInterestPaymentSource != "manual" || *updated.NoInterestPaymentCents != 1_000_000 || updated.TargetEstimated ||
		updated.MinimumPaymentSource != "estimated" || *updated.MinimumPaymentCents != 62_500 {
		t.Errorf("el pago corregido debía quedar manual y el mínimo estimado: %+v", updated)
	}

	// Corregir el mínimo y cambiar solo las notas después: los dos siguen manuales.
	s.luis.put(path(november), map[string]any{
		"no_interest_payment_cents": 1_000_000,
		"minimum_payment_cents":     30_000,
	}).expect(http.StatusOK)
	s.luis.put(path(november), map[string]any{
		"no_interest_payment_cents": 1_000_000,
		"minimum_payment_cents":     30_000,
		"notes":                     "Revisado",
	}).expect(http.StatusOK).decode(&updated)
	if updated.MinimumPaymentSource != "manual" || *updated.MinimumPaymentCents != 30_000 || updated.NoInterestPaymentSource != "manual" {
		t.Errorf("los dos pagos debían seguir manuales: %+v", updated)
	}

	// Borrar un monto confirmado se rechaza: no vuelve a estimarse.
	failure := s.luis.put(path(november), map[string]any{"no_interest_payment_cents": 1_000_000}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["minimum_payment_cents"] == "" {
		t.Errorf("borrar el mínimo confirmado debía rechazarse: %+v", failure.Fields)
	}

	// Ni un gasto nuevo ni un cambio de la tarjeta lo regresan a estimado.
	s.rosa.capture(s.ledgerScenario, map[string]any{
		"type":         "expense",
		"account_id":   s.platinum.ID,
		"amount_cents": 5_000,
		"date":         "2026-11-25",
	})
	s.rosa.put(s.base+"/accounts/"+s.platinum.ID, map[string]any{
		"name":               "Platino oro",
		"opening_date":       "2026-10-01",
		"credit_limit_cents": 5000000,
		"statement_day":      10,
		"payment_due_rule":   "days_after_statement",
		"payment_due_days":   20,
	}).expect(http.StatusOK)
	november = periodEnding(t, s.rosa.card(s, s.platinum.ID), "2026-12-05")
	if november.MinimumPaymentSource != "manual" || *november.MinimumPaymentCents != 30_000 ||
		november.NoInterestPaymentSource != "manual" || *november.NoInterestPaymentCents != 1_000_000 {
		t.Errorf("los pagos confirmados no debían cambiar: %+v", november)
	}

	// La base también lo impide, aunque la aplicación no lo revisara.
	_, err := f.database.Owner.Pool().Exec(context.Background(), `
		UPDATE card_periods
		SET
			minimum_payment_cents = NULL,
			minimum_payment_source = 'estimated'
		WHERE id = $1`, november.ID)
	if db.ErrorCode(err) != "KT010" {
		t.Errorf("la base debía rechazar regresar el mínimo a estimado con KT010: %v", err)
	}
}

// TestInstallmentPlans comprueba los meses sin intereses: el gasto completo en el mes de la
// compra, las mensualidades que no cuentan como gasto ni mueven el saldo, el redondeo, la
// terminación automática, la cancelación, el borrado, el recálculo de periodos y la vista de
// compromisos (sección 9.3, D-060).
func TestInstallmentPlans(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	plans := s.base + "/cards/" + s.platinum.ID + "/installment-plans"
	clothes := s.category(t, "Ropa y cuidado personal")
	create := func(who *browser, body map[string]any) planView {
		t.Helper()
		var plan planView
		who.post(plans, body).expect(http.StatusCreated).decode(&plan)
		return plan
	}

	// $12,000 a 12 MSI: un gasto de $12,000 en diciembre y doce cargos de $1,000 desde el corte
	// del 5 de enero.
	tv := create(s.rosa, map[string]any{
		"date":        "2026-12-08",
		"description": "Pantalla",
		"total_cents": 1200000,
		"months":      12,
		"category_id": clothes,
	})
	if tv.MonthlyCents != 100000 || len(tv.Installments) != 12 || tv.Status != "active" || tv.RemainingCount != 12 ||
		tv.Installments[0].Date != "2027-01-05" || tv.Installments[11].Date != "2027-12-05" || tv.CategoryName != "Ropa y cuidado personal" {
		t.Fatalf("el plan de 12 MSI no quedó como se esperaba: %+v", tv)
	}
	for _, item := range tv.Installments {
		if item.AmountCents != 100000 {
			t.Errorf("cada mensualidad debía ser de $1,000: %+v", item)
		}
	}
	var board struct {
		ExpenseCents int64 `json:"expense_cents"`
	}
	s.rosa.get(s.base + "/dashboard?month=2026-12").expect(http.StatusOK).decode(&board)
	if board.ExpenseCents != 1200000 {
		t.Errorf("el gasto de diciembre debía ser la compra completa: %d", board.ExpenseCents)
	}
	s.rosa.get(s.base + "/dashboard?month=2027-01").expect(http.StatusOK).decode(&board)
	if board.ExpenseCents != 0 {
		t.Errorf("las mensualidades no debían contar como gasto: %d", board.ExpenseCents)
	}
	page := s.rosa.list(s.ledgerScenario, "account_id="+s.platinum.ID)
	if len(page.Items) != 1 || page.Items[0].ID != tv.PurchaseID {
		t.Errorf("la lista de movimientos debía mostrar solo la compra: %+v", page.Items)
	}
	card := s.rosa.card(s, s.platinum.ID)
	if card.BalanceCents != 1200000 || *card.AvailableCreditCents != 3800000 ||
		card.CurrentPeriod.ChargesCents != 1200000 || card.CurrentPeriod.InstallmentsCents != 100000 {
		t.Errorf("la deuda debía ser la compra completa, sin sumar mensualidades: %+v", card.CurrentPeriod)
	}

	// Redondeo: la última mensualidad absorbe la diferencia. Uno de octubre a 3 meses sigue
	// activo; otro a 2 meses ya terminó.
	rounded := create(s.rosa, map[string]any{"date": "2026-10-10", "total_cents": 100000, "months": 3})
	finished := create(s.rosa, map[string]any{"date": "2026-10-10", "total_cents": 60000, "months": 2})
	if rounded.Installments[0].AmountCents != 33333 || rounded.Installments[2].AmountCents != 33334 ||
		rounded.Status != "active" || rounded.ChargedCount != 2 || rounded.RemainingCents != 33334 {
		t.Errorf("el plan a 3 meses no quedó como se esperaba: %+v", rounded)
	}
	if finished.Status != "finished" || finished.NextDate != nil || finished.LastDate != "2026-12-05" {
		t.Errorf("el plan a 2 meses debía estar terminado: %+v", finished)
	}

	// La meta estimada de noviembre descuenta las mensualidades que aún no se cargan y se
	// redondea hacia arriba al peso (D-062).
	november := periodEnding(t, s.rosa.card(s, s.platinum.ID), "2026-12-05")
	if november.DebtAtStatementCents != 160000 || november.TargetCents != 126700 || !november.TargetEstimated {
		t.Errorf("la meta estimada de noviembre no es la esperada: %+v", november)
	}

	// La primera mensualidad en el corte siguiente al de la compra.
	later := create(s.luis, map[string]any{"date": "2026-12-08", "total_cents": 30000, "months": 2, "first_statement_offset": 1})
	if later.Installments[0].Date != "2027-02-05" || later.Installments[1].Date != "2027-03-05" {
		t.Errorf("el plan debía empezar en el corte de febrero: %+v", later.Installments)
	}

	// Compromisos: la siguiente mensualidad de cada plan vigente y cómo baja mes a mes.
	var commitments commitmentsView
	s.carla.get(s.base + "/installment-commitments").expect(http.StatusOK).decode(&commitments)
	if len(commitments.Plans) != 3 || len(commitments.Cards) != 1 || commitments.Cards[0].MonthlyCents != 148334 ||
		commitments.Cards[0].EndsOn != "2027-12-05" {
		t.Errorf("los compromisos por tarjeta no son los esperados: %+v", commitments)
	}
	wantMonths := map[string]int64{"2027-01": 133334, "2027-02": 115000, "2027-03": 115000, "2027-04": 100000, "2027-12": 100000}
	for _, month := range commitments.Months {
		if want, ok := wantMonths[month.Month]; ok && (len(month.Amounts) != 1 || month.Amounts[0].Cents != want) {
			t.Errorf("el compromiso de %s debía ser %d: %+v", month.Month, want, month.Amounts)
		}
	}
	if len(commitments.Months) != 12 {
		t.Errorf("debía haber compromisos de enero a diciembre de 2027: %+v", commitments.Months)
	}

	// La compra solo cambia en lo que no toca su calendario; ni ella ni sus mensualidades se
	// borran sueltas.
	purchase := map[string]any{
		"type":         "expense",
		"account_id":   s.platinum.ID,
		"date":         "2026-12-08",
		"amount_cents": 1200000,
		"description":  "Pantalla 55 pulgadas",
		"category_id":  clothes,
	}
	s.rosa.put(s.base+"/transactions/"+tv.PurchaseID, purchase).expect(http.StatusOK)
	purchase["amount_cents"] = 1100000
	failure := s.rosa.put(s.base+"/transactions/"+tv.PurchaseID, purchase).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["amount_cents"] == "" {
		t.Errorf("el importe de una compra a MSI no debía cambiar: %+v", failure.Fields)
	}
	s.rosa.remove(s.base+"/transactions/"+tv.PurchaseID).expectError(http.StatusConflict, "conflict")
	s.rosa.remove(s.base+"/transactions/"+tv.Installments[0].ID).expectError(http.StatusConflict, "conflict")
	s.rosa.put(s.base+"/transactions/"+tv.Installments[0].ID, purchase).expectError(http.StatusConflict, "conflict")

	// Cambiar el día de corte recalcula los periodos que no han cortado y mueve sus mensualidades.
	s.rosa.put(s.base+"/accounts/"+s.platinum.ID, map[string]any{
		"name":               "Platino",
		"opening_date":       "2026-10-01",
		"credit_limit_cents": 5000000,
		"statement_day":      10,
		"payment_due_rule":   "days_after_statement",
		"payment_due_days":   20,
	}).expect(http.StatusOK)
	card = s.rosa.card(s, s.platinum.ID)
	var moved planView
	for _, plan := range card.Plans {
		if plan.ID == tv.ID {
			moved = plan
		}
	}
	if moved.Description != "Pantalla 55 pulgadas" || moved.Installments[0].Date != "2027-01-10" || moved.Installments[11].Date != "2027-12-10" {
		t.Errorf("las mensualidades debían moverse al corte nuevo: %+v", moved)
	}
	if card.CurrentPeriod.PeriodStart != "2026-12-06" || card.CurrentPeriod.StatementDate != "2027-01-10" {
		t.Errorf("el periodo en curso debía ir del 6 de diciembre al 10 de enero: %+v", card.CurrentPeriod)
	}
	periodEnding(t, card, "2026-12-05")

	// Cancelar: las mensualidades por cargar se borran y la compra se queda.
	s.carla.post(s.base+"/installment-plans/"+rounded.ID+"/cancel", nil).expectError(http.StatusForbidden, "forbidden")
	var cancelled planView
	s.rosa.post(s.base+"/installment-plans/"+rounded.ID+"/cancel", nil).expect(http.StatusOK).decode(&cancelled)
	if cancelled.Status != "cancelled" || cancelled.RemainingCount != 0 || cancelled.ChargedCount != 2 || !cancelled.Installments[2].Cancelled {
		t.Errorf("el plan cancelado no quedó como se esperaba: %+v", cancelled)
	}
	s.rosa.post(s.base+"/installment-plans/"+finished.ID+"/cancel", nil).expectError(http.StatusConflict, "conflict")
	s.rosa.get(s.base + "/dashboard?month=2026-10").expect(http.StatusOK).decode(&board)
	if board.ExpenseCents != 160000 {
		t.Errorf("las compras de octubre debían seguir contando como gasto: %d", board.ExpenseCents)
	}

	// Borrar un plan borra su compra. El Editor borra los suyos, no los del Titular.
	s.luis.remove(s.base+"/installment-plans/"+tv.ID).expectError(http.StatusForbidden, "forbidden")
	s.luis.remove(s.base + "/installment-plans/" + later.ID).expect(http.StatusNoContent)
	s.rosa.remove(s.base + "/installment-plans/" + tv.ID).expect(http.StatusNoContent)
	s.rosa.get(s.base + "/dashboard?month=2026-12").expect(http.StatusOK).decode(&board)
	if board.ExpenseCents != 0 {
		t.Errorf("sin los planes, diciembre no debía tener gasto: %d", board.ExpenseCents)
	}
	if got := s.rosa.card(s, s.platinum.ID).BalanceCents; got != 160000 {
		t.Errorf("la deuda debía quedar con las compras de octubre: %d", got)
	}
	for _, action := range []string{"installment_plan.created", "installment_plan.cancelled", "installment_plan.deleted"} {
		if f.auditCount(action) == 0 {
			t.Errorf("faltó %s en la bitácora", action)
		}
	}

	// Validaciones: meses, total, primer corte, fecha antes del inicio, Lector y otra cuenta.
	failure = s.rosa.post(plans, map[string]any{"total_cents": 1, "months": 1, "first_statement_offset": 3, "date": "2026-09-01"}).
		expectError(http.StatusBadRequest, "validation_failed")
	for _, field := range []string{"months", "first_statement_offset", "date"} {
		if failure.Fields[field] == "" {
			t.Errorf("faltó el problema de %s: %+v", field, failure.Fields)
		}
	}
	failure = s.rosa.post(plans, map[string]any{"total_cents": 5, "months": 6}).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["total_cents"] == "" {
		t.Errorf("un total menor que los meses debía rechazarse: %+v", failure.Fields)
	}
	s.carla.post(plans, map[string]any{"total_cents": 60000, "months": 6}).expectError(http.StatusForbidden, "forbidden")
	failure = s.rosa.post(s.base+"/cards/"+s.debit.ID+"/installment-plans", map[string]any{"total_cents": 60000, "months": 6}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["account_id"] == "" {
		t.Errorf("una cuenta de débito no admite MSI: %+v", failure.Fields)
	}
}

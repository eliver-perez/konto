package httpapi_test

import (
	"net/http"
	"sync"
	"testing"
	"time"
)

// balanceCheckView es una verificación de saldo como la devuelve la API.
type balanceCheckView struct {
	ID                      string  `json:"id"`
	AccountID               string  `json:"account_id"`
	CheckDate               string  `json:"check_date"`
	RealBalanceCents        int64   `json:"real_balance_cents"`
	ComputedBalanceCents    int64   `json:"computed_balance_cents"`
	DifferenceCents         int64   `json:"difference_cents"`
	AdjustmentTransactionID *string `json:"adjustment_transaction_id"`
	CreatedByName           string  `json:"created_by_name"`
}

// dashboardView es el tablero provisional de un mes.
type dashboardView struct {
	Month           string `json:"month"`
	Currency        string `json:"currency"`
	IncomeCents     int64  `json:"income_cents"`
	ExpenseCents    int64  `json:"expense_cents"`
	DifferenceCents int64  `json:"difference_cents"`
	UnrecordedCents int64  `json:"unrecorded_cents"`
	ByCategory      []struct {
		CategoryID  string `json:"category_id"`
		Name        string `json:"name"`
		AmountCents int64  `json:"amount_cents"`
		Count       int    `json:"count"`
	} `json:"by_category"`
	Unconverted int `json:"unconverted"`
}

// balances devuelve el saldo calculado a hoy de cada cuenta del escenario, por nombre.
func (b *browser) balances(s ledgerScenario) map[string]int64 {
	b.f.t.Helper()
	result := map[string]int64{}
	for _, account := range b.accounts(s.casa) {
		result[account.Name] = account.BalanceCents
	}
	return result
}

// dashboard pide el tablero provisional de un mes.
func (b *browser) dashboard(s ledgerScenario, month string) dashboardView {
	b.f.t.Helper()
	var board dashboardView
	b.get(s.base + "/dashboard?month=" + month).expect(http.StatusOK).decode(&board)
	return board
}

// topCategory devuelve el nombre de la categoría principal de una categoría del escenario: la
// suya si es principal o la de su madre si es subcategoría.
func (s ledgerScenario) topCategory(t *testing.T, name string) string {
	t.Helper()
	category := categoryNamed(t, s.categories, name)
	if category.ParentID == nil {
		return category.Name
	}
	for _, parent := range s.categories {
		if parent.ID == *category.ParentID {
			return parent.Name
		}
	}
	t.Fatalf("no se encontró la madre de %s", name)
	return ""
}

// TestBalancesAndDashboard comprueba los saldos calculados de efectivo, débito y tarjeta con
// gastos, un ingreso, un retiro de efectivo y un pago de tarjeta, y que el tablero no cuenta las
// transferencias como gasto (criterio de aceptación de la etapa 3).
func TestBalancesAndDashboard(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	usd := "USD"

	s.rosa.capture(s, map[string]any{"type": "income", "account_id": s.debit.ID, "amount_cents": 1500000, "date": "2026-12-01", "category_id": s.category(t, "Sueldo u honorarios")})
	s.rosa.post(s.base+"/transfers", map[string]any{"from_account_id": s.debit.ID, "to_account_id": s.cash.ID, "amount_cents": 300000, "date": "2026-12-02"}).
		expect(http.StatusCreated)
	s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 24550, "date": "2026-12-03", "category_id": s.category(t, "Gasolina")})
	s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 5000, "date": "2026-11-20", "category_id": s.category(t, "Gasolina")})
	s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 1000, "date": "2026-12-20", "category_id": s.category(t, "Gasolina")})
	gone := s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 777, "date": "2026-12-04"})
	s.rosa.remove(s.base + "/transactions/" + gone.ID).expect(http.StatusOK)
	s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.card.ID, "amount_cents": 120000, "date": "2026-12-05", "category_id": s.category(t, "Supermercado")})
	abroad := s.rosa.capture(s, map[string]any{
		"type":                  "expense",
		"account_id":            s.card.ID,
		"amount_cents":          87500,
		"currency":              usd,
		"original_amount_cents": 5000,
		"date":                  "2026-12-06",
		"description":           "AMAZON US",
		"category_id":           s.category(t, "Supermercado"),
	})
	if abroad.OriginalCurrency == nil || *abroad.OriginalCurrency != usd || abroad.ExchangeRate == nil || *abroad.ExchangeRate != "17.500000" {
		t.Errorf("la compra en dólares debía guardar ambos importes y el tipo de cambio: %+v", abroad)
	}
	s.rosa.capture(s, map[string]any{"type": "refund", "account_id": s.card.ID, "amount_cents": 20000, "date": "2026-12-07", "category_id": s.category(t, "Supermercado")})
	var payment transferView
	s.rosa.post(s.base+"/transfers", map[string]any{"from_account_id": s.debit.ID, "to_account_id": s.card.ID, "amount_cents": 100000, "date": "2026-12-10"}).
		expect(http.StatusCreated).decode(&payment)
	if payment.Kind != "card_payment" {
		t.Errorf("el pago debía quedar como pago de tarjeta: %+v", payment)
	}
	s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.debit.ID, "amount_cents": 30000, "date": "2026-12-11", "category_id": s.category(t, "Suscripciones")})

	// Saldos a hoy (14 de diciembre): el gasto del 20 todavía no cuenta y el borrado no cuenta.
	want := map[string]int64{
		"Efectivo": 300000 - 24550 - 5000,
		"Nómina":   1000000 + 1500000 - 300000 - 100000 - 30000,
		"Oro":      120000 + 87500 - 20000 - 100000,
	}
	balances := s.luis.balances(s)
	for name, cents := range want {
		if balances[name] != cents {
			t.Errorf("saldo de %s: se esperaba %d y fue %d", name, cents, balances[name])
		}
	}
	var balance struct {
		Date         string `json:"date"`
		BalanceCents int64  `json:"balance_cents"`
	}
	s.luis.get(s.base + "/accounts/" + s.debit.ID + "/balance?date=2026-12-05").expect(http.StatusOK).decode(&balance)
	if balance.Date != "2026-12-05" || balance.BalanceCents != 2200000 {
		t.Errorf("el saldo de Nómina al 5 de diciembre debía ser 2200000: %+v", balance)
	}
	for _, date := range []string{"2026-10-31", "2026-12-15", "ayer"} {
		failure := s.rosa.get(s.base+"/accounts/"+s.debit.ID+"/balance?date="+date).expectError(http.StatusBadRequest, "validation_failed")
		if failure.Fields["date"] == "" {
			t.Errorf("%s: debía rechazarse en date: %+v", date, failure.Fields)
		}
	}

	// Tablero de diciembre: las transferencias y el pago de tarjeta no son gasto ni ingreso.
	board := s.luis.dashboard(s, "2026-12")
	expense := int64(24550 + 1000 + 120000 + 87500 - 20000 + 30000)
	if board.Month != "2026-12" || board.Currency != "MXN" || board.IncomeCents != 1500000 || board.ExpenseCents != expense ||
		board.DifferenceCents != 1500000-expense || board.UnrecordedCents != 0 || board.Unconverted != 0 {
		t.Errorf("el tablero de diciembre no quedó como se esperaba: %+v", board)
	}
	wantByCategory := map[string]int64{}
	wantByCategory[s.topCategory(t, "Gasolina")] += 24550 + 1000
	wantByCategory[s.topCategory(t, "Supermercado")] += 120000 + 87500 - 20000
	wantByCategory[s.topCategory(t, "Suscripciones")] += 30000
	if len(board.ByCategory) != len(wantByCategory) {
		t.Errorf("el gasto por categoría debía tener %d líneas: %+v", len(wantByCategory), board.ByCategory)
	}
	for index, line := range board.ByCategory {
		if wantByCategory[line.Name] != line.AmountCents {
			t.Errorf("gasto en %s: se esperaba %d y fue %d", line.Name, wantByCategory[line.Name], line.AmountCents)
		}
		if index > 0 && board.ByCategory[index-1].AmountCents < line.AmountCents {
			t.Errorf("el gasto por categoría debía ir de mayor a menor: %+v", board.ByCategory)
		}
	}
	november := s.rosa.dashboard(s, "2026-11")
	if november.IncomeCents != 0 || november.ExpenseCents != 5000 || november.DifferenceCents != -5000 {
		t.Errorf("el tablero de noviembre no quedó como se esperaba: %+v", november)
	}
	var current dashboardView
	s.rosa.get(s.base + "/dashboard").expect(http.StatusOK).decode(&current)
	if current.Month != "2026-12" {
		t.Errorf("el tablero por omisión debía ser el de diciembre: %s", current.Month)
	}
	s.rosa.get(s.base+"/dashboard?month=2026-13").expectError(http.StatusBadRequest, "validation_failed")
	s.saul.get(s.base+"/dashboard").expectError(http.StatusNotFound, "not_found")
}

// TestBalanceChecks comprueba la verificación de saldo: la diferencia, el ajuste «Sin
// registrar» en efectivo y en tarjeta, la verificación sin ajuste, los permisos y la historia.
func TestBalanceChecks(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	s.rosa.post(s.base+"/transfers", map[string]any{"from_account_id": s.debit.ID, "to_account_id": s.cash.ID, "amount_cents": 300000, "date": "2026-12-02"}).
		expect(http.StatusCreated)
	s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 29550, "date": "2026-12-03"})
	s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.card.ID, "amount_cents": 87500, "date": "2026-12-05"})

	// Luis (Editor) trae menos efectivo del que dice Konto: el ajuste sale en «Sin registrar».
	var cashCheck balanceCheckView
	s.luis.post(s.base+"/accounts/"+s.cash.ID+"/balance-checks", map[string]any{"real_balance_cents": 260450, "adjust": true}).
		expect(http.StatusCreated).decode(&cashCheck)
	if cashCheck.CheckDate != "2026-12-14" || cashCheck.ComputedBalanceCents != 270450 || cashCheck.DifferenceCents != -10000 ||
		cashCheck.AdjustmentTransactionID == nil || cashCheck.CreatedByName != "Luis Robles" {
		t.Fatalf("la verificación del efectivo no quedó como se esperaba: %+v", cashCheck)
	}
	var adjustment transactionView
	s.luis.get(s.base + "/transactions/" + *cashCheck.AdjustmentTransactionID).expect(http.StatusOK).decode(&adjustment)
	if adjustment.Type != "adjustment" || adjustment.Direction != "out" || adjustment.AmountCents != 10000 ||
		adjustment.CategoryName != "Sin registrar" || adjustment.Source != "adjustment" || adjustment.PersonID != nil {
		t.Errorf("el ajuste no quedó como se esperaba: %+v", adjustment)
	}
	if got := s.rosa.balances(s)["Efectivo"]; got != 260450 {
		t.Errorf("el efectivo debía quedar en 260450 después del ajuste: %d", got)
	}
	board := s.rosa.dashboard(s, "2026-12")
	if board.UnrecordedCents != 10000 || board.ExpenseCents != 29550+87500 {
		t.Errorf("el ajuste debía ir aparte en el tablero: %+v", board)
	}

	// En la tarjeta, una deuda real mayor es un cargo sin registrar; borrar el ajuste lo deshace.
	var cardCheck balanceCheckView
	s.rosa.post(s.base+"/accounts/"+s.card.ID+"/balance-checks", map[string]any{"check_date": "2026-12-10", "real_balance_cents": 90000, "adjust": true}).
		expect(http.StatusCreated).decode(&cardCheck)
	if cardCheck.DifferenceCents != 2500 || cardCheck.AdjustmentTransactionID == nil {
		t.Fatalf("la verificación de la tarjeta no quedó como se esperaba: %+v", cardCheck)
	}
	s.rosa.get(s.base + "/transactions/" + *cardCheck.AdjustmentTransactionID).expect(http.StatusOK).decode(&adjustment)
	if adjustment.Direction != "out" || adjustment.Date != "2026-12-10" || adjustment.AmountCents != 2500 {
		t.Errorf("el ajuste de la tarjeta debía ser un cargo de 2500 el 10 de diciembre: %+v", adjustment)
	}
	if got := s.rosa.balances(s)["Oro"]; got != 90000 {
		t.Errorf("la deuda de la tarjeta debía quedar en 90000: %d", got)
	}
	s.rosa.put(s.base+"/transactions/"+adjustment.ID, map[string]any{"type": "expense", "account_id": s.card.ID, "amount_cents": 1}).
		expectError(http.StatusConflict, "conflict")
	s.rosa.remove(s.base + "/transactions/" + adjustment.ID).expect(http.StatusOK)
	if got := s.rosa.balances(s)["Oro"]; got != 87500 {
		t.Errorf("sin el ajuste, la deuda debía volver a 87500: %d", got)
	}

	// Sin ajuste, o sin diferencia, solo queda el registro.
	var plain balanceCheckView
	s.rosa.post(s.base+"/accounts/"+s.debit.ID+"/balance-checks", map[string]any{"real_balance_cents": 650000}).
		expect(http.StatusCreated).decode(&plain)
	if plain.DifferenceCents != -50000 || plain.AdjustmentTransactionID != nil {
		t.Errorf("sin ajuste no debía crearse movimiento: %+v", plain)
	}
	s.rosa.post(s.base+"/accounts/"+s.debit.ID+"/balance-checks", map[string]any{"real_balance_cents": 700000, "adjust": true}).
		expect(http.StatusCreated).decode(&plain)
	if plain.DifferenceCents != 0 || plain.AdjustmentTransactionID != nil {
		t.Errorf("sin diferencia no debía crearse movimiento: %+v", plain)
	}
	if got := s.rosa.balances(s)["Nómina"]; got != 700000 {
		t.Errorf("Nómina no debía cambiar: %d", got)
	}

	// Historia, de la más reciente a la más antigua; la ve cualquier miembro.
	var history struct {
		Items []balanceCheckView `json:"items"`
	}
	s.luis.get(s.base + "/accounts/" + s.debit.ID + "/balance-checks").expect(http.StatusOK).decode(&history)
	if len(history.Items) != 2 || history.Items[0].DifferenceCents != 0 {
		t.Errorf("la historia de Nómina no quedó como se esperaba: %+v", history.Items)
	}

	// Validaciones y permisos.
	cases := map[string]struct {
		body  map[string]any
		field string
	}{
		"antes de abrir": {map[string]any{"check_date": "2026-10-31", "real_balance_cents": 0}, "check_date"},
		"mañana":         {map[string]any{"check_date": "2026-12-15", "real_balance_cents": 0}, "check_date"},
		"fecha inválida": {map[string]any{"check_date": "14/12/2026", "real_balance_cents": 0}, "check_date"},
	}
	for name, test := range cases {
		failure := s.rosa.post(s.base+"/accounts/"+s.cash.ID+"/balance-checks", test.body).expectError(http.StatusBadRequest, "validation_failed")
		if failure.Fields[test.field] == "" {
			t.Errorf("%s: debía rechazarse en %s: %+v", name, test.field, failure.Fields)
		}
	}
	negocio := "/api/v1/spaces/" + s.negocio.ID
	negocioCash := s.carla.accounts(s.negocio)[0]
	s.luis.post(negocio+"/accounts/"+negocioCash.ID+"/balance-checks", map[string]any{"real_balance_cents": 0}).
		expectError(http.StatusForbidden, "forbidden")
	s.luis.get(negocio + "/accounts/" + negocioCash.ID + "/balance-checks").expect(http.StatusOK)
	s.saul.post(s.base+"/accounts/"+s.cash.ID+"/balance-checks", map[string]any{"real_balance_cents": 0}).
		expectError(http.StatusNotFound, "not_found")
	var old ledgerAccountView
	s.rosa.post(s.base+"/accounts", map[string]any{"kind": "debit", "name": "Vieja", "opening_date": "2026-11-01"}).
		expect(http.StatusCreated).decode(&old)
	s.rosa.post(s.base+"/accounts/"+old.ID+"/archive", nil).expect(http.StatusOK)
	s.rosa.post(s.base+"/accounts/"+old.ID+"/balance-checks", map[string]any{"real_balance_cents": 0}).
		expectError(http.StatusConflict, "conflict")
}

// waitForLockWaiters espera a que haya want conexiones de la base de la prueba detenidas
// esperando un candado (de fila, de transacción o consultivo). Falla si no ocurre en 10 segundos.
func (f *fixture) waitForLockWaiters(want int) {
	f.t.Helper()
	const query = `
		SELECT count(DISTINCT l.pid)
		FROM pg_locks l
		JOIN pg_stat_activity a
			ON a.pid = l.pid
		WHERE NOT l.granted
		  AND a.datname = current_database()`
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := f.count(query)
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("debían quedar %d conexiones esperando un candado y hay %d", want, got)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestConcurrentBalanceChecksAdjustOnce comprueba que dos verificaciones con ajuste de la misma
// cuenta al mismo tiempo (un doble clic, un reintento) no crean dos ajustes: la segunda ve el
// saldo ya ajustado y solo deja su registro (D-045, paso 2 del prompt de la etapa 4).
//
// Para que la carrera ocurra siempre, la prueba retiene la fila de la cuenta con FOR UPDATE.
// Cada verificación calcula el saldo y se detiene al insertar su ajuste, porque la llave foránea
// del movimiento necesita leer esa fila. Sin el candado consultivo de CheckBalance las dos
// calculan el mismo saldo sin ajustar y las dos se quedan ahí; al soltar la fila, las dos
// insertan su ajuste. Con el candado, la segunda espera en él y calcula después de que la
// primera termina. En los dos casos hay dos conexiones esperando antes de soltar.
func TestConcurrentBalanceChecksAdjustOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	s.rosa.post(s.base+"/transfers", map[string]any{"from_account_id": s.debit.ID, "to_account_id": s.cash.ID, "amount_cents": 300000, "date": "2026-12-02"}).
		expect(http.StatusCreated)

	hold, err := f.database.Owner.Pool().Begin(f.ctx)
	if err != nil {
		t.Fatalf("no se pudo abrir la transacción que retiene la cuenta: %v", err)
	}
	defer func() {
		_ = hold.Rollback(f.ctx)
	}()
	const lockAccount = `
		SELECT id
		FROM accounts
		WHERE id = $1
		FOR UPDATE`
	if _, err := hold.Exec(f.ctx, lockAccount, s.cash.ID); err != nil {
		t.Fatalf("no se pudo retener la cuenta: %v", err)
	}

	// Titular y Editor verifican a la vez; cada uno con su navegador, que no se comparten.
	checks := make([]balanceCheckView, 2)
	var wait sync.WaitGroup
	for index, who := range []*browser{s.rosa, s.luis} {
		wait.Add(1)
		go func() {
			defer wait.Done()
			answer := who.post(s.base+"/accounts/"+s.cash.ID+"/balance-checks", map[string]any{"real_balance_cents": 290000, "adjust": true})
			if answer.status != http.StatusCreated {
				t.Errorf("la verificación %d respondió %d: %s", index, answer.status, answer.body)
				return
			}
			answer.decode(&checks[index])
		}()
	}
	f.waitForLockWaiters(2)
	if err := hold.Rollback(f.ctx); err != nil {
		t.Fatalf("no se pudo soltar la cuenta: %v", err)
	}
	wait.Wait()

	adjusted := 0
	for _, check := range checks {
		if check.AdjustmentTransactionID != nil {
			adjusted++
		}
	}
	if adjusted != 1 {
		t.Errorf("debía crearse un solo ajuste: %+v", checks)
	}
	if got := s.rosa.balances(s)["Efectivo"]; got != 290000 {
		t.Errorf("el efectivo debía quedar en 290000: %d", got)
	}
	if board := s.rosa.dashboard(s, "2026-12"); board.UnrecordedCents != 10000 {
		t.Errorf("«Sin registrar» debía ser 10000: %+v", board)
	}
}

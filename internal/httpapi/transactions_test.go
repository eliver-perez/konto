package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// transactionView es un movimiento como lo devuelve la API.
type transactionView struct {
	ID                     string     `json:"id"`
	AccountID              string     `json:"account_id"`
	AccountName            string     `json:"account_name"`
	Date                   string     `json:"date"`
	Description            string     `json:"description"`
	MerchantKey            string     `json:"merchant_key"`
	Notes                  string     `json:"notes"`
	Direction              string     `json:"direction"`
	AmountCents            int64      `json:"amount_cents"`
	OriginalCurrency       *string    `json:"original_currency"`
	OriginalAmountCents    *int64     `json:"original_amount_cents"`
	ExchangeRate           *string    `json:"exchange_rate"`
	Type                   string     `json:"type"`
	CategoryID             *string    `json:"category_id"`
	CategoryName           string     `json:"category_name"`
	PersonID               *string    `json:"person_id"`
	PersonName             string     `json:"person_name"`
	PlasticID              *string    `json:"plastic_id"`
	IsBusiness             bool       `json:"is_business"`
	Source                 string     `json:"source"`
	Status                 string     `json:"status"`
	TransferID             *string    `json:"transfer_id"`
	TransferKind           string     `json:"transfer_kind"`
	CounterpartAccountName string     `json:"counterpart_account_name"`
	CreatedBy              string     `json:"created_by"`
	CreatedByName          string     `json:"created_by_name"`
	DeletedAt              *time.Time `json:"deleted_at"`
	CanEdit                bool       `json:"can_edit"`
}

// transactionDetailView es un movimiento con su historia.
type transactionDetailView struct {
	transactionView
	History []struct {
		Action    string          `json:"action"`
		ActorName string          `json:"actor_name"`
		Before    json.RawMessage `json:"before"`
		After     json.RawMessage `json:"after"`
	} `json:"history"`
}

// transactionPageView es una página de movimientos.
type transactionPageView struct {
	Items      []transactionView `json:"items"`
	NextCursor string            `json:"next_cursor"`
}

// ledgerScenario es el escenario de las pruebas de movimientos: la familia de las pruebas de
// espacios con una cuenta de débito, la de efectivo desde noviembre y una tarjeta con el
// plástico titular de Rosa y uno adicional de Luis, todo en «Casa».
type ledgerScenario struct {
	family
	base                   string
	rosaPerson, luisPerson string
	cash, debit, card      ledgerAccountView
	categories             []categoryView
}

// newLedgerScenario arma el escenario de movimientos por la API.
func (f *fixture) newLedgerScenario() ledgerScenario {
	f.t.Helper()
	s := ledgerScenario{family: f.newFamily()}
	s.base = "/api/v1/spaces/" + s.casa.ID
	s.rosaPerson = s.rosa.personOf(s.casa, s.rosaID)
	s.luisPerson = s.rosa.personOf(s.casa, s.luisID)
	s.cash = s.rosa.accounts(s.casa)[0]
	s.rosa.put(s.base+"/accounts/"+s.cash.ID, map[string]any{"name": "Efectivo", "opening_date": "2026-11-01"}).
		expect(http.StatusOK).decode(&s.cash)
	s.rosa.post(s.base+"/accounts", map[string]any{
		"kind":                  "debit",
		"name":                  "Nómina",
		"opening_balance_cents": 1000000,
		"opening_date":          "2026-11-01",
	}).expect(http.StatusCreated).decode(&s.debit)
	s.rosa.post(s.base+"/accounts", map[string]any{
		"kind":             "credit_card",
		"name":             "Oro",
		"opening_date":     "2026-11-01",
		"statement_day":    20,
		"payment_due_rule": "fixed_day",
		"payment_due_day":  10,
		"plastics": []map[string]any{
			{"person_id": s.rosaPerson},
			{"person_id": s.luisPerson, "is_additional": true},
		},
	}).expect(http.StatusCreated).decode(&s.card)
	s.categories = s.rosa.categories(s.casa)
	return s
}

// category devuelve el identificador de una categoría del escenario por su nombre.
func (s ledgerScenario) category(t *testing.T, name string) string {
	t.Helper()
	return categoryNamed(t, s.categories, name).ID
}

// capture captura un movimiento y lo devuelve.
func (b *browser) capture(s ledgerScenario, body map[string]any) transactionView {
	b.f.t.Helper()
	var item transactionView
	b.post(s.base+"/transactions", body).expect(http.StatusCreated).decode(&item)
	return item
}

// list pide una página de movimientos con los filtros dados.
func (b *browser) list(s ledgerScenario, filters string) transactionPageView {
	b.f.t.Helper()
	var page transactionPageView
	b.get(s.base + "/transactions?" + filters).expect(http.StatusOK).decode(&page)
	return page
}

// TestTransactionCapture comprueba la captura completa: valores por omisión, tipos y
// categorías, monedas, fechas, plásticos y comercio normalizado.
func TestTransactionCapture(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	gasoline := s.category(t, "Gasolina")

	// Un gasto con lo mínimo: la persona es la de quien captura y la fecha, hoy.
	expense := s.rosa.capture(s, map[string]any{
		"type":         "expense",
		"account_id":   s.cash.ID,
		"amount_cents": 24550,
		"description":  "  OXXO GASOLINERA 1234 MTY ",
		"category_id":  gasoline,
	})
	if expense.Date != "2026-12-14" || expense.Direction != "out" || expense.Status != "confirmed" || expense.Source != "manual" {
		t.Fatalf("el gasto no quedó como se esperaba: %+v", expense)
	}
	if expense.PersonID == nil || *expense.PersonID != s.rosaPerson || expense.CategoryName != "Gasolina" || !expense.CanEdit {
		t.Errorf("el gasto debía quedar con la persona de Rosa y su categoría: %+v", expense)
	}
	if expense.Description != "OXXO GASOLINERA 1234 MTY" || expense.MerchantKey != "OXXO GASOLINERA MTY" {
		t.Errorf("la descripción y el comercio no quedaron como se esperaba: %q %q", expense.Description, expense.MerchantKey)
	}

	// Sin categoría, un gasto queda en «Sin categoría»; un ingreso, sin persona.
	loose := s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 1000, "source": "quick"})
	if loose.CategoryName != "Sin categoría" || loose.Source != "quick" {
		t.Errorf("un gasto sin categoría debía quedar en «Sin categoría»: %+v", loose)
	}
	income := s.rosa.capture(s, map[string]any{
		"type":         "income",
		"account_id":   s.debit.ID,
		"amount_cents": 1500000,
		"date":         "2026-12-01",
		"category_id":  s.category(t, "Sueldo u honorarios"),
		"is_business":  true,
	})
	if income.Direction != "in" || income.PersonID != nil || !income.IsBusiness {
		t.Errorf("el ingreso no quedó como se esperaba: %+v", income)
	}

	// Validaciones de tipo, categoría, fechas e importes.
	cases := map[string]struct {
		body  map[string]any
		field string
	}{
		"tipo desconocido":         {map[string]any{"type": "gasto", "account_id": s.cash.ID, "amount_cents": 100}, "type"},
		"transferencia a mano":     {map[string]any{"type": "transfer", "account_id": s.cash.ID, "amount_cents": 100}, "type"},
		"sin cuenta":               {map[string]any{"type": "expense", "amount_cents": 100}, "account_id"},
		"importe cero":             {map[string]any{"type": "expense", "account_id": s.cash.ID}, "amount_cents"},
		"devolución con ingreso":   {map[string]any{"type": "refund", "account_id": s.cash.ID, "amount_cents": 100, "category_id": s.category(t, "Facturación")}, "category_id"},
		"ingreso con gasto":        {map[string]any{"type": "income", "account_id": s.cash.ID, "amount_cents": 100, "category_id": gasoline}, "category_id"},
		"antes de abrir la cuenta": {map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 100, "date": "2026-10-31"}, "date"},
		"demasiado adelante":       {map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 100, "date": "2028-01-01"}, "date"},
		"fecha inválida":           {map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 100, "date": "2026-02-30"}, "date"},
		"plástico en efectivo":     {map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 100, "plastic_id": s.card.Plastics[0].ID}, "plastic_id"},
		"moneda sin importe":       {map[string]any{"type": "expense", "account_id": s.debit.ID, "amount_cents": 100, "currency": "USD"}, "original_amount_cents"},
		"moneda desconocida":       {map[string]any{"type": "expense", "account_id": s.debit.ID, "amount_cents": 100, "currency": "XXX", "original_amount_cents": 5}, "currency"},
		"cuenta de otro espacio":   {map[string]any{"type": "expense", "account_id": s.saul.accounts(s.ajeno)[0].ID, "amount_cents": 100}, "account_id"},
		"persona de otro espacio":  {map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 100, "person_id": s.carla.personOf(s.negocio, s.carlaID)}, "person_id"},
		"descripción muy larga":    {map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 100, "description": strings.Repeat("x", 501)}, "description"},
		"fuente en un gasto":       {map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 100, "income_source_id": s.cash.ID}, "income_source_id"},
	}
	for name, test := range cases {
		failure := s.rosa.post(s.base+"/transactions", test.body).expectError(http.StatusBadRequest, "validation_failed")
		if failure.Fields[test.field] == "" {
			t.Errorf("%s: debía rechazarse en %s: %+v", name, test.field, failure.Fields)
		}
	}

	// Otra moneda: el tipo de cambio sale de los dos importes.
	abroad := s.rosa.capture(s, map[string]any{
		"type":                  "expense",
		"account_id":            s.debit.ID,
		"amount_cents":          17250,
		"currency":              "usd",
		"original_amount_cents": 1000,
		"description":           "NETFLIX.COM 866-579",
	})
	if abroad.OriginalCurrency == nil || *abroad.OriginalCurrency != "USD" || abroad.ExchangeRate == nil || *abroad.ExchangeRate != "17.250000" {
		t.Errorf("el gasto en dólares debía guardar su moneda y su tipo de cambio: %+v", abroad)
	}

	// Un cargo con el plástico de Luis se atribuye a Luis.
	charge := s.rosa.capture(s, map[string]any{
		"type":         "expense",
		"account_id":   s.card.ID,
		"amount_cents": 50000,
		"plastic_id":   s.card.Plastics[1].ID,
	})
	if charge.PersonID == nil || *charge.PersonID != s.luisPerson || charge.PersonName != "Luis Robles" {
		t.Errorf("el cargo con el plástico adicional debía ser de Luis: %+v", charge)
	}

	// La fecha del saldo inicial no puede quedar después del primer movimiento.
	failure := s.rosa.put(s.base+"/accounts/"+s.debit.ID, map[string]any{"name": "Nómina", "opening_date": "2026-12-05", "opening_balance_cents": 1000000}).
		expectError(http.StatusBadRequest, "validation_failed")
	if !strings.Contains(failure.Fields["opening_date"], "2026-12-01") {
		t.Errorf("debía avisarse desde cuándo hay movimientos: %+v", failure.Fields)
	}
}

// TestTransactionPermissions comprueba quién captura, edita y borra (sección 6.2): el Editor
// solo lo suyo, el Lector nada, y la historia la ven todos los miembros.
func TestTransactionPermissions(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	gasoline := s.category(t, "Gasolina")
	market := s.category(t, "Supermercado")

	byRosa := s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 30000, "category_id": gasoline})
	byLuis := s.luis.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 12000, "category_id": market})
	if byLuis.PersonID == nil || *byLuis.PersonID != s.luisPerson || byLuis.CreatedByName != "Luis Robles" {
		t.Fatalf("lo que captura Luis es suyo: %+v", byLuis)
	}

	// En la lista, Luis puede editar lo suyo y no lo de Rosa.
	for _, item := range s.luis.list(s, "").Items {
		if item.CanEdit != (item.ID == byLuis.ID) {
			t.Errorf("Luis solo puede editar lo que capturó: %s can_edit=%v", item.ID, item.CanEdit)
		}
	}
	edit := map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 99, "category_id": market}
	s.luis.put(s.base+"/transactions/"+byRosa.ID, edit).expectError(http.StatusForbidden, "forbidden")
	s.luis.remove(s.base+"/transactions/"+byRosa.ID).expectError(http.StatusForbidden, "forbidden")

	var updated transactionView
	s.luis.put(s.base+"/transactions/"+byLuis.ID, map[string]any{
		"type":         "expense",
		"account_id":   s.cash.ID,
		"amount_cents": 12500,
		"category_id":  market,
		"person_id":    s.luisPerson,
		"notes":        "Despensa\nde la semana",
	}).expect(http.StatusOK).decode(&updated)
	if updated.AmountCents != 12500 || updated.Notes != "Despensa\nde la semana" {
		t.Errorf("la edición de Luis no quedó: %+v", updated)
	}
	// El Titular edita lo de cualquiera.
	s.rosa.put(s.base+"/transactions/"+byLuis.ID, map[string]any{
		"type":         "expense",
		"account_id":   s.cash.ID,
		"amount_cents": 12500,
		"category_id":  gasoline,
		"person_id":    s.luisPerson,
		"notes":        "Despensa\nde la semana",
	}).expect(http.StatusOK)

	// La historia: la ve el Editor, con quién hizo cada cambio y solo lo que cambió.
	var detail transactionDetailView
	s.luis.get(s.base + "/transactions/" + byLuis.ID).expect(http.StatusOK).decode(&detail)
	if len(detail.History) != 3 || detail.History[0].ActorName != "Titular de Familia Robles" || detail.History[2].Action != "transaction.created" {
		t.Fatalf("la historia debía traer el alta y las dos ediciones: %+v", detail.History)
	}
	var changed map[string]any
	if err := json.Unmarshal(detail.History[0].After, &changed); err != nil || len(changed) != 1 || changed["category_id"] != gasoline {
		t.Errorf("la última edición solo cambió la categoría: %s", detail.History[0].After)
	}

	// El Lector ve, incluida la historia, pero no captura; quien no tiene rol no ve nada.
	negocio := "/api/v1/spaces/" + s.negocio.ID + "/transactions"
	// La cuenta Efectivo nace con la fecha real de hoy; el reloj de la prueba va antes.
	negocioCash := s.carla.accounts(s.negocio)[0]
	s.carla.put("/api/v1/spaces/"+s.negocio.ID+"/accounts/"+negocioCash.ID, map[string]any{"name": "Efectivo", "opening_date": "2026-11-01"}).
		expect(http.StatusOK)
	var carlaItem transactionView
	s.carla.post(negocio, map[string]any{"type": "expense", "account_id": negocioCash.ID, "amount_cents": 500}).
		expect(http.StatusCreated).decode(&carlaItem)
	s.luis.post(negocio, map[string]any{"type": "expense", "account_id": carlaItem.AccountID, "amount_cents": 500}).
		expectError(http.StatusForbidden, "forbidden")
	s.luis.get(negocio + "/" + carlaItem.ID).expect(http.StatusOK).decode(&detail)
	if len(detail.History) != 1 || detail.CanEdit {
		t.Errorf("el Lector debía ver la historia sin poder editar: %+v", detail)
	}
	s.carla.get(s.base+"/transactions/"+byRosa.ID).expectError(http.StatusNotFound, "not_found")
	s.saul.get(s.base+"/transactions").expectError(http.StatusNotFound, "not_found")
	s.rosa.get(negocio+"/"+byRosa.ID).expectError(http.StatusNotFound, "not_found")

	// Borrado lógico: sale de la lista, se ve en el detalle, no se edita y se restaura.
	var deleted transactionView
	s.luis.remove(s.base + "/transactions/" + byLuis.ID).expect(http.StatusOK).decode(&deleted)
	if deleted.DeletedAt == nil {
		t.Fatalf("el movimiento debía quedar borrado")
	}
	for _, item := range s.rosa.list(s, "").Items {
		if item.ID == byLuis.ID {
			t.Errorf("un movimiento borrado no sale en la lista")
		}
	}
	s.rosa.put(s.base+"/transactions/"+byLuis.ID, edit).expectError(http.StatusConflict, "conflict")
	s.luis.post(s.base+"/transactions/"+byLuis.ID+"/restore", nil).expect(http.StatusOK).decode(&deleted)
	if deleted.DeletedAt != nil {
		t.Errorf("el movimiento debía quedar restaurado")
	}

	// En la bitácora del Titular, cada acción con el nombre del movimiento.
	var page spaceAuditPage
	s.rosa.get(s.base + "/audit?entity=transaction").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 6 || page.Items[0].Action != "transaction.restored" || page.Items[1].Action != "transaction.deleted" {
		t.Errorf("la bitácora del espacio debía traer los seis cambios a movimientos: %+v", page.Items)
	}
}

// TestTransactionList comprueba los filtros, la búsqueda y la paginación de la lista.
func TestTransactionList(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	gasoline := s.category(t, "Gasolina")
	transport := s.category(t, "Transporte")

	captured := []transactionView{
		s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 24550, "date": "2026-12-01", "description": "OXXO GASOLINERA 1234 MTY", "category_id": gasoline}),
		s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.debit.ID, "amount_cents": 99900, "date": "2026-12-03", "description": "Súper semanal", "category_id": s.category(t, "Supermercado"), "is_business": true}),
		s.luis.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 8000, "date": "2026-12-03", "description": "Taxi", "category_id": s.category(t, "Taxi y apps"), "source": "quick"}),
		s.rosa.capture(s, map[string]any{"type": "income", "account_id": s.debit.ID, "amount_cents": 1500000, "date": "2026-12-05", "description": "Nómina"}),
		s.rosa.capture(s, map[string]any{"type": "refund", "account_id": s.debit.ID, "amount_cents": 9900, "date": "2026-12-07", "description": "Devolución súper", "notes": "ticket 77", "category_id": s.category(t, "Supermercado")}),
	}

	// Sin filtros: de lo más reciente a lo más antiguo; en el mismo día, lo último capturado
	// primero.
	all := s.rosa.list(s, "")
	if len(all.Items) != 5 || all.Items[0].ID != captured[4].ID || all.Items[2].ID != captured[2].ID || all.Items[3].ID != captured[1].ID {
		t.Fatalf("el orden de la lista no es el esperado: %+v", all.Items)
	}

	// Cada filtro, con lo que debe traer.
	cases := map[string]struct {
		filters  string
		expected []int
	}{
		"rango de fechas":             {"from=2026-12-03&to=2026-12-05", []int{3, 2, 1}},
		"cuenta":                      {"account_id=" + s.cash.ID, []int{2, 0}},
		"categoría con subcategorías": {"category_id=" + transport, []int{2, 0}},
		"subcategoría":                {"category_id=" + gasoline, []int{0}},
		"persona":                     {"person_id=" + s.luisPerson, []int{2}},
		"tipo":                        {"type=refund", []int{4}},
		"negocio":                     {"is_business=true", []int{1}},
		"personal":                    {"is_business=false&type=expense", []int{2, 0}},
		"origen":                      {"source=quick", []int{2}},
		"estado":                      {"status=to_identify", []int{}},
		"texto":                       {"q=" + url.QueryEscape("súper"), []int{4, 1}},
		"texto en notas":              {"q=ticket", []int{4}},
		"comercio sin acentos":        {"q=gasolinera", []int{0}},
		"importe":                     {"q=" + url.QueryEscape("$245.50"), []int{0}},
		"importe entero":              {"q=80", []int{2}},
	}
	for name, test := range cases {
		page := s.rosa.list(s, test.filters)
		got := []string{}
		for _, item := range page.Items {
			got = append(got, item.ID)
		}
		want := []string{}
		for _, index := range test.expected {
			want = append(want, captured[index].ID)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: se esperaban %v y llegaron %d movimientos", name, test.expected, len(got))
		}
	}

	// Paginación por cursor, sin repetir ni saltar.
	seen := []string{}
	cursor := ""
	for pages := 0; pages < 5; pages++ {
		page := s.rosa.list(s, "limit=2&cursor="+url.QueryEscape(cursor))
		for _, item := range page.Items {
			seen = append(seen, item.ID)
		}
		cursor = page.NextCursor
		if cursor == "" {
			break
		}
	}
	if len(seen) != 5 || seen[0] != all.Items[0].ID || seen[4] != all.Items[4].ID {
		t.Errorf("la paginación debía recorrer los cinco movimientos en orden: %v", seen)
	}

	// Filtros inválidos.
	for _, filters := range []string{"from=ayer", "account_id=123", "type=gasto", "is_business=quizá", "cursor=xyz", "status=listo"} {
		s.rosa.get(s.base+"/transactions?"+filters).expectError(http.StatusBadRequest, "validation_failed")
	}
}

// TestExchangeRates comprueba los tipos de cambio manuales del espacio (sección 8.3).
func TestExchangeRates(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	rates := s.base + "/exchange-rates"

	type rateView struct {
		ID       string `json:"id"`
		Currency string `json:"currency"`
		RateDate string `json:"rate_date"`
		Rate     string `json:"rate"`
	}
	var first, replaced rateView
	s.rosa.post(rates, map[string]any{"currency": "usd", "rate_date": "2026-12-10", "rate": "17.25"}).expect(http.StatusOK).decode(&first)
	if first.Currency != "USD" || first.Rate != "17.250000" || first.RateDate != "2026-12-10" {
		t.Fatalf("el tipo de cambio no quedó como se esperaba: %+v", first)
	}
	s.rosa.post(rates, map[string]any{"currency": "USD", "rate_date": "2026-12-10", "rate": "17.3"}).expect(http.StatusOK).decode(&replaced)
	if replaced.ID != first.ID || replaced.Rate != "17.300000" {
		t.Errorf("el mismo día debía reemplazar el tipo de cambio: %+v", replaced)
	}
	s.rosa.post(rates, map[string]any{"currency": "EUR", "rate": "19.1"}).expect(http.StatusOK)

	// La moneda base, una que no existe, una tasa cero o mal escrita y una fecha futura.
	for _, body := range []map[string]any{
		{"currency": "MXN", "rate": "1"},
		{"currency": "XXX", "rate": "1"},
		{"currency": "USD", "rate": "0"},
		{"currency": "USD", "rate": "17,3"},
		{"currency": "USD", "rate": "17", "rate_date": "2027-01-01"},
	} {
		s.rosa.post(rates, body).expectError(http.StatusBadRequest, "validation_failed")
	}

	// Los ve cualquier miembro; los registra el Titular.
	var list struct {
		Items []rateView `json:"items"`
	}
	s.luis.get(rates).expect(http.StatusOK).decode(&list)
	if len(list.Items) != 2 || list.Items[0].Currency != "EUR" || list.Items[0].RateDate != "2026-12-14" {
		t.Errorf("el Editor debía ver los dos tipos de cambio: %+v", list.Items)
	}
	s.luis.post(rates, map[string]any{"currency": "USD", "rate": "18"}).expectError(http.StatusForbidden, "forbidden")
	s.luis.remove(rates+"/"+first.ID).expectError(http.StatusForbidden, "forbidden")

	s.rosa.remove(rates + "/" + first.ID).expect(http.StatusNoContent)
	s.rosa.remove(rates+"/"+first.ID).expectError(http.StatusNotFound, "not_found")

	var page spaceAuditPage
	s.rosa.get(s.base + "/audit?entity=exchange_rate").expect(http.StatusOK).decode(&page)
	targets := []string{}
	for _, item := range page.Items {
		targets = append(targets, item.Action+":"+item.Target)
	}
	if len(page.Items) != 4 || page.Items[0].Target != "USD · 2026-12-10" || page.Items[1].Target != "EUR · 2026-12-14" {
		t.Errorf("la bitácora de tipos de cambio no es la esperada: %v", targets)
	}
}

// TestRestoreRespectsTheOpeningDate comprueba que un movimiento borrado no se restaura si,
// mientras estaba borrado, el inicio de su cuenta se movió después de su fecha: no contaría en
// el saldo pero sí en el tablero. Vale también para las dos patas de una transferencia.
func TestRestoreRespectsTheOpeningDate(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	early := s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 5000, "date": "2026-11-10"})
	var transfer transferView
	s.rosa.post(s.base+"/transfers", map[string]any{"from_account_id": s.debit.ID, "to_account_id": s.cash.ID, "amount_cents": 20000, "date": "2026-11-12"}).
		expect(http.StatusCreated).decode(&transfer)
	s.rosa.remove(s.base + "/transactions/" + early.ID).expect(http.StatusOK)
	s.rosa.remove(s.base + "/transactions/" + transfer.From.ID).expect(http.StatusOK)

	// Con los dos borrados, el inicio del efectivo sí se puede mover después de ellos.
	s.rosa.put(s.base+"/accounts/"+s.cash.ID, map[string]any{"name": "Efectivo", "opening_date": "2026-11-20"}).
		expect(http.StatusOK)

	s.rosa.post(s.base+"/transactions/"+early.ID+"/restore", nil).expectError(http.StatusConflict, "conflict")
	// La pata de Nómina está en fecha, pero su pareja en el efectivo no: no se restaura ninguna.
	s.rosa.post(s.base+"/transactions/"+transfer.From.ID+"/restore", nil).expectError(http.StatusConflict, "conflict")
	if got := s.rosa.balances(s)["Nómina"]; got != 1000000 {
		t.Errorf("Nómina no debía cambiar: %d", got)
	}

	// De vuelta al inicio anterior, los dos se restauran.
	s.rosa.put(s.base+"/accounts/"+s.cash.ID, map[string]any{"name": "Efectivo", "opening_date": "2026-11-01"}).
		expect(http.StatusOK)
	s.rosa.post(s.base+"/transactions/"+early.ID+"/restore", nil).expect(http.StatusOK)
	s.rosa.post(s.base+"/transactions/"+transfer.From.ID+"/restore", nil).expect(http.StatusOK)
	if got := s.rosa.balances(s)["Efectivo"]; got != 20000-5000 {
		t.Errorf("el efectivo debía volver a 15000: %d", got)
	}
}

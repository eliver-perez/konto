package httpapi_test

import (
	"net/http"
	"strconv"
	"testing"
)

// incomeSourceView es una fuente de ingreso como la devuelve la API.
type incomeSourceView struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	ExpectedAmountCents *int64  `json:"expected_amount_cents"`
	Frequency           string  `json:"frequency"`
	ExpectedDay         *int    `json:"expected_day"`
	IsBusiness          bool    `json:"is_business"`
	CategoryID          *string `json:"category_id"`
	CategoryName        string  `json:"category_name"`
	AccountID           *string `json:"account_id"`
	AccountName         string  `json:"account_name"`
	ArchivedAt          *string `json:"archived_at"`
}

// incomeMonthView es la vista de ingreso esperado contra recibido de un mes.
type incomeMonthView struct {
	Month    string `json:"month"`
	Currency string `json:"currency"`
	Sources  []struct {
		incomeSourceView
		ExpectedCents *int64 `json:"expected_cents"`
		ReceivedCents int64  `json:"received_cents"`
		ReceivedCount int    `json:"received_count"`
	} `json:"sources"`
	UnassignedCents int64 `json:"unassigned_cents"`
	UnassignedCount int   `json:"unassigned_count"`
	ExpectedCents   int64 `json:"expected_cents"`
	ReceivedCents   int64 `json:"received_cents"`
	Unconverted     int   `json:"unconverted"`
}

// newIncomeSource da de alta una fuente de ingreso y la devuelve.
func (b *browser) newIncomeSource(s ledgerScenario, body map[string]any) incomeSourceView {
	b.f.t.Helper()
	var source incomeSourceView
	b.post(s.base+"/income-sources", body).expect(http.StatusCreated).decode(&source)
	return source
}

// incomeMonth pide la vista de ingreso de un mes.
func (b *browser) incomeMonth(s ledgerScenario, month string) incomeMonthView {
	b.f.t.Helper()
	var summary incomeMonthView
	b.get(s.base + "/income?month=" + month).expect(http.StatusOK).decode(&summary)
	return summary
}

// sourceLine resume una fuente de la vista del mes como esperado/recibido/número, para
// compararla en una línea. Una fuente que no está en la vista da «ausente».
func (summary incomeMonthView) sourceLine(name string) string {
	for _, line := range summary.Sources {
		if line.Name == name {
			expected := "sin esperado"
			if line.ExpectedCents != nil {
				expected = strconv.FormatInt(*line.ExpectedCents, 10)
			}
			return expected + "/" + strconv.FormatInt(line.ReceivedCents, 10) + "/" + strconv.Itoa(line.ReceivedCount)
		}
	}
	return "ausente"
}

// TestIncomeSources comprueba el alta, la validación, los permisos, el archivo y la edición de
// las fuentes de ingreso, y lo que proponen al capturar un ingreso.
func TestIncomeSources(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	salaryCategory := s.category(t, "Sueldo u honorarios")

	salary := s.rosa.newIncomeSource(s, map[string]any{
		"name":                  "  Sueldo Rosa ",
		"expected_amount_cents": 3500000,
		"frequency":             "monthly",
		"expected_day":          30,
		"category_id":           salaryCategory,
		"account_id":            s.debit.ID,
	})
	if salary.Name != "Sueldo Rosa" || salary.CategoryName != "Sueldo u honorarios" || salary.AccountName != "Nómina" || salary.ExpectedDay == nil || *salary.ExpectedDay != 30 {
		t.Errorf("la fuente no quedó como se esperaba: %+v", salary)
	}

	// Validaciones.
	cases := map[string]struct {
		body  map[string]any
		field string
	}{
		"sin nombre":         {map[string]any{"name": " ", "frequency": "monthly"}, "name"},
		"nombre repetido":    {map[string]any{"name": "sueldo rosa", "frequency": "monthly"}, "name"},
		"frecuencia rara":    {map[string]any{"name": "Renta", "frequency": "daily"}, "frequency"},
		"día de la semana":   {map[string]any{"name": "Renta", "frequency": "weekly", "expected_day": 8}, "expected_day"},
		"día de la quincena": {map[string]any{"name": "Renta", "frequency": "biweekly", "expected_day": 16}, "expected_day"},
		"irregular con día":  {map[string]any{"name": "Renta", "frequency": "irregular", "expected_day": 3}, "expected_day"},
		"importe negativo":   {map[string]any{"name": "Renta", "frequency": "monthly", "expected_amount_cents": -5}, "expected_amount_cents"},
		"categoría de gasto": {map[string]any{"name": "Renta", "frequency": "monthly", "category_id": s.category(t, "Gasolina")}, "category_id"},
		"tarjeta de crédito": {map[string]any{"name": "Renta", "frequency": "monthly", "account_id": s.card.ID}, "account_id"},
		"cuenta de otro":     {map[string]any{"name": "Renta", "frequency": "monthly", "account_id": s.saul.accounts(s.ajeno)[0].ID}, "account_id"},
	}
	for name, test := range cases {
		failure := s.rosa.post(s.base+"/income-sources", test.body).expectError(http.StatusBadRequest, "validation_failed")
		if failure.Fields[test.field] == "" {
			t.Errorf("%s: debía rechazarse en %s: %+v", name, test.field, failure.Fields)
		}
	}

	// Permisos: el Editor las ve y captura con ellas, pero no las administra.
	var listed struct {
		Items []incomeSourceView `json:"items"`
	}
	s.luis.get(s.base + "/income-sources").expect(http.StatusOK).decode(&listed)
	if len(listed.Items) != 1 {
		t.Errorf("el Editor debía ver la fuente: %+v", listed.Items)
	}
	s.luis.post(s.base+"/income-sources", map[string]any{"name": "Renta", "frequency": "monthly"}).expectError(http.StatusForbidden, "forbidden")
	s.luis.post(s.base+"/income-sources/"+salary.ID+"/archive", nil).expectError(http.StatusForbidden, "forbidden")
	s.saul.get(s.base+"/income-sources").expectError(http.StatusNotFound, "not_found")

	// Capturar un ingreso con su fuente: la cuenta, la categoría y la marca salen de ella, y
	// una regla que coincide con la descripción no le gana.
	s.rosa.newRule(s, map[string]any{"match_type": "contains", "pattern": "nomina", "category_id": s.category(t, "Otros ingresos")})
	paid := s.luis.capture(s, map[string]any{
		"type":             "income",
		"income_source_id": salary.ID,
		"amount_cents":     3500000,
		"description":      "NOMINA DICIEMBRE",
	})
	if paid.AccountID != s.debit.ID || paid.CategoryName != "Sueldo u honorarios" || paid.IsBusiness || paid.PersonID != nil {
		t.Errorf("el ingreso debía tomar la cuenta y la categoría de la fuente: %+v", paid)
	}
	loose := s.luis.capture(s, map[string]any{
		"type":         "income",
		"account_id":   s.debit.ID,
		"amount_cents": 10000,
		"description":  "NOMINA AJUSTE",
	})
	if loose.CategoryName != "Otros ingresos" {
		t.Errorf("sin fuente, la regla debía proponer la categoría: %+v", loose)
	}
	failure := s.luis.post(s.base+"/transactions", map[string]any{"type": "income", "amount_cents": 100}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["account_id"] == "" {
		t.Errorf("sin fuente ni cuenta debía pedirse la cuenta: %+v", failure.Fields)
	}

	// Edición completa, archivo y restauración.
	var edited incomeSourceView
	s.rosa.put(s.base+"/income-sources/"+salary.ID, map[string]any{
		"name":                  "Sueldo de Rosa",
		"expected_amount_cents": 3600000,
		"frequency":             "biweekly",
		"expected_day":          15,
		"is_business":           false,
	}).expect(http.StatusOK).decode(&edited)
	if edited.Name != "Sueldo de Rosa" || edited.Frequency != "biweekly" || edited.CategoryID != nil || edited.AccountID != nil {
		t.Errorf("la edición no quedó como se esperaba: %+v", edited)
	}
	var archived incomeSourceView
	s.rosa.post(s.base+"/income-sources/"+salary.ID+"/archive", nil).expect(http.StatusOK).decode(&archived)
	if archived.ArchivedAt == nil {
		t.Fatalf("la fuente debía quedar archivada: %+v", archived)
	}
	s.rosa.put(s.base+"/income-sources/"+salary.ID, map[string]any{"name": "Otra", "frequency": "monthly"}).
		expectError(http.StatusConflict, "conflict")
	failure = s.luis.post(s.base+"/transactions", map[string]any{"type": "income", "account_id": s.debit.ID, "amount_cents": 100, "income_source_id": salary.ID}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["income_source_id"] == "" {
		t.Errorf("una fuente archivada no debía aceptarse en un ingreso nuevo: %+v", failure.Fields)
	}
	s.rosa.newIncomeSource(s, map[string]any{"name": "Sueldo de Rosa", "frequency": "monthly"})
	failure = s.rosa.post(s.base+"/income-sources/"+salary.ID+"/restore", nil).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["name"] == "" {
		t.Errorf("restaurar con el nombre ocupado debía rechazarse en name: %+v", failure.Fields)
	}
}

// TestIncomeMonth comprueba lo esperado contra lo recibido por mes: frecuencias, ingresos sin
// fuente, borrados, fuentes archivadas y conversión a la moneda base.
func TestIncomeMonth(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()

	salary := s.rosa.newIncomeSource(s, map[string]any{
		"name":                  "Sueldo Rosa",
		"expected_amount_cents": 3500000,
		"frequency":             "monthly",
		"account_id":            s.debit.ID,
	})
	fees := s.rosa.newIncomeSource(s, map[string]any{
		"name":                  "Honorarios Luis",
		"expected_amount_cents": 800000,
		"frequency":             "biweekly",
		"expected_day":          15,
		"is_business":           true,
	})
	classes := s.rosa.newIncomeSource(s, map[string]any{
		"name":                  "Clases de inglés",
		"expected_amount_cents": 50000,
		"frequency":             "weekly",
		"expected_day":          6,
	})
	s.rosa.newIncomeSource(s, map[string]any{"name": "Ventas en línea", "frequency": "irregular"})

	var dollars ledgerAccountView
	s.rosa.post(s.base+"/accounts", map[string]any{
		"kind":         "debit",
		"name":         "Dólares",
		"currency":     "USD",
		"opening_date": "2026-11-01",
	}).expect(http.StatusCreated).decode(&dollars)

	s.rosa.capture(s, map[string]any{"type": "income", "income_source_id": salary.ID, "amount_cents": 3500000})
	fee := s.rosa.capture(s, map[string]any{"type": "income", "income_source_id": fees.ID, "account_id": s.debit.ID, "amount_cents": 800000, "date": "2026-12-01"})
	if !fee.IsBusiness {
		t.Errorf("el ingreso debía tomar la marca de negocio de su fuente: %+v", fee)
	}
	gone := s.rosa.capture(s, map[string]any{"type": "income", "income_source_id": fees.ID, "account_id": s.debit.ID, "amount_cents": 999, "date": "2026-12-02"})
	s.rosa.remove(s.base + "/transactions/" + gone.ID).expect(http.StatusOK)
	s.rosa.capture(s, map[string]any{"type": "income", "account_id": s.cash.ID, "amount_cents": 25000, "date": "2026-12-05"})
	s.rosa.capture(s, map[string]any{"type": "income", "account_id": dollars.ID, "amount_cents": 10000, "date": "2026-12-10"})
	s.rosa.capture(s, map[string]any{"type": "income", "account_id": s.cash.ID, "amount_cents": 7000, "date": "2026-11-20"})

	// Diciembre de 2026 tiene cuatro sábados; los 100 dólares no tienen tipo de cambio todavía.
	december := s.rosa.incomeMonth(s, "2026-12")
	if december.Month != "2026-12" || december.Currency != "MXN" || december.Unconverted != 1 {
		t.Errorf("el encabezado del mes no quedó como se esperaba: %+v", december)
	}
	checks := map[string]string{
		"Sueldo Rosa":      "3500000/3500000/1",
		"Honorarios Luis":  "1600000/800000/1",
		"Clases de inglés": "200000/0/0",
		"Ventas en línea":  "sin esperado/0/0",
	}
	for name, want := range checks {
		if got := december.sourceLine(name); got != want {
			t.Errorf("diciembre, %s: se esperaba %s y fue %s", name, want, got)
		}
	}
	if december.ExpectedCents != 5300000 || december.ReceivedCents != 4325000 || december.UnassignedCents != 25000 || december.UnassignedCount != 2 {
		t.Errorf("los totales de diciembre no quedaron como se esperaba: %+v", december)
	}

	// Con tipos de cambio: vale el último registrado hasta la fecha del ingreso.
	s.rosa.post(s.base+"/exchange-rates", map[string]any{"currency": "USD", "rate_date": "2026-12-01", "rate": "17.5"}).expect(http.StatusOK)
	s.rosa.post(s.base+"/exchange-rates", map[string]any{"currency": "USD", "rate_date": "2026-12-12", "rate": "18"}).expect(http.StatusOK)
	december = s.rosa.incomeMonth(s, "2026-12")
	if december.Unconverted != 0 || december.UnassignedCents != 25000+175000 || december.ReceivedCents != 4325000+175000 {
		t.Errorf("los dólares debían convertirse a 17.5: %+v", december)
	}

	// Una fuente archivada sin ingresos en el mes sale de la vista; con ingresos, se queda sin
	// esperado.
	s.rosa.post(s.base+"/income-sources/"+classes.ID+"/archive", nil).expect(http.StatusOK)
	s.rosa.post(s.base+"/income-sources/"+fees.ID+"/archive", nil).expect(http.StatusOK)
	december = s.rosa.incomeMonth(s, "2026-12")
	if got := december.sourceLine("Clases de inglés"); got != "ausente" {
		t.Errorf("la fuente archivada sin ingresos no debía aparecer: %s", got)
	}
	if got := december.sourceLine("Honorarios Luis"); got != "sin esperado/800000/1" {
		t.Errorf("la fuente archivada con ingresos debía quedar sin esperado: %s", got)
	}
	if december.ExpectedCents != 3500000 {
		t.Errorf("lo esperado debía bajar a 3500000: %d", december.ExpectedCents)
	}

	// Noviembre, el mes en curso por omisión y meses inválidos. Luis (Editor) también la ve.
	november := s.luis.incomeMonth(s, "2026-11")
	if november.ReceivedCents != 7000 || november.UnassignedCount != 1 || november.sourceLine("Sueldo Rosa") != "3500000/0/0" {
		t.Errorf("noviembre no quedó como se esperaba: %+v", november)
	}
	var current incomeMonthView
	s.rosa.get(s.base + "/income").expect(http.StatusOK).decode(&current)
	if current.Month != "2026-12" {
		t.Errorf("el mes por omisión debía ser diciembre de 2026: %s", current.Month)
	}
	for _, month := range []string{"2026-13", "diciembre", "1989-12", "2028-01"} {
		failure := s.rosa.get(s.base+"/income?month="+month).expectError(http.StatusBadRequest, "validation_failed")
		if failure.Fields["month"] == "" {
			t.Errorf("%s: debía rechazarse en month: %+v", month, failure.Fields)
		}
	}
	s.saul.get(s.base+"/income").expectError(http.StatusNotFound, "not_found")
}

package httpapi_test

import (
	"net/http"
	"testing"
)

// quickNames pide las categorías de la captura rápida y devuelve sus nombres en orden.
func (b *browser) quickNames(s ledgerScenario) []string {
	b.f.t.Helper()
	var list struct {
		Items []categoryView `json:"items"`
	}
	b.get(s.base + "/categories/quick").expect(http.StatusOK).decode(&list)
	names := make([]string, 0, len(list.Items))
	for _, category := range list.Items {
		names = append(names, category.Name)
	}
	return names
}

// TestQuickCategories comprueba las 8 categorías de la captura rápida: primero las que más usa
// cada usuario, luego las del espacio y al final las de la configuración.
func TestQuickCategories(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()

	// Sin uso, salen las de la configuración: ocho, de gasto, sin las de sistema ni las que
	// tienen subcategorías.
	initial := s.luis.quickNames(s)
	if len(initial) != 8 {
		t.Fatalf("debían salir 8 categorías: %v", initial)
	}
	for _, name := range initial {
		category := categoryNamed(t, s.categories, name)
		if category.Kind != "expense" || name == "Sin categoría" || name == "Intereses y comisiones" {
			t.Errorf("%s no debía ofrecerse en la captura rápida", name)
		}
		for _, other := range s.categories {
			if other.ParentID != nil && *other.ParentID == category.ID {
				t.Errorf("%s tiene subcategorías: no debía ofrecerse sin haberse usado", name)
			}
		}
	}

	capture := func(who *browser, name string, times int) {
		for range times {
			who.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 1000, "category_id": s.category(t, name)})
		}
	}
	capture(s.luis, "Gasolina", 3)
	capture(s.luis, "Supermercado", 1)
	capture(s.rosa, "Restaurantes", 5)

	luis := s.luis.quickNames(s)
	if len(luis) != 8 || luis[0] != "Gasolina" || luis[1] != "Supermercado" || luis[2] != "Restaurantes" {
		t.Errorf("Luis debía ver primero las suyas y luego las del espacio: %v", luis)
	}
	rosa := s.rosa.quickNames(s)
	if len(rosa) != 8 || rosa[0] != "Restaurantes" || rosa[1] != "Gasolina" || rosa[2] != "Supermercado" {
		t.Errorf("Rosa debía ver primero las suyas y luego las del espacio: %v", rosa)
	}

	// Una categoría archivada deja de ofrecerse; quien solo consulta no captura.
	s.rosa.post(s.base+"/categories/"+s.category(t, "Supermercado")+"/archive", nil).expect(http.StatusOK)
	for _, name := range s.luis.quickNames(s) {
		if name == "Supermercado" {
			t.Errorf("la categoría archivada no debía ofrecerse")
		}
	}
	s.luis.get("/api/v1/spaces/"+s.negocio.ID+"/categories/quick").expectError(http.StatusForbidden, "forbidden")
}

// suggestionView es la fuente que propone la captura rápida de ingreso.
type suggestionView struct {
	SourceID *string `json:"source_id"`
	Reason   string  `json:"reason"`
}

// suggested pide la fuente que la captura rápida de ingreso propone y la resume como
// «motivo:nombre» para compararla en una línea.
func (b *browser) suggested(s ledgerScenario, names map[string]string) string {
	b.f.t.Helper()
	var suggestion suggestionView
	b.get(s.base + "/income-sources/suggested").expect(http.StatusOK).decode(&suggestion)
	if suggestion.SourceID == nil {
		return suggestion.Reason
	}
	return suggestion.Reason + ":" + names[*suggestion.SourceID]
}

// TestSuggestedIncomeSource comprueba la fuente que propone la captura rápida de ingreso (paso 1
// del prompt de la etapa 4): la de día esperado más cercano a hoy (lunes 14 de diciembre) sin
// ingreso en el mes; si no hay, la última que usó cada quien; si no, ninguna.
func TestSuggestedIncomeSource(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	salaryCategory := s.category(t, "Sueldo u honorarios")

	if got := s.rosa.suggested(s, nil); got != "none" {
		t.Errorf("sin fuentes no debía proponer nada: %s", got)
	}

	newSource := func(name string, frequency string, day any) incomeSourceView {
		return s.rosa.newIncomeSource(s, map[string]any{
			"name":         name,
			"frequency":    frequency,
			"expected_day": day,
			"category_id":  salaryCategory,
			"account_id":   s.debit.ID,
		})
	}
	salary := newSource("Sueldo", "monthly", 15)
	rent := newSource("Renta", "monthly", 1)
	fees := newSource("Honorarios", "irregular", nil)
	names := map[string]string{salary.ID: "Sueldo", rent.ID: "Renta", fees.ID: "Honorarios"}
	income := func(who *browser, source incomeSourceView, date string) transactionView {
		return who.capture(s, map[string]any{
			"type":             "income",
			"account_id":       s.debit.ID,
			"amount_cents":     100000,
			"income_source_id": source.ID,
			"date":             date,
		})
	}

	// El sueldo del 15 está a un día; la renta del 1, a trece. Lo del mes pasado no cuenta.
	income(s.rosa, salary, "2026-11-15")
	if got := s.rosa.suggested(s, names); got != "expected:Sueldo" {
		t.Errorf("debía proponer el sueldo: %s", got)
	}
	if got := s.luis.suggested(s, names); got != "expected:Sueldo" {
		t.Errorf("la propuesta por fecha es la misma para el Editor: %s", got)
	}

	// Con el sueldo de diciembre registrado, sigue la renta.
	income(s.rosa, salary, "2026-12-15")
	if got := s.rosa.suggested(s, names); got != "expected:Renta" {
		t.Errorf("con el sueldo recibido debía proponer la renta: %s", got)
	}

	// Con todo lo esperado recibido, la última que usó cada quien. Luis nunca ha usado una.
	income(s.rosa, rent, "2026-12-01")
	if got := s.rosa.suggested(s, names); got != "last_used:Renta" {
		t.Errorf("debía proponer la última que usó Rosa: %s", got)
	}
	if got := s.luis.suggested(s, names); got != "none" {
		t.Errorf("Luis nunca ha usado una fuente: %s", got)
	}
	luisFees := income(s.luis, fees, "2026-12-10")
	if got := s.luis.suggested(s, names); got != "last_used:Honorarios" {
		t.Errorf("debía proponer la última que usó Luis: %s", got)
	}
	if got := s.rosa.suggested(s, names); got != "last_used:Renta" {
		t.Errorf("lo que captura Luis no cambia la propuesta de Rosa: %s", got)
	}

	// Una fuente archivada no se propone; un ingreso borrado no cuenta como uso.
	s.rosa.post(s.base+"/income-sources/"+rent.ID+"/archive", nil).expect(http.StatusOK)
	if got := s.rosa.suggested(s, names); got != "last_used:Sueldo" {
		t.Errorf("con la renta archivada debía proponer el sueldo: %s", got)
	}
	s.luis.do(http.MethodDelete, s.base+"/transactions/"+luisFees.ID, nil).expect(http.StatusOK)
	if got := s.luis.suggested(s, names); got != "none" {
		t.Errorf("con su ingreso borrado, Luis no tiene fuente usada: %s", got)
	}

	// Quien solo consulta no captura.
	s.luis.get("/api/v1/spaces/"+s.negocio.ID+"/income-sources/suggested").expectError(http.StatusForbidden, "forbidden")
}

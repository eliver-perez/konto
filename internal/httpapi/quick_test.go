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

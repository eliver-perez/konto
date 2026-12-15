package httpapi_test

import (
	"net/http"
	"testing"
)

// bankView es un banco del catálogo como lo devuelve la API.
type bankView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
	Active    bool   `json:"active"`
	SortOrder int    `json:"sort_order"`
}

// currencyView es una moneda del catálogo como la devuelve la API.
type currencyView struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Symbol    string `json:"symbol"`
	Decimals  int    `json:"decimals"`
	Active    bool   `json:"active"`
	SortOrder int    `json:"sort_order"`
}

// catalogView es el catálogo completo como lo devuelve la API.
type catalogView struct {
	Banks      []bankView     `json:"banks"`
	Currencies []currencyView `json:"currencies"`
}

// TestAdminCatalog recorre el catálogo de bancos y monedas en el panel: lo que trae de inicio,
// altas y cambios con sus validaciones, la bitácora y lo que ve un usuario de un cliente.
func TestAdminCatalog(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	owner, _ := f.ownerBrowser(admin, "Familia Pérez", "ana@example.test")

	// Lo que trae la migración: 20 bancos y 4 monedas, en su orden.
	var catalog catalogView
	admin.get("/api/v1/admin/catalog").expect(http.StatusOK).decode(&catalog)
	if len(catalog.Banks) != 20 || catalog.Banks[0].ShortName != "BBVA" || catalog.Banks[19].Name != "Liverpool" {
		t.Fatalf("el catálogo debía empezar con los 20 bancos iniciales en orden: %+v", catalog.Banks)
	}
	if len(catalog.Currencies) != 4 || catalog.Currencies[0].Code != "MXN" || catalog.Currencies[3].Code != "CAD" {
		t.Fatalf("el catálogo debía empezar con MXN, USD, EUR y CAD: %+v", catalog.Currencies)
	}

	// Alta de un banco: queda activo y al final.
	var bank bankView
	admin.post("/api/v1/admin/catalog/banks", map[string]any{"name": "  Banco   Ejemplo ", "short_name": "Ejemplo"}).
		expect(http.StatusCreated).decode(&bank)
	if bank.ID == "" || bank.Name != "Banco Ejemplo" || !bank.Active || bank.SortOrder != 210 {
		t.Fatalf("el banco nuevo debía quedar limpio, activo y al final: %+v", bank)
	}
	failure := admin.post("/api/v1/admin/catalog/banks", map[string]any{"name": "banco ejemplo", "short_name": "Otro"}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["name"] == "" {
		t.Errorf("un nombre repetido (sin importar mayúsculas) debía rechazarse en el campo name: %+v", failure)
	}
	failure = admin.post("/api/v1/admin/catalog/banks", map[string]any{
		"name":       " ",
		"short_name": "Un nombre corto que no es nada corto",
		"sort_order": -1,
	}).expectError(http.StatusBadRequest, "validation_failed")
	if len(failure.Fields) != 3 {
		t.Errorf("debían señalarse el nombre, el nombre corto y el orden: %+v", failure.Fields)
	}

	// Cambios a un banco: desactivarlo y reordenarlo. Repetir lo mismo no escribe bitácora.
	admin.do(http.MethodPatch, "/api/v1/admin/catalog/banks/"+bank.ID, map[string]any{"active": false, "sort_order": 5}).
		expect(http.StatusOK).decode(&bank)
	if bank.Active || bank.SortOrder != 5 || bank.Name != "Banco Ejemplo" {
		t.Fatalf("el banco debía quedar inactivo y primero, con su nombre: %+v", bank)
	}
	admin.do(http.MethodPatch, "/api/v1/admin/catalog/banks/"+bank.ID, map[string]any{"active": false}).expect(http.StatusOK)
	if total := f.auditCount("catalog.bank_updated"); total != 1 {
		t.Errorf("un cambio que no cambia nada no deja registro: hay %d", total)
	}
	admin.do(http.MethodPatch, "/api/v1/admin/catalog/banks/"+bank.ID, map[string]any{"name": "Banorte"}).
		expectError(http.StatusBadRequest, "validation_failed")
	admin.do(http.MethodPatch, "/api/v1/admin/catalog/banks/3f0c5e0e-0000-4000-8000-000000000001", map[string]any{"active": true}).
		expectError(http.StatusNotFound, "not_found")
	admin.do(http.MethodPatch, "/api/v1/admin/catalog/banks/banorte", map[string]any{"active": true}).
		expectError(http.StatusNotFound, "not_found")

	// Alta de una moneda: el código se pasa a mayúsculas y los decimales son 2 si no se dicen.
	var currency currencyView
	admin.post("/api/v1/admin/catalog/currencies", map[string]any{"code": " gbp", "name": "Libra esterlina", "symbol": "£"}).
		expect(http.StatusCreated).decode(&currency)
	if currency.Code != "GBP" || currency.Decimals != 2 || !currency.Active || currency.SortOrder != 50 {
		t.Fatalf("la moneda nueva no quedó como se esperaba: %+v", currency)
	}
	failure = admin.post("/api/v1/admin/catalog/currencies", map[string]any{"code": "MXN", "name": "Otro peso", "symbol": "$"}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["code"] == "" {
		t.Errorf("una moneda repetida debía rechazarse en el campo code: %+v", failure)
	}
	failure = admin.post("/api/v1/admin/catalog/currencies", map[string]any{
		"code":     "PESO",
		"name":     "Peso",
		"symbol":   "M N",
		"decimals": 3,
	}).expectError(http.StatusBadRequest, "validation_failed")
	if len(failure.Fields) != 3 || failure.Fields["code"] == "" || failure.Fields["symbol"] == "" || failure.Fields["decimals"] == "" {
		t.Errorf("debían señalarse el código, el símbolo y los decimales: %+v", failure.Fields)
	}

	// Cambios a una moneda.
	admin.do(http.MethodPatch, "/api/v1/admin/catalog/currencies/GBP", map[string]any{"decimals": 0, "active": false}).
		expect(http.StatusOK).decode(&currency)
	if currency.Decimals != 0 || currency.Active {
		t.Fatalf("la moneda debía quedar sin decimales e inactiva: %+v", currency)
	}
	admin.do(http.MethodPatch, "/api/v1/admin/catalog/currencies/JPY", map[string]any{"active": true}).
		expectError(http.StatusNotFound, "not_found")
	admin.do(http.MethodPatch, "/api/v1/admin/catalog/currencies/gbp", map[string]any{"active": true}).
		expectError(http.StatusNotFound, "not_found")

	// La bitácora de plataforma tiene una categoría para el catálogo y nombra lo afectado.
	var page auditPage
	admin.get("/api/v1/admin/audit?category=catalog").expect(http.StatusOK).decode(&page)
	expected := []struct{ action, target string }{
		{"catalog.currency_updated", "GBP"},
		{"catalog.currency_created", "GBP"},
		{"catalog.bank_updated", "Banco Ejemplo"},
		{"catalog.bank_created", "Banco Ejemplo"},
	}
	if len(page.Items) != len(expected) {
		t.Fatalf("debían verse cuatro cambios al catálogo: %+v", page.Items)
	}
	for index, want := range expected {
		item := page.Items[index]
		if item.Action != want.action || item.Target != want.target || item.ActorEmail != adminEmail || item.ClientName != "" {
			t.Errorf("registro %d: se esperaba %s sobre %q y llegó %+v", index, want.action, want.target, item)
		}
	}
	admin.get("/api/v1/admin/audit?q=" + "ejemplo").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 2 {
		t.Errorf("la búsqueda por el nombre del banco debía traer sus dos registros: %+v", page.Items)
	}

	// Un usuario de un cliente ve el catálogo completo, con lo inactivo marcado, pero no lo cambia.
	owner.get("/api/v1/catalog").expect(http.StatusOK).decode(&catalog)
	if len(catalog.Banks) != 21 || catalog.Banks[0].ID != bank.ID || catalog.Banks[0].Active {
		t.Errorf("el titular debía ver el banco nuevo, inactivo y primero: %+v", catalog.Banks[0])
	}
	if len(catalog.Currencies) != 5 || catalog.Currencies[4].Code != "GBP" || catalog.Currencies[4].Active {
		t.Errorf("el titular debía ver la moneda nueva, inactiva: %+v", catalog.Currencies)
	}
	owner.post("/api/v1/admin/catalog/banks", map[string]any{"name": "Mi banco", "short_name": "Mío"}).
		expectError(http.StatusForbidden, "forbidden")
	f.newBrowser().get("/api/v1/catalog").expectError(http.StatusUnauthorized, "not_authenticated")
}

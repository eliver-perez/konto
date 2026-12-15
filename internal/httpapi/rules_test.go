package httpapi_test

import (
	"net/http"
	"testing"
)

// ruleView es una regla de categorización como la devuelve la API.
type ruleView struct {
	ID           string  `json:"id"`
	MatchType    string  `json:"match_type"`
	Pattern      string  `json:"pattern"`
	AccountID    *string `json:"account_id"`
	CategoryID   string  `json:"category_id"`
	CategoryName string  `json:"category_name"`
	PersonID     *string `json:"person_id"`
	IsBusiness   *bool   `json:"is_business"`
	Priority     int     `json:"priority"`
	Hits         int     `json:"hits"`
	CreatedFrom  string  `json:"created_from"`
}

// ruleListView es la lista de reglas de un espacio.
type ruleListView struct {
	Items []ruleView `json:"items"`
}

// ruleTestView es el resultado de probar una regla.
type ruleTestView struct {
	Scanned int               `json:"scanned"`
	Items   []transactionView `json:"items"`
}

// rules pide las reglas del escenario en el orden en que se prueban.
func (b *browser) rules(s ledgerScenario) []ruleView {
	b.f.t.Helper()
	var list ruleListView
	b.get(s.base + "/rules").expect(http.StatusOK).decode(&list)
	return list.Items
}

// newRule da de alta una regla y la devuelve.
func (b *browser) newRule(s ledgerScenario, body map[string]any) ruleView {
	b.f.t.Helper()
	var rule ruleView
	b.post(s.base+"/rules", body).expect(http.StatusCreated).decode(&rule)
	return rule
}

// rulePatterns resume una lista de reglas como sus textos en orden.
func rulePatterns(rules []ruleView) []string {
	patterns := make([]string, 0, len(rules))
	for _, rule := range rules {
		patterns = append(patterns, rule.Pattern)
	}
	return patterns
}

// TestRules comprueba el alta, la validación, los permisos, el orden y el borrado de las reglas
// de categorización.
func TestRules(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	coffee := s.category(t, "Café y antojos")

	starbucks := s.rosa.newRule(s, map[string]any{
		"match_type":  "contains",
		"pattern":     "  Starbucks ",
		"category_id": coffee,
		"person_id":   s.rosaPerson,
		"is_business": true,
	})
	if starbucks.Pattern != "Starbucks" || starbucks.Priority != 10 || starbucks.CreatedFrom != "manual" || starbucks.CategoryName != "Café y antojos" {
		t.Errorf("la regla no quedó como se esperaba: %+v", starbucks)
	}
	netflix := s.rosa.newRule(s, map[string]any{
		"match_type":  "starts_with",
		"pattern":     "netflix",
		"category_id": s.category(t, "Suscripciones"),
	})
	uber := s.rosa.newRule(s, map[string]any{
		"match_type":  "regex",
		"pattern":     `uber\s*eats`,
		"account_id":  s.card.ID,
		"category_id": s.category(t, "Comida a domicilio"),
	})
	if netflix.Priority != 20 || uber.Priority != 30 {
		t.Errorf("las reglas nuevas debían ir al final: %d %d", netflix.Priority, uber.Priority)
	}

	// Validaciones.
	cases := map[string]struct {
		body  map[string]any
		field string
	}{
		"sin texto":                {map[string]any{"match_type": "contains", "pattern": "  ", "category_id": coffee}, "pattern"},
		"solo un folio":            {map[string]any{"match_type": "contains", "pattern": "123456", "category_id": coffee}, "pattern"},
		"expresión inválida":       {map[string]any{"match_type": "regex", "pattern": "uber(", "category_id": coffee}, "pattern"},
		"forma desconocida":        {map[string]any{"match_type": "fuzzy", "pattern": "oxxo", "category_id": coffee}, "match_type"},
		"sin categoría":            {map[string]any{"match_type": "contains", "pattern": "oxxo"}, "category_id"},
		"categoría ajena":          {map[string]any{"match_type": "contains", "pattern": "oxxo", "category_id": s.carla.categories(s.negocio)[0].ID}, "category_id"},
		"cuenta ajena":             {map[string]any{"match_type": "contains", "pattern": "oxxo", "category_id": coffee, "account_id": s.saul.accounts(s.ajeno)[0].ID}, "account_id"},
		"persona ajena":            {map[string]any{"match_type": "contains", "pattern": "oxxo", "category_id": coffee, "person_id": s.carla.personOf(s.negocio, s.carlaID)}, "person_id"},
		"prioridad fuera de rango": {map[string]any{"match_type": "contains", "pattern": "oxxo", "category_id": coffee, "priority": 100001}, "priority"},
	}
	for name, test := range cases {
		failure := s.rosa.post(s.base+"/rules", test.body).expectError(http.StatusBadRequest, "validation_failed")
		if failure.Fields[test.field] == "" {
			t.Errorf("%s: debía rechazarse en %s: %+v", name, test.field, failure.Fields)
		}
	}

	// Permisos: el Editor las ve pero no las cambia; alguien de otra familia no las encuentra.
	if got := len(s.luis.rules(s)); got != 3 {
		t.Errorf("el Editor debía ver las 3 reglas: %d", got)
	}
	editorBody := map[string]any{"match_type": "contains", "pattern": "oxxo", "category_id": coffee}
	s.luis.post(s.base+"/rules", editorBody).expectError(http.StatusForbidden, "forbidden")
	s.luis.put(s.base+"/rules/"+starbucks.ID, editorBody).expectError(http.StatusForbidden, "forbidden")
	s.luis.remove(s.base+"/rules/"+starbucks.ID).expectError(http.StatusForbidden, "forbidden")
	s.luis.post(s.base+"/rules/"+starbucks.ID+"/move", map[string]any{"direction": "down"}).expectError(http.StatusForbidden, "forbidden")
	s.luis.post(s.base+"/rules/test", editorBody).expectError(http.StatusForbidden, "forbidden")
	s.saul.get(s.base+"/rules").expectError(http.StatusNotFound, "not_found")
	s.carla.put("/api/v1/spaces/"+s.negocio.ID+"/rules/"+starbucks.ID, editorBody).expectError(http.StatusNotFound, "not_found")

	// Orden: la de Uber sube un lugar; la primera no puede subir más.
	var moved ruleListView
	s.rosa.post(s.base+"/rules/"+uber.ID+"/move", map[string]any{"direction": "up"}).expect(http.StatusOK).decode(&moved)
	if got := rulePatterns(moved.Items); len(got) != 3 || got[0] != "Starbucks" || got[1] != `uber\s*eats` || got[2] != "netflix" {
		t.Errorf("el orden no quedó como se esperaba: %v", got)
	}
	s.rosa.post(s.base+"/rules/"+starbucks.ID+"/move", map[string]any{"direction": "up"}).expect(http.StatusOK).decode(&moved)
	if got := rulePatterns(moved.Items); got[0] != "Starbucks" {
		t.Errorf("la primera regla no debía moverse: %v", got)
	}
	s.rosa.post(s.base+"/rules/"+uber.ID+"/move", map[string]any{"direction": "sideways"}).
		expectError(http.StatusBadRequest, "validation_failed")

	// Edición: llegan todos los datos; la regla conserva su lugar si no se manda la prioridad.
	var edited ruleView
	s.rosa.put(s.base+"/rules/"+netflix.ID, map[string]any{
		"match_type":  "contains",
		"pattern":     "netflix com",
		"category_id": s.category(t, "Suscripciones"),
		"is_business": false,
	}).expect(http.StatusOK).decode(&edited)
	if edited.MatchType != "contains" || edited.Pattern != "netflix com" || edited.Priority != 30 || edited.IsBusiness == nil || *edited.IsBusiness {
		t.Errorf("la edición no quedó como se esperaba: %+v", edited)
	}

	// Borrado: desaparece de la lista; borrarla otra vez ya no la encuentra.
	s.rosa.remove(s.base + "/rules/" + netflix.ID).expect(http.StatusNoContent)
	s.rosa.remove(s.base+"/rules/"+netflix.ID).expectError(http.StatusNotFound, "not_found")
	if got := rulePatterns(s.rosa.rules(s)); len(got) != 2 {
		t.Errorf("debían quedar 2 reglas: %v", got)
	}
}

// TestRulesOnCapture comprueba que las reglas y las palabras clave proponen categoría, persona
// y negocio al capturar sin categoría, que cuentan sus aplicaciones y que la prueba de una
// regla encuentra los movimientos que coinciden.
func TestRulesOnCapture(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	coffee := s.category(t, "Café y antojos")
	delivery := s.category(t, "Comida a domicilio")
	starbucks := s.rosa.newRule(s, map[string]any{
		"match_type":  "contains",
		"pattern":     "starbucks",
		"category_id": coffee,
		"person_id":   s.rosaPerson,
		"is_business": true,
	})
	uber := s.rosa.newRule(s, map[string]any{
		"match_type":  "regex",
		"pattern":     `uber\s*eats`,
		"account_id":  s.card.ID,
		"category_id": delivery,
	})

	// Luis (Editor) captura sin categoría: la regla propone categoría, persona y negocio.
	coffeeRun := s.luis.capture(s, map[string]any{
		"type":         "expense",
		"account_id":   s.cash.ID,
		"amount_cents": 8900,
		"description":  "STARBUCKS COFFEE 0042 SAN PEDRO",
	})
	if coffeeRun.CategoryName != "Café y antojos" || coffeeRun.PersonID == nil || *coffeeRun.PersonID != s.rosaPerson || !coffeeRun.IsBusiness {
		t.Errorf("la regla debía proponer categoría, persona y negocio: %+v", coffeeRun)
	}

	// Lo que se elige gana a la regla, y entonces la regla no cuenta.
	chosen := s.luis.capture(s, map[string]any{
		"type":         "expense",
		"account_id":   s.cash.ID,
		"amount_cents": 8900,
		"description":  "STARBUCKS COFFEE",
		"category_id":  s.category(t, "Supermercado"),
		"is_business":  false,
	})
	if chosen.CategoryName != "Supermercado" || chosen.IsBusiness || chosen.PersonID == nil || *chosen.PersonID != s.luisPerson {
		t.Errorf("la categoría elegida debía ganar a la regla: %+v", chosen)
	}

	// La regla limitada a la tarjeta no aplica en efectivo; en la tarjeta, el plástico pone la
	// persona.
	cashUber := s.rosa.capture(s, map[string]any{
		"type":         "expense",
		"account_id":   s.cash.ID,
		"amount_cents": 21000,
		"description":  "Uber Eats pedido",
	})
	if cashUber.CategoryName != "Sin categoría" {
		t.Errorf("la regla de la tarjeta no debía aplicar en efectivo: %+v", cashUber)
	}
	cardUber := s.rosa.capture(s, map[string]any{
		"type":         "expense",
		"account_id":   s.card.ID,
		"plastic_id":   s.card.Plastics[1].ID,
		"amount_cents": 21000,
		"description":  "UBEREATS MX",
	})
	if cardUber.CategoryName != "Comida a domicilio" || cardUber.PersonID == nil || *cardUber.PersonID != s.luisPerson {
		t.Errorf("la regla de la tarjeta debía aplicar con la persona del plástico: %+v", cardUber)
	}

	// Palabras clave de intereses y comisiones, sin regla del espacio.
	for _, description := range []string{"INTERESES ORDINARIOS DIC", "Comisión por anualidad", "IVA COMISION 0042"} {
		charge := s.rosa.capture(s, map[string]any{
			"type":         "expense",
			"account_id":   s.card.ID,
			"amount_cents": 35000,
			"description":  description,
		})
		if charge.CategoryName != "Intereses y comisiones" {
			t.Errorf("%q debía quedar en «Intereses y comisiones»: %+v", description, charge)
		}
	}
	// Una palabra que solo contiene la clave no cuenta.
	other := s.rosa.capture(s, map[string]any{
		"type":         "expense",
		"account_id":   s.cash.ID,
		"amount_cents": 1000,
		"description":  "INTERESANTE LIBRERIA",
	})
	if other.CategoryName != "Sin categoría" {
		t.Errorf("«INTERESANTE» no debía tomarse como interés: %+v", other)
	}

	// Una regla con categoría de gasto no aplica a un ingreso.
	refundIncome := s.rosa.capture(s, map[string]any{
		"type":         "income",
		"account_id":   s.debit.ID,
		"amount_cents": 8900,
		"description":  "STARBUCKS REEMBOLSO",
	})
	if refundIncome.CategoryID != nil {
		t.Errorf("la regla de gasto no debía aplicar al ingreso: %+v", refundIncome)
	}

	// Aplicaciones contadas.
	hits := map[string]int{}
	for _, rule := range s.rosa.rules(s) {
		hits[rule.ID] = rule.Hits
	}
	if hits[starbucks.ID] != 1 || hits[uber.ID] != 1 {
		t.Errorf("las aplicaciones no se contaron como se esperaba: %v", hits)
	}

	// Una regla con su categoría archivada deja de proponer.
	s.rosa.post(s.base+"/categories/"+delivery+"/archive", nil).expect(http.StatusOK)
	archived := s.rosa.capture(s, map[string]any{
		"type":         "expense",
		"account_id":   s.card.ID,
		"amount_cents": 21000,
		"description":  "UBER EATS",
	})
	if archived.CategoryName != "Sin categoría" {
		t.Errorf("la regla con la categoría archivada no debía aplicar: %+v", archived)
	}

	// La prueba de una regla, sin guardarla, encuentra los movimientos que coinciden.
	var tested ruleTestView
	s.rosa.post(s.base+"/rules/test", map[string]any{"match_type": "contains", "pattern": "Starbucks Coffee"}).
		expect(http.StatusOK).decode(&tested)
	if tested.Scanned < 8 || len(tested.Items) != 2 {
		t.Errorf("la prueba debía encontrar los 2 movimientos de Starbucks Coffee: %d %d", tested.Scanned, len(tested.Items))
	}
	s.rosa.post(s.base+"/rules/test", map[string]any{"match_type": "regex", "pattern": "(", "category_id": coffee}).
		expectError(http.StatusBadRequest, "validation_failed")
}

// TestLearnedRules comprueba «¿aplicar a futuros?»: el Titular crea desde un movimiento la regla
// de su comercio, que va antes que las demás y se actualiza si se corrige otra vez.
func TestLearnedRules(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	restaurants := s.category(t, "Restaurantes")
	s.rosa.newRule(s, map[string]any{"match_type": "contains", "pattern": "tacos", "category_id": s.category(t, "Supermercado")})

	meal := s.rosa.capture(s, map[string]any{
		"type":         "expense",
		"account_id":   s.cash.ID,
		"amount_cents": 32000,
		"description":  "CLIP*Tacos El Güero 7781",
		"category_id":  restaurants,
	})
	var learned ruleView
	s.rosa.post(s.base+"/rules/learn", map[string]any{"transaction_id": meal.ID}).expect(http.StatusOK).decode(&learned)
	if learned.CreatedFrom != "learned" || learned.MatchType != "contains" || learned.Pattern != "TACOS EL GUERO" || learned.CategoryID != restaurants {
		t.Errorf("la regla aprendida no quedó como se esperaba: %+v", learned)
	}
	if got := rulePatterns(s.rosa.rules(s)); len(got) != 2 || got[0] != "TACOS EL GUERO" {
		t.Errorf("la regla aprendida debía ir primero: %v", got)
	}

	// El siguiente movimiento del mismo comercio se propone en su categoría.
	again := s.luis.capture(s, map[string]any{
		"type":         "expense",
		"account_id":   s.cash.ID,
		"amount_cents": 28000,
		"description":  "CLIP*TACOS EL GUERO 9912",
	})
	if again.CategoryName != "Restaurantes" {
		t.Errorf("el mismo comercio debía quedar en Restaurantes: %+v", again)
	}

	// Aprender de otro movimiento del mismo comercio cambia la categoría de la misma regla.
	edit := map[string]any{
		"type":         "expense",
		"account_id":   s.cash.ID,
		"date":         again.Date,
		"amount_cents": 28000,
		"description":  again.Description,
		"category_id":  s.category(t, "Comida a domicilio"),
	}
	s.rosa.put(s.base+"/transactions/"+again.ID, edit).expect(http.StatusOK)
	var relearned ruleView
	s.rosa.post(s.base+"/rules/learn", map[string]any{"transaction_id": again.ID}).expect(http.StatusOK).decode(&relearned)
	if relearned.ID != learned.ID || relearned.CategoryName != "Comida a domicilio" {
		t.Errorf("debía actualizarse la misma regla aprendida: %+v", relearned)
	}
	if got := len(s.rosa.rules(s)); got != 2 {
		t.Errorf("no debía crearse otra regla: %d", got)
	}

	// Solo el Titular; no de un movimiento sin comercio ni de una transferencia.
	s.luis.post(s.base+"/rules/learn", map[string]any{"transaction_id": meal.ID}).expectError(http.StatusForbidden, "forbidden")
	blank := s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 500})
	s.rosa.post(s.base+"/rules/learn", map[string]any{"transaction_id": blank.ID}).expectError(http.StatusConflict, "conflict")
	var transfer transferView
	s.rosa.post(s.base+"/transfers", map[string]any{
		"from_account_id": s.debit.ID,
		"to_account_id":   s.cash.ID,
		"amount_cents":    50000,
		"description":     "Retiro cajero Banorte",
	}).expect(http.StatusCreated).decode(&transfer)
	s.rosa.post(s.base+"/rules/learn", map[string]any{"transaction_id": transfer.From.ID}).expectError(http.StatusConflict, "conflict")
	s.rosa.post(s.base+"/rules/learn", map[string]any{"transaction_id": "no-existe"}).expectError(http.StatusNotFound, "not_found")
}

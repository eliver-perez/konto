package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// plasticView es un plástico de tarjeta como lo devuelve la API.
type plasticView struct {
	ID           string     `json:"id"`
	AccountID    string     `json:"account_id"`
	PersonID     string     `json:"person_id"`
	PersonName   string     `json:"person_name"`
	Last4        *string    `json:"last4"`
	IsAdditional bool       `json:"is_additional"`
	Label        *string    `json:"label"`
	ArchivedAt   *time.Time `json:"archived_at"`
}

// ledgerAccountView es una cuenta de un espacio (débito, efectivo o tarjeta) como la devuelve la API.
type ledgerAccountView struct {
	ID                  string        `json:"id"`
	Kind                string        `json:"kind"`
	Name                string        `json:"name"`
	BankID              *string       `json:"bank_id"`
	BankName            string        `json:"bank_name"`
	BankOtherName       *string       `json:"bank_other_name"`
	Last4               *string       `json:"last4"`
	Currency            string        `json:"currency"`
	OpeningBalanceCents int64         `json:"opening_balance_cents"`
	OpeningDate         string        `json:"opening_date"`
	OwnerPersonID       *string       `json:"owner_person_id"`
	Color               string        `json:"color"`
	CreditLimitCents    *int64        `json:"credit_limit_cents"`
	StatementDay        *int          `json:"statement_day"`
	PaymentDueRule      *string       `json:"payment_due_rule"`
	PaymentDueDays      *int          `json:"payment_due_days"`
	PaymentDueDay       *int          `json:"payment_due_day"`
	ArchivedAt          *time.Time    `json:"archived_at"`
	BalanceCents        int64         `json:"balance_cents"`
	Plastics            []plasticView `json:"plastics"`
}

// categoryView es una categoría como la devuelve la API.
type categoryView struct {
	ID         string     `json:"id"`
	ParentID   *string    `json:"parent_id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	Color      string     `json:"color"`
	Icon       *string    `json:"icon"`
	IsSystem   bool       `json:"is_system"`
	SystemKey  *string    `json:"system_key"`
	SortOrder  int        `json:"sort_order"`
	ArchivedAt *time.Time `json:"archived_at"`
}

// accounts pide las cuentas de un espacio.
func (b *browser) accounts(space spaceView) []ledgerAccountView {
	b.f.t.Helper()
	var list struct {
		Items []ledgerAccountView `json:"items"`
	}
	b.get("/api/v1/spaces/" + space.ID + "/accounts").expect(http.StatusOK).decode(&list)
	return list.Items
}

// categories pide las categorías de un espacio.
func (b *browser) categories(space spaceView) []categoryView {
	b.f.t.Helper()
	var list struct {
		Items []categoryView `json:"items"`
	}
	b.get("/api/v1/spaces/" + space.ID + "/categories").expect(http.StatusOK).decode(&list)
	return list.Items
}

// personOf devuelve el identificador de la persona de un usuario en un espacio.
func (b *browser) personOf(space spaceView, userID string) string {
	b.f.t.Helper()
	var people peopleView
	b.get("/api/v1/spaces/" + space.ID + "/people").expect(http.StatusOK).decode(&people)
	for _, person := range people.Items {
		if person.UserID == userID {
			return person.ID
		}
	}
	b.f.t.Fatalf("el usuario %s no tiene persona en %s", userID, space.Name)
	return ""
}

// bankID devuelve el identificador de un banco del catálogo por su nombre corto.
func (b *browser) bankID(shortName string) string {
	b.f.t.Helper()
	var catalog catalogView
	b.get("/api/v1/catalog").expect(http.StatusOK).decode(&catalog)
	for _, bank := range catalog.Banks {
		if bank.ShortName == shortName {
			return bank.ID
		}
	}
	b.f.t.Fatalf("no está el banco %s en el catálogo", shortName)
	return ""
}

// categoryNamed busca una categoría por nombre en una lista.
func categoryNamed(t *testing.T, categories []categoryView, name string) categoryView {
	t.Helper()
	for _, category := range categories {
		if category.Name == name {
			return category
		}
	}
	t.Fatalf("no está la categoría %q", name)
	return categoryView{}
}

// TestSpaceAccounts recorre las cuentas y tarjetas de un espacio: lo que trae de inicio, altas
// con sus validaciones, tarjetas con plásticos, edición, archivo, permisos y bitácora.
func TestSpaceAccounts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newFamily()
	base := "/api/v1/spaces/" + h.casa.ID + "/accounts"
	rosaPerson := h.rosa.personOf(h.casa, h.rosaID)
	luisPerson := h.rosa.personOf(h.casa, h.luisID)
	bbva := h.rosa.bankID("BBVA")
	amex := h.rosa.bankID("Amex")

	// De inicio, la cuenta Efectivo en la moneda del espacio.
	accounts := h.rosa.accounts(h.casa)
	if len(accounts) != 1 || accounts[0].Kind != "cash" || accounts[0].Name != "Efectivo" || accounts[0].Currency != "MXN" || len(accounts[0].Plastics) != 0 {
		t.Fatalf("el espacio debía empezar con la cuenta Efectivo: %+v", accounts)
	}
	cash := accounts[0]

	// Débito con banco del catálogo: la moneda y el color se ponen solos.
	var debit ledgerAccountView
	h.rosa.post(base, map[string]any{
		"kind":                  "debit",
		"name":                  "Nómina",
		"bank_id":               bbva,
		"last4":                 "1234",
		"opening_balance_cents": 1500000,
		"opening_date":          "2026-12-01",
	}).expect(http.StatusCreated).decode(&debit)
	if debit.Currency != "MXN" || debit.BankName != "BBVA" || debit.Color == "" || debit.Color == cash.Color || debit.OpeningDate != "2026-12-01" {
		t.Fatalf("la cuenta de débito no quedó como se esperaba: %+v", debit)
	}
	if debit.StatementDay != nil || debit.PaymentDueRule != nil || debit.CreditLimitCents != nil {
		t.Errorf("una cuenta de débito no lleva datos de tarjeta: %+v", debit)
	}
	failure := h.rosa.post(base, map[string]any{"kind": "debit", "name": "nómina"}).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["name"] == "" {
		t.Errorf("un nombre repetido debía rechazarse: %+v", failure)
	}
	failure = h.rosa.post(base, map[string]any{
		"kind":            "cash",
		"name":            "Caja chica",
		"bank_other_name": "Banco X",
		"last4":           "12",
		"statement_day":   5,
		"opening_date":    "2999-01-01",
	}).expectError(http.StatusBadRequest, "validation_failed")
	for _, field := range []string{"bank_id", "last4", "statement_day", "opening_date"} {
		if failure.Fields[field] == "" {
			t.Errorf("el efectivo debía rechazar %s: %+v", field, failure.Fields)
		}
	}
	failure = h.rosa.post(base, map[string]any{"kind": "ahorro", "name": "Ahorro", "currency": "XXX", "color": "dorado"}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["kind"] == "" || failure.Fields["currency"] == "" || failure.Fields["color"] == "" {
		t.Errorf("debían señalarse la clase, la moneda y el color: %+v", failure.Fields)
	}

	// Tarjeta de crédito: sin ciclo no se acepta; con ciclo y plásticos, sí.
	failure = h.rosa.post(base, map[string]any{"kind": "credit_card", "name": "Amex"}).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["statement_day"] == "" || failure.Fields["payment_due_rule"] == "" {
		t.Errorf("una tarjeta exige el día de corte y la regla del pago: %+v", failure.Fields)
	}
	failure = h.rosa.post(base, map[string]any{
		"kind":             "credit_card",
		"name":             "Amex",
		"statement_day":    15,
		"payment_due_rule": "fixed_day",
		"payment_due_day":  3,
		"plastics": []map[string]any{
			{"person_id": rosaPerson},
			{"person_id": luisPerson},
		},
	}).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["plastics"] == "" {
		t.Errorf("una tarjeta tiene un solo plástico titular: %+v", failure.Fields)
	}
	var card ledgerAccountView
	h.rosa.post(base, map[string]any{
		"kind":               "credit_card",
		"name":               "Amex Oro",
		"bank_id":            amex,
		"last4":              "1001",
		"credit_limit_cents": 5000000,
		"statement_day":      15,
		"payment_due_rule":   "days_after_statement",
		"payment_due_days":   20,
		"plastics": []map[string]any{
			{"person_id": luisPerson, "last4": "1002", "is_additional": true, "label": "Adicional de Luis"},
			{"person_id": rosaPerson, "last4": "1001"},
		},
	}).expect(http.StatusCreated).decode(&card)
	if card.StatementDay == nil || *card.StatementDay != 15 || card.PaymentDueDays == nil || *card.PaymentDueDays != 20 || card.PaymentDueDay != nil {
		t.Fatalf("la tarjeta no guardó su ciclo: %+v", card)
	}
	if len(card.Plastics) != 2 || card.Plastics[0].IsAdditional || card.Plastics[0].PersonID != rosaPerson || !card.Plastics[1].IsAdditional {
		t.Fatalf("la tarjeta debía traer sus plásticos, primero el titular: %+v", card.Plastics)
	}
	h.rosa.post(base, map[string]any{
		"kind":     "debit",
		"name":     "Ahorro",
		"plastics": []map[string]any{{"person_id": rosaPerson}},
	}).expectError(http.StatusBadRequest, "validation_failed")

	// Un banco que se desactiva en el catálogo no se ofrece para cuentas nuevas, pero la cuenta
	// que ya lo usa lo conserva al editarse.
	h.admin.do(http.MethodPatch, "/api/v1/admin/catalog/banks/"+bbva, map[string]any{"active": false}).expect(http.StatusOK)
	failure = h.rosa.post(base, map[string]any{"kind": "debit", "name": "Otra", "bank_id": bbva}).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["bank_id"] == "" {
		t.Errorf("un banco inactivo no debía aceptarse en una cuenta nueva: %+v", failure)
	}
	h.rosa.put(base+"/"+debit.ID, map[string]any{
		"name":                  "Nómina BBVA",
		"bank_id":               bbva,
		"last4":                 "1234",
		"opening_balance_cents": 1450000,
		"opening_date":          "2026-12-01",
		"color":                 debit.Color,
	}).expect(http.StatusOK).decode(&debit)
	if debit.Name != "Nómina BBVA" || debit.OpeningBalanceCents != 1450000 || debit.BankName != "BBVA" {
		t.Fatalf("la edición no quedó: %+v", debit)
	}
	var other ledgerAccountView
	h.rosa.post(base, map[string]any{"kind": "debit", "name": "Ahorro", "bank_other_name": " Caja   Popular "}).
		expect(http.StatusCreated).decode(&other)
	if other.BankName != "Caja Popular" || other.BankID != nil {
		t.Errorf("un banco escrito a mano debía guardarse limpio: %+v", other)
	}

	// Permisos: el Editor ve las cuentas pero no las configura; quien no tiene rol no las ve.
	if len(h.luis.accounts(h.casa)) != 4 {
		t.Errorf("el Editor debía ver las cuatro cuentas")
	}
	h.luis.post(base, map[string]any{"kind": "cash", "name": "Mío"}).expectError(http.StatusForbidden, "forbidden")
	h.luis.post(base+"/"+debit.ID+"/archive", nil).expectError(http.StatusForbidden, "forbidden")
	h.carla.get(base).expectError(http.StatusNotFound, "not_found")
	h.saul.get(base+"/"+debit.ID).expectError(http.StatusNotFound, "not_found")
	h.rosa.get("/api/v1/spaces/"+h.casa.ID+"/accounts/"+h.saul.accounts(h.ajeno)[0].ID).expectError(http.StatusNotFound, "not_found")

	// Archivo: la archivada va al final, no se edita y libera su nombre.
	h.rosa.post(base+"/"+other.ID+"/archive", nil).expect(http.StatusOK).decode(&other)
	if other.ArchivedAt == nil {
		t.Fatalf("la cuenta debía quedar archivada")
	}
	if accounts := h.rosa.accounts(h.casa); accounts[len(accounts)-1].ID != other.ID {
		t.Errorf("la cuenta archivada debía ir al final: %+v", accounts)
	}
	h.rosa.put(base+"/"+other.ID, map[string]any{"name": "Ahorro 2"}).expectError(http.StatusConflict, "conflict")
	h.rosa.post(base, map[string]any{"kind": "debit", "name": "Ahorro"}).expect(http.StatusCreated)
	failure = h.rosa.post(base+"/"+other.ID+"/restore", nil).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["name"] == "" {
		t.Errorf("restaurar una cuenta cuyo nombre ya se usa debía rechazarse: %+v", failure)
	}

	// Plásticos: uno más, un segundo titular no, y la persona tiene que ser del espacio.
	plastics := base + "/" + card.ID + "/plastics"
	carlaInNegocio := h.carla.personOf(h.negocio, h.carlaID)
	failure = h.rosa.post(plastics, map[string]any{"person_id": carlaInNegocio, "is_additional": true}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["person_id"] == "" {
		t.Errorf("una persona de otro espacio no debía aceptarse: %+v", failure)
	}
	h.rosa.post(plastics, map[string]any{"person_id": luisPerson}).expectError(http.StatusBadRequest, "validation_failed")
	h.rosa.post(base+"/"+debit.ID+"/plastics", map[string]any{"person_id": rosaPerson}).expectError(http.StatusConflict, "conflict")
	holder := card.Plastics[0]
	h.rosa.post(plastics+"/"+holder.ID+"/archive", nil).expect(http.StatusOK)
	var replacement plasticView
	h.rosa.post(plastics, map[string]any{"person_id": rosaPerson, "last4": "2001"}).expect(http.StatusCreated).decode(&replacement)
	h.rosa.post(plastics+"/"+holder.ID+"/restore", nil).expectError(http.StatusBadRequest, "validation_failed")
	h.rosa.put(plastics+"/"+replacement.ID, map[string]any{"person_id": rosaPerson, "last4": "2001", "label": "Reposición"}).
		expect(http.StatusOK).decode(&replacement)
	if replacement.Label == nil || *replacement.Label != "Reposición" {
		t.Errorf("la etiqueta del plástico no quedó: %+v", replacement)
	}
	h.rosa.put(base+"/"+debit.ID+"/plastics/"+replacement.ID, map[string]any{"person_id": rosaPerson}).
		expectError(http.StatusNotFound, "not_found")

	// Bitácora del espacio: cada cambio con el nombre de lo afectado.
	var page spaceAuditPage
	h.rosa.get("/api/v1/spaces/" + h.casa.ID + "/audit?entity=account").expect(http.StatusOK).decode(&page)
	actions := []string{}
	for _, item := range page.Items {
		actions = append(actions, item.Action+":"+item.Target)
	}
	expected := "account.created:Ahorro account.archived:Ahorro account.created:Ahorro account.updated:Nómina BBVA account.created:Amex Oro account.created:Nómina BBVA"
	if strings.Join(actions, " ") != expected {
		t.Errorf("la bitácora de cuentas no es la esperada:\n%s\n%s", strings.Join(actions, " "), expected)
	}
	for _, item := range page.Items {
		if item.Action != "account.updated" {
			continue
		}
		var after map[string]any
		if err := json.Unmarshal(item.After, &after); err != nil || len(after) != 2 || after["name"] != "Nómina BBVA" {
			t.Errorf("la edición debía guardar solo lo que cambió: %s", item.After)
		}
	}
	h.rosa.get("/api/v1/spaces/" + h.casa.ID + "/audit?action=plastic.updated").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 1 || !strings.HasPrefix(page.Items[0].Target, "Amex Oro · ") {
		t.Errorf("el cambio al plástico debía nombrar la tarjeta y la persona: %+v", page.Items)
	}
}

// TestSpaceCategories recorre las categorías de un espacio: las iniciales, altas en dos niveles
// con sus validaciones, edición, archivo y restauración, permisos y bitácora.
func TestSpaceCategories(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	h := f.newFamily()
	base := "/api/v1/spaces/" + h.casa.ID + "/categories"

	categories := h.rosa.categories(h.casa)
	if len(categories) != 42 || categories[0].Kind != "expense" || categories[len(categories)-1].Kind != "income" {
		t.Fatalf("el espacio debía empezar con las 42 categorías iniciales, primero las de gasto: %d", len(categories))
	}
	unrecorded := categoryNamed(t, categories, "Sin registrar")
	if !unrecorded.IsSystem || unrecorded.SystemKey == nil || *unrecorded.SystemKey != "unrecorded" {
		t.Errorf("«Sin registrar» debía ser de sistema: %+v", unrecorded)
	}
	payroll := categoryNamed(t, categories, "Sueldo u honorarios")
	transport := categoryNamed(t, categories, "Transporte")
	gasoline := categoryNamed(t, categories, "Gasolina")

	// Alta en el primer nivel, al final de las de gasto (antes de las de sistema), y una
	// subcategoría que toma el color de su madre.
	var sports categoryView
	h.rosa.post(base, map[string]any{"kind": "expense", "name": "Deportes", "icon": "dumbbell"}).
		expect(http.StatusCreated).decode(&sports)
	if sports.ParentID != nil || sports.SortOrder != 170 || sports.Color == "" || sports.Icon == nil || *sports.Icon != "dumbbell" {
		t.Fatalf("la categoría nueva no quedó como se esperaba: %+v", sports)
	}
	var gym categoryView
	h.rosa.post(base, map[string]any{"kind": "expense", "name": "Gimnasio", "parent_id": sports.ID}).
		expect(http.StatusCreated).decode(&gym)
	if gym.ParentID == nil || *gym.ParentID != sports.ID || gym.Color != sports.Color || gym.SortOrder != 10 {
		t.Fatalf("la subcategoría no quedó como se esperaba: %+v", gym)
	}

	// Validaciones: dos niveles, mismo tipo, sin colgar de las de sistema, nombres únicos por nivel.
	for name, body := range map[string]map[string]any{
		"tercer nivel":          {"kind": "expense", "name": "Pesas", "parent_id": gym.ID},
		"madre de otro tipo":    {"kind": "expense", "name": "Bonos", "parent_id": payroll.ID},
		"madre de sistema":      {"kind": "expense", "name": "Varios", "parent_id": unrecorded.ID},
		"madre de otro espacio": {"kind": "expense", "name": "Ajena", "parent_id": h.saul.categories(h.ajeno)[0].ID},
	} {
		failure := h.rosa.post(base, body).expectError(http.StatusBadRequest, "validation_failed")
		if failure.Fields["parent_id"] == "" {
			t.Errorf("%s: debía rechazarse en parent_id: %+v", name, failure.Fields)
		}
	}
	failure := h.rosa.post(base, map[string]any{"kind": "gasto", "name": " ", "icon": "cohete", "color": "dorado", "sort_order": -5}).
		expectError(http.StatusBadRequest, "validation_failed")
	if len(failure.Fields) != 5 {
		t.Errorf("debían señalarse el tipo, el nombre, el ícono, el color y la posición: %+v", failure.Fields)
	}
	h.rosa.post(base, map[string]any{"kind": "expense", "name": "supermercado"}).expectError(http.StatusBadRequest, "validation_failed")
	h.rosa.post(base, map[string]any{"kind": "expense", "name": "Supermercado", "parent_id": sports.ID}).expect(http.StatusCreated)
	h.rosa.post(base, map[string]any{"kind": "income", "name": "Supermercado"}).expect(http.StatusCreated)

	// Edición: renombrar, mover de nivel; una categoría con subcategorías no baja de nivel y las
	// de sistema se quedan arriba.
	var renamed categoryView
	h.rosa.put(base+"/"+sports.ID, map[string]any{"name": "Deporte y salud", "icon": "dumbbell"}).
		expect(http.StatusOK).decode(&renamed)
	if renamed.Name != "Deporte y salud" || renamed.Color != sports.Color || renamed.SortOrder != sports.SortOrder {
		t.Errorf("renombrar debía conservar el color y la posición: %+v", renamed)
	}
	failure = h.rosa.put(base+"/"+sports.ID, map[string]any{"name": "Deporte y salud", "parent_id": transport.ID}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["parent_id"] == "" {
		t.Errorf("una categoría con subcategorías no debía volverse subcategoría: %+v", failure)
	}
	h.rosa.put(base+"/"+unrecorded.ID, map[string]any{"name": "Sin registrar", "parent_id": transport.ID}).
		expectError(http.StatusBadRequest, "validation_failed")
	var moved categoryView
	h.rosa.put(base+"/"+gasoline.ID, map[string]any{"name": "Gasolina", "parent_id": sports.ID}).
		expect(http.StatusOK).decode(&moved)
	if moved.ParentID == nil || *moved.ParentID != sports.ID || moved.SortOrder != 30 {
		t.Errorf("la subcategoría movida debía quedar al final de su nueva madre: %+v", moved)
	}

	// Archivo: no las de sistema, no una madre con hijas en uso; una hija no se restaura con su
	// madre archivada.
	h.rosa.post(base+"/"+unrecorded.ID+"/archive", nil).expectError(http.StatusConflict, "conflict")
	h.rosa.post(base+"/"+sports.ID+"/archive", nil).expectError(http.StatusConflict, "conflict")
	for _, category := range h.rosa.categories(h.casa) {
		if category.ParentID != nil && *category.ParentID == sports.ID {
			h.rosa.post(base+"/"+category.ID+"/archive", nil).expect(http.StatusOK)
		}
	}
	h.rosa.post(base+"/"+sports.ID+"/archive", nil).expect(http.StatusOK)
	h.rosa.put(base+"/"+sports.ID, map[string]any{"name": "Otra"}).expectError(http.StatusConflict, "conflict")
	h.rosa.post(base+"/"+gym.ID+"/restore", nil).expectError(http.StatusConflict, "conflict")
	h.rosa.post(base+"/"+sports.ID+"/restore", nil).expect(http.StatusOK)
	h.rosa.post(base+"/"+gym.ID+"/restore", nil).expect(http.StatusOK)

	// Permisos.
	if len(h.luis.categories(h.negocio)) != 42 {
		t.Errorf("el Lector debía ver las categorías del espacio")
	}
	h.luis.post(base, map[string]any{"kind": "expense", "name": "Mía"}).expectError(http.StatusForbidden, "forbidden")
	h.luis.put(base+"/"+sports.ID, map[string]any{"name": "Mía"}).expectError(http.StatusForbidden, "forbidden")
	h.carla.get(base).expectError(http.StatusNotFound, "not_found")
	h.rosa.put("/api/v1/spaces/"+h.casa.ID+"/categories/"+h.saul.categories(h.ajeno)[0].ID, map[string]any{"name": "Mía"}).
		expectError(http.StatusNotFound, "not_found")

	// Bitácora: el alta guarda el tipo; la edición, solo lo que cambió.
	var page spaceAuditPage
	h.rosa.get("/api/v1/spaces/" + h.casa.ID + "/audit?entity=category&action=category.updated").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 2 || page.Items[1].Target != "Deporte y salud" || page.Items[0].Target != "Gasolina" {
		t.Fatalf("debían verse las dos ediciones de categorías: %+v", page.Items)
	}
	if !strings.Contains(string(page.Items[1].Before), `"name":"Deportes"`) || strings.Contains(string(page.Items[1].After), "color") {
		t.Errorf("la edición debía guardar solo el nombre: %s → %s", page.Items[1].Before, page.Items[1].After)
	}
}

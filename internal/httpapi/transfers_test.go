package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

// transferView es una transferencia como la devuelve la API.
type transferView struct {
	ID      string          `json:"id"`
	Kind    string          `json:"kind"`
	From    transactionView `json:"from"`
	To      transactionView `json:"to"`
	CanEdit bool            `json:"can_edit"`
}

// TestTransfers recorre las transferencias, los pagos de tarjeta y los retiros de efectivo:
// dos patas que se capturan, cambian, borran y restauran juntas (secciones 8.1 y 9.4).
func TestTransfers(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	transfers := s.base + "/transfers"

	// Retiro en cajero: de la cuenta de débito al efectivo.
	var withdrawal transferView
	s.rosa.post(transfers, map[string]any{
		"from_account_id": s.debit.ID,
		"to_account_id":   s.cash.ID,
		"amount_cents":    200000,
		"date":            "2026-12-02",
		"description":     "Cajero BBVA",
	}).expect(http.StatusCreated).decode(&withdrawal)
	if withdrawal.Kind != "cash_withdrawal" || !withdrawal.CanEdit {
		t.Fatalf("de débito a efectivo es un retiro: %+v", withdrawal)
	}
	from, to := withdrawal.From, withdrawal.To
	if from.AccountID != s.debit.ID || from.Direction != "out" || to.AccountID != s.cash.ID || to.Direction != "in" ||
		from.Type != "transfer" || to.Type != "transfer" || from.AmountCents != 200000 || to.AmountCents != 200000 {
		t.Fatalf("las dos patas del retiro no quedaron como se esperaba: %+v / %+v", from, to)
	}
	if from.CategoryID != nil || from.PersonID != nil || from.CounterpartAccountName != "Efectivo" || to.CounterpartAccountName != "Nómina" {
		t.Errorf("una transferencia no lleva categoría ni persona y cada pata nombra la otra cuenta: %+v / %+v", from, to)
	}

	// Pago de tarjeta: las patas son card_payment.
	var payment transferView
	s.rosa.post(transfers, map[string]any{"from_account_id": s.debit.ID, "to_account_id": s.card.ID, "amount_cents": 350000}).
		expect(http.StatusCreated).decode(&payment)
	if payment.Kind != "card_payment" || payment.From.Type != "card_payment" || payment.To.Type != "card_payment" || payment.From.Date != "2026-12-14" {
		t.Errorf("de débito a tarjeta es un pago de tarjeta, con fecha de hoy: %+v", payment)
	}

	// Validaciones.
	cases := map[string]struct {
		body  map[string]any
		field string
	}{
		"misma cuenta":           {map[string]any{"from_account_id": s.cash.ID, "to_account_id": s.cash.ID, "amount_cents": 100}, "to_account_id"},
		"sin origen":             {map[string]any{"to_account_id": s.cash.ID, "amount_cents": 100}, "from_account_id"},
		"sin importe":            {map[string]any{"from_account_id": s.debit.ID, "to_account_id": s.cash.ID}, "amount_cents"},
		"antes de abrir":         {map[string]any{"from_account_id": s.debit.ID, "to_account_id": s.cash.ID, "amount_cents": 100, "date": "2026-10-01"}, "date"},
		"cuenta de otro espacio": {map[string]any{"from_account_id": s.debit.ID, "to_account_id": s.saul.accounts(s.ajeno)[0].ID, "amount_cents": 100}, "to_account_id"},
	}
	for name, test := range cases {
		failure := s.rosa.post(transfers, test.body).expectError(http.StatusBadRequest, "validation_failed")
		if failure.Fields[test.field] == "" {
			t.Errorf("%s: debía rechazarse en %s: %+v", name, test.field, failure.Fields)
		}
	}

	// Entre monedas distintas: cada pata guarda el importe de la otra y su tipo de cambio.
	var dollars ledgerAccountView
	s.rosa.post(s.base+"/accounts", map[string]any{"kind": "debit", "name": "Dólares", "currency": "USD", "opening_date": "2026-11-01"}).
		expect(http.StatusCreated).decode(&dollars)
	failure := s.rosa.post(transfers, map[string]any{"from_account_id": s.debit.ID, "to_account_id": dollars.ID, "amount_cents": 172500}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["to_amount_cents"] == "" {
		t.Errorf("entre monedas distintas hace falta lo que entró: %+v", failure.Fields)
	}
	var exchange transferView
	s.rosa.post(transfers, map[string]any{"from_account_id": s.debit.ID, "to_account_id": dollars.ID, "amount_cents": 172500, "to_amount_cents": 10000}).
		expect(http.StatusCreated).decode(&exchange)
	if exchange.To.AmountCents != 10000 || exchange.To.OriginalCurrency == nil || *exchange.To.OriginalCurrency != "MXN" ||
		*exchange.To.ExchangeRate != "0.057971" || *exchange.From.OriginalCurrency != "USD" || *exchange.From.ExchangeRate != "17.250000" {
		t.Errorf("las patas entre monedas no quedaron como se esperaba: %+v / %+v", exchange.From, exchange.To)
	}

	// Una pata no se edita sola; la transferencia se edita completa y no cambia de clase.
	s.rosa.put(s.base+"/transactions/"+from.ID, map[string]any{"type": "expense", "account_id": s.debit.ID, "amount_cents": 1}).
		expectError(http.StatusConflict, "conflict")
	s.rosa.put(transfers+"/"+withdrawal.ID, map[string]any{
		"from_account_id": s.debit.ID,
		"to_account_id":   s.cash.ID,
		"amount_cents":    250000,
		"date":            "2026-12-02",
		"description":     "Cajero BBVA",
	}).expect(http.StatusOK).decode(&withdrawal)
	if withdrawal.From.AmountCents != 250000 || withdrawal.To.AmountCents != 250000 {
		t.Errorf("las dos patas debían cambiar juntas: %+v", withdrawal)
	}
	failure = s.rosa.put(transfers+"/"+withdrawal.ID, map[string]any{"from_account_id": s.debit.ID, "to_account_id": s.card.ID, "amount_cents": 250000}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["to_account_id"] == "" {
		t.Errorf("cambiar a una tarjeta cambiaría la clase: %+v", failure.Fields)
	}

	// Borrar una pata borra las dos; restaurar la transferencia las restaura.
	s.rosa.remove(s.base + "/transactions/" + withdrawal.To.ID).expect(http.StatusOK)
	s.rosa.get(transfers + "/" + withdrawal.ID).expect(http.StatusOK).decode(&withdrawal)
	if withdrawal.From.DeletedAt == nil || withdrawal.To.DeletedAt == nil {
		t.Fatalf("las dos patas debían quedar borradas: %+v", withdrawal)
	}
	if page := s.rosa.list(s, "type=transfer"); len(page.Items) != 4 {
		t.Errorf("solo debían quedar las patas del pago y del cambio de moneda: %d", len(page.Items))
	}
	s.rosa.put(transfers+"/"+withdrawal.ID, map[string]any{"from_account_id": s.debit.ID, "to_account_id": s.cash.ID, "amount_cents": 1}).
		expectError(http.StatusConflict, "conflict")
	s.rosa.post(transfers+"/"+withdrawal.ID+"/restore", nil).expect(http.StatusOK).decode(&withdrawal)
	if withdrawal.From.DeletedAt != nil || withdrawal.To.DeletedAt != nil {
		t.Errorf("las dos patas debían quedar restauradas")
	}

	// Permisos: el Editor captura las suyas y no toca las de Rosa; el Lector no captura.
	var luisTransfer transferView
	s.luis.post(transfers, map[string]any{"from_account_id": s.cash.ID, "to_account_id": s.debit.ID, "amount_cents": 5000}).
		expect(http.StatusCreated).decode(&luisTransfer)
	if luisTransfer.Kind != "transfer" || !luisTransfer.CanEdit {
		t.Errorf("de efectivo a débito es una transferencia, y Luis la puede editar: %+v", luisTransfer)
	}
	s.luis.remove(transfers+"/"+payment.ID).expectError(http.StatusForbidden, "forbidden")
	s.luis.remove(s.base+"/transactions/"+payment.From.ID).expectError(http.StatusForbidden, "forbidden")
	s.luis.remove(transfers + "/" + luisTransfer.ID).expect(http.StatusOK)
	negocioCash := s.carla.accounts(s.negocio)[0]
	s.luis.post("/api/v1/spaces/"+s.negocio.ID+"/transfers", map[string]any{"from_account_id": negocioCash.ID, "to_account_id": negocioCash.ID, "amount_cents": 1}).
		expectError(http.StatusForbidden, "forbidden")
	s.carla.get(transfers+"/"+payment.ID).expectError(http.StatusNotFound, "not_found")

	// La historia de una pata trae la de su transferencia.
	var detail transactionDetailView
	s.luis.get(s.base + "/transactions/" + withdrawal.From.ID).expect(http.StatusOK).decode(&detail)
	actions := []string{}
	for _, entry := range detail.History {
		actions = append(actions, entry.Action)
	}
	if len(actions) != 4 || actions[0] != "transfer.restored" || actions[3] != "transfer.created" {
		t.Fatalf("la historia de la pata debía traer la de la transferencia: %v", actions)
	}
	var changed map[string]any
	if err := json.Unmarshal(detail.History[2].After, &changed); err != nil || len(changed) != 2 {
		t.Errorf("la edición solo cambió los dos importes: %s", detail.History[2].After)
	}
	var page spaceAuditPage
	s.rosa.get(s.base + "/audit?entity=transfer&action=transfer.created").expect(http.StatusOK).decode(&page)
	if len(page.Items) != 4 || page.Items[3].Target != "Cajero BBVA" {
		t.Errorf("la bitácora del espacio debía nombrar cada transferencia: %+v", page.Items)
	}
}

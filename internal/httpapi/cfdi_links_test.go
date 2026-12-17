package httpapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/synth"
)

// Pruebas de las ligas de CFDI de la etapa 8 (D-079): una factura con varios pagos, un movimiento
// con varias facturas, complementos que saldan varias facturas, parcialidades, pagos en otra moneda
// y el aviso de un saldo anterior que no cuadra.

// cfdiAllocationView es el reparto de un movimiento entre facturas, como lo devuelve la API.
type cfdiAllocationView struct {
	Transaction struct {
		ID          string `json:"id"`
		AmountCents int64  `json:"amount_cents"`
		FreeCents   int64  `json:"free_cents"`
	} `json:"transaction"`
	ComplementLinks []cfdiLinkView `json:"complement_links"`
	ComplementCents int64          `json:"complement_cents"`
	RoomCents       int64          `json:"room_cents"`
	Invoices        []struct {
		Document         cfdiView `json:"document"`
		Label            string   `json:"label"`
		Selected         bool     `json:"selected"`
		AvailableCents   int64    `json:"available_cents"`
		AppliedCents     int64    `json:"applied_cents"`
		TransactionCents int64    `json:"transaction_cents"`
		Rate             *string  `json:"rate"`
	} `json:"invoices"`
	AssignedCents   int64 `json:"assigned_cents"`
	UnassignedCents int64 `json:"unassigned_cents"`
}

// selectedLabels son las facturas elegidas del reparto, con lo aplicado a cada una.
func (view cfdiAllocationView) selectedLabels() map[string]int64 {
	labels := map[string]int64{}
	for _, invoice := range view.Invoices {
		if invoice.Selected {
			labels[invoice.Label] = invoice.AppliedCents
		}
	}
	return labels
}

// offered dice si el reparto ofrece (sin elegir) la factura con esa etiqueta.
func (view cfdiAllocationView) offered(label string) bool {
	for _, invoice := range view.Invoices {
		if !invoice.Selected && invoice.Label == label {
			return true
		}
	}
	return false
}

// movementCFDIView es lo que el detalle de un movimiento dice de sus facturas.
type movementCFDIView struct {
	CFDI *struct {
		Links []struct {
			Source        string  `json:"source"`
			DocumentID    *string `json:"document_id"`
			DocumentLabel string  `json:"document_label"`
			AppliedCents  int64   `json:"applied_cents"`
			Transaction   struct {
				ID string `json:"id"`
			} `json:"transaction"`
			TransactionCents int64 `json:"transaction_cents"`
		} `json:"links"`
		AssignedCents   int64 `json:"assigned_cents"`
		UnassignedCents int64 `json:"unassigned_cents"`
	} `json:"cfdi"`
}

// movementCFDI pide el detalle de un movimiento y devuelve lo que dice de sus facturas.
func (b *browser) movementCFDI(s cardScenario, transactionID string) movementCFDIView {
	b.f.t.Helper()
	var view movementCFDIView
	b.get(s.base + "/transactions/" + transactionID).expect(http.StatusOK).decode(&view)
	return view
}

// uploaded sube unos CFDI de muestra y devuelve cada documento por nombre de muestra.
func (b *browser) uploaded(s cardScenario, names ...string) map[string]cfdiView {
	b.f.t.Helper()
	files := make([]cfdiFile, 0, len(names))
	for _, name := range names {
		files = append(files, sample(name))
	}
	var upload cfdiUploadView
	b.uploadCFDI(s.casa.ID, files...).expect(http.StatusOK).decode(&upload)
	documents := map[string]cfdiView{}
	for _, name := range names {
		status, message, document := upload.result(b.f.t, name+".xml")
		if document == nil {
			b.f.t.Fatalf("%s no se guardó: %s %s", name, status, message)
		}
		documents[name] = *document
	}
	return documents
}

// link es una parte de un reparto para el cuerpo de PUT .../cfdi-links.
func link(documentID string, applied int64, taken int64) map[string]any {
	return map[string]any{"document_id": documentID, "applied_cents": applied, "transaction_cents": taken}
}

// TestCFDIAllocation comprueba el reparto de un depósito entre tres facturas (pasos 2 y 3 del
// prompt de la etapa 8): quién lo ve, la propuesta por fecha, el reparto corregido con una factura
// pagada en parte, los topes por saldo y por importe del movimiento, el filtro «pagada en parte»,
// el detalle del movimiento y soltar facturas al guardar otra lista.
func TestCFDIAllocation(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	addRosaRFC(s)
	documents := s.rosa.uploaded(s, "emitida-tres-a", "emitida-tres-b", "emitida-tres-c", "recibida-pue")
	a, b, c := documents["emitida-tres-a"], documents["emitida-tres-b"], documents["emitida-tres-c"]
	deposit := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type": "income", "account_id": s.debit.ID, "amount_cents": 1972000, "date": "2026-12-10",
	})
	path := s.base + "/transactions/" + deposit.ID

	// Quien consulta no reparte; quien captura ve las facturas emitidas con saldo, no la recibida.
	s.carla.get(path+"/cfdi-allocation").expectError(http.StatusForbidden, "forbidden")
	s.carla.put(path+"/cfdi-links", map[string]any{"links": []any{}}).expectError(http.StatusForbidden, "forbidden")
	var empty cfdiAllocationView
	s.luis.get(path + "/cfdi-allocation").expect(http.StatusOK).decode(&empty)
	if len(empty.selectedLabels()) != 0 || !empty.offered("A-201") || !empty.offered("A-202") || !empty.offered("A-203") ||
		empty.offered("F-5521") || empty.RoomCents != 1972000 || empty.UnassignedCents != 1972000 {
		t.Errorf("sin ligas, el reparto debía ofrecer las tres emitidas: %+v", empty)
	}
	var found cfdiAllocationView
	s.luis.get(path + "/cfdi-allocation?q=a-202").expect(http.StatusOK).decode(&found)
	if len(found.Invoices) != 1 || found.Invoices[0].Label != "A-202" {
		t.Errorf("la búsqueda debía dar solo la A-202: %+v", found.Invoices)
	}

	// La propuesta para las tres: primero la más vieja, cada una por su saldo.
	var proposal cfdiAllocationView
	s.luis.get(path + "/cfdi-allocation?documents=" + c.ID + "," + a.ID + "," + b.ID).expect(http.StatusOK).decode(&proposal)
	if got := proposal.selectedLabels(); got["A-201"] != 580000 || got["A-202"] != 1160000 || got["A-203"] != 232000 ||
		proposal.AssignedCents != 1972000 || proposal.UnassignedCents != 0 || proposal.Invoices[0].Label != "A-201" {
		t.Errorf("la propuesta debía repartir el depósito por fecha: %+v", proposal)
	}
	s.luis.get(path+"/cfdi-allocation?documents=nada").expectError(http.StatusBadRequest, "validation_failed")
	s.luis.get(path+"/cfdi-allocation?documents="+documents["recibida-pue"].ID).expectError(http.StatusBadRequest, "validation_failed")

	// Los topes: el saldo de cada factura, el importe del movimiento, una factura repetida y una
	// que no va con un ingreso.
	cases := []struct {
		links []any
		field string
		text  string
	}{
		{[]any{link(c.ID, 300000, 300000)}, "links.0.applied_cents", "solo le faltan 2,320.00 MXN"},
		{[]any{link(a.ID, 580000, 580000), link(b.ID, 1160000, 1160000), link(c.ID, 232000, 232001)}, "links", "solo tiene 19,720.00 MXN"},
		{[]any{link(a.ID, 1000, 1000), link(a.ID, 1000, 1000)}, "links.1.document_id", "ya va en el reparto"},
		{[]any{link(documents["recibida-pue"].ID, 1000, 1000)}, "links.0.document_id", "va con un gasto"},
		{[]any{map[string]any{"document_id": a.ID, "applied_cents": 1000}}, "links.0.applied_cents", "Escribe cuánto"},
		{[]any{link(a.ID, 0, 1000)}, "links.0.applied_cents", "mayor que cero"},
	}
	for _, check := range cases {
		refused := s.luis.put(path+"/cfdi-links", map[string]any{"links": check.links}).expectError(http.StatusBadRequest, "validation_failed")
		if !strings.Contains(refused.Fields[check.field], check.text) {
			t.Errorf("el reparto %v debía fallar en %s con %q: %+v", check.links, check.field, check.text, refused.Fields)
		}
	}

	// El reparto corregido: la A-203 queda pagada en parte y el resto del depósito sin factura.
	var saved cfdiAllocationView
	s.luis.put(path+"/cfdi-links", map[string]any{"links": []any{
		link(a.ID, 580000, 580000), link(b.ID, 1160000, 1160000), link(c.ID, 100000, 100000),
	}}).expect(http.StatusOK).decode(&saved)
	if saved.AssignedCents != 1840000 || saved.UnassignedCents != 132000 || saved.Transaction.FreeCents != 132000 {
		t.Errorf("el reparto guardado debía dejar 1,320.00 sin factura: %+v", saved)
	}
	partial := s.rosa.cfdiDetail(s, c.ID)
	if partial.Status != "partial" || partial.AppliedCents != 100000 || partial.BalanceCents != 132000 || len(partial.Links) != 1 {
		t.Errorf("la A-203 debía quedar pagada en parte: %+v", partial)
	}
	if paid := s.rosa.cfdiDetail(s, a.ID); paid.Status != "linked" || paid.BalanceCents != 0 {
		t.Errorf("la A-201 debía quedar pagada: %+v", paid.cfdiView)
	}
	var partialPage cfdiPageView
	s.rosa.get(s.base + "/cfdi?status=partial").expect(http.StatusOK).decode(&partialPage)
	if len(partialPage.Items) != 1 || partialPage.Items[0].ID != c.ID {
		t.Errorf("el filtro «pagada en parte» debía dar solo la A-203: %+v", partialPage.Items)
	}
	movement := s.carla.movementCFDI(s, deposit.ID)
	if movement.CFDI == nil || len(movement.CFDI.Links) != 3 || movement.CFDI.AssignedCents != 1840000 || movement.CFDI.UnassignedCents != 132000 {
		t.Errorf("el movimiento debía mostrar sus tres facturas y lo que le queda: %+v", movement.CFDI)
	}

	// Lo que queda de la A-203 se liga desde la factura con otro movimiento del mismo día.
	second := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type": "income", "account_id": s.debit.ID, "amount_cents": 132000, "date": "2026-12-10",
	})
	// El depósito también tiene 1,320.00 libres, pero ya está ligado a la A-203: no se propone.
	if detail := s.rosa.cfdiDetail(s, c.ID); len(detail.Candidates) != 1 || detail.Candidates[0].ID != second.ID {
		t.Errorf("la A-203 debía proponer solo el movimiento nuevo con 1,320.00: %+v", detail.Candidates)
	}
	var settled cfdiDetailView
	s.luis.post(s.base+"/cfdi/"+c.ID+"/link", map[string]any{"transaction_id": second.ID}).expect(http.StatusOK).decode(&settled)
	if settled.Status != "linked" || len(settled.Links) != 2 || settled.BalanceCents != 0 {
		t.Errorf("con el segundo movimiento, la A-203 debía quedar pagada: %+v", settled)
	}

	// Guardar otra lista suelta lo que falta: la A-202 vuelve a pendiente.
	s.luis.put(path+"/cfdi-links", map[string]any{"links": []any{
		link(a.ID, 580000, 580000), link(c.ID, 100000, 100000),
	}}).expect(http.StatusOK)
	if back := s.rosa.cfdiDetail(s, b.ID); back.Status != "pending" || back.BalanceCents != 1160000 || len(back.Links) != 0 {
		t.Errorf("la A-202 debía volver a pendiente: %+v", back)
	}
	if f.auditCount("cfdi.unlinked") != 1 {
		t.Errorf("la bitácora debía anotar la factura soltada")
	}
	s.luis.put(path+"/cfdi-links", map[string]any{"links": []any{}}).expect(http.StatusOK)
	if detail := s.rosa.movementCFDI(s, deposit.ID); detail.CFDI != nil {
		t.Errorf("con la lista vacía, el movimiento debía quedar sin facturas: %+v", detail.CFDI)
	}
}

// TestCFDIComplementThreeInvoices comprueba un complemento que salda tres facturas (paso 4 del
// prompt de la etapa 8): llega antes que las facturas, se liga con el depósito del pago en un solo
// paso, las facturas lo adoptan al subir, y soltar el pago no les quita lo pagado. Un depósito con
// comisión reparte lo que tiene, con aviso.
func TestCFDIComplementThreeInvoices(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	addRosaRFC(s)
	payment := s.rosa.uploaded(s, "pago-tres")["pago-tres"]
	deposit := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type": "income", "account_id": s.debit.ID, "amount_cents": 1972000, "date": "2026-12-10",
	})

	// Sin sus facturas en Konto, el pago ya se propone y se liga.
	detail := s.rosa.cfdiDetail(s, payment.ID)
	if len(detail.PaymentGroups) != 1 || len(detail.PaymentGroups[0].Candidates) != 1 || detail.PaymentGroups[0].Candidates[0].ID != deposit.ID {
		t.Fatalf("el complemento debía proponer el depósito de su pago: %+v", detail.PaymentGroups)
	}
	var linked cfdiDetailView
	s.luis.post(s.base+"/cfdi/"+payment.ID+"/link", map[string]any{"transaction_id": deposit.ID}).
		expect(http.StatusOK).decode(&linked)
	if linked.Status != "linked" || len(linked.Links) != 3 || len(linked.Notices) != 0 {
		t.Errorf("el complemento debía quedar ligado con tres ligas y sin avisos: %+v", linked)
	}
	s.luis.post(s.base+"/cfdi/"+payment.ID+"/link", map[string]any{"transaction_id": deposit.ID}).
		expectError(http.StatusConflict, "conflict")

	// Al subir las facturas, cada una adopta su pago y su liga.
	invoices := s.rosa.uploaded(s, "emitida-tres-a", "emitida-tres-b", "emitida-tres-c")
	for name, total := range map[string]int64{"emitida-tres-a": 580000, "emitida-tres-b": 1160000, "emitida-tres-c": 232000} {
		invoice := s.rosa.cfdiDetail(s, invoices[name].ID)
		if invoice.Status != "linked" || invoice.PaidCents != total || invoice.BalanceCents != 0 || len(invoice.Links) != 1 ||
			invoice.Links[0].Source != "complement" || invoice.Links[0].Transaction.ID != deposit.ID || len(invoice.Warnings) != 0 {
			t.Errorf("%s debía quedar pagada por el complemento y ligada al depósito: %+v", name, invoice)
		}
	}
	movement := s.rosa.movementCFDI(s, deposit.ID)
	if movement.CFDI == nil || len(movement.CFDI.Links) != 3 || movement.CFDI.UnassignedCents != 0 {
		t.Errorf("el depósito debía mostrar las tres facturas del pago: %+v", movement.CFDI)
	}
	// El reparto manual no toca las ligas del complemento: el depósito no tiene nada libre.
	var allocation cfdiAllocationView
	s.luis.get(s.base + "/transactions/" + deposit.ID + "/cfdi-allocation").expect(http.StatusOK).decode(&allocation)
	if allocation.ComplementCents != 1972000 || allocation.RoomCents != 0 || len(allocation.ComplementLinks) != 3 {
		t.Errorf("el reparto debía mostrar las ligas del complemento como fijas: %+v", allocation)
	}

	// Soltar el pago: el complemento vuelve a pendiente; las facturas siguen pagadas por él.
	var released cfdiDetailView
	s.luis.post(s.base+"/cfdi/"+payment.ID+"/unlink", map[string]any{"payment_number": 1}).
		expect(http.StatusOK).decode(&released)
	if released.Status != "pending" || len(released.Links) != 0 {
		t.Errorf("el complemento debía quedar pendiente: %+v", released)
	}
	if invoice := s.rosa.cfdiDetail(s, invoices["emitida-tres-b"].ID); invoice.Status != "linked" || len(invoice.Links) != 0 {
		t.Errorf("la factura debía seguir pagada, sin movimiento: %+v", invoice)
	}

	// Un depósito con 20.00 de comisión: el pago se reparte en lo que tiene, con aviso.
	short := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type": "income", "account_id": s.debit.ID, "amount_cents": 1970000, "date": "2026-12-11",
	})
	var scaled cfdiDetailView
	s.luis.post(s.base+"/cfdi/"+payment.ID+"/link", map[string]any{"transaction_id": short.ID}).
		expect(http.StatusOK).decode(&scaled)
	var sum int64
	for _, part := range scaled.Links {
		sum += part.TransactionCents
	}
	if scaled.Status != "linked" || len(scaled.Links) != 3 || sum != 1970000 || len(scaled.Notices) != 1 ||
		!strings.Contains(scaled.Notices[0], "comisión") {
		t.Errorf("el pago debía repartirse en los 19,700.00 del depósito con aviso: %+v", scaled)
	}
}

// TestCFDIInstallments comprueba una factura pagada en tres parcialidades (criterio de
// aceptación): queda pagada en parte con cada complemento, llega a saldo cero con el tercero y su
// detalle muestra los tres pagos, cada uno con el saldo que Konto esperaba.
func TestCFDIInstallments(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	addRosaRFC(s)
	invoice := s.rosa.uploaded(s, "emitida-parcialidades")["emitida-parcialidades"]
	balances := map[string]int64{"pago-parcialidad-1": 2320000, "pago-parcialidad-2": 1160000, "pago-parcialidad-3": 0}
	for _, name := range []string{"pago-parcialidad-1", "pago-parcialidad-2", "pago-parcialidad-3"} {
		s.rosa.uploaded(s, name)
		detail := s.rosa.cfdiDetail(s, invoice.ID)
		status := "partial"
		if balances[name] == 0 {
			status = "linked"
		}
		if detail.Status != status || detail.BalanceCents != balances[name] {
			t.Errorf("con %s la factura debía quedar %s con saldo %d: %+v", name, status, balances[name], detail.cfdiView)
		}
	}
	detail := s.rosa.cfdiDetail(s, invoice.ID)
	if len(detail.Payments) != 3 || len(detail.Warnings) != 0 {
		t.Fatalf("la factura debía mostrar tres pagos sin avisos: %+v", detail)
	}
	for index, line := range detail.Payments {
		if line.Installment == nil || *line.Installment != index+1 || line.PaidCents != 1160000 ||
			line.ExpectedPreviousCents == nil || line.PreviousBalanceCents == nil || *line.ExpectedPreviousCents != *line.PreviousBalanceCents {
			t.Errorf("la parcialidad %d no cuadra: %+v", index+1, line)
		}
	}
}

// TestCFDIOtherCurrency comprueba los complementos en otra moneda con los ejemplos de la guía del
// SAT: una factura en pesos pagada en dólares se salda con la equivalencia del complemento y se
// liga con un depósito en dólares; una en dólares pagada en pesos, con un depósito en pesos.
func TestCFDIOtherCurrency(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	addRosaRFC(s)
	documents := s.rosa.uploaded(s, "emitida-pesos", "pago-dolares", "emitida-dolares", "pago-pesos")

	pesos := s.rosa.cfdiDetail(s, documents["emitida-pesos"].ID)
	if pesos.Status != "linked" || pesos.PaidCents != 34800000 || pesos.BalanceCents != 0 ||
		len(pesos.Payments) != 1 || pesos.Payments[0].Equivalence == nil || *pesos.Payments[0].Equivalence != "17.7331" {
		t.Errorf("la factura en pesos debía quedar pagada con la equivalencia del complemento: %+v", pesos)
	}
	var dollars ledgerAccountView
	s.rosa.post(s.base+"/accounts", map[string]any{
		"kind": "debit", "name": "Dólares", "currency": "USD", "opening_date": "2026-11-01",
	}).expect(http.StatusCreated).decode(&dollars)
	usdDeposit := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type": "income", "account_id": dollars.ID, "amount_cents": 1962432, "date": "2026-12-11",
	})
	paymentUSD := s.rosa.cfdiDetail(s, documents["pago-dolares"].ID)
	if len(paymentUSD.PaymentGroups) != 1 || len(paymentUSD.PaymentGroups[0].Candidates) != 1 ||
		paymentUSD.PaymentGroups[0].Candidates[0].ID != usdDeposit.ID {
		t.Errorf("el pago en dólares debía proponer el depósito en dólares: %+v", paymentUSD.PaymentGroups)
	}
	var linkedUSD cfdiDetailView
	s.rosa.post(s.base+"/cfdi/"+documents["pago-dolares"].ID+"/link", map[string]any{"transaction_id": usdDeposit.ID}).
		expect(http.StatusOK).decode(&linkedUSD)
	if len(linkedUSD.Links) != 1 || linkedUSD.Links[0].AppliedCents != 34800000 || linkedUSD.Links[0].TransactionCents != 1962432 ||
		len(linkedUSD.Notices) != 0 {
		t.Errorf("la liga debía aplicar 348,000.00 MXN con 19,624.32 USD: %+v", linkedUSD)
	}

	dollarsInvoice := s.rosa.cfdiDetail(s, documents["emitida-dolares"].ID)
	if dollarsInvoice.Status != "linked" || dollarsInvoice.PaidCents != 34800000 || dollarsInvoice.Currency != "USD" {
		t.Errorf("la factura en dólares debía quedar pagada: %+v", dollarsInvoice.cfdiView)
	}
	mxnDeposit := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type": "income", "account_id": s.debit.ID, "amount_cents": 617111880, "date": "2026-12-11",
	})
	var linkedMXN cfdiDetailView
	s.rosa.post(s.base+"/cfdi/"+documents["pago-pesos"].ID+"/link", map[string]any{"transaction_id": mxnDeposit.ID}).
		expect(http.StatusOK).decode(&linkedMXN)
	if len(linkedMXN.Links) != 1 || linkedMXN.Links[0].AppliedCents != 34800000 || linkedMXN.Links[0].TransactionCents != 617111880 ||
		len(linkedMXN.Notices) != 0 {
		t.Errorf("la liga debía aplicar 348,000.00 USD con 6,171,118.80 MXN: %+v", linkedMXN)
	}

	// Un pago en dólares con un depósito en pesos: se convierte con el TipoCambioP y se avisa la
	// diferencia contra el depósito.
	s.rosa.post(s.base+"/cfdi/"+documents["pago-dolares"].ID+"/unlink", nil).expect(http.StatusOK)
	pesosDeposit := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type": "income", "account_id": s.debit.ID, "amount_cents": 34900000, "date": "2026-12-11",
	})
	var converted cfdiDetailView
	s.rosa.post(s.base+"/cfdi/"+documents["pago-dolares"].ID+"/link", map[string]any{"transaction_id": pesosDeposit.ID}).
		expect(http.StatusOK).decode(&converted)
	if len(converted.Links) != 1 || converted.Links[0].TransactionCents != 34800003 || len(converted.Notices) != 1 ||
		!strings.Contains(converted.Notices[0], "17.7331") {
		t.Errorf("el pago debía convertirse con su tipo de cambio y avisar la diferencia: %+v", converted)
	}

	// Crear el movimiento del pago en dólares en una cuenta en pesos: entra con el TipoCambioP del
	// pago y queda ligado (cambio de D-077 en D-079).
	s.rosa.post(s.base+"/cfdi/"+documents["pago-dolares"].ID+"/unlink", nil).expect(http.StatusOK)
	var created cfdiDetailView
	s.rosa.post(s.base+"/cfdi/"+documents["pago-dolares"].ID+"/transaction", map[string]any{"account_id": s.debit.ID}).
		expect(http.StatusCreated).decode(&created)
	if created.Status != "linked" || len(created.Links) != 1 || created.Links[0].TransactionCents != 34800003 {
		t.Fatalf("el pago debía quedar ligado a su movimiento nuevo: %+v", created)
	}
	var foreign struct {
		AmountCents         int64   `json:"amount_cents"`
		Date                string  `json:"date"`
		OriginalCurrency    *string `json:"original_currency"`
		OriginalAmountCents *int64  `json:"original_amount_cents"`
	}
	s.rosa.get(s.base + "/transactions/" + created.Links[0].Transaction.ID).expect(http.StatusOK).decode(&foreign)
	if foreign.AmountCents != 34800003 || foreign.Date != "2026-12-11" || foreign.OriginalCurrency == nil ||
		*foreign.OriginalCurrency != "USD" || foreign.OriginalAmountCents == nil || *foreign.OriginalAmountCents != 1962432 {
		t.Errorf("el movimiento debía entrar en pesos con el tipo de cambio del pago: %+v", foreign)
	}
}

// TestCFDIPreviousBalanceWarning comprueba el aviso de un complemento cuyo saldo anterior no es el
// que Konto calcula (puede faltar un complemento anterior): no bloquea, la factura queda pagada en
// parte y lo dice.
func TestCFDIPreviousBalanceWarning(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	addRosaRFC(s)
	documents := s.rosa.uploaded(s, "emitida-saldo", "pago-saldo-no-cuadra")
	invoice := s.rosa.cfdiDetail(s, documents["emitida-saldo"].ID)
	if invoice.Status != "partial" || invoice.BalanceCents != 580000 || len(invoice.Warnings) != 1 ||
		!strings.Contains(invoice.Warnings[0], "puede faltar un complemento anterior") ||
		!strings.Contains(invoice.Warnings[0], "11,600.00") {
		t.Errorf("la factura debía avisar que el saldo anterior no cuadra: %+v", invoice)
	}
	if payment := s.rosa.cfdiByUUID(s, synth.UUIDPaymentShort); payment.PaymentError != nil {
		t.Errorf("el complemento es consistente en sí mismo y no debía marcarse con error: %+v", payment)
	}
}

// TestCFDIInconsistentComplement comprueba un complemento cuyos importes no cuadran (paso 4 del
// prompt de la etapa 8): se guarda con su error, lo dice al subir, no aplica nada a sus facturas y
// no se liga con un movimiento.
func TestCFDIInconsistentComplement(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	addRosaRFC(s)
	invoices := s.rosa.uploaded(s, "emitida-tres-a", "emitida-tres-b", "emitida-tres-c")

	// El mismo pago, pero con un Monto menor que la suma de lo pagado.
	broken := sample("pago-tres")
	broken.data = []byte(strings.Replace(string(broken.data), `Monto="19720.00"`, `Monto="19000.00"`, 1))
	var upload cfdiUploadView
	s.rosa.uploadCFDI(s.casa.ID, broken).expect(http.StatusOK).decode(&upload)
	status, message, payment := upload.result(t, "pago-tres.xml")
	if status != "new" || payment == nil || payment.PaymentError == nil || message == "" {
		t.Fatalf("el complemento debía guardarse con su error y decirlo: %s %q %+v", status, message, payment)
	}
	for name, invoice := range invoices {
		if detail := s.rosa.cfdiDetail(s, invoice.ID); detail.Status != "pending" || detail.PaidCents != 0 || len(detail.Payments) != 1 {
			t.Errorf("%s debía seguir pendiente, con el pago a la vista pero sin aplicarlo: %+v", name, detail)
		}
	}
	detail := s.rosa.cfdiDetail(s, payment.ID)
	if len(detail.PaymentGroups) != 1 || detail.PaymentGroups[0].Linkable {
		t.Errorf("el pago con error no debía poder ligarse: %+v", detail.PaymentGroups)
	}
	deposit := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type": "income", "account_id": s.debit.ID, "amount_cents": 1900000, "date": "2026-12-10",
	})
	refused := s.rosa.post(s.base+"/cfdi/"+payment.ID+"/link", map[string]any{"transaction_id": deposit.ID}).
		expectError(http.StatusConflict, "conflict")
	if !strings.Contains(refused.Message, "no cuadran") {
		t.Errorf("el conflicto debía decir que los importes no cuadran: %s", refused.Message)
	}
}

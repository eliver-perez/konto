package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/synth"
)

// cfdiView es un CFDI como lo devuelve la API.
type cfdiView struct {
	ID                 string  `json:"id"`
	UUID               string  `json:"uuid"`
	Version            string  `json:"version"`
	Kind               string  `json:"kind"`
	IssuerRFC          string  `json:"issuer_rfc"`
	IssueDate          string  `json:"issue_date"`
	Currency           string  `json:"currency"`
	TotalCents         int64   `json:"total_cents"`
	TotalBaseCents     int64   `json:"total_base_cents"`
	PaymentMethod      *string `json:"payment_method"`
	PaymentAmountCents *int64  `json:"payment_amount_cents"`
	PaymentError       *string `json:"payment_error"`
	Direction          *string `json:"direction"`
	Status             string  `json:"status"`
	AppliedCents       int64   `json:"applied_cents"`
	BalanceCents       int64   `json:"balance_cents"`
	OverAppliedCents   int64   `json:"over_applied_cents"`
	PaidCents          int64   `json:"paid_cents"`
	LinkedTransactions int     `json:"linked_transactions"`
	Proposal           *struct {
		ID        string `json:"id"`
		DaysApart int    `json:"days_apart"`
		FreeCents int64  `json:"free_cents"`
	} `json:"proposal"`
}

// cfdiLinkView es una liga de un CFDI con un movimiento.
type cfdiLinkView struct {
	ID          string  `json:"id"`
	Source      string  `json:"source"`
	DocumentID  *string `json:"document_id"`
	Transaction struct {
		ID          string `json:"id"`
		AmountCents int64  `json:"amount_cents"`
	} `json:"transaction"`
	AppliedCents     int64  `json:"applied_cents"`
	TransactionCents int64  `json:"transaction_cents"`
	Equivalence      string `json:"equivalence"`
	PaymentNumber    *int   `json:"payment_number"`
}

// cfdiDetailView es el detalle de un CFDI: sus ligas, sus pagos y los movimientos que podrían ser
// suyos.
type cfdiDetailView struct {
	cfdiView
	Links    []cfdiLinkView `json:"links"`
	Payments []struct {
		PaymentUUID           string  `json:"payment_uuid"`
		PaymentStatus         string  `json:"payment_status"`
		PaymentNumber         int     `json:"payment_number"`
		RelatedUUID           string  `json:"related_uuid"`
		RelatedDocumentID     *string `json:"related_document_id"`
		Currency              string  `json:"currency"`
		Equivalence           *string `json:"equivalence"`
		Installment           *int    `json:"installment"`
		PreviousBalanceCents  *int64  `json:"previous_balance_cents"`
		PaidCents             int64   `json:"paid_cents"`
		BalanceCents          *int64  `json:"balance_cents"`
		ExpectedPreviousCents *int64  `json:"expected_previous_cents"`
		TransactionID         *string `json:"transaction_id"`
	} `json:"payments"`
	PaymentGroups []struct {
		Number      int    `json:"number"`
		Currency    string `json:"currency"`
		AmountCents int64  `json:"amount_cents"`
		Linkable    bool   `json:"linkable"`
		Transaction *struct {
			ID string `json:"id"`
		} `json:"transaction"`
		Candidates []struct {
			ID string `json:"id"`
		} `json:"candidates"`
	} `json:"payment_groups"`
	Candidates []struct {
		ID        string `json:"id"`
		FreeCents int64  `json:"free_cents"`
	} `json:"candidates"`
	ExpectedType string   `json:"expected_type"`
	Warnings     []string `json:"warnings"`
	Notices      []string `json:"notices"`
}

// cfdiTotalsView son las sumas de un sentido en un mes.
type cfdiTotalsView struct {
	Count         int   `json:"count"`
	Pending       int   `json:"pending"`
	SubtotalCents int64 `json:"subtotal_cents"`
	TaxesCents    int64 `json:"taxes_cents"`
	WithheldCents int64 `json:"withheld_cents"`
	TotalCents    int64 `json:"total_cents"`
}

// cfdiPageView es una página de la lista de CFDI.
type cfdiPageView struct {
	Items      []cfdiView `json:"items"`
	NextCursor string     `json:"next_cursor"`
	Totals     *struct {
		Month    string         `json:"month"`
		Issued   cfdiTotalsView `json:"issued"`
		Received cfdiTotalsView `json:"received"`
		Unknown  int            `json:"unknown"`
	} `json:"totals"`
}

// cfdiUploadView es el resultado de una subida de CFDI.
type cfdiUploadView struct {
	Results []struct {
		FileName string    `json:"file_name"`
		Status   string    `json:"status"`
		Message  string    `json:"message"`
		Document *cfdiView `json:"document"`
	} `json:"results"`
	New        int `json:"new"`
	Duplicates int `json:"duplicates"`
	Errors     int `json:"errors"`
	Skipped    int `json:"skipped"`
	Unknown    int `json:"unknown"`
}

// result busca en la subida el resultado de un archivo.
func (view cfdiUploadView) result(t *testing.T, fileName string) (string, string, *cfdiView) {
	t.Helper()
	for _, result := range view.Results {
		if result.FileName == fileName {
			return result.Status, result.Message, result.Document
		}
	}
	t.Fatalf("la subida no trae %q: %+v", fileName, view.Results)
	return "", "", nil
}

// cfdiFile es un archivo de una subida de CFDI en las pruebas.
type cfdiFile struct {
	name string
	data []byte
}

// sample es un CFDI de muestra con su nombre de archivo.
func sample(name string) cfdiFile {
	return cfdiFile{name: name + ".xml", data: synth.SampleCFDI(name).XML()}
}

// uploadCFDI sube archivos de CFDI como lo hace el frontend: un campo files por archivo.
func (b *browser) uploadCFDI(spaceID string, uploads ...cfdiFile) *response {
	b.f.t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, upload := range uploads {
		part, err := writer.CreateFormFile("files", upload.name)
		if err != nil {
			b.f.t.Fatal(err)
		}
		if _, err := part.Write(upload.data); err != nil {
			b.f.t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		b.f.t.Fatal(err)
	}
	previous := b.contentType
	b.contentType = writer.FormDataContentType()
	defer func() { b.contentType = previous }()
	return b.post("/api/v1/spaces/"+spaceID+"/cfdi", body.String())
}

// cfdiDetail pide el detalle de un CFDI.
func (b *browser) cfdiDetail(s cardScenario, id string) cfdiDetailView {
	b.f.t.Helper()
	var detail cfdiDetailView
	b.get(s.base + "/cfdi/" + id).expect(http.StatusOK).decode(&detail)
	return detail
}

// cfdiByUUID busca un CFDI del espacio por su UUID en la lista.
func (b *browser) cfdiByUUID(s cardScenario, uuid string) cfdiView {
	b.f.t.Helper()
	var page cfdiPageView
	b.get(s.base + "/cfdi?limit=200").expect(http.StatusOK).decode(&page)
	for _, item := range page.Items {
		if item.UUID == uuid {
			return item
		}
	}
	b.f.t.Fatalf("no está el CFDI %s en la lista", uuid)
	return cfdiView{}
}

// addRosaRFC agrega el RFC de Rosa al espacio, para que sus CFDI se clasifiquen solos.
func addRosaRFC(s cardScenario) {
	s.rosa.post(s.base+"/tax-ids", map[string]any{"rfc": synth.RFCRosa, "name": "Rosa"}).expect(http.StatusCreated)
}

// TestCFDITaxIDs comprueba los RFC del espacio (paso 4 del prompt de la etapa 7): los ve cualquier
// miembro y solo el Titular los cambia, con el formato del SAT, sin RFC genéricos ni repetidos; al
// agregar uno, los CFDI sin sentido que lo traen quedan clasificados.
func TestCFDITaxIDs(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()

	var empty struct {
		Items []struct {
			ID  string `json:"id"`
			RFC string `json:"rfc"`
		} `json:"items"`
	}
	s.carla.get(s.base + "/tax-ids").expect(http.StatusOK).decode(&empty)
	if empty.Items == nil || len(empty.Items) != 0 {
		t.Errorf("la lista vacía debía ser un arreglo vacío: %+v", empty)
	}

	// Un CFDI de Rosa subido antes de tener el RFC queda sin sentido.
	var first cfdiUploadView
	s.luis.uploadCFDI(s.casa.ID, sample("emitida-pue")).expect(http.StatusOK).decode(&first)
	if first.New != 1 || first.Unknown != 1 {
		t.Fatalf("el CFDI debía quedar nuevo y sin sentido: %+v", first)
	}

	s.luis.post(s.base+"/tax-ids", map[string]any{"rfc": synth.RFCRosa}).expectError(http.StatusForbidden, "forbidden")
	cases := map[string]string{
		"":              "Escribe el RFC.",
		"XAXX010101000": "genérico",
		"ROPR8001":      "formato",
	}
	for rfc, message := range cases {
		failure := s.rosa.post(s.base+"/tax-ids", map[string]any{"rfc": rfc}).expectError(http.StatusBadRequest, "validation_failed")
		if !strings.Contains(failure.Fields["rfc"], message) {
			t.Errorf("el RFC %q debía rechazarse con %q: %+v", rfc, message, failure.Fields)
		}
	}

	// Con minúsculas y espacios se guarda normalizado y clasifica el CFDI que estaba sin sentido.
	var added struct {
		ID         string `json:"id"`
		RFC        string `json:"rfc"`
		Classified int    `json:"classified"`
	}
	s.rosa.post(s.base+"/tax-ids", map[string]any{"rfc": " " + strings.ToLower(synth.RFCRosa) + " ", "name": "Rosa"}).
		expect(http.StatusCreated).decode(&added)
	if added.RFC != synth.RFCRosa || added.Classified != 1 {
		t.Errorf("el RFC debía quedar normalizado y clasificar un CFDI: %+v", added)
	}
	if got := s.rosa.cfdiDetail(s, first.Results[0].Document.ID); got.Direction == nil || *got.Direction != "issued" {
		t.Errorf("el CFDI debía quedar como emitido: %+v", got.Direction)
	}
	repeated := s.rosa.post(s.base+"/tax-ids", map[string]any{"rfc": synth.RFCRosa}).expectError(http.StatusBadRequest, "validation_failed")
	if !strings.Contains(repeated.Fields["rfc"], "ya está") {
		t.Errorf("el RFC repetido debía señalarse en su campo: %+v", repeated.Fields)
	}

	s.luis.do("DELETE", s.base+"/tax-ids/"+added.ID, nil).expectError(http.StatusForbidden, "forbidden")
	s.rosa.do("DELETE", s.base+"/tax-ids/"+added.ID, nil).expect(http.StatusNoContent)
	s.rosa.do("DELETE", s.base+"/tax-ids/"+added.ID, nil).expectError(http.StatusNotFound, "not_found")
	if f.auditCount("space_tax_id.added") != 1 || f.auditCount("space_tax_id.removed") != 1 {
		t.Errorf("la bitácora debía tener el alta y la baja del RFC")
	}
	// Quitar el RFC no cambia lo ya clasificado.
	if got := s.rosa.cfdiDetail(s, first.Results[0].Document.ID); got.Direction == nil || *got.Direction != "issued" {
		t.Errorf("el CFDI debía conservar su sentido: %+v", got.Direction)
	}
}

// TestCFDIUploadLargeBatch sube por la API el ZIP de casi 20 MB con el que la guía de instalación
// (docs/INSTALACION_VPS.md, 5.6) prueba el límite de Nginx en el VPS, y comprueba lo que la guía
// dice que se ve: 200 nuevos, todos recibidos, sin errores ni repetidos. Así, si la subida falla
// en el VPS, el problema está en el camino (Nginx, tiempo de espera) y no en Konto.
func TestCFDIUploadLargeBatch(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	addRosaRFC(s)

	batch := cfdiFile{name: "cfdi-lote-grande.zip", data: synth.LargeBatchZIP()}
	started := time.Now()
	var upload cfdiUploadView
	s.luis.uploadCFDI(s.casa.ID, batch).expect(http.StatusOK).decode(&upload)
	t.Logf("subida de %d bytes procesada en %s", len(batch.data), time.Since(started).Round(time.Millisecond))
	if upload.New != synth.LargeBatchCount || upload.Duplicates != 0 || upload.Errors != 0 || upload.Unknown != 0 {
		t.Fatalf("la subida debía tener %d nuevos y nada más: %+v", synth.LargeBatchCount, upload)
	}
	for _, result := range upload.Results {
		document := result.Document
		if result.Status != "new" || document == nil || document.Direction == nil || *document.Direction != "received" {
			t.Fatalf("%s debía quedar nuevo y recibido: %s %+v", result.FileName, result.Status, document)
		}
	}
}

// TestCFDIUploadBatch comprueba la subida (pasos 6, 7 y 9 del prompt): un ZIP con emitidas,
// recibidas, una ajena y una copia, más XML sueltos; cada archivo con su resultado, la clasificación
// por el RFC del espacio, los totales del mes que cuadran con los XML y la segunda subida, toda
// repetida. Quien solo consulta no sube.
func TestCFDIUploadBatch(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	addRosaRFC(s)

	s.carla.uploadCFDI(s.casa.ID, sample("emitida-pue")).expectError(http.StatusForbidden, "forbidden")
	failure := s.luis.uploadCFDI(s.casa.ID).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["files"] == "" {
		t.Errorf("una subida vacía debía señalar los archivos: %+v", failure)
	}

	batch := cfdiFile{name: "lote-noviembre.zip", data: synth.BatchZIP()}
	notCFDI := cfdiFile{name: "no-es-cfdi.xml", data: []byte(`<?xml version="1.0"?><factura total="10"/>`)}
	text := cfdiFile{name: "notas.txt", data: []byte("solo texto")}
	var upload cfdiUploadView
	s.luis.uploadCFDI(s.casa.ID, batch, sample("emitida-3.3"), notCFDI, text).expect(http.StatusOK).decode(&upload)
	if upload.New != 7 || upload.Duplicates != 1 || upload.Errors != 2 || upload.Unknown != 1 {
		t.Fatalf("la subida debía tener 7 nuevos (uno sin sentido), 1 repetido y 2 errores: %+v", upload)
	}
	expected := map[string]string{
		"lote-noviembre.zip/noviembre/emitida-pue.xml":  "issued",
		"lote-noviembre.zip/noviembre/emitida-ppd.xml":  "issued",
		"lote-noviembre.zip/noviembre/recibida-pue.xml": "received",
		"lote-noviembre.zip/noviembre/recibida-usd.xml": "received",
		"lote-noviembre.zip/noviembre/nota-credito.xml": "received",
		"emitida-3.3.xml": "issued",
	}
	for name, direction := range expected {
		status, _, document := upload.result(t, name)
		if status != "new" || document == nil || document.Direction == nil || *document.Direction != direction {
			t.Errorf("%s debía quedar nuevo y %s: %s %+v", name, direction, status, document)
		}
	}
	if status, _, document := upload.result(t, "lote-noviembre.zip/noviembre/ajena.xml"); status != "new" || document.Direction != nil {
		t.Errorf("la ajena debía quedar nueva y sin sentido: %s %+v", status, document)
	}
	status, _, repeated := upload.result(t, "lote-noviembre.zip/copias/emitida-pue.xml")
	if status != "duplicate" || repeated == nil || repeated.UUID != synth.UUIDIssuedPUE {
		t.Errorf("la copia debía reportarse repetida con el CFDI que ya estaba: %s %+v", status, repeated)
	}
	if status, message, _ := upload.result(t, "no-es-cfdi.xml"); status != "error" || !strings.Contains(message, "CFDI") {
		t.Errorf("el XML que no es CFDI debía rechazarse con su motivo: %s %q", status, message)
	}
	if status, message, _ := upload.result(t, "notas.txt"); status != "error" || message == "" {
		t.Errorf("el archivo de texto debía rechazarse: %s %q", status, message)
	}
	if got := f.count(`SELECT count(*) FROM stored_files WHERE kind = 'cfdi_xml' AND delete_after IS NULL`); got != 7 {
		t.Errorf("debían quedar 7 XML guardados, sin fecha de borrado; hay %d", got)
	}
	if got := f.auditCount("cfdi.uploaded"); got != 7 {
		t.Errorf("la bitácora debía tener 7 CFDI subidos, tiene %d", got)
	}
	usd := s.rosa.cfdiByUUID(s, synth.UUIDReceivedUSD)
	if usd.Currency != "USD" || usd.TotalCents != 11600 || usd.TotalBaseCents != 200100 {
		t.Errorf("el CFDI en dólares debía convertirse con su tipo de cambio: %+v", usd)
	}

	// Totales de noviembre: lo emitido y lo recibido (la nota de crédito resta), sin la ajena.
	var month cfdiPageView
	s.carla.get(s.base + "/cfdi?month=2026-11").expect(http.StatusOK).decode(&month)
	if len(month.Items) != 6 || month.Totals == nil {
		t.Fatalf("noviembre debía tener 6 CFDI con sus totales: %+v", month)
	}
	issued, received := month.Totals.Issued, month.Totals.Received
	if issued.Count != 2 || issued.SubtotalCents != 3000000 || issued.TaxesCents != 480000 ||
		issued.WithheldCents != 413333 || issued.TotalCents != 3066667 {
		t.Errorf("lo emitido en noviembre no cuadra con los XML: %+v", issued)
	}
	if received.Count != 3 || received.TotalCents != 145000+200100-29000 || received.Pending != 3 {
		t.Errorf("lo recibido en noviembre no cuadra con los XML: %+v", received)
	}
	if month.Totals.Unknown != 1 {
		t.Errorf("debía contarse un CFDI sin sentido: %+v", month.Totals)
	}

	// Filtros.
	var unknown cfdiPageView
	s.rosa.get(s.base + "/cfdi?direction=unknown").expect(http.StatusOK).decode(&unknown)
	if len(unknown.Items) != 1 || unknown.Items[0].UUID != synth.UUIDStranger {
		t.Errorf("sin sentido debía estar solo la ajena: %+v", unknown.Items)
	}
	var received33 cfdiPageView
	s.rosa.get(s.base + "/cfdi?direction=received&kind=E").expect(http.StatusOK).decode(&received33)
	if len(received33.Items) != 1 || received33.Items[0].UUID != synth.UUIDCreditNote {
		t.Errorf("las notas de crédito recibidas debían ser una: %+v", received33.Items)
	}
	s.rosa.get(s.base+"/cfdi?month=noviembre").expectError(http.StatusBadRequest, "validation_failed")
	var paged cfdiPageView
	s.rosa.get(s.base + "/cfdi?limit=4").expect(http.StatusOK).decode(&paged)
	if len(paged.Items) != 4 || paged.NextCursor == "" {
		t.Fatalf("la primera página debía tener 4 y cursor: %+v", paged)
	}
	var rest cfdiPageView
	s.rosa.get(s.base + "/cfdi?limit=4&cursor=" + paged.NextCursor).expect(http.StatusOK).decode(&rest)
	if len(rest.Items) != 3 || rest.NextCursor != "" {
		t.Errorf("la segunda página debía tener los 3 que faltan: %+v", rest)
	}

	// La misma subida otra vez: todo repetido, sin XML nuevos.
	var again cfdiUploadView
	s.rosa.uploadCFDI(s.casa.ID, batch).expect(http.StatusOK).decode(&again)
	if again.New != 0 || again.Duplicates != 7 {
		t.Errorf("la segunda subida debía ser toda repetida: %+v", again)
	}
	if got := f.count(`SELECT count(*) FROM stored_files WHERE kind = 'cfdi_xml'`); got != 7 {
		t.Errorf("la subida repetida no debía guardar XML; hay %d", got)
	}

	// El XML original se descarga tal cual; el de otro espacio no existe.
	original := s.carla.get(s.base + "/cfdi/" + usd.ID + "/xml").expect(http.StatusOK)
	if !bytes.Equal(original.body, synth.SampleCFDI("recibida-usd").XML()) {
		t.Errorf("el XML descargado debía ser el original")
	}
	if disposition := original.header.Get("Content-Disposition"); !strings.Contains(disposition, synth.UUIDReceivedUSD+".xml") {
		t.Errorf("la descarga debía llamarse como el UUID: %q", disposition)
	}
	s.rosa.get("/api/v1/spaces/"+s.negocio.ID+"/cfdi/"+usd.ID).expectError(http.StatusNotFound, "not_found")
}

// TestCFDILinkPUE comprueba la liga de una factura PUE con su depósito (paso 8 de la etapa 7, con
// las ligas de la etapa 8): la propuesta por importe y fecha, la liga en los dos sentidos, que un
// movimiento sin importe libre no lleve otra factura, soltarla y que borrar el movimiento deje el
// CFDI pendiente.
func TestCFDILinkPUE(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	addRosaRFC(s)
	var upload cfdiUploadView
	s.luis.uploadCFDI(s.casa.ID, sample("emitida-pue"), sample("recibida-pue")).expect(http.StatusOK).decode(&upload)
	_, _, issued := upload.result(t, "emitida-pue.xml")
	_, _, received := upload.result(t, "recibida-pue.xml")

	// El depósito de la factura, dos días después, con el mismo importe; y uno que no cuadra.
	deposit := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type": "income", "account_id": s.debit.ID, "amount_cents": 1160000, "date": "2026-11-07",
	})
	far := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type": "income", "account_id": s.debit.ID, "amount_cents": 1160000, "date": "2026-11-30",
	})
	expense := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type": "expense", "account_id": s.debit.ID, "amount_cents": 1160000, "date": "2026-11-06",
	})

	listed := s.rosa.cfdiByUUID(s, synth.UUIDIssuedPUE)
	if listed.Proposal == nil || listed.Proposal.ID != deposit.ID || listed.Proposal.DaysApart != 2 {
		t.Errorf("la lista debía proponer el depósito a dos días: %+v", listed.Proposal)
	}
	detail := s.rosa.cfdiDetail(s, issued.ID)
	if detail.ExpectedType != "income" || len(detail.Candidates) != 1 || detail.Candidates[0].ID != deposit.ID {
		t.Errorf("el detalle debía ofrecer solo el depósito dentro de los 10 días: %+v", detail)
	}

	// Quien consulta no liga; un gasto no va con una factura emitida.
	s.carla.post(s.base+"/cfdi/"+issued.ID+"/link", map[string]any{"transaction_id": deposit.ID}).
		expectError(http.StatusForbidden, "forbidden")
	wrong := s.luis.post(s.base+"/cfdi/"+issued.ID+"/link", map[string]any{"transaction_id": expense.ID}).
		expectError(http.StatusBadRequest, "validation_failed")
	if !strings.Contains(wrong.Fields["transaction_id"], "ingreso") {
		t.Errorf("el error debía decir que va con un ingreso: %+v", wrong.Fields)
	}

	// El Editor liga la factura con el depósito que capturó Rosa.
	var linked cfdiDetailView
	s.luis.post(s.base+"/cfdi/"+issued.ID+"/link", map[string]any{"transaction_id": deposit.ID}).
		expect(http.StatusOK).decode(&linked)
	if linked.Status != "linked" || linked.BalanceCents != 0 || linked.LinkedTransactions != 1 ||
		len(linked.Links) != 1 || linked.Links[0].Transaction.ID != deposit.ID || linked.Links[0].AppliedCents != 1160000 {
		t.Errorf("la factura debía quedar ligada al depósito: %+v", linked)
	}
	var movement struct {
		ID   string `json:"id"`
		CFDI *struct {
			Links []struct {
				DocumentID    *string `json:"document_id"`
				DocumentLabel string  `json:"document_label"`
			} `json:"links"`
			AssignedCents   int64 `json:"assigned_cents"`
			UnassignedCents int64 `json:"unassigned_cents"`
		} `json:"cfdi"`
	}
	s.carla.get(s.base + "/transactions/" + deposit.ID).expect(http.StatusOK).decode(&movement)
	if movement.CFDI == nil || len(movement.CFDI.Links) != 1 || movement.CFDI.Links[0].DocumentID == nil ||
		*movement.CFDI.Links[0].DocumentID != issued.ID || movement.CFDI.Links[0].DocumentLabel != "A-101" ||
		movement.CFDI.AssignedCents != 1160000 || movement.CFDI.UnassignedCents != 0 {
		t.Errorf("el movimiento debía mostrar su CFDI: %+v", movement.CFDI)
	}

	// Ligado a la factura emitida, el depósito no se vuelve gasto (el CFDI quedaría ligado al
	// revés) ni baja de lo que aplica a facturas; subir el importe sí se puede.
	retyped := s.rosa.put(s.base+"/transactions/"+deposit.ID, map[string]any{
		"type": "expense", "account_id": s.debit.ID, "amount_cents": 1160000, "date": "2026-11-07",
	}).expectError(http.StatusBadRequest, "validation_failed")
	if !strings.Contains(retyped.Fields["type"], "ligado a un CFDI") {
		t.Errorf("el error debía decir que está ligado a un CFDI: %+v", retyped.Fields)
	}
	lowered := s.rosa.put(s.base+"/transactions/"+deposit.ID, map[string]any{
		"type": "income", "account_id": s.debit.ID, "amount_cents": 1150000, "date": "2026-11-07",
	}).expectError(http.StatusBadRequest, "validation_failed")
	if !strings.Contains(lowered.Fields["amount_cents"], "suelta o corrige sus ligas") {
		t.Errorf("el error debía pedir soltar las ligas antes de bajar el importe: %+v", lowered.Fields)
	}
	s.rosa.put(s.base+"/transactions/"+deposit.ID, map[string]any{
		"type": "income", "account_id": s.debit.ID, "amount_cents": 1160000, "date": "2026-11-08",
	}).expect(http.StatusOK)
	s.rosa.post(s.base+"/cfdi/"+issued.ID+"/link", map[string]any{"transaction_id": far.ID}).
		expectError(http.StatusConflict, "conflict")
	s.rosa.post(s.base+"/cfdi/"+issued.ID+"/ignore", nil).expectError(http.StatusConflict, "conflict")

	// Otro CFDI no se liga al mismo movimiento, que ya no tiene importe libre (la recibida va con
	// un gasto; se usa la emitida 3.3 para que el tipo cuadre).
	var other cfdiUploadView
	s.rosa.uploadCFDI(s.casa.ID, sample("emitida-3.3")).expect(http.StatusOK).decode(&other)
	s.rosa.post(s.base+"/cfdi/"+other.Results[0].Document.ID+"/link", map[string]any{"transaction_id": deposit.ID}).
		expectError(http.StatusConflict, "conflict")

	// Soltar y volver a ligar; al borrar el movimiento, el CFDI vuelve a pendiente.
	var unlinked cfdiDetailView
	s.rosa.post(s.base+"/cfdi/"+issued.ID+"/unlink", nil).expect(http.StatusOK).decode(&unlinked)
	if unlinked.Status != "pending" || len(unlinked.Links) != 0 || unlinked.BalanceCents != 1160000 {
		t.Errorf("la factura debía quedar pendiente: %+v", unlinked.cfdiView)
	}
	s.rosa.post(s.base+"/cfdi/"+issued.ID+"/link", map[string]any{"transaction_id": deposit.ID}).expect(http.StatusOK)
	s.rosa.do("DELETE", s.base+"/transactions/"+deposit.ID, nil).expect(http.StatusOK)
	if got := s.rosa.cfdiDetail(s, issued.ID); got.Status != "pending" || len(got.Links) != 0 {
		t.Errorf("al borrar el movimiento, la factura debía quedar pendiente: %+v", got.cfdiView)
	}
	if f.auditCount("cfdi.linked") != 2 || f.auditCount("cfdi.unlinked") != 1 {
		t.Errorf("la bitácora debía tener dos ligas y una suelta")
	}

	// La recibida: ignorarla la saca de los totales y volverla la regresa.
	var ignored cfdiDetailView
	s.luis.post(s.base+"/cfdi/"+received.ID+"/ignore", nil).expect(http.StatusOK).decode(&ignored)
	if ignored.Status != "ignored" {
		t.Errorf("la recibida debía quedar ignorada: %+v", ignored.cfdiView)
	}
	s.luis.post(s.base+"/cfdi/"+received.ID+"/link", map[string]any{"transaction_id": expense.ID}).
		expectError(http.StatusConflict, "conflict")
	var month cfdiPageView
	s.rosa.get(s.base + "/cfdi?month=2026-11").expect(http.StatusOK).decode(&month)
	if month.Totals.Received.Count != 0 || month.Totals.Received.TotalCents != 0 {
		t.Errorf("la ignorada no debía contar: %+v", month.Totals.Received)
	}
	s.luis.post(s.base+"/cfdi/"+received.ID+"/restore", nil).expect(http.StatusOK)
	s.rosa.get(s.base + "/cfdi?month=2026-11").expect(http.StatusOK).decode(&month)
	if month.Totals.Received.TotalCents != 145000 {
		t.Errorf("de vuelta en pendiente debía contar: %+v", month.Totals.Received)
	}
}

// TestCFDIPaymentComplement comprueba una factura PPD (paso 8 de la etapa 7): queda pendiente hasta
// que llega su complemento de pago, que la salda; el complemento se liga con el depósito del pago.
func TestCFDIPaymentComplement(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	addRosaRFC(s)

	var first cfdiUploadView
	s.rosa.uploadCFDI(s.casa.ID, sample("emitida-ppd")).expect(http.StatusOK).decode(&first)
	invoice := first.Results[0].Document
	if invoice.Status != "pending" || invoice.BalanceCents != 1906667 || invoice.PaymentMethod == nil || *invoice.PaymentMethod != "PPD" {
		t.Fatalf("la PPD debía quedar pendiente sin saldar: %+v", invoice)
	}

	var second cfdiUploadView
	s.rosa.uploadCFDI(s.casa.ID, sample("pago-ppd")).expect(http.StatusOK).decode(&second)
	payment := second.Results[0].Document
	if payment.Kind != "P" || payment.PaymentAmountCents == nil || *payment.PaymentAmountCents != 1906667 || payment.Status != "pending" {
		t.Fatalf("el complemento debía quedar pendiente con lo pagado: %+v", payment)
	}
	settled := s.rosa.cfdiDetail(s, invoice.ID)
	if settled.Status != "linked" || settled.BalanceCents != 0 || settled.PaidCents != 1906667 || len(settled.Links) != 0 {
		t.Errorf("con su complemento, la PPD debía quedar saldada: %+v", settled.cfdiView)
	}
	if len(settled.Payments) != 1 || settled.Payments[0].PaymentUUID != synth.UUIDPaymentPPD {
		t.Errorf("la PPD debía mostrar su pago: %+v", settled.Payments)
	}
	paymentDetail := s.rosa.cfdiDetail(s, payment.ID)
	if paymentDetail.ExpectedType != "income" || len(paymentDetail.Payments) != 1 ||
		paymentDetail.Payments[0].RelatedDocumentID == nil || *paymentDetail.Payments[0].RelatedDocumentID != invoice.ID {
		t.Errorf("el complemento debía señalar su factura: %+v", paymentDetail)
	}

	// La factura saldada no se ignora. Ignorar el complemento (cancelado ante el SAT) deja de
	// contar lo que pagó: la factura vuelve a pendiente. Restaurarlo la vuelve a saldar.
	refused := s.rosa.post(s.base+"/cfdi/"+invoice.ID+"/ignore", nil).expectError(http.StatusConflict, "conflict")
	if !strings.Contains(refused.Message, "ignora ese complemento") {
		t.Errorf("el conflicto debía mandar a ignorar el complemento: %s", refused.Message)
	}
	s.luis.post(s.base+"/cfdi/"+payment.ID+"/ignore", nil).expect(http.StatusOK)
	reopened := s.rosa.cfdiDetail(s, invoice.ID)
	if reopened.Status != "pending" || reopened.BalanceCents != 1906667 || reopened.PaidCents != 0 {
		t.Errorf("sin su complemento, la PPD debía volver a pendiente sin pagos: %+v", reopened.cfdiView)
	}
	if len(reopened.Payments) != 1 || reopened.Payments[0].PaymentStatus != "ignored" {
		t.Errorf("la PPD debía mostrar su pago como ignorado: %+v", reopened.Payments)
	}
	s.luis.post(s.base+"/cfdi/"+payment.ID+"/restore", nil).expect(http.StatusOK)
	if again := s.rosa.cfdiDetail(s, invoice.ID); again.Status != "linked" || again.BalanceCents != 0 || again.PaidCents != 1906667 {
		t.Errorf("con el complemento de vuelta, la PPD debía quedar saldada: %+v", again.cfdiView)
	}

	// El depósito del pago se propone y se liga al complemento, no a la factura.
	deposit := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type": "income", "account_id": s.debit.ID, "amount_cents": 1906667, "date": "2026-12-02",
	})
	paymentDetail = s.rosa.cfdiDetail(s, payment.ID)
	if len(paymentDetail.PaymentGroups) != 1 || !paymentDetail.PaymentGroups[0].Linkable ||
		len(paymentDetail.PaymentGroups[0].Candidates) != 1 || paymentDetail.PaymentGroups[0].Candidates[0].ID != deposit.ID {
		t.Errorf("el complemento debía proponer el depósito del día del pago: %+v", paymentDetail.PaymentGroups)
	}
	var paid cfdiDetailView
	s.rosa.post(s.base+"/cfdi/"+payment.ID+"/link", map[string]any{"transaction_id": deposit.ID}).
		expect(http.StatusOK).decode(&paid)
	if paid.Status != "linked" || len(paid.Links) != 1 || paid.Links[0].Source != "complement" ||
		paid.Links[0].DocumentID == nil || *paid.Links[0].DocumentID != invoice.ID || paid.Links[0].TransactionCents != 1906667 {
		t.Errorf("el complemento debía quedar ligado al depósito por su factura: %+v", paid)
	}
	// La liga del complemento no suma otra vez a la factura: su pago ya cuenta.
	if again := s.rosa.cfdiDetail(s, invoice.ID); again.AppliedCents != 1906667 || again.OverAppliedCents != 0 || len(again.Links) != 1 {
		t.Errorf("la factura debía mostrar la liga del complemento sin aplicar de más: %+v", again)
	}

	// Los complementos no cuentan en los totales: su factura ya cuenta.
	var december cfdiPageView
	s.rosa.get(s.base + "/cfdi?month=2026-12").expect(http.StatusOK).decode(&december)
	if len(december.Items) != 1 || december.Totals.Issued.TotalCents != 0 {
		t.Errorf("el complemento de diciembre no debía sumar: %+v", december.Totals)
	}
}

// TestCFDICreateTransaction comprueba el alta de un movimiento desde un CFDI (paso 8 del prompt):
// un gasto de una factura recibida, uno en dólares convertido con el tipo de cambio del CFDI, una
// devolución de una nota de crédito y el sentido que se pregunta cuando ningún RFC coincide.
func TestCFDICreateTransaction(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	addRosaRFC(s)
	var upload cfdiUploadView
	s.luis.uploadCFDI(s.casa.ID, sample("recibida-pue"), sample("recibida-usd"), sample("nota-credito"), sample("ajena")).
		expect(http.StatusOK).decode(&upload)
	_, _, received := upload.result(t, "recibida-pue.xml")
	_, _, usd := upload.result(t, "recibida-usd.xml")
	_, _, credit := upload.result(t, "nota-credito.xml")
	_, _, stranger := upload.result(t, "ajena.xml")

	// La factura recibida: un gasto de negocio en la tarjeta, con la fecha, el importe y la
	// descripción del CFDI.
	s.carla.post(s.base+"/cfdi/"+received.ID+"/transaction", map[string]any{"account_id": s.platinum.ID}).
		expectError(http.StatusForbidden, "forbidden")
	var created cfdiDetailView
	s.luis.post(s.base+"/cfdi/"+received.ID+"/transaction", map[string]any{"account_id": s.platinum.ID}).
		expect(http.StatusCreated).decode(&created)
	if created.Status != "linked" || len(created.Links) != 1 {
		t.Fatalf("la factura debía quedar ligada a su gasto: %+v", created.cfdiView)
	}
	var expense struct {
		Type        string `json:"type"`
		Date        string `json:"date"`
		AmountCents int64  `json:"amount_cents"`
		Description string `json:"description"`
		Source      string `json:"source"`
		IsBusiness  bool   `json:"is_business"`
	}
	s.rosa.get(s.base + "/transactions/" + created.Links[0].Transaction.ID).expect(http.StatusOK).decode(&expense)
	if expense.Type != "expense" || expense.Date != "2026-11-08" || expense.AmountCents != 145000 ||
		expense.Source != "cfdi" || !expense.IsBusiness || !strings.HasPrefix(expense.Description, "Factura F-5521 ") {
		t.Errorf("el gasto no salió del CFDI: %+v", expense)
	}
	s.luis.post(s.base+"/cfdi/"+received.ID+"/transaction", map[string]any{"account_id": s.platinum.ID}).
		expectError(http.StatusConflict, "conflict")

	// En dólares, en una cuenta en pesos: el importe en pesos con el tipo de cambio del CFDI.
	var converted cfdiDetailView
	s.luis.post(s.base+"/cfdi/"+usd.ID+"/transaction", map[string]any{"account_id": s.debit.ID, "is_business": false}).
		expect(http.StatusCreated).decode(&converted)
	var foreign struct {
		AmountCents         int64   `json:"amount_cents"`
		OriginalCurrency    *string `json:"original_currency"`
		OriginalAmountCents *int64  `json:"original_amount_cents"`
		IsBusiness          bool    `json:"is_business"`
	}
	s.rosa.get(s.base + "/transactions/" + converted.Links[0].Transaction.ID).expect(http.StatusOK).decode(&foreign)
	if foreign.AmountCents != 200100 || foreign.OriginalCurrency == nil || *foreign.OriginalCurrency != "USD" ||
		foreign.OriginalAmountCents == nil || *foreign.OriginalAmountCents != 11600 || foreign.IsBusiness {
		t.Errorf("el gasto en dólares debía convertirse con el tipo del CFDI: %+v", foreign)
	}

	// La nota de crédito recibida es una devolución.
	var refund cfdiDetailView
	s.luis.post(s.base+"/cfdi/"+credit.ID+"/transaction", map[string]any{"account_id": s.debit.ID}).
		expect(http.StatusCreated).decode(&refund)
	if refund.ExpectedType != "refund" {
		t.Errorf("la nota de crédito recibida debía ser una devolución: %+v", refund.ExpectedType)
	}

	// La ajena no tiene sentido: primero se pregunta, luego ya se puede crear su movimiento.
	s.luis.post(s.base+"/cfdi/"+stranger.ID+"/transaction", map[string]any{"account_id": s.debit.ID}).
		expectError(http.StatusConflict, "conflict")
	s.luis.put(s.base+"/cfdi/"+stranger.ID+"/direction", map[string]any{"direction": "sideways"}).
		expectError(http.StatusBadRequest, "validation_failed")
	var answered cfdiDetailView
	s.luis.put(s.base+"/cfdi/"+stranger.ID+"/direction", map[string]any{"direction": "received"}).
		expect(http.StatusOK).decode(&answered)
	if answered.Direction == nil || *answered.Direction != "received" || answered.ExpectedType != "expense" {
		t.Errorf("la ajena debía quedar como recibida: %+v", answered)
	}
	if f.auditCount("cfdi.direction_set") != 1 {
		t.Errorf("la bitácora debía tener el sentido indicado")
	}
	s.luis.post(s.base+"/cfdi/"+stranger.ID+"/transaction", map[string]any{"account_id": s.debit.ID, "date": "2026-11-19"}).
		expect(http.StatusCreated)
	s.luis.put(s.base+"/cfdi/"+stranger.ID+"/direction", map[string]any{"direction": "issued"}).
		expectError(http.StatusConflict, "conflict")
}

// TestCFDIUploadLimits comprueba que el permiso se revisa antes de descomprimir (quien solo
// consulta recibe 403 aunque el ZIP pase del máximo de XML) y que un XML con un importe enorme es
// un error de ese archivo, sin tumbar la subida.
func TestCFDIUploadLimits(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()

	entries := []synth.ZIPEntry{}
	for index := range 201 {
		entries = append(entries, synth.ZIPEntry{Name: fmt.Sprintf("%03d.xml", index), Data: []byte(`<a/>`)})
	}
	many := cfdiFile{name: "muchos.zip", data: synth.ZIP(entries)}
	s.carla.uploadCFDI(s.casa.ID, many).expectError(http.StatusForbidden, "forbidden")
	tooMany := s.rosa.uploadCFDI(s.casa.ID, many).expectError(http.StatusBadRequest, "validation_failed")
	if !strings.Contains(tooMany.Fields["files"], "200") {
		t.Errorf("el error debía decir el máximo de XML: %+v", tooMany.Fields)
	}

	huge := synth.SampleCFDI("recibida-usd")
	huge.Total, huge.ExchangeRate = "999999999999999", "99999999"
	var upload cfdiUploadView
	s.rosa.uploadCFDI(s.casa.ID, cfdiFile{name: "enorme.xml", data: huge.XML()}, sample("recibida-pue")).
		expect(http.StatusOK).decode(&upload)
	if upload.New != 1 || upload.Errors != 1 {
		t.Errorf("el importe enorme debía ser un error y la otra factura, nueva: %+v", upload)
	}
	if status, message, _ := upload.result(t, "enorme.xml"); status != "error" || !strings.Contains(message, "demasiado grande") {
		t.Errorf("el XML enorme debía decir que el importe es demasiado grande: %s %s", status, message)
	}
}

// TestCFDIUploadsTakeTurns comprueba que una subida espera el candado de los CFDI de su espacio
// (clase 8725 con el espacio, como lockSpaceCFDI): sin él, dos subidas a la vez, una con la factura
// y otra con su complemento, no se ven y la relación del pago con su factura se pierde.
func TestCFDIUploadsTakeTurns(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	ctx := context.Background()

	holder, err := f.database.Owner.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_xact_lock(8725, hashtext($1))`, s.casa.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan *response, 1)
	go func() { done <- s.rosa.uploadCFDI(s.casa.ID, sample("emitida-ppd")) }()
	select {
	case <-done:
		t.Fatal("la subida no debía terminar mientras otra tiene el candado de los CFDI del espacio")
	case <-time.After(300 * time.Millisecond):
	}
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var upload cfdiUploadView
	(<-done).expect(http.StatusOK).decode(&upload)
	if upload.New != 1 {
		t.Errorf("al soltar el candado, la subida debía terminar: %+v", upload)
	}
}

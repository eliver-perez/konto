package e2e

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/synth"
)

// cfdiRow es un CFDI como lo devuelve la API, con lo que revisa la prueba.
type cfdiRow struct {
	ID        string  `json:"id"`
	UUID      string  `json:"uuid"`
	Direction *string `json:"direction"`
	Status    string  `json:"status"`
	// BalanceCents es lo que le falta a la factura (etapa 8: una factura se liga con varios pagos).
	BalanceCents int64 `json:"balance_cents"`
	// Payments son los pagos que dicen los complementos (etapa 8: parcialidades y otra moneda).
	Payments []struct {
		PaidCents   int64   `json:"paid_cents"`
		Equivalence *string `json:"equivalence"`
	} `json:"payments"`
	Links []struct {
		Transaction struct {
			ID string `json:"id"`
		} `json:"transaction"`
	} `json:"links"`
	Candidates []struct {
		ID string `json:"id"`
	} `json:"candidates"`
}

// cfdiUpload es el resultado de una subida de CFDI.
type cfdiUpload struct {
	Results []struct {
		FileName string   `json:"file_name"`
		Status   string   `json:"status"`
		Document *cfdiRow `json:"document"`
	} `json:"results"`
	New        int `json:"new"`
	Duplicates int `json:"duplicates"`
	Errors     int `json:"errors"`
	Unknown    int `json:"unknown"`
}

// document busca en la subida el CFDI con ese UUID.
func (upload cfdiUpload) document(t *testing.T, uuid string) cfdiRow {
	t.Helper()
	for _, result := range upload.Results {
		if result.Document != nil && result.Document.UUID == uuid && result.Status == "new" {
			return *result.Document
		}
	}
	t.Fatalf("la subida no trae como nuevo el CFDI %s", uuid)
	return cfdiRow{}
}

// uploadFiles manda archivos en un formulario multipart, un campo files por archivo, como lo
// manda el frontend al subir CFDI.
func (b *browser) uploadFiles(path string, files map[string][]byte) response {
	b.t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for name, content := range files {
		part, err := writer.CreateFormFile("files", name)
		if err != nil {
			b.t.Fatal(err)
		}
		if _, err := part.Write(content); err != nil {
			b.t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		b.t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, b.baseURL+path, &body)
	if err != nil {
		b.t.Fatal(err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Origin", b.baseURL)
	request.Header.Set("X-CSRF-Token", b.csrf)
	answer, err := b.client.Do(request)
	if err != nil {
		b.t.Fatalf("POST %s: el servidor no respondió: %v", path, err)
	}
	defer answer.Body.Close()
	content, err := io.ReadAll(answer.Body)
	if err != nil {
		b.t.Fatalf("POST %s: no se pudo leer la respuesta: %v", path, err)
	}
	return response{t: b.t, label: "POST " + path, status: answer.StatusCode, header: answer.Header, body: content}
}

// sectionNames son los archivos de sección del frontend (web/src/sections): ninguno debe bajar
// con la página de acceso.
var sectionNames = []string{
	"dashboard", "admin", "movements", "accounts", "cards", "imports", "settings", "myAccount",
	"capture", "income", "cfdi",
}

// TestCFDIAcceptance recorre los CFDI de las etapas 7 y 8 contra el binario real: la página de
// acceso solo pide el paquete inicial (las secciones bajan aparte); la titular agrega su RFC, sube
// un ZIP con facturas emitidas y recibidas, una ajena y una copia, y cada archivo sale con su
// resultado; los totales del mes cuadran con los XML; una factura PUE se liga con su depósito y el
// movimiento muestra su CFDI; una PPD queda pendiente hasta que llega su complemento de pago. De la
// etapa 8: un depósito paga tres facturas, una factura se salda en tres parcialidades y una en
// pesos se salda con un pago en dólares.
func TestCFDIAcceptance(t *testing.T) {
	deployed := newDeployment(t)
	konto, baseURL, mailDir := deployed.konto, deployed.baseURL, deployed.mailDir

	step(t, "se prepara un cliente con su titular y el espacio «Casa»")
	konto.run(t, "migrate")
	created := konto.run(t, "admin", "create-superadmin", "--email", superadminEmail, "--name", superadminName)
	konto.start(t, "api")
	konto.start(t, "worker")
	waitForHealth(t, baseURL)
	root, _ := acceptInvitation(t, baseURL, created, superadminPassword)
	activateTwoFactor(t, root, superadminPassword)
	var client clientRow
	root.post("/api/v1/admin/clients", map[string]string{
		"name":        ledgerClientName,
		"owner_name":  ledgerOwnerName,
		"owner_email": ledgerOwnerEmail,
		"timezone":    ledgerTimezone,
	}).expect(http.StatusCreated).decode(&client)
	owner, _ := acceptInvitation(t, baseURL,
		waitForMail(t, mailDir, "invitation", ledgerOwnerEmail, baseURL+"/invitacion#token="), ledgerOwnerPass)
	var home spaceRow
	owner.post("/api/v1/client/spaces", map[string]string{"name": ledgerSpaceName}).
		expect(http.StatusCreated).decode(&home)
	space := "/api/v1/spaces/" + home.ID

	step(t, "la página de acceso solo pide el paquete inicial; las secciones bajan aparte")
	page := newBrowser(t, baseURL).get("/entrar").expect(http.StatusOK).text()
	scripts := regexp.MustCompile(`(?:src|href)="(/assets/[^"]+\.js)"`).FindAllStringSubmatch(page, -1)
	if len(scripts) == 0 {
		t.Fatalf("la página de acceso no pide ningún script: %s", page)
	}
	for _, script := range scripts {
		for _, section := range sectionNames {
			if strings.HasPrefix(script[1], "/assets/"+section+"-") {
				t.Errorf("la página de acceso pide la sección %s: %s", section, script[1])
			}
		}
	}
	entry := newBrowser(t, baseURL).get(scripts[0][1]).expect(http.StatusOK)
	if size := len(entry.body); size > 500*1024 {
		t.Errorf("el paquete inicial pesa %d bytes: debía quedar debajo de 500 kB", size)
	}
	if !strings.Contains(entry.text(), "cfdi-") {
		t.Errorf("el paquete inicial debía saber dónde está la sección de CFDI")
	}

	step(t, "la titular agrega su RFC y captura el depósito de su cliente")
	owner.post(space+"/tax-ids", map[string]string{"rfc": synth.RFCRosa, "name": ledgerOwnerName}).
		expect(http.StatusCreated)
	var debit struct {
		ID string `json:"id"`
	}
	owner.post(space+"/accounts", map[string]any{
		"kind":                  "debit",
		"name":                  "Nómina",
		"opening_balance_cents": 0,
		"opening_date":          "2026-10-01",
	}).expect(http.StatusCreated).decode(&debit)
	var deposit struct {
		ID string `json:"id"`
	}
	owner.post(space+"/transactions", map[string]any{
		"type":         "income",
		"account_id":   debit.ID,
		"amount_cents": 1160000,
		"date":         "2026-11-07",
		"description":  "DEPOSITO CLIENTE",
	}).expect(http.StatusCreated).decode(&deposit)

	step(t, "sube un ZIP con emitidas, recibidas, una ajena y una copia: cada archivo con su resultado")
	var upload cfdiUpload
	owner.uploadFiles(space+"/cfdi", map[string][]byte{"lote-noviembre.zip": synth.BatchZIP()}).
		expect(http.StatusOK).decode(&upload)
	if upload.New != 6 || upload.Duplicates != 1 || upload.Errors != 0 || upload.Unknown != 1 {
		t.Fatalf("el ZIP debía dar 6 nuevos (uno sin sentido) y 1 repetido: %+v", upload)
	}
	for uuid, direction := range map[string]string{
		synth.UUIDIssuedPUE:   "issued",
		synth.UUIDIssuedPPD:   "issued",
		synth.UUIDReceivedPUE: "received",
		synth.UUIDReceivedUSD: "received",
		synth.UUIDCreditNote:  "received",
	} {
		if got := upload.document(t, uuid); got.Direction == nil || *got.Direction != direction {
			t.Errorf("el CFDI %s debía quedar %s: %+v", uuid, direction, got.Direction)
		}
	}
	if got := upload.document(t, synth.UUIDStranger); got.Direction != nil {
		t.Errorf("la ajena debía quedar sin sentido: %+v", got.Direction)
	}

	step(t, "los totales de noviembre cuadran con los XML")
	var month struct {
		Totals struct {
			Issued struct {
				TotalCents int64 `json:"total_cents"`
			} `json:"issued"`
			Received struct {
				TotalCents int64 `json:"total_cents"`
			} `json:"received"`
			Unknown int `json:"unknown"`
		} `json:"totals"`
	}
	owner.get(space + "/cfdi?month=2026-11").expect(http.StatusOK).decode(&month)
	// Emitido: 11,600.00 + 19,066.67. Recibido: 1,450.00 + 116.00 USD × 17.25 − 290.00.
	if month.Totals.Issued.TotalCents != 3066667 || month.Totals.Received.TotalCents != 316100 || month.Totals.Unknown != 1 {
		t.Errorf("los totales de noviembre no cuadran con los XML: %+v", month.Totals)
	}

	step(t, "la factura PUE se liga con su depósito y el movimiento muestra su CFDI")
	pue := upload.document(t, synth.UUIDIssuedPUE)
	var detail cfdiRow
	owner.get(space + "/cfdi/" + pue.ID).expect(http.StatusOK).decode(&detail)
	if len(detail.Candidates) != 1 || detail.Candidates[0].ID != deposit.ID {
		t.Fatalf("el depósito debía proponerse para la factura: %+v", detail.Candidates)
	}
	owner.post(space+"/cfdi/"+pue.ID+"/link", map[string]string{"transaction_id": deposit.ID}).
		expect(http.StatusOK).decode(&detail)
	if detail.Status != "linked" || len(detail.Links) != 1 || detail.Links[0].Transaction.ID != deposit.ID {
		t.Errorf("la factura debía quedar ligada al depósito: %+v", detail)
	}
	var movement struct {
		CFDI *struct {
			Links []struct {
				DocumentID string `json:"document_id"`
			} `json:"links"`
		} `json:"cfdi"`
	}
	owner.get(space + "/transactions/" + deposit.ID).expect(http.StatusOK).decode(&movement)
	if movement.CFDI == nil || len(movement.CFDI.Links) != 1 || movement.CFDI.Links[0].DocumentID != pue.ID {
		t.Errorf("el movimiento debía mostrar su CFDI: %+v", movement.CFDI)
	}

	step(t, "la PPD queda pendiente hasta que llega su complemento de pago")
	ppd := upload.document(t, synth.UUIDIssuedPPD)
	owner.get(space + "/cfdi/" + ppd.ID).expect(http.StatusOK).decode(&detail)
	if detail.Status != "pending" || detail.BalanceCents == 0 {
		t.Errorf("la PPD debía seguir pendiente sin su complemento: %+v", detail)
	}
	var payment cfdiUpload
	owner.uploadFiles(space+"/cfdi", map[string][]byte{"pago-ppd.xml": synth.SampleCFDI("pago-ppd").XML()}).
		expect(http.StatusOK).decode(&payment)
	if payment.New != 1 {
		t.Fatalf("el complemento debía subir como nuevo: %+v", payment)
	}
	owner.get(space + "/cfdi/" + ppd.ID).expect(http.StatusOK).decode(&detail)
	if detail.Status != "linked" || detail.BalanceCents != 0 {
		t.Errorf("con su complemento, la PPD debía quedar saldada: %+v", detail)
	}

	step(t, "etapa 8: un depósito se reparte entre tres facturas y cada una queda saldada")
	var three cfdiUpload
	owner.uploadFiles(space+"/cfdi", map[string][]byte{
		"emitida-tres-a.xml": synth.SampleCFDI("emitida-tres-a").XML(),
		"emitida-tres-b.xml": synth.SampleCFDI("emitida-tres-b").XML(),
		"emitida-tres-c.xml": synth.SampleCFDI("emitida-tres-c").XML(),
	}).expect(http.StatusOK).decode(&three)
	invoices := []cfdiRow{
		three.document(t, synth.UUIDThreeA),
		three.document(t, synth.UUIDThreeB),
		three.document(t, synth.UUIDThreeC),
	}
	var shared struct {
		ID string `json:"id"`
	}
	owner.post(space+"/transactions", map[string]any{
		"type":         "income",
		"account_id":   debit.ID,
		"amount_cents": 1972000,
		"date":         "2026-12-10",
		"description":  "DEPOSITO TRES FACTURAS",
	}).expect(http.StatusCreated).decode(&shared)
	var proposal struct {
		Invoices []struct {
			Document struct {
				ID string `json:"id"`
			} `json:"document"`
			Selected         bool  `json:"selected"`
			AppliedCents     int64 `json:"applied_cents"`
			TransactionCents int64 `json:"transaction_cents"`
		} `json:"invoices"`
		UnassignedCents int64 `json:"unassigned_cents"`
	}
	allocation := space + "/transactions/" + shared.ID
	owner.get(allocation + "/cfdi-allocation?documents=" + invoices[0].ID + "," + invoices[1].ID + "," + invoices[2].ID).
		expect(http.StatusOK).decode(&proposal)
	var links []map[string]any
	for _, invoice := range proposal.Invoices {
		if invoice.Selected {
			links = append(links, map[string]any{
				"document_id":       invoice.Document.ID,
				"applied_cents":     invoice.AppliedCents,
				"transaction_cents": invoice.TransactionCents,
			})
		}
	}
	if len(links) != 3 || proposal.UnassignedCents != 0 {
		t.Fatalf("la propuesta debía repartir todo el depósito entre las tres facturas: %+v", proposal)
	}
	owner.put(allocation+"/cfdi-links", map[string]any{"links": links}).expect(http.StatusOK)
	for _, invoice := range invoices {
		owner.get(space + "/cfdi/" + invoice.ID).expect(http.StatusOK).decode(&detail)
		if detail.Status != "linked" || detail.BalanceCents != 0 || len(detail.Links) != 1 ||
			detail.Links[0].Transaction.ID != shared.ID {
			t.Errorf("la factura %s debía quedar saldada con el depósito: %+v", invoice.UUID, detail)
		}
	}
	owner.get(space + "/transactions/" + shared.ID).expect(http.StatusOK).decode(&movement)
	if movement.CFDI == nil || len(movement.CFDI.Links) != 3 {
		t.Errorf("el depósito debía mostrar sus tres facturas: %+v", movement.CFDI)
	}

	step(t, "etapa 8: una factura en parcialidades llega a cero con tres pagos")
	var installments cfdiUpload
	owner.uploadFiles(space+"/cfdi", map[string][]byte{
		"emitida-parcialidades.xml": synth.SampleCFDI("emitida-parcialidades").XML(),
	}).expect(http.StatusOK).decode(&installments)
	staged := installments.document(t, synth.UUIDInstallments)
	for _, name := range []string{"pago-parcialidad-1", "pago-parcialidad-2", "pago-parcialidad-3"} {
		owner.uploadFiles(space+"/cfdi", map[string][]byte{name + ".xml": synth.SampleCFDI(name).XML()}).
			expect(http.StatusOK).decode(&payment)
		if payment.New != 1 {
			t.Fatalf("%s debía subir como nuevo: %+v", name, payment)
		}
	}
	owner.get(space + "/cfdi/" + staged.ID).expect(http.StatusOK).decode(&detail)
	if detail.Status != "linked" || detail.BalanceCents != 0 || len(detail.Payments) != 3 {
		t.Errorf("con sus tres parcialidades la factura debía quedar saldada: %+v", detail)
	}

	step(t, "etapa 8: una factura en pesos se salda con un pago en dólares y su equivalencia")
	var currencies cfdiUpload
	owner.uploadFiles(space+"/cfdi", map[string][]byte{
		"emitida-pesos.xml": synth.SampleCFDI("emitida-pesos").XML(),
		"pago-dolares.xml":  synth.SampleCFDI("pago-dolares").XML(),
	}).expect(http.StatusOK).decode(&currencies)
	pesos := currencies.document(t, synth.UUIDPesosInvoice)
	owner.get(space + "/cfdi/" + pesos.ID).expect(http.StatusOK).decode(&detail)
	if detail.Status != "linked" || detail.BalanceCents != 0 || len(detail.Payments) != 1 ||
		detail.Payments[0].Equivalence == nil || *detail.Payments[0].Equivalence != "17.7331" {
		t.Errorf("la factura en pesos debía saldarse con la equivalencia del pago en dólares: %+v", detail)
	}
}

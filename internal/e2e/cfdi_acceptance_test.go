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
	ID          string  `json:"id"`
	UUID        string  `json:"uuid"`
	Direction   *string `json:"direction"`
	Status      string  `json:"status"`
	Settled     bool    `json:"settled"`
	Transaction *struct {
		ID string `json:"id"`
	} `json:"transaction"`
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

// TestCFDIAcceptance recorre los CFDI de la etapa 7 contra el binario real: la página de acceso
// solo pide el paquete inicial (las secciones bajan aparte); la titular agrega su RFC, sube un ZIP
// con facturas emitidas y recibidas, una ajena y una copia, y cada archivo sale con su resultado;
// los totales del mes cuadran con los XML; una factura PUE se liga con su depósito y el movimiento
// muestra su CFDI; una PPD queda pendiente hasta que llega su complemento de pago.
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
	if detail.Status != "linked" || detail.Transaction == nil || detail.Transaction.ID != deposit.ID {
		t.Errorf("la factura debía quedar ligada al depósito: %+v", detail)
	}
	var movement struct {
		CFDI *struct {
			ID string `json:"id"`
		} `json:"cfdi"`
	}
	owner.get(space + "/transactions/" + deposit.ID).expect(http.StatusOK).decode(&movement)
	if movement.CFDI == nil || movement.CFDI.ID != pue.ID {
		t.Errorf("el movimiento debía mostrar su CFDI: %+v", movement.CFDI)
	}

	step(t, "la PPD queda pendiente hasta que llega su complemento de pago")
	ppd := upload.document(t, synth.UUIDIssuedPPD)
	owner.get(space + "/cfdi/" + ppd.ID).expect(http.StatusOK).decode(&detail)
	if detail.Status != "pending" || detail.Settled {
		t.Errorf("la PPD debía seguir pendiente sin su complemento: %+v", detail)
	}
	var payment cfdiUpload
	owner.uploadFiles(space+"/cfdi", map[string][]byte{"pago-ppd.xml": synth.SampleCFDI("pago-ppd").XML()}).
		expect(http.StatusOK).decode(&payment)
	if payment.New != 1 {
		t.Fatalf("el complemento debía subir como nuevo: %+v", payment)
	}
	owner.get(space + "/cfdi/" + ppd.ID).expect(http.StatusOK).decode(&detail)
	if detail.Status != "linked" || !detail.Settled {
		t.Errorf("con su complemento, la PPD debía quedar saldada: %+v", detail)
	}
}

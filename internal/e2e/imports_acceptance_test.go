package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/synth"
)

// importRow es una importación como la devuelve la API, con lo que revisa la prueba.
type importRow struct {
	ID           string  `json:"id"`
	Status       string  `json:"status"`
	ProfileName  *string `json:"profile_name"`
	Generic      bool    `json:"generic"`
	LineCount    int     `json:"line_count"`
	CardPeriodID *string `json:"card_period_id"`
	Totals       struct {
		Checked  bool `json:"checked"`
		Balanced bool `json:"balanced"`
	} `json:"totals"`
}

// statementPeriodRow es un periodo de tarjeta con los datos del estado de cuenta.
type statementPeriodRow struct {
	ID                      string  `json:"id"`
	StatementDate           string  `json:"statement_date"`
	StatementBalanceCents   *int64  `json:"statement_balance_cents"`
	MinimumPaymentSource    string  `json:"minimum_payment_source"`
	NoInterestPaymentSource string  `json:"no_interest_payment_source"`
	Source                  *string `json:"source"`
}

// multipart manda un formulario multipart/form-data con campos de texto y un archivo, como lo
// manda el frontend al subir un PDF.
func (b *browser) multipart(path string, fields map[string]string, fileName string, content []byte) response {
	b.t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for name, value := range fields {
		if err := writer.WriteField(name, value); err != nil {
			b.t.Fatal(err)
		}
	}
	part, err := writer.CreateFormFile("file", fileName)
	if err != nil {
		b.t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		b.t.Fatal(err)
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
	content, err = io.ReadAll(answer.Body)
	if err != nil {
		b.t.Fatalf("POST %s: no se pudo leer la respuesta: %v", path, err)
	}
	return response{t: b.t, label: "POST " + path, status: answer.StatusCode, header: answer.Header, body: content}
}

// waitForImport espera a que el worker termine de leer una importación (sale de la cola) y la
// devuelve.
func waitForImport(t *testing.T, owner *browser, space string, importID string) importRow {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for {
		var item importRow
		owner.get(space + "/imports/" + importID).expect(http.StatusOK).decode(&item)
		if item.Status != "queued" && item.Status != "processing" {
			return item
		}
		if time.Now().After(deadline) {
			t.Fatalf("el worker no leyó la importación a tiempo: sigue en %s", item.Status)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// TestImportsAcceptance recorre la importación de estados de cuenta de la etapa 6 contra el
// binario real: el superadministrador crea el perfil de un banco desde el probador del panel sin
// tocar código y lo publica; la titular sube un estado de cuenta sintético de su tarjeta, el
// worker lo lee con ese perfil y avisa por correo, la vista previa trae todas las líneas, al
// confirmar el periodo de la tarjeta toma los datos con origen «estado de cuenta», las líneas sin
// categoría quedan «Por identificar» y el mismo archivo ya no se puede volver a subir.
func TestImportsAcceptance(t *testing.T) {
	deployed := newDeployment(t)
	konto, baseURL, mailDir := deployed.konto, deployed.baseURL, deployed.mailDir
	statement := synth.Statements()[1]
	rules, err := os.ReadFile(filepath.Join("..", "..", "testdata", "profiles", "imaginaria-tarjeta.json"))
	if err != nil {
		t.Fatal(err)
	}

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

	step(t, "el superadministrador crea el perfil del banco desde el probador, sin código, y lo publica")
	var bank struct {
		ID string `json:"id"`
	}
	root.post("/api/v1/admin/catalog/banks", map[string]string{"name": statement.Bank, "short_name": "Imaginaria"}).
		expect(http.StatusCreated).decode(&bank)
	var profile struct {
		ID string `json:"id"`
	}
	root.post("/api/v1/admin/profiles", map[string]string{"name": "Tarjeta Imaginaria", "bank_id": bank.ID, "kind": "credit_card"}).
		expect(http.StatusCreated).decode(&profile)
	var text struct {
		Token string `json:"token"`
	}
	root.multipart("/api/v1/admin/profile-tester/text", nil, "prueba.pdf", statement.TextPDF()).
		expect(http.StatusOK).decode(&text)
	var tried struct {
		Result *struct {
			Detected bool              `json:"detected"`
			Lines    []json.RawMessage `json:"lines"`
			Totals   struct {
				Balanced bool `json:"balanced"`
			} `json:"totals"`
		} `json:"result"`
	}
	root.post("/api/v1/admin/profile-tester/read", map[string]any{
		"token":        text.Token,
		"rules":        json.RawMessage(rules),
		"account_kind": "credit_card",
	}).expect(http.StatusOK).decode(&tried)
	if tried.Result == nil || !tried.Result.Detected || !tried.Result.Totals.Balanced || len(tried.Result.Lines) != len(statement.Movements) {
		t.Fatalf("el probador debía leer todo el estado de cuenta con las reglas: %+v", tried.Result)
	}
	root.put("/api/v1/admin/profiles/"+profile.ID+"/draft", map[string]any{"rules": json.RawMessage(rules)}).
		expect(http.StatusOK)
	root.post("/api/v1/admin/profiles/"+profile.ID+"/publish", map[string]string{"notes": "Primera versión"}).
		expect(http.StatusOK)

	step(t, "la titular da de alta su tarjeta y sube el estado de cuenta")
	var people struct {
		Items []personRow `json:"items"`
	}
	owner.get(space + "/people").expect(http.StatusOK).decode(&people)
	rosaPerson := ""
	for _, person := range people.Items {
		if person.Name == ledgerOwnerName {
			rosaPerson = person.ID
		}
	}
	var card struct {
		ID string `json:"id"`
	}
	owner.post(space+"/accounts", map[string]any{
		"kind":               "credit_card",
		"name":               "Imaginaria",
		"bank_id":            bank.ID,
		"opening_date":       "2026-09-01",
		"credit_limit_cents": 5000000,
		"statement_day":      4,
		"payment_due_rule":   "days_after_statement",
		"payment_due_days":   20,
		"plastics":           []map[string]any{{"person_id": rosaPerson, "last4": "3307"}},
	}).expect(http.StatusCreated).decode(&card)
	var uploaded importRow
	owner.multipart(space+"/imports", map[string]string{"account_id": card.ID}, "estado-noviembre.pdf", statement.TextPDF()).
		expect(http.StatusCreated).decode(&uploaded)

	step(t, "el worker lo lee con el perfil publicado y avisa por correo")
	read := waitForImport(t, owner, space, uploaded.ID)
	if read.Status != "review" || read.Generic || read.ProfileName == nil || *read.ProfileName != "Tarjeta Imaginaria" ||
		read.LineCount != len(statement.Movements) || !read.Totals.Balanced {
		t.Fatalf("la importación debía quedar en revisión, leída con el perfil y cuadrada: %+v", read)
	}
	waitForMail(t, mailDir, "statement_ready", ledgerOwnerEmail, baseURL+"/importaciones/"+uploaded.ID)

	step(t, "la vista previa trae todas las líneas y se confirma")
	var lines struct {
		Items []struct {
			Decision string `json:"decision"`
		} `json:"items"`
	}
	owner.get(space + "/imports/" + uploaded.ID + "/lines").expect(http.StatusOK).decode(&lines)
	if len(lines.Items) != len(statement.Movements) {
		t.Fatalf("la vista previa debía tener %d líneas, tiene %d", len(statement.Movements), len(lines.Items))
	}
	var confirmed importRow
	owner.post(space+"/imports/"+uploaded.ID+"/confirm", nil).expect(http.StatusOK).decode(&confirmed)
	if confirmed.Status != "confirmed" || confirmed.CardPeriodID == nil {
		t.Fatalf("la importación debía quedar confirmada y ligada a su periodo: %+v", confirmed)
	}

	step(t, "el periodo de la tarjeta toma los datos del estado de cuenta")
	var detail struct {
		Periods []statementPeriodRow `json:"periods"`
	}
	owner.get(space + "/cards/" + card.ID).expect(http.StatusOK).decode(&detail)
	var period *statementPeriodRow
	for index := range detail.Periods {
		if detail.Periods[index].ID == *confirmed.CardPeriodID {
			period = &detail.Periods[index]
		}
	}
	if period == nil || period.StatementDate != statement.Summary.StatementDate ||
		period.StatementBalanceCents == nil || *period.StatementBalanceCents != statement.Summary.StatementBalanceCents ||
		period.MinimumPaymentSource != "statement" || period.NoInterestPaymentSource != "statement" ||
		period.Source == nil || *period.Source != "statement" {
		t.Fatalf("el periodo debía tomar el resumen con origen statement: %s", describePeriod(period))
	}

	step(t, "lo que no tiene categoría queda «Por identificar» con origen «Estado de cuenta»")
	var pending struct {
		Items []struct {
			Source string `json:"source"`
		} `json:"items"`
	}
	owner.get(space + "/transactions?status=to_identify&account_id=" + card.ID).expect(http.StatusOK).decode(&pending)
	if len(pending.Items) == 0 {
		t.Fatal("las líneas sin categoría debían quedar «Por identificar»")
	}
	for _, item := range pending.Items {
		if item.Source != "statement" {
			t.Errorf("un movimiento importado debía tener origen statement: %+v", item)
		}
	}

	step(t, "el mismo archivo ya no se puede volver a subir")
	owner.multipart(space+"/imports", map[string]string{"account_id": card.ID}, "otra-vez.pdf", statement.TextPDF()).
		expectError(http.StatusConflict, "conflict")
}

// describePeriod escribe un periodo con sus valores, para el mensaje de una prueba fallida.
func describePeriod(period *statementPeriodRow) string {
	if period == nil {
		return "no se encontró el periodo"
	}
	balance, source := "nil", "nil"
	if period.StatementBalanceCents != nil {
		balance = strconv.FormatInt(*period.StatementBalanceCents, 10)
	}
	if period.Source != nil {
		source = *period.Source
	}
	return fmt.Sprintf("corte %s, saldo %s, mínimo %s, sin intereses %s, origen %s",
		period.StatementDate, balance, period.MinimumPaymentSource, period.NoInterestPaymentSource, source)
}

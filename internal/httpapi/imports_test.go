package httpapi_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/extract"
	"github.com/eliver-perez/konto/internal/importer"
	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
	"github.com/eliver-perez/konto/internal/synth"
)

// importView es una importación de estado de cuenta como la devuelve la API.
type importView struct {
	ID               string  `json:"id"`
	AccountID        string  `json:"account_id"`
	ProfileName      *string `json:"profile_name"`
	Generic          bool    `json:"generic"`
	FileName         string  `json:"file_name"`
	Status           string  `json:"status"`
	ExtractionMethod *string `json:"extraction_method"`
	PageCount        *int    `json:"page_count"`
	Summary          struct {
		StatementDate         string `json:"statement_date"`
		StatementBalanceCents *int64 `json:"statement_balance_cents"`
	} `json:"summary"`
	Warnings []struct {
		Code string `json:"code"`
	} `json:"warnings"`
	Error     *string `json:"error"`
	LineCount int     `json:"line_count"`
}

// hasWarning dice si la importación trae un aviso con ese código.
func (view importView) hasWarning(code string) bool {
	for _, warning := range view.Warnings {
		if warning.Code == code {
			return true
		}
	}
	return false
}

// statementForm arma el cuerpo multipart de una subida: la cuenta, el perfil (vacío para que
// Konto lo elija) y el archivo. Devuelve el cuerpo y su tipo de contenido.
func statementForm(t *testing.T, accountID string, profileID string, name string, content []byte) (string, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("account_id", accountID); err != nil {
		t.Fatal(err)
	}
	if profileID != "" {
		if err := writer.WriteField("profile_id", profileID); err != nil {
			t.Fatal(err)
		}
	}
	part, err := writer.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return body.String(), writer.FormDataContentType()
}

// upload sube un estado de cuenta como lo hace el frontend.
func (b *browser) upload(spaceID string, accountID string, name string, content []byte) *response {
	b.f.t.Helper()
	body, contentType := statementForm(b.f.t, accountID, "", name, content)
	previous := b.contentType
	b.contentType = contentType
	defer func() { b.contentType = previous }()
	return b.post("/api/v1/spaces/"+spaceID+"/imports", body)
}

// importJob arma la cola de importaciones como en el worker, con el mismo almacén de archivos y
// la misma cola de correo que la API. La prueba se omite si faltan Poppler o Tesseract (a menos
// que KONTO_REQUIRE_OCR=1 los exija).
func (f *fixture) importJob() *importer.Job {
	f.t.Helper()
	return f.importJobWith(func(*importer.Options) {})
}

// importJobWith arma la cola de importaciones como importJob, con los cambios que pida la prueba
// sobre sus opciones (por ejemplo, revisar la cola más seguido).
func (f *fixture) importJobWith(change func(options *importer.Options)) *importer.Job {
	f.t.Helper()
	extractor, err := extract.New(extract.Options{TempDir: f.t.TempDir()})
	if err != nil {
		if os.Getenv("KONTO_REQUIRE_OCR") == "1" {
			f.t.Fatal(err)
		}
		f.t.Skip(err)
	}
	options := importer.Options{
		Database:  f.database.App,
		Ledger:    ledger.NewService(spaces.NewService(f.database.App, f.clock.Now), f.clock.Now),
		Store:     f.files,
		Extractor: extractor,
		DataKey:   f.dataKey,
		Queue:     f.mail,
		PublicURL: f.publicURL,
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	change(&options)
	job, err := importer.New(options)
	if err != nil {
		f.t.Fatal(err)
	}
	return job
}

// importStatus lee el estado de una importación con la conexión del dueño.
func (f *fixture) importStatus(importID string) string {
	f.t.Helper()
	const query = `
		SELECT status
		FROM statement_imports
		WHERE id = $1`
	var status string
	if err := f.database.Owner.Pool().QueryRow(f.ctx, query, importID).Scan(&status); err != nil {
		f.t.Fatalf("no se pudo leer el estado de la importación: %v", err)
	}
	return status
}

// runImports atiende la cola hasta vaciarla y devuelve cuántas importaciones procesó.
func runImports(t *testing.T, f *fixture, job *importer.Job) int {
	t.Helper()
	processed := 0
	for {
		found, err := job.RunOnce(f.ctx)
		if err != nil {
			t.Fatalf("no se pudo apartar una importación: %v", err)
		}
		if !found {
			return processed
		}
		processed++
	}
}

// TestStatementUploadAndQueue comprueba la subida de un estado de cuenta y su lectura en el
// worker (sección 10.1, pasos 1 a 4, y paso 10 del prompt de la etapa 6): solo un PDF de quien
// puede capturar, el mismo archivo no se sube dos veces, el worker lo lee con el perfil genérico
// (la cuenta no tiene banco), deja la importación en revisión con sus movimientos y avisa por
// correo; una importación sin archivo termina con su motivo y su aviso, y el panel ve la cola sin
// datos del estado de cuenta.
func TestStatementUploadAndQueue(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	job := f.importJob()
	statement := synth.Statements()[0]
	pdf := statement.TextPDF()

	// Quien solo consulta no sube; un archivo que no es PDF se rechaza en el campo del archivo.
	s.carla.upload(s.casa.ID, s.platinum.ID, "estado.pdf", pdf).expectError(http.StatusForbidden, "forbidden")
	failure := s.rosa.upload(s.casa.ID, s.platinum.ID, "estado.pdf", []byte("no soy un PDF")).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["file"] == "" {
		t.Errorf("el error debía señalar el archivo: %+v", failure)
	}

	// La subida queda en cola; el mismo archivo otra vez es un conflicto.
	var uploaded importView
	s.rosa.upload(s.casa.ID, s.platinum.ID, "Estado Noviembre.pdf", pdf).expect(http.StatusCreated).decode(&uploaded)
	if uploaded.Status != "queued" || uploaded.AccountID != s.platinum.ID || uploaded.FileName != "Estado Noviembre.pdf" {
		t.Errorf("la importación debía quedar en cola: %+v", uploaded)
	}
	s.rosa.upload(s.casa.ID, s.platinum.ID, "copia.pdf", pdf).expectError(http.StatusConflict, "conflict")
	if got := f.auditCount("statement_import.uploaded"); got != 1 {
		t.Errorf("debía quedar una subida en la bitácora, hay %d", got)
	}

	// El worker la lee con el perfil genérico y avisa a quien la subió.
	if processed := runImports(t, f, job); processed != 1 {
		t.Fatalf("el worker debía procesar una importación, procesó %d", processed)
	}
	var read importView
	s.rosa.get(s.base + "/imports/" + uploaded.ID).expect(http.StatusOK).decode(&read)
	if read.Status != "review" || !read.Generic || read.ExtractionMethod == nil || *read.ExtractionMethod != "text" {
		t.Errorf("la importación debía quedar en revisión, leída como texto con el genérico: %+v", read)
	}
	if read.LineCount != len(statement.Movements) || read.PageCount == nil || *read.PageCount != 2 {
		t.Errorf("se esperaban %d movimientos en 2 páginas: %+v", len(statement.Movements), read)
	}
	if read.Summary.StatementDate != statement.Summary.StatementDate ||
		read.Summary.StatementBalanceCents == nil || *read.Summary.StatementBalanceCents != statement.Summary.StatementBalanceCents {
		t.Errorf("el resumen no es el del estado de cuenta: %+v", read.Summary)
	}
	if !read.hasWarning("generic") {
		t.Errorf("la lectura con el genérico debía avisar que hay que revisarla: %+v", read.Warnings)
	}
	if got := f.mailCount("statement_ready", "rosa@example.test"); got != 1 {
		t.Errorf("debía encolarse un aviso de importación lista, hay %d", got)
	}
	var listed struct {
		Items []importView `json:"items"`
	}
	s.carla.get(s.base + "/imports?account_id=" + s.platinum.ID).expect(http.StatusOK).decode(&listed)
	if len(listed.Items) != 1 || listed.Items[0].ID != uploaded.ID {
		t.Errorf("quien consulta debía ver la importación en la lista: %+v", listed)
	}

	// Sin el archivo cifrado, la importación termina con su motivo y su aviso.
	var lost importView
	s.rosa.upload(s.casa.ID, s.debit.ID, "debito.pdf", synth.Statements()[2].TextPDF()).
		expect(http.StatusCreated).decode(&lost)
	f.exec(`
		UPDATE stored_files
		SET path = '00000000000000000000000000000000.bin'
		WHERE id = (
			SELECT file_id
			FROM statement_imports
			WHERE id = $1
		)`, lost.ID)
	if processed := runImports(t, f, job); processed != 1 {
		t.Fatalf("el worker debía procesar una importación, procesó %d", processed)
	}
	s.rosa.get(s.base + "/imports/" + lost.ID).expect(http.StatusOK).decode(&lost)
	if lost.Status != "failed" || lost.Error == nil || *lost.Error != "No se encontró el archivo. Vuelve a subirlo." {
		t.Errorf("la importación sin archivo debía fallar con su motivo: %+v", lost)
	}
	if got := f.mailCount("statement_failed", "rosa@example.test"); got != 1 {
		t.Errorf("debía encolarse un aviso de importación fallida, hay %d", got)
	}

	// El panel ve la cola: una fallida reciente y nada pendiente.
	var status struct {
		Imports struct {
			Queued         int `json:"queued"`
			Processing     int `json:"processing"`
			FailedRecently int `json:"failed_recently"`
			Items          []struct {
				ClientName string `json:"client_name"`
				Status     string `json:"status"`
				Error      string `json:"error"`
			} `json:"items"`
		} `json:"imports"`
	}
	s.admin.get("/api/v1/admin/system").expect(http.StatusOK).decode(&status)
	if status.Imports.Queued != 0 || status.Imports.Processing != 0 || status.Imports.FailedRecently != 1 {
		t.Errorf("la cola del panel no es la esperada: %+v", status.Imports)
	}
}

// TestStatementQueueRevisitedWhileRunning comprueba la revisión periódica de la cola (D-074): una
// importación que se quedó en proceso por un reinicio rápido del worker no pasa de StaleAfter al
// arrancar, así que la primera revisión no la toca; una revisión posterior, con el worker ya
// corriendo, la devuelve a la cola y un lector la lee, sin esperar al siguiente arranque.
func TestStatementQueueRevisitedWhileRunning(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	var uploaded importView
	s.rosa.upload(s.casa.ID, s.platinum.ID, "estado.pdf", synth.Statements()[0].TextPDF()).
		expect(http.StatusCreated).decode(&uploaded)

	// Un worker anterior la apartó y se detuvo a la mitad de la lectura.
	err := f.database.App.InPlatform(f.ctx, func(tx pgx.Tx) error {
		var claimed string
		return tx.QueryRow(f.ctx, `SELECT import_id FROM konto_claim_statement_import()`).Scan(&claimed)
	})
	if err != nil {
		t.Fatalf("no se pudo apartar la importación: %v", err)
	}

	// El worker arranca de nuevo, con revisiones cada 20 ms en lugar de cada minuto.
	job := f.importJobWith(func(options *importer.Options) {
		options.RequeueEvery = 20 * time.Millisecond
		options.PollInterval = 20 * time.Millisecond
	})
	ctx, cancel := context.WithCancel(f.ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		job.Run(ctx)
	}()
	defer func() {
		cancel()
		<-stopped
	}()

	// Recién interrumpida, la revisión del arranque y las siguientes la dejan en proceso.
	time.Sleep(150 * time.Millisecond)
	if status := f.importStatus(uploaded.ID); status != "processing" {
		t.Fatalf("la importación debía seguir en proceso, está en %q", status)
	}

	// Pasan los diez minutos: una revisión posterior la devuelve a la cola y un lector la lee.
	f.exec(`
		UPDATE statement_imports
		SET started_at = now() - interval '11 minutes'
		WHERE id = $1`, uploaded.ID)
	deadline := time.Now().Add(20 * time.Second)
	for f.importStatus(uploaded.ID) != "review" {
		if time.Now().After(deadline) {
			t.Fatalf("la importación interrumpida debía volver a la cola y leerse; sigue en %q", f.importStatus(uploaded.ID))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// accessLoss envuelve el servicio de movimientos de la cola: después de preparar el trabajo de una
// importación corre lose, como si quien subió el archivo perdiera su rol mientras se lee el PDF.
type accessLoss struct {
	*ledger.Service
	lose func()
}

// StatementWork prepara el trabajo con el servicio real y luego quita el rol.
func (loss accessLoss) StatementWork(ctx context.Context, caller platform.Caller, spaceID string, importID string) (ledger.StatementWork, error) {
	work, err := loss.Service.StatementWork(ctx, caller, spaceID, importID)
	loss.lose()
	return work, err
}

// TestStatementReadAccessLost comprueba el motivo del fallo cuando quien subió el estado de cuenta
// pierde el permiso de capturar a media lectura (D-074): la importación termina con «ya no puede
// capturar en el espacio», no con «error de Konto», y esa persona recibe el aviso.
func TestStatementReadAccessLost(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	var uploaded importView
	s.luis.upload(s.casa.ID, s.platinum.ID, "estado.pdf", synth.Statements()[0].TextPDF()).
		expect(http.StatusCreated).decode(&uploaded)

	// Mientras el worker lee el PDF, Rosa deja a Luis solo con consulta.
	job := f.importJobWith(func(options *importer.Options) {
		options.Ledger = accessLoss{
			Service: options.Ledger.(*ledger.Service),
			lose: func() {
				s.rosa.setMember(s.casa, s.luisID, "viewer")
			},
		}
	})
	if processed := runImports(t, f, job); processed != 1 {
		t.Fatalf("el worker debía procesar una importación, procesó %d", processed)
	}

	var failed importView
	s.rosa.get(s.base + "/imports/" + uploaded.ID).expect(http.StatusOK).decode(&failed)
	if failed.Status != "failed" || failed.Error == nil || *failed.Error != "Quien subió el archivo ya no puede capturar en el espacio." {
		t.Errorf("la importación debía fallar porque Luis ya no puede capturar: %+v (error %v)", failed, derefString(failed.Error))
	}
	if got := f.mailCount("statement_failed", "luis@example.test"); got != 1 {
		t.Errorf("Luis debía recibir el aviso de importación fallida, hay %d", got)
	}
}

// derefString devuelve el texto de un puntero, o «<nil>».
func derefString(text *string) string {
	if text == nil {
		return "<nil>"
	}
	return *text
}

// importLineView es una línea de una importación como la devuelve la API.
type importLineView struct {
	ID           string  `json:"id"`
	Date         string  `json:"date"`
	Description  string  `json:"description"`
	AmountCents  int64   `json:"amount_cents"`
	Direction    string  `json:"direction"`
	Kind         string  `json:"kind"`
	PlasticLast4 *string `json:"plastic_last4"`
	CategoryName *string `json:"category_name"`
	PersonID     *string `json:"person_id"`
	Decision     string  `json:"decision"`
	Match        *struct {
		TransactionID string `json:"transaction_id"`
		Reason        string `json:"reason"`
		Type          string `json:"type"`
	} `json:"match"`
}

// importLines pide las líneas de una importación.
func (b *browser) importLines(s ledgerScenario, importID string) []importLineView {
	b.f.t.Helper()
	var lines struct {
		Items []importLineView `json:"items"`
	}
	b.get(s.base + "/imports/" + importID + "/lines").expect(http.StatusOK).decode(&lines)
	return lines.Items
}

// lineStarting busca la línea cuya descripción empieza con ese texto.
func lineStarting(t *testing.T, lines []importLineView, prefix string) importLineView {
	t.Helper()
	for _, line := range lines {
		if strings.HasPrefix(line.Description, prefix) {
			return line
		}
	}
	t.Fatalf("no se encontró la línea «%s»: %+v", prefix, lines)
	return importLineView{}
}

// describeLine resume la conciliación de una línea para los mensajes de error.
func describeLine(line importLineView) string {
	summary := line.Description + " → " + line.Decision
	if line.Match != nil {
		summary += " (" + line.Match.Reason + ", " + line.Match.Type + ")"
	}
	if line.CategoryName != nil {
		summary += " [" + *line.CategoryName + "]"
	}
	return summary
}

// northCard da de alta la tarjeta del estado de cuenta «norte-tarjeta» (plástico titular de Rosa,
// 4821, y adicional de Luis, 7710) y lo que ya estaba: la gasolina capturada a mano un día
// después, el restaurante capturado cinco días después (fuera de la ventana), el pago desde la
// nómina, el comedor a 12 MSI comprado en agosto (su tercera mensualidad cae en el corte del 5 de
// noviembre) y una regla para el supermercado. Devuelve la tarjeta, la gasolina y el restaurante.
func (s cardScenario) northCard(t *testing.T) (ledgerAccountView, transactionView, transactionView) {
	t.Helper()
	statement := synth.Statements()[0]
	var north ledgerAccountView
	s.rosa.post(s.base+"/accounts", map[string]any{
		"kind":               "credit_card",
		"name":               "Norte",
		"opening_date":       "2026-08-01",
		"credit_limit_cents": 6000000,
		"statement_day":      5,
		"payment_due_rule":   "days_after_statement",
		"payment_due_days":   20,
		"plastics": []map[string]any{
			{"person_id": s.rosaPerson, "last4": "4821"},
			{"person_id": s.luisPerson, "is_additional": true, "last4": "7710"},
		},
	}).expect(http.StatusCreated).decode(&north)
	gas := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type":         "expense",
		"account_id":   north.ID,
		"amount_cents": 85000,
		"date":         "2026-10-13",
		"category_id":  s.category(t, "Gasolina"),
	})
	restaurant := s.rosa.capture(s.ledgerScenario, map[string]any{
		"type":         "expense",
		"account_id":   north.ID,
		"amount_cents": 118000,
		"date":         "2026-11-02",
	})
	s.rosa.post(s.base+"/transfers", map[string]any{
		"from_account_id": s.debit.ID,
		"to_account_id":   north.ID,
		"amount_cents":    statement.Summary.OpeningBalanceCents,
		"date":            "2026-10-08",
	}).expect(http.StatusCreated)
	s.rosa.post(s.base+"/cards/"+north.ID+"/installment-plans", map[string]any{
		"date":        "2026-08-20",
		"description": "Comedor",
		"total_cents": 1500000,
		"months":      12,
	}).expect(http.StatusCreated)
	s.rosa.newRule(s.ledgerScenario, map[string]any{
		"match_type":  "contains",
		"pattern":     "la espiga",
		"category_id": s.category(t, "Supermercado"),
	})
	return north, gas, restaurant
}

// TestStatementReconciliation comprueba la conciliación al leer un estado de cuenta (sección
// 10.6, paso 11 del prompt de la etapa 6): se propone unir el movimiento capturado a mano (no el
// que queda fuera de la ventana de tres días), el pago registrado como transferencia desde la
// nómina y la mensualidad del plan de MSI; lo demás se importa con la categoría de las reglas y la
// persona del plástico; al volver a leer, lo que ya entró con otra lectura se omite.
func TestStatementReconciliation(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	job := f.importJob()
	statement := synth.Statements()[0]

	north, gas, restaurant := s.northCard(t)

	var uploaded importView
	s.rosa.upload(s.casa.ID, north.ID, "norte.pdf", statement.TextPDF()).expect(http.StatusCreated).decode(&uploaded)
	runImports(t, f, job)
	lines := s.carla.importLines(s.ledgerScenario, uploaded.ID)
	if len(lines) != len(statement.Movements) {
		t.Fatalf("se esperaban %d líneas, llegaron %d", len(statement.Movements), len(lines))
	}

	if line := lineStarting(t, lines, "GASOLINERA"); line.Decision != "merge" || line.Match == nil ||
		line.Match.Reason != "captured" || line.Match.TransactionID != gas.ID {
		t.Errorf("la gasolina debía unirse a la captura a mano: %s", describeLine(line))
	}
	if line := lineStarting(t, lines, "RESTAURANTE"); line.Decision != "import" || line.Match != nil {
		t.Errorf("el restaurante capturado cinco días después no debía unirse: %s", describeLine(line))
	}
	if line := lineStarting(t, lines, "SU PAGO"); line.Kind != "payment" || line.Decision != "merge" ||
		line.Match == nil || line.Match.Reason != "payment" || line.Match.Type != "card_payment" {
		t.Errorf("el pago debía unirse a la transferencia desde la nómina: %s", describeLine(line))
	}
	if line := lineStarting(t, lines, "MUEBLERIA"); line.Kind != "installment" || line.Decision != "merge" ||
		line.Match == nil || line.Match.Reason != "installment" || line.Match.Type != "installment" {
		t.Errorf("la mensualidad debía unirse a la del plan de MSI: %s", describeLine(line))
	}
	if line := lineStarting(t, lines, "SUPERMERCADO"); line.Decision != "import" || line.CategoryName == nil ||
		*line.CategoryName != "Supermercado" || line.PersonID == nil || *line.PersonID != s.rosaPerson {
		t.Errorf("el supermercado debía importarse con la regla y el plástico de Rosa: %s", describeLine(line))
	}
	if line := lineStarting(t, lines, "CAFETERIA"); line.CategoryName != nil || line.PersonID == nil ||
		*line.PersonID != s.luisPerson {
		t.Errorf("la cafetería debía ser de Luis (plástico adicional) y sin categoría: %s", describeLine(line))
	}
	if line := lineStarting(t, lines, "COMISION POR ANUALIDAD"); line.CategoryName == nil ||
		*line.CategoryName != "Intereses y comisiones" {
		t.Errorf("la anualidad debía proponer «Intereses y comisiones»: %s", describeLine(line))
	}

	// El restaurante ya entró con otra lectura (se simula con su huella): al volver a leer, la
	// línea se omite como duplicada y la gasolina sigue unida a su captura.
	f.exec(`
		UPDATE transactions
		SET
			statement_import_id = $1,
			statement_line_hash = (
				SELECT line_hash
				FROM statement_import_lines
				WHERE import_id = $1
				  AND description LIKE 'RESTAURANTE%'
			)
		WHERE id = $2`, uploaded.ID, restaurant.ID)
	f.exec(`
		UPDATE statement_imports
		SET status = 'queued'
		WHERE id = $1`, uploaded.ID)
	if processed := runImports(t, f, job); processed != 1 {
		t.Fatalf("el worker debía volver a leer la importación, procesó %d", processed)
	}
	lines = s.rosa.importLines(s.ledgerScenario, uploaded.ID)
	if line := lineStarting(t, lines, "RESTAURANTE"); line.Decision != "skip" || line.Match == nil ||
		line.Match.Reason != "duplicate" || line.Match.TransactionID != restaurant.ID {
		t.Errorf("el restaurante debía omitirse como duplicado: %s", describeLine(line))
	}
	if line := lineStarting(t, lines, "GASOLINERA"); line.Decision != "merge" || line.Match == nil ||
		line.Match.TransactionID != gas.ID {
		t.Errorf("la gasolina debía seguir unida a su captura: %s", describeLine(line))
	}
}

// readNorth sube y lee el estado de cuenta «norte-tarjeta» en la tarjeta dada.
func readNorth(t *testing.T, f *fixture, s cardScenario, job *importer.Job, accountID string) importView {
	t.Helper()
	var uploaded importView
	s.rosa.upload(s.casa.ID, accountID, "norte.pdf", synth.Statements()[0].TextPDF()).
		expect(http.StatusCreated).decode(&uploaded)
	if processed := runImports(t, f, job); processed != 1 {
		t.Fatalf("el worker debía procesar una importación, procesó %d", processed)
	}
	return uploaded
}

// TestStatementConfirm comprueba la vista previa y la confirmación (sección 10.7, paso 12 del
// prompt de la etapa 6): editar el resumen y una línea, acciones por lote, permisos, y al
// confirmar, en una transacción: movimientos con origen «Estado de cuenta» («Por identificar» sin
// categoría o persona), líneas unidas ligadas a su movimiento, el periodo con los datos del
// resumen (mínimo y pago sin intereses con origen statement, comisiones y fecha límite) y el PDF
// para borrarse en 30 días. Después, el mismo archivo no se vuelve a subir; uno descartado sí.
func TestStatementConfirm(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	job := f.importJob()
	statement := synth.Statements()[0]
	north, gas, _ := s.northCard(t)
	uploaded := readNorth(t, f, s, job, north.ID)
	base := s.base + "/imports/" + uploaded.ID
	lines := s.rosa.importLines(s.ledgerScenario, uploaded.ID)

	// La fecha límite corregida a mano (el banco la recorrió un día).
	summary := map[string]any{
		"period_start":              statement.Summary.PeriodStart,
		"statement_date":            statement.Summary.StatementDate,
		"due_date":                  "2026-11-26",
		"statement_balance_cents":   statement.Summary.StatementBalanceCents,
		"minimum_payment_cents":     statement.Summary.MinimumPaymentCents,
		"no_interest_payment_cents": statement.Summary.NoInterestPaymentCents,
		"total_charges_cents":       statement.Summary.TotalChargesCents,
		"total_credits_cents":       statement.Summary.TotalCreditsCents,
	}
	s.carla.do(http.MethodPut, base+"/summary", summary).expectError(http.StatusForbidden, "forbidden")
	var edited importView
	s.rosa.do(http.MethodPut, base+"/summary", summary).expect(http.StatusOK).decode(&edited)
	var totals struct {
		Totals struct {
			Checked  bool `json:"checked"`
			Balanced bool `json:"balanced"`
		} `json:"totals"`
	}
	s.rosa.get(base).expect(http.StatusOK).decode(&totals)
	if !totals.Totals.Checked || !totals.Totals.Balanced {
		t.Errorf("los totales de las líneas debían cuadrar con el resumen: %+v", totals)
	}

	// Una línea corregida: la cafetería pasa a «Supermercado» y es de Rosa. Unir una línea sin
	// movimiento parecido no se puede.
	cafe := lineStarting(t, lines, "CAFETERIA")
	line := map[string]any{
		"date":         cafe.Date,
		"description":  "CAFETERIA LA TAZA ROTA",
		"amount_cents": cafe.AmountCents,
		"direction":    "out",
		"kind":         "movement",
		"category_id":  s.category(t, "Supermercado"),
		"person_id":    s.rosaPerson,
		"decision":     "merge",
	}
	failure := s.rosa.do(http.MethodPut, base+"/lines/"+cafe.ID, line).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["decision"] == "" {
		t.Errorf("unir sin movimiento parecido debía señalar la decisión: %+v", failure)
	}
	line["decision"] = "import"
	s.rosa.do(http.MethodPut, base+"/lines/"+cafe.ID, line).expect(http.StatusOK)

	// Por lote: la librería y su devolución, de Luis y con categoría de gasto; la persona se aplica
	// a las dos, la categoría también (una devolución lleva categoría de gasto).
	book, refund := lineStarting(t, lines, "LIBRERIA"), lineStarting(t, lines, "DEVOLUCION")
	payment := lineStarting(t, lines, "SU PAGO")
	var batch struct {
		Updated int `json:"updated"`
		Skipped int `json:"skipped"`
	}
	s.rosa.post(base+"/lines/batch", map[string]any{
		"line_ids":    []string{book.ID, refund.ID},
		"category_id": s.category(t, "Supermercado"),
	}).expect(http.StatusOK).decode(&batch)
	if batch.Updated != 2 || batch.Skipped != 0 {
		t.Errorf("la categoría debía aplicarse a las dos líneas: %+v", batch)
	}
	s.rosa.post(base+"/lines/batch", map[string]any{
		"line_ids":    []string{payment.ID},
		"category_id": s.category(t, "Supermercado"),
	}).expect(http.StatusOK).decode(&batch)
	if batch.Updated != 0 || batch.Skipped != 1 {
		t.Errorf("un pago no lleva categoría: la línea debía omitirse: %+v", batch)
	}

	// Confirmar.
	var confirmed struct {
		Status       string  `json:"status"`
		CardPeriodID *string `json:"card_period_id"`
	}
	s.carla.post(base+"/confirm", nil).expectError(http.StatusForbidden, "forbidden")
	s.rosa.post(base+"/confirm", nil).expect(http.StatusOK).decode(&confirmed)
	if confirmed.Status != "confirmed" || confirmed.CardPeriodID == nil {
		t.Fatalf("la importación debía quedar confirmada con su periodo: %+v", confirmed)
	}
	merged := 0
	for _, line := range lines {
		if line.Decision == "merge" {
			merged++
		}
	}
	if got := f.count(`SELECT count(*) FROM transactions WHERE statement_import_id = $1`, uploaded.ID); got != len(lines) {
		t.Errorf("las %d líneas debían quedar ligadas a un movimiento, hay %d", len(lines), got)
	}
	if got := f.count(`SELECT count(*) FROM transactions WHERE statement_import_id = $1 AND source = 'statement'`, uploaded.ID); got != len(lines)-merged {
		t.Errorf("debían crearse %d movimientos con origen «Estado de cuenta», hay %d", len(lines)-merged, got)
	}
	if got := f.count(`SELECT count(*) FROM transactions WHERE id = $1 AND statement_import_id IS NOT NULL AND source = 'manual'`, gas.ID); got != 1 {
		t.Error("la gasolina capturada a mano debía quedar ligada a su línea y conservar su origen")
	}
	if got := f.count(`
		SELECT count(*)
		FROM transactions
		WHERE statement_import_id = $1
		  AND status = 'to_identify'
		  AND (category_id IS NULL OR person_id IS NULL)`, uploaded.ID); got == 0 {
		t.Error("las líneas sin categoría debían entrar como «Por identificar»")
	}
	if got := f.count(`SELECT count(*) FROM transactions WHERE statement_import_id = $1 AND status = 'to_identify' AND category_id IS NOT NULL AND person_id IS NOT NULL`, uploaded.ID); got != 0 {
		t.Errorf("con categoría y persona un movimiento queda confirmado, hay %d por identificar", got)
	}
	if got := f.count(`SELECT count(*) FROM transactions WHERE statement_import_id = $1 AND type = 'card_payment' AND status = 'confirmed'`, uploaded.ID); got != 1 {
		t.Errorf("el pago debía quedar como pago a la tarjeta confirmado, hay %d", got)
	}

	// El periodo del corte del 5 de noviembre tomó el resumen.
	period := periodEnding(t, s.rosa.card(s, north.ID), statement.Summary.StatementDate)
	if period.StatementBalanceCents == nil || *period.StatementBalanceCents != statement.Summary.StatementBalanceCents ||
		period.MinimumPaymentSource != "statement" || period.NoInterestPaymentSource != "statement" ||
		period.Source == nil || *period.Source != "statement" || period.DueDate != "2026-11-26" {
		t.Errorf("el periodo debía tomar los datos del resumen con origen statement: %+v", period)
	}
	if got := f.count(`
		SELECT count(*)
		FROM card_periods
		WHERE id = $1
		  AND statement_import_id = $2
		  AND fees_charged_cents = 75400
		  AND interest_charged_cents = 0`, period.ID, uploaded.ID); got != 1 {
		t.Error("el periodo debía llevar las comisiones de la anualidad y su IVA, sin intereses")
	}
	if got := f.count(`
		SELECT count(*)
		FROM stored_files f
		JOIN statement_imports i
			ON i.file_id = f.id
		WHERE i.id = $1
		  AND f.delete_after > now() + interval '29 days'`, uploaded.ID); got != 1 {
		t.Error("el PDF debía quedar para borrarse en 30 días")
	}
	if got := f.auditCount("statement_import.confirmed"); got != 1 {
		t.Errorf("debía quedar la confirmación en la bitácora, hay %d", got)
	}

	// Confirmada ya no se cambia ni se descarta, y el mismo archivo no se vuelve a subir.
	s.rosa.post(base+"/confirm", nil).expectError(http.StatusConflict, "conflict")
	s.rosa.post(base+"/discard", nil).expectError(http.StatusConflict, "conflict")
	s.rosa.upload(s.casa.ID, north.ID, "otra-vez.pdf", statement.TextPDF()).expectError(http.StatusConflict, "conflict")

	// Una importación descartada borra sus líneas y su PDF, y el archivo se puede volver a subir.
	debitStatement := synth.Statements()[2]
	var debit importView
	s.rosa.upload(s.casa.ID, s.debit.ID, "debito.pdf", debitStatement.TextPDF()).expect(http.StatusCreated).decode(&debit)
	runImports(t, f, job)
	var discarded importView
	s.rosa.post(s.base+"/imports/"+debit.ID+"/discard", nil).expect(http.StatusOK).decode(&discarded)
	if discarded.Status != "discarded" || discarded.LineCount != 0 {
		t.Errorf("la importación debía quedar descartada y sin líneas: %+v", discarded)
	}
	if got := f.count(`
		SELECT count(*)
		FROM stored_files f
		JOIN statement_imports i
			ON i.file_id = f.id
		WHERE i.id = $1
		  AND f.delete_after <= now()`, debit.ID); got != 1 {
		t.Error("el PDF descartado debía quedar para borrarse ya")
	}
	s.rosa.upload(s.casa.ID, s.debit.ID, "debito.pdf", debitStatement.TextPDF()).expect(http.StatusCreated)
}

// TestToIdentifyInbox comprueba la bandeja «Por identificar» (paso 13 del prompt de la etapa 6):
// las líneas importadas sin categoría o sin persona entran con origen «Estado de cuenta»; al
// completar las dos (rápido, por lote o desde el formulario completo) quedan confirmadas; el
// Editor solo identifica lo que él importó, quien consulta no identifica, y al corregir la
// categoría se puede crear la regla aprendida.
func TestToIdentifyInbox(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	job := f.importJob()
	north, _, _ := s.northCard(t)
	uploaded := readNorth(t, f, s, job, north.ID)
	s.rosa.post(s.base+"/imports/"+uploaded.ID+"/confirm", nil).expect(http.StatusOK)

	inbox := func() []transactionView {
		t.Helper()
		return s.rosa.list(s.ledgerScenario, "status=to_identify&account_id="+north.ID).Items
	}
	pending := inbox()
	if len(pending) == 0 {
		t.Fatal("las líneas sin categoría debían quedar en «Por identificar»")
	}
	byPrefix := func(prefix string) transactionView {
		t.Helper()
		for _, item := range inbox() {
			if strings.HasPrefix(item.Description, prefix) {
				return item
			}
		}
		t.Fatalf("no está en la bandeja: %s", prefix)
		return transactionView{}
	}
	for _, item := range pending {
		if item.Source != "statement" || item.Status != "to_identify" {
			t.Errorf("un movimiento de la bandeja debía venir del estado de cuenta: %+v", item)
		}
	}

	// Rápido: el restaurante con categoría (ya tiene a Rosa por el plástico) queda confirmado.
	restaurant := byPrefix("RESTAURANTE")
	s.carla.post(s.base+"/transactions/"+restaurant.ID+"/identify", map[string]any{
		"category_id": s.category(t, "Supermercado"),
	}).expectError(http.StatusForbidden, "forbidden")
	s.luis.post(s.base+"/transactions/"+restaurant.ID+"/identify", map[string]any{
		"category_id": s.category(t, "Supermercado"),
	}).expectError(http.StatusForbidden, "forbidden")
	failure := s.rosa.post(s.base+"/transactions/"+restaurant.ID+"/identify", map[string]any{
		"category_id": s.category(t, "Sueldo u honorarios"),
	}).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["category_id"] == "" {
		t.Errorf("un gasto con categoría de ingreso debía señalar la categoría: %+v", failure)
	}
	var identified transactionView
	s.rosa.post(s.base+"/transactions/"+restaurant.ID+"/identify", map[string]any{
		"category_id": s.category(t, "Supermercado"),
	}).expect(http.StatusOK).decode(&identified)
	if identified.Status != "confirmed" || identified.CategoryID == nil {
		t.Errorf("con categoría y persona debía quedar confirmado: %+v", identified)
	}

	// La regla aprendida del comercio corregido.
	s.rosa.post(s.base+"/rules/learn", map[string]any{"transaction_id": restaurant.ID}).expect(http.StatusOK)

	// Por lote: lo que queda, a «Supermercado»; la devolución también lleva categoría de gasto.
	ids := []string{}
	for _, item := range inbox() {
		ids = append(ids, item.ID)
	}
	if len(ids) == 0 {
		t.Fatal("debían quedar movimientos por identificar para el lote")
	}
	var batch struct {
		Updated int `json:"updated"`
		Skipped int `json:"skipped"`
	}
	s.rosa.post(s.base+"/transactions/identify", map[string]any{
		"transaction_ids": append(ids, restaurant.ID),
		"category_id":     s.category(t, "Supermercado"),
	}).expect(http.StatusOK).decode(&batch)
	if batch.Updated != len(ids)+1 || batch.Skipped != 0 {
		t.Errorf("el lote debía aplicarse a los %d movimientos: %+v", len(ids)+1, batch)
	}
	if left := inbox(); len(left) != 0 {
		t.Errorf("con categoría y persona la bandeja debía quedar vacía: %+v", left)
	}
}

// text devuelve el texto de una consulta hecha con la conexión del dueño.
func (f *fixture) text(sql string, arguments ...any) string {
	f.t.Helper()
	var value string
	if err := f.database.Owner.Pool().QueryRow(f.ctx, sql, arguments...).Scan(&value); err != nil {
		f.t.Fatalf("no se pudo leer el valor: %v", err)
	}
	return value
}

// lineTransaction devuelve el movimiento al que quedó ligada una línea al confirmar.
func (f *fixture) lineTransaction(lineID string) string {
	f.t.Helper()
	return f.text(`
		SELECT transaction_id::text
		FROM statement_import_lines
		WHERE id = $1`, lineID)
}

// TestStatementReimportSamePeriod comprueba lo que corrigió la revisión independiente del cierre
// de la etapa 6 (D-074): una fecha de corte futura (un año mal leído) no se guarda ni se confirma;
// una línea con «Sin categoría» entra «Por identificar»; un movimiento importado no cambia de
// cuenta; el mismo corte importado otra vez (otro archivo con las mismas líneas) no borra las
// comisiones del periodo; y un movimiento borrado cuya línea volvió a entrar con otra importación
// no se restaura.
func TestStatementReimportSamePeriod(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	job := f.importJob()
	statement := synth.Statements()[0]
	north, _, _ := s.northCard(t)
	first := readNorth(t, f, s, job, north.ID)
	base := s.base + "/imports/" + first.ID
	lines := s.rosa.importLines(s.ledgerScenario, first.ID)

	// Un año mal leído en la fecha de corte: no se guarda, y si llega así del lector no se confirma.
	failure := s.rosa.do(http.MethodPut, base+"/summary", map[string]any{"statement_date": "2062-11-04"}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["statement_date"] == "" {
		t.Errorf("una fecha de corte futura debía señalarse: %+v", failure.Fields)
	}
	f.exec(`UPDATE statement_imports SET summary = jsonb_set(summary, '{statement_date}', to_jsonb('2062-11-04'::text)) WHERE id = $1`, first.ID)
	s.rosa.post(base+"/confirm", nil).expectError(http.StatusConflict, "conflict")
	f.exec(`UPDATE statement_imports SET summary = jsonb_set(summary, '{statement_date}', to_jsonb($2::text)) WHERE id = $1`,
		first.ID, statement.Summary.StatementDate)
	if got := f.count(`SELECT count(*) FROM card_periods WHERE account_id = $1 AND statement_date > '2027-12-31'`, north.ID); got != 0 {
		t.Errorf("no debían generarse periodos futuros, hay %d", got)
	}

	// «Sin categoría» con persona no cuenta como identificado.
	pharmacy := lineStarting(t, lines, "FARMACIA")
	s.rosa.do(http.MethodPut, base+"/lines/"+pharmacy.ID, map[string]any{
		"date":         pharmacy.Date,
		"description":  pharmacy.Description,
		"amount_cents": pharmacy.AmountCents,
		"direction":    "out",
		"kind":         "movement",
		"category_id":  s.category(t, "Sin categoría"),
		"person_id":    s.rosaPerson,
		"decision":     "import",
	}).expect(http.StatusOK)
	s.rosa.post(base+"/confirm", nil).expect(http.StatusOK)
	if got := f.count(`SELECT count(*) FROM transactions WHERE id = $1 AND status = 'to_identify'`, f.lineTransaction(pharmacy.ID)); got != 1 {
		t.Error("la línea con «Sin categoría» debía entrar «Por identificar»")
	}
	period := periodEnding(t, s.rosa.card(s, north.ID), statement.Summary.StatementDate)
	if got := f.count(`SELECT count(*) FROM card_periods WHERE id = $1 AND fees_charged_cents = 75400`, period.ID); got != 1 {
		t.Fatal("el periodo debía llevar las comisiones del estado de cuenta")
	}

	// Un movimiento importado no pasa a otra cuenta: la importación es de su tarjeta.
	parking := lineStarting(t, lines, "ESTACIONAMIENTO")
	parkingID := f.lineTransaction(parking.ID)
	failure = s.rosa.put(s.base+"/transactions/"+parkingID, map[string]any{
		"type":         "expense",
		"account_id":   s.debit.ID,
		"date":         parking.Date,
		"amount_cents": parking.AmountCents,
		"description":  parking.Description,
		"category_id":  s.category(t, "Supermercado"),
		"person_id":    s.rosaPerson,
	}).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["account_id"] == "" {
		t.Errorf("mover un movimiento importado debía señalar la cuenta: %+v", failure.Fields)
	}
	s.rosa.remove(s.base + "/transactions/" + parkingID).expect(http.StatusOK)

	// El mismo corte, descargado otra vez (otros bytes, mismas líneas): todo se omite como
	// duplicado menos el estacionamiento, que se borró; las comisiones del periodo se quedan.
	again := append(statement.TextPDF(), []byte("\n% descargado otra vez\n")...)
	var second importView
	s.rosa.upload(s.casa.ID, north.ID, "norte-otra-vez.pdf", again).expect(http.StatusCreated).decode(&second)
	if processed := runImports(t, f, job); processed != 1 {
		t.Fatalf("el worker debía procesar la segunda importación, procesó %d", processed)
	}
	for _, line := range s.rosa.importLines(s.ledgerScenario, second.ID) {
		want := "skip"
		if strings.HasPrefix(line.Description, "ESTACIONAMIENTO") {
			want = "import"
		}
		if line.Decision != want {
			t.Errorf("se esperaba %s: %s", want, describeLine(line))
		}
	}
	s.rosa.post(s.base+"/imports/"+second.ID+"/confirm", nil).expect(http.StatusOK)
	if got := f.count(`
		SELECT count(*)
		FROM card_periods
		WHERE id = $1
		  AND statement_import_id = $2
		  AND fees_charged_cents = 75400
		  AND interest_charged_cents = 0`, period.ID, second.ID); got != 1 {
		t.Error("importar otra vez el mismo corte no debía borrar las comisiones del periodo")
	}

	// El estacionamiento volvió a entrar: restaurar el borrado lo duplicaría.
	s.rosa.post(s.base+"/transactions/"+parkingID+"/restore", nil).expectError(http.StatusConflict, "conflict")
}

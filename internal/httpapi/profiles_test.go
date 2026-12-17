package httpapi_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/synth"
)

// profileView es un perfil de lectura como lo devuelve el panel.
type profileView struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	BankID           *string         `json:"bank_id"`
	BankName         string          `json:"bank_name"`
	Kind             *string         `json:"kind"`
	Generic          bool            `json:"generic"`
	Active           bool            `json:"active"`
	PublishedVersion int             `json:"published_version"`
	HasDraft         bool            `json:"has_draft"`
	DraftRules       json.RawMessage `json:"draft_rules"`
	DraftProblems    []struct {
		Field   string `json:"field"`
		Message string `json:"message"`
	} `json:"draft_problems"`
	PublishedRules json.RawMessage `json:"published_rules"`
	Versions       []struct {
		Version         int    `json:"version"`
		Notes           string `json:"notes"`
		PublishedByName string `json:"published_by_name"`
	} `json:"versions"`
}

// testTextView es el texto de un PDF de prueba del probador.
type testTextView struct {
	Token     string `json:"token"`
	Method    string `json:"method"`
	PageCount int    `json:"page_count"`
	Pages     []struct {
		Number int `json:"number"`
		Lines  []struct {
			Text string `json:"text"`
		} `json:"lines"`
	} `json:"pages"`
}

// testResultView es el resultado en vivo del probador.
type testResultView struct {
	Problems []struct {
		Field string `json:"field"`
	} `json:"problems"`
	Result *struct {
		Detected bool `json:"detected"`
		Summary  struct {
			StatementDate string `json:"statement_date"`
		} `json:"summary"`
		Lines  []json.RawMessage `json:"lines"`
		Unread []json.RawMessage `json:"unread"`
		Totals struct {
			Checked  bool `json:"checked"`
			Balanced bool `json:"balanced"`
		} `json:"totals"`
	} `json:"result"`
}

// testPDF sube un PDF al probador como lo hace el panel.
func (b *browser) testPDF(name string, content []byte) *response {
	b.f.t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", name)
	if err != nil {
		b.f.t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		b.f.t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		b.f.t.Fatal(err)
	}
	previous := b.contentType
	b.contentType = writer.FormDataContentType()
	defer func() { b.contentType = previous }()
	return b.post("/api/v1/admin/profile-tester/text", body.String())
}

// TestStatementProfiles recorre el criterio «un perfil nuevo se crea desde el probador del panel
// sin código» (secciones 10.3, 10.8 y 16, paso 14 del prompt de la etapa 6): alta con el borrador
// inicial, el texto numerado de un PDF sintético, resultado en vivo con reglas a medias y con las
// buenas, borrador, publicación (y que no se publica algo que no se puede usar), versiones,
// exportar e importar JSON, y al final una importación de un espacio que se lee con el perfil
// nuevo en lugar del genérico.
func TestStatementProfiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	job := f.importJob()
	statement := synth.Statements()[1]
	rules, err := os.ReadFile("../../testdata/profiles/imaginaria-tarjeta.json")
	if err != nil {
		t.Fatal(err)
	}
	admin := s.admin
	var bank struct {
		ID string `json:"id"`
	}
	admin.post("/api/v1/admin/catalog/banks", map[string]any{"name": statement.Bank, "short_name": "Imaginaria"}).
		expect(http.StatusCreated).decode(&bank)

	// La lista empieza con el genérico; nadie fuera del panel la ve.
	var list struct {
		Items []profileView `json:"items"`
	}
	admin.get("/api/v1/admin/profiles").expect(http.StatusOK).decode(&list)
	if len(list.Items) != 1 || !list.Items[0].Generic || list.Items[0].PublishedVersion != 1 {
		t.Fatalf("la lista debía tener solo el genérico publicado: %+v", list.Items)
	}
	generic := list.Items[0]
	s.rosa.get("/api/v1/admin/profiles").expectError(http.StatusForbidden, "forbidden")
	failure := admin.do(http.MethodPatch, "/api/v1/admin/profiles/"+generic.ID, map[string]any{"active": false}).
		expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["active"] == "" {
		t.Errorf("el genérico no se debía desactivar: %+v", failure)
	}

	// Alta: con datos malos, cada campo dice qué corregir; con buenos, nace con el borrador inicial.
	failure = admin.post("/api/v1/admin/profiles", map[string]any{"name": " ", "bank_id": "x", "kind": "savings"}).
		expectError(http.StatusBadRequest, "validation_failed")
	for _, field := range []string{"name", "bank_id", "kind"} {
		if failure.Fields[field] == "" {
			t.Errorf("faltó el error del campo %s: %+v", field, failure)
		}
	}
	var created profileView
	admin.post("/api/v1/admin/profiles", map[string]any{"name": "Tarjeta Imaginaria", "bank_id": bank.ID, "kind": "credit_card"}).
		expect(http.StatusCreated).decode(&created)
	if created.PublishedVersion != 0 || !created.HasDraft || len(created.DraftProblems) != 0 || created.BankName != "Imaginaria" {
		t.Errorf("el perfil debía nacer sin publicar, con un borrador que ya se puede probar: %+v", created)
	}
	admin.post("/api/v1/admin/profiles", map[string]any{"name": "tarjeta imaginaria", "bank_id": bank.ID, "kind": "debit"}).
		expectError(http.StatusBadRequest, "validation_failed")
	base := "/api/v1/admin/profiles/" + created.ID

	// El probador: el texto numerado del PDF, que no se guarda.
	files := f.count(`SELECT count(*) FROM stored_files`)
	var text testTextView
	admin.testPDF("imaginaria.pdf", statement.TextPDF()).expect(http.StatusOK).decode(&text)
	if text.Token == "" || text.Method != "text" || text.PageCount != len(text.Pages) || text.PageCount == 0 {
		t.Fatalf("el probador debía devolver el texto con sus páginas: %+v", text)
	}
	if !strings.Contains(text.Pages[0].Lines[0].Text+text.Pages[0].Lines[1].Text, "IMAGINARIA") {
		t.Errorf("el texto debía empezar con el nombre del banco: %+v", text.Pages[0].Lines[:2])
	}
	if f.count(`SELECT count(*) FROM stored_files`) != files {
		t.Error("el PDF del probador no se debía guardar")
	}
	admin.testPDF("no.pdf", []byte("hola")).expectError(http.StatusBadRequest, "validation_failed")

	read := func(rules any) testResultView {
		t.Helper()
		var result testResultView
		admin.post("/api/v1/admin/profile-tester/read", map[string]any{
			"token":        text.Token,
			"rules":        rules,
			"account_kind": "credit_card",
		}).expect(http.StatusOK).decode(&result)
		return result
	}
	// El borrador inicial se puede probar, pero no reconoce el formato.
	if result := read(created.DraftRules); result.Result == nil || result.Result.Detected {
		t.Errorf("el borrador inicial no debía reconocer el formato: %+v", result)
	}
	// Reglas a medias: dicen qué corregir y no hay resultado.
	if result := read(map[string]any{"movements": map[string]any{"line": "("}}); len(result.Problems) == 0 || result.Result != nil {
		t.Errorf("unas reglas que no compilan debían traer sus problemas: %+v", result)
	}
	// Las buenas: todo se lee y cuadra.
	result := read(json.RawMessage(rules))
	if result.Result == nil || !result.Result.Detected || !result.Result.Totals.Checked || !result.Result.Totals.Balanced ||
		len(result.Result.Lines) != len(statement.Movements) || len(result.Result.Unread) != 0 ||
		result.Result.Summary.StatementDate != statement.Summary.StatementDate {
		t.Errorf("las reglas del perfil debían leer todo el estado de cuenta: %+v", result)
	}

	// Borrador y publicación: lo que no se puede usar no se publica.
	var draft profileView
	admin.do(http.MethodPut, base+"/draft", map[string]any{"rules": map[string]any{"movements": map[string]any{}}}).
		expect(http.StatusOK).decode(&draft)
	if len(draft.DraftProblems) == 0 {
		t.Errorf("el borrador a medias debía traer sus problemas: %+v", draft)
	}
	admin.do(http.MethodPut, base+"/draft", map[string]any{"rules": []int{1}}).expectError(http.StatusBadRequest, "validation_failed")
	failure = admin.post(base+"/publish", map[string]any{"notes": "Primera"}).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["rules"] == "" {
		t.Errorf("publicar un borrador con problemas debía señalar las reglas: %+v", failure)
	}
	admin.do(http.MethodPut, base+"/draft", map[string]any{"rules": json.RawMessage(rules)}).expect(http.StatusOK)
	var published profileView
	admin.post(base+"/publish", map[string]any{"notes": "Primera versión"}).expect(http.StatusOK).decode(&published)
	if published.PublishedVersion != 1 || published.HasDraft || published.PublishedRules == nil ||
		len(published.Versions) != 1 || published.Versions[0].PublishedByName != "Raíz Admin" {
		t.Errorf("la versión 1 debía quedar publicada y sin borrador: %+v", published)
	}
	var publishedRules struct {
		Movements struct {
			Line string `json:"line"`
		} `json:"movements"`
	}
	if err := json.Unmarshal(published.PublishedRules, &publishedRules); err != nil ||
		!strings.Contains(publishedRules.Movements.Line, "(?P<date>") {
		t.Errorf("las reglas publicadas debían conservar sus grupos: %s", published.PublishedRules)
	}
	admin.post(base+"/publish", map[string]any{}).expectError(http.StatusConflict, "conflict")
	var version struct {
		Version int             `json:"version"`
		Rules   json.RawMessage `json:"rules"`
	}
	admin.get(base + "/versions/1").expect(http.StatusOK).decode(&version)
	if version.Version != 1 || len(version.Rules) == 0 {
		t.Errorf("la versión 1 debía tener sus reglas: %+v", version)
	}
	admin.get(base+"/versions/2").expectError(http.StatusNotFound, "not_found")

	// Exportar e importar: el mismo nombre reemplaza el borrador; otro nombre crea un perfil.
	var exported map[string]any
	admin.get(base + "/export").expect(http.StatusOK).decode(&exported)
	if exported["format"] != "konto-statement-profile" || exported["bank"] != "Imaginaria" || exported["version"] != float64(1) {
		t.Errorf("la exportación debía llevar el formato, el banco y la versión: %+v", exported)
	}
	admin.get(base+"/export?source=draft").expectError(http.StatusConflict, "conflict")
	unknown := cloneMap(exported)
	unknown["bank"] = "Banco Que No Existe"
	failure = admin.post("/api/v1/admin/profiles/import", unknown).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["bank"] == "" {
		t.Errorf("un banco que no está en el catálogo debía señalarse: %+v", failure)
	}
	var imported struct {
		Profile profileView `json:"profile"`
		Created bool        `json:"created"`
	}
	admin.post("/api/v1/admin/profiles/import", exported).expect(http.StatusOK).decode(&imported)
	if imported.Created || imported.Profile.ID != created.ID || !imported.Profile.HasDraft || imported.Profile.PublishedVersion != 1 {
		t.Errorf("el archivo del mismo perfil debía quedar como su borrador: %+v", imported)
	}
	copied := cloneMap(exported)
	copied["name"] = "Tarjeta Imaginaria (copia)"
	admin.post("/api/v1/admin/profiles/import", copied).expect(http.StatusCreated).decode(&imported)
	if !imported.Created || imported.Profile.PublishedVersion != 0 {
		t.Errorf("otro nombre debía crear un perfil sin publicar: %+v", imported)
	}
	var discarded profileView
	admin.do(http.MethodDelete, base+"/draft", nil).expect(http.StatusOK).decode(&discarded)
	if discarded.HasDraft {
		t.Errorf("el borrador debía borrarse: %+v", discarded)
	}
	for action, want := range map[string]int{
		"statement_profile.created":   1,
		"statement_profile.published": 1,
		"statement_profile.imported":  2,
	} {
		if got := f.auditCount(action); got != want {
			t.Errorf("bitácora %s: %d, se esperaban %d", action, got, want)
		}
	}

	// Al olvidar el texto, el probador pide volver a subir el PDF.
	admin.do(http.MethodDelete, "/api/v1/admin/profile-tester/text/"+text.Token, nil).expect(http.StatusNoContent)
	admin.post("/api/v1/admin/profile-tester/read", map[string]any{
		"token":        text.Token,
		"rules":        json.RawMessage(rules),
		"account_kind": "credit_card",
	}).expectError(http.StatusConflict, "conflict")

	// Una importación de una tarjeta de ese banco se lee con el perfil nuevo, no con el genérico.
	var card ledgerAccountView
	s.rosa.post(s.base+"/accounts", map[string]any{
		"kind":               "credit_card",
		"name":               "Imaginaria",
		"bank_id":            bank.ID,
		"opening_date":       "2026-09-01",
		"credit_limit_cents": 5000000,
		"statement_day":      5,
		"payment_due_rule":   "days_after_statement",
		"payment_due_days":   20,
		"plastics":           []map[string]any{{"person_id": s.rosaPerson, "last4": "3307"}},
	}).expect(http.StatusCreated).decode(&card)
	var uploaded importView
	s.rosa.upload(s.casa.ID, card.ID, "imaginaria.pdf", statement.TextPDF()).expect(http.StatusCreated).decode(&uploaded)
	if processed := runImports(t, f, job); processed != 1 {
		t.Fatalf("el worker debía procesar una importación, procesó %d", processed)
	}
	var read2 importView
	s.rosa.get(s.base + "/imports/" + uploaded.ID).expect(http.StatusOK).decode(&read2)
	if read2.Status != "review" || read2.Generic || read2.ProfileName == nil || *read2.ProfileName != "Tarjeta Imaginaria" ||
		read2.LineCount != len(statement.Movements) || read2.hasWarning("generic") {
		t.Errorf("la importación debía leerse con el perfil publicado: %+v (error %v)", read2, derefText(read2.Error))
	}

	// La versión escaneada del mismo estado de cuenta se lee con OCR y el mismo perfil, completa.
	scanned, err := statement.ScannedPDF(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.rosa.upload(s.casa.ID, card.ID, "imaginaria-escaneado.pdf", scanned).expect(http.StatusCreated).decode(&uploaded)
	if processed := runImports(t, f, job); processed != 1 {
		t.Fatalf("el worker debía procesar la versión escaneada, procesó %d", processed)
	}
	var ocr importView
	s.rosa.get(s.base + "/imports/" + uploaded.ID).expect(http.StatusOK).decode(&ocr)
	if ocr.Status != "review" || ocr.ExtractionMethod == nil || *ocr.ExtractionMethod != "ocr" ||
		ocr.ProfileName == nil || *ocr.ProfileName != "Tarjeta Imaginaria" ||
		ocr.LineCount != len(statement.Movements) || !ocr.hasWarning("ocr") {
		t.Errorf("la versión escaneada debía leerse completa con OCR: %+v (error %v)", ocr, derefText(ocr.Error))
	}
}

// cloneMap copia un mapa de un nivel, para cambiar un campo sin tocar el original.
func cloneMap(source map[string]any) map[string]any {
	copied := make(map[string]any, len(source))
	for key, value := range source {
		copied[key] = value
	}
	return copied
}

// derefText devuelve el texto de un apuntador, o vacío.
func derefText(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

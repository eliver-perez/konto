package httpapi

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/eliver-perez/konto/internal/files"
	"github.com/eliver-perez/konto/internal/ledger"
)

// Manejadores de la importación de estados de cuenta (sección 10): subida del PDF, lista y
// detalle de las importaciones y perfiles de lectura que se pueden elegir.

// maxUploadBytes es el tamaño máximo del cuerpo de una subida: el PDF más el resto del
// formulario.
const maxUploadBytes = files.MaxPDFBytes + 64*1024

// maxFormValue es el largo máximo de un campo de texto del formulario de subida.
const maxFormValue = 200

// errUploadTooLarge indica que la subida pasó del tamaño máximo.
var errUploadTooLarge = errors.New("subida demasiado grande")

// readUpload lee el formulario de subida (multipart/form-data) en memoria: el PDF nunca se
// escribe sin cifrar en el disco. Admite solo los campos account_id, profile_id y file.
func readUpload(w http.ResponseWriter, r *http.Request) (ledger.StatementUpload, error) {
	var upload ledger.StatementUpload
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	reader, err := r.MultipartReader()
	if err != nil {
		return upload, err
	}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return upload, nil
		}
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return upload, errUploadTooLarge
		}
		if err != nil {
			return upload, err
		}
		limit := int64(maxFormValue)
		if part.FormName() == "file" {
			limit = files.MaxPDFBytes + 1
		}
		data, err := io.ReadAll(io.LimitReader(part, limit+1))
		part.Close()
		if errors.As(err, &tooLarge) {
			return upload, errUploadTooLarge
		}
		if err != nil {
			return upload, err
		}
		switch part.FormName() {
		case "account_id":
			upload.AccountID = strings.TrimSpace(string(data))
		case "profile_id":
			upload.ProfileID = strings.TrimSpace(string(data))
		case "file":
			upload.FileName = part.FileName()
			upload.Data = data
		default:
			return upload, errors.New("campo desconocido")
		}
		if part.FormName() != "file" && int64(len(data)) > limit {
			return upload, errors.New("campo demasiado largo")
		}
	}
}

// handleUploadStatement recibe el PDF de un estado de cuenta y crea su importación en cola.
func (server *Server) handleUploadStatement(w http.ResponseWriter, r *http.Request, session sessionState) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		writeError(w, http.StatusUnsupportedMediaType, codeUnsupportedMedia, "El archivo debe enviarse como multipart/form-data.")
		return
	}
	upload, err := readUpload(w, r)
	switch {
	case errors.Is(err, errUploadTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, codeBodyTooLarge, "El archivo pasa del tamaño máximo (15 MB).")
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, codeInvalidJSON, "El formulario no tiene el formato esperado.")
		return
	case upload.Data == nil:
		writeFieldErrors(w, map[string]string{"file": "Elige el PDF del estado de cuenta."})
		return
	}
	item, err := server.ledger.UploadStatement(r.Context(), server.caller(r, session), r.PathValue("space_id"), server.files, upload)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

// handleListImports devuelve las importaciones del espacio; con ?account_id=, las de esa cuenta.
func (server *Server) handleListImports(w http.ResponseWriter, r *http.Request, session sessionState) {
	items, err := server.ledger.StatementImports(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.URL.Query().Get("account_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleGetImport devuelve una importación del espacio.
func (server *Server) handleGetImport(w http.ResponseWriter, r *http.Request, session sessionState) {
	item, err := server.ledger.StatementImport(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("import_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// handleListImportLines devuelve las líneas de una importación con lo que propone la
// conciliación (sección 10.6).
func (server *Server) handleListImportLines(w http.ResponseWriter, r *http.Request, session sessionState) {
	items, err := server.ledger.StatementImportLines(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("import_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleListImportProfiles devuelve los perfiles de lectura publicados que se pueden elegir al
// subir; con ?account_id=, primero los del banco de esa cuenta.
func (server *Server) handleListImportProfiles(w http.ResponseWriter, r *http.Request, session sessionState) {
	items, err := server.ledger.StatementProfileOptions(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.URL.Query().Get("account_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleUpdateImportSummary corrige los datos del resumen de una importación en revisión. Se
// mandan todos; vacío o null borra el dato.
func (server *Server) handleUpdateImportSummary(w http.ResponseWriter, r *http.Request, session sessionState) {
	var body struct {
		PeriodStart            string `json:"period_start"`
		StatementDate          string `json:"statement_date"`
		DueDate                string `json:"due_date"`
		OpeningBalanceCents    *int64 `json:"opening_balance_cents"`
		StatementBalanceCents  *int64 `json:"statement_balance_cents"`
		MinimumPaymentCents    *int64 `json:"minimum_payment_cents"`
		NoInterestPaymentCents *int64 `json:"no_interest_payment_cents"`
		TotalChargesCents      *int64 `json:"total_charges_cents"`
		TotalCreditsCents      *int64 `json:"total_credits_cents"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	item, err := server.ledger.UpdateImportSummary(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("import_id"), ledger.ImportSummaryInput{
		PeriodStart:            body.PeriodStart,
		StatementDate:          body.StatementDate,
		DueDate:                body.DueDate,
		OpeningBalanceCents:    body.OpeningBalanceCents,
		StatementBalanceCents:  body.StatementBalanceCents,
		MinimumPaymentCents:    body.MinimumPaymentCents,
		NoInterestPaymentCents: body.NoInterestPaymentCents,
		TotalChargesCents:      body.TotalChargesCents,
		TotalCreditsCents:      body.TotalCreditsCents,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// handleUpdateImportLine corrige una línea de una importación en revisión. Se mandan todos los
// datos; category_id y person_id vacíos o null la dejan sin categoría o sin persona.
func (server *Server) handleUpdateImportLine(w http.ResponseWriter, r *http.Request, session sessionState) {
	var body struct {
		Date        string  `json:"date"`
		Description string  `json:"description"`
		AmountCents int64   `json:"amount_cents"`
		Direction   string  `json:"direction"`
		Kind        string  `json:"kind"`
		CategoryID  *string `json:"category_id"`
		PersonID    *string `json:"person_id"`
		Decision    string  `json:"decision"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	line, err := server.ledger.UpdateImportLine(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("import_id"), r.PathValue("line_id"), ledger.ImportLineInput{
		Date:        body.Date,
		Description: body.Description,
		AmountCents: body.AmountCents,
		Direction:   body.Direction,
		Kind:        body.Kind,
		CategoryID:  textOrEmpty(body.CategoryID),
		PersonID:    textOrEmpty(body.PersonID),
		Decision:    body.Decision,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, line)
}

// textOrEmpty devuelve el texto de un campo opcional, o vacío si vino en null o no vino.
func textOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// handleUpdateImportLines aplica una acción por lote a varias líneas: lo que venga (category_id,
// person_id, decision) se aplica; lo que no venga no cambia. Una categoría o persona vacía las
// quita.
func (server *Server) handleUpdateImportLines(w http.ResponseWriter, r *http.Request, session sessionState) {
	var body struct {
		LineIDs    []string `json:"line_ids"`
		CategoryID *string  `json:"category_id"`
		PersonID   *string  `json:"person_id"`
		Decision   *string  `json:"decision"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	result, err := server.ledger.UpdateImportLines(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("import_id"), ledger.ImportLinesBatch{
		LineIDs:    body.LineIDs,
		CategoryID: body.CategoryID,
		PersonID:   body.PersonID,
		Decision:   body.Decision,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleRematchImport vuelve a conciliar las líneas por importar que no se parecen a nada y
// devuelve todas las líneas.
func (server *Server) handleRematchImport(w http.ResponseWriter, r *http.Request, session sessionState) {
	lines, err := server.ledger.RematchImport(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("import_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": lines})
}

// handleConfirmImport confirma una importación en revisión: movimientos, líneas unidas y periodo
// de la tarjeta, en una sola transacción.
func (server *Server) handleConfirmImport(w http.ResponseWriter, r *http.Request, session sessionState) {
	item, err := server.ledger.ConfirmImport(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("import_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// handleDiscardImport descarta una importación en cola, en revisión o fallida.
func (server *Server) handleDiscardImport(w http.ResponseWriter, r *http.Request, session sessionState) {
	item, err := server.ledger.DiscardImport(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("import_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, item)
}

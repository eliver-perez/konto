package httpapi

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/eliver-perez/konto/internal/cfdi"
	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/platform"
)

// Manejadores de los CFDI (sección 11): los RFC del espacio, la subida de XML o ZIP, la lista con
// sus totales del mes, el detalle, la descarga del XML y las acciones sobre cada CFDI.

// maxCFDIUploadBytes es el tamaño máximo del cuerpo de una subida de CFDI: los archivos más los
// encabezados de cada parte del formulario.
const maxCFDIUploadBytes = cfdi.MaxUploadBytes + 64*1024

// readCFDIUpload lee en memoria los archivos de una subida de CFDI (campo files, repetido una vez
// por archivo). Nada se escribe sin cifrar en el disco. Otro campo es un error del formulario.
func readCFDIUpload(w http.ResponseWriter, r *http.Request) ([]cfdi.File, error) {
	var uploads []cfdi.File
	r.Body = http.MaxBytesReader(w, r.Body, maxCFDIUploadBytes)
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	var tooLarge *http.MaxBytesError
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return uploads, nil
		}
		if errors.As(err, &tooLarge) {
			return nil, errUploadTooLarge
		}
		if err != nil {
			return nil, err
		}
		if part.FormName() != "files" {
			part.Close()
			return nil, errors.New("campo desconocido")
		}
		data, err := io.ReadAll(io.LimitReader(part, cfdi.MaxUploadBytes+1))
		part.Close()
		if errors.As(err, &tooLarge) || len(data) > cfdi.MaxUploadBytes {
			return nil, errUploadTooLarge
		}
		if err != nil {
			return nil, err
		}
		if len(uploads) >= cfdi.MaxXMLFiles {
			return nil, cfdi.ErrTooManyFiles
		}
		uploads = append(uploads, cfdi.File{Name: part.FileName(), Data: data})
	}
}

// handleUploadCFDI recibe uno o varios XML de CFDI, sueltos o en ZIP, y responde con el resultado
// de cada archivo: nuevo, repetido, con error o sin leer.
func (server *Server) handleUploadCFDI(w http.ResponseWriter, r *http.Request, session sessionState) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		writeError(w, http.StatusUnsupportedMediaType, codeUnsupportedMedia, "Los archivos deben enviarse como multipart/form-data.")
		return
	}
	uploads, err := readCFDIUpload(w, r)
	switch {
	case errors.Is(err, errUploadTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, codeBodyTooLarge, "Los archivos pasan del tamaño máximo (20 MB por subida).")
		return
	case errors.Is(err, cfdi.ErrTooManyFiles):
		writeFieldErrors(w, map[string]string{"files": "Sube como máximo " + strconv.Itoa(cfdi.MaxXMLFiles) + " archivos a la vez."})
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, codeInvalidJSON, "El formulario no tiene el formato esperado.")
		return
	}
	summary, err := server.ledger.UploadCFDI(r.Context(), server.caller(r, session), r.PathValue("space_id"), server.files, uploads)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// handleListCFDI devuelve una página de CFDI con los filtros de la consulta y, si se filtró por
// mes, los totales de ese mes.
func (server *Server) handleListCFDI(w http.ResponseWriter, r *http.Request, session sessionState) {
	query := r.URL.Query()
	var check fieldCheck
	limit := queryLimit(r, &check)
	if !check.ok(w) {
		return
	}
	page, err := server.ledger.CFDIs(r.Context(), server.caller(r, session), r.PathValue("space_id"), ledger.CFDIFilter{
		Month:     query.Get("month"),
		Direction: query.Get("direction"),
		Status:    query.Get("status"),
		Kind:      query.Get("kind"),
		Cursor:    query.Get("cursor"),
		Limit:     limit,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// handleGetCFDI devuelve el detalle de un CFDI: sus pagos y los movimientos que podrían ser suyos.
func (server *Server) handleGetCFDI(w http.ResponseWriter, r *http.Request, session sessionState) {
	detail, err := server.ledger.CFDI(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("cfdi_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleDownloadCFDI entrega el XML original de un CFDI como descarga. El nombre es el UUID, que
// solo tiene letras, números y guiones.
func (server *Server) handleDownloadCFDI(w http.ResponseWriter, r *http.Request, session sessionState) {
	file, err := server.ledger.CFDIXML(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("cfdi_id"), server.files)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	header := w.Header()
	header.Set("Content-Type", "application/xml")
	header.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
	header.Set("Content-Length", strconv.Itoa(len(file.Data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(file.Data)
}

// cfdiDirectionBody es el cuerpo de PUT .../direction.
type cfdiDirectionBody struct {
	Direction string `json:"direction"`
}

// handleSetCFDIDirection dice si un CFDI se emitió o se recibió.
func (server *Server) handleSetCFDIDirection(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input cfdiDirectionBody
	if !decodeJSON(w, r, &input) {
		return
	}
	detail, err := server.ledger.SetCFDIDirection(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("cfdi_id"), input.Direction)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// cfdiLinkBody es el cuerpo de POST .../link. En una factura, applied_cents (en la moneda de la
// factura) y transaction_cents (en la de la cuenta) dicen qué parte se liga; sin ellos, Konto
// propone lo que le falta a la factura y lo libre del movimiento. En un complemento,
// payment_number elige el pago cuando el complemento trae varios.
type cfdiLinkBody struct {
	TransactionID    string `json:"transaction_id"`
	AppliedCents     *int64 `json:"applied_cents"`
	TransactionCents *int64 `json:"transaction_cents"`
	PaymentNumber    int    `json:"payment_number"`
}

// handleLinkCFDI liga un CFDI con un movimiento que ya existe. Responde con el detalle y, si
// hubo, los avisos de la conversión de un complemento.
func (server *Server) handleLinkCFDI(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input cfdiLinkBody
	if !decodeJSON(w, r, &input) {
		return
	}
	detail, err := server.ledger.LinkCFDI(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("cfdi_id"), ledger.CFDILinkInput{
		TransactionID:    input.TransactionID,
		AppliedCents:     input.AppliedCents,
		TransactionCents: input.TransactionCents,
		PaymentNumber:    input.PaymentNumber,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// cfdiTransactionBody es el cuerpo de POST .../transaction: los datos del movimiento que se crea
// desde el CFDI. Lo que no llega lo propone Konto.
type cfdiTransactionBody struct {
	AccountID   string `json:"account_id"`
	Date        string `json:"date"`
	Description string `json:"description"`
	Notes       string `json:"notes"`
	CategoryID  string `json:"category_id"`
	PersonID    string `json:"person_id"`
	IsBusiness  *bool  `json:"is_business"`
	// PaymentNumber elige el pago de un complemento que trae varios.
	PaymentNumber int `json:"payment_number"`
}

// handleCreateCFDITransaction crea el ingreso, el gasto o la devolución de un CFDI y lo liga.
func (server *Server) handleCreateCFDITransaction(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input cfdiTransactionBody
	if !decodeJSON(w, r, &input) {
		return
	}
	detail, err := server.ledger.CreateCFDITransaction(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("cfdi_id"), ledger.CFDITransactionInput{
		AccountID:     input.AccountID,
		Date:          input.Date,
		Description:   input.Description,
		Notes:         input.Notes,
		CategoryID:    input.CategoryID,
		PersonID:      input.PersonID,
		IsBusiness:    input.IsBusiness,
		PaymentNumber: input.PaymentNumber,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, detail)
}

// cfdiUnlinkBody es el cuerpo, opcional, de POST .../unlink: link_id suelta una sola liga de una
// factura y payment_number un solo pago de un complemento. Sin cuerpo se suelta todo.
type cfdiUnlinkBody struct {
	LinkID        string `json:"link_id"`
	PaymentNumber int    `json:"payment_number"`
}

// handleUnlinkCFDI suelta ligas de un CFDI. Acepta la petición sin cuerpo, como la mandaba la
// versión anterior de la aplicación, para soltar todas.
func (server *Server) handleUnlinkCFDI(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input cfdiUnlinkBody
	if r.ContentLength != 0 || r.Header.Get("Content-Type") != "" {
		if !decodeJSON(w, r, &input) {
			return
		}
	}
	detail, err := server.ledger.UnlinkCFDI(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("cfdi_id"), ledger.CFDIUnlinkInput{
		LinkID:        input.LinkID,
		PaymentNumber: input.PaymentNumber,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// cfdiAction es una acción sobre un CFDI que no necesita más datos: ignorar y volver a pendiente.
type cfdiAction func(ctx context.Context, caller platform.Caller, spaceID string, documentID string) (ledger.CFDIDetail, error)

// handleCFDIAction arma el manejador de una acción sobre un CFDI. Responde con el detalle como
// quedó.
func (server *Server) handleCFDIAction(action cfdiAction) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session sessionState) {
		detail, err := action(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("cfdi_id"))
		if err != nil {
			server.writeServiceError(w, r, err, passwordField{})
			return
		}
		writeJSON(w, http.StatusOK, detail)
	}
}

// handleCFDIAllocation devuelve el reparto de un movimiento entre facturas. Sin el parámetro
// documents, el que tiene guardado; con documents (identificadores separados por comas, puede ir
// vacío), la propuesta de Konto para esas facturas. q busca facturas para agregar.
func (server *Server) handleCFDIAllocation(w http.ResponseWriter, r *http.Request, session sessionState) {
	query := r.URL.Query()
	filter := ledger.CFDIAllocationFilter{Search: query.Get("q")}
	if query.Has("documents") {
		filter.Choose = true
		filter.Documents = strings.Split(query.Get("documents"), ",")
	}
	allocation, err := server.ledger.CFDIAllocation(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("transaction_id"), filter)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, allocation)
}

// cfdiAllocationBody es el cuerpo de PUT .../cfdi-links: la lista completa de las ligas manuales
// del movimiento, cada una con su factura y sus dos importes.
type cfdiAllocationBody struct {
	Links []struct {
		DocumentID       string `json:"document_id"`
		AppliedCents     *int64 `json:"applied_cents"`
		TransactionCents *int64 `json:"transaction_cents"`
	} `json:"links"`
}

// handleSetCFDIAllocation guarda el reparto de un movimiento entre facturas y responde con el
// reparto como quedó.
func (server *Server) handleSetCFDIAllocation(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input cfdiAllocationBody
	if !decodeJSON(w, r, &input) {
		return
	}
	links := make([]ledger.CFDIAllocationLink, 0, len(input.Links))
	for _, link := range input.Links {
		links = append(links, ledger.CFDIAllocationLink{
			DocumentID:       link.DocumentID,
			AppliedCents:     link.AppliedCents,
			TransactionCents: link.TransactionCents,
		})
	}
	allocation, err := server.ledger.SetCFDIAllocation(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("transaction_id"), links)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, allocation)
}

// handleListTaxIDs devuelve los RFC del espacio.
func (server *Server) handleListTaxIDs(w http.ResponseWriter, r *http.Request, session sessionState) {
	items, err := server.ledger.TaxIDs(r.Context(), server.caller(r, session), r.PathValue("space_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	if items == nil {
		items = []ledger.TaxID{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// taxIDBody es el cuerpo de POST .../tax-ids.
type taxIDBody struct {
	RFC  string `json:"rfc"`
	Name string `json:"name"`
}

// handleAddTaxID agrega un RFC al espacio. Responde también cuántos CFDI sin sentido quedaron
// clasificados con él.
func (server *Server) handleAddTaxID(w http.ResponseWriter, r *http.Request, session sessionState) {
	var input taxIDBody
	if !decodeJSON(w, r, &input) {
		return
	}
	added, err := server.ledger.AddTaxID(r.Context(), server.caller(r, session), r.PathValue("space_id"), ledger.TaxIDInput{
		RFC:  input.RFC,
		Name: input.Name,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, added)
}

// handleRemoveTaxID quita un RFC del espacio. Los CFDI ya clasificados conservan su sentido.
func (server *Server) handleRemoveTaxID(w http.ResponseWriter, r *http.Request, session sessionState) {
	err := server.ledger.RemoveTaxID(r.Context(), server.caller(r, session), r.PathValue("space_id"), r.PathValue("tax_id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeNoContent(w)
}

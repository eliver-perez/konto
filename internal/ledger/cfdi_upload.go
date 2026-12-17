package ledger

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/cfdi"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/files"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Resultados de cada archivo de una subida de CFDI (paso 6 del prompt de la etapa 7).
const (
	// UploadNew es un CFDI nuevo en el espacio.
	UploadNew = "new"
	// UploadDuplicate es un CFDI cuyo UUID ya estaba en el espacio (o antes en la misma subida):
	// se avisa y no se duplica (sección 11).
	UploadDuplicate = "duplicate"
	// UploadError es un archivo que no se pudo leer como CFDI.
	UploadError = "error"
	// UploadSkipped es un archivo dentro de un ZIP que no es XML (el PDF de la factura, por
	// ejemplo): se omite sin contarlo como error.
	UploadSkipped = "skipped"
)

// CFDIUploadResult es lo que pasó con un archivo de la subida.
type CFDIUploadResult struct {
	FileName string `json:"file_name"`
	Status   string `json:"status"`
	// Message es el motivo, en un error.
	Message string `json:"message"`
	// Document es el CFDI nuevo o el que ya estaba, en uno repetido.
	Document *CFDIDocument `json:"document"`
}

// CFDIUploadSummary es el resultado de una subida: cada archivo en el orden en que llegó y las
// cuentas por resultado. Unknown son los CFDI nuevos sin sentido (hay que decir si se emitieron o se
// recibieron, o agregar el RFC del espacio).
type CFDIUploadSummary struct {
	Results    []CFDIUploadResult `json:"results"`
	New        int                `json:"new"`
	Duplicates int                `json:"duplicates"`
	Errors     int                `json:"errors"`
	Skipped    int                `json:"skipped"`
	Unknown    int                `json:"unknown"`
}

// UploadCFDI recibe uno o varios XML de CFDI, sueltos o en ZIP, y guarda los nuevos: cada XML
// cifrado (no se borra nunca), lo leído, los pagos de un complemento y su sentido según los RFC del
// espacio. Lo hacen el Titular y el Editor. Un archivo con error no detiene a los demás. Un
// complemento cuyos importes no cuadran se guarda con el motivo y no aplica nada. Las facturas que
// tocan los complementos de esta subida (y los complementos que pagan una factura que llega)
// recalculan su estado. Las subidas de un espacio se atienden una tras otra (lockSpaceCFDI).
func (service *Service) UploadCFDI(ctx context.Context, caller platform.Caller, spaceID string, store *files.Store, uploads []cfdi.File) (CFDIUploadSummary, error) {
	summary := CFDIUploadSummary{Results: []CFDIUploadResult{}}
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	// Antes de descomprimir y leer, que cuesta, se revisa que quien sube pueda capturar en el
	// espacio: alguien sin permiso no hace trabajar al servidor. Se vuelve a revisar al guardar.
	allowed := func(pgx.Tx, spaces.Access) error { return nil }
	if err := service.spaces.InSpace(ctx, caller, spaceID, need, allowed); err != nil {
		return summary, err
	}
	problems := newProblems()
	if len(uploads) == 0 {
		problems.add("files", "Elige uno o varios XML, o un ZIP.")
	}
	entries, err := cfdi.Expand(uploads)
	switch {
	case errors.Is(err, cfdi.ErrTooManyFiles):
		problems.add("files", fmt.Sprintf("Sube como máximo %d XML a la vez.", cfdi.MaxXMLFiles))
	case errors.Is(err, cfdi.ErrTooLarge):
		problems.add("files", "Los XML descomprimidos son demasiado grandes. Sube el ZIP en partes.")
	case err != nil:
		return summary, err
	}
	if err := problems.err(); err != nil {
		return summary, err
	}
	if store == nil {
		return summary, errors.New("finanzas: falta el almacén de archivos")
	}

	// Primero se lee cada XML (sin base): así la transacción solo guarda.
	parsed := make([]*cfdi.Document, len(entries))
	for index, entry := range entries {
		result := CFDIUploadResult{FileName: entry.Name}
		switch {
		case entry.Skipped:
			result.Status = UploadSkipped
		case entry.Problem != "":
			result.Status, result.Message = UploadError, entry.Problem
		default:
			document, err := cfdi.Parse(entry.Data)
			var problem *cfdi.Error
			switch {
			case errors.As(err, &problem):
				result.Status, result.Message = UploadError, problem.Message
			case err != nil:
				return summary, err
			default:
				parsed[index] = &document
			}
		}
		summary.Results = append(summary.Results, result)
	}

	var saved []string
	err = service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		if err := lockSpaceCFDI(ctx, tx, access.Space.ID); err != nil {
			return err
		}
		owned, err := spaceRFCs(ctx, tx, access.Space.ID)
		if err != nil {
			return err
		}
		var touched []string
		for index, document := range parsed {
			if document == nil {
				continue
			}
			result := &summary.Results[index]
			id, duplicate, err := saveCFDI(ctx, tx, access, store, *document, entries[index], owned, &saved)
			if err != nil {
				return err
			}
			result.Status = UploadNew
			if duplicate {
				result.Status = UploadDuplicate
			} else if document.PaymentError != "" {
				result.Message = "Los importes del complemento no cuadran: se guardó, pero no aplica nada. " + document.PaymentError
			}
			item, err := findCFDI(ctx, tx, access.Space.ID, id, false)
			if err != nil {
				return err
			}
			result.Document = &item
			if !duplicate {
				related, err := relateCFDIPayments(ctx, tx, access, id, *document)
				if err != nil {
					return err
				}
				touched = append(touched, related...)
			}
		}
		changes, err := refreshCFDI(ctx, tx, touched)
		if err != nil {
			return err
		}
		if err := recordStatusChanges(ctx, tx, access, changes); err != nil {
			return err
		}
		// Lo que dice la respuesta debe ser lo que quedó: los CFDI de esta subida que cambiaron de
		// estado se vuelven a leer.
		for index := range summary.Results {
			result := &summary.Results[index]
			if result.Document != nil && slices.ContainsFunc(changes, func(change cfdiStatusChange) bool { return change.ID == result.Document.ID }) {
				item, err := findCFDI(ctx, tx, access.Space.ID, result.Document.ID, false)
				if err != nil {
					return err
				}
				result.Document = &item
			}
		}
		return nil
	})
	if err != nil {
		for _, name := range saved {
			_ = store.Remove(name)
		}
		return CFDIUploadSummary{}, err
	}
	for _, result := range summary.Results {
		switch result.Status {
		case UploadNew:
			summary.New++
			if result.Document.Direction == nil {
				summary.Unknown++
			}
		case UploadDuplicate:
			summary.Duplicates++
		case UploadError:
			summary.Errors++
		case UploadSkipped:
			summary.Skipped++
		}
	}
	return summary, nil
}

// spaceRFCs lee los RFC del espacio.
func spaceRFCs(ctx context.Context, tx pgx.Tx, spaceID string) ([]string, error) {
	const query = `
		SELECT rfc
		FROM space_tax_ids
		WHERE space_id = $1`
	rows, err := tx.Query(ctx, query, spaceID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los RFC del espacio: %w", err)
	}
	rfcs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los RFC del espacio: %w", err)
	}
	return rfcs, nil
}

// cfdiDirection decide el sentido de un CFDI con los RFC del espacio: emitido si solo el emisor es
// del espacio, recibido si solo el receptor; si ninguno o los dos, no se sabe (nil) y se pregunta.
func cfdiDirection(document cfdi.Document, owned []string) *string {
	issuer, receiver := slices.Contains(owned, document.IssuerRFC), slices.Contains(owned, document.ReceiverRFC)
	var direction string
	switch {
	case issuer && !receiver:
		direction = CFDIIssued
	case receiver && !issuer:
		direction = CFDIReceived
	default:
		return nil
	}
	return &direction
}

// saveCFDI guarda un CFDI leído, si su UUID no está ya en el espacio: el XML cifrado, su archivo y
// el CFDI, con su alta en la bitácora. Devuelve el identificador del CFDI (el que ya estaba, si es
// repetido) y si era repetido. saved junta los archivos escritos en disco, para borrarlos si la
// transacción no se confirma.
func saveCFDI(ctx context.Context, tx pgx.Tx, access spaces.Access, store *files.Store, document cfdi.Document, entry cfdi.Entry, owned []string, saved *[]string) (string, bool, error) {
	existing, err := cfdiByUUID(ctx, tx, access.Space.ID, document.UUID)
	if err != nil || existing != "" {
		return existing, existing != "", err
	}
	stored, err := store.Save(entry.Data)
	if err != nil {
		return "", false, err
	}
	*saved = append(*saved, stored.Name)

	// Un punto de guardado por CFDI: si otra subida guardó el mismo UUID al mismo tiempo, este se
	// vuelve repetido sin perder lo demás.
	savepoint, err := tx.Begin(ctx)
	if err != nil {
		return "", false, err
	}
	id, err := insertCFDI(ctx, savepoint, access, stored, document, entry.Name, cfdiDirection(document, owned))
	if db.IsUniqueViolation(err, "cfdi_documents_uuid_unique") {
		if err := savepoint.Rollback(ctx); err != nil {
			return "", false, err
		}
		// El XML de este intento ya no se usa: el CFDI quedó con el de la otra subida.
		_ = store.Remove(stored.Name)
		*saved = (*saved)[:len(*saved)-1]
		existing, err := cfdiByUUID(ctx, tx, access.Space.ID, document.UUID)
		return existing, true, err
	}
	if err != nil {
		_ = savepoint.Rollback(ctx)
		return "", false, err
	}
	return id, false, savepoint.Commit(ctx)
}

// cfdiByUUID devuelve el identificador del CFDI con ese UUID en el espacio, o vacío.
func cfdiByUUID(ctx context.Context, tx pgx.Tx, spaceID string, uuid string) (string, error) {
	const query = `
		SELECT id
		FROM cfdi_documents
		WHERE space_id = $1
		  AND uuid = $2`
	var id string
	err := tx.QueryRow(ctx, query, spaceID, uuid).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("finanzas: no se pudo revisar si el CFDI ya estaba: %w", err)
	}
	return id, nil
}

// insertCFDI guarda el archivo y el CFDI y anota el alta en la bitácora. Devuelve el identificador
// del CFDI.
func insertCFDI(ctx context.Context, tx pgx.Tx, access spaces.Access, stored files.Stored, document cfdi.Document, fileName string, direction *string) (string, error) {
	fileID, id := db.NewID(), db.NewID()
	const insertFile = `
		INSERT INTO stored_files (
			id,
			client_id,
			space_id,
			kind,
			path,
			sha256,
			size,
			mime
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
	_, err := tx.Exec(ctx, insertFile, fileID, access.Caller.Identity.ClientID, access.Space.ID, files.KindCFDIXML,
		stored.Name, stored.SHA256, stored.Size, files.MimeXML)
	if err != nil {
		return "", fmt.Errorf("finanzas: no se pudo guardar el XML: %w", err)
	}
	var (
		paymentDate, paymentCurrency, paymentMethod any
		paymentAmount                               any
	)
	if document.Kind == cfdi.KindPayment {
		date, currency, amount := document.PaymentSummary()
		paymentDate, paymentCurrency, paymentAmount = date, currency, amount
	} else {
		paymentMethod = nullable(document.PaymentMethod)
	}
	const insert = `
		INSERT INTO cfdi_documents (
			id,
			client_id,
			space_id,
			uuid,
			version,
			kind,
			series,
			folio,
			issuer_rfc,
			issuer_name,
			receiver_rfc,
			receiver_name,
			issue_date,
			currency,
			exchange_rate,
			subtotal_cents,
			discount_cents,
			taxes_cents,
			withheld_cents,
			total_cents,
			payment_method,
			payment_form,
			payment_date,
			payment_currency,
			payment_amount_cents,
			payment_error,
			file_id,
			file_name,
			direction
		)
		VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
			$11, $12, $13, $14, $15::numeric, $16, $17, $18, $19, $20,
			$21, $22, $23, $24, $25, $26, $27, $28, $29
		)`
	_, err = tx.Exec(ctx, insert,
		id,
		access.Caller.Identity.ClientID,
		access.Space.ID,
		document.UUID,
		document.Version,
		document.Kind,
		document.Series,
		document.Folio,
		document.IssuerRFC,
		document.IssuerName,
		document.ReceiverRFC,
		document.ReceiverName,
		document.IssueDate,
		document.Currency,
		document.ExchangeRate,
		document.SubtotalCents,
		document.DiscountCents,
		document.TaxesCents,
		document.WithheldCents,
		document.TotalCents,
		paymentMethod,
		document.PaymentForm,
		paymentDate,
		paymentCurrency,
		paymentAmount,
		nullable(document.PaymentError),
		fileID,
		fileName,
		direction,
	)
	if err != nil {
		return "", err
	}
	after := map[string]any{
		"uuid":      document.UUID,
		"kind":      document.Kind,
		"file_name": fileName,
	}
	if direction != nil {
		after["direction"] = *direction
	}
	if err := record(ctx, tx, access, audit.ActionCFDIUploaded, audit.EntityCFDI, id, nil, after); err != nil {
		return "", err
	}
	return id, nil
}

// relateCFDIPayments liga los pagos con sus facturas en el espacio. De un complemento nuevo, guarda
// cada documento relacionado (con su pago y su equivalencia) y su factura, si ya está; de una
// factura nueva, se la asigna a los pagos que llegaron antes que ella y a las ligas de esos pagos
// con sus movimientos. Devuelve los CFDI tocados, para recalcular su estado.
func relateCFDIPayments(ctx context.Context, tx pgx.Tx, access spaces.Access, documentID string, document cfdi.Document) ([]string, error) {
	if document.Kind != cfdi.KindPayment {
		const adopt = `
			UPDATE cfdi_payments
			SET related_document_id = $3
			WHERE space_id = $1
			  AND related_uuid = $2
			  AND related_document_id IS NULL
			RETURNING
				id,
				payment_document_id::text`
		rows, err := tx.Query(ctx, adopt, access.Space.ID, document.UUID, documentID)
		if err != nil {
			return nil, fmt.Errorf("finanzas: no se pudieron ligar los pagos de la factura: %w", err)
		}
		type adopted struct {
			line    string
			payment string
		}
		lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (adopted, error) {
			var item adopted
			err := row.Scan(&item.line, &item.payment)
			return item, err
		})
		if err != nil {
			return nil, fmt.Errorf("finanzas: no se pudieron ligar los pagos de la factura: %w", err)
		}
		if len(lines) == 0 {
			return nil, nil
		}
		touched := []string{documentID}
		ids := []string{}
		for _, item := range lines {
			ids = append(ids, item.line)
			touched = append(touched, item.payment)
		}
		const assign = `
			UPDATE cfdi_links
			SET document_id = $2
			WHERE payment_line_id = ANY ($1::uuid[])`
		if _, err := tx.Exec(ctx, assign, ids, documentID); err != nil {
			return nil, fmt.Errorf("finanzas: no se pudieron asignar las ligas de la factura: %w", err)
		}
		return touched, nil
	}
	touched := []string{documentID}
	position := 0
	for _, payment := range document.Payments {
		for _, related := range payment.Related {
			position++
			invoice, err := cfdiByUUID(ctx, tx, access.Space.ID, related.UUID)
			if err != nil {
				return nil, err
			}
			const insert = `
				INSERT INTO cfdi_payments (
					client_id,
					space_id,
					payment_document_id,
					position,
					related_uuid,
					related_document_id,
					payment_date,
					currency,
					installment,
					previous_balance_cents,
					paid_cents,
					balance_cents,
					payment_number,
					payment_currency,
					payment_amount_cents,
					payment_exchange_rate,
					equivalence
				)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16::numeric, $17::numeric)`
			_, err = tx.Exec(ctx, insert,
				access.Caller.Identity.ClientID,
				access.Space.ID,
				documentID,
				position,
				related.UUID,
				nullable(invoice),
				payment.Date,
				related.Currency,
				related.Installment,
				related.PreviousBalanceCents,
				related.PaidCents,
				related.BalanceCents,
				payment.Number,
				payment.Currency,
				payment.AmountCents,
				nullable(payment.ExchangeRate),
				nullable(related.Equivalence),
			)
			if err != nil {
				return nil, fmt.Errorf("finanzas: no se pudo guardar un pago del complemento: %w", err)
			}
			if invoice != "" {
				touched = append(touched, invoice)
			}
		}
	}
	return touched, nil
}

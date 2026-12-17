package ledger

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/files"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// CFDI del espacio (sección 11): la lista con filtros y totales del mes, el detalle con los pagos
// de su complemento y los movimientos que podrían ser el suyo, y la descarga del XML. La subida
// está en cfdi_upload.go y las acciones (sentido, liga, ignorar, crear el movimiento) en
// cfdi_actions.go. El modelo está en D-076.

// SourceCFDI es el origen de un movimiento creado desde un CFDI.
const SourceCFDI = "cfdi"

// Sentidos de un CFDI: lo emitió el espacio (ingreso facturado) o lo recibió (gasto facturado).
// Sin sentido (nil) se pregunta.
const (
	CFDIIssued   = "issued"
	CFDIReceived = "received"
)

// Estados de un CFDI.
const (
	CFDIPending = "pending"
	CFDILinked  = "linked"
	CFDIIgnored = "ignored"
)

// Ajustes de la vista y de la liga.
const (
	// CFDIMatchDays es la ventana, en días antes y después, en que se busca el movimiento de un CFDI
	// con el mismo importe (sección 11).
	CFDIMatchDays = 10
	// maxCFDICandidates es cuántos movimientos se proponen en el detalle.
	maxCFDICandidates = 5
	// defaultCFDIPage y maxCFDIPage son el tamaño de página por omisión y el máximo de la lista.
	defaultCFDIPage = 50
	maxCFDIPage     = 200
)

// CFDIDocument es un CFDI como lo ve un miembro del espacio. Los importes van en centavos de la
// moneda del comprobante; TotalBaseCents es el total en pesos con el tipo de cambio del CFDI.
type CFDIDocument struct {
	ID             string `json:"id"`
	UUID           string `json:"uuid"`
	Version        string `json:"version"`
	Kind           string `json:"kind"`
	Series         string `json:"series"`
	Folio          string `json:"folio"`
	IssuerRFC      string `json:"issuer_rfc"`
	IssuerName     string `json:"issuer_name"`
	ReceiverRFC    string `json:"receiver_rfc"`
	ReceiverName   string `json:"receiver_name"`
	IssueDate      string `json:"issue_date"`
	Currency       string `json:"currency"`
	ExchangeRate   string `json:"exchange_rate"`
	SubtotalCents  int64  `json:"subtotal_cents"`
	DiscountCents  int64  `json:"discount_cents"`
	TaxesCents     int64  `json:"taxes_cents"`
	WithheldCents  int64  `json:"withheld_cents"`
	TotalCents     int64  `json:"total_cents"`
	TotalBaseCents int64  `json:"total_base_cents"`
	// PaymentMethod es PUE o PPD (nil si el XML no lo dice o es un pago).
	PaymentMethod *string `json:"payment_method"`
	PaymentForm   string  `json:"payment_form"`
	// Datos del pago, solo en un complemento de pago (P): la fecha del pago más antiguo, su moneda
	// y la suma de lo pagado.
	PaymentDate        *string `json:"payment_date"`
	PaymentCurrency    *string `json:"payment_currency"`
	PaymentAmountCents *int64  `json:"payment_amount_cents"`
	FileName           string  `json:"file_name"`
	Direction          *string `json:"direction"`
	Status             string  `json:"status"`
	// PaidCents es, en una factura, lo pagado según los complementos del espacio, y Settled dice si
	// ya está saldada (solo cuenta en una PPD).
	PaidCents int64 `json:"paid_cents"`
	Settled   bool  `json:"settled"`
	// Transaction es el movimiento ligado, si lo hay.
	Transaction *CFDITransaction `json:"transaction"`
	// Proposal es, en un CFDI pendiente con sentido, el movimiento que mejor coincide (mismo
	// importe, fecha más cercana dentro de la ventana). Solo en la lista.
	Proposal  *CFDITransaction `json:"proposal,omitempty"`
	CreatedAt time.Time        `json:"created_at"`
}

// CFDITransaction es un movimiento ligado a un CFDI o propuesto para él, con lo necesario para
// reconocerlo.
type CFDITransaction struct {
	ID              string `json:"id"`
	Date            string `json:"date"`
	Description     string `json:"description"`
	Direction       string `json:"direction"`
	Type            string `json:"type"`
	AmountCents     int64  `json:"amount_cents"`
	AccountName     string `json:"account_name"`
	AccountCurrency string `json:"account_currency"`
	// DaysApart son los días entre el movimiento y la fecha del CFDI (solo en una propuesta).
	DaysApart int `json:"days_apart"`
}

// CFDIPaymentLine es un documento relacionado de un complemento de pago: en el detalle de un pago,
// cada factura que salda; en el de una factura, cada pago que la salda.
type CFDIPaymentLine struct {
	PaymentDocumentID string `json:"payment_document_id"`
	PaymentUUID       string `json:"payment_uuid"`
	// PaymentStatus es el estado del complemento: uno ignorado no cuenta para saldar la factura.
	PaymentStatus string `json:"payment_status"`
	PaymentDate   string `json:"payment_date"`
	RelatedUUID   string `json:"related_uuid"`
	// RelatedDocumentID es la factura, si está en el espacio; RelatedLabel, su serie y folio.
	RelatedDocumentID    *string `json:"related_document_id"`
	RelatedLabel         string  `json:"related_label"`
	Currency             string  `json:"currency"`
	Installment          *int    `json:"installment"`
	PreviousBalanceCents *int64  `json:"previous_balance_cents"`
	PaidCents            int64   `json:"paid_cents"`
	BalanceCents         *int64  `json:"balance_cents"`
}

// CFDIDetail es un CFDI con sus pagos y, si está pendiente y tiene sentido, los movimientos que
// podrían ser el suyo.
type CFDIDetail struct {
	CFDIDocument
	Payments   []CFDIPaymentLine `json:"payments"`
	Candidates []CFDITransaction `json:"candidates"`
	// ExpectedType es el tipo del movimiento que le corresponde (ingreso, gasto o devolución);
	// vacío si no tiene sentido.
	ExpectedType string `json:"expected_type"`
}

// CFDIFilter son los filtros de la lista. Los vacíos no filtran.
type CFDIFilter struct {
	// Month es AAAA-MM: el mes de la fecha del comprobante.
	Month string
	// Direction es issued, received o unknown (sin sentido).
	Direction string
	Status    string
	Kind      string
	Cursor    string
	Limit     int
}

// CFDIPage es una página de la lista, de lo más reciente a lo más antiguo, con los totales del mes
// si se filtró por mes.
type CFDIPage struct {
	Items      []CFDIDocument   `json:"items"`
	NextCursor string           `json:"next_cursor"`
	Totals     *CFDIMonthTotals `json:"totals"`
}

// CFDIMonthTotals son los totales de un mes, en pesos con el tipo de cambio de cada CFDI: lo
// emitido y lo recibido (las notas de crédito restan; los complementos de pago no cuentan, porque
// su factura ya cuenta), sin los ignorados. Unknown son los CFDI del mes sin sentido.
type CFDIMonthTotals struct {
	Month    string     `json:"month"`
	Issued   CFDITotals `json:"issued"`
	Received CFDITotals `json:"received"`
	Unknown  int        `json:"unknown"`
}

// CFDITotals son las sumas de un sentido en un mes.
type CFDITotals struct {
	Count         int   `json:"count"`
	Pending       int   `json:"pending"`
	SubtotalCents int64 `json:"subtotal_cents"`
	DiscountCents int64 `json:"discount_cents"`
	TaxesCents    int64 `json:"taxes_cents"`
	WithheldCents int64 `json:"withheld_cents"`
	TotalCents    int64 `json:"total_cents"`
}

// cfdiColumns son las columnas con las que se lee un CFDI: van con cfdiFrom y scanCFDI.
const cfdiColumns = `
			d.id,
			d.uuid,
			d.version,
			d.kind,
			d.series,
			d.folio,
			d.issuer_rfc,
			d.issuer_name,
			d.receiver_rfc,
			d.receiver_name,
			to_char(d.issue_date, 'YYYY-MM-DD'),
			d.currency,
			d.exchange_rate::text,
			d.subtotal_cents,
			d.discount_cents,
			d.taxes_cents,
			d.withheld_cents,
			d.total_cents,
			round(d.total_cents * d.exchange_rate)::bigint,
			d.payment_method,
			d.payment_form,
			to_char(d.payment_date, 'YYYY-MM-DD'),
			d.payment_currency,
			d.payment_amount_cents,
			d.file_name,
			d.direction,
			d.status,
			d.created_at,
			coalesce(paid.cents, 0),
			coalesce(paid.settled, false),
			t.id,
			to_char(t.date, 'YYYY-MM-DD'),
			t.description,
			t.direction,
			t.type,
			t.amount_cents,
			a.name,
			a.currency`

// cfdiFrom son las tablas de cfdiColumns: el CFDI, lo pagado según sus complementos (sin los
// ignorados, como konto_cfdi_settled) y el movimiento ligado con su cuenta.
const cfdiFrom = `
		FROM cfdi_documents d
		LEFT JOIN LATERAL (
			SELECT
				sum(p.paid_cents) AS cents,
				bool_or(p.balance_cents = 0) OR sum(p.paid_cents) >= d.total_cents AS settled
			FROM cfdi_payments p
			JOIN cfdi_documents payment
				ON payment.id = p.payment_document_id
			WHERE p.related_document_id = d.id
			  AND payment.status <> 'ignored'
		) paid ON true
		LEFT JOIN transactions t
			ON t.id = d.transaction_id
		LEFT JOIN accounts a
			ON a.id = t.account_id`

// scanCFDI lee una fila de cfdiColumns, y las columnas que siguen en extra.
func scanCFDI(row pgx.Row, extra ...any) (CFDIDocument, error) {
	var (
		item          CFDIDocument
		transactionID *string
		linked        CFDITransaction
		date          *string
		description   *string
		direction     *string
		kind          *string
		amount        *int64
		accountName   *string
		currency      *string
	)
	targets := []any{
		&item.ID, &item.UUID, &item.Version, &item.Kind, &item.Series, &item.Folio,
		&item.IssuerRFC, &item.IssuerName, &item.ReceiverRFC, &item.ReceiverName,
		&item.IssueDate, &item.Currency, &item.ExchangeRate,
		&item.SubtotalCents, &item.DiscountCents, &item.TaxesCents, &item.WithheldCents, &item.TotalCents, &item.TotalBaseCents,
		&item.PaymentMethod, &item.PaymentForm, &item.PaymentDate, &item.PaymentCurrency, &item.PaymentAmountCents,
		&item.FileName, &item.Direction, &item.Status, &item.CreatedAt, &item.PaidCents, &item.Settled,
		&transactionID, &date, &description, &direction, &kind, &amount, &accountName, &currency,
	}
	if err := row.Scan(append(targets, extra...)...); err != nil {
		return CFDIDocument{}, err
	}
	item.ExchangeRate = trimRate(item.ExchangeRate)
	if transactionID != nil {
		linked = CFDITransaction{
			ID:              *transactionID,
			Date:            textOf(date),
			Description:     textOf(description),
			Direction:       textOf(direction),
			Type:            textOf(kind),
			AmountCents:     derefInt64(amount),
			AccountName:     textOf(accountName),
			AccountCurrency: textOf(currency),
		}
		item.Transaction = &linked
	}
	return item, nil
}

// trimRate quita los ceros de más de un tipo de cambio de la base («17.250000» → «17.25»).
func trimRate(rate string) string {
	if !strings.Contains(rate, ".") {
		return rate
	}
	return strings.TrimSuffix(strings.TrimRight(rate, "0"), ".")
}

// derefInt64 devuelve el valor de un puntero, o cero.
func derefInt64(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

// cfdiTarget son, en SQL, la dirección, el importe, la moneda y la fecha que debe tener el
// movimiento de un CFDI d: entra dinero si lo emitió el espacio (o si recibió una nota de crédito)
// y sale en el caso contrario; el importe es el total o, en un pago, lo pagado.
const (
	cfdiTargetDirection = `CASE WHEN (d.direction = 'issued') = (d.kind <> 'E') THEN 'in' ELSE 'out' END`
	cfdiTargetAmount    = `coalesce(d.payment_amount_cents, d.total_cents)`
	cfdiTargetCurrency  = `coalesce(d.payment_currency, d.currency)`
	cfdiTargetDate      = `coalesce(d.payment_date, d.issue_date)`
)

// cfdiCandidates es la consulta de los movimientos que podrían ser el de un CFDI d (sección 11):
// vivos, gasto, ingreso o devolución, en la dirección que le toca, con el mismo importe (en la
// moneda de la cuenta o en la original), a CFDIMatchDays días o menos y sin otro CFDI ligado. Los
// más cercanos en fecha primero. Lleva el límite en %d.
const cfdiCandidates = `
			SELECT
				c.id,
				to_char(c.date, 'YYYY-MM-DD') AS date,
				c.description,
				c.direction,
				c.type,
				c.amount_cents,
				ca.name AS account_name,
				ca.currency AS account_currency,
				abs(c.date - ` + cfdiTargetDate + `) AS days_apart
			FROM transactions c
			JOIN accounts ca
				ON ca.id = c.account_id
			WHERE c.space_id = d.space_id
			  AND d.direction IS NOT NULL
			  AND c.deleted_at IS NULL
			  AND c.type IN ('income', 'expense', 'refund')
			  AND c.direction = ` + cfdiTargetDirection + `
			  AND c.date BETWEEN ` + cfdiTargetDate + ` - 10 AND ` + cfdiTargetDate + ` + 10
			  AND (
					(ca.currency = ` + cfdiTargetCurrency + ` AND c.amount_cents = ` + cfdiTargetAmount + `)
					OR (c.original_currency = ` + cfdiTargetCurrency + ` AND c.original_amount_cents = ` + cfdiTargetAmount + `)
			  )
			  AND NOT EXISTS (
					SELECT 1
					FROM cfdi_documents other
					WHERE other.transaction_id = c.id
			  )
			ORDER BY
				days_apart,
				c.date DESC,
				c.id
			LIMIT %d`

// CFDIs devuelve una página de CFDI del espacio con los filtros pedidos y, si se filtró por mes,
// los totales del mes. Los ve cualquier miembro.
func (service *Service) CFDIs(ctx context.Context, caller platform.Caller, spaceID string, filter CFDIFilter) (CFDIPage, error) {
	page := CFDIPage{Items: []CFDIDocument{}}
	problems := newProblems()
	var from, to any
	if filter.Month != "" {
		start, ok := parseMonth(filter.Month)
		if !ok {
			problems.add("month", "El mes no es válido (AAAA-MM).")
		} else {
			from, to = start.Format(time.DateOnly), start.AddDate(0, 1, 0).Format(time.DateOnly)
		}
	}
	switch filter.Direction {
	case "", CFDIIssued, CFDIReceived, "unknown":
	default:
		problems.add("direction", "El sentido no es válido.")
	}
	switch filter.Status {
	case "", CFDIPending, CFDILinked, CFDIIgnored:
	default:
		problems.add("status", "El estado no es válido.")
	}
	switch filter.Kind {
	case "", "I", "E", "P":
	default:
		problems.add("kind", "El tipo de comprobante no es válido.")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = defaultCFDIPage
	}
	if limit > maxCFDIPage {
		limit = maxCFDIPage
	}
	var cursorDate, cursorID any
	if filter.Cursor != "" {
		date, id, ok := decodeCFDICursor(filter.Cursor)
		if !ok {
			problems.add("cursor", "El cursor de paginación no es válido.")
		} else {
			cursorDate, cursorID = date, id
		}
	}
	if err := problems.err(); err != nil {
		return page, err
	}
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		query := `
			SELECT` + cfdiColumns + `,
				proposal.id,
				proposal.date,
				proposal.description,
				proposal.direction,
				proposal.type,
				proposal.amount_cents,
				proposal.account_name,
				proposal.account_currency,
				proposal.days_apart` + cfdiFrom + `
			LEFT JOIN LATERAL (` + fmt.Sprintf(cfdiCandidates, 1) + `
			) proposal ON d.status = 'pending'
			WHERE d.space_id = $1
			  AND ($2::date IS NULL OR d.issue_date >= $2::date)
			  AND ($3::date IS NULL OR d.issue_date < $3::date)
			  AND (
					$4 = ''
					OR d.direction = $4
					OR ($4 = 'unknown' AND d.direction IS NULL)
			  )
			  AND ($5 = '' OR d.status = $5)
			  AND ($6 = '' OR d.kind = $6)
			  AND (
					$7::date IS NULL
					OR (d.issue_date, d.id) < ($7::date, $8::uuid)
			  )
			ORDER BY
				d.issue_date DESC,
				d.id DESC
			LIMIT $9`
		rows, err := tx.Query(ctx, query, access.Space.ID, from, to, filter.Direction, filter.Status, filter.Kind,
			cursorDate, cursorID, limit+1)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudieron listar los CFDI: %w", err)
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CFDIDocument, error) {
			var (
				proposal                                     CFDITransaction
				id, date, description, direction, kind, name *string
				currency                                     *string
				amount                                       *int64
				days                                         *int
			)
			item, err := scanCFDI(row, &id, &date, &description, &direction, &kind, &amount, &name, &currency, &days)
			if err != nil || id == nil {
				return item, err
			}
			proposal = CFDITransaction{
				ID: *id, Date: textOf(date), Description: textOf(description), Direction: textOf(direction),
				Type: textOf(kind), AmountCents: derefInt64(amount), AccountName: textOf(name),
				AccountCurrency: textOf(currency),
			}
			if days != nil {
				proposal.DaysApart = *days
			}
			item.Proposal = &proposal
			return item, nil
		})
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo leer un CFDI: %w", err)
		}
		if len(items) > limit {
			items = items[:limit]
			last := items[len(items)-1]
			page.NextCursor = encodeCFDICursor(last.IssueDate, last.ID)
		}
		page.Items = items
		if filter.Month != "" {
			totals, err := cfdiMonthTotals(ctx, tx, access.Space.ID, filter.Month, from, to)
			if err != nil {
				return err
			}
			page.Totals = &totals
		}
		return nil
	})
	return page, err
}

// cfdiMonthTotals suma los CFDI de un mes por sentido (ver CFDIMonthTotals). Cada importe se pasa a
// pesos y se redondea por CFDI antes de sumar.
func cfdiMonthTotals(ctx context.Context, tx pgx.Tx, spaceID string, month string, from any, to any) (CFDIMonthTotals, error) {
	totals := CFDIMonthTotals{Month: month}
	const query = `
		SELECT
			coalesce(d.direction, 'unknown'),
			count(*) FILTER (WHERE d.kind <> 'P'),
			count(*) FILTER (WHERE d.kind <> 'P' AND d.status = 'pending'),
			coalesce(sum(s.sign * round(d.subtotal_cents * d.exchange_rate)), 0)::bigint,
			coalesce(sum(s.sign * round(d.discount_cents * d.exchange_rate)), 0)::bigint,
			coalesce(sum(s.sign * round(d.taxes_cents * d.exchange_rate)), 0)::bigint,
			coalesce(sum(s.sign * round(d.withheld_cents * d.exchange_rate)), 0)::bigint,
			coalesce(sum(s.sign * round(d.total_cents * d.exchange_rate)), 0)::bigint
		FROM cfdi_documents d
		CROSS JOIN LATERAL (
			SELECT CASE d.kind WHEN 'I' THEN 1 WHEN 'E' THEN -1 ELSE 0 END AS sign
		) s
		WHERE d.space_id = $1
		  AND d.issue_date >= $2::date
		  AND d.issue_date < $3::date
		  AND d.status <> 'ignored'
		GROUP BY 1`
	rows, err := tx.Query(ctx, query, spaceID, from, to)
	if err != nil {
		return totals, fmt.Errorf("finanzas: no se pudieron sumar los CFDI del mes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			direction string
			sums      CFDITotals
		)
		if err := rows.Scan(&direction, &sums.Count, &sums.Pending, &sums.SubtotalCents, &sums.DiscountCents,
			&sums.TaxesCents, &sums.WithheldCents, &sums.TotalCents); err != nil {
			return totals, fmt.Errorf("finanzas: no se pudieron sumar los CFDI del mes: %w", err)
		}
		switch direction {
		case CFDIIssued:
			totals.Issued = sums
		case CFDIReceived:
			totals.Received = sums
		default:
			totals.Unknown = sums.Count
		}
	}
	return totals, rows.Err()
}

// parseMonth lee un mes AAAA-MM y devuelve su primer día.
func parseMonth(text string) (time.Time, bool) {
	month, err := time.Parse("2006-01", text)
	if err != nil {
		return time.Time{}, false
	}
	return month, true
}

// encodeCFDICursor arma el cursor de la página siguiente a partir del último CFDI de la página.
func encodeCFDICursor(date string, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(date + "|" + id))
}

// decodeCFDICursor lee un cursor de encodeCFDICursor.
func decodeCFDICursor(cursor string) (string, string, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", "", false
	}
	date, id, found := strings.Cut(string(raw), "|")
	if _, ok := parseDate(date); !found || !ok || !db.IsUUID(id) {
		return "", "", false
	}
	return date, id, true
}

// CFDI devuelve un CFDI del espacio con sus pagos y, si está pendiente y tiene sentido, los
// movimientos que podrían ser el suyo.
func (service *Service) CFDI(ctx context.Context, caller platform.Caller, spaceID string, documentID string) (CFDIDetail, error) {
	var detail CFDIDetail
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		var err error
		detail, err = cfdiDetail(ctx, tx, access.Space.ID, documentID)
		return err
	})
	return detail, err
}

// cfdiDetail lee el detalle de un CFDI dentro de una transacción.
func cfdiDetail(ctx context.Context, tx pgx.Tx, spaceID string, documentID string) (CFDIDetail, error) {
	item, err := findCFDI(ctx, tx, spaceID, documentID, false)
	if err != nil {
		return CFDIDetail{}, err
	}
	detail := CFDIDetail{CFDIDocument: item, Payments: []CFDIPaymentLine{}, Candidates: []CFDITransaction{}}
	detail.ExpectedType = expectedCFDIType(item)
	if detail.Payments, err = cfdiPaymentLines(ctx, tx, item); err != nil {
		return CFDIDetail{}, err
	}
	if item.Status == CFDIPending && item.Direction != nil {
		if detail.Candidates, err = cfdiCandidatesFor(ctx, tx, item.ID, maxCFDICandidates); err != nil {
			return CFDIDetail{}, err
		}
	}
	return detail, nil
}

// findCFDI lee un CFDI del espacio; lock lo bloquea para cambiarlo.
func findCFDI(ctx context.Context, tx pgx.Tx, spaceID string, documentID string, lock bool) (CFDIDocument, error) {
	if !db.IsUUID(documentID) {
		return CFDIDocument{}, platform.ErrNotFound
	}
	query := `
		SELECT` + cfdiColumns + cfdiFrom + `
		WHERE d.space_id = $1
		  AND d.id = $2`
	if lock {
		query += `
		FOR UPDATE OF d`
	}
	item, err := scanCFDI(tx.QueryRow(ctx, query, spaceID, documentID))
	if errors.Is(err, pgx.ErrNoRows) {
		return CFDIDocument{}, platform.ErrNotFound
	}
	if err != nil {
		return CFDIDocument{}, fmt.Errorf("finanzas: no se pudo leer el CFDI: %w", err)
	}
	return item, nil
}

// cfdiCandidatesFor devuelve hasta limit movimientos que podrían ser el de un CFDI.
func cfdiCandidatesFor(ctx context.Context, tx pgx.Tx, documentID string, limit int) ([]CFDITransaction, error) {
	query := `
		SELECT
			candidate.id,
			candidate.date,
			candidate.description,
			candidate.direction,
			candidate.type,
			candidate.amount_cents,
			candidate.account_name,
			candidate.account_currency,
			candidate.days_apart
		FROM cfdi_documents d
		CROSS JOIN LATERAL (` + fmt.Sprintf(cfdiCandidates, limit) + `
		) candidate
		WHERE d.id = $1`
	rows, err := tx.Query(ctx, query, documentID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron buscar los movimientos del CFDI: %w", err)
	}
	candidates, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CFDITransaction, error) {
		var item CFDITransaction
		err := row.Scan(&item.ID, &item.Date, &item.Description, &item.Direction, &item.Type, &item.AmountCents,
			&item.AccountName, &item.AccountCurrency, &item.DaysApart)
		return item, err
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer un movimiento propuesto: %w", err)
	}
	return candidates, nil
}

// cfdiPaymentLines lee los documentos relacionados que tocan a un CFDI: los que paga, si es un
// complemento de pago, o los pagos que lo saldan, si es una factura.
func cfdiPaymentLines(ctx context.Context, tx pgx.Tx, item CFDIDocument) ([]CFDIPaymentLine, error) {
	condition := `p.related_document_id = $1`
	if item.Kind == "P" {
		condition = `p.payment_document_id = $1`
	}
	query := `
		SELECT
			p.payment_document_id,
			payment.uuid,
			payment.status,
			to_char(p.payment_date, 'YYYY-MM-DD'),
			p.related_uuid,
			p.related_document_id,
			coalesce(nullif(concat_ws('-', nullif(invoice.series, ''), nullif(invoice.folio, '')), ''), ''),
			p.currency,
			p.installment,
			p.previous_balance_cents,
			p.paid_cents,
			p.balance_cents
		FROM cfdi_payments p
		JOIN cfdi_documents payment
			ON payment.id = p.payment_document_id
		LEFT JOIN cfdi_documents invoice
			ON invoice.id = p.related_document_id
		WHERE ` + condition + `
		ORDER BY
			p.payment_date,
			payment.uuid,
			p.position`
	rows, err := tx.Query(ctx, query, item.ID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los pagos del CFDI: %w", err)
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CFDIPaymentLine, error) {
		var line CFDIPaymentLine
		err := row.Scan(&line.PaymentDocumentID, &line.PaymentUUID, &line.PaymentStatus, &line.PaymentDate, &line.RelatedUUID,
			&line.RelatedDocumentID, &line.RelatedLabel, &line.Currency, &line.Installment,
			&line.PreviousBalanceCents, &line.PaidCents, &line.BalanceCents)
		return line, err
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer un pago del CFDI: %w", err)
	}
	return lines, nil
}

// expectedCFDIType es el tipo del movimiento que le corresponde a un CFDI: ingreso lo que entra
// (lo emitido), devolución una nota de crédito recibida y gasto lo demás. Vacío si no tiene
// sentido.
func expectedCFDIType(item CFDIDocument) string {
	switch {
	case item.Direction == nil:
		return ""
	case *item.Direction == CFDIIssued && item.Kind != "E":
		return TypeIncome
	case *item.Direction == CFDIReceived && item.Kind == "E":
		return TypeRefund
	default:
		return TypeExpense
	}
}

// CFDIFile es el XML original de un CFDI, para descargarlo.
type CFDIFile struct {
	Name string
	Data []byte
}

// CFDIXML devuelve el XML original de un CFDI, descifrado. Lo descarga cualquier miembro. El
// nombre es el UUID: el original puede traer carpetas o caracteres que no van en una descarga.
func (service *Service) CFDIXML(ctx context.Context, caller platform.Caller, spaceID string, documentID string, store *files.Store) (CFDIFile, error) {
	if store == nil {
		return CFDIFile{}, errors.New("finanzas: falta el almacén de archivos")
	}
	var (
		path string
		uuid string
	)
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		if !db.IsUUID(documentID) {
			return platform.ErrNotFound
		}
		const query = `
			SELECT
				f.path,
				d.uuid
			FROM cfdi_documents d
			JOIN stored_files f
				ON f.id = d.file_id
			WHERE d.space_id = $1
			  AND d.id = $2`
		err := tx.QueryRow(ctx, query, access.Space.ID, documentID).Scan(&path, &uuid)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		return err
	})
	if err != nil {
		return CFDIFile{}, err
	}
	data, err := store.Open(path)
	if err != nil {
		return CFDIFile{}, fmt.Errorf("finanzas: no se pudo abrir el XML del CFDI: %w", err)
	}
	return CFDIFile{Name: uuid + ".xml", Data: data}, nil
}

// transactionCFDI devuelve el CFDI ligado a un movimiento, o nil. Lo usa el detalle del movimiento
// para el enlace en sentido contrario.
func transactionCFDI(ctx context.Context, tx pgx.Tx, spaceID string, transactionID string) (*CFDILink, error) {
	const query = `
		SELECT
			id,
			uuid,
			kind,
			direction,
			CASE WHEN direction = 'issued' THEN receiver_name ELSE issuer_name END,
			coalesce(nullif(concat_ws('-', nullif(series, ''), nullif(folio, '')), ''), '')
		FROM cfdi_documents
		WHERE space_id = $1
		  AND transaction_id = $2`
	var link CFDILink
	err := tx.QueryRow(ctx, query, spaceID, transactionID).Scan(&link.ID, &link.UUID, &link.Kind, &link.Direction,
		&link.Counterpart, &link.Label)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer el CFDI del movimiento: %w", err)
	}
	return &link, nil
}

// CFDILink es el CFDI ligado a un movimiento, como se muestra en su detalle.
type CFDILink struct {
	ID        string  `json:"id"`
	UUID      string  `json:"uuid"`
	Kind      string  `json:"kind"`
	Direction *string `json:"direction"`
	// Counterpart es el nombre de la otra parte: el receptor si lo emitió el espacio, el emisor si
	// lo recibió.
	Counterpart string `json:"counterpart"`
	// Label es la serie y el folio («A-101»), si los tiene.
	Label string `json:"label"`
}

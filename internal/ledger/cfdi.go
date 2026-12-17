package ledger

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/cfdi"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/files"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// CFDI del espacio (sección 11): la lista con filtros y totales del mes, el detalle con su saldo,
// sus ligas, los pagos de su complemento y los movimientos que podrían ser el suyo, y la descarga
// del XML. La subida está en cfdi_upload.go, las ligas en cfdi_links.go y las acciones (sentido,
// liga, ignorar, crear el movimiento) en cfdi_actions.go. El modelo está en D-076 y D-079.

// SourceCFDI es el origen de un movimiento creado desde un CFDI.
const SourceCFDI = "cfdi"

// Sentidos de un CFDI: lo emitió el espacio (ingreso facturado) o lo recibió (gasto facturado).
// Sin sentido (nil) se pregunta.
const (
	CFDIIssued   = "issued"
	CFDIReceived = "received"
)

// Estados de un CFDI (D-079). Una factura está pendiente sin nada aplicado, pagada en parte con
// algo aplicado y ligada (pagada) cuando lo aplicado cubre su total; un complemento de pago está
// ligado cuando cada pago tiene su movimiento.
const (
	CFDIPending = "pending"
	CFDIPartial = "partial"
	CFDILinked  = "linked"
	CFDIIgnored = "ignored"
)

// Orígenes de una liga: la hizo una persona o la respalda un complemento de pago.
const (
	LinkManual     = "manual"
	LinkComplement = "complement"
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
	// PaymentError dice, en un complemento, por qué sus importes no cuadran: no aplica nada.
	PaymentError *string `json:"payment_error"`
	FileName     string  `json:"file_name"`
	Direction    *string `json:"direction"`
	Status       string  `json:"status"`
	// En una factura: AppliedCents es lo aplicado (sus ligas manuales y los pagos de sus
	// complementos que cuentan), BalanceCents lo que falta por cubrir y OverAppliedCents lo aplicado
	// de más, todo en la moneda de la factura. PaidCents es la parte que viene de complementos.
	AppliedCents     int64 `json:"applied_cents"`
	BalanceCents     int64 `json:"balance_cents"`
	OverAppliedCents int64 `json:"over_applied_cents"`
	PaidCents        int64 `json:"paid_cents"`
	// LinkedTransactions es cuántos movimientos tiene ligados (en un complemento, sus pagos).
	LinkedTransactions int `json:"linked_transactions"`
	// Proposal es, en un CFDI pendiente o pagado en parte con sentido, el movimiento que mejor
	// coincide con lo que falta (mismo importe libre, fecha más cercana dentro de la ventana). Solo
	// en la lista.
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
	// FreeCents es lo que el movimiento todavía no aplica a facturas, en la moneda de su cuenta.
	FreeCents int64 `json:"free_cents"`
	// DaysApart son los días entre el movimiento y la fecha del CFDI (solo en una propuesta).
	DaysApart int `json:"days_apart"`
}

// CFDIPaymentLine es un documento relacionado de un complemento de pago: en el detalle de un pago,
// cada factura que salda; en el de una factura, cada pago que la salda.
type CFDIPaymentLine struct {
	ID                string `json:"id"`
	PaymentDocumentID string `json:"payment_document_id"`
	PaymentUUID       string `json:"payment_uuid"`
	// PaymentStatus es el estado del complemento y PaymentError su error: uno ignorado o con error
	// no cuenta para el saldo de la factura (Counts).
	PaymentStatus string  `json:"payment_status"`
	PaymentError  *string `json:"payment_error"`
	Counts        bool    `json:"counts"`
	// PaymentNumber, PaymentCurrency y PaymentAmountCents son el Pago del complemento al que
	// pertenece: su lugar, su moneda (MonedaP) y su monto (Monto).
	PaymentNumber      int    `json:"payment_number"`
	PaymentDate        string `json:"payment_date"`
	PaymentCurrency    string `json:"payment_currency"`
	PaymentAmountCents int64  `json:"payment_amount_cents"`
	// PaymentExchangeRate es el TipoCambioP del Pago (pesos por unidad de su moneda), si se conoce.
	PaymentExchangeRate *string `json:"payment_exchange_rate"`
	RelatedUUID         string  `json:"related_uuid"`
	// RelatedDocumentID es la factura, si está en el espacio; RelatedLabel, su serie y folio.
	RelatedDocumentID *string `json:"related_document_id"`
	RelatedLabel      string  `json:"related_label"`
	// Currency es la moneda de la factura (MonedaDR); los importes van en ella. Equivalence es la
	// EquivalenciaDR (nil en un pago leído antes de la versión 0.8.0 que no se pudo reconstruir).
	Currency             string  `json:"currency"`
	Equivalence          *string `json:"equivalence"`
	Installment          *int    `json:"installment"`
	PreviousBalanceCents *int64  `json:"previous_balance_cents"`
	PaidCents            int64   `json:"paid_cents"`
	BalanceCents         *int64  `json:"balance_cents"`
	// ExpectedPreviousCents es, en el detalle de una factura, el saldo que Konto calcula antes de
	// este pago con los pagos anteriores de complementos que cuentan. Si no es PreviousBalanceCents,
	// el detalle lo avisa: puede faltar un complemento.
	ExpectedPreviousCents *int64 `json:"expected_previous_cents"`
	// TransactionID es el movimiento con que se ligó el pago, si lo hay.
	TransactionID *string `json:"transaction_id"`
}

// CFDIPaymentGroup es un Pago de un complemento: su fecha, su moneda, su monto, el movimiento con
// que se ligó y, si falta ligarlo, los movimientos que podrían ser el suyo.
type CFDIPaymentGroup struct {
	Number      int    `json:"number"`
	Date        string `json:"date"`
	Currency    string `json:"currency"`
	AmountCents int64  `json:"amount_cents"`
	// ExchangeRate es el TipoCambioP a pesos, si se conoce.
	ExchangeRate *string `json:"exchange_rate"`
	// Linkable dice si el pago se puede ligar con un movimiento: el complemento cuenta, tiene sentido
	// y cada documento con algo pagado trae su equivalencia.
	Linkable    bool              `json:"linkable"`
	Transaction *CFDITransaction  `json:"transaction"`
	Candidates  []CFDITransaction `json:"candidates"`
}

// CFDILinkView es una liga entre una factura y un movimiento, como se muestra en el detalle de los
// dos.
type CFDILinkView struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	// DocumentID es la factura (nil si es la de un complemento y todavía no está en Konto);
	// DocumentUUID, su UUID (el del documento relacionado si falta), y DocumentLabel su serie y folio.
	DocumentID       *string `json:"document_id"`
	DocumentUUID     string  `json:"document_uuid"`
	DocumentLabel    string  `json:"document_label"`
	DocumentCurrency string  `json:"document_currency"`
	// Counterpart es la otra parte de la factura: el receptor si la emitió el espacio, el emisor si
	// la recibió.
	Counterpart string          `json:"counterpart"`
	Transaction CFDITransaction `json:"transaction"`
	// AppliedCents es lo aplicado a la factura, en su moneda; TransactionCents lo que toma del
	// movimiento, en la moneda de su cuenta; Equivalence, AppliedCents entre TransactionCents.
	AppliedCents     int64  `json:"applied_cents"`
	TransactionCents int64  `json:"transaction_cents"`
	Equivalence      string `json:"equivalence"`
	// En una liga de complemento: el complemento que la respalda y el número de su pago.
	PaymentDocumentID *string `json:"payment_document_id"`
	PaymentUUID       *string `json:"payment_uuid"`
	PaymentNumber     *int    `json:"payment_number"`
}

// CFDIDetail es un CFDI con sus ligas, sus pagos y, si le falta, los movimientos que podrían ser el
// suyo.
type CFDIDetail struct {
	CFDIDocument
	Links    []CFDILinkView    `json:"links"`
	Payments []CFDIPaymentLine `json:"payments"`
	// PaymentGroups son, en un complemento, sus pagos con su movimiento.
	PaymentGroups []CFDIPaymentGroup `json:"payment_groups"`
	// Candidates son, en una factura con saldo, los movimientos con ese importe libre cerca de su
	// fecha.
	Candidates []CFDITransaction `json:"candidates"`
	// ExpectedType es el tipo del movimiento que le corresponde (ingreso, gasto o devolución);
	// vacío si no tiene sentido.
	ExpectedType string `json:"expected_type"`
	// Warnings son los avisos del CFDI: un saldo anterior que no cuadra o algo aplicado de más.
	Warnings []string `json:"warnings"`
	// Notices son los avisos de la acción que se acaba de hacer (por ejemplo, la diferencia de un
	// tipo de cambio al ligar un pago en otra moneda). Solo en la respuesta de esa acción.
	Notices []string `json:"notices,omitempty"`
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

// CFDITotals son las sumas de un sentido en un mes. Pending cuenta las facturas pendientes y las
// pagadas en parte; BalanceCents es lo que les falta, en pesos.
type CFDITotals struct {
	Count         int   `json:"count"`
	Pending       int   `json:"pending"`
	SubtotalCents int64 `json:"subtotal_cents"`
	DiscountCents int64 `json:"discount_cents"`
	TaxesCents    int64 `json:"taxes_cents"`
	WithheldCents int64 `json:"withheld_cents"`
	TotalCents    int64 `json:"total_cents"`
	BalanceCents  int64 `json:"balance_cents"`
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
			d.payment_error,
			d.file_name,
			d.direction,
			d.status,
			d.created_at,
			CASE WHEN d.kind = 'P' THEN 0 ELSE konto_cfdi_applied(d.id) END,
			coalesce(paid.cents, 0)::bigint,
			coalesce(linked.movements, 0)::int`

// cfdiFrom son las tablas de cfdiColumns: el CFDI, lo pagado según sus complementos que cuentan
// (como konto_cfdi_applied) y cuántos movimientos tiene ligados (los de sus pagos, en un
// complemento).
const cfdiFrom = `
		FROM cfdi_documents d
		LEFT JOIN LATERAL (
			SELECT sum(p.paid_cents) AS cents
			FROM cfdi_payments p
			JOIN cfdi_documents payment
				ON payment.id = p.payment_document_id
			WHERE p.related_document_id = d.id
			  AND payment.status <> 'ignored'
			  AND payment.payment_error IS NULL
		) paid ON true
		LEFT JOIN LATERAL (
			SELECT count(DISTINCT l.transaction_id) AS movements
			FROM cfdi_links l
			WHERE (d.kind <> 'P' AND l.document_id = d.id)
			   OR (d.kind = 'P' AND l.payment_line_id IN (
					SELECT p.id
					FROM cfdi_payments p
					WHERE p.payment_document_id = d.id
			   ))
		) linked ON true`

// scanCFDI lee una fila de cfdiColumns, y las columnas que siguen en extra.
func scanCFDI(row pgx.Row, extra ...any) (CFDIDocument, error) {
	var item CFDIDocument
	targets := []any{
		&item.ID, &item.UUID, &item.Version, &item.Kind, &item.Series, &item.Folio,
		&item.IssuerRFC, &item.IssuerName, &item.ReceiverRFC, &item.ReceiverName,
		&item.IssueDate, &item.Currency, &item.ExchangeRate,
		&item.SubtotalCents, &item.DiscountCents, &item.TaxesCents, &item.WithheldCents, &item.TotalCents, &item.TotalBaseCents,
		&item.PaymentMethod, &item.PaymentForm, &item.PaymentDate, &item.PaymentCurrency, &item.PaymentAmountCents,
		&item.PaymentError, &item.FileName, &item.Direction, &item.Status, &item.CreatedAt,
		&item.AppliedCents, &item.PaidCents, &item.LinkedTransactions,
	}
	if err := row.Scan(append(targets, extra...)...); err != nil {
		return CFDIDocument{}, err
	}
	item.ExchangeRate = trimRate(item.ExchangeRate)
	if item.Kind != cfdi.KindPayment {
		item.BalanceCents = max(item.TotalCents-item.AppliedCents, 0)
		item.OverAppliedCents = max(item.AppliedCents-item.TotalCents, 0)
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
	case "", CFDIPending, CFDIPartial, CFDILinked, CFDIIgnored:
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
			SELECT` + cfdiColumns + cfdiFrom + `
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
			return scanCFDI(row)
		})
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo leer un CFDI: %w", err)
		}
		if len(items) > limit {
			items = items[:limit]
			last := items[len(items)-1]
			page.NextCursor = encodeCFDICursor(last.IssueDate, last.ID)
		}
		for index := range items {
			if items[index].Proposal, err = cfdiProposal(ctx, tx, access.Space.ID, items[index]); err != nil {
				return err
			}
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

// cfdiProposal busca el movimiento que mejor coincide con lo que le falta a un CFDI de la lista: el
// saldo de una factura o el primer pago sin ligar de un complemento. Nil si no hay o si el CFDI no
// lo necesita.
func cfdiProposal(ctx context.Context, tx pgx.Tx, spaceID string, item CFDIDocument) (*CFDITransaction, error) {
	if item.Direction == nil || (item.Status != CFDIPending && item.Status != CFDIPartial) {
		return nil, nil
	}
	var target cfdiTarget
	if item.Kind == cfdi.KindPayment {
		groups, err := cfdiPaymentGroupsOf(ctx, tx, item)
		if err != nil {
			return nil, err
		}
		found := false
		for _, group := range groups {
			if group.Linkable && group.Transaction == nil {
				target, found = paymentTarget(item, group), true
				break
			}
		}
		if !found {
			return nil, nil
		}
	} else {
		target = invoiceTarget(item)
	}
	candidates, err := movementCandidates(ctx, tx, spaceID, target, 1)
	if err != nil || len(candidates) == 0 {
		return nil, err
	}
	return &candidates[0], nil
}

// cfdiMonthTotals suma los CFDI de un mes por sentido (ver CFDIMonthTotals). Cada importe se pasa a
// pesos y se redondea por CFDI antes de sumar. Lo que falta por cubrir solo cuenta en las facturas
// de ingreso o gasto (I).
func cfdiMonthTotals(ctx context.Context, tx pgx.Tx, spaceID string, month string, from any, to any) (CFDIMonthTotals, error) {
	totals := CFDIMonthTotals{Month: month}
	const query = `
		SELECT
			coalesce(d.direction, 'unknown'),
			count(*) FILTER (WHERE d.kind <> 'P'),
			count(*) FILTER (WHERE d.kind <> 'P' AND d.status IN ('pending', 'partial')),
			coalesce(sum(s.sign * round(d.subtotal_cents * d.exchange_rate)), 0)::bigint,
			coalesce(sum(s.sign * round(d.discount_cents * d.exchange_rate)), 0)::bigint,
			coalesce(sum(s.sign * round(d.taxes_cents * d.exchange_rate)), 0)::bigint,
			coalesce(sum(s.sign * round(d.withheld_cents * d.exchange_rate)), 0)::bigint,
			coalesce(sum(s.sign * round(d.total_cents * d.exchange_rate)), 0)::bigint,
			coalesce(sum(round(greatest(d.total_cents - konto_cfdi_applied(d.id), 0) * d.exchange_rate))
				FILTER (WHERE d.kind = 'I'), 0)::bigint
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
			&sums.TaxesCents, &sums.WithheldCents, &sums.TotalCents, &sums.BalanceCents); err != nil {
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

// CFDI devuelve un CFDI del espacio con sus ligas, sus pagos y, si le falta algo, los movimientos
// que podrían ser el suyo.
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
	detail := CFDIDetail{
		CFDIDocument:  item,
		Links:         []CFDILinkView{},
		Payments:      []CFDIPaymentLine{},
		PaymentGroups: []CFDIPaymentGroup{},
		Candidates:    []CFDITransaction{},
		Warnings:      []string{},
	}
	detail.ExpectedType = expectedCFDIType(item)
	if detail.Payments, err = cfdiPaymentLines(ctx, tx, item); err != nil {
		return CFDIDetail{}, err
	}
	if item.Kind == cfdi.KindPayment {
		if detail.Links, err = cfdiLinks(ctx, tx, spaceID, linksOfComplement, item.ID); err != nil {
			return CFDIDetail{}, err
		}
		if detail.PaymentGroups, err = cfdiPaymentGroups(ctx, tx, spaceID, item, detail.Payments); err != nil {
			return CFDIDetail{}, err
		}
		return detail, nil
	}
	if detail.Links, err = cfdiLinks(ctx, tx, spaceID, linksOfInvoice, item.ID); err != nil {
		return CFDIDetail{}, err
	}
	detail.Warnings = invoiceWarnings(item, detail.Payments)
	if item.Status != CFDIIgnored && item.Direction != nil && item.BalanceCents > 0 {
		if detail.Candidates, err = movementCandidates(ctx, tx, spaceID, invoiceTarget(item), maxCFDICandidates); err != nil {
			return CFDIDetail{}, err
		}
	}
	return detail, nil
}

// invoiceWarnings arma los avisos de una factura: cada pago cuyo saldo anterior no es el que
// calcula Konto (puede faltar un complemento anterior) y lo aplicado de más (por ejemplo, una liga
// manual y un complemento del mismo pago).
func invoiceWarnings(item CFDIDocument, lines []CFDIPaymentLine) []string {
	warnings := []string{}
	for _, line := range lines {
		if line.ExpectedPreviousCents == nil || line.PreviousBalanceCents == nil || *line.ExpectedPreviousCents == *line.PreviousBalanceCents {
			continue
		}
		installment := ""
		if line.Installment != nil {
			installment = fmt.Sprintf(" (parcialidad %d)", *line.Installment)
		}
		warnings = append(warnings, fmt.Sprintf(
			"El complemento %s%s dice que el saldo anterior era %s %s, pero en Konto era %s %s: puede faltar un complemento anterior.",
			shortUUID(line.PaymentUUID), installment, centsText(*line.PreviousBalanceCents), line.Currency,
			centsText(*line.ExpectedPreviousCents), line.Currency))
	}
	if item.OverAppliedCents > 0 {
		warnings = append(warnings, fmt.Sprintf(
			"Lo aplicado pasa del total de la factura por %s %s: revisa si una liga manual y un complemento son el mismo pago.",
			centsText(item.OverAppliedCents), item.Currency))
	}
	return warnings
}

// shortUUID es el principio de un UUID, para los mensajes («CFD10000…»).
func shortUUID(uuid string) string {
	if len(uuid) <= 8 {
		return uuid
	}
	return uuid[:8] + "…"
}

// centsText escribe unos centavos con separador de miles y dos decimales («348,000.00»).
func centsText(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	whole := fmt.Sprintf("%d", cents/100)
	var grouped strings.Builder
	for index, digit := range whole {
		if index > 0 && (len(whole)-index)%3 == 0 {
			grouped.WriteByte(',')
		}
		grouped.WriteRune(digit)
	}
	return fmt.Sprintf("%s%s.%02d", sign, grouped.String(), cents%100)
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

// cfdiTarget es lo que se busca en los movimientos para un CFDI: la dirección del dinero, la moneda,
// el importe libre y la fecha cerca de la cual buscar. DocumentID es la factura (vacío en un
// pago), para no proponer un movimiento que ya está ligado a ella.
type cfdiTarget struct {
	DocumentID  string
	Direction   string
	Currency    string
	AmountCents int64
	Date        string
}

// invoiceTarget es lo que se busca para una factura: lo que le falta, en su moneda, cerca de su
// fecha.
func invoiceTarget(item CFDIDocument) cfdiTarget {
	return cfdiTarget{
		DocumentID:  item.ID,
		Direction:   directionOf(expectedCFDIType(item)),
		Currency:    item.Currency,
		AmountCents: item.BalanceCents,
		Date:        item.IssueDate,
	}
}

// paymentTarget es lo que se busca para un pago de un complemento: su monto en su moneda, cerca
// de su fecha.
func paymentTarget(item CFDIDocument, group CFDIPaymentGroup) cfdiTarget {
	return cfdiTarget{
		Direction:   directionOf(expectedCFDIType(item)),
		Currency:    group.Currency,
		AmountCents: group.AmountCents,
		Date:        group.Date,
	}
}

// movementCandidates devuelve hasta limit movimientos que podrían ser el de un CFDI (sección 11):
// vivos, gasto, ingreso o devolución, en la dirección que le toca, a CFDIMatchDays días o menos y
// con lo que falta como importe libre (lo que el movimiento todavía no aplica a facturas, en la
// moneda de la cuenta) o, sin ligas, como importe original. Los más cercanos en fecha primero.
func movementCandidates(ctx context.Context, tx pgx.Tx, spaceID string, target cfdiTarget, limit int) ([]CFDITransaction, error) {
	if target.AmountCents <= 0 || target.Date == "" {
		return []CFDITransaction{}, nil
	}
	const query = `
		SELECT
			c.id,
			to_char(c.date, 'YYYY-MM-DD'),
			c.description,
			c.direction,
			c.type,
			c.amount_cents,
			ca.name,
			ca.currency,
			c.amount_cents - used.taken,
			abs(c.date - $5::date)
		FROM transactions c
		JOIN accounts ca
			ON ca.id = c.account_id
		CROSS JOIN LATERAL (
			SELECT coalesce(sum(l.transaction_cents), 0)::bigint AS taken
			FROM cfdi_links l
			WHERE l.transaction_id = c.id
		) used
		WHERE c.space_id = $1
		  AND c.deleted_at IS NULL
		  AND c.type IN ('income', 'expense', 'refund')
		  AND c.direction = $2
		  AND c.date BETWEEN $5::date - $6::int AND $5::date + $6::int
		  AND c.amount_cents > used.taken
		  AND (
				(ca.currency = $3 AND c.amount_cents - used.taken = $4)
				OR (c.original_currency = $3 AND c.original_amount_cents = $4 AND used.taken = 0)
		  )
		  AND NOT EXISTS (
				SELECT 1
				FROM cfdi_links other
				WHERE other.transaction_id = c.id
				  AND other.document_id = $7::uuid
		  )
		ORDER BY
			abs(c.date - $5::date),
			c.date DESC,
			c.id
		LIMIT $8`
	rows, err := tx.Query(ctx, query, spaceID, target.Direction, target.Currency, target.AmountCents, target.Date,
		CFDIMatchDays, nullable(target.DocumentID), limit)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron buscar los movimientos del CFDI: %w", err)
	}
	candidates, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CFDITransaction, error) {
		var item CFDITransaction
		err := row.Scan(&item.ID, &item.Date, &item.Description, &item.Direction, &item.Type, &item.AmountCents,
			&item.AccountName, &item.AccountCurrency, &item.FreeCents, &item.DaysApart)
		return item, err
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer un movimiento propuesto: %w", err)
	}
	return candidates, nil
}

// cfdiPaymentLines lee los documentos relacionados que tocan a un CFDI: los que paga, si es un
// complemento de pago, o los pagos que lo saldan, si es una factura. En una factura, cada pago que
// cuenta lleva el saldo que Konto esperaba antes de él.
func cfdiPaymentLines(ctx context.Context, tx pgx.Tx, item CFDIDocument) ([]CFDIPaymentLine, error) {
	condition := `p.related_document_id = $1`
	if item.Kind == cfdi.KindPayment {
		condition = `p.payment_document_id = $1`
	}
	query := `
		SELECT
			p.id,
			p.payment_document_id,
			payment.uuid,
			payment.status,
			payment.payment_error,
			p.payment_number,
			to_char(p.payment_date, 'YYYY-MM-DD'),
			p.payment_currency,
			p.payment_amount_cents,
			trim_scale(p.payment_exchange_rate)::text,
			p.related_uuid,
			p.related_document_id,
			coalesce(nullif(concat_ws('-', nullif(invoice.series, ''), nullif(invoice.folio, '')), ''), ''),
			p.currency,
			trim_scale(p.equivalence)::text,
			p.installment,
			p.previous_balance_cents,
			p.paid_cents,
			p.balance_cents,
			link.transaction_id
		FROM cfdi_payments p
		JOIN cfdi_documents payment
			ON payment.id = p.payment_document_id
		LEFT JOIN cfdi_documents invoice
			ON invoice.id = p.related_document_id
		LEFT JOIN cfdi_links link
			ON link.payment_line_id = p.id
		WHERE ` + condition + `
		ORDER BY
			p.payment_date,
			p.installment NULLS LAST,
			payment.uuid,
			p.position`
	rows, err := tx.Query(ctx, query, item.ID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los pagos del CFDI: %w", err)
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CFDIPaymentLine, error) {
		var line CFDIPaymentLine
		err := row.Scan(&line.ID, &line.PaymentDocumentID, &line.PaymentUUID, &line.PaymentStatus, &line.PaymentError,
			&line.PaymentNumber, &line.PaymentDate, &line.PaymentCurrency, &line.PaymentAmountCents,
			&line.PaymentExchangeRate, &line.RelatedUUID, &line.RelatedDocumentID, &line.RelatedLabel, &line.Currency, &line.Equivalence,
			&line.Installment, &line.PreviousBalanceCents, &line.PaidCents, &line.BalanceCents, &line.TransactionID)
		line.Counts = line.PaymentStatus != CFDIIgnored && line.PaymentError == nil
		return line, err
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer un pago del CFDI: %w", err)
	}
	if item.Kind != cfdi.KindPayment {
		running := item.TotalCents
		for index := range lines {
			if !lines[index].Counts {
				continue
			}
			expected := running
			lines[index].ExpectedPreviousCents = &expected
			running -= lines[index].PaidCents
		}
	}
	return lines, nil
}

// cfdiPaymentGroupsOf lee los pagos de un complemento agrupados, sin buscar movimientos.
func cfdiPaymentGroupsOf(ctx context.Context, tx pgx.Tx, item CFDIDocument) ([]CFDIPaymentGroup, error) {
	lines, err := cfdiPaymentLines(ctx, tx, item)
	if err != nil {
		return nil, err
	}
	return groupPayments(item, lines), nil
}

// cfdiPaymentGroups agrupa los pagos de un complemento con su movimiento y, si el pago se puede
// ligar y no lo está, los movimientos que podrían ser el suyo.
func cfdiPaymentGroups(ctx context.Context, tx pgx.Tx, spaceID string, item CFDIDocument, lines []CFDIPaymentLine) ([]CFDIPaymentGroup, error) {
	groups := groupPayments(item, lines)
	links, err := cfdiLinks(ctx, tx, spaceID, linksOfComplement, item.ID)
	if err != nil {
		return nil, err
	}
	for index := range groups {
		group := &groups[index]
		for _, link := range links {
			if link.PaymentNumber != nil && *link.PaymentNumber == group.Number {
				movement := link.Transaction
				group.Transaction = &movement
				break
			}
		}
		if group.Linkable && group.Transaction == nil {
			if group.Candidates, err = movementCandidates(ctx, tx, spaceID, paymentTarget(item, *group), maxCFDICandidates); err != nil {
				return nil, err
			}
		}
	}
	return groups, nil
}

// groupPayments junta los documentos relacionados de un complemento por su pago, en orden.
func groupPayments(item CFDIDocument, lines []CFDIPaymentLine) []CFDIPaymentGroup {
	groups := []CFDIPaymentGroup{}
	usable := item.Status != CFDIIgnored && item.PaymentError == nil && item.Direction != nil
	for _, line := range lines {
		position := -1
		for index, group := range groups {
			if group.Number == line.PaymentNumber {
				position = index
			}
		}
		if position < 0 {
			groups = append(groups, CFDIPaymentGroup{
				Number:       line.PaymentNumber,
				Date:         line.PaymentDate,
				Currency:     line.PaymentCurrency,
				AmountCents:  line.PaymentAmountCents,
				ExchangeRate: line.PaymentExchangeRate,
				Linkable:     usable,
				Candidates:   []CFDITransaction{},
			})
			position = len(groups) - 1
		}
		if line.PaidCents > 0 && line.Equivalence == nil {
			groups[position].Linkable = false
		}
	}
	for index := range groups {
		paid := false
		for _, line := range lines {
			if line.PaymentNumber == groups[index].Number && line.PaidCents > 0 {
				paid = true
			}
		}
		groups[index].Linkable = groups[index].Linkable && paid
	}
	return groups
}

// expectedCFDIType es el tipo del movimiento que le corresponde a un CFDI: ingreso lo que entra
// (lo emitido), devolución una nota de crédito recibida y gasto lo demás. Vacío si no tiene
// sentido.
func expectedCFDIType(item CFDIDocument) string {
	switch {
	case item.Direction == nil:
		return ""
	case *item.Direction == CFDIIssued && item.Kind != cfdi.KindEgress:
		return TypeIncome
	case *item.Direction == CFDIReceived && item.Kind == cfdi.KindEgress:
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

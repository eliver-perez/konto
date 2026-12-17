package ledger

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Reparto de un movimiento entre varias facturas (paso 3 del prompt de la etapa 8, D-079): desde
// el movimiento se eligen las facturas que paga y Konto propone cuánto va a cada una, primero las
// más viejas, hasta lo que tenga libre el movimiento. Quien liga corrige el reparto y lo guarda de
// una vez: las ligas manuales del movimiento quedan como dice la lista. Lo que no se reparte sigue
// como importe del movimiento sin factura. Las ligas de complementos de pago no se tocan aquí.

// maxAllocationInvoices es cuántas facturas lleva como máximo un reparto y cuántas se ofrecen.
const maxAllocationInvoices = 50

// maxAllocationSearch es el largo máximo del texto con que se buscan facturas para el reparto.
const maxAllocationSearch = 100

// CFDIAllocationInvoice es una factura en el reparto de un movimiento: elegida (va en el reparto)
// o solo ofrecida.
type CFDIAllocationInvoice struct {
	Document    CFDIDocument `json:"document"`
	Label       string       `json:"label"`
	Counterpart string       `json:"counterpart"`
	Selected    bool         `json:"selected"`
	// AvailableCents es lo más que se le puede aplicar desde este movimiento: lo que le falta, más
	// lo que ya le aplica este movimiento.
	AvailableCents int64 `json:"available_cents"`
	// AppliedCents (moneda de la factura) y TransactionCents (moneda de la cuenta) son la parte del
	// reparto: la liga que ya existe o la propuesta. Cero en una factura no elegida.
	AppliedCents     int64 `json:"applied_cents"`
	TransactionCents int64 `json:"transaction_cents"`
	// Rate son las unidades de la factura que vale una de la cuenta, con diez decimales, para que
	// la pantalla convierta al corregir. Nil si Konto no la sabe: entonces se escriben los dos
	// importes.
	Rate *string `json:"rate"`
}

// CFDIAllocation es el reparto de un movimiento entre facturas.
type CFDIAllocation struct {
	Transaction CFDITransaction `json:"transaction"`
	// ComplementLinks son las ligas que vienen de complementos de pago: se ven pero no se reparten
	// aquí. ComplementCents es lo que toman del movimiento.
	ComplementLinks []CFDILinkView `json:"complement_links"`
	ComplementCents int64          `json:"complement_cents"`
	// RoomCents es lo que el movimiento puede repartir a mano: su importe menos lo de complementos.
	RoomCents int64                   `json:"room_cents"`
	Invoices  []CFDIAllocationInvoice `json:"invoices"`
	// AssignedCents y UnassignedCents son lo que el movimiento aplica a facturas (complementos y
	// reparto) y lo que le queda sin factura, en la moneda de su cuenta.
	AssignedCents   int64 `json:"assigned_cents"`
	UnassignedCents int64 `json:"unassigned_cents"`
}

// CFDIAllocationFilter dice qué reparto se pide. Sin Choose, el que el movimiento tiene guardado;
// con Choose, la propuesta de Konto para las facturas de Documents. Search filtra las facturas que
// se ofrecen por folio, UUID, RFC o nombre.
type CFDIAllocationFilter struct {
	Choose    bool
	Documents []string
	Search    string
}

// CFDIAllocationLink es una parte del reparto que se guarda: la factura y los dos importes.
type CFDIAllocationLink struct {
	DocumentID       string
	AppliedCents     *int64
	TransactionCents *int64
}

// CFDIAllocation devuelve el reparto de un movimiento entre facturas: el guardado o la propuesta
// para unas facturas elegidas, y las facturas con saldo que se le pueden agregar. Lo piden quienes
// capturan, porque es el paso previo a ligar.
func (service *Service) CFDIAllocation(ctx context.Context, caller platform.Caller, spaceID string, transactionID string, filter CFDIAllocationFilter) (CFDIAllocation, error) {
	var allocation CFDIAllocation
	need := spaces.Need{Action: spaces.ActionCapture}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		item, err := allocationMovement(ctx, tx, access.Space.ID, transactionID)
		if err != nil {
			return err
		}
		allocation, err = cfdiAllocation(ctx, tx, access.Space.ID, item, filter)
		return err
	})
	return allocation, err
}

// SetCFDIAllocation guarda el reparto de un movimiento: sus ligas manuales quedan como dice la
// lista (se agregan, se corrigen y se sueltan las que faltan). Revisa cada factura y que el
// reparto no pase del saldo de ninguna ni de lo que el movimiento puede repartir. Devuelve el
// reparto como quedó.
func (service *Service) SetCFDIAllocation(ctx context.Context, caller platform.Caller, spaceID string, transactionID string, links []CFDIAllocationLink) (CFDIAllocation, error) {
	var allocation CFDIAllocation
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		if err := lockSpaceCFDI(ctx, tx, access.Space.ID); err != nil {
			return err
		}
		item, err := allocationMovement(ctx, tx, access.Space.ID, transactionID)
		if err != nil {
			return err
		}
		if err := saveAllocation(ctx, tx, access, item, links); err != nil {
			return err
		}
		allocation, err = cfdiAllocation(ctx, tx, access.Space.ID, item, CFDIAllocationFilter{})
		return err
	})
	return allocation, err
}

// allocationMovement lee el movimiento de un reparto: vivo y que se pueda ligar con facturas.
func allocationMovement(ctx context.Context, tx pgx.Tx, spaceID string, transactionID string) (Transaction, error) {
	item, err := findTransaction(ctx, tx, spaceID, transactionID, false)
	switch {
	case err != nil:
		return Transaction{}, err
	case item.DeletedAt != nil:
		return Transaction{}, &platform.ConflictError{Message: "El movimiento está borrado: no se liga con facturas."}
	case !identifiable(item):
		return Transaction{}, &platform.ConflictError{Message: "Con facturas se liga un gasto, un ingreso o una devolución."}
	}
	return item, nil
}

// allocationState son las ligas que un movimiento ya tiene, separadas por origen.
type allocationState struct {
	complement     []CFDILinkView
	complementTook int64
	manual         map[string]CFDILinkView
	manualOrder    []string
}

// readAllocationState lee las ligas de un movimiento y las separa: las de complementos (fijas) y
// las manuales, por factura.
func readAllocationState(ctx context.Context, tx pgx.Tx, spaceID string, item Transaction) (allocationState, error) {
	links, err := cfdiLinks(ctx, tx, spaceID, linksOfTransaction, item.ID)
	if err != nil {
		return allocationState{}, err
	}
	state := allocationState{complement: []CFDILinkView{}, manual: map[string]CFDILinkView{}}
	for _, link := range links {
		if link.Source == LinkComplement || link.DocumentID == nil {
			state.complement = append(state.complement, link)
			state.complementTook += link.TransactionCents
			continue
		}
		state.manual[*link.DocumentID] = link
		state.manualOrder = append(state.manualOrder, *link.DocumentID)
	}
	return state, nil
}

// cfdiAllocation arma el reparto de un movimiento dentro de una transacción.
func cfdiAllocation(ctx context.Context, tx pgx.Tx, spaceID string, item Transaction, filter CFDIAllocationFilter) (CFDIAllocation, error) {
	state, err := readAllocationState(ctx, tx, spaceID, item)
	if err != nil {
		return CFDIAllocation{}, err
	}
	selected := state.manualOrder
	if filter.Choose {
		if selected, err = allocationDocuments(filter.Documents); err != nil {
			return CFDIAllocation{}, err
		}
	}
	chosen, err := allocationInvoices(ctx, tx, spaceID, item, selected, "", 0)
	if err != nil {
		return CFDIAllocation{}, err
	}
	if filter.Choose && len(chosen) != len(selected) {
		problems := newProblems()
		problems.add("documents", "Alguna factura no va con este movimiento: debe ser del espacio, del mismo sentido y no estar ignorada.")
		return CFDIAllocation{}, problems.err()
	}
	offered, err := allocationInvoices(ctx, tx, spaceID, item, selected, filter.Search, maxAllocationInvoices)
	if err != nil {
		return CFDIAllocation{}, err
	}

	room := max(item.AmountCents-state.complementTook, 0)
	remaining := room
	allocation := CFDIAllocation{
		Transaction:     allocationTransaction(item, state),
		ComplementLinks: state.complement,
		ComplementCents: state.complementTook,
		RoomCents:       room,
		Invoices:        make([]CFDIAllocationInvoice, 0, len(chosen)+len(offered)),
	}
	for _, document := range chosen {
		entry := allocationEntry(document, item, state)
		entry.Selected = true
		existing, linked := state.manual[document.ID]
		switch {
		case !filter.Choose && linked:
			entry.AppliedCents, entry.TransactionCents = existing.AppliedCents, existing.TransactionCents
		case remaining > 0 && entry.AvailableCents > 0 && entry.Rate != nil:
			amounts := proposeAmounts(nil, nil, entry.AvailableCents, remaining, linkRate(document, item), "", newProblems())
			entry.AppliedCents, entry.TransactionCents = amounts.Applied, amounts.Taken
		}
		remaining -= entry.TransactionCents
		allocation.AssignedCents += entry.TransactionCents
		allocation.Invoices = append(allocation.Invoices, entry)
	}
	for _, document := range offered {
		allocation.Invoices = append(allocation.Invoices, allocationEntry(document, item, state))
	}
	allocation.AssignedCents += state.complementTook
	allocation.UnassignedCents = max(item.AmountCents-allocation.AssignedCents, 0)
	return allocation, nil
}

// allocationDocuments revisa la lista de facturas elegidas: identificadores válidos, sin repetir y
// no más de maxAllocationInvoices.
func allocationDocuments(documents []string) ([]string, error) {
	problems := newProblems()
	selected := []string{}
	for _, id := range documents {
		id = strings.TrimSpace(id)
		switch {
		case id == "":
			continue
		case !db.IsUUID(id):
			problems.add("documents", "Elige facturas del espacio.")
		case !slices.Contains(selected, id):
			selected = append(selected, id)
		}
	}
	if len(selected) > maxAllocationInvoices {
		problems.add("documents", fmt.Sprintf("Un movimiento se reparte entre %d facturas como máximo.", maxAllocationInvoices))
	}
	return selected, problems.err()
}

// allocationTransaction resume el movimiento del reparto; su importe libre es el que queda después
// de las ligas guardadas.
func allocationTransaction(item Transaction, state allocationState) CFDITransaction {
	taken := state.complementTook
	for _, link := range state.manual {
		taken += link.TransactionCents
	}
	return CFDITransaction{
		ID:              item.ID,
		Date:            item.Date,
		Description:     item.Description,
		Direction:       item.Direction,
		Type:            item.Type,
		AmountCents:     item.AmountCents,
		AccountName:     item.AccountName,
		AccountCurrency: item.AccountCurrency,
		FreeCents:       max(item.AmountCents-taken, 0),
	}
}

// allocationEntry arma una factura del reparto sin importes: lo más que admite desde el movimiento
// y la equivalencia que Konto propone.
func allocationEntry(document CFDIDocument, item Transaction, state allocationState) CFDIAllocationInvoice {
	already := int64(0)
	if existing, linked := state.manual[document.ID]; linked {
		already = existing.AppliedCents
	}
	entry := CFDIAllocationInvoice{
		Document:       document,
		Label:          cfdiLabel(document),
		Counterpart:    cfdiCounterpart(document),
		AvailableCents: max(document.TotalCents-(document.AppliedCents-already), 0),
	}
	if rate := linkRate(document, item); rate != nil {
		text := rate.FloatString(10)
		entry.Rate = &text
	}
	return entry
}

// cfdiLabel es como se nombra una factura en pantalla: serie y folio o, si no tiene, el inicio
// de su UUID.
func cfdiLabel(document CFDIDocument) string {
	label := strings.Trim(document.Series+"-"+document.Folio, "-")
	if label == "" {
		return shortUUID(document.UUID)
	}
	return label
}

// cfdiCounterpart es la otra parte de una factura: a quién se emitió o quién la emitió.
func cfdiCounterpart(document CFDIDocument) string {
	if document.Direction != nil && *document.Direction == CFDIIssued {
		return document.ReceiverName
	}
	return document.IssuerName
}

// allocationInvoices lee facturas para el reparto de un movimiento: con limit cero, las de ids
// que sirvan (en orden de fecha, las más viejas primero); con limit, las que tienen algo por
// aplicar y no están en ids, cerca de la fecha del movimiento y con el texto buscado (las más
// recientes primero). Sirven las facturas de ingreso o egreso del espacio, con sentido, no
// ignoradas y que le tocan al tipo del movimiento.
func allocationInvoices(ctx context.Context, tx pgx.Tx, spaceID string, item Transaction, ids []string, search string, limit int) ([]CFDIDocument, error) {
	if limit == 0 && len(ids) == 0 {
		return []CFDIDocument{}, nil
	}
	if ids == nil {
		// Una lista nula llega a la base como NULL y «NOT (id = ANY (NULL))» no deja pasar nada.
		ids = []string{}
	}
	query := `
		SELECT` + cfdiColumns + cfdiFrom + `
		WHERE d.space_id = $1
		  AND d.kind IN ('I', 'E')
		  AND d.status <> 'ignored'
		  AND CASE $2::text
				WHEN 'income' THEN d.direction = 'issued' AND d.kind = 'I'
				WHEN 'refund' THEN d.direction = 'received' AND d.kind = 'E'
				ELSE (d.direction = 'received' AND d.kind = 'I') OR (d.direction = 'issued' AND d.kind = 'E')
			END`
	arguments := []any{spaceID, item.Type, ids}
	if limit == 0 {
		query += `
		  AND d.id = ANY ($3::uuid[])
		ORDER BY
			d.issue_date,
			d.id`
	} else {
		query += `
		  AND NOT (d.id = ANY ($3::uuid[]))
		  AND d.issue_date <= $4::date + $5::int
		  AND (
				konto_cfdi_applied(d.id) < d.total_cents
				OR EXISTS (
					SELECT 1
					FROM cfdi_links mine
					WHERE mine.document_id = d.id
					  AND mine.transaction_id = $6
					  AND mine.source = 'manual'
				)
		  )
		  AND (
				$7::text = ''
				OR d.uuid ILIKE $7::text || '%'
				OR concat_ws('-', nullif(d.series, ''), nullif(d.folio, '')) ILIKE '%' || $7::text || '%'
				OR d.issuer_rfc ILIKE $7::text || '%'
				OR d.receiver_rfc ILIKE $7::text || '%'
				OR d.issuer_name ILIKE '%' || $7::text || '%'
				OR d.receiver_name ILIKE '%' || $7::text || '%'
		  )
		ORDER BY
			d.issue_date DESC,
			d.id
		LIMIT $8`
		arguments = append(arguments, item.Date, CFDIMatchDays, item.ID, likeText(search), limit)
	}
	rows, err := tx.Query(ctx, query, arguments...)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron buscar las facturas del movimiento: %w", err)
	}
	documents, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CFDIDocument, error) {
		return scanCFDI(row)
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer una factura del movimiento: %w", err)
	}
	return documents, nil
}

// likeText prepara un texto de búsqueda para ILIKE: sin espacios a los lados, con un largo máximo
// y con los comodines escapados, para que «%» o «_» se busquen tal cual.
func likeText(search string) string {
	search = strings.TrimSpace(search)
	if runes := []rune(search); len(runes) > maxAllocationSearch {
		search = string(runes[:maxAllocationSearch])
	}
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(search)
}

// allocationPart es una parte del reparto ya revisada.
type allocationPart struct {
	document CFDIDocument
	existing *manualLink
	amounts  linkAmounts
}

// saveAllocation revisa y guarda el reparto de un movimiento. Los errores de cada parte van a
// links.N.campo; el que el total pase de lo que el movimiento puede repartir, a links.
func saveAllocation(ctx context.Context, tx pgx.Tx, access spaces.Access, item Transaction, links []CFDIAllocationLink) error {
	state, err := readAllocationState(ctx, tx, access.Space.ID, item)
	if err != nil {
		return err
	}
	room := max(item.AmountCents-state.complementTook, 0)
	problems := newProblems()
	if len(links) > maxAllocationInvoices {
		problems.add("links", fmt.Sprintf("Un movimiento se reparte entre %d facturas como máximo.", maxAllocationInvoices))
		return problems.err()
	}
	var (
		parts []allocationPart
		seen  []string
		total int64
	)
	for index, link := range links {
		prefix := fmt.Sprintf("links.%d.", index)
		part, ok, err := allocationPartOf(ctx, tx, access.Space.ID, item, state, link, room, prefix, problems)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if slices.Contains(seen, part.document.ID) {
			problems.add(prefix+"document_id", "Esa factura ya va en el reparto.")
			continue
		}
		seen = append(seen, part.document.ID)
		total += part.amounts.Taken
		parts = append(parts, part)
	}
	if total > room {
		problems.add("links", fmt.Sprintf("El reparto toma %s %s y el movimiento solo tiene %s %s para facturas.",
			centsText(total), item.AccountCurrency, centsText(room), item.AccountCurrency))
	}
	if err := problems.err(); err != nil {
		return err
	}

	removed, err := deleteLinks(ctx, tx, `l.transaction_id = $1 AND l.source = 'manual' AND NOT (l.document_id = ANY ($2::uuid[]))`,
		item.ID, append([]string{}, seen...))
	if err != nil {
		return err
	}
	for _, part := range parts {
		if part.existing != nil && part.existing.Applied == part.amounts.Applied && part.existing.Taken == part.amounts.Taken {
			continue
		}
		if err := saveManualLink(ctx, tx, access, part.document, item, part.existing, part.amounts); err != nil {
			return err
		}
	}
	gone := touchedBy(removed)
	changes, err := refreshCFDI(ctx, tx, append(slices.Clone(seen), gone...))
	if err != nil {
		return err
	}
	for _, id := range gone {
		link := state.manual[id]
		before := map[string]any{
			"transaction_id":    item.ID,
			"applied_cents":     link.AppliedCents,
			"transaction_cents": link.TransactionCents,
		}
		after := map[string]any{"status": statusAfter(changes, id, "")}
		if err := record(ctx, tx, access, audit.ActionCFDIUnlinked, audit.EntityCFDI, id, before, after); err != nil {
			return err
		}
	}
	return recordStatusChanges(ctx, tx, access, changes, gone...)
}

// allocationPartOf revisa una parte del reparto: la factura sirve para el movimiento y los
// importes caben en su saldo y en lo que el movimiento puede repartir. ok es false si hubo un
// problema, que ya quedó anotado.
func allocationPartOf(ctx context.Context, tx pgx.Tx, spaceID string, item Transaction, state allocationState, link CFDIAllocationLink, room int64, prefix string, problems *problems) (allocationPart, bool, error) {
	if !db.IsUUID(link.DocumentID) {
		problems.add(prefix+"document_id", "Elige una factura del espacio.")
		return allocationPart{}, false, nil
	}
	document, err := findCFDI(ctx, tx, spaceID, link.DocumentID, false)
	switch {
	case errors.Is(err, platform.ErrNotFound):
		problems.add(prefix+"document_id", "Elige una factura del espacio.")
		return allocationPart{}, false, nil
	case err != nil:
		return allocationPart{}, false, err
	}
	var conflict *platform.ConflictError
	if err := checkInvoiceLinkable(document); errors.As(err, &conflict) {
		problems.add(prefix+"document_id", conflict.Message)
		return allocationPart{}, false, nil
	}
	if expected := expectedCFDIType(document); expected != item.Type {
		problems.add(prefix+"document_id", fmt.Sprintf("La factura %s va con un %s, no con este movimiento.",
			cfdiLabel(document), cfdiTypeName(expected)))
		return allocationPart{}, false, nil
	}
	if link.AppliedCents == nil || link.TransactionCents == nil {
		problems.add(prefix+"applied_cents", "Escribe cuánto se aplica a la factura y cuánto se toma del movimiento.")
		return allocationPart{}, false, nil
	}
	part := allocationPart{
		document: document,
		amounts:  linkAmounts{Applied: *link.AppliedCents, Taken: *link.TransactionCents},
	}
	available := max(document.TotalCents-document.AppliedCents, 0)
	if existing, linked := state.manual[document.ID]; linked {
		part.existing = &manualLink{ID: existing.ID, Applied: existing.AppliedCents, Taken: existing.TransactionCents}
		available = max(document.TotalCents-(document.AppliedCents-existing.AppliedCents), 0)
	}
	before := len(problems.fields)
	checkAmounts(part.amounts, available, room, document.Currency, item.AccountCurrency, prefix, problems)
	return part, len(problems.fields) == before, nil
}

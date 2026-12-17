package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/merchant"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
	"github.com/eliver-perez/konto/internal/statements"
)

// Ajustes de la confirmación.
const (
	// PDFRetentionDays es cuántos días se conserva el PDF después de confirmar su importación
	// (sección 5.6); luego lo borra el mantenimiento.
	PDFRetentionDays = 30
	// periodWindowDays es cuántos días puede haber entre el corte del estado de cuenta y el del
	// periodo que calcula Konto para darlos por el mismo (el banco a veces corta en día hábil).
	periodWindowDays = 10
	// maxBatchLines es cuántas líneas se cambian como mucho en una acción por lote.
	maxBatchLines = 1000
)

// ImportSummaryInput son los datos del resumen que el usuario corrige en la vista previa
// (sección 10.7). Se mandan todos: vacío o nil borra el dato.
type ImportSummaryInput struct {
	PeriodStart            string
	StatementDate          string
	DueDate                string
	OpeningBalanceCents    *int64
	StatementBalanceCents  *int64
	MinimumPaymentCents    *int64
	NoInterestPaymentCents *int64
	TotalChargesCents      *int64
	TotalCreditsCents      *int64
}

// ImportLineInput son los datos de una línea que el usuario corrige en la vista previa. Se
// mandan todos; CategoryID y PersonID vacíos la dejan sin categoría o sin persona.
type ImportLineInput struct {
	Date        string
	Description string
	AmountCents int64
	Direction   string
	Kind        string
	CategoryID  string
	PersonID    string
	Decision    string
}

// ImportLinesBatch es una acción por lote sobre varias líneas: lo que venga (no nil) se aplica a
// las líneas en que tiene sentido; a las demás no se les cambia nada.
type ImportLinesBatch struct {
	LineIDs    []string
	CategoryID *string
	PersonID   *string
	Decision   *string
}

// BatchResult dice a cuántas líneas se aplicó una acción por lote y a cuántas no aplicaba (por
// ejemplo, una categoría a un pago).
type BatchResult struct {
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
}

// reviewImport abre una importación en revisión para cambiarla: la bloquea y revisa que siga en
// revisión. Lo hacen el Titular y el Editor.
func (service *Service) reviewImport(ctx context.Context, caller platform.Caller, spaceID string, importID string, work func(tx pgx.Tx, access spaces.Access, item StatementImport) error) error {
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	return service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		item, err := findImport(ctx, tx, access.Space.ID, importID, true)
		if err != nil {
			return err
		}
		if item.Status != ImportReview {
			return &platform.ConflictError{Message: "La importación ya no está en revisión."}
		}
		return work(tx, access, item)
	})
}

// UpdateImportSummary corrige los datos del resumen de una importación en revisión.
func (service *Service) UpdateImportSummary(ctx context.Context, caller platform.Caller, spaceID string, importID string, input ImportSummaryInput) (StatementImport, error) {
	var updated StatementImport
	err := service.reviewImport(ctx, caller, spaceID, importID, func(tx pgx.Tx, access spaces.Access, item StatementImport) error {
		problems := newProblems()
		summary := statements.Summary{Found: item.Summary.Found}
		summary.PeriodStart = checkSummaryDate(problems, "period_start", input.PeriodStart)
		summary.StatementDate = checkSummaryDate(problems, "statement_date", input.StatementDate)
		summary.DueDate = checkSummaryDate(problems, "due_date", input.DueDate)
		if statementDateTooLate(summary.StatementDate, service.today(access)) {
			problems.add("statement_date", "La fecha de corte es posterior a hoy: revisa el año.")
		}
		if summary.PeriodStart != "" && summary.StatementDate != "" && summary.PeriodStart > summary.StatementDate {
			problems.add("period_start", "El periodo empieza antes del corte.")
		}
		if summary.DueDate != "" && summary.StatementDate != "" && summary.DueDate <= summary.StatementDate {
			problems.add("due_date", "La fecha límite de pago va después del corte.")
		}
		summary.OpeningBalanceCents = input.OpeningBalanceCents
		summary.StatementBalanceCents = input.StatementBalanceCents
		for _, amount := range []struct {
			field string
			value *int64
		}{
			{"minimum_payment_cents", input.MinimumPaymentCents},
			{"no_interest_payment_cents", input.NoInterestPaymentCents},
			{"total_charges_cents", input.TotalChargesCents},
			{"total_credits_cents", input.TotalCreditsCents},
		} {
			if amount.value != nil && *amount.value < 0 {
				problems.add(amount.field, "El importe no puede ser negativo.")
			}
		}
		summary.MinimumPaymentCents = input.MinimumPaymentCents
		summary.NoInterestPaymentCents = input.NoInterestPaymentCents
		summary.TotalChargesCents = input.TotalChargesCents
		summary.TotalCreditsCents = input.TotalCreditsCents
		if err := problems.err(); err != nil {
			return err
		}
		encoded, err := json.Marshal(summary)
		if err != nil {
			return err
		}
		const save = `
			UPDATE statement_imports
			SET summary = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, save, item.ID, encoded); err != nil {
			return fmt.Errorf("finanzas: no se pudo guardar el resumen: %w", err)
		}
		updated, err = findImport(ctx, tx, access.Space.ID, item.ID, false)
		return err
	})
	return updated, err
}

// statementDateAheadDays es cuántos días después de hoy se acepta la fecha de corte de un
// estado de cuenta. Un estado de cuenta se emite al cortar, así que su fecha no puede ser futura;
// el margen cubre la diferencia de zonas horarias. El límite evita que un año mal leído (2062 en
// lugar de 2026) genere cientos de periodos futuros de la tarjeta al confirmar.
const statementDateAheadDays = 7

// statementDateTooLate dice si una fecha de corte (AAAA-MM-DD) cae más de
// statementDateAheadDays después de today. Una fecha vacía o inválida no cuenta: eso se revisa
// aparte.
func statementDateTooLate(date string, today time.Time) bool {
	parsed, ok := parseDate(date)
	return ok && parsed.After(today.AddDate(0, 0, statementDateAheadDays))
}

// checkSummaryDate revisa una fecha del resumen: vacía o AAAA-MM-DD válida.
func checkSummaryDate(problems *problems, field string, value string) string {
	if value == "" {
		return ""
	}
	date, ok := parseDate(value)
	if !ok {
		problems.add(field, "La fecha no es válida (AAAA-MM-DD).")
		return ""
	}
	return date.Format(time.DateOnly)
}

// findImportLine lee una línea de una importación; con lock la bloquea.
func findImportLine(ctx context.Context, tx pgx.Tx, importID string, lineID string, lock bool) (ImportLine, error) {
	if !db.IsUUID(lineID) {
		return ImportLine{}, platform.ErrNotFound
	}
	query := `
		SELECT` + importLineColumns + importLineFrom + `
		WHERE l.import_id = $1
		  AND l.id = $2`
	if lock {
		query += `
		FOR UPDATE OF l`
	}
	line, err := scanImportLine(tx.QueryRow(ctx, query, importID, lineID))
	if errors.Is(err, pgx.ErrNoRows) {
		return ImportLine{}, platform.ErrNotFound
	}
	if err != nil {
		return ImportLine{}, fmt.Errorf("finanzas: no se pudo leer la línea: %w", err)
	}
	return line, nil
}

// lineCategoryKind es la clase de categoría que lleva una línea al importarse: de gasto un cargo,
// una devolución a la tarjeta o una mensualidad; de ingreso, lo que entra a una cuenta de
// débito. Un pago a la tarjeta no lleva categoría (vacío).
func lineCategoryKind(accountKind string, kind string, direction string) string {
	switch {
	case kind == statements.KindPayment:
		return ""
	case direction == statements.DirectionIn && accountKind != KindCreditCard:
		return CategoryIncome
	default:
		return CategoryExpense
	}
}

// checkLineCategory revisa que una categoría sea del espacio, esté en uso (o sea la que ya tenía
// la línea) y sea de la clase que lleva la línea.
func checkLineCategory(ctx context.Context, tx pgx.Tx, spaceID string, categoryID string, kept string, kind string) error {
	if kind == "" {
		return problem("Un pago a la tarjeta no lleva categoría.")
	}
	if !db.IsUUID(categoryID) {
		return problem("Elige una categoría del espacio.")
	}
	found, err := findCategory(ctx, tx, spaceID, categoryID, false)
	switch {
	case errors.Is(err, platform.ErrNotFound):
		return problem("Elige una categoría del espacio.")
	case err != nil:
		return err
	case found.Kind != kind && kind == CategoryIncome:
		return problem("Lo que entra a una cuenta de débito lleva una categoría de ingreso.")
	case found.Kind != kind:
		return problem("Un cargo, una devolución o una mensualidad llevan una categoría de gasto.")
	case found.ArchivedAt != nil && categoryID != kept:
		return problem("Esa categoría está archivada.")
	}
	return nil
}

// checkDecision revisa la decisión sobre una línea: unir solo si hay un movimiento parecido, y
// una línea que ya entró con otra importación solo se omite.
func checkDecision(line ImportLine, decision string) error {
	switch decision {
	case DecisionImport, DecisionSkip, DecisionMerge:
	default:
		return problem("Elige importar, omitir o unir.")
	}
	if line.Match != nil && line.Match.Reason == MatchDuplicate && decision != DecisionSkip {
		return problem("Esta línea ya entró con otra importación: solo se puede omitir.")
	}
	if decision == DecisionMerge && line.Match == nil {
		return problem("No hay un movimiento al cual unir esta línea.")
	}
	return nil
}

// UpdateImportLine corrige una línea de una importación en revisión: fecha, descripción,
// importe, sentido, clase, categoría, persona y decisión. La huella no cambia: es la de la línea
// tal como se leyó, para reconocerla en otro estado de cuenta encimado.
func (service *Service) UpdateImportLine(ctx context.Context, caller platform.Caller, spaceID string, importID string, lineID string, input ImportLineInput) (ImportLine, error) {
	var updated ImportLine
	err := service.reviewImport(ctx, caller, spaceID, importID, func(tx pgx.Tx, access spaces.Access, item StatementImport) error {
		current, err := findImportLine(ctx, tx, item.ID, lineID, true)
		if err != nil {
			return err
		}
		problems := newProblems()
		date, ok := parseDate(input.Date)
		if !ok {
			problems.add("date", "La fecha no es válida (AAAA-MM-DD).")
		}
		description := strings.TrimSpace(input.Description)
		switch {
		case description == "":
			problems.add("description", "Escribe la descripción.")
		case utf8.RuneCountInString(description) > MaxDescriptionLength:
			problems.add("description", fmt.Sprintf("La descripción tiene máximo %d caracteres.", MaxDescriptionLength))
		}
		if input.AmountCents <= 0 {
			problems.add("amount_cents", "El importe debe ser mayor que cero.")
		}
		if input.Direction != statements.DirectionIn && input.Direction != statements.DirectionOut {
			problems.add("direction", "Elige si es cargo o abono.")
		}
		switch input.Kind {
		case statements.KindMovement:
		case statements.KindPayment:
			if item.AccountKind != KindCreditCard || input.Direction != statements.DirectionIn {
				problems.add("kind", "Solo un abono a una tarjeta de crédito puede ser pago.")
			}
		case statements.KindInstallment:
			if current.InstallmentMonths == nil || input.Direction != statements.DirectionOut {
				problems.add("kind", "Solo un cargo que trae su número de mensualidad puede ser mensualidad.")
			}
		default:
			problems.add("kind", "Elige movimiento, pago o mensualidad.")
		}
		categoryKind := lineCategoryKind(item.AccountKind, input.Kind, input.Direction)
		if input.CategoryID != "" {
			problems.addError("category_id", checkLineCategory(ctx, tx, access.Space.ID, input.CategoryID,
				textOf(current.CategoryID), categoryKind))
		}
		if input.PersonID != "" {
			problems.addError("person_id", checkPerson(ctx, tx, access.Space.ID, input.PersonID, textOf(current.PersonID)))
		}
		problems.addError("decision", checkDecision(current, input.Decision))
		if err := problems.err(); err != nil {
			return err
		}
		const save = `
			UPDATE statement_import_lines
			SET
				date = $2,
				description = $3,
				amount_cents = $4,
				direction = $5,
				kind = $6,
				proposed_category_id = $7,
				proposed_person_id = $8,
				decision = $9
			WHERE id = $1`
		_, err = tx.Exec(ctx, save, current.ID, date.Format(time.DateOnly), description, input.AmountCents,
			input.Direction, input.Kind, nullable(input.CategoryID), nullable(input.PersonID), input.Decision)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo guardar la línea: %w", err)
		}
		updated, err = findImportLine(ctx, tx, item.ID, current.ID, false)
		return err
	})
	return updated, err
}

// UpdateImportLines aplica una acción por lote a varias líneas de una importación en revisión
// (sección 10.7): asignar categoría, persona o decisión. Cada cosa se aplica solo a las líneas en
// que tiene sentido; las demás se cuentan como omitidas.
func (service *Service) UpdateImportLines(ctx context.Context, caller platform.Caller, spaceID string, importID string, input ImportLinesBatch) (BatchResult, error) {
	var result BatchResult
	err := service.reviewImport(ctx, caller, spaceID, importID, func(tx pgx.Tx, access spaces.Access, item StatementImport) error {
		problems := newProblems()
		switch {
		case len(input.LineIDs) == 0:
			problems.add("line_ids", "Elige al menos una línea.")
		case len(input.LineIDs) > maxBatchLines:
			problems.add("line_ids", fmt.Sprintf("Se cambian máximo %d líneas a la vez.", maxBatchLines))
		}
		if input.CategoryID == nil && input.PersonID == nil && input.Decision == nil {
			problems.add("line_ids", "Elige qué cambiar.")
		}
		var category Category
		if input.CategoryID != nil && *input.CategoryID != "" {
			found, err := findCategory(ctx, tx, access.Space.ID, *input.CategoryID, false)
			switch {
			case errors.Is(err, platform.ErrNotFound):
				problems.add("category_id", "Elige una categoría del espacio.")
			case err != nil:
				return err
			case found.ArchivedAt != nil:
				problems.add("category_id", "Esa categoría está archivada.")
			}
			category = found
		}
		if input.PersonID != nil && *input.PersonID != "" {
			problems.addError("person_id", checkPerson(ctx, tx, access.Space.ID, *input.PersonID, ""))
		}
		if input.Decision != nil && *input.Decision != DecisionImport && *input.Decision != DecisionSkip &&
			*input.Decision != DecisionMerge {
			problems.add("decision", "Elige importar, omitir o unir.")
		}
		if err := problems.err(); err != nil {
			return err
		}
		lines, err := listImportLines(ctx, tx, item.ID)
		if err != nil {
			return err
		}
		chosen := map[string]bool{}
		for _, id := range input.LineIDs {
			chosen[id] = true
		}
		for _, line := range lines {
			if !chosen[line.ID] {
				continue
			}
			delete(chosen, line.ID)
			categoryID, personID, decision := textOf(line.CategoryID), textOf(line.PersonID), line.Decision
			applied := false
			if input.CategoryID != nil {
				kind := lineCategoryKind(item.AccountKind, line.Kind, line.Direction)
				if *input.CategoryID == "" || (kind != "" && kind == category.Kind) {
					categoryID, applied = *input.CategoryID, true
				}
			}
			if input.PersonID != nil {
				personID, applied = *input.PersonID, true
			}
			if input.Decision != nil && checkDecision(line, *input.Decision) == nil {
				decision, applied = *input.Decision, true
			}
			if !applied {
				result.Skipped++
				continue
			}
			const save = `
				UPDATE statement_import_lines
				SET
					proposed_category_id = $2,
					proposed_person_id = $3,
					decision = $4
				WHERE id = $1`
			if _, err := tx.Exec(ctx, save, line.ID, nullable(categoryID), nullable(personID), decision); err != nil {
				return fmt.Errorf("finanzas: no se pudo guardar la línea: %w", err)
			}
			result.Updated++
		}
		if len(chosen) > 0 {
			return &platform.ValidationError{Fields: map[string]string{"line_ids": "Alguna de las líneas no es de esta importación."}}
		}
		return nil
	})
	return result, err
}

// RematchImport vuelve a conciliar las líneas por importar que no se parecen a nada (por
// ejemplo, después de crear el plan de MSI de una mensualidad o de capturar un pago): si ahora
// hay un movimiento parecido, se propone unirlas. Lo demás que el usuario corrigió no cambia.
func (service *Service) RematchImport(ctx context.Context, caller platform.Caller, spaceID string, importID string) ([]ImportLine, error) {
	var lines []ImportLine
	err := service.reviewImport(ctx, caller, spaceID, importID, func(tx pgx.Tx, access spaces.Access, item StatementImport) error {
		current, err := listImportLines(ctx, tx, item.ID)
		if err != nil {
			return err
		}
		work, err := newReconciler(ctx, tx, access.Space.ID, item.AccountID, item.AccountKind)
		if err != nil {
			return err
		}
		for _, line := range current {
			if line.Match != nil {
				work.used = append(work.used, line.Match.TransactionID)
			}
		}
		const hashes = `
			SELECT
				id,
				line_hash
			FROM statement_import_lines
			WHERE import_id = $1`
		hashOf, err := lineHashes(ctx, tx, hashes, item.ID)
		if err != nil {
			return err
		}
		for _, line := range current {
			if line.Match != nil || line.Decision != DecisionImport {
				continue
			}
			review, err := work.match(readLine(line), hashOf[line.ID])
			if err != nil {
				return err
			}
			if review.matchID == "" {
				continue
			}
			const save = `
				UPDATE statement_import_lines
				SET
					match_transaction_id = $2,
					match_reason = $3,
					decision = $4
				WHERE id = $1`
			if _, err := tx.Exec(ctx, save, line.ID, review.matchID, review.matchReason, review.decision); err != nil {
				return fmt.Errorf("finanzas: no se pudo guardar la línea: %w", err)
			}
		}
		lines, err = listImportLines(ctx, tx, item.ID)
		return err
	})
	return lines, err
}

// lineHashes lee la huella de cada línea de una importación.
func lineHashes(ctx context.Context, tx pgx.Tx, query string, importID string) (map[string]string, error) {
	rows, err := tx.Query(ctx, query, importID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer las huellas de las líneas: %w", err)
	}
	defer rows.Close()
	hashes := map[string]string{}
	for rows.Next() {
		var id, hash string
		if err := rows.Scan(&id, &hash); err != nil {
			return nil, fmt.Errorf("finanzas: no se pudo leer la huella de una línea: %w", err)
		}
		hashes[id] = hash
	}
	return hashes, rows.Err()
}

// readLine convierte una línea guardada en la forma que usa la conciliación.
func readLine(line ImportLine) statements.Line {
	read := statements.Line{
		Date:        line.Date,
		Description: line.Description,
		AmountCents: line.AmountCents,
		Direction:   line.Direction,
		Kind:        line.Kind,
	}
	if line.InstallmentNumber != nil && line.InstallmentMonths != nil {
		read.InstallmentNumber, read.InstallmentMonths = *line.InstallmentNumber, *line.InstallmentMonths
	}
	return read
}

// ConfirmImport confirma una importación en revisión, todo en una sola transacción (sección
// 10.1, paso 6): crea los movimientos de las líneas por importar (con origen «Estado de cuenta»,
// «Por identificar» si les falta categoría o persona), liga las líneas unidas a su movimiento,
// pasa los datos del resumen al periodo de la tarjeta con origen statement y deja el PDF para
// borrarse en 30 días.
func (service *Service) ConfirmImport(ctx context.Context, caller platform.Caller, spaceID string, importID string) (StatementImport, error) {
	var confirmed StatementImport
	err := service.reviewImport(ctx, caller, spaceID, importID, func(tx pgx.Tx, access spaces.Access, item StatementImport) error {
		account, err := findAccount(ctx, tx, access.Space.ID, item.AccountID, false)
		if err != nil {
			return err
		}
		if account.ArchivedAt != nil {
			return &platform.ConflictError{Message: "La cuenta está archivada: restáurala para confirmar la importación."}
		}
		if statementDateTooLate(item.Summary.StatementDate, service.today(access)) {
			return &platform.ConflictError{Message: fmt.Sprintf(
				"La fecha de corte del resumen (%s) es posterior a hoy: corrígela antes de confirmar.", item.Summary.StatementDate)}
		}
		lines, err := listImportLines(ctx, tx, item.ID)
		if err != nil {
			return err
		}
		for _, line := range lines {
			if line.Decision == DecisionImport && line.Date < account.OpeningDate {
				return &platform.ConflictError{Message: fmt.Sprintf(
					"La línea %d (%s) es anterior al inicio de la cuenta (%s): omítela o cambia el inicio de la cuenta.",
					line.LineNo, line.Date, account.OpeningDate)}
			}
		}
		hashOf, err := lineHashes(ctx, tx, `
			SELECT
				id,
				line_hash
			FROM statement_import_lines
			WHERE import_id = $1`, item.ID)
		if err != nil {
			return err
		}
		plastics, err := plasticsByLast4(ctx, tx, account)
		if err != nil {
			return err
		}
		uncategorized, err := systemCategory(ctx, tx, access.Space.ID, SystemUncategorized)
		if err != nil {
			return err
		}
		counts := map[string]int{}
		for _, line := range lines {
			var transactionID string
			switch line.Decision {
			case DecisionSkip:
				counts["skipped"]++
				continue
			case DecisionMerge:
				transactionID = line.Match.TransactionID
				if err := linkLine(ctx, tx, line, item.ID, hashOf[line.ID]); err != nil {
					return err
				}
				counts["merged"]++
			default:
				var status string
				transactionID, status, err = insertStatementTransaction(ctx, tx, access, account, line, item.ID,
					hashOf[line.ID], plastics[textOf(line.PlasticLast4)], uncategorized)
				if err != nil {
					return err
				}
				counts["imported"]++
				if status == StatusToIdentify {
					counts["to_identify"]++
				}
			}
			const save = `
				UPDATE statement_import_lines
				SET transaction_id = $2
				WHERE id = $1`
			if _, err := tx.Exec(ctx, save, line.ID, transactionID); err != nil {
				return fmt.Errorf("finanzas: no se pudo ligar la línea a su movimiento: %w", err)
			}
		}
		periodID, err := applyStatementToPeriod(ctx, tx, access, account, item)
		if err != nil {
			return err
		}
		const finish = `
			UPDATE statement_imports
			SET
				status = 'confirmed',
				confirmed_by = $2,
				confirmed_at = now(),
				card_period_id = $3,
				text_enc = NULL
			WHERE id = $1`
		if _, err := tx.Exec(ctx, finish, item.ID, access.Caller.Identity.UserID, nullable(periodID)); err != nil {
			return fmt.Errorf("finanzas: no se pudo confirmar la importación: %w", err)
		}
		if err := scheduleFileRemoval(ctx, tx, item.ID, fmt.Sprintf("%d days", PDFRetentionDays)); err != nil {
			return err
		}
		after := map[string]any{
			"account_id":     item.AccountID,
			"imported":       counts["imported"],
			"merged":         counts["merged"],
			"skipped":        counts["skipped"],
			"to_identify":    counts["to_identify"],
			"card_period_id": nullable(periodID),
		}
		if err := record(ctx, tx, access, audit.ActionStatementImportConfirmed, audit.EntityStatementImport, item.ID, nil, after); err != nil {
			return err
		}
		confirmed, err = findImport(ctx, tx, access.Space.ID, item.ID, false)
		return err
	})
	return confirmed, err
}

// linkLine liga una línea unida al movimiento que ya existía, con la función de la base (el
// Editor no puede cambiar movimientos de otros, y aquí solo se anota de dónde viene).
func linkLine(ctx context.Context, tx pgx.Tx, line ImportLine, importID string, hash string) error {
	_, err := tx.Exec(ctx, `SELECT konto_link_statement_line($1, $2, $3)`, line.Match.TransactionID, importID, hash)
	switch {
	case db.ErrorCode(err) == stateLinkStatementLine:
		return &platform.ConflictError{Message: fmt.Sprintf("Línea %d: %s", line.LineNo, db.ErrorMessage(err))}
	case db.IsUniqueViolation(err, "transactions_statement_line_unique"):
		return lineAlreadyImported(line)
	case err != nil:
		return fmt.Errorf("finanzas: no se pudo unir la línea %d: %w", line.LineNo, err)
	}
	return nil
}

// stateLinkStatementLine es el código de error de konto_link_statement_line (migración 0010).
const stateLinkStatementLine = "KT011"

// lineAlreadyImported es el error de una línea que entró con otra importación mientras esta
// estaba en revisión.
func lineAlreadyImported(line ImportLine) error {
	return &platform.ConflictError{Message: fmt.Sprintf(
		"La línea %d ya entró con otra importación. Vuelve a conciliar u omítela.", line.LineNo)}
}

// statementLinkError traduce los rechazos de la base que cuidan el enlace de un movimiento con
// la línea de su estado de cuenta (D-066) al editar, mover o restaurar movimientos: uno importado
// o unido a una línea no cambia de cuenta (la importación es de esa cuenta), y no se restaura uno
// cuya línea ya entró en otro movimiento vivo (quedaría duplicada). Con field, el cambio de
// cuenta es un error de validación en ese campo; sin él, un conflicto. Cualquier otro error se
// devuelve igual.
func statementLinkError(err error, field string) error {
	switch {
	case db.IsForeignKeyViolation(err, "transactions_statement_import_fk"):
		const message = "Este movimiento viene del estado de cuenta de su cuenta: no puede pasar a otra. Bórralo y captúralo en la cuenta correcta."
		if field == "" {
			return &platform.ConflictError{Message: message}
		}
		return &platform.ValidationError{Fields: map[string]string{field: message}}
	case db.IsUniqueViolation(err, "transactions_statement_line_unique"):
		return &platform.ConflictError{
			Message: "Esta línea del estado de cuenta ya está en otro movimiento de la cuenta: restaurar este la duplicaría.",
		}
	}
	return err
}

// plasticsByLast4 relaciona la terminación de cada plástico de una tarjeta con su identificador
// (primero los vigentes). Vacío si la cuenta no es tarjeta.
func plasticsByLast4(ctx context.Context, tx pgx.Tx, account Account) (map[string]string, error) {
	found := map[string]string{}
	if account.Kind != KindCreditCard {
		return found, nil
	}
	const query = `
		SELECT
			id,
			last4
		FROM card_plastics
		WHERE account_id = $1
		  AND last4 IS NOT NULL
		ORDER BY
			archived_at IS NOT NULL DESC,
			created_at DESC`
	rows, err := tx.Query(ctx, query, account.ID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los plásticos: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, last4 string
		if err := rows.Scan(&id, &last4); err != nil {
			return nil, fmt.Errorf("finanzas: no se pudo leer un plástico: %w", err)
		}
		// El orden deja al final los vigentes y los más antiguos: esos ganan.
		found[last4] = id
	}
	return found, rows.Err()
}

// statementTransactionType es el tipo del movimiento que crea una línea: pago a la tarjeta, gasto
// (un cargo o una mensualidad sin plan, D-071), devolución (abono a la tarjeta) o ingreso (lo
// que entra a una cuenta de débito).
func statementTransactionType(accountKind string, line ImportLine) string {
	switch {
	case line.Kind == statements.KindPayment:
		return TypeCardPayment
	case line.Direction == statements.DirectionOut:
		return TypeExpense
	case accountKind == KindCreditCard:
		return TypeRefund
	default:
		return TypeIncome
	}
}

// insertStatementTransaction crea el movimiento de una línea por importar, ligado a la
// importación y a la huella de la línea. Devuelve su identificador y su estado: un pago a la
// tarjeta entra confirmado (no lleva categoría y no se edita, así que no podría identificarse);
// lo demás, con la regla de identifiedStatus: confirmado solo con persona y una categoría que no
// sea «Sin categoría» (uncategorized).
func insertStatementTransaction(ctx context.Context, tx pgx.Tx, access spaces.Access, account Account, line ImportLine, importID string, hash string, plasticID string, uncategorized string) (string, string, error) {
	kind := statementTransactionType(account.Kind, line)
	categoryID, personID := textOf(line.CategoryID), textOf(line.PersonID)
	status := StatusConfirmed
	if kind == TypeCardPayment {
		categoryID = ""
	} else {
		status = identifiedStatus(StatusToIdentify, categoryID, personID, uncategorized)
	}
	var exchangeRate any
	if line.OriginalCurrency != nil && line.OriginalAmountCents != nil && *line.OriginalAmountCents > 0 {
		exchangeRate = fmt.Sprintf("%.6f", float64(line.AmountCents)/float64(*line.OriginalAmountCents))
	}
	var originalCurrency, originalAmount any
	if exchangeRate != nil {
		originalCurrency, originalAmount = *line.OriginalCurrency, *line.OriginalAmountCents
	}
	id := db.NewID()
	const insert = `
		INSERT INTO transactions (
			id,
			client_id,
			space_id,
			account_id,
			date,
			description,
			merchant_key,
			direction,
			amount_cents,
			original_currency,
			original_amount_cents,
			exchange_rate,
			type,
			category_id,
			person_id,
			plastic_id,
			source,
			status,
			statement_import_id,
			statement_line_hash
		)
		VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
			$11, $12::numeric, $13, $14, $15, $16, 'statement', $17, $18, $19
		)`
	_, err := tx.Exec(ctx, insert,
		id,
		access.Caller.Identity.ClientID,
		access.Space.ID,
		account.ID,
		line.Date,
		line.Description,
		merchant.Key(line.Description),
		line.Direction,
		line.AmountCents,
		originalCurrency,
		originalAmount,
		exchangeRate,
		kind,
		nullable(categoryID),
		nullable(personID),
		nullable(plasticID),
		status,
		importID,
		hash,
	)
	switch {
	case db.IsUniqueViolation(err, "transactions_statement_line_unique"):
		return "", "", lineAlreadyImported(line)
	case db.ErrorCode(err) == stateBeforeOpening:
		return "", "", &platform.ConflictError{Message: fmt.Sprintf("Línea %d: %s", line.LineNo, db.ErrorMessage(err))}
	case err != nil:
		return "", "", fmt.Errorf("finanzas: no se pudo crear el movimiento de la línea %d: %w", line.LineNo, err)
	}
	return id, status, nil
}

// applyStatementToPeriod pasa los datos del resumen al periodo de la tarjeta cuyo corte coincide
// (a no más de periodWindowDays): saldo al corte, pago mínimo y pago para no generar intereses
// con origen statement (D-062), intereses y comisiones de los movimientos de la importación con
// la categoría «Intereses y comisiones», y la fecha límite de pago. Las fechas de corte del
// periodo no cambian: las calcula Konto con el ciclo de la tarjeta (D-071). Devuelve el periodo,
// o vacío si la cuenta no es tarjeta o no hay periodo con ese corte.
func applyStatementToPeriod(ctx context.Context, tx pgx.Tx, access spaces.Access, account Account, item StatementImport) (string, error) {
	summary := item.Summary
	statementDate, ok := parseDate(summary.StatementDate)
	if account.Kind != KindCreditCard || !ok {
		return "", nil
	}
	if err := ensurePeriods(ctx, tx, account.ID, statementDate); err != nil {
		return "", err
	}
	const find = `
		SELECT
			id,
			to_char(statement_date, 'YYYY-MM-DD'),
			statement_balance_cents,
			minimum_payment_cents,
			minimum_payment_source,
			no_interest_payment_cents,
			no_interest_payment_source,
			interest_charged_cents,
			fees_charged_cents,
			notes
		FROM card_periods
		WHERE account_id = $1
		  AND statement_date BETWEEN $2::date - $3::integer AND $2::date + $3::integer
		ORDER BY abs(statement_date - $2::date)
		LIMIT 1
		FOR UPDATE`
	var (
		periodID, periodStatement, notes string
		balance, minimum, noInterest     *int64
		interest, fees                   *int64
		minimumSource, noInterestSource  string
	)
	err := tx.QueryRow(ctx, find, account.ID, summary.StatementDate, periodWindowDays).Scan(&periodID, &periodStatement,
		&balance, &minimum, &minimumSource, &noInterest, &noInterestSource, &interest, &fees, &notes)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("finanzas: no se pudo leer el periodo del corte: %w", err)
	}
	before := periodFields(balance, confirmedAmount(minimum, minimumSource), confirmedAmount(noInterest, noInterestSource),
		interest, fees, notes)

	interestCategory, err := systemCategory(ctx, tx, access.Space.ID, SystemInterestFees)
	if err != nil {
		return "", err
	}
	const charged = `
		SELECT
			coalesce(sum(amount_cents) FILTER (WHERE merchant_key LIKE '%INTERES%'), 0),
			coalesce(sum(amount_cents) FILTER (WHERE merchant_key NOT LIKE '%INTERES%'), 0)
		FROM transactions
		WHERE statement_import_id = $1
		  AND category_id = $2
		  AND direction = 'out'
		  AND deleted_at IS NULL`
	var interestCharged, feesCharged int64
	if err := tx.QueryRow(ctx, charged, item.ID, interestCategory).Scan(&interestCharged, &feesCharged); err != nil {
		return "", fmt.Errorf("finanzas: no se pudieron sumar los intereses y comisiones: %w", err)
	}
	// Si esta importación no trae intereses (o comisiones), se queda lo que el periodo tenía:
	// al importar otra vez el mismo corte, sus líneas se omiten como duplicadas y la suma da
	// cero, y lo que se capturó a mano no debe perderse.
	if interestCharged == 0 && interest != nil {
		interestCharged = *interest
	}
	if feesCharged == 0 && fees != nil {
		feesCharged = *fees
	}

	// Lo que el resumen no trae se queda como estaba.
	if summary.StatementBalanceCents != nil {
		balance = summary.StatementBalanceCents
	}
	if summary.MinimumPaymentCents != nil && *summary.MinimumPaymentCents >= 0 {
		minimum, minimumSource = summary.MinimumPaymentCents, PaymentStatement
	}
	if summary.NoInterestPaymentCents != nil && *summary.NoInterestPaymentCents >= 0 {
		noInterest, noInterestSource = summary.NoInterestPaymentCents, PaymentStatement
	}
	dueDate := summary.DueDate
	if dueDate <= periodStatement {
		dueDate = ""
	}
	const save = `
		UPDATE card_periods
		SET
			statement_balance_cents = $2,
			minimum_payment_cents = $3,
			minimum_payment_source = $4,
			no_interest_payment_cents = $5,
			no_interest_payment_source = $6,
			interest_charged_cents = $7,
			fees_charged_cents = $8,
			due_date = coalesce($9::date, due_date),
			source = 'statement',
			statement_import_id = $10
		WHERE id = $1`
	_, err = tx.Exec(ctx, save, periodID, balance, minimum, minimumSource, noInterest, noInterestSource,
		interestCharged, feesCharged, nullable(dueDate), item.ID)
	if err != nil {
		return "", fmt.Errorf("finanzas: no se pudo actualizar el periodo del corte: %w", err)
	}
	after := periodFields(balance, minimum, noInterest, &interestCharged, &feesCharged, notes)
	if dueDate != "" {
		after["due_date"] = dueDate
	}
	after["statement_import_id"] = item.ID
	if _, err := recordChanges(ctx, tx, access, audit.ActionCardPeriodUpdated, audit.EntityCardPeriod, periodID, before, after); err != nil {
		return "", err
	}
	return periodID, nil
}

// scheduleFileRemoval anota cuándo borrar el PDF de una importación (lo borra el mantenimiento).
func scheduleFileRemoval(ctx context.Context, tx pgx.Tx, importID string, after string) error {
	const schedule = `
		UPDATE stored_files f
		SET delete_after = now() + $2::interval
		FROM statement_imports i
		WHERE i.id = $1
		  AND f.id = i.file_id`
	if _, err := tx.Exec(ctx, schedule, importID, after); err != nil {
		return fmt.Errorf("finanzas: no se pudo programar el borrado del PDF: %w", err)
	}
	return nil
}

// DiscardImport descarta una importación en cola, en revisión o fallida: borra sus líneas y el
// texto extraído, y deja el PDF para que el mantenimiento lo borre ya. El mismo archivo se puede
// volver a subir. Lo hacen el Titular y el Editor.
func (service *Service) DiscardImport(ctx context.Context, caller platform.Caller, spaceID string, importID string) (StatementImport, error) {
	var discarded StatementImport
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		item, err := findImport(ctx, tx, access.Space.ID, importID, true)
		if err != nil {
			return err
		}
		switch item.Status {
		case ImportQueued, ImportReview, ImportFailed:
		case ImportProcessing:
			return &platform.ConflictError{Message: "Konto está leyendo el estado de cuenta: espera a que termine para descartarlo."}
		default:
			return &platform.ConflictError{Message: "La importación ya está confirmada o descartada."}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM statement_import_lines WHERE import_id = $1`, item.ID); err != nil {
			return fmt.Errorf("finanzas: no se pudieron borrar las líneas: %w", err)
		}
		const discard = `
			UPDATE statement_imports
			SET
				status = 'discarded',
				text_enc = NULL
			WHERE id = $1`
		if _, err := tx.Exec(ctx, discard, item.ID); err != nil {
			return fmt.Errorf("finanzas: no se pudo descartar la importación: %w", err)
		}
		if err := scheduleFileRemoval(ctx, tx, item.ID, "0 days"); err != nil {
			return err
		}
		after := map[string]any{"account_id": item.AccountID, "status": item.Status}
		if err := record(ctx, tx, access, audit.ActionStatementImportDiscarded, audit.EntityStatementImport, item.ID, nil, after); err != nil {
			return err
		}
		discarded, err = findImport(ctx, tx, access.Space.ID, item.ID, false)
		return err
	})
	return discarded, err
}

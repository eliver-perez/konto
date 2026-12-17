package ledger

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// maxIdentifyBatch es cuántos movimientos se identifican como mucho en una acción por lote.
const maxIdentifyBatch = 500

// IdentifyInput es lo que se completa de un movimiento «Por identificar» en la edición rápida:
// su categoría y su persona. Vacío deja lo que ya tiene.
type IdentifyInput struct {
	CategoryID string
	PersonID   string
}

// IdentifyBatch es la identificación por lote: la misma categoría o persona para varios
// movimientos. Se aplica a los que quien llama puede editar y en que tiene sentido.
type IdentifyBatch struct {
	TransactionIDs []string
	CategoryID     string
	PersonID       string
}

// identifiable dice si un movimiento se identifica con categoría y persona: los gastos, los
// ingresos y las devoluciones. Las transferencias, los pagos, los ajustes y las mensualidades
// no llevan categoría.
func identifiable(item Transaction) bool {
	return item.Type == TypeExpense || item.Type == TypeIncome || item.Type == TypeRefund
}

// identifiedStatus es el estado de un gasto, un ingreso o una devolución después de cambiar su
// categoría o su persona: uno «Por identificar» pasa a confirmado cuando tiene las dos (sección
// 8.2), sin contar «Sin categoría», que es justo no saberla. Uno confirmado no regresa a «Por
// identificar». Los pagos a la tarjeta no pasan por aquí: entran confirmados (D-072).
func identifiedStatus(current string, categoryID string, personID string, uncategorized string) string {
	if current != StatusToIdentify || personID == "" {
		return current
	}
	if categoryID == "" || categoryID == uncategorized {
		return current
	}
	return StatusConfirmed
}

// categoryKindOf es la clase de categoría que lleva un movimiento: de ingreso un ingreso, de
// gasto lo demás.
func categoryKindOf(kind string) string {
	if kind == TypeIncome {
		return CategoryIncome
	}
	return CategoryExpense
}

// checkIdentifyCategory revisa que la categoría sea del espacio, de la clase del movimiento y
// esté en uso (o sea la que ya tenía).
func checkIdentifyCategory(ctx context.Context, tx pgx.Tx, spaceID string, item Transaction, categoryID string) error {
	found, err := findCategory(ctx, tx, spaceID, categoryID, false)
	switch {
	case errors.Is(err, platform.ErrNotFound):
		return problem("Elige una categoría del espacio.")
	case err != nil:
		return err
	case found.Kind != categoryKindOf(item.Type) && item.Type == TypeIncome:
		return problem("Un ingreso lleva una categoría de ingreso.")
	case found.Kind != categoryKindOf(item.Type):
		return problem("Un gasto o una devolución llevan una categoría de gasto.")
	case found.ArchivedAt != nil && textOf(item.CategoryID) != categoryID:
		return problem("Esa categoría está archivada.")
	}
	return nil
}

// saveIdentified guarda la categoría y la persona de un movimiento, con el estado que le toca, y
// anota el cambio en la bitácora.
func saveIdentified(ctx context.Context, tx pgx.Tx, access spaces.Access, item Transaction, categoryID string, personID string, uncategorized string) error {
	status := identifiedStatus(item.Status, categoryID, personID, uncategorized)
	before := map[string]any{
		"category_id": item.CategoryID,
		"person_id":   item.PersonID,
		"status":      item.Status,
	}
	after := map[string]any{
		"category_id": nullable(categoryID),
		"person_id":   nullable(personID),
		"status":      status,
	}
	if _, changed := audit.Changes(before, after); changed == nil {
		return nil
	}
	const save = `
		UPDATE transactions
		SET
			category_id = $2,
			person_id = $3,
			status = $4
		WHERE id = $1`
	if _, err := tx.Exec(ctx, save, item.ID, nullable(categoryID), nullable(personID), status); err != nil {
		return fmt.Errorf("finanzas: no se pudo identificar el movimiento: %w", err)
	}
	_, err := recordChanges(ctx, tx, access, audit.ActionTransactionUpdated, audit.EntityTransaction, item.ID, before, after)
	return err
}

// IdentifyTransaction completa la categoría y la persona de un movimiento desde la bandeja «Por
// identificar» (edición rápida). El Titular identifica cualquiera; el Editor, los que él
// capturó o importó (D-034). Con las dos, el movimiento queda confirmado.
func (service *Service) IdentifyTransaction(ctx context.Context, caller platform.Caller, spaceID string, transactionID string, input IdentifyInput) (Transaction, error) {
	return service.changeTransaction(ctx, caller, spaceID, transactionID, func(tx pgx.Tx, access spaces.Access, current Transaction) error {
		if current.DeletedAt != nil {
			return &platform.ConflictError{Message: "El movimiento está borrado: restáuralo para cambiarlo."}
		}
		if !identifiable(current) {
			return &platform.ConflictError{Message: "Este movimiento no lleva categoría: se cambia desde su detalle."}
		}
		categoryID, personID := textOf(current.CategoryID), textOf(current.PersonID)
		problems := newProblems()
		if input.CategoryID != "" {
			problems.addError("category_id", checkIdentifyCategory(ctx, tx, access.Space.ID, current, input.CategoryID))
			categoryID = input.CategoryID
		}
		if input.PersonID != "" {
			problems.addError("person_id", checkPerson(ctx, tx, access.Space.ID, input.PersonID, personID))
			personID = input.PersonID
		}
		if err := problems.err(); err != nil {
			return err
		}
		uncategorized, err := systemCategory(ctx, tx, access.Space.ID, SystemUncategorized)
		if err != nil {
			return err
		}
		return saveIdentified(ctx, tx, access, current, categoryID, personID, uncategorized)
	})
}

// IdentifyTransactions identifica varios movimientos a la vez con la misma categoría o persona.
// Se aplica a los que quien llama puede editar y en que tiene sentido (una categoría de gasto no
// va en un ingreso); los demás se cuentan como omitidos.
func (service *Service) IdentifyTransactions(ctx context.Context, caller platform.Caller, spaceID string, input IdentifyBatch) (BatchResult, error) {
	var result BatchResult
	need := spaces.Need{Action: spaces.ActionEditOwnMovements, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		switch {
		case len(input.TransactionIDs) == 0:
			problems.add("transaction_ids", "Elige al menos un movimiento.")
		case len(input.TransactionIDs) > maxIdentifyBatch:
			problems.add("transaction_ids", fmt.Sprintf("Se identifican máximo %d movimientos a la vez.", maxIdentifyBatch))
		}
		if input.CategoryID == "" && input.PersonID == "" {
			problems.add("transaction_ids", "Elige la categoría o la persona.")
		}
		var category Category
		if input.CategoryID != "" {
			found, err := findCategory(ctx, tx, access.Space.ID, input.CategoryID, false)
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
		if input.PersonID != "" {
			problems.addError("person_id", checkPerson(ctx, tx, access.Space.ID, input.PersonID, ""))
		}
		if err := problems.err(); err != nil {
			return err
		}
		uncategorized, err := systemCategory(ctx, tx, access.Space.ID, SystemUncategorized)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, id := range input.TransactionIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			item, err := findTransaction(ctx, tx, access.Space.ID, id, false)
			if errors.Is(err, platform.ErrNotFound) {
				result.Skipped++
				continue
			}
			if err != nil {
				return err
			}
			if item.DeletedAt != nil || !identifiable(item) || !canEdit(access, item) {
				result.Skipped++
				continue
			}
			categoryID, personID := textOf(item.CategoryID), textOf(item.PersonID)
			applied := false
			if input.CategoryID != "" && category.Kind == categoryKindOf(item.Type) {
				categoryID, applied = input.CategoryID, true
			}
			if input.PersonID != "" {
				personID, applied = input.PersonID, true
			}
			if !applied {
				result.Skipped++
				continue
			}
			// Ahora sí se bloquea: la base solo deja bloquear lo que el usuario puede cambiar.
			if item, err = findTransaction(ctx, tx, access.Space.ID, id, true); err != nil {
				return err
			}
			if err := saveIdentified(ctx, tx, access, item, categoryID, personID, uncategorized); err != nil {
				return err
			}
			result.Updated++
		}
		return nil
	})
	return result, err
}

package ledger

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// ImportLine es una línea leída de un estado de cuenta, con lo que propone la conciliación: la
// decisión, la categoría y la persona y, si se parece a un movimiento que ya existe, cuál es.
type ImportLine struct {
	ID                  string  `json:"id"`
	LineNo              int     `json:"line_no"`
	Page                int     `json:"page"`
	TextLine            int     `json:"text_line"`
	Date                string  `json:"date"`
	Description         string  `json:"description"`
	AmountCents         int64   `json:"amount_cents"`
	Direction           string  `json:"direction"`
	Kind                string  `json:"kind"`
	OriginalCurrency    *string `json:"original_currency"`
	OriginalAmountCents *int64  `json:"original_amount_cents"`
	PlasticLast4        *string `json:"plastic_last4"`
	InstallmentNumber   *int    `json:"installment_number"`
	InstallmentMonths   *int    `json:"installment_months"`
	Confidence          float64 `json:"confidence"`
	CategoryID          *string `json:"category_id"`
	CategoryName        *string `json:"category_name"`
	PersonID            *string `json:"person_id"`
	PersonName          *string `json:"person_name"`
	Decision            string  `json:"decision"`
	// Match es el movimiento que ya existe y al que se parece la línea; nulo si no hay.
	Match *LineMatch `json:"match"`
	// TransactionID es el movimiento que se creó o al que se unió al confirmar.
	TransactionID *string `json:"transaction_id"`
}

// LineMatch es el movimiento que ya existe y que una línea podría ser, con lo necesario para que
// el usuario lo reconozca en la vista previa.
type LineMatch struct {
	TransactionID string  `json:"transaction_id"`
	Reason        string  `json:"reason"`
	Date          string  `json:"date"`
	Description   string  `json:"description"`
	AmountCents   int64   `json:"amount_cents"`
	Type          string  `json:"type"`
	CategoryName  *string `json:"category_name"`
}

// importLineColumns son las columnas con que se lee una línea. Van con importLineFrom.
const importLineColumns = `
			l.id,
			l.line_no,
			l.page,
			l.text_line,
			to_char(l.date, 'YYYY-MM-DD'),
			l.description,
			l.amount_cents,
			l.direction,
			l.kind,
			l.original_currency,
			l.original_amount_cents,
			l.plastic_last4,
			l.installment_number,
			l.installment_months,
			l.confidence,
			l.proposed_category_id,
			c.name,
			l.proposed_person_id,
			p.name,
			l.decision,
			l.transaction_id,
			l.match_transaction_id,
			coalesce(l.match_reason, ''),
			coalesce(to_char(m.date, 'YYYY-MM-DD'), ''),
			coalesce(m.description, ''),
			coalesce(m.amount_cents, 0),
			coalesce(m.type, ''),
			mc.name`

// importLineFrom une la línea con los nombres de lo propuesto y con el movimiento parecido.
const importLineFrom = `
		FROM statement_import_lines l
		LEFT JOIN categories c
			ON c.id = l.proposed_category_id
		LEFT JOIN people p
			ON p.id = l.proposed_person_id
		LEFT JOIN transactions m
			ON m.id = l.match_transaction_id
		LEFT JOIN categories mc
			ON mc.id = m.category_id`

// scanImportLine lee una línea con las columnas de importLineColumns.
func scanImportLine(row pgx.Row) (ImportLine, error) {
	var (
		line                                 ImportLine
		confidence                           float32
		installmentNumber, installmentMonths *int16
		matchID                              *string
		matchReason, matchDate, matchText    string
		matchType                            string
		matchAmount                          int64
		matchCategory                        *string
	)
	err := row.Scan(&line.ID, &line.LineNo, &line.Page, &line.TextLine, &line.Date, &line.Description, &line.AmountCents,
		&line.Direction, &line.Kind, &line.OriginalCurrency, &line.OriginalAmountCents, &line.PlasticLast4,
		&installmentNumber, &installmentMonths, &confidence, &line.CategoryID, &line.CategoryName, &line.PersonID,
		&line.PersonName, &line.Decision, &line.TransactionID, &matchID, &matchReason, &matchDate, &matchText,
		&matchAmount, &matchType, &matchCategory)
	if err != nil {
		return ImportLine{}, err
	}
	line.Confidence = float64(confidence)
	if installmentNumber != nil && installmentMonths != nil {
		number, months := int(*installmentNumber), int(*installmentMonths)
		line.InstallmentNumber, line.InstallmentMonths = &number, &months
	}
	if matchID != nil {
		line.Match = &LineMatch{
			TransactionID: *matchID,
			Reason:        matchReason,
			Date:          matchDate,
			Description:   matchText,
			AmountCents:   matchAmount,
			Type:          matchType,
			CategoryName:  matchCategory,
		}
	}
	return line, nil
}

// listImportLines lee las líneas de una importación en el orden del estado de cuenta.
func listImportLines(ctx context.Context, tx pgx.Tx, importID string) ([]ImportLine, error) {
	query := `
		SELECT` + importLineColumns + importLineFrom + `
		WHERE l.import_id = $1
		ORDER BY l.line_no`
	rows, err := tx.Query(ctx, query, importID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer las líneas de la importación: %w", err)
	}
	defer rows.Close()
	lines := []ImportLine{}
	for rows.Next() {
		line, err := scanImportLine(rows)
		if err != nil {
			return nil, fmt.Errorf("finanzas: no se pudo leer una línea de la importación: %w", err)
		}
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer las líneas de la importación: %w", err)
	}
	return lines, nil
}

// StatementImportLines devuelve las líneas de una importación con lo que propone la
// conciliación. Las ve cualquier miembro del espacio, como la importación.
func (service *Service) StatementImportLines(ctx context.Context, caller platform.Caller, spaceID string, importID string) ([]ImportLine, error) {
	var lines []ImportLine
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		item, err := findImport(ctx, tx, access.Space.ID, importID, false)
		if err != nil {
			return err
		}
		lines, err = listImportLines(ctx, tx, item.ID)
		return err
	})
	return lines, err
}

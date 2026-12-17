package ledger

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/spaces"
	"github.com/eliver-perez/konto/internal/statements"
)

// Decisiones sobre una línea de estado de cuenta (statement_import_lines.decision, sección 10.7):
// importarla como movimiento nuevo, omitirla o unirla a un movimiento que ya existe.
const (
	DecisionImport = "import"
	DecisionSkip   = "skip"
	DecisionMerge  = "merge"
)

// Motivos por los que una línea se parece a un movimiento que ya existe (sección 10.6).
const (
	// MatchDuplicate: el movimiento ya entró con otra importación (periodos encimados).
	MatchDuplicate = "duplicate"
	// MatchCaptured: alguien lo capturó a mano o con la captura rápida.
	MatchCaptured = "captured"
	// MatchPayment: es el pago a la tarjeta registrado como transferencia desde otra cuenta.
	MatchPayment = "payment"
	// MatchInstallment: es la mensualidad de un plan de MSI ya dado de alta.
	MatchInstallment = "installment"
)

// Ventanas de la conciliación.
const (
	// matchWindowDays es cuántos días antes o después puede estar un movimiento capturado para
	// proponer unirlo (sección 10.6): el banco suele registrar la compra uno o dos días después.
	matchWindowDays = 3
	// installmentWindowDays acota la búsqueda de la mensualidad: la de un plan cae en su periodo,
	// así que no puede estar a más de un mes y medio de la fecha de la línea.
	installmentWindowDays = 45
)

// lineReview es lo que la conciliación propone para una línea: la decisión, el movimiento que
// ya existe y por qué, y la categoría y la persona propuestas para importarla.
type lineReview struct {
	decision    string
	matchID     string
	matchReason string
	categoryID  string
	personID    string
}

// plasticOwner es un plástico de la tarjeta con su persona, para saber quién hizo un cargo.
type plasticOwner struct {
	last4      string
	personID   string
	additional bool
	archived   bool
}

// reconciler concilia las líneas de una lectura con lo que ya hay en la cuenta. Recuerda qué
// movimientos ya propuso unir, para no proponer el mismo a dos líneas.
type reconciler struct {
	ctx         context.Context
	tx          pgx.Tx
	spaceID     string
	accountID   string
	accountKind string
	// ownerPersonID es la persona dueña de la cuenta; vacía si no tiene.
	ownerPersonID string
	plastics      []plasticOwner
	used          []string
}

// newReconciler lee lo que hace falta de la cuenta: su dueño y sus plásticos.
func newReconciler(ctx context.Context, tx pgx.Tx, spaceID string, accountID string, accountKind string) (*reconciler, error) {
	work := &reconciler{
		ctx:         ctx,
		tx:          tx,
		spaceID:     spaceID,
		accountID:   accountID,
		accountKind: accountKind,
		used:        []string{},
	}
	const owner = `
		SELECT
			coalesce(a.owner_person_id::text, '')
		FROM accounts a
		LEFT JOIN people p
			ON p.id = a.owner_person_id
		WHERE a.id = $1
		  AND (p.id IS NULL OR p.archived_at IS NULL)`
	err := tx.QueryRow(ctx, owner, accountID).Scan(&work.ownerPersonID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("finanzas: no se pudo leer el dueño de la cuenta: %w", err)
	}
	if accountKind != KindCreditCard {
		return work, nil
	}
	const plastics = `
		SELECT
			coalesce(c.last4, ''),
			c.person_id,
			c.is_additional,
			c.archived_at IS NOT NULL
		FROM card_plastics c
		JOIN people p
			ON p.id = c.person_id
		WHERE c.account_id = $1
		  AND p.archived_at IS NULL
		ORDER BY
			c.archived_at IS NOT NULL,
			c.is_additional,
			c.created_at`
	rows, err := tx.Query(ctx, plastics, accountID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los plásticos: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var plastic plasticOwner
		if err := rows.Scan(&plastic.last4, &plastic.personID, &plastic.additional, &plastic.archived); err != nil {
			return nil, fmt.Errorf("finanzas: no se pudo leer un plástico: %w", err)
		}
		work.plastics = append(work.plastics, plastic)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los plásticos: %w", err)
	}
	return work, nil
}

// review concilia una línea (sección 10.6): si se parece a un movimiento que ya existe, lo que
// diga match; si no, se importa con la categoría y la persona que propongan las reglas y los
// plásticos.
func (work *reconciler) review(line statements.Line, hash string) (lineReview, error) {
	found, err := work.match(line, hash)
	if err != nil || found.matchID != "" {
		return found, err
	}
	return work.proposal(line)
}

// match busca el movimiento que ya existe y que la línea podría ser, en este orden: si ya entró
// con otra importación se omite; si es la mensualidad de un plan de MSI, o un movimiento
// capturado a mano (o el pago a la tarjeta registrado como transferencia), se propone unirla.
// Sin parecido devuelve la decisión de importar sin movimiento.
func (work *reconciler) match(line statements.Line, hash string) (lineReview, error) {
	if id, err := work.duplicate(hash); err != nil || id != "" {
		return lineReview{decision: DecisionSkip, matchID: id, matchReason: MatchDuplicate}, err
	}
	if line.Kind == statements.KindInstallment {
		id, err := work.installment(line)
		if err != nil || id != "" {
			return lineReview{decision: DecisionMerge, matchID: id, matchReason: MatchInstallment}, err
		}
	}
	id, kind, err := work.captured(line)
	if err != nil || id == "" {
		return lineReview{decision: DecisionImport}, err
	}
	reason := MatchCaptured
	if kind == TypeCardPayment {
		reason = MatchPayment
	}
	return lineReview{decision: DecisionMerge, matchID: id, matchReason: reason}, nil
}

// duplicate busca el movimiento vivo de la cuenta que ya entró con esa misma huella.
func (work *reconciler) duplicate(hash string) (string, error) {
	const query = `
		SELECT
			id
		FROM transactions
		WHERE account_id = $1
		  AND statement_line_hash = $2
		  AND deleted_at IS NULL`
	return work.first(query, work.accountID, hash)
}

// installment busca la mensualidad de un plan de MSI de la tarjeta con el mismo número de meses,
// el mismo número de mensualidad y el mismo importe, la más cercana en fecha.
func (work *reconciler) installment(line statements.Line) (string, error) {
	if work.accountKind != KindCreditCard || line.InstallmentMonths == 0 {
		return "", nil
	}
	const query = `
		SELECT
			t.id
		FROM transactions t
		JOIN installment_plans p
			ON p.id = t.installment_plan_id
		WHERE t.account_id = $1
		  AND t.type = 'installment'
		  AND t.deleted_at IS NULL
		  AND t.statement_import_id IS NULL
		  AND p.deleted_at IS NULL
		  AND p.months = $2
		  AND t.installment_number = $3
		  AND t.amount_cents = $4
		  AND t.date BETWEEN $5::date - $6::integer AND $5::date + $6::integer
		  AND NOT (t.id = ANY ($7::uuid[]))
		ORDER BY
			abs(t.date - $5::date),
			t.created_at,
			t.id
		LIMIT 1`
	id, err := work.first(query, work.accountID, line.InstallmentMonths, line.InstallmentNumber, line.AmountCents,
		line.Date, installmentWindowDays, work.used)
	if id != "" {
		work.used = append(work.used, id)
	}
	return id, err
}

// captured busca un movimiento capturado a mano o con la captura rápida en la misma cuenta, con
// el mismo importe y sentido, a no más de tres días y sin importación ligada; el más cercano en
// fecha. Para una línea de pago se prefiere un pago a la tarjeta. Devuelve también su tipo.
func (work *reconciler) captured(line statements.Line) (string, string, error) {
	const query = `
		SELECT
			id,
			type
		FROM transactions
		WHERE account_id = $1
		  AND source IN ('manual', 'quick')
		  AND type <> 'installment'
		  AND deleted_at IS NULL
		  AND statement_import_id IS NULL
		  AND direction = $2
		  AND amount_cents = $3
		  AND date BETWEEN $4::date - $5::integer AND $4::date + $5::integer
		  AND NOT (id = ANY ($6::uuid[]))
		ORDER BY
			(type = 'card_payment') = $7 DESC,
			abs(date - $4::date),
			created_at,
			id
		LIMIT 1`
	var id, kind string
	err := work.tx.QueryRow(work.ctx, query, work.accountID, line.Direction, line.AmountCents, line.Date,
		matchWindowDays, work.used, line.Kind == statements.KindPayment).Scan(&id, &kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("finanzas: no se pudo buscar el movimiento capturado: %w", err)
	}
	work.used = append(work.used, id)
	return id, kind, nil
}

// proposal propone la categoría y la persona de una línea que se va a importar. Los pagos y las
// mensualidades no llevan categoría. La persona sale del plástico de la línea; si no trae, de la
// regla que coincida; si no, del plástico titular de la tarjeta o del dueño de la cuenta.
func (work *reconciler) proposal(line statements.Line) (lineReview, error) {
	review := lineReview{decision: DecisionImport}
	if line.Kind == statements.KindMovement {
		found, err := propose(work.ctx, work.tx, work.spaceID, work.transactionType(line), work.accountID, line.Description)
		if err != nil {
			return lineReview{}, err
		}
		review.categoryID, review.personID = found.categoryID, found.personID
	}
	if person := work.plasticPerson(line.PlasticLast4); person != "" {
		review.personID = person
	}
	if review.personID == "" {
		review.personID = work.defaultPerson()
	}
	return review, nil
}

// transactionType es el tipo con que se importaría una línea común: en una tarjeta, un cargo es
// gasto y un abono, devolución; en débito, lo que sale es gasto y lo que entra, ingreso.
func (work *reconciler) transactionType(line statements.Line) string {
	if line.Direction == statements.DirectionOut {
		return TypeExpense
	}
	if work.accountKind == KindCreditCard {
		return TypeRefund
	}
	return TypeIncome
}

// plasticPerson es la persona del plástico con esa terminación (primero los vigentes).
func (work *reconciler) plasticPerson(last4 string) string {
	if last4 == "" {
		return ""
	}
	for _, plastic := range work.plastics {
		if plastic.last4 == last4 {
			return plastic.personID
		}
	}
	return ""
}

// defaultPerson es la persona a la que se atribuye una línea sin plástico ni regla: en una
// tarjeta, la del único plástico titular vigente; si no, la dueña de la cuenta.
func (work *reconciler) defaultPerson() string {
	titular := ""
	for _, plastic := range work.plastics {
		if plastic.archived || plastic.additional {
			continue
		}
		if titular != "" && titular != plastic.personID {
			titular = ""
			break
		}
		titular = plastic.personID
	}
	if titular != "" {
		return titular
	}
	return work.ownerPersonID
}

// first devuelve el identificador del primer renglón de una consulta, o vacío si no hay.
func (work *reconciler) first(query string, arguments ...any) (string, error) {
	var id string
	err := work.tx.QueryRow(work.ctx, query, arguments...).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("finanzas: no se pudo conciliar la línea: %w", err)
	}
	return id, nil
}

// reviewLines concilia las líneas de una lectura y devuelve, por línea, su huella y lo propuesto.
func reviewLines(ctx context.Context, tx pgx.Tx, access spaces.Access, item StatementImport, lines []statements.Line) ([]string, []lineReview, error) {
	work, err := newReconciler(ctx, tx, access.Space.ID, item.AccountID, item.AccountKind)
	if err != nil {
		return nil, nil, err
	}
	occurrences := map[string]int{}
	hashes := make([]string, len(lines))
	reviews := make([]lineReview, len(lines))
	for index, line := range lines {
		hashes[index] = LineHash(item.AccountID, line, occurrences)
		if reviews[index], err = work.review(line, hashes[index]); err != nil {
			return nil, nil, err
		}
	}
	return hashes, reviews, nil
}

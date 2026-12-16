package ledger

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/merchant"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Estados calculados de un plan de meses sin intereses (D-060).
const (
	PlanActive    = "active"
	PlanFinished  = "finished"
	PlanCancelled = "cancelled"
)

// Límites de un plan de meses sin intereses.
const (
	MinPlanMonths = 2
	MaxPlanMonths = 60
	// MaxFirstStatementOffset es cuántos cortes después del de la compra puede empezar a
	// cobrarse un plan (hay bancos que cargan la primera mensualidad en el corte siguiente).
	MaxFirstStatementOffset = 2
)

// InstallmentPlan es un plan de meses sin intereses con su compra y su calendario.
type InstallmentPlan struct {
	ID              string `json:"id"`
	AccountID       string `json:"account_id"`
	AccountName     string `json:"account_name"`
	AccountCurrency string `json:"account_currency"`
	// PurchaseID es el gasto de la compra; sus datos (descripción, fecha, categoría, persona)
	// son los del plan.
	PurchaseID   string `json:"purchase_id"`
	Description  string `json:"description"`
	PurchaseDate string `json:"purchase_date"`
	CategoryName string `json:"category_name"`
	PersonName   string `json:"person_name"`
	TotalCents   int64  `json:"total_cents"`
	Months       int    `json:"months"`
	// MonthlyCents es la mensualidad; la última absorbe el redondeo.
	MonthlyCents int64 `json:"monthly_cents"`
	// Status es uno de los estados Plan*.
	Status string `json:"status"`
	// Mensualidades ya cargadas (su corte es hoy o antes) y las que faltan, sin las canceladas.
	ChargedCount   int   `json:"charged_count"`
	ChargedCents   int64 `json:"charged_cents"`
	RemainingCount int   `json:"remaining_count"`
	RemainingCents int64 `json:"remaining_cents"`
	// NextDate es el corte de la siguiente mensualidad por cargar y LastDate, el de la última
	// vigente (AAAA-MM-DD). NextDate es nulo si ya no falta ninguna.
	NextDate    *string    `json:"next_date"`
	LastDate    string     `json:"last_date"`
	CreatedBy   string     `json:"created_by"`
	CancelledAt *time.Time `json:"cancelled_at"`
	CreatedAt   time.Time  `json:"created_at"`
	// CanEdit dice si quien consulta puede cancelarlo o borrarlo: el Titular, o el Editor que
	// lo capturó.
	CanEdit      bool          `json:"can_edit"`
	Installments []Installment `json:"installments"`
}

// Installment es una mensualidad de un plan: se carga en el corte de su periodo.
type Installment struct {
	ID          string `json:"id"`
	Number      int    `json:"number"`
	Date        string `json:"date"`
	AmountCents int64  `json:"amount_cents"`
	PeriodID    string `json:"period_id"`
	// Charged dice si ya se cargó (su corte es hoy o antes); Cancelled, si se canceló con el
	// plan.
	Charged   bool `json:"charged"`
	Cancelled bool `json:"cancelled"`
}

// InstallmentPlanInput son los datos del alta de un plan: los de la compra y los del plan.
type InstallmentPlanInput struct {
	AccountID string
	// Date es la fecha de la compra, AAAA-MM-DD. Vacía usa hoy, en la zona del espacio.
	Date        string
	Description string
	Notes       string
	TotalCents  int64
	Months      int
	// FirstStatementOffset es en qué corte se carga la primera mensualidad: 0 en el que
	// contiene la compra, 1 en el siguiente, hasta MaxFirstStatementOffset.
	FirstStatementOffset int
	CategoryID           string
	PersonID             string
	PlasticID            string
	IsBusiness           *bool
}

// Commitments es la vista de compromisos de MSI del espacio (sección 9.3): los planes vigentes,
// la mensualidad de cada tarjeta y cómo baja el compromiso mes a mes.
type Commitments struct {
	Plans  []InstallmentPlan `json:"plans"`
	Cards  []CardCommitment  `json:"cards"`
	Months []CommitmentMonth `json:"months"`
}

// CardCommitment es lo que una tarjeta tiene comprometido en MSI: la suma de las siguientes
// mensualidades de sus planes vigentes y el corte en que termina el último.
type CardCommitment struct {
	AccountID    string `json:"account_id"`
	AccountName  string `json:"account_name"`
	Currency     string `json:"currency"`
	MonthlyCents int64  `json:"monthly_cents"`
	PlansCount   int    `json:"plans_count"`
	EndsOn       string `json:"ends_on"`
}

// CommitmentMonth es lo que suman las mensualidades por cargar de un mes (AAAA-MM), por moneda.
type CommitmentMonth struct {
	Month   string           `json:"month"`
	Amounts []CurrencyAmount `json:"amounts"`
}

// CurrencyAmount es un importe en una moneda.
type CurrencyAmount struct {
	Currency string `json:"currency"`
	Cents    int64  `json:"cents"`
}

// planStatus decide el estado de un plan: cancelado, terminado (ya se cargaron todas sus
// mensualidades vigentes) o activo.
func planStatus(plan InstallmentPlan) string {
	switch {
	case plan.CancelledAt != nil:
		return PlanCancelled
	case plan.RemainingCount == 0:
		return PlanFinished
	default:
		return PlanActive
	}
}

// listPlans lee los planes de MSI vivos (no borrados) del espacio, o de una tarjeta si accountID
// no es vacío, con su calendario y su estado a la fecha today. Van de la compra más reciente a
// la más antigua.
func (service *Service) listPlans(ctx context.Context, tx pgx.Tx, access spaces.Access, accountID string, today time.Time) ([]InstallmentPlan, error) {
	return queryPlans(ctx, tx, access, accountID, "", today)
}

// queryPlans es la consulta de listPlans, que además filtra por plan si planID no es vacío.
func queryPlans(ctx context.Context, tx pgx.Tx, access spaces.Access, accountID string, planID string, today time.Time) ([]InstallmentPlan, error) {
	const query = `
		SELECT
			pl.id,
			pl.account_id,
			a.name,
			a.currency,
			coalesce(purchase.id::text, ''),
			coalesce(purchase.description, ''),
			coalesce(to_char(purchase.date, 'YYYY-MM-DD'), ''),
			coalesce(c.name, ''),
			coalesce(person.name, ''),
			pl.total_cents,
			pl.months,
			pl.monthly_cents,
			coalesce(pl.created_by::text, ''),
			pl.cancelled_at,
			pl.created_at
		FROM installment_plans pl
		JOIN accounts a
			ON a.id = pl.account_id
		LEFT JOIN transactions purchase
			ON purchase.installment_plan_id = pl.id
			AND purchase.type = 'expense'
		LEFT JOIN categories c
			ON c.id = purchase.category_id
		LEFT JOIN people person
			ON person.id = purchase.person_id
		WHERE pl.space_id = $1
		  AND pl.deleted_at IS NULL
		  AND ($2::uuid IS NULL OR pl.account_id = $2)
		  AND ($3::uuid IS NULL OR pl.id = $3)
		ORDER BY
			purchase.date DESC,
			pl.created_at DESC,
			pl.id DESC`
	rows, err := tx.Query(ctx, query, access.Space.ID, nullable(accountID), nullable(planID))
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los planes de meses sin intereses: %w", err)
	}
	plans, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (InstallmentPlan, error) {
		var (
			plan   InstallmentPlan
			months int16
		)
		err := row.Scan(
			&plan.ID,
			&plan.AccountID,
			&plan.AccountName,
			&plan.AccountCurrency,
			&plan.PurchaseID,
			&plan.Description,
			&plan.PurchaseDate,
			&plan.CategoryName,
			&plan.PersonName,
			&plan.TotalCents,
			&months,
			&plan.MonthlyCents,
			&plan.CreatedBy,
			&plan.CancelledAt,
			&plan.CreatedAt,
		)
		plan.Months = int(months)
		return plan, err
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer un plan de meses sin intereses: %w", err)
	}
	if len(plans) == 0 {
		return []InstallmentPlan{}, nil
	}

	const installmentsQuery = `
		SELECT
			i.id,
			i.installment_plan_id,
			i.installment_number,
			to_char(i.date, 'YYYY-MM-DD'),
			i.amount_cents,
			i.card_period_id,
			i.deleted_at IS NOT NULL
		FROM transactions i
		JOIN installment_plans pl
			ON pl.id = i.installment_plan_id
		WHERE i.space_id = $1
		  AND i.type = 'installment'
		  AND pl.deleted_at IS NULL
		  AND ($2::uuid IS NULL OR pl.account_id = $2)
		  AND ($3::uuid IS NULL OR pl.id = $3)
		ORDER BY
			i.installment_plan_id,
			i.installment_number`
	rows, err = tx.Query(ctx, installmentsQuery, access.Space.ID, nullable(accountID), nullable(planID))
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer las mensualidades: %w", err)
	}
	byPlan := map[string][]Installment{}
	todayText := today.Format(time.DateOnly)
	for rows.Next() {
		var (
			item   Installment
			planOf string
			number int16
		)
		if err := rows.Scan(&item.ID, &planOf, &number, &item.Date, &item.AmountCents, &item.PeriodID, &item.Cancelled); err != nil {
			rows.Close()
			return nil, fmt.Errorf("finanzas: no se pudo leer una mensualidad: %w", err)
		}
		item.Number = int(number)
		item.Charged = !item.Cancelled && item.Date <= todayText
		byPlan[planOf] = append(byPlan[planOf], item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer las mensualidades: %w", err)
	}

	for index := range plans {
		plan := &plans[index]
		plan.Installments = byPlan[plan.ID]
		if plan.Installments == nil {
			plan.Installments = []Installment{}
		}
		for _, item := range plan.Installments {
			switch {
			case item.Cancelled:
			case item.Charged:
				plan.ChargedCount++
				plan.ChargedCents += item.AmountCents
				plan.LastDate = item.Date
			default:
				plan.RemainingCount++
				plan.RemainingCents += item.AmountCents
				plan.LastDate = item.Date
				if plan.NextDate == nil {
					date := item.Date
					plan.NextDate = &date
				}
			}
		}
		plan.Status = planStatus(*plan)
		plan.CanEdit = canEditPlan(access, *plan)
	}
	return plans, nil
}

// canEditPlan dice si quien entró al espacio puede cancelar o borrar un plan: el Titular,
// cualquiera; el Editor, los que él capturó. La base aplica la misma regla.
func canEditPlan(access spaces.Access, plan InstallmentPlan) bool {
	role := access.Space.Role
	if role.Can(spaces.ActionEditOthersMovements) {
		return true
	}
	return role.Can(spaces.ActionEditOwnMovements) && plan.CreatedBy == access.Caller.Identity.UserID
}

// findPlan lee un plan vivo del espacio. Devuelve platform.ErrNotFound si no existe ahí.
func findPlan(ctx context.Context, tx pgx.Tx, access spaces.Access, planID string, today time.Time) (InstallmentPlan, error) {
	if !db.IsUUID(planID) {
		return InstallmentPlan{}, platform.ErrNotFound
	}
	plans, err := queryPlans(ctx, tx, access, "", planID, today)
	if err != nil {
		return InstallmentPlan{}, err
	}
	if len(plans) == 0 {
		return InstallmentPlan{}, platform.ErrNotFound
	}
	return plans[0], nil
}

// InstallmentPlans devuelve los planes de MSI de una tarjeta. Los ve cualquier miembro.
func (service *Service) InstallmentPlans(ctx context.Context, caller platform.Caller, spaceID string, accountID string) ([]InstallmentPlan, error) {
	var plans []InstallmentPlan
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		account, err := findCard(ctx, tx, access.Space.ID, accountID)
		if err != nil {
			return err
		}
		plans, err = service.listPlans(ctx, tx, access, account.ID, service.today(access))
		return err
	})
	return plans, err
}

// CreateInstallmentPlan da de alta una compra a meses sin intereses: el gasto completo en la
// tarjeta, ligado al plan, y todas sus mensualidades, una por periodo desde el elegido (D-060).
// Lo hacen el Titular y el Editor.
func (service *Service) CreateInstallmentPlan(ctx context.Context, caller platform.Caller, spaceID string, input InstallmentPlanInput) (InstallmentPlan, error) {
	var created InstallmentPlan
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		if input.AccountID != "" {
			_, err := findCard(ctx, tx, access.Space.ID, input.AccountID)
			switch {
			case errors.Is(err, platform.ErrNotFound):
				problems.add("account_id", "Elige una tarjeta de crédito del espacio.")
			case err != nil:
				return err
			}
		}
		purchase := TransactionInput{
			Type:        TypeExpense,
			AccountID:   input.AccountID,
			Date:        input.Date,
			Description: input.Description,
			Notes:       input.Notes,
			AmountCents: input.TotalCents,
			CategoryID:  input.CategoryID,
			PersonID:    input.PersonID,
			PlasticID:   input.PlasticID,
			IsBusiness:  input.IsBusiness,
		}
		row := service.checkTransaction(ctx, tx, access, purchase, nil, problems)
		if problems.fields["amount_cents"] != "" {
			problems.fields["total_cents"] = problems.fields["amount_cents"]
			delete(problems.fields, "amount_cents")
		}
		if input.Months < MinPlanMonths || input.Months > MaxPlanMonths {
			problems.add("months", fmt.Sprintf("Los meses van de %d a %d.", MinPlanMonths, MaxPlanMonths))
		} else if row.amount > 0 && row.amount < int64(input.Months) {
			problems.add("total_cents", "El total no alcanza para un centavo por mes.")
		}
		if input.FirstStatementOffset < 0 || input.FirstStatementOffset > MaxFirstStatementOffset {
			problems.add("first_statement_offset", "La primera mensualidad va en el corte de la compra o en uno de los dos siguientes.")
		}
		if err := problems.err(); err != nil {
			return err
		}

		// Los periodos que cubren las mensualidades, desde el que contiene la compra.
		purchaseDate, _ := time.Parse(time.DateOnly, row.date)
		lastNeeded := purchaseDate.AddDate(0, input.Months+input.FirstStatementOffset+1, 0)
		if err := ensurePeriods(ctx, tx, row.accountID, lastNeeded); err != nil {
			return err
		}
		periods, err := periodsFrom(ctx, tx, row.accountID, row.date, input.FirstStatementOffset+input.Months)
		if err != nil {
			return err
		}
		if len(periods) < input.FirstStatementOffset+input.Months {
			return fmt.Errorf("finanzas: faltan periodos para las mensualidades (%d de %d)", len(periods), input.FirstStatementOffset+input.Months)
		}
		periods = periods[input.FirstStatementOffset:]

		planID := db.NewID()
		monthly := row.amount / int64(input.Months)
		const insertPlan = `
			INSERT INTO installment_plans (
				id,
				client_id,
				space_id,
				account_id,
				total_cents,
				months,
				monthly_cents,
				first_period_id
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
		_, err = tx.Exec(ctx, insertPlan,
			planID,
			access.Caller.Identity.ClientID,
			access.Space.ID,
			row.accountID,
			row.amount,
			input.Months,
			monthly,
			periods[0].id,
		)
		if err != nil {
			return err
		}
		purchaseID, err := insertTransaction(ctx, tx, access, row, SourceManual, planID)
		if err != nil {
			return err
		}
		for number := 1; number <= input.Months; number++ {
			amount := monthly
			if number == input.Months {
				amount = row.amount - monthly*int64(input.Months-1)
			}
			if err := insertInstallment(ctx, tx, access, row, planID, number, amount, periods[number-1]); err != nil {
				return err
			}
		}
		after := map[string]any{
			"account_id":      row.accountID,
			"purchase_id":     purchaseID,
			"total_cents":     row.amount,
			"months":          input.Months,
			"monthly_cents":   monthly,
			"first_period_id": periods[0].id,
			"first_statement": periods[0].statementDate,
		}
		if err := record(ctx, tx, access, audit.ActionInstallmentPlanCreated, audit.EntityInstallmentPlan, planID, nil, after); err != nil {
			return err
		}
		created, err = findPlan(ctx, tx, access, planID, service.today(access))
		return err
	})
	if err != nil {
		return InstallmentPlan{}, openingDateError(err, "date")
	}
	return created, nil
}

// periodRef es lo que hace falta de un periodo para fechar una mensualidad.
type periodRef struct {
	id            string
	statementDate string
}

// periodsFrom lee hasta count periodos de una tarjeta desde el que contiene la fecha date, en
// orden. Los periodos deben estar generados (ensurePeriods).
func periodsFrom(ctx context.Context, tx pgx.Tx, accountID string, date string, count int) ([]periodRef, error) {
	const query = `
		SELECT
			p.id,
			to_char(p.statement_date, 'YYYY-MM-DD')
		FROM card_periods p
		WHERE p.account_id = $1
		  AND p.statement_date >= $2
		ORDER BY p.statement_date
		LIMIT $3`
	rows, err := tx.Query(ctx, query, accountID, date, count)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los periodos de la tarjeta: %w", err)
	}
	periods, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (periodRef, error) {
		var period periodRef
		err := row.Scan(&period.id, &period.statementDate)
		return period, err
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer un periodo de la tarjeta: %w", err)
	}
	return periods, nil
}

// insertInstallment guarda una mensualidad de un plan: un movimiento installment fechado en el
// corte de su periodo, con la descripción, persona, plástico y marca de negocio de la compra y
// sin categoría (no es gasto: la compra ya lo es).
func insertInstallment(ctx context.Context, tx pgx.Tx, access spaces.Access, purchase transactionRow, planID string, number int, amount int64, period periodRef) error {
	const insert = `
		INSERT INTO transactions (
			id,
			client_id,
			space_id,
			account_id,
			date,
			description,
			merchant_key,
			notes,
			direction,
			amount_cents,
			type,
			person_id,
			plastic_id,
			is_business,
			source,
			status,
			card_period_id,
			installment_plan_id,
			installment_number
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, '', $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`
	_, err := tx.Exec(ctx, insert,
		db.NewID(),
		access.Caller.Identity.ClientID,
		access.Space.ID,
		purchase.accountID,
		period.statementDate,
		purchase.description,
		merchant.Key(purchase.description),
		DirectionOut,
		amount,
		TypeInstallment,
		nullable(purchase.personID),
		nullable(purchase.plasticID),
		purchase.isBusiness,
		SourceInstallment,
		StatusConfirmed,
		period.id,
		planID,
		number,
	)
	return err
}

// CancelInstallmentPlan cancela un plan de MSI: las mensualidades que aún no se cargan se borran
// (borrado lógico) y la compra se queda, porque el gasto ocurrió (D-060). Lo hacen el Titular y
// el Editor que lo capturó. Cancelar uno ya cancelado no hace nada.
func (service *Service) CancelInstallmentPlan(ctx context.Context, caller platform.Caller, spaceID string, planID string) (InstallmentPlan, error) {
	return service.changePlan(ctx, caller, spaceID, planID, func(tx pgx.Tx, access spaces.Access, current InstallmentPlan, today time.Time) error {
		switch current.Status {
		case PlanCancelled:
			return nil
		case PlanFinished:
			return &platform.ConflictError{Message: "El plan ya terminó: todas sus mensualidades se cargaron."}
		}
		now := service.now()
		const cancel = `
			UPDATE installment_plans
			SET cancelled_at = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, cancel, current.ID, now); err != nil {
			return err
		}
		const dropPending = `
			UPDATE transactions
			SET deleted_at = $3
			WHERE installment_plan_id = $1
			  AND type = 'installment'
			  AND deleted_at IS NULL
			  AND date > $2`
		result, err := tx.Exec(ctx, dropPending, current.ID, today.Format(time.DateOnly), now)
		if err != nil {
			return err
		}
		if int(result.RowsAffected()) != current.RemainingCount {
			return spaces.ErrForbidden
		}
		after := map[string]any{
			"cancelled_installments": current.RemainingCount,
			"cancelled_cents":        current.RemainingCents,
		}
		return record(ctx, tx, access, audit.ActionInstallmentPlanCancelled, audit.EntityInstallmentPlan, current.ID, nil, after)
	})
}

// DeleteInstallmentPlan borra un plan capturado por error, con su compra y sus mensualidades
// (borrado lógico). Lo hacen el Titular y el Editor que lo capturó. Un plan borrado no se
// restaura: se captura de nuevo.
func (service *Service) DeleteInstallmentPlan(ctx context.Context, caller platform.Caller, spaceID string, planID string) error {
	_, err := service.changePlan(ctx, caller, spaceID, planID, func(tx pgx.Tx, access spaces.Access, current InstallmentPlan, today time.Time) error {
		now := service.now()
		const deletePlan = `
			UPDATE installment_plans
			SET deleted_at = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, deletePlan, current.ID, now); err != nil {
			return err
		}
		const deleteMovements = `
			UPDATE transactions
			SET deleted_at = $2
			WHERE installment_plan_id = $1
			  AND deleted_at IS NULL`
		if _, err := tx.Exec(ctx, deleteMovements, current.ID, now); err != nil {
			return err
		}
		if current.PurchaseID != "" {
			if err := record(ctx, tx, access, audit.ActionTransactionDeleted, audit.EntityTransaction, current.PurchaseID, nil, nil); err != nil {
				return err
			}
		}
		before := map[string]any{
			"description":   current.Description,
			"purchase_date": current.PurchaseDate,
			"total_cents":   current.TotalCents,
			"months":        current.Months,
		}
		return record(ctx, tx, access, audit.ActionInstallmentPlanDeleted, audit.EntityInstallmentPlan, current.ID, before, nil)
	})
	return err
}

// changePlan es el molde de los cambios a un plan: entra al espacio con permiso de editar lo
// propio, revisa que quien llama pueda tocar este plan, lo bloquea, corre el cambio y lo devuelve
// como quedó (vacío si se borró).
func (service *Service) changePlan(ctx context.Context, caller platform.Caller, spaceID string, planID string, work func(tx pgx.Tx, access spaces.Access, current InstallmentPlan, today time.Time) error) (InstallmentPlan, error) {
	var updated InstallmentPlan
	need := spaces.Need{Action: spaces.ActionEditOwnMovements, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		today := service.today(access)
		current, err := findPlan(ctx, tx, access, planID, today)
		if err != nil {
			return err
		}
		if !current.CanEdit {
			return spaces.ErrForbidden
		}
		// Ahora sí se bloquea: la base solo deja bloquear lo que el usuario puede cambiar.
		const lock = `
			SELECT id
			FROM installment_plans
			WHERE id = $1
			  AND deleted_at IS NULL
			FOR UPDATE`
		var locked string
		if err := tx.QueryRow(ctx, lock, current.ID).Scan(&locked); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrNotFound
			}
			return fmt.Errorf("finanzas: no se pudo bloquear el plan: %w", err)
		}
		current, err = findPlan(ctx, tx, access, planID, today)
		if err != nil {
			return err
		}
		if err := work(tx, access, current, today); err != nil {
			return err
		}
		plans, err := queryPlans(ctx, tx, access, "", current.ID, today)
		if err != nil {
			return err
		}
		if len(plans) == 1 {
			updated = plans[0]
		}
		return nil
	})
	if err != nil {
		return InstallmentPlan{}, err
	}
	return updated, nil
}

// InstallmentCommitments devuelve la vista de compromisos de MSI del espacio: los planes
// vigentes, la mensualidad comprometida de cada tarjeta y lo que suman las mensualidades por
// cargar mes a mes, por moneda (sección 9.3). La ve cualquier miembro.
func (service *Service) InstallmentCommitments(ctx context.Context, caller platform.Caller, spaceID string) (Commitments, error) {
	commitments := Commitments{Plans: []InstallmentPlan{}, Cards: []CardCommitment{}, Months: []CommitmentMonth{}}
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		plans, err := service.listPlans(ctx, tx, access, "", service.today(access))
		if err != nil {
			return err
		}
		cards := map[string]*CardCommitment{}
		months := map[string]map[string]int64{}
		for _, plan := range plans {
			if plan.Status != PlanActive {
				continue
			}
			commitments.Plans = append(commitments.Plans, plan)
			card := cards[plan.AccountID]
			if card == nil {
				card = &CardCommitment{AccountID: plan.AccountID, AccountName: plan.AccountName, Currency: plan.AccountCurrency}
				cards[plan.AccountID] = card
			}
			card.PlansCount++
			if plan.LastDate > card.EndsOn {
				card.EndsOn = plan.LastDate
			}
			next := true
			for _, item := range plan.Installments {
				if item.Cancelled || item.Charged {
					continue
				}
				if next {
					card.MonthlyCents += item.AmountCents
					next = false
				}
				month := item.Date[:7]
				if months[month] == nil {
					months[month] = map[string]int64{}
				}
				months[month][plan.AccountCurrency] += item.AmountCents
			}
		}
		for _, card := range cards {
			commitments.Cards = append(commitments.Cards, *card)
		}
		sort.Slice(commitments.Cards, func(i, j int) bool {
			return commitments.Cards[i].AccountName < commitments.Cards[j].AccountName
		})
		for month, amounts := range months {
			entry := CommitmentMonth{Month: month, Amounts: []CurrencyAmount{}}
			for currency, cents := range amounts {
				entry.Amounts = append(entry.Amounts, CurrencyAmount{Currency: currency, Cents: cents})
			}
			sort.Slice(entry.Amounts, func(i, j int) bool {
				return entry.Amounts[i].Currency < entry.Amounts[j].Currency
			})
			commitments.Months = append(commitments.Months, entry)
		}
		sort.Slice(commitments.Months, func(i, j int) bool {
			return commitments.Months[i].Month < commitments.Months[j].Month
		})
		return nil
	})
	return commitments, err
}

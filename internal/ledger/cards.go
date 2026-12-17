package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/merchant"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Estados calculados de un periodo de tarjeta (sección 9.2, D-060). No se guardan: dependen de
// la fecha de hoy y de los pagos, que pueden cambiar.
const (
	// PeriodOpen es el periodo en curso: todavía no corta.
	PeriodOpen = "open"
	// PeriodPending es un periodo cortado que aún no llega a su límite y no está pagado.
	PeriodPending = "pending"
	// PeriodPaid es «Pagado sin intereses»: lo pagado alcanza la meta.
	PeriodPaid = "paid"
	// PeriodPartial pasó el límite con un pago de al menos el mínimo, sin llegar a la meta.
	PeriodPartial = "partial"
	// PeriodOverdue pasó el límite con un pago menor al mínimo.
	PeriodOverdue = "overdue"
)

// CardPeriod es un periodo de una tarjeta: sus fechas, los datos de su estado de cuenta (nulos
// mientras no se capturan) y lo que se calcula con los movimientos de Konto.
type CardPeriod struct {
	ID        string `json:"id"`
	AccountID string `json:"account_id"`
	// Fechas AAAA-MM-DD: el periodo va de PeriodStart a StatementDate (el corte), ambos
	// incluidos, y se paga a más tardar en DueDate.
	PeriodStart   string `json:"period_start"`
	StatementDate string `json:"statement_date"`
	DueDate       string `json:"due_date"`
	// Datos del estado de cuenta, capturados a mano o leídos del PDF importado.
	StatementBalanceCents *int64 `json:"statement_balance_cents"`
	// El pago mínimo y el pago para no generar intereses siempre tienen valor: el confirmado o,
	// si falta, la estimación de Konto. Su origen (Payment*) dice cuál es (D-062).
	MinimumPaymentCents     *int64  `json:"minimum_payment_cents"`
	MinimumPaymentSource    string  `json:"minimum_payment_source"`
	NoInterestPaymentCents  *int64  `json:"no_interest_payment_cents"`
	NoInterestPaymentSource string  `json:"no_interest_payment_source"`
	InterestChargedCents    *int64  `json:"interest_charged_cents"`
	FeesChargedCents        *int64  `json:"fees_charged_cents"`
	Source                  *string `json:"source"`
	Notes                   string  `json:"notes"`
	// Status es uno de los estados Period*.
	Status string `json:"status"`
	// ChargesCents son los cargos del periodo capturados en Konto (gastos y demás salidas, sin
	// las mensualidades de MSI) e InstallmentsCents, las mensualidades que se cargan en su corte.
	ChargesCents      int64 `json:"charges_cents"`
	InstallmentsCents int64 `json:"installments_cents"`
	// DebtAtStatementCents es la deuda calculada con Konto al final del día de corte.
	DebtAtStatementCents int64 `json:"debt_at_statement_cents"`
	// TargetCents es la meta de pago: el pago para no generar intereses, confirmado o estimado
	// (TargetEstimated).
	TargetCents     int64 `json:"target_cents"`
	TargetEstimated bool  `json:"target_estimated"`
	// PaidCents es lo pagado después del corte y hasta el límite, lo que cuenta para el estado;
	// PaidBeforeStatementCents, lo pagado entre el límite anterior y el corte, que ya bajó el
	// saldo al corte y se muestra aparte.
	PaidCents                int64 `json:"paid_cents"`
	PaidBeforeStatementCents int64 `json:"paid_before_statement_cents"`
	// RemainingCents es lo que falta para la meta (cero si ya se alcanzó).
	RemainingCents int64 `json:"remaining_cents"`
	// Días que faltan para el corte y para el límite de pago, contados desde hoy en la zona del
	// espacio (negativos si ya pasaron).
	DaysToStatement int       `json:"days_to_statement"`
	DaysToDue       int       `json:"days_to_due"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// CardSummary es una tarjeta como se ve en la lista: su saldo, su crédito disponible, el
// periodo en curso y el último periodo cortado, cuyo estado es el de la tarjeta.
type CardSummary struct {
	Account
	// AvailableCreditCents es el límite menos la deuda; nulo si la tarjeta no tiene límite.
	AvailableCreditCents *int64 `json:"available_credit_cents"`
	// CurrentPeriod es el periodo que contiene el día de hoy.
	CurrentPeriod *CardPeriod `json:"current_period"`
	// PaymentPeriod es el último periodo cortado: el que hay que pagar o ya se pagó.
	PaymentPeriod *CardPeriod `json:"payment_period"`
	// InstallmentsMonthlyCents es lo que suman las mensualidades de MSI del siguiente corte.
	InstallmentsMonthlyCents int64 `json:"installments_monthly_cents"`
}

// CardDetail es la pantalla de una tarjeta: el resumen, su historial de periodos (del más
// reciente al más antiguo, sin los futuros) y sus planes de MSI.
type CardDetail struct {
	CardSummary
	Periods []CardPeriod      `json:"periods"`
	Plans   []InstallmentPlan `json:"plans"`
}

// CardPeriodInput son los datos del estado de cuenta de un periodo. nil deja el dato sin
// capturar; la edición manda todos, como el formulario.
type CardPeriodInput struct {
	StatementBalanceCents  *int64
	MinimumPaymentCents    *int64
	NoInterestPaymentCents *int64
	InterestChargedCents   *int64
	FeesChargedCents       *int64
	Notes                  string
}

// CardCreditInput son los datos de un abono a la tarjeta sin cuenta de origen: un pago hecho
// desde algo que no se controla en Konto (sección 9.2).
type CardCreditInput struct {
	// Date es AAAA-MM-DD. Vacía usa hoy, en la zona del espacio.
	Date        string
	AmountCents int64
	Description string
	Notes       string
}

// ensurePeriods genera los periodos que le falten a una tarjeta hasta el que contiene through,
// con la función de la base (corre como el dueño, para que también un Lector los vea al día).
func ensurePeriods(ctx context.Context, tx pgx.Tx, accountID string, through time.Time) error {
	const query = `SELECT konto_ensure_card_periods($1, $2)`
	if _, err := tx.Exec(ctx, query, accountID, through.Format(time.DateOnly)); err != nil {
		return fmt.Errorf("finanzas: no se pudieron generar los periodos de la tarjeta: %w", err)
	}
	return nil
}

// recalculatePeriods recalcula los periodos de una tarjeta que no han cortado después de cambiar
// su ciclo (D-060), con la fecha de hoy en la zona del espacio. Lo hace el Titular.
func (service *Service) recalculatePeriods(ctx context.Context, tx pgx.Tx, access spaces.Access, accountID string) error {
	const query = `SELECT konto_recalculate_card_periods($1, $2)`
	today := service.today(access).Format(time.DateOnly)
	if _, err := tx.Exec(ctx, query, accountID, today); err != nil {
		return fmt.Errorf("finanzas: no se pudieron recalcular los periodos de la tarjeta: %w", err)
	}
	return nil
}

// cardPeriods lee los periodos de una tarjeta desde su inicio, del más antiguo al más reciente,
// con lo que se calcula de sus movimientos y su estado a la fecha today. Los periodos deben
// estar generados (ensurePeriods). Los que cortan antes del inicio de la cuenta (porque el inicio
// se movió después) no se devuelven.
func cardPeriods(ctx context.Context, tx pgx.Tx, account Account, today time.Time) ([]CardPeriod, error) {
	const query = `
		WITH periods AS (
			SELECT
				p.id,
				p.period_start,
				p.statement_date,
				p.due_date,
				lag(p.due_date) OVER (ORDER BY p.statement_date) AS previous_due,
				p.statement_balance_cents,
				p.minimum_payment_cents,
				p.minimum_payment_source,
				p.no_interest_payment_cents,
				p.no_interest_payment_source,
				p.interest_charged_cents,
				p.fees_charged_cents,
				p.source,
				p.notes,
				p.updated_at
			FROM card_periods p
			WHERE p.account_id = $1
		),
		movements AS (
			SELECT
				t.date,
				t.type,
				t.direction,
				t.amount_cents,
				t.card_period_id,
				t.installment_plan_id
			FROM transactions t
			WHERE t.account_id = $1
			  AND t.deleted_at IS NULL
			  AND t.date >= $2
		)
		SELECT
			p.id,
			to_char(p.period_start, 'YYYY-MM-DD'),
			to_char(p.statement_date, 'YYYY-MM-DD'),
			to_char(p.due_date, 'YYYY-MM-DD'),
			p.statement_balance_cents,
			p.minimum_payment_cents,
			p.minimum_payment_source,
			p.no_interest_payment_cents,
			p.no_interest_payment_source,
			p.interest_charged_cents,
			p.fees_charged_cents,
			p.source,
			p.notes,
			p.updated_at,
			coalesce((
				SELECT sum(m.amount_cents)
				FROM movements m
				WHERE m.type <> 'installment'
				  AND m.direction = 'out'
				  AND m.date BETWEEN p.period_start AND p.statement_date
			), 0),
			coalesce((
				SELECT sum(CASE WHEN m.direction = 'out' THEN m.amount_cents ELSE -m.amount_cents END)
				FROM movements m
				WHERE m.type <> 'installment'
				  AND m.date BETWEEN p.period_start AND p.statement_date
			), 0),
			coalesce((
				SELECT sum(m.amount_cents)
				FROM movements m
				WHERE m.type = 'installment'
				  AND m.card_period_id = p.id
			), 0),
			coalesce((
				SELECT sum(m.amount_cents)
				FROM movements m
				WHERE m.type = 'card_payment'
				  AND m.direction = 'in'
				  AND m.date > p.statement_date
				  AND m.date <= p.due_date
			), 0),
			coalesce((
				SELECT sum(m.amount_cents)
				FROM movements m
				WHERE m.type = 'card_payment'
				  AND m.direction = 'in'
				  AND m.date > coalesce(p.previous_due, p.period_start - 1)
				  AND m.date <= p.statement_date
			), 0),
			coalesce((
				SELECT sum(future.amount_cents)
				FROM movements future
				JOIN movements purchase
					ON purchase.installment_plan_id = future.installment_plan_id
					AND purchase.type = 'expense'
				WHERE future.type = 'installment'
				  AND future.date > p.statement_date
				  AND purchase.date <= p.statement_date
			), 0)
		FROM periods p
		ORDER BY p.statement_date`
	rows, err := tx.Query(ctx, query, account.ID, account.OpeningDate)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los periodos de la tarjeta: %w", err)
	}
	var (
		periods []CardPeriod
		debt    = account.OpeningBalanceCents
	)
	for rows.Next() {
		var (
			period                  CardPeriod
			net, futureInstallments int64
		)
		err := rows.Scan(
			&period.ID,
			&period.PeriodStart,
			&period.StatementDate,
			&period.DueDate,
			&period.StatementBalanceCents,
			&period.MinimumPaymentCents,
			&period.MinimumPaymentSource,
			&period.NoInterestPaymentCents,
			&period.NoInterestPaymentSource,
			&period.InterestChargedCents,
			&period.FeesChargedCents,
			&period.Source,
			&period.Notes,
			&period.UpdatedAt,
			&period.ChargesCents,
			&net,
			&period.InstallmentsCents,
			&period.PaidCents,
			&period.PaidBeforeStatementCents,
			&futureInstallments,
		)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("finanzas: no se pudo leer un periodo de la tarjeta: %w", err)
		}
		// Los periodos son contiguos: la deuda al corte es la del corte anterior más lo que se
		// movió en el periodo. El saldo inicial cuenta desde el periodo que contiene el inicio.
		debt += net
		if period.StatementDate < account.OpeningDate {
			debt = account.OpeningBalanceCents
			continue
		}
		period.AccountID = account.ID
		period.DebtAtStatementCents = debt
		completePeriod(&period, debt-futureInstallments, account.CreditLimitCents, today)
		periods = append(periods, period)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los periodos de la tarjeta: %w", err)
	}
	return periods, nil
}

// completePeriod completa un periodo leído de la base: estima el pago para no generar intereses
// y el pago mínimo que no estén confirmados (D-062) y calcula la meta, lo que falta, los días y
// el estado (D-060). debtEstimate es la deuda al corte calculada con Konto menos las
// mensualidades de MSI que todavía no se cargan; creditLimit, el límite de la tarjeta (nil si no
// se capturó).
func completePeriod(period *CardPeriod, debtEstimate int64, creditLimit *int64, today time.Time) {
	if period.NoInterestPaymentSource == PaymentEstimated || period.NoInterestPaymentCents == nil {
		estimate := estimateNoInterestPayment(period.StatementBalanceCents, debtEstimate)
		period.NoInterestPaymentCents = &estimate
		period.NoInterestPaymentSource = PaymentEstimated
	}
	if period.MinimumPaymentSource == PaymentEstimated || period.MinimumPaymentCents == nil {
		estimate := estimateMinimumPayment(*period.NoInterestPaymentCents, period.InstallmentsCents,
			period.InterestChargedCents, period.FeesChargedCents, creditLimit)
		period.MinimumPaymentCents = &estimate
		period.MinimumPaymentSource = PaymentEstimated
	}
	period.TargetCents = *period.NoInterestPaymentCents
	period.TargetEstimated = period.NoInterestPaymentSource == PaymentEstimated
	period.RemainingCents = max(period.TargetCents-period.PaidCents, 0)
	statement, _ := time.Parse(time.DateOnly, period.StatementDate)
	due, _ := time.Parse(time.DateOnly, period.DueDate)
	period.DaysToStatement = daysBetween(today, statement)
	period.DaysToDue = daysBetween(today, due)
	period.Status = periodStatus(*period, today.Format(time.DateOnly))
}

// periodStatus decide el estado de un periodo con su meta, su mínimo (confirmado o estimado) y lo
// pagado ya calculados, a la fecha today (AAAA-MM-DD, en la zona del espacio). Ver D-060.
func periodStatus(period CardPeriod, today string) string {
	switch {
	case today <= period.StatementDate:
		return PeriodOpen
	case period.TargetCents <= 0 || period.PaidCents >= period.TargetCents:
		return PeriodPaid
	case today <= period.DueDate:
		return PeriodPending
	case period.MinimumPaymentCents != nil && period.PaidCents >= *period.MinimumPaymentCents:
		return PeriodPartial
	case period.MinimumPaymentCents == nil && period.PaidCents > 0:
		return PeriodPartial
	default:
		return PeriodOverdue
	}
}

// daysBetween cuenta los días de from a to (negativo si to es anterior). Las dos fechas son
// medianoche UTC, como las de today().
func daysBetween(from time.Time, to time.Time) int {
	return int(to.Sub(from).Hours() / 24)
}

// summarize arma el resumen de una tarjeta con sus periodos ya calculados.
func summarize(account Account, periods []CardPeriod, today string) CardSummary {
	summary := CardSummary{Account: account}
	if account.CreditLimitCents != nil {
		available := *account.CreditLimitCents - account.BalanceCents
		summary.AvailableCreditCents = &available
	}
	for index := range periods {
		period := periods[index]
		switch {
		case period.PeriodStart <= today && today <= period.StatementDate:
			summary.CurrentPeriod = &period
		case period.StatementDate < today:
			summary.PaymentPeriod = &period
		}
	}
	if summary.CurrentPeriod != nil {
		summary.InstallmentsMonthlyCents = summary.CurrentPeriod.InstallmentsCents
	}
	return summary
}

// Cards devuelve las tarjetas de crédito del espacio con su resumen: primero las que están en
// uso. Las ve cualquier miembro; generar los periodos que falten es parte de la consulta.
func (service *Service) Cards(ctx context.Context, caller platform.Caller, spaceID string) ([]CardSummary, error) {
	cards := []CardSummary{}
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		accounts, err := service.listAccounts(ctx, tx, access, KindCreditCard)
		if err != nil {
			return err
		}
		today := service.today(access)
		for _, account := range accounts {
			if err := ensurePeriods(ctx, tx, account.ID, today); err != nil {
				return err
			}
			periods, err := cardPeriods(ctx, tx, account, today)
			if err != nil {
				return err
			}
			cards = append(cards, summarize(account, periods, today.Format(time.DateOnly)))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return cards, nil
}

// Card devuelve la pantalla de una tarjeta: resumen, historial de periodos (sin los futuros, del
// más reciente al más antiguo) y planes de MSI. La ve cualquier miembro.
func (service *Service) Card(ctx context.Context, caller platform.Caller, spaceID string, accountID string) (CardDetail, error) {
	var detail CardDetail
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		account, err := findCard(ctx, tx, access.Space.ID, accountID)
		if err != nil {
			return err
		}
		account, err = service.withBalance(ctx, tx, access, account)
		if err != nil {
			return err
		}
		today := service.today(access)
		if err := ensurePeriods(ctx, tx, account.ID, today); err != nil {
			return err
		}
		periods, err := cardPeriods(ctx, tx, account, today)
		if err != nil {
			return err
		}
		todayText := today.Format(time.DateOnly)
		detail.CardSummary = summarize(account, periods, todayText)
		detail.Periods = []CardPeriod{}
		for index := len(periods) - 1; index >= 0; index-- {
			if periods[index].PeriodStart <= todayText {
				detail.Periods = append(detail.Periods, periods[index])
			}
		}
		detail.Plans, err = service.listPlans(ctx, tx, access, account.ID, today)
		return err
	})
	return detail, err
}

// findCard lee una tarjeta de crédito del espacio. Devuelve platform.ErrNotFound si no existe o
// si es otra clase de cuenta.
func findCard(ctx context.Context, tx pgx.Tx, spaceID string, accountID string) (Account, error) {
	account, err := findAccount(ctx, tx, spaceID, accountID, false)
	if err != nil {
		return Account{}, err
	}
	if account.Kind != KindCreditCard {
		return Account{}, platform.ErrNotFound
	}
	return account, nil
}

// findPeriod lee un periodo de una tarjeta, con lo calculado a la fecha today. Devuelve
// platform.ErrNotFound si no es de esa tarjeta.
func findPeriod(ctx context.Context, tx pgx.Tx, account Account, periodID string, today time.Time) (CardPeriod, error) {
	if !db.IsUUID(periodID) {
		return CardPeriod{}, platform.ErrNotFound
	}
	periods, err := cardPeriods(ctx, tx, account, today)
	if err != nil {
		return CardPeriod{}, err
	}
	for _, period := range periods {
		if period.ID == periodID {
			return period, nil
		}
	}
	return CardPeriod{}, platform.ErrNotFound
}

// UpdateCardPeriod captura o corrige los datos del estado de cuenta de un periodo ya cortado:
// saldo al corte, pago mínimo, pago para no generar intereses, intereses, comisiones y notas. Lo
// hacen el Titular y el Editor, como quien captura un estado de cuenta (D-060).
func (service *Service) UpdateCardPeriod(ctx context.Context, caller platform.Caller, spaceID string, accountID string, periodID string, input CardPeriodInput) (CardPeriod, error) {
	var updated CardPeriod
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		account, err := findCard(ctx, tx, access.Space.ID, accountID)
		if err != nil {
			return err
		}
		today := service.today(access)
		current, err := findPeriod(ctx, tx, account, periodID, today)
		if err != nil {
			return err
		}
		if current.StatementDate >= today.Format(time.DateOnly) {
			return &platform.ConflictError{Message: "El periodo todavía no corta: sus datos se capturan después del corte."}
		}
		problems := newProblems()
		amount := func(field string, value *int64, allowNegative bool) {
			if value != nil && !validAmount(*value, allowNegative) {
				problems.add(field, "Escribe un importe válido.")
			}
		}
		amount("statement_balance_cents", input.StatementBalanceCents, true)
		amount("minimum_payment_cents", input.MinimumPaymentCents, false)
		amount("no_interest_payment_cents", input.NoInterestPaymentCents, false)
		amount("interest_charged_cents", input.InterestChargedCents, false)
		amount("fees_charged_cents", input.FeesChargedCents, false)
		notes, ok := cleanFreeText(input.Notes, MaxNotesLength, true)
		if !ok {
			problems.add("notes", fmt.Sprintf("Las notas tienen máximo %d caracteres.", MaxNotesLength))
		}
		// Lo guardado: los montos estimados no se guardan, quedan nulos.
		storedMinimum := confirmedAmount(current.MinimumPaymentCents, current.MinimumPaymentSource)
		storedNoInterest := confirmedAmount(current.NoInterestPaymentCents, current.NoInterestPaymentSource)
		minimumSource := capturedSource(problems, "minimum_payment_cents", "El pago mínimo",
			storedMinimum, current.MinimumPaymentSource, input.MinimumPaymentCents)
		noInterestSource := capturedSource(problems, "no_interest_payment_cents", "El pago para no generar intereses",
			storedNoInterest, current.NoInterestPaymentSource, input.NoInterestPaymentCents)
		if err := problems.err(); err != nil {
			return err
		}
		var source any
		if input.StatementBalanceCents != nil || input.MinimumPaymentCents != nil ||
			input.NoInterestPaymentCents != nil || input.InterestChargedCents != nil ||
			input.FeesChargedCents != nil || notes != "" {
			source = PaymentManual
		}
		before := periodFields(current.StatementBalanceCents, storedMinimum,
			storedNoInterest, current.InterestChargedCents, current.FeesChargedCents, current.Notes)
		after := periodFields(input.StatementBalanceCents, input.MinimumPaymentCents,
			input.NoInterestPaymentCents, input.InterestChargedCents, input.FeesChargedCents, notes)
		if _, changed := audit.Changes(before, after); changed != nil {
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
					notes = $9,
					source = $10
				WHERE id = $1`
			result, err := tx.Exec(ctx, save,
				current.ID,
				input.StatementBalanceCents,
				input.MinimumPaymentCents,
				minimumSource,
				input.NoInterestPaymentCents,
				noInterestSource,
				input.InterestChargedCents,
				input.FeesChargedCents,
				notes,
				source,
			)
			if err != nil {
				return err
			}
			if result.RowsAffected() != 1 {
				return spaces.ErrForbidden
			}
			if _, err := recordChanges(ctx, tx, access, audit.ActionCardPeriodUpdated, audit.EntityCardPeriod, current.ID, before, after); err != nil {
				return err
			}
		}
		updated, err = findPeriod(ctx, tx, account, current.ID, today)
		return err
	})
	return updated, err
}

// confirmedAmount devuelve un monto del periodo tal como está guardado: nil si es una estimación
// de Konto, que no se guarda.
func confirmedAmount(cents *int64, source string) *int64 {
	if source == PaymentEstimated {
		return nil
	}
	return cents
}

// capturedSource decide el origen de un pago (mínimo o para no generar intereses) que llega en la
// captura del periodo (D-062): sin monto sigue estimado; el mismo monto confirmado conserva su
// origen (por ejemplo, el del estado de cuenta, si solo se cambiaron las notas), y uno distinto
// pasa a manual. Un monto confirmado no se puede borrar para volver a estimarlo: se anota el
// problema en el campo.
func capturedSource(list *problems, field string, label string, stored *int64, source string, input *int64) string {
	switch {
	case input == nil && stored != nil:
		list.add(field, label+" ya está confirmado: escribe el monto correcto; no vuelve a estimarse.")
		return source
	case input == nil:
		return PaymentEstimated
	case stored != nil && *stored == *input:
		return source
	default:
		return PaymentManual
	}
}

// periodFields son los datos capturados de un periodo, para la bitácora.
func periodFields(balance, minimum, noInterest, interest, fees *int64, notes string) map[string]any {
	return map[string]any{
		"statement_balance_cents":   int64OrNil(balance),
		"minimum_payment_cents":     int64OrNil(minimum),
		"no_interest_payment_cents": int64OrNil(noInterest),
		"interest_charged_cents":    int64OrNil(interest),
		"fees_charged_cents":        int64OrNil(fees),
		"notes":                     notes,
	}
}

// CreateCardCredit captura un abono a una tarjeta sin cuenta de origen: un pago hecho desde algo
// que no se controla en Konto (sección 9.2). Es un movimiento card_payment que entra a la
// tarjeta, sin transferencia; no cuenta como ingreso ni como gasto. Lo hacen el Titular y el
// Editor. El pago desde una cuenta de Konto es una transferencia (CreateTransfer).
func (service *Service) CreateCardCredit(ctx context.Context, caller platform.Caller, spaceID string, accountID string, input CardCreditInput) (Transaction, error) {
	var created Transaction
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		account, err := findCard(ctx, tx, access.Space.ID, accountID)
		if err != nil {
			return err
		}
		if account.ArchivedAt != nil {
			return &platform.ConflictError{Message: "La tarjeta está archivada: restáurala para registrar pagos."}
		}
		problems := newProblems()
		today := service.today(access)
		date := ""
		switch parsed, ok := parseDate(input.Date); {
		case input.Date == "":
			date = today.Format(time.DateOnly)
		case !ok:
			problems.add("date", "La fecha no es válida (AAAA-MM-DD).")
		case parsed.After(today.AddDate(0, 0, MaxFutureDays)):
			problems.add("date", "La fecha está demasiado adelante.")
		default:
			date = parsed.Format(time.DateOnly)
		}
		if date != "" && date < account.OpeningDate {
			problems.add("date", fmt.Sprintf("La cuenta «%s» empieza el %s: el movimiento no puede ser anterior.", account.Name, account.OpeningDate))
		}
		if input.AmountCents <= 0 || !validAmount(input.AmountCents, false) {
			problems.add("amount_cents", "Escribe un importe mayor que cero.")
		}
		description, ok := cleanFreeText(input.Description, MaxDescriptionLength, false)
		if !ok {
			problems.add("description", fmt.Sprintf("La descripción tiene máximo %d caracteres.", MaxDescriptionLength))
		}
		if description == "" {
			description = "Abono a la tarjeta"
		}
		notes, ok := cleanFreeText(input.Notes, MaxNotesLength, true)
		if !ok {
			problems.add("notes", fmt.Sprintf("Las notas tienen máximo %d caracteres.", MaxNotesLength))
		}
		if err := problems.err(); err != nil {
			return err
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
				notes,
				direction,
				amount_cents,
				type,
				source,
				status
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`
		_, err = tx.Exec(ctx, insert,
			id,
			access.Caller.Identity.ClientID,
			access.Space.ID,
			account.ID,
			date,
			description,
			merchant.Key(description),
			notes,
			DirectionIn,
			input.AmountCents,
			TypeCardPayment,
			SourceManual,
			StatusConfirmed,
		)
		if err != nil {
			return err
		}
		after := map[string]any{
			"type":         TypeCardPayment,
			"account_id":   account.ID,
			"date":         date,
			"description":  description,
			"notes":        notes,
			"amount_cents": input.AmountCents,
			"source":       SourceManual,
		}
		if err := record(ctx, tx, access, audit.ActionTransactionCreated, audit.EntityTransaction, id, nil, after); err != nil {
			return err
		}
		created, err = findTransaction(ctx, tx, access.Space.ID, id, false)
		created.CanEdit = true
		return err
	})
	if err != nil {
		return Transaction{}, openingDateError(err, "date")
	}
	return created, nil
}

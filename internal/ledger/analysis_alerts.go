package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Reglas de los avisos del análisis (sección 13.2, D-082).
const (
	// recurringNewDays es cuántos días después de detectarse una serie se avisa que es nueva: si
	// el worker estuvo detenido, el aviso sale al volver, pero no el de series viejas.
	recurringNewDays = 7
	// weeklySummaryHour es la hora local del lunes desde la que sale el resumen semanal.
	weeklySummaryHour = 7
	// upcomingPaymentDays es cuántos días hacia adelante entran los pagos de tarjeta del resumen.
	upcomingPaymentDays = 14
	// weeklyTopCategories es cuántas categorías con más gasto lleva el resumen.
	weeklyTopCategories = 3
)

// Tipos de aviso de una serie recurrente.
const (
	RecurringAlertNew     = "new"
	RecurringAlertPriceUp = "price_up"
	RecurringAlertMissing = "missing"
)

// BudgetAlert es un aviso de tope por mandar: el tope con su avance del mes (AAAA-MM) y el umbral
// que cruzó (el porcentaje del primer aviso o 100).
type BudgetAlert struct {
	Budget    Budget
	Month     string
	Threshold int
}

// RecurringAlert es un aviso de una serie recurrente: que es nueva, que su último cargo subió de
// precio o que su cargo esperado no llegó (Expected es la fecha en que se esperaba).
type RecurringAlert struct {
	Kind     string
	Series   RecurringSeries
	Expected string
}

// UpcomingPayment es un pago de tarjeta próximo del resumen semanal: el periodo cortado que falta
// pagar, su fecha límite y lo que falta para no generar intereses.
type UpcomingPayment struct {
	CardName       string
	Last4          string
	Currency       string
	DueDate        string
	DaysToDue      int
	RemainingCents int64
}

// WeeklySummary es el resumen semanal de un espacio (sección 13.2): los gastos y los ingresos de
// la semana que terminó (de lunes a domingo, en la moneda base), las categorías con más gasto,
// lo que falta identificar y los pagos de tarjeta de las dos semanas siguientes.
type WeeklySummary struct {
	// WeekStart es el lunes en que sale el resumen; From y To, la semana resumida.
	WeekStart       string
	From            string
	To              string
	Currency        string
	ExpenseCents    int64
	ExpenseCount    int
	IncomeCents     int64
	TopCategories   []CategorySpend
	ToIdentifyCount int
	ToIdentifyCents int64
	Upcoming        []UpcomingPayment
	Unconverted     int
}

// ClaimBudgetAlerts revisa, con el alcance de un Titular, los topes prendidos del espacio en el
// mes en curso y aparta los avisos que le tocan: al llegar al porcentaje del primer aviso y al
// 100 %, una sola vez por mes y umbral (budget_alerts_sent). Si dos umbrales se cruzan a la vez,
// sale un solo aviso con el mayor. send recibe los avisos dentro de la misma transacción, para
// encolar los correos: si falla, nada queda apartado. Devuelve cuántos avisos apartó.
func (service *Service) ClaimBudgetAlerts(ctx context.Context, caller platform.Caller, spaceID string, send func(tx pgx.Tx, access spaces.Access, alerts []BudgetAlert) error) (int, error) {
	claimed := 0
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		claimed = 0
		enabled, err := spaces.NoticeEnabled(ctx, tx, access, spaces.NoticeBudget)
		if err != nil || !enabled {
			return err
		}
		today := service.today(access)
		month := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		budgets, _, err := listBudgets(ctx, tx, access, month)
		if err != nil {
			return err
		}
		var alerts []BudgetAlert
		for _, budget := range budgets {
			if !budget.Active {
				continue
			}
			var crossed []int
			if budget.Percent >= budget.AlertAtPercent {
				crossed = append(crossed, budget.AlertAtPercent)
			}
			if budget.SpentCents >= budget.MonthlyLimitCents {
				crossed = append(crossed, 100)
			}
			if len(crossed) == 0 {
				continue
			}
			fresh, err := claimBudgetThresholds(ctx, tx, access, budget.ID, month, crossed)
			if err != nil {
				return err
			}
			if fresh > 0 {
				alerts = append(alerts, BudgetAlert{Budget: budget, Month: month.Format("2006-01"), Threshold: fresh})
			}
		}
		if len(alerts) == 0 {
			return nil
		}
		claimed = len(alerts)
		return send(tx, access, alerts)
	})
	if err != nil {
		return 0, err
	}
	return claimed, nil
}

// claimBudgetThresholds anota los umbrales de un tope como avisados al usuario en el mes y
// devuelve el mayor de los que no lo estaban (cero si ya estaban todos). La llave única evita
// que dos procesos avisen lo mismo.
func claimBudgetThresholds(ctx context.Context, tx pgx.Tx, access spaces.Access, budgetID string, month time.Time, thresholds []int) (int, error) {
	const insert = `
		INSERT INTO budget_alerts_sent (
			client_id,
			space_id,
			budget_id,
			user_id,
			month,
			threshold
		)
		SELECT
			$1,
			$2,
			$3,
			$4,
			$5,
			threshold
		FROM unnest($6::smallint[]) AS threshold
		ON CONFLICT DO NOTHING
		RETURNING threshold`
	rows, err := tx.Query(ctx, insert,
		access.Caller.Identity.ClientID,
		access.Space.ID,
		budgetID,
		access.Caller.Identity.UserID,
		month.Format(time.DateOnly),
		thresholds,
	)
	if err != nil {
		return 0, fmt.Errorf("finanzas: no se pudo anotar el aviso de tope: %w", err)
	}
	fresh, err := pgx.CollectRows(rows, pgx.RowTo[int16])
	if err != nil {
		return 0, fmt.Errorf("finanzas: no se pudo anotar el aviso de tope: %w", err)
	}
	highest := 0
	for _, threshold := range fresh {
		highest = max(highest, int(threshold))
	}
	return highest, nil
}

// ClaimRecurringAlerts revisa, con el alcance de un Titular, las series recurrentes del espacio
// y aparta los avisos que le tocan: las sugeridas detectadas en los últimos siete días (nueva),
// y de las confirmadas detectadas, la que subió de precio en su último cargo y la que no recibió
// el cargo esperado. Cada aviso sale una vez (recurring_alerts_sent): el de precio, por último
// cargo; el de cargo que no llegó, por fecha esperada. send recibe los avisos dentro de la misma
// transacción. Devuelve cuántos apartó.
func (service *Service) ClaimRecurringAlerts(ctx context.Context, caller platform.Caller, spaceID string, send func(tx pgx.Tx, access spaces.Access, alerts []RecurringAlert) error) (int, error) {
	claimed := 0
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		claimed = 0
		enabled, err := spaces.NoticeEnabled(ctx, tx, access, spaces.NoticeRecurring)
		if err != nil || !enabled {
			return err
		}
		today := service.today(access)
		series, err := listRecurring(ctx, tx, access, today)
		if err != nil {
			return err
		}
		recent := service.now().AddDate(0, 0, -recurringNewDays)
		var candidates []RecurringAlert
		for _, item := range series {
			if item.Source != RecurringDetected || item.Lapsed {
				continue
			}
			if item.Status == RecurringSuggested && item.CreatedAt.After(recent) {
				candidates = append(candidates, RecurringAlert{Kind: RecurringAlertNew, Series: item})
			}
			if item.Status != RecurringConfirmed {
				continue
			}
			// Una serie puede subir de precio y después no llegar: son avisos distintos.
			if item.PriceUp {
				candidates = append(candidates, RecurringAlert{Kind: RecurringAlertPriceUp, Series: item})
			}
			if item.Overdue && item.NextExpectedDate != nil {
				candidates = append(candidates, RecurringAlert{Kind: RecurringAlertMissing, Series: item, Expected: *item.NextExpectedDate})
			}
		}
		var alerts []RecurringAlert
		for _, alert := range candidates {
			fresh, err := claimRecurringAlert(ctx, tx, access, alert)
			if err != nil {
				return err
			}
			if fresh {
				alerts = append(alerts, alert)
			}
		}
		if len(alerts) == 0 {
			return nil
		}
		claimed = len(alerts)
		return send(tx, access, alerts)
	})
	if err != nil {
		return 0, err
	}
	return claimed, nil
}

// claimRecurringAlert anota un aviso de una serie como mandado al usuario y dice si no lo
// estaba. La fecha de referencia es el primer cargo (nueva), el último (subió de precio) o el
// esperado (no llegó).
func claimRecurringAlert(ctx context.Context, tx pgx.Tx, access spaces.Access, alert RecurringAlert) (bool, error) {
	var reference *string
	switch alert.Kind {
	case RecurringAlertNew:
		reference = alert.Series.FirstDate
	case RecurringAlertPriceUp:
		reference = alert.Series.LastDate
	default:
		reference = &alert.Expected
	}
	if reference == nil {
		return false, nil
	}
	const insert = `
		INSERT INTO recurring_alerts_sent (
			client_id,
			space_id,
			series_id,
			user_id,
			kind,
			reference_date
		)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT DO NOTHING`
	result, err := tx.Exec(ctx, insert,
		access.Caller.Identity.ClientID,
		access.Space.ID,
		alert.Series.ID,
		access.Caller.Identity.UserID,
		alert.Kind,
		*reference,
	)
	if err != nil {
		return false, fmt.Errorf("finanzas: no se pudo anotar el aviso de recurrente: %w", err)
	}
	return result.RowsAffected() > 0, nil
}

// ClaimWeeklySummary arma y aparta, con el alcance de un Titular o un Editor, el resumen semanal
// del espacio: sale los lunes desde las 7 de la mañana en la zona del espacio, una vez por semana
// (weekly_summaries_sent), si el usuario lo tiene activo. send recibe el resumen dentro de la
// misma transacción. Devuelve si lo apartó.
func (service *Service) ClaimWeeklySummary(ctx context.Context, caller platform.Caller, spaceID string, send func(tx pgx.Tx, access spaces.Access, summary WeeklySummary) error) (bool, error) {
	claimed := false
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		claimed = false
		location, err := time.LoadLocation(access.Space.Timezone)
		if err != nil {
			location = time.UTC
		}
		local := service.now().In(location)
		if local.Weekday() != time.Monday || local.Hour() < weeklySummaryHour {
			return nil
		}
		enabled, err := spaces.NoticeEnabled(ctx, tx, access, spaces.NoticeWeeklySummary)
		if err != nil || !enabled {
			return err
		}
		monday := service.today(access)
		const insert = `
			INSERT INTO weekly_summaries_sent (
				client_id,
				space_id,
				user_id,
				week_start
			)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`
		result, err := tx.Exec(ctx, insert,
			access.Caller.Identity.ClientID,
			access.Space.ID,
			access.Caller.Identity.UserID,
			monday.Format(time.DateOnly),
		)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo anotar el resumen semanal: %w", err)
		}
		if result.RowsAffected() == 0 {
			return nil
		}
		summary, err := service.weeklySummary(ctx, tx, access, monday)
		if err != nil {
			return err
		}
		claimed = true
		return send(tx, access, summary)
	})
	if err != nil {
		return false, err
	}
	return claimed, nil
}

// weeklySummary arma el resumen de la semana que terminó el domingo anterior al lunes dado.
func (service *Service) weeklySummary(ctx context.Context, tx pgx.Tx, access spaces.Access, monday time.Time) (WeeklySummary, error) {
	from := monday.AddDate(0, 0, -7)
	summary := WeeklySummary{
		WeekStart:     monday.Format(time.DateOnly),
		From:          from.Format(time.DateOnly),
		To:            monday.AddDate(0, 0, -1).Format(time.DateOnly),
		Currency:      access.Space.BaseCurrency,
		TopCategories: []CategorySpend{},
		Upcoming:      []UpcomingPayment{},
	}
	totals, err := readRangeTotals(ctx, tx, access, from, monday, movementScope{})
	if err != nil {
		return WeeklySummary{}, err
	}
	summary.ExpenseCents = totals.expenseCents
	summary.ExpenseCount = totals.expenseCount
	summary.IncomeCents = totals.incomeCents
	summary.Unconverted = totals.unconverted
	categories, err := sortedCategories(ctx, tx, access.Space.ID, totals.byCategory)
	if err != nil {
		return WeeklySummary{}, err
	}
	for _, line := range categories {
		if line.AmountCents > 0 && len(summary.TopCategories) < weeklyTopCategories {
			summary.TopCategories = append(summary.TopCategories, line)
		}
	}

	var pending Leaks
	if err := readToIdentify(ctx, tx, access, &pending); err != nil {
		return WeeklySummary{}, err
	}
	summary.ToIdentifyCount = pending.ToIdentify.Count
	summary.ToIdentifyCents = pending.ToIdentify.OutCents

	cards, err := service.listAccounts(ctx, tx, access, KindCreditCard)
	if err != nil {
		return WeeklySummary{}, err
	}
	for _, card := range cards {
		if card.ArchivedAt != nil {
			continue
		}
		if err := ensurePeriods(ctx, tx, card.ID, monday); err != nil {
			return WeeklySummary{}, err
		}
		periods, err := cardPeriods(ctx, tx, card, monday)
		if err != nil {
			return WeeklySummary{}, err
		}
		for _, period := range periods {
			if period.Status != PeriodPending || period.DaysToDue < 0 || period.DaysToDue > upcomingPaymentDays {
				continue
			}
			payment := UpcomingPayment{
				CardName:       card.Name,
				Currency:       card.Currency,
				DueDate:        period.DueDate,
				DaysToDue:      period.DaysToDue,
				RemainingCents: period.RemainingCents,
			}
			if card.Last4 != nil {
				payment.Last4 = *card.Last4
			}
			summary.Upcoming = append(summary.Upcoming, payment)
		}
	}
	return summary, nil
}

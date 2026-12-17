package alerts

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Ritmo del análisis (etapa 8, D-081).
const (
	// AnalysisInterval es cada cuánto se revisan los topes: el aviso sale a más tardar unos
	// minutos después de capturar el movimiento que cruza el umbral.
	AnalysisInterval = 5 * time.Minute
	// DailyInterval es cada cuánto se revisan la detección de recurrentes, sus avisos y el
	// resumen semanal. La detección corre una vez al día por espacio.
	DailyInterval = time.Hour
)

// AnalysisJob corre el análisis programado de la etapa 8 (secciones 12.2 y 13.2): cada pocos
// minutos, los avisos de topes; cada hora, la detección diaria de cargos recurrentes de cada
// espacio, sus avisos y el resumen semanal de los lunes. Igual que Job, con el alcance de
// plataforma solo obtiene identificadores y entra a cada espacio con el alcance de un usuario.
type AnalysisJob struct {
	database  *db.DB
	ledger    *ledger.Service
	queue     *notify.Queue
	publicURL string
	logger    *slog.Logger

	mutex sync.Mutex
	// detected guarda, por espacio, el día (en la zona del espacio) en que ya corrió la
	// detección. Al reiniciar el worker se vuelve a correr: no cambia nada si no hay cargos
	// nuevos.
	detected map[string]string
}

// NewAnalysisJob crea el análisis programado. publicURL es la dirección pública de Konto, para
// los enlaces de los correos.
func NewAnalysisJob(database *db.DB, ledgerService *ledger.Service, queue *notify.Queue, publicURL string, logger *slog.Logger) *AnalysisJob {
	return &AnalysisJob{
		database:  database,
		ledger:    ledgerService,
		queue:     queue,
		publicURL: publicURL,
		logger:    logger,
		detected:  map[string]string{},
	}
}

// AnalysisResult es lo que hizo una pasada del análisis.
type AnalysisResult struct {
	// Detected es en cuántos espacios corrió la detección y Suggested cuántas series nuevas (o
	// que volvieron) sugirió.
	Detected  int
	Suggested int
	// Sent es cuántos correos encoló (un aviso de tope por tope, uno de recurrentes por espacio
	// y uno de resumen por espacio, por destinatario).
	Sent int
	// Failed es con cuántos espacios o destinatarios hubo error.
	Failed int
}

// Run corre el análisis al arrancar y luego a su ritmo, hasta que el contexto se cancela.
func (job *AnalysisJob) Run(ctx context.Context) {
	ticker := time.NewTicker(AnalysisInterval)
	defer ticker.Stop()
	var lastDaily time.Time
	for {
		result, err := job.RunBudgets(ctx)
		job.report(ctx, "topes", result, err)
		if time.Since(lastDaily) >= DailyInterval {
			lastDaily = time.Now()
			result, err := job.RunDaily(ctx)
			job.report(ctx, "diario", result, err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// report escribe en el registro el resultado de una pasada, sin datos financieros.
func (job *AnalysisJob) report(ctx context.Context, pass string, result AnalysisResult, err error) {
	switch {
	case err != nil && ctx.Err() == nil:
		job.logger.Error("no se pudo correr el análisis", "pasada", pass, "error", err)
	case result.Suggested > 0 || result.Sent > 0 || result.Failed > 0:
		job.logger.Info("análisis revisado", "pasada", pass, "espacios", result.Detected,
			"sugeridas", result.Suggested, "correos", result.Sent, "con_error", result.Failed)
	}
}

// RunDaily corre la detección de recurrentes en los espacios donde hoy no ha corrido y después
// los avisos de recurrentes y el resumen semanal. Un error con un espacio o un destinatario se
// anota y no detiene a los demás.
func (job *AnalysisJob) RunDaily(ctx context.Context) (AnalysisResult, error) {
	result, err := job.runDetection(ctx)
	if err != nil {
		return result, err
	}
	recurring, err := job.runRecipients(ctx, "konto_recurring_alert_recipients", job.recurringAlert)
	if err != nil {
		return result, err
	}
	weekly, err := job.runRecipients(ctx, "konto_weekly_summary_recipients", job.weeklySummary)
	if err != nil {
		return result, err
	}
	result.Sent = recurring.Sent + weekly.Sent
	result.Failed += recurring.Failed + weekly.Failed
	return result, nil
}

// RunBudgets revisa los topes de los espacios y encola los avisos al primer porcentaje y al
// 100 % que les toquen a sus Titulares.
func (job *AnalysisJob) RunBudgets(ctx context.Context) (AnalysisResult, error) {
	return job.runRecipients(ctx, "konto_budget_alert_recipients", job.budgetAlert)
}

// runRecipients pide a la base, con el alcance de plataforma, los destinatarios de un aviso y
// corre para cada uno la revisión con su propio alcance. Un error con un destinatario se anota
// en el registro, solo con identificadores, y no detiene a los demás.
func (job *AnalysisJob) runRecipients(ctx context.Context, function string, alert func(context.Context, recipient) (int, error)) (AnalysisResult, error) {
	var result AnalysisResult
	targets, err := platformTargets(ctx, job.database, function)
	if err != nil {
		return result, err
	}
	for _, target := range targets {
		if ctx.Err() != nil {
			break
		}
		sent, err := alert(ctx, target)
		if err != nil {
			result.Failed++
			job.logger.Warn("no se pudo revisar un aviso del análisis", "aviso", function,
				"usuario", target.userID, "espacio", target.spaceID, "error", err)
			continue
		}
		result.Sent += sent
	}
	return result, nil
}

// budgetAlert aparta y encola, con el alcance del destinatario, sus avisos de topes.
func (job *AnalysisJob) budgetAlert(ctx context.Context, target recipient) (int, error) {
	caller := target.caller()
	return job.ledger.ClaimBudgetAlerts(ctx, caller, target.spaceID, func(tx pgx.Tx, access spaces.Access, alerts []ledger.BudgetAlert) error {
		to, err := readRecipient(ctx, tx, target.userID, access.Space.Timezone)
		if err != nil {
			return err
		}
		for _, alert := range alerts {
			notice := notify.BudgetNotice{
				SpaceName:    access.Space.Name,
				CategoryName: alert.Budget.CategoryName,
				Currency:     access.Space.BaseCurrency,
				Month:        alert.Month,
				LimitCents:   alert.Budget.MonthlyLimitCents,
				SpentCents:   alert.Budget.SpentCents,
				Percent:      alert.Budget.Percent,
				Threshold:    alert.Threshold,
				Link:         job.link("/topes", access.Space.ID),
			}
			if err := job.queue.Enqueue(ctx, tx, notify.BudgetAlert(to, notice)); err != nil {
				return err
			}
		}
		return nil
	})
}

// recurringAlert aparta y encola, con el alcance del destinatario, un correo con sus avisos de
// recurrentes del espacio.
func (job *AnalysisJob) recurringAlert(ctx context.Context, target recipient) (int, error) {
	claimed, err := job.ledger.ClaimRecurringAlerts(ctx, target.caller(), target.spaceID, func(tx pgx.Tx, access spaces.Access, alerts []ledger.RecurringAlert) error {
		to, err := readRecipient(ctx, tx, target.userID, access.Space.Timezone)
		if err != nil {
			return err
		}
		notice := notify.RecurringNotice{SpaceName: access.Space.Name, Link: job.link("/gastos-fijos", access.Space.ID)}
		for _, alert := range alerts {
			item := notify.RecurringItem{
				Kind:        alert.Kind,
				Name:        recurringName(alert.Series),
				Frequency:   frequencyLabels[alert.Series.Frequency],
				Currency:    alert.Series.Currency,
				AmountCents: alert.Series.TypicalAmountCents,
				Date:        alert.Expected,
			}
			if alert.Series.LastAmountCents != nil {
				item.LastCents = *alert.Series.LastAmountCents
			}
			if alert.Kind != ledger.RecurringAlertMissing && alert.Series.LastDate != nil {
				item.Date = *alert.Series.LastDate
			}
			notice.Items = append(notice.Items, item)
		}
		return job.queue.Enqueue(ctx, tx, notify.RecurringAlert(to, notice))
	})
	if claimed > 0 {
		return 1, err
	}
	return 0, err
}

// weeklySummary aparta y encola, con el alcance del destinatario, su resumen semanal del espacio.
func (job *AnalysisJob) weeklySummary(ctx context.Context, target recipient) (int, error) {
	claimed, err := job.ledger.ClaimWeeklySummary(ctx, target.caller(), target.spaceID, func(tx pgx.Tx, access spaces.Access, summary ledger.WeeklySummary) error {
		to, err := readRecipient(ctx, tx, target.userID, access.Space.Timezone)
		if err != nil {
			return err
		}
		notice := notify.WeeklySummaryNotice{
			SpaceName:       access.Space.Name,
			From:            summary.From,
			To:              summary.To,
			Currency:        summary.Currency,
			ExpenseCents:    summary.ExpenseCents,
			ExpenseCount:    summary.ExpenseCount,
			IncomeCents:     summary.IncomeCents,
			ToIdentifyCount: summary.ToIdentifyCount,
			ToIdentifyCents: summary.ToIdentifyCents,
			Link:            job.link("/", access.Space.ID),
		}
		for _, category := range summary.TopCategories {
			notice.TopCategories = append(notice.TopCategories, notify.WeeklyCategory{Name: category.Name, Cents: category.AmountCents})
		}
		for _, payment := range summary.Upcoming {
			notice.Upcoming = append(notice.Upcoming, notify.WeeklyPayment{
				CardName:       payment.CardName,
				Last4:          payment.Last4,
				Currency:       payment.Currency,
				DueDate:        payment.DueDate,
				RemainingCents: payment.RemainingCents,
			})
		}
		return job.queue.Enqueue(ctx, tx, notify.WeeklySummary(to, notice))
	})
	if claimed {
		return 1, err
	}
	return 0, err
}

// link es la dirección de una pantalla de Konto con el espacio que debe abrir; vacía si no hay
// dirección pública configurada.
func (job *AnalysisJob) link(path string, spaceID string) string {
	if job.publicURL == "" {
		return ""
	}
	return job.publicURL + path + "?espacio=" + url.QueryEscape(spaceID)
}

// recurringName es el nombre con que se muestra una serie: el que le dio el Titular o su comercio
// con mayúscula inicial en cada palabra.
func recurringName(series ledger.RecurringSeries) string {
	if strings.TrimSpace(series.Name) != "" {
		return series.Name
	}
	words := strings.Fields(strings.ToLower(series.MerchantKey))
	for index, word := range words {
		runes := []rune(word)
		runes[0] = unicode.ToUpper(runes[0])
		words[index] = string(runes)
	}
	return strings.Join(words, " ")
}

// frequencyLabels son las frecuencias de una serie como se dicen en los correos.
var frequencyLabels = map[string]string{
	"weekly":    "Semanal",
	"biweekly":  "Quincenal",
	"monthly":   "Mensual",
	"bimonthly": "Bimestral",
	"quarterly": "Trimestral",
	"yearly":    "Anual",
}

// caller es el alcance con el que se entra al espacio del destinatario.
func (target recipient) caller() platform.Caller {
	return platform.Caller{Identity: auth.Identity{UserID: target.userID, ClientID: target.clientID}}
}

// runDetection corre la detección de recurrentes en los espacios donde hoy no ha corrido.
func (job *AnalysisJob) runDetection(ctx context.Context) (AnalysisResult, error) {
	var result AnalysisResult
	targets, err := platformTargets(ctx, job.database, "konto_recurring_detection_targets")
	if err != nil {
		return result, err
	}
	for _, target := range targets {
		if ctx.Err() != nil {
			break
		}
		job.mutex.Lock()
		last := job.detected[target.spaceID]
		job.mutex.Unlock()
		detection, err := job.ledger.DetectRecurringDaily(ctx, target.caller(), target.spaceID, last)
		if err != nil {
			result.Failed++
			job.logger.Warn("no se pudo correr la detección de recurrentes de un espacio",
				"espacio", target.spaceID, "error", err)
			continue
		}
		if detection.Skipped {
			continue
		}
		job.mutex.Lock()
		job.detected[target.spaceID] = detection.Date
		job.mutex.Unlock()
		result.Detected++
		result.Suggested += detection.Created + detection.Reopened
	}
	return result, nil
}

// platformTargets llama, con el alcance de plataforma, a una de las funciones de destinatarios
// de la migración 0013, que solo devuelven identificadores.
func platformTargets(ctx context.Context, database *db.DB, function string) ([]recipient, error) {
	var list []recipient
	err := database.InPlatform(ctx, func(tx pgx.Tx) error {
		// function es una constante del código, nunca un dato de fuera.
		query := `
			SELECT
				client_id,
				user_id,
				space_id
			FROM ` + function + `()`
		rows, err := tx.Query(ctx, query)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (recipient, error) {
			var item recipient
			err := row.Scan(&item.clientID, &item.userID, &item.spaceID)
			return item, err
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("análisis: no se pudieron leer los destinatarios (%s): %w", function, err)
	}
	return list, nil
}

// Package alerts genera los avisos programados que no nacen de una petición (sección 13.2). Por
// ahora, el aviso de límite de pago de tarjeta (etapa 5, D-060).
//
// Con el alcance de plataforma solo obtiene la lista de destinatarios posibles, que es una lista
// de identificadores. Para cada destinatario entra después con su propio alcance y calcula los
// periodos con el mismo código que la pantalla (ledger), así que solo ve lo que el destinatario
// puede ver y ningún dato financiero pasa por el alcance de plataforma.
package alerts

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Interval es cada cuánto se revisan los avisos de pago. Los umbrales son por día, así que una
// vez por hora basta para avisar el mismo día aunque el worker se reinicie.
const Interval = time.Hour

// Job revisa los avisos de límite de pago y encola los correos que tocan.
type Job struct {
	database  *db.DB
	ledger    *ledger.Service
	queue     *notify.Queue
	publicURL string
	logger    *slog.Logger
}

// NewJob crea la revisión de avisos. publicURL es la dirección pública de Konto, para el enlace
// a la tarjeta; vacía, los correos salen sin enlace.
func NewJob(database *db.DB, ledgerService *ledger.Service, queue *notify.Queue, publicURL string, logger *slog.Logger) *Job {
	return &Job{database: database, ledger: ledgerService, queue: queue, publicURL: publicURL, logger: logger}
}

// recipient es un destinatario posible del aviso de pago en un espacio.
type recipient struct {
	clientID string
	userID   string
	spaceID  string
}

// Run revisa los avisos al arrancar y luego cada Interval, hasta que el contexto se cancela.
func (job *Job) Run(ctx context.Context) {
	ticker := time.NewTicker(Interval)
	defer ticker.Stop()
	for {
		if sent, failed, err := job.RunOnce(ctx); err != nil && ctx.Err() == nil {
			job.logger.Error("no se pudieron revisar los avisos de pago", "error", err)
		} else if sent > 0 || failed > 0 {
			job.logger.Info("avisos de pago revisados", "encolados", sent, "con_error", failed)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunOnce hace una revisión: para cada destinatario posible aparta y encola sus avisos. Un error
// con un destinatario se anota en el registro y no detiene a los demás. Devuelve cuántos avisos
// encoló y con cuántos destinatarios hubo error.
func (job *Job) RunOnce(ctx context.Context) (int, int, error) {
	recipients, err := job.recipients(ctx)
	if err != nil {
		return 0, 0, err
	}
	sent, failed := 0, 0
	for _, target := range recipients {
		if ctx.Err() != nil {
			break
		}
		count, err := job.alert(ctx, target)
		if err != nil {
			failed++
			// Solo identificadores en el registro: nada del correo ni de las finanzas.
			job.logger.Warn("no se pudo revisar el aviso de pago de un destinatario",
				"usuario", target.userID, "espacio", target.spaceID, "error", err)
			continue
		}
		sent += count
	}
	return sent, failed, nil
}

// recipients pide a la base, con alcance de plataforma, los destinatarios posibles: Titulares y
// Editores activos de espacios en uso con alguna tarjeta y el aviso activo.
func (job *Job) recipients(ctx context.Context) ([]recipient, error) {
	var list []recipient
	err := job.database.InPlatform(ctx, func(tx pgx.Tx) error {
		const query = `
			SELECT
				client_id,
				user_id,
				space_id
			FROM konto_payment_alert_recipients()`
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
		return nil, fmt.Errorf("avisos: no se pudieron leer los destinatarios: %w", err)
	}
	return list, nil
}

// alert aparta y encola, con el alcance del destinatario, sus avisos de pago en un espacio.
func (job *Job) alert(ctx context.Context, target recipient) (int, error) {
	caller := platform.Caller{Identity: auth.Identity{UserID: target.userID, ClientID: target.clientID}}
	return job.ledger.ClaimPaymentAlerts(ctx, caller, target.spaceID, func(tx pgx.Tx, access spaces.Access, alerts []ledger.PaymentAlert) error {
		to, err := readRecipient(ctx, tx, target.userID, access.Space.Timezone)
		if err != nil {
			return err
		}
		for _, alert := range alerts {
			message := notify.PaymentDue(to, job.notice(access.Space, alert))
			if err := job.queue.Enqueue(ctx, tx, message); err != nil {
				return err
			}
		}
		return nil
	})
}

// readRecipient lee el correo y el nombre del destinatario con su propio alcance.
func readRecipient(ctx context.Context, tx pgx.Tx, userID string, timezone string) (notify.Recipient, error) {
	const query = `
		SELECT
			email,
			name
		FROM users
		WHERE id = $1`
	to := notify.Recipient{Timezone: timezone}
	if err := tx.QueryRow(ctx, query, userID).Scan(&to.Email, &to.Name); err != nil {
		return notify.Recipient{}, fmt.Errorf("avisos: no se pudo leer el destinatario: %w", err)
	}
	return to, nil
}

// notice arma los datos del correo de un aviso.
func (job *Job) notice(space spaces.Space, alert ledger.PaymentAlert) notify.PaymentDueNotice {
	notice := notify.PaymentDueNotice{
		SpaceName:      space.Name,
		CardName:       alert.Card.Name,
		Currency:       alert.Card.Currency,
		DueDate:        alert.Period.DueDate,
		DaysLeft:       alert.Period.DaysToDue,
		TargetCents:    alert.Period.TargetCents,
		PaidCents:      alert.Period.PaidCents,
		RemainingCents: alert.Period.RemainingCents,
		Estimated:      alert.Period.TargetEstimated,
	}
	if alert.Period.MinimumPaymentCents != nil {
		notice.MinimumCents = *alert.Period.MinimumPaymentCents
		notice.MinimumEstimated = alert.Period.MinimumPaymentSource == ledger.PaymentEstimated
	}
	if alert.Card.Last4 != nil {
		notice.Last4 = *alert.Card.Last4
	}
	if job.publicURL != "" {
		notice.Link = CardLink(job.publicURL, space.ID, alert.Card.ID)
	}
	return notice
}

// CardLink es la dirección de la pantalla de una tarjeta en Konto, con el espacio que la
// aplicación debe abrir: «https://…/tarjetas/{tarjeta}?espacio={espacio}».
func CardLink(publicURL string, spaceID string, accountID string) string {
	return publicURL + "/tarjetas/" + url.PathEscape(accountID) + "?espacio=" + url.QueryEscape(spaceID)
}

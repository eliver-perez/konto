package notify

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
)

// Parámetros de la cola de correo.
const (
	// pollInterval es cada cuánto revisa el worker si hay correos por enviar.
	pollInterval = 3 * time.Second
	// batchSize es cuántos correos toma en cada revisión.
	batchSize = 10
	// leaseDuration es el tiempo que un correo queda apartado mientras se envía. Si el worker
	// se cae a medio envío, el correo vuelve a estar disponible cuando vence el apartado.
	leaseDuration = 5 * time.Minute
	// maxErrorLength recorta el texto del error que se guarda en la cola.
	maxErrorLength = 500
	// bookkeepingTimeout es lo más que se espera para anotar en la base el resultado de un
	// envío. Esas anotaciones no se cancelan con la señal de terminar (ver ProcessDue), así
	// que necesitan su propio límite para no quedarse esperando a una base que no responde.
	bookkeepingTimeout = 15 * time.Second
)

// retryDelays es la espera antes de cada reintento. Cuando se acaban, el correo queda como
// fallido y ya no se reintenta solo.
var retryDelays = []time.Duration{
	1 * time.Minute,
	5 * time.Minute,
	15 * time.Minute,
	1 * time.Hour,
	3 * time.Hour,
	6 * time.Hour,
	12 * time.Hour,
}

// Worker envía los correos de la cola.
type Worker struct {
	database *db.DB
	queue    *Queue
	sender   Sender
	logger   *slog.Logger
}

// NewWorker crea el proceso que entrega la cola con el Sender indicado. queue descifra los
// correos: tiene que haberse creado con la misma llave maestra con la que se encolaron.
func NewWorker(database *db.DB, queue *Queue, sender Sender, logger *slog.Logger) *Worker {
	return &Worker{database: database, queue: queue, sender: sender, logger: logger}
}

// queued es un correo tomado de la cola para enviarse, todavía cifrado.
type queued struct {
	id       string
	attempts int
	sealed   Sealed
}

// Run revisa la cola una y otra vez hasta que el contexto se cancela (SIGINT o SIGTERM). Si
// la señal llega a medio envío, termina ese correo antes de salir (ver ProcessDue).
func (worker *Worker) Run(ctx context.Context) error {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if _, _, err := worker.ProcessDue(ctx); err != nil && ctx.Err() == nil {
			worker.logger.Error("no se pudo procesar la cola de correo", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// ProcessDue envía los correos pendientes a los que ya les toca. Devuelve cuántos se
// enviaron y cuántos fallaron en esta pasada.
//
// Un correo que ya se empezó a enviar se termina aunque llegue la señal de terminar (el
// contexto cancelado): se manda y se anota su resultado. Si el worker se cortara entre el
// envío y la anotación, el correo seguiría pendiente y saldría otra vez al vencer su
// apartado. Los correos del lote que todavía no se empezaban se devuelven a la cola.
//
// Cada correo se descifra justo antes de enviarlo y el texto en claro no se guarda en ningún
// lado. Uno que no descifra (por ejemplo, porque el worker arrancó con otra llave maestra) se
// trata como un envío fallido: conserva sus reintentos, para dar tiempo a corregir la llave.
//
// Antes de tomar el lote se vencen los correos que ya no deben salir (D-048): así, al
// configurar el servidor de correo después de un tiempo, solo salen los que siguen vigentes.
func (worker *Worker) ProcessDue(ctx context.Context) (sent int, failed int, err error) {
	if err := worker.expire(ctx); err != nil {
		return 0, 0, err
	}
	batch, err := worker.claim(ctx)
	if err != nil {
		return 0, 0, err
	}
	// steady conserva los valores de ctx pero no su cancelación: es el contexto del trabajo
	// que no se deja a medias. El envío y las anotaciones tienen sus propios tiempos límite.
	steady := context.WithoutCancel(ctx)
	for index, item := range batch {
		if ctx.Err() != nil {
			if err := worker.release(steady, batch[index:]); err != nil {
				return sent, failed, err
			}
			break
		}
		message, sendErr := worker.queue.Open(item.sealed)
		if sendErr == nil {
			sendErr = worker.sender.Send(steady, message)
		}
		if sendErr == nil {
			if err := worker.markSent(steady, item.id); err != nil {
				return sent, failed, err
			}
			sent++
			worker.logger.Info("correo enviado", "kind", item.sealed.Kind, "id", item.id)
			continue
		}
		failed++
		final, err := worker.markFailed(steady, item, sendErr)
		if err != nil {
			return sent, failed, err
		}
		worker.logger.Warn("no se pudo enviar un correo",
			"kind", item.sealed.Kind, "id", item.id, "attempt", item.attempts, "final", final, "error", sendErr)
	}
	return sent, failed, nil
}

// expire vence los correos que pasaron su vigencia (Expire) y lo anota en el registro.
func (worker *Worker) expire(ctx context.Context) error {
	var expired int64
	err := worker.database.InPlatform(ctx, func(tx pgx.Tx) error {
		var err error
		expired, err = Expire(ctx, tx)
		return err
	})
	if err != nil {
		return err
	}
	if expired > 0 {
		worker.logger.Warn("correos vencidos sin enviarse", "count", expired)
	}
	return nil
}

// release devuelve a la cola los correos apartados que ya no se van a intentar en esta
// pasada, porque el worker está terminando: les descuenta el intento que claim les contó y
// los deja disponibles de inmediato, sin esperar a que venza el apartado.
func (worker *Worker) release(ctx context.Context, items []queued) error {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.id)
	}
	ctx, cancel := context.WithTimeout(ctx, bookkeepingTimeout)
	defer cancel()
	err := worker.database.InPlatform(ctx, func(tx pgx.Tx) error {
		const update = `
			UPDATE email_outbox
			SET
				attempts = attempts - 1,
				next_attempt_at = now()
			WHERE id = ANY($1::uuid[])
			  AND status = 'pending'`
		_, err := tx.Exec(ctx, update, ids)
		return err
	})
	if err != nil {
		return fmt.Errorf("correo: no se pudieron devolver a la cola los correos sin enviar: %w", err)
	}
	return nil
}

// claim aparta un lote de correos pendientes: les cuenta el intento y recorre su siguiente
// intento al final del apartado. El envío ocurre después, fuera de la transacción, para no
// tener una transacción abierta mientras se habla con el servidor de correo.
func (worker *Worker) claim(ctx context.Context) ([]queued, error) {
	var batch []queued
	err := worker.database.InPlatform(ctx, func(tx pgx.Tx) error {
		batch = batch[:0]
		// SKIP LOCKED deja que dos workers trabajen a la vez sin tomar el mismo correo.
		const query = `
			UPDATE email_outbox
			SET
				attempts = attempts + 1,
				next_attempt_at = now() + $1::interval
			WHERE id IN (
				SELECT id
				FROM email_outbox
				WHERE status = 'pending'
				  AND next_attempt_at <= now()
				ORDER BY next_attempt_at
				LIMIT $2
				FOR UPDATE SKIP LOCKED
			)
			RETURNING
				id,
				attempts,
				to_email,
				subject_enc,
				body_html_enc,
				body_text_enc,
				kind`
		rows, err := tx.Query(ctx, query, leaseDuration, batchSize)
		if err != nil {
			return fmt.Errorf("correo: no se pudo tomar la cola: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var item queued
			err := rows.Scan(
				&item.id,
				&item.attempts,
				&item.sealed.To,
				&item.sealed.Subject,
				&item.sealed.HTML,
				&item.sealed.Text,
				&item.sealed.Kind,
			)
			if err != nil {
				return fmt.Errorf("correo: no se pudo leer la cola: %w", err)
			}
			item.sealed.ID = item.id
			batch = append(batch, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return batch, nil
}

// markSent marca un correo como enviado y borra su asunto y sus cuerpos: traen enlaces de un
// solo uso que no deben quedarse guardados, ni siquiera cifrados.
func (worker *Worker) markSent(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, bookkeepingTimeout)
	defer cancel()
	return worker.database.InPlatform(ctx, func(tx pgx.Tx) error {
		const update = `
			UPDATE email_outbox
			SET
				status = 'sent',
				sent_at = now(),
				error = '',
				subject_enc = NULL,
				body_html_enc = NULL,
				body_text_enc = NULL
			WHERE id = $1`
		if _, err := tx.Exec(ctx, update, id); err != nil {
			return fmt.Errorf("correo: no se pudo marcar como enviado: %w", err)
		}
		return nil
	})
}

// markFailed anota el error de un envío. Si quedan reintentos, programa el siguiente; si no,
// deja el correo como fallido y ya no se reintenta solo. El fallido conserva su asunto y sus
// cuerpos cifrados mientras está vigente, para que el panel pueda reintentarlo; al vencer los
// borra Expire (D-048). Devuelve true cuando ya no se reintentará.
func (worker *Worker) markFailed(ctx context.Context, item queued, sendErr error) (bool, error) {
	message := cleanErrorText(sendErr.Error())
	final := item.attempts > len(retryDelays)
	ctx, cancel := context.WithTimeout(ctx, bookkeepingTimeout)
	defer cancel()
	err := worker.database.InPlatform(ctx, func(tx pgx.Tx) error {
		if final {
			const update = `
				UPDATE email_outbox
				SET
					status = 'failed',
					error = $2
				WHERE id = $1`
			_, err := tx.Exec(ctx, update, item.id, message)
			return err
		}
		const update = `
			UPDATE email_outbox
			SET
				error = $2,
				next_attempt_at = now() + $3::interval
			WHERE id = $1`
		_, err := tx.Exec(ctx, update, item.id, message, retryDelays[item.attempts-1])
		return err
	})
	if err != nil {
		return false, fmt.Errorf("correo: no se pudo anotar el error de envío: %w", err)
	}
	return final, nil
}

// cleanErrorText prepara el texto de un error de envío para guardarlo en la cola. La
// respuesta de un servidor de correo puede traer cualquier cosa: se quitan los bytes que
// PostgreSQL no acepta en un texto (los nulos y lo que no es UTF-8 válido) y se recorta sin
// partir un carácter a la mitad.
func cleanErrorText(text string) string {
	text = strings.ToValidUTF8(text, "?")
	text = strings.ReplaceAll(text, "\x00", "")
	if len(text) <= maxErrorLength {
		return text
	}
	cut := maxErrorLength
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}

// outboxRetention es lo que se conserva en la cola un correo ya enviado o que quedó como
// fallido, antes de borrarlo en el mantenimiento diario.
const outboxRetention = 30 * 24 * time.Hour

// Purge borra de la cola los correos enviados o fallidos hace más de 30 días. Los pendientes
// no se tocan. Lo corre «konto maintenance» con la conexión del rol dueño. Devuelve cuántos borró.
func Purge(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	const remove = `
		DELETE FROM email_outbox
		WHERE status IN ('sent', 'failed')
		  AND updated_at < $1`
	tag, err := tx.Exec(ctx, remove, now.UTC().Add(-outboxRetention))
	if err != nil {
		return 0, fmt.Errorf("mantenimiento: no se pudieron borrar los correos antiguos: %w", err)
	}
	return tag.RowsAffected(), nil
}

package notify

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Estados de un correo en la cola (columna status de email_outbox).
const (
	StatusPending = "pending"
	StatusSent    = "sent"
	StatusFailed  = "failed"
)

// ErrNotQueued es la respuesta de RetryFailed cuando el correo no existe.
var ErrNotQueued = errors.New("correo: el correo no está en la cola")

// ErrNotRetryable es la respuesta de RetryFailed cuando el correo no se puede reintentar: no
// está fallido, ya venció o ya no conserva su contenido.
var ErrNotRetryable = errors.New("correo: el correo no se puede reintentar")

// OutboxItem es un correo de la cola como lo ve el panel (paso 6 del prompt de la etapa 4):
// solo lo que está en claro. Nunca lleva el asunto ni los cuerpos, que están cifrados y no se
// descifran para mostrarlos (D-030).
type OutboxItem struct {
	ID       string `json:"id"`
	To       string `json:"to_email"`
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	Attempts int    `json:"attempts"`
	// Error es el último error del servidor de correo, o el motivo por el que se anuló o venció.
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// NextAttemptAt es el siguiente intento; solo en los pendientes.
	NextAttemptAt *time.Time `json:"next_attempt_at"`
	SentAt        *time.Time `json:"sent_at"`
	// ExpiresAt es cuándo deja de poder enviarse (Validity).
	ExpiresAt time.Time `json:"expires_at"`
	// Retryable dice si el panel puede reintentarlo: está fallido, vigente y con contenido.
	Retryable bool `json:"retryable"`
}

// OutboxCounts es cuántos correos hay en la cola en cada estado.
type OutboxCounts struct {
	Pending int `json:"pending"`
	Sent    int `json:"sent"`
	Failed  int `json:"failed"`
}

// outboxColumns son las columnas con las que se lee un OutboxItem. Va con scanOutboxItem.
var outboxColumns = `
		id,
		to_email,
		kind,
		status,
		attempts,
		error,
		created_at,
		updated_at,
		CASE WHEN status = 'pending' THEN next_attempt_at END,
		sent_at,
		` + ExpiresAtSQL + `,
		(
			status = 'failed'
			AND subject_enc IS NOT NULL
			AND body_html_enc IS NOT NULL
			AND body_text_enc IS NOT NULL
			AND ` + ExpiresAtSQL + ` > now()
		)`

// scanOutboxItem lee un correo con las columnas de outboxColumns.
func scanOutboxItem(row pgx.Row) (OutboxItem, error) {
	var item OutboxItem
	err := row.Scan(
		&item.ID,
		&item.To,
		&item.Kind,
		&item.Status,
		&item.Attempts,
		&item.Error,
		&item.CreatedAt,
		&item.UpdatedAt,
		&item.NextAttemptAt,
		&item.SentAt,
		&item.ExpiresAt,
		&item.Retryable,
	)
	return item, err
}

// ListOutbox devuelve hasta limit correos de la cola en un estado: los pendientes por su
// siguiente intento (el próximo primero), los enviados por su fecha de envío y los fallidos
// por su último cambio (los más recientes primero). Necesita el alcance de plataforma.
func ListOutbox(ctx context.Context, tx pgx.Tx, status string, limit int) ([]OutboxItem, error) {
	var order string
	switch status {
	case StatusPending:
		order = "next_attempt_at, id"
	case StatusSent:
		order = "sent_at DESC, id"
	case StatusFailed:
		order = "updated_at DESC, id"
	default:
		return nil, fmt.Errorf("correo: estado desconocido %q", status)
	}
	query := `
		SELECT` + outboxColumns + `
		FROM email_outbox
		WHERE status = $1
		ORDER BY ` + order + `
		LIMIT $2`
	rows, err := tx.Query(ctx, query, status, limit)
	if err != nil {
		return nil, fmt.Errorf("correo: no se pudo leer la cola: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (OutboxItem, error) {
		return scanOutboxItem(row)
	})
	if err != nil {
		return nil, fmt.Errorf("correo: no se pudo leer un correo de la cola: %w", err)
	}
	return items, nil
}

// CountOutbox cuenta los correos de la cola en cada estado. Necesita el alcance de plataforma.
func CountOutbox(ctx context.Context, tx pgx.Tx) (OutboxCounts, error) {
	const query = `
		SELECT
			count(*) FILTER (WHERE status = 'pending'),
			count(*) FILTER (WHERE status = 'sent'),
			count(*) FILTER (WHERE status = 'failed')
		FROM email_outbox`
	var counts OutboxCounts
	if err := tx.QueryRow(ctx, query).Scan(&counts.Pending, &counts.Sent, &counts.Failed); err != nil {
		return OutboxCounts{}, fmt.Errorf("correo: no se pudo contar la cola: %w", err)
	}
	return counts, nil
}

// RetryFailed vuelve a poner en la cola un correo fallido que sigue vigente y conserva su
// contenido: queda pendiente, sin intentos ni error, para el siguiente paso del worker. Responde
// ErrNotQueued si no existe y ErrNotRetryable si no cumple. Necesita el alcance de plataforma.
func RetryFailed(ctx context.Context, tx pgx.Tx, id string) (OutboxItem, error) {
	update := `
		UPDATE email_outbox
		SET
			status = 'pending',
			attempts = 0,
			error = '',
			next_attempt_at = now()
		WHERE id = $1
		  AND status = 'failed'
		  AND subject_enc IS NOT NULL
		  AND body_html_enc IS NOT NULL
		  AND body_text_enc IS NOT NULL
		  AND ` + ExpiresAtSQL + ` > now()
		RETURNING` + outboxColumns
	item, err := scanOutboxItem(tx.QueryRow(ctx, update, id))
	if err == nil {
		return item, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return OutboxItem{}, fmt.Errorf("correo: no se pudo reintentar el correo: %w", err)
	}
	const exists = `
		SELECT count(*)
		FROM email_outbox
		WHERE id = $1`
	var count int
	if err := tx.QueryRow(ctx, exists, id).Scan(&count); err != nil {
		return OutboxItem{}, fmt.Errorf("correo: no se pudo buscar el correo: %w", err)
	}
	if count == 0 {
		return OutboxItem{}, ErrNotQueued
	}
	return OutboxItem{}, ErrNotRetryable
}

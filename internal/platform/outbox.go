package platform

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/notify"
)

// OutboxLimit es cuántos correos de un estado muestra el panel: los más recientes (o, en los
// pendientes, los próximos). La cola se limpia a los 30 días, así que casi siempre caben todos.
const OutboxLimit = 100

// OutboxView es la cola de correo como la ve el panel (paso 6 del prompt de la etapa 4): los
// correos de un estado y cuántos hay en cada uno. Nunca trae el asunto ni los cuerpos.
type OutboxView struct {
	Status string              `json:"status"`
	Counts notify.OutboxCounts `json:"counts"`
	Items  []notify.OutboxItem `json:"items"`
	Limit  int                 `json:"limit"`
}

// Outbox devuelve los correos de la cola en un estado (pending, sent o failed) y los totales.
// Solo lee las columnas en claro: no descifra nada (D-030).
func (service *Service) Outbox(ctx context.Context, status string) (OutboxView, error) {
	switch status {
	case notify.StatusPending, notify.StatusSent, notify.StatusFailed:
	default:
		return OutboxView{}, &ValidationError{Fields: map[string]string{"status": "Elige pendientes, enviados o fallidos."}}
	}
	view := OutboxView{Status: status, Limit: OutboxLimit}
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		var err error
		view.Counts, err = notify.CountOutbox(ctx, tx)
		if err != nil {
			return err
		}
		view.Items, err = notify.ListOutbox(ctx, tx, status, OutboxLimit)
		return err
	})
	if err != nil {
		return OutboxView{}, err
	}
	return view, nil
}

// RetryMail vuelve a poner en la cola un correo fallido que sigue vigente (D-048, D-051): el
// worker lo intentará en su siguiente pasada, con los reintentos completos. Queda en la
// bitácora con el destinatario y el tipo.
func (service *Service) RetryMail(ctx context.Context, actor Actor, id string) (notify.OutboxItem, error) {
	if !db.IsUUID(id) {
		return notify.OutboxItem{}, ErrNotFound
	}
	var item notify.OutboxItem
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		var err error
		item, err = notify.RetryFailed(ctx, tx, id)
		switch {
		case errors.Is(err, notify.ErrNotQueued):
			return ErrNotFound
		case errors.Is(err, notify.ErrNotRetryable):
			return &ConflictError{Message: "Este correo ya no se puede reintentar: no está fallido, venció o ya no conserva su contenido."}
		case err != nil:
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			UserID:   actor.UserID,
			Action:   audit.ActionMailRetried,
			Entity:   audit.EntityEmail,
			EntityID: item.ID,
			After:    map[string]any{"to_email": item.To, "kind": item.Kind},
			IP:       actor.IP,
		})
	})
	if err != nil {
		return notify.OutboxItem{}, err
	}
	return item, nil
}

package ledger

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// PaymentAlert es un aviso de límite de pago por mandar: una tarjeta, su periodo cortado que no
// está pagado y el umbral (días antes del límite) que lo dispara.
type PaymentAlert struct {
	Card   Account
	Period CardPeriod
	// DaysBefore es el umbral más cercano al límite de los que quedaron atrás.
	DaysBefore int
}

// ClaimPaymentAlerts revisa, con el alcance de quien llama, los periodos de las tarjetas en uso
// de un espacio y aparta los avisos de límite de pago que le tocan hoy (en la zona del espacio):
// un periodo cortado que no está pagado avisa cuando le quedan a lo más N días, para cada N de
// la configuración del usuario (sección 13.2, D-060). Cada umbral se aparta una sola vez en
// card_due_alerts_sent; si dos umbrales quedan atrás a la vez, sale un solo aviso.
//
// send recibe los avisos apartados dentro de la misma transacción, para encolar los correos: si
// falla, nada queda apartado. Lo usa el worker, que entra con el alcance de cada destinatario
// (Titulares y Editores), así que solo ve lo que el destinatario puede ver. Devuelve cuántos
// avisos apartó.
func (service *Service) ClaimPaymentAlerts(ctx context.Context, caller platform.Caller, spaceID string, send func(tx pgx.Tx, access spaces.Access, alerts []PaymentAlert) error) (int, error) {
	claimed := 0
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		claimed = 0
		userID := access.Caller.Identity.UserID
		enabled, thresholds, err := spaces.PaymentDuePreference(ctx, tx, access.Space.ID, userID)
		if err != nil || !enabled {
			return err
		}
		cards, err := service.listAccounts(ctx, tx, access, KindCreditCard)
		if err != nil {
			return err
		}
		today := service.today(access)
		var alerts []PaymentAlert
		for _, card := range cards {
			if card.ArchivedAt != nil {
				continue
			}
			if err := ensurePeriods(ctx, tx, card.ID, today); err != nil {
				return err
			}
			periods, err := cardPeriods(ctx, tx, card, today)
			if err != nil {
				return err
			}
			for _, period := range periods {
				if period.Status != PeriodPending {
					continue
				}
				crossed := crossedThresholds(thresholds, period.DaysToDue)
				if len(crossed) == 0 {
					continue
				}
				fresh, err := claimThresholds(ctx, tx, access, period.ID, crossed)
				if err != nil {
					return err
				}
				if fresh {
					alerts = append(alerts, PaymentAlert{Card: card, Period: period, DaysBefore: slices.Min(crossed)})
				}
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

// crossedThresholds devuelve los umbrales que ya quedaron atrás cuando faltan daysToDue días
// para el límite de pago.
func crossedThresholds(thresholds []int, daysToDue int) []int {
	var crossed []int
	for _, days := range thresholds {
		if daysToDue <= days {
			crossed = append(crossed, days)
		}
	}
	return crossed
}

// claimThresholds anota los umbrales de un periodo como avisados al usuario y dice si alguno no
// lo estaba. Si otro proceso los anotó al mismo tiempo, la llave única lo detiene hasta que ese
// termine y entonces no anota nada: el aviso sale una sola vez.
func claimThresholds(ctx context.Context, tx pgx.Tx, access spaces.Access, periodID string, thresholds []int) (bool, error) {
	const insert = `
		INSERT INTO card_due_alerts_sent (
			card_period_id,
			user_id,
			days_before,
			client_id,
			space_id
		)
		SELECT
			$1,
			$2,
			threshold,
			$3,
			$4
		FROM unnest($5::smallint[]) AS threshold
		ON CONFLICT DO NOTHING`
	result, err := tx.Exec(ctx, insert,
		periodID,
		access.Caller.Identity.UserID,
		access.Caller.Identity.ClientID,
		access.Space.ID,
		thresholds,
	)
	if err != nil {
		return false, fmt.Errorf("finanzas: no se pudo anotar el aviso de pago: %w", err)
	}
	return result.RowsAffected() > 0, nil
}

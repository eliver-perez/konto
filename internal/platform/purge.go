package platform

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// invitationSendRetention es lo que se guarda cada envío de invitación del tope diario
// (invitation_sends, migración 0005). El tope solo cuenta los del día en la zona horaria del
// cliente; una semana deja margen de sobra para cualquier zona.
const invitationSendRetention = 7 * 24 * time.Hour

// PurgeInvitationSends borra los envíos de invitación que ya no cuentan para el tope diario,
// para que la tabla no crezca sin límite. No guardan a quién se invitó (eso queda en la
// bitácora), así que no se pierde nada.
//
// Lo corre «konto maintenance» con la conexión del rol dueño: el rol de la aplicación no
// tiene ningún permiso sobre esa tabla.
func PurgeInvitationSends(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	const purge = `
		DELETE FROM invitation_sends
		WHERE sent_at < $1`
	tag, err := tx.Exec(ctx, purge, now.UTC().Add(-invitationSendRetention))
	if err != nil {
		return 0, fmt.Errorf("mantenimiento: no se pudieron borrar los envíos de invitación antiguos: %w", err)
	}
	return tag.RowsAffected(), nil
}

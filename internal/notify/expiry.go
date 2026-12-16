package notify

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Vigencia de los correos de la cola (D-048). Un correo pendiente o fallido se puede enviar
// mientras está vigente; después ya no sale, aunque se configure el servidor de correo o se
// pida reintentarlo, y se borra su contenido cifrado.
const (
	// InvitationValidity es la vigencia de una invitación: la de su enlace
	// (auth.InvitationLifetime; una prueba de auth comprueba que coincidan).
	InvitationValidity = 48 * time.Hour
	// PasswordResetValidity es la vigencia de un restablecimiento de contraseña: la de su
	// enlace (auth.PasswordResetLifetime).
	PasswordResetValidity = 30 * time.Minute
	// PaymentDueValidity es la vigencia del aviso de límite de pago: el siguiente umbral llega a
	// los pocos días y, pasado el límite, el aviso ya no sirve (D-060).
	PaymentDueValidity = 48 * time.Hour
	// NoticeValidity es la vigencia de los avisos que no llevan enlace de acceso (seguridad y
	// los de las etapas siguientes): después de una semana el aviso ya no sirve de mucho.
	NoticeValidity = 7 * 24 * time.Hour
)

// Validity devuelve cuánto tiempo, desde que se encola, sigue vigente un correo del tipo dado.
// Los que llevan un enlace duran lo que su enlace: mandarlo después solo entregaría un enlace
// vencido.
func Validity(kind string) time.Duration {
	switch kind {
	case KindInvitation:
		return InvitationValidity
	case KindPasswordReset:
		return PasswordResetValidity
	case KindPaymentDue:
		return PaymentDueValidity
	default:
		return NoticeValidity
	}
}

// ExpiresAtSQL es la expresión SQL con el instante en que vence un correo de email_outbox,
// según su tipo y su fecha de alta. Se arma con las constantes de Validity: no lleva nada que
// venga de fuera.
var ExpiresAtSQL = fmt.Sprintf(`(
		created_at + CASE kind
			WHEN '%s' THEN make_interval(secs => %d)
			WHEN '%s' THEN make_interval(secs => %d)
			WHEN '%s' THEN make_interval(secs => %d)
			ELSE make_interval(secs => %d)
		END
	)`,
	KindInvitation, int64(InvitationValidity/time.Second),
	KindPasswordReset, int64(PasswordResetValidity/time.Second),
	KindPaymentDue, int64(PaymentDueValidity/time.Second),
	int64(NoticeValidity/time.Second),
)

// Expire da por terminados los correos que vencieron: un pendiente pasa a fallido con el
// motivo «Venció sin enviarse» (y el último error, si lo hubo), y a todos se les borra el
// asunto y los cuerpos cifrados, que ya no van a salir. Lo llaman el worker en cada pasada y
// «konto maintenance» a diario, así que también se limpia la cola mientras no hay servidor de
// correo. Devuelve cuántos pendientes vencieron.
func Expire(ctx context.Context, tx pgx.Tx) (int64, error) {
	expirePending := `
		UPDATE email_outbox
		SET
			status = 'failed',
			error = CASE
				WHEN error <> '' THEN 'Venció sin enviarse. Último error: ' || error
				ELSE 'Venció sin enviarse.'
			END,
			subject_enc = NULL,
			body_html_enc = NULL,
			body_text_enc = NULL
		WHERE status = 'pending'
		  AND ` + ExpiresAtSQL + ` <= now()`
	tag, err := tx.Exec(ctx, expirePending)
	if err != nil {
		return 0, fmt.Errorf("correo: no se pudieron vencer los correos pendientes: %w", err)
	}
	clearFailed := `
		UPDATE email_outbox
		SET
			subject_enc = NULL,
			body_html_enc = NULL,
			body_text_enc = NULL
		WHERE status = 'failed'
		  AND subject_enc IS NOT NULL
		  AND ` + ExpiresAtSQL + ` <= now()`
	if _, err := tx.Exec(ctx, clearFailed); err != nil {
		return 0, fmt.Errorf("correo: no se pudo borrar el contenido de los correos fallidos vencidos: %w", err)
	}
	return tag.RowsAffected(), nil
}

// CancelPending da por fallidos, con el motivo indicado, los correos de un tipo para un
// destinatario que todavía podían salir (pendientes, o fallidos con contenido) y borra su
// contenido. Sirve cuando el enlace que llevan dejó de valer, por ejemplo al generar otra
// invitación (D-049). Necesita el alcance de plataforma. Devuelve cuántos anuló.
func CancelPending(ctx context.Context, tx pgx.Tx, to string, kind string, reason string) (int64, error) {
	const update = `
		UPDATE email_outbox
		SET
			status = 'failed',
			error = $3,
			subject_enc = NULL,
			body_html_enc = NULL,
			body_text_enc = NULL
		WHERE lower(to_email) = lower($1)
		  AND kind = $2
		  AND status IN ('pending', 'failed')
		  AND subject_enc IS NOT NULL`
	tag, err := tx.Exec(ctx, update, to, kind, cleanErrorText(reason))
	if err != nil {
		return 0, fmt.Errorf("correo: no se pudieron anular los correos anteriores: %w", err)
	}
	return tag.RowsAffected(), nil
}

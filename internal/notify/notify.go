// Package notify maneja el correo de Konto: arma los mensajes, los deja en la cola
// (email_outbox) y los entrega desde «konto worker».
//
// La API nunca envía correo directamente: lo encola dentro de la misma transacción de la
// acción que lo origina. Así un correo solo existe si la acción se confirmó, y una falla del
// servidor de correo no afecta a quien usa la aplicación.
package notify

import (
	"context"
	"fmt"
	"net/mail"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Tipos de correo (columna kind de email_outbox).
const (
	KindInvitation               = "invitation"
	KindPasswordReset            = "password_reset"
	KindAccountLocked            = "account_locked"
	KindAccountUnlocked          = "account_unlocked"
	KindNewDevice                = "new_device"
	KindPasswordChanged          = "password_changed"
	KindTwoFactorEnabled         = "two_factor_enabled"
	KindTwoFactorDisabled        = "two_factor_disabled"
	KindTwoFactorReset           = "two_factor_reset"
	KindRecoveryCodesRegenerated = "recovery_codes_regenerated"
	KindRecoveryCodeUsed         = "recovery_code_used"
)

// Message es un correo listo para encolarse o entregarse.
type Message struct {
	// To es la dirección del destinatario.
	To string
	// Subject es el asunto.
	Subject string
	// HTML y Text son las dos versiones del cuerpo.
	HTML string
	Text string
	// Kind es el tipo de correo (constantes Kind*).
	Kind string
}

// Enqueue deja un correo en la cola, dentro de la transacción indicada. La transacción debe
// tener alcance de plataforma: la cola no pertenece a ningún cliente.
func Enqueue(ctx context.Context, tx pgx.Tx, message Message) error {
	if _, err := mail.ParseAddress(message.To); err != nil {
		return fmt.Errorf("correo: la dirección del destinatario no es válida")
	}
	const insert = `
		INSERT INTO email_outbox (
			to_email,
			subject,
			body_html,
			body_text,
			kind
		)
		VALUES ($1, $2, $3, $4, $5)`
	_, err := tx.Exec(ctx, insert,
		message.To,
		singleLine(message.Subject),
		message.HTML,
		message.Text,
		message.Kind,
	)
	if err != nil {
		return fmt.Errorf("correo: no se pudo encolar el mensaje %s: %w", message.Kind, err)
	}
	return nil
}

// singleLine quita los saltos de línea de un texto que va en un encabezado del correo, para
// que un nombre con saltos de línea no pueda inyectar encabezados.
func singleLine(text string) string {
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	return strings.TrimSpace(text)
}

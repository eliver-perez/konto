// Package notify maneja el correo de Konto: arma los mensajes, los deja en la cola
// (email_outbox) y los entrega desde «konto worker».
//
// La API nunca envía correo directamente: lo encola dentro de la misma transacción de la
// acción que lo origina. Así un correo solo existe si la acción se confirmó, y una falla del
// servidor de correo no afecta a quien usa la aplicación.
//
// En la cola, el asunto y los cuerpos de cada correo se guardan cifrados con la llave maestra
// (D-030): pueden llevar un enlace de acceso, y solo se descifran en el momento de enviarlos.
package notify

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/seal"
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
	// KindPaymentDue es el aviso de límite de pago de una tarjeta (sección 13.2, etapa 5).
	KindPaymentDue = "payment_due"
	// KindStatementReady y KindStatementFailed avisan a quien subió un estado de cuenta que su
	// importación está lista para revisar o que falló (sección 13.2, etapa 6).
	KindStatementReady  = "statement_ready"
	KindStatementFailed = "statement_failed"
	// KindTest es el correo de prueba de «konto admin send-test-email». No pasa por la cola.
	KindTest = "test"
)

// sealPurpose es el propósito con el que se deriva de la llave maestra la llave de la cola.
// Es distinto del de los secretos de dos pasos: un dato cifrado para un uso no abre con la
// llave del otro.
const sealPurpose = "outbox"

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

// Sealed es un correo como está guardado en la cola: el destinatario y el tipo en claro, y el
// asunto y los cuerpos cifrados.
type Sealed struct {
	// ID es el identificador de la fila. El cifrado está ligado a él.
	ID string
	// To y Kind son el destinatario y el tipo de correo.
	To   string
	Kind string
	// Subject, HTML y Text son el asunto y los dos cuerpos, cifrados.
	Subject []byte
	HTML    []byte
	Text    []byte
}

// Queue es la cola de correo: cifra lo que se encola y descifra lo que se va a enviar.
type Queue struct {
	box *seal.Box
}

// NewQueue crea la cola con la llave maestra (KONTO_DATA_KEY). La necesitan todos los que
// encolan correo (la API y «konto admin») y quien lo entrega («konto worker»), y tiene que ser
// la misma en todos: con otra llave, lo encolado no se puede abrir.
func NewQueue(dataKey []byte) (*Queue, error) {
	box, err := seal.New(dataKey, sealPurpose)
	if err != nil {
		return nil, fmt.Errorf("correo: %w", err)
	}
	return &Queue{box: box}, nil
}

// fieldContext es el dato autenticado con el que se cifra un campo de un correo: lo liga a
// su fila y a su columna. Un valor copiado a otra fila, o el cuerpo puesto en el lugar del
// asunto, no abre.
func fieldContext(id string, field string) string {
	return "outbox:" + id + ":" + field
}

// seal cifra el asunto y los cuerpos de un mensaje para la fila con el identificador dado.
func (queue *Queue) seal(id string, message Message) (Sealed, error) {
	sealed := Sealed{ID: id, To: message.To, Kind: message.Kind}
	fields := []struct {
		name   string
		plain  string
		target *[]byte
	}{
		{"subject", singleLine(message.Subject), &sealed.Subject},
		{"html", message.HTML, &sealed.HTML},
		{"text", message.Text, &sealed.Text},
	}
	for _, field := range fields {
		encrypted, err := queue.box.Seal([]byte(field.plain), fieldContext(id, field.name))
		if err != nil {
			return Sealed{}, fmt.Errorf("correo: no se pudo cifrar el mensaje: %w", err)
		}
		*field.target = encrypted
	}
	return sealed, nil
}

// Open descifra un correo de la cola. Devuelve un error si alguno de sus campos no abre: se
// cifró con otra llave maestra, se alteró o no es de esa fila.
func (queue *Queue) Open(sealed Sealed) (Message, error) {
	message := Message{To: sealed.To, Kind: sealed.Kind}
	fields := []struct {
		name   string
		sealed []byte
		target *string
	}{
		{"subject", sealed.Subject, &message.Subject},
		{"html", sealed.HTML, &message.HTML},
		{"text", sealed.Text, &message.Text},
	}
	for _, field := range fields {
		plain, err := queue.box.Open(field.sealed, fieldContext(sealed.ID, field.name))
		if err != nil {
			return Message{}, errors.New("correo: el mensaje de la cola no se pudo descifrar (¿cambió KONTO_DATA_KEY?)")
		}
		*field.target = string(plain)
	}
	return message, nil
}

// Enqueue deja un correo en la cola, cifrado, dentro de la transacción indicada. La
// transacción puede tener alcance de plataforma o el de un usuario con sesión; este último
// solo puede insertar en la cola, no leerla.
func (queue *Queue) Enqueue(ctx context.Context, tx pgx.Tx, message Message) error {
	if queue == nil {
		return errors.New("correo: falta la cola de correo")
	}
	if _, err := mail.ParseAddress(message.To); err != nil {
		return fmt.Errorf("correo: la dirección del destinatario no es válida")
	}
	// El identificador se genera aquí porque el cifrado va ligado a él.
	sealed, err := queue.seal(db.NewID(), message)
	if err != nil {
		return err
	}
	const insert = `
		INSERT INTO email_outbox (
			id,
			to_email,
			subject_enc,
			body_html_enc,
			body_text_enc,
			kind
		)
		VALUES ($1, $2, $3, $4, $5, $6)`
	_, err = tx.Exec(ctx, insert,
		sealed.ID,
		sealed.To,
		sealed.Subject,
		sealed.HTML,
		sealed.Text,
		sealed.Kind,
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

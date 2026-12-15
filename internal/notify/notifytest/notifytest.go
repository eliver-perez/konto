// Package notifytest da a las pruebas de los demás paquetes una forma de leer los correos que
// quedaron en la cola. Como la cola guarda cifrados el asunto y los cuerpos (D-030), una
// consulta directa ya no sirve para sacar, por ejemplo, el enlace de una invitación.
//
// Solo lo importan archivos de prueba.
package notifytest

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eliver-perez/konto/internal/notify"
)

// Messages devuelve, descifrados, los correos de un tipo para un destinatario que todavía
// conservan su contenido (los que no se han enviado), del más antiguo al más reciente.
//
// pool debe ser la conexión del rol dueño, que lee la cola completa, y queue la cola creada
// con la misma llave maestra que el servicio que se está probando.
func Messages(ctx context.Context, t *testing.T, pool *pgxpool.Pool, queue *notify.Queue, kind string, to string) []notify.Message {
	t.Helper()
	const query = `
		SELECT
			id,
			to_email,
			kind,
			subject_enc,
			body_html_enc,
			body_text_enc
		FROM email_outbox
		WHERE kind = $1
		  AND to_email = $2
		  AND body_text_enc IS NOT NULL
		ORDER BY created_at, id`
	rows, err := pool.Query(ctx, query, kind, to)
	if err != nil {
		t.Fatalf("no se pudo consultar la cola de correo: %v", err)
	}
	defer rows.Close()

	var messages []notify.Message
	for rows.Next() {
		var sealed notify.Sealed
		err := rows.Scan(
			&sealed.ID,
			&sealed.To,
			&sealed.Kind,
			&sealed.Subject,
			&sealed.HTML,
			&sealed.Text,
		)
		if err != nil {
			t.Fatalf("no se pudo leer la cola de correo: %v", err)
		}
		message, err := queue.Open(sealed)
		if err != nil {
			t.Fatalf("un correo de la cola no descifra: %v", err)
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("no se pudo leer la cola de correo: %v", err)
	}
	return messages
}

// LastText devuelve el cuerpo en texto del correo más reciente de un tipo para un
// destinatario. La prueba falla si no hay ninguno.
func LastText(ctx context.Context, t *testing.T, pool *pgxpool.Pool, queue *notify.Queue, kind string, to string) string {
	t.Helper()
	messages := Messages(ctx, t, pool, queue, kind, to)
	if len(messages) == 0 {
		t.Fatalf("no hay ningún correo %s para %s", kind, to)
	}
	return messages[len(messages)-1].Text
}

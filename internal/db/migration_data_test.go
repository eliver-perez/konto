package db_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/testdb"
)

// migratedUpTo crea una base temporal con las migraciones aplicadas solo hasta la versión
// indicada y le abre la conexión del rol dueño (Owner), para sembrar datos con el esquema
// anterior a la migración que se prueba. La conexión de la aplicación (App) queda sin abrir:
// el esquema todavía no es el que el programa espera.
func migratedUpTo(t *testing.T, version int) *testdb.Database {
	t.Helper()
	database := testdb.NewEmpty(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	applied, err := db.MigrateUpTo(ctx, database.OwnerURL, database.AppRole, version)
	if err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones hasta la %d: %v", version, err)
	}
	if len(applied) != version {
		t.Fatalf("se esperaban %d migraciones aplicadas y fueron %d", version, len(applied))
	}
	database.Owner, err = db.Open(ctx, database.OwnerURL, "konto-test-owner")
	if err != nil {
		t.Fatalf("no se pudo abrir la base temporal como dueño: %v", err)
	}
	t.Cleanup(database.Owner.Close)
	return database
}

// finishMigrations aplica las migraciones que faltan, como lo hará «konto migrate» en una
// instalación que ya tenía datos.
func finishMigrations(t *testing.T, database *testdb.Database) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if _, err := db.Migrate(ctx, database.OwnerURL, database.AppRole); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones restantes: %v", err)
	}
}

// TestOutboxMigrationLeavesNoReadableMail comprueba la migración 0003 sobre una cola que ya
// tenía correos de la etapa 1, en claro: después de migrar no queda texto legible de ninguno,
// los que estaban pendientes quedan como fallidos (no se podían cifrar desde SQL) y los ya
// enviados conservan su estado.
func TestOutboxMigrationLeavesNoReadableMail(t *testing.T) {
	t.Parallel()
	database := migratedUpTo(t, 2)
	owner := database.Owner
	ctx := context.Background()

	const token = "Tok3n-de-la-etapa-1_abcdefghijklmnopqrstuvw"
	const link = "https://konto.example.test/invitacion#token=" + token
	const insert = `
		INSERT INTO email_outbox (
			to_email,
			subject,
			body_html,
			body_text,
			kind,
			status,
			attempts,
			sent_at,
			error
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
	sentAt := time.Date(2026, time.November, 30, 18, 0, 0, 0, time.UTC)
	rows := []struct {
		to       string
		subject  string
		html     string
		text     string
		status   string
		attempts int
		sentAt   *time.Time
		failure  string
	}{
		{"pendiente@example.test", "Te invitaron a Konto", "<p>Abre " + link + "</p>", "Abre " + link, "pending", 0, nil, ""},
		{"reintento@example.test", "Restablece tu contraseña", "<p>Entra a " + link + "</p>", "Entra a " + link, "pending", 3, nil, "servidor ocupado"},
		{"enviado@example.test", "Asunto ya enviado", "", "", "sent", 1, &sentAt, ""},
		{"fallido@example.test", "Asunto que falló", "", "", "failed", 8, nil, "buzón inexistente"},
	}
	for _, row := range rows {
		_, err := owner.Pool().Exec(ctx, insert,
			row.to, row.subject, row.html, row.text, "invitation", row.status, row.attempts, row.sentAt, row.failure)
		if err != nil {
			t.Fatalf("no se pudo sembrar el correo de %s: %v", row.to, err)
		}
	}

	finishMigrations(t, database)

	// Ninguna fila conserva texto del correo: ni asuntos, ni cuerpos, ni el enlace o su token.
	const dump = `
		SELECT e::text
		FROM email_outbox e
		ORDER BY to_email`
	dumped, err := owner.Pool().Query(ctx, dump)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(dumped, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != len(rows) {
		t.Fatalf("la migración no debía borrar correos: había %d y quedan %d", len(rows), len(lines))
	}
	all := strings.Join(lines, "\n")
	for _, secret := range []string{token, link, "konto.example.test", "Te invitaron", "Restablece", "Asunto ya enviado", "Asunto que falló", "Abre", "Entra a"} {
		if strings.Contains(all, secret) {
			t.Errorf("después de migrar, en la cola todavía se lee %q", secret)
		}
	}

	// Las columnas en claro ya no existen.
	const oldColumns = `
		SELECT count(*)
		FROM information_schema.columns
		WHERE table_schema = 'public'
		  AND table_name = 'email_outbox'
		  AND column_name IN ('subject', 'body_html', 'body_text')`
	if got := ownerValue[int](t, database, oldColumns); got != 0 {
		t.Errorf("las columnas en claro debían desaparecer y quedan %d", got)
	}

	// Los pendientes quedaron como fallidos, con el motivo, y ya no los toma el worker.
	const converted = `
		SELECT count(*)
		FROM email_outbox
		WHERE to_email IN ('pendiente@example.test', 'reintento@example.test')
		  AND status = 'failed'
		  AND error LIKE '%migración 0003%'
		  AND subject_enc IS NULL
		  AND body_html_enc IS NULL
		  AND body_text_enc IS NULL`
	if got := ownerValue[int](t, database, converted); got != 2 {
		t.Errorf("los dos correos pendientes debían quedar como fallidos y sin contenido: %d", got)
	}
	const untouched = `
		SELECT count(*)
		FROM email_outbox
		WHERE (to_email = 'enviado@example.test' AND status = 'sent' AND sent_at = $1 AND attempts = 1)
		   OR (to_email = 'fallido@example.test' AND status = 'failed' AND error = 'buzón inexistente' AND attempts = 8)`
	if got := ownerValue[int](t, database, untouched, sentAt); got != 2 {
		t.Errorf("los correos ya enviados o fallidos debían conservar su estado: %d", got)
	}
	const pending = `
		SELECT count(*)
		FROM email_outbox
		WHERE status = 'pending'`
	if got := ownerValue[int](t, database, pending); got != 0 {
		t.Errorf("no debía quedar ningún correo pendiente sin cifrar: %d", got)
	}

	// Desde aquí un pendiente sin su contenido cifrado no entra a la cola.
	const incomplete = `
		INSERT INTO email_outbox (
			to_email,
			subject_enc,
			body_html_enc,
			kind
		)
		VALUES ('nuevo@example.test', '\x01', '\x02', 'invitation')`
	if _, err := owner.Pool().Exec(ctx, incomplete); db.ErrorCode(err) != "23514" {
		t.Errorf("un correo pendiente incompleto debía rechazarse por la restricción: %v", err)
	}
}

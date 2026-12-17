package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/files"
	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/notify/notifytest"
	"github.com/eliver-perez/konto/internal/testdb"
	"github.com/eliver-perez/konto/internal/version"
	"github.com/eliver-perez/konto/web"
)

// linkPattern reconoce el enlace de invitación que imprime «konto admin create-superadmin».
var linkPattern = regexp.MustCompile(`http://localhost:8720/invitacion#token=[A-Za-z0-9_-]{43}`)

// result es lo que dejó una corrida del programa.
type result struct {
	code   int
	stdout string
	stderr string
}

// runCLI corre el programa con los argumentos y las variables de entorno indicados, en una
// carpeta de trabajo vacía (sin .local/).
func runCLI(t *testing.T, ctx context.Context, environment map[string]string, arguments ...string) result {
	t.Helper()
	return runCLIIn(t, ctx, t.TempDir(), environment, arguments...)
}

// runCLIIn es runCLI con la carpeta de trabajo indicada.
func runCLIIn(t *testing.T, ctx context.Context, workDir string, environment map[string]string, arguments ...string) result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(ctx, Environment{
		Args:   arguments,
		Stdout: &stdout,
		Stderr: &stderr,
		LookupEnv: func(name string) (string, bool) {
			value, ok := environment[name]
			return value, ok
		},
		WorkDir:  workDir,
		Operator: "pruebas",
	})
	return result{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

// testEnvironment arma las variables de entorno de desarrollo que apuntan a la base temporal.
func testEnvironment(t *testing.T, database *testdb.Database) map[string]string {
	t.Helper()
	return map[string]string{
		"KONTO_ENV":                "dev",
		"KONTO_PUBLIC_URL":         "http://localhost:8720",
		"KONTO_LISTEN":             "127.0.0.1:8720",
		"KONTO_DATABASE_URL":       database.AppURL,
		"KONTO_OWNER_DATABASE_URL": database.OwnerURL,
		"KONTO_DATA_DIR":           t.TempDir(),
		"KONTO_DATA_KEY":           base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)),
		"KONTO_MAIL_DIR":           filepath.Join(t.TempDir(), "correo"),
	}
}

// count devuelve el resultado de una consulta de conteo hecha con la conexión del dueño.
func count(t *testing.T, database *testdb.Database, sql string, arguments ...any) int {
	t.Helper()
	var total int
	if err := database.Owner.Pool().QueryRow(context.Background(), sql, arguments...).Scan(&total); err != nil {
		t.Fatalf("no se pudo contar: %v", err)
	}
	return total
}

// TestVersionHelpAndUsageErrors comprueba los subcomandos que no necesitan configuración y
// los códigos de salida de los errores de uso.
func TestVersionHelpAndUsageErrors(t *testing.T) {
	ctx := context.Background()
	empty := map[string]string{}

	shown := runCLI(t, ctx, empty, "version")
	if shown.code != exitOK || strings.TrimSpace(shown.stdout) != "konto "+version.String() {
		t.Errorf("version: %+v", shown)
	}
	help := runCLI(t, ctx, empty, "help")
	if help.code != exitOK || !strings.Contains(help.stdout, "konto [--env-file ARCHIVO]") {
		t.Errorf("help: %+v", help)
	}
	adminHelp := runCLI(t, ctx, empty, "admin", "help")
	if adminHelp.code != exitOK || !strings.Contains(adminHelp.stdout, "create-superadmin") {
		t.Errorf("admin help: %+v", adminHelp)
	}

	usageErrors := [][]string{
		{},
		{"no-existe"},
		{"--env-file"},
		{"migrate", "sobra"},
		{"api", "sobra"},
		{"api", "--puerto", "80"},
		{"worker", "sobra"},
		{"maintenance", "--opcion-rara"},
		{"admin"},
		{"admin", "no-existe"},
		{"admin", "create-superadmin"},
		{"admin", "create-superadmin", "--email", "raiz@example.test"},
		{"admin", "create-superadmin", "--name", "Raíz"},
		{"admin", "reset-2fa"},
	}
	for _, arguments := range usageErrors {
		outcome := runCLI(t, ctx, empty, arguments...)
		if outcome.code != exitUsage {
			t.Errorf("konto %v debía salir con código %d y salió con %d (%s)", arguments, exitUsage, outcome.code, outcome.stderr)
		}
		if strings.TrimSpace(outcome.stderr) == "" {
			t.Errorf("konto %v debía explicar el error", arguments)
		}
	}

	// Sin configuración, los subcomandos que la necesitan lo dicen y no hacen nada.
	missing := runCLI(t, ctx, empty, "migrate")
	if missing.code != exitError || !strings.Contains(missing.stderr, "scripts/dev-db.sh start") {
		t.Errorf("sin configuración debía explicarse cómo crearla: %+v", missing)
	}
}

// TestMigrateOnMigratedDatabase comprueba que «konto migrate» sobre una base al día no hace nada.
func TestMigrateOnMigratedDatabase(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	outcome := runCLI(t, context.Background(), testEnvironment(t, database), "migrate")
	if outcome.code != exitOK || !strings.Contains(outcome.stdout, "ya estaba al día") {
		t.Errorf("migrate: %+v", outcome)
	}
}

// TestDevelopmentFilesAreLoadedOnlyInDev comprueba la lectura automática de .local/: funciona
// con KONTO_ENV=dev y se rechaza con cualquier otro entorno.
func TestDevelopmentFilesAreLoadedOnlyInDev(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	workDir := t.TempDir()
	local := filepath.Join(workDir, ".local")
	if err := os.MkdirAll(local, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name string, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(local, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("config.env", "KONTO_ENV=dev\nKONTO_PUBLIC_URL=http://localhost:8720\nKONTO_DATABASE_URL="+database.AppURL+"\n")
	write("owner.env", "KONTO_OWNER_DATABASE_URL="+database.OwnerURL+"\n")

	outcome := runCLIIn(t, context.Background(), workDir, map[string]string{}, "migrate")
	if outcome.code != exitOK {
		t.Fatalf("con .local/ de desarrollo, migrate debía funcionar sin opciones: %+v", outcome)
	}

	write("config.env", "KONTO_ENV=prod\nKONTO_PUBLIC_URL=https://konto.example.test\nKONTO_DATABASE_URL="+database.AppURL+"\n")
	outcome = runCLIIn(t, context.Background(), workDir, map[string]string{}, "migrate")
	if outcome.code != exitError || !strings.Contains(outcome.stderr, "--env-file") {
		t.Errorf("fuera de desarrollo, .local/ no debía leerse solo: %+v", outcome)
	}

	// Con --env-file explícito se usan esos archivos, en cualquier entorno.
	outcome = runCLIIn(t, context.Background(), t.TempDir(), map[string]string{},
		"--env-file", filepath.Join(local, "config.env"),
		"--env-file="+filepath.Join(local, "owner.env"),
		"migrate",
	)
	if outcome.code != exitOK {
		t.Errorf("con --env-file explícito, migrate debía funcionar: %+v", outcome)
	}
}

// TestCreateSuperadminCommand recorre «konto admin create-superadmin»: imprime un enlace de
// un solo uso, lo renueva mientras no se acepte y después se niega.
func TestCreateSuperadminCommand(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	environment := testEnvironment(t, database)
	ctx := context.Background()
	arguments := []string{"admin", "create-superadmin", "--email", "Raiz@Example.TEST", "--name", "Raíz Admin"}

	first := runCLI(t, ctx, environment, arguments...)
	if first.code != exitOK {
		t.Fatalf("el alta debía salir bien: %+v", first)
	}
	firstLink := linkPattern.FindString(first.stdout)
	if firstLink == "" || !strings.Contains(first.stdout, "Superadministrador creado: Raíz Admin <raiz@example.test>") {
		t.Fatalf("la salida debía traer el enlace de invitación:\n%s", first.stdout)
	}
	const created = `
		SELECT count(*)
		FROM users
		WHERE email = 'raiz@example.test'
		  AND is_superadmin
		  AND status = 'invited'`
	if count(t, database, created) != 1 {
		t.Error("el superadministrador debía quedar invitado en la base")
	}
	const recorded = `
		SELECT count(*)
		FROM audit_log
		WHERE action = 'superadmin.created'
		  AND after ->> 'operator' = 'pruebas'`
	if count(t, database, recorded) != 1 {
		t.Error("la bitácora debía decir quién corrió el comando")
	}

	second := runCLI(t, ctx, environment, arguments...)
	secondLink := linkPattern.FindString(second.stdout)
	if second.code != exitOK || secondLink == "" || secondLink == firstLink || !strings.Contains(second.stdout, "ya existía") {
		t.Fatalf("repetir el comando debía dar un enlace nuevo:\n%s", second.stdout)
	}
	const liveLinks = `
		SELECT count(*)
		FROM auth_tokens
		WHERE kind = 'invitation'
		  AND used_at IS NULL`
	if count(t, database, liveLinks) != 1 {
		t.Error("solo debía quedar vigente el último enlace")
	}

	// Con la cuenta ya activa, el comando se niega.
	const activate = `
		UPDATE users
		SET
			status = 'active',
			password_hash = 'no-es-un-hash-real'
		WHERE email = 'raiz@example.test'`
	if _, err := database.Owner.Pool().Exec(ctx, activate); err != nil {
		t.Fatal(err)
	}
	third := runCLI(t, ctx, environment, arguments...)
	if third.code != exitError || !strings.Contains(third.stderr, "ya definió su contraseña") || linkPattern.MatchString(third.stdout) {
		t.Errorf("con la cuenta activa no debía imprimirse otro enlace: %+v", third)
	}

	invalid := runCLI(t, ctx, environment, "admin", "create-superadmin", "--email", "sin-arroba", "--name", "Alguien")
	if invalid.code != exitError || !strings.Contains(invalid.stderr, "El correo no es válido.") {
		t.Errorf("un correo inválido debía rechazarse: %+v", invalid)
	}

	// Sin la conexión del rol dueño, el comando no puede hacer nada.
	withoutOwner := testEnvironment(t, database)
	delete(withoutOwner, "KONTO_OWNER_DATABASE_URL")
	refused := runCLI(t, ctx, withoutOwner, arguments...)
	if refused.code != exitError || !strings.Contains(refused.stderr, "KONTO_OWNER_DATABASE_URL") {
		t.Errorf("sin la conexión del dueño debía decirse qué variable falta: %+v", refused)
	}
}

// TestResetTwoFactorCommand comprueba «konto admin reset-2fa».
func TestResetTwoFactorCommand(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	environment := testEnvironment(t, database)
	ctx := context.Background()

	unknown := runCLI(t, ctx, environment, "admin", "reset-2fa", "--email", "nadie@example.test")
	if unknown.code != exitError || !strings.Contains(unknown.stderr, "no hay ningún usuario") {
		t.Errorf("un correo sin cuenta debía rechazarse: %+v", unknown)
	}

	const insert = `
		INSERT INTO users (
			email,
			name,
			is_superadmin,
			status,
			password_hash,
			totp_enabled,
			totp_secret_enc
		)
		VALUES ('raiz@example.test', 'Raíz Admin', true, 'active', 'no-es-un-hash-real', $1, $2)`
	if _, err := database.Owner.Pool().Exec(ctx, insert, true, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	// El aviso al usuario se guarda cifrado en la cola: sin la llave maestra el comando no
	// hace nada, en lugar de quitar los dos pasos sin avisar.
	withoutKey := testEnvironment(t, database)
	delete(withoutKey, "KONTO_DATA_KEY")
	refused := runCLI(t, ctx, withoutKey, "admin", "reset-2fa", "--email", "raiz@example.test")
	if refused.code != exitError || !strings.Contains(refused.stderr, "KONTO_DATA_KEY") {
		t.Errorf("sin la llave maestra debía decirse qué variable falta: %+v", refused)
	}
	const untouched = `
		SELECT count(*)
		FROM users
		WHERE email = 'raiz@example.test'
		  AND totp_enabled
		  AND totp_secret_enc IS NOT NULL`
	if count(t, database, untouched) != 1 {
		t.Fatal("sin la llave maestra no debía cambiarse nada")
	}

	done := runCLI(t, ctx, environment, "admin", "reset-2fa", "--email", "raiz@example.test")
	if done.code != exitOK || !strings.Contains(done.stdout, "Raíz Admin <raiz@example.test>") {
		t.Fatalf("el restablecimiento debía salir bien: %+v", done)
	}
	const cleared = `
		SELECT count(*)
		FROM users
		WHERE email = 'raiz@example.test'
		  AND NOT totp_enabled
		  AND totp_secret_enc IS NULL`
	if count(t, database, cleared) != 1 {
		t.Error("la verificación en dos pasos debía quedar desactivada")
	}
	const notified = `
		SELECT count(*)
		FROM email_outbox
		WHERE kind = 'two_factor_reset'
		  AND to_email = 'raiz@example.test'`
	if count(t, database, notified) != 1 {
		t.Error("el restablecimiento debía avisarse por correo")
	}
	// El aviso quedó cifrado con la llave maestra de la instalación: abre con ella.
	queue, err := notify.NewQueue(bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	notice := notifytest.LastText(ctx, t, database.Owner.Pool(), queue, notify.KindTwoFactorReset, "raiz@example.test")
	if !strings.Contains(notice, "Raíz") {
		t.Errorf("el aviso debía abrir con la llave maestra y saludar al usuario: %q", notice)
	}

	again := runCLI(t, ctx, environment, "admin", "reset-2fa", "--email", "raiz@example.test")
	if again.code != exitError || !strings.Contains(again.stderr, "no tiene activa") {
		t.Errorf("sin dos pasos activos no hay nada que restablecer: %+v", again)
	}
}

// TestMaintenanceCommand comprueba que «konto maintenance» borra lo vencido y conserva lo vigente.
func TestMaintenanceCommand(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	ctx := context.Background()

	const seed = `
		WITH someone AS (
			INSERT INTO users (email, name, is_superadmin)
			VALUES ('raiz@example.test', 'Raíz Admin', true)
			RETURNING id
		),
		new_sessions AS (
			INSERT INTO sessions (user_id, token_hash, csrf_token, pending_2fa, created_at, last_seen_at, expires_at, revoked_at)
			SELECT id, '\x01'::bytea, 'a', false, now() - interval '9 days', now() - interval '9 days', now() + interval '20 days', now() - interval '8 days' FROM someone
			UNION ALL
			SELECT id, '\x02'::bytea, 'b', false, now() - interval '40 days', now() - interval '9 days', now() - interval '8 days', NULL FROM someone
			UNION ALL
			SELECT id, '\x03'::bytea, 'c', false, now() - interval '9 days', now() - interval '8 days 13 hours', now() + interval '20 days', NULL FROM someone
			UNION ALL
			SELECT id, '\x04'::bytea, 'd', false, now(), now(), now() + interval '30 days', NULL FROM someone
			UNION ALL
			SELECT id, '\x05'::bytea, 'e', false, now() - interval '2 days', now() - interval '1 day', now() + interval '28 days', now() - interval '1 day' FROM someone
		),
		new_tokens AS (
			INSERT INTO auth_tokens (user_id, kind, token_hash, expires_at, used_at)
			SELECT id, 'invitation', '\x01'::bytea, now() - interval '6 days', now() - interval '8 days' FROM someone
			UNION ALL
			SELECT id, 'password_reset', '\x02'::bytea, now() - interval '8 days', NULL FROM someone
			UNION ALL
			SELECT id, 'invitation', '\x03'::bytea, now() + interval '1 day', NULL FROM someone
		),
		new_trusted AS (
			INSERT INTO trusted_devices (user_id, token_hash, expires_at)
			SELECT id, '\x01'::bytea, now() - interval '1 day' FROM someone
			UNION ALL
			SELECT id, '\x02'::bytea, now() + interval '80 days' FROM someone
		),
		new_known AS (
			INSERT INTO known_devices (user_id, token_hash, last_seen_at)
			SELECT id, '\x01'::bytea, now() - interval '200 days' FROM someone
			UNION ALL
			SELECT id, '\x02'::bytea, now() FROM someone
		),
		new_attempts AS (
			INSERT INTO login_attempts (created_at, kind, email, success)
			VALUES
				(now() - interval '31 days', 'password', 'raiz@example.test', false),
				(now(), 'password', 'raiz@example.test', true)
		)
		INSERT INTO email_outbox (to_email, subject_enc, body_html_enc, body_text_enc, kind, status, created_at, updated_at)
		VALUES
			('a@example.test', NULL, NULL, NULL, 'invitation', 'sent', now() - interval '40 days', now() - interval '31 days'),
			('b@example.test', NULL, NULL, NULL, 'invitation', 'failed', now() - interval '40 days', now() - interval '31 days'),
			('c@example.test', '\x01', '\x01', '\x01', 'invitation', 'pending', now(), now() - interval '31 days'),
			('d@example.test', NULL, NULL, NULL, 'invitation', 'sent', now(), now()),
			('e@example.test', '\x01', '\x01', '\x01', 'invitation', 'pending', now() - interval '3 days', now() - interval '3 days')`
	if _, err := database.Owner.Pool().Exec(ctx, seed); err != nil {
		t.Fatalf("no se pudieron preparar los datos: %v", err)
	}
	// Envíos del tope diario de invitaciones (migración 0005): uno de hace 8 días, que ya no
	// cuenta, y uno de hoy, que sí.
	const sends = `
		WITH client AS (
			INSERT INTO clients (name)
			VALUES ('Cliente del tope')
			RETURNING id
		)
		INSERT INTO invitation_sends (client_id, sent_at)
		SELECT id, now() - interval '8 days' FROM client
		UNION ALL
		SELECT id, now() FROM client`
	if _, err := database.Owner.Pool().Exec(ctx, sends); err != nil {
		t.Fatalf("no se pudieron preparar los envíos de invitación: %v", err)
	}
	const auditRow = `
		INSERT INTO audit_log (action, created_at)
		VALUES ('auth.login', now() - interval '400 days')`
	if _, err := database.Owner.Pool().Exec(ctx, auditRow); err != nil {
		t.Fatal(err)
	}

	outcome := runCLI(t, ctx, testEnvironment(t, database), "maintenance")
	if outcome.code != exitOK {
		t.Fatalf("el mantenimiento debía salir bien: %+v", outcome)
	}
	for _, line := range []string{
		"sesiones cerradas o vencidas:      3",
		"enlaces usados o vencidos:         2",
		"dispositivos recordados vencidos:  1",
		"navegadores sin uso:               1",
		"intentos de acceso antiguos:       1",
		"envíos de invitación antiguos:     1",
		"correos ya entregados o fallidos:  2",
		"vencieron sin enviarse (quedan como fallidos): 1",
	} {
		if !strings.Contains(outcome.stdout, line) {
			t.Errorf("a la salida le falta %q:\n%s", line, outcome.stdout)
		}
	}

	remaining := map[string]int{
		"sessions":         2,
		"auth_tokens":      1,
		"trusted_devices":  1,
		"known_devices":    1,
		"login_attempts":   1,
		"email_outbox":     3,
		"invitation_sends": 1,
		"audit_log":        1,
	}
	for table, want := range remaining {
		if got := count(t, database, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()); got != want {
			t.Errorf("en %s quedaron %d registros y debían quedar %d", table, got, want)
		}
	}

	// La invitación pendiente de hace tres días venció (su enlace duraba 48 horas): queda como
	// fallida y sin contenido. La de hoy sigue pendiente.
	const expired = `
		SELECT count(*)
		FROM email_outbox
		WHERE to_email = 'e@example.test'
		  AND status = 'failed'
		  AND error = 'Venció sin enviarse.'
		  AND subject_enc IS NULL`
	if count(t, database, expired) != 1 {
		t.Error("la invitación vencida debía quedar como fallida y sin contenido")
	}
	if count(t, database, "SELECT count(*) FROM email_outbox WHERE to_email = 'c@example.test' AND status = 'pending'") != 1 {
		t.Error("la invitación vigente debía seguir pendiente")
	}

	// Una segunda corrida ya no encuentra nada que borrar.
	again := runCLI(t, ctx, testEnvironment(t, database), "maintenance")
	if again.code != exitOK || !strings.Contains(again.stdout, "sesiones cerradas o vencidas:      0") {
		t.Errorf("la segunda corrida no debía borrar nada: %+v", again)
	}
}

// TestMaintenanceRemovesExpiredFiles comprueba que «konto maintenance» borra del disco los
// archivos subidos cuyo delete_after ya pasó, anota deleted_at y deja los vigentes (D-067).
func TestMaintenanceRemovesExpiredFiles(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	ctx := context.Background()
	environment := testEnvironment(t, database)
	store, err := files.NewStore(environment["KONTO_DATA_DIR"], bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	expired, err := store.Save([]byte("%PDF-1.4 vencido"))
	if err != nil {
		t.Fatal(err)
	}
	current, err := store.Save([]byte("%PDF-1.4 vigente"))
	if err != nil {
		t.Fatal(err)
	}
	const seed = `
		WITH client AS (
			INSERT INTO clients (name)
			VALUES ('Cliente con archivos')
			RETURNING id
		),
		space AS (
			INSERT INTO spaces (client_id, name)
			SELECT id, 'Casa' FROM client
			RETURNING id, client_id
		)
		INSERT INTO stored_files (client_id, space_id, kind, path, sha256, size, mime, delete_after)
		SELECT client_id, id, 'statement_pdf', $1, $2, 16, 'application/pdf', now() - interval '1 day' FROM space
		UNION ALL
		SELECT client_id, id, 'statement_pdf', $3, $4, 16, 'application/pdf', now() + interval '29 days' FROM space`
	if _, err := database.Owner.Pool().Exec(ctx, seed, expired.Name, expired.SHA256, current.Name, current.SHA256); err != nil {
		t.Fatalf("no se pudieron preparar los archivos: %v", err)
	}

	outcome := runCLI(t, ctx, environment, "maintenance")
	if outcome.code != exitOK || !strings.Contains(outcome.stdout, "archivos subidos vencidos:         1") {
		t.Fatalf("el mantenimiento debía borrar un archivo: %+v", outcome)
	}
	if _, err := store.Open(expired.Name); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("el archivo vencido debía borrarse del disco: %v", err)
	}
	if _, err := store.Open(current.Name); err != nil {
		t.Errorf("el archivo vigente debía quedarse: %v", err)
	}
	if count(t, database, "SELECT count(*) FROM stored_files WHERE deleted_at IS NOT NULL AND path = $1", expired.Name) != 1 {
		t.Error("el archivo vencido debía quedar anotado como borrado")
	}
	again := runCLI(t, ctx, environment, "maintenance")
	if again.code != exitOK || !strings.Contains(again.stdout, "archivos subidos vencidos:         0") {
		t.Errorf("la segunda corrida no debía borrar nada: %+v", again)
	}
}

// TestMaintenanceRemovesOrphanFiles comprueba el barrido de archivos huérfanos (paso 8 del prompt
// de la etapa 8, D-078): borra los cifrados sin registro vivo y los temporales de más de 24 horas, y
// respeta los registrados, los recientes (una subida en curso) y los nombres que no son de Konto.
func TestMaintenanceRemovesOrphanFiles(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	ctx := context.Background()
	environment := testEnvironment(t, database)
	store, err := files.NewStore(environment["KONTO_DATA_DIR"], bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	save := func(content string) string {
		saved, err := store.Save([]byte(content))
		if err != nil {
			t.Fatal(err)
		}
		return saved.Name
	}
	registered, purged, orphan, recent := save("registrado"), save("ya borrado"), save("huérfano"), save("reciente")
	folder := filepath.Join(environment["KONTO_DATA_DIR"], "uploads")
	temporary := filepath.Join(folder, ".escribiendo-123456")
	foreign := filepath.Join(folder, "notas.txt")
	for _, path := range []string{temporary, foreign} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-25 * time.Hour)
	for _, path := range []string{registered, purged, orphan, ".escribiendo-123456", "notas.txt"} {
		if err := os.Chtimes(filepath.Join(folder, path), old, old); err != nil {
			t.Fatal(err)
		}
	}
	const seed = `
		WITH client AS (
			INSERT INTO clients (name)
			VALUES ('Cliente con huérfanos')
			RETURNING id
		),
		space AS (
			INSERT INTO spaces (client_id, name)
			SELECT id, 'Casa' FROM client
			RETURNING id, client_id
		)
		INSERT INTO stored_files (client_id, space_id, kind, path, sha256, size, mime, deleted_at)
		SELECT client_id, id, 'statement_pdf', $1, repeat('a', 64), 10, 'application/pdf', NULL FROM space
		UNION ALL
		SELECT client_id, id, 'statement_pdf', $2, repeat('b', 64), 10, 'application/pdf', now() FROM space`
	if _, err := database.Owner.Pool().Exec(ctx, seed, registered, purged); err != nil {
		t.Fatalf("no se pudieron preparar los registros: %v", err)
	}

	outcome := runCLI(t, ctx, environment, "maintenance")
	if outcome.code != exitOK ||
		!strings.Contains(outcome.stdout, "archivos sin registro (huérfanos): 2") ||
		!strings.Contains(outcome.stdout, "temporales de escrituras truncas:  1") {
		t.Fatalf("el mantenimiento debía borrar dos huérfanos y un temporal: %+v", outcome)
	}
	for name, kept := range map[string]bool{
		registered: true, recent: true, "notas.txt": true,
		purged: false, orphan: false, ".escribiendo-123456": false,
	} {
		_, err := os.Stat(filepath.Join(folder, name))
		if kept && err != nil {
			t.Errorf("%s debía quedarse: %v", name, err)
		}
		if !kept && !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s debía borrarse: %v", name, err)
		}
	}
	again := runCLI(t, ctx, environment, "maintenance")
	if again.code != exitOK || !strings.Contains(again.stdout, "archivos sin registro (huérfanos): 0") {
		t.Errorf("la segunda corrida no debía borrar nada: %+v", again)
	}
}

// enqueueInvitation deja en la cola una invitación para rosa@example.test, cifrada con la
// misma llave maestra que recibe el worker en testEnvironment.
func enqueueInvitation(t *testing.T, database *testdb.Database) {
	t.Helper()
	message := notify.Invitation(
		notify.Recipient{Email: "rosa@example.test", Name: "Rosa"},
		"http://localhost:8720/invitacion#token=abc",
		48*time.Hour,
		"Familia Robles",
	)
	queue, err := notify.NewQueue(bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	err = database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
		return queue.Enqueue(context.Background(), tx, message)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestWorkerWithoutMailServerKeepsTheQueue comprueba el worker sin servidor de correo (paso 3
// del prompt de la etapa 4, D-048): arranca, lo dice una sola vez en el registro y no toca la
// cola, así que el correo sigue pendiente, sin intentos ni error. Al configurar a dónde
// entregar y reiniciar el worker, el correo sale.
func TestWorkerWithoutMailServerKeepsTheQueue(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	environment := testEnvironment(t, database)
	mailDir := environment["KONTO_MAIL_DIR"]
	delete(environment, "KONTO_MAIL_DIR")
	enqueueInvitation(t, database)

	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan result, 1)
	go func() { finished <- runCLI(t, ctx, environment, "worker") }()
	// Más que el intervalo de revisión de la cola (3 segundos): un worker que entregara ya lo
	// habría intentado.
	time.Sleep(4 * time.Second)
	cancel()
	var outcome result
	select {
	case outcome = <-finished:
	case <-time.After(15 * time.Second):
		t.Fatal("el worker no terminó al recibir la señal")
	}
	if outcome.code != exitOK || !strings.Contains(outcome.stderr, "worker de correo iniciado") {
		t.Fatalf("sin servidor de correo, el worker debía arrancar y terminar sin error: %+v", outcome)
	}
	if got := strings.Count(outcome.stderr, "no hay servidor de correo configurado"); got != 1 {
		t.Errorf("el registro debía decir una vez que no hay servidor de correo, y lo dice %d: %s", got, outcome.stderr)
	}
	const untouched = `
		SELECT count(*)
		FROM email_outbox
		WHERE status = 'pending'
		  AND attempts = 0
		  AND error = ''
		  AND subject_enc IS NOT NULL`
	if count(t, database, untouched) != 1 {
		t.Fatal("sin servidor de correo, el correo debía seguir pendiente, sin intentos ni error")
	}

	// Con la carpeta de desarrollo configurada y el worker reiniciado, el correo sale.
	environment["KONTO_MAIL_DIR"] = mailDir
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	go func() { finished <- runCLI(t, ctx, environment, "worker") }()
	deadline := time.Now().Add(15 * time.Second)
	for count(t, database, "SELECT count(*) FROM email_outbox WHERE status = 'sent'") != 1 {
		if time.Now().After(deadline) {
			t.Fatal("al configurar a dónde entregar, el correo pendiente debía salir")
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	if outcome := <-finished; outcome.code != exitOK || strings.Contains(outcome.stderr, "no hay servidor de correo configurado") {
		t.Errorf("con a dónde entregar, el worker no debía avisar que falta el servidor: %+v", outcome)
	}
}

// TestWorkerCommand comprueba que «konto worker» entrega el correo pendiente en la carpeta de
// desarrollo y termina cuando recibe la señal.
func TestWorkerCommand(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	environment := testEnvironment(t, database)
	enqueueInvitation(t, database)

	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan result, 1)
	go func() { finished <- runCLI(t, ctx, environment, "worker") }()

	delivered := func() bool {
		entries, err := os.ReadDir(environment["KONTO_MAIL_DIR"])
		return err == nil && len(entries) == 2
	}
	deadline := time.Now().Add(15 * time.Second)
	for !delivered() && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	var outcome result
	select {
	case outcome = <-finished:
	case <-time.After(15 * time.Second):
		t.Fatal("el worker no terminó al recibir la señal")
	}
	if !delivered() {
		t.Fatalf("el worker debía escribir el correo en la carpeta de desarrollo: %+v", outcome)
	}
	// En la carpeta de desarrollo el correo queda en claro, con su enlace: de ahí se copia.
	written, err := filepath.Glob(filepath.Join(environment["KONTO_MAIL_DIR"], "*.txt"))
	if err != nil || len(written) != 1 {
		t.Fatalf("se esperaba un archivo de texto con el correo: %v (error: %v)", written, err)
	}
	text, err := os.ReadFile(written[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "http://localhost:8720/invitacion#token=abc") || !strings.Contains(string(text), "Para: rosa@example.test") {
		t.Errorf("el correo de desarrollo debía traer el destinatario y el enlace en claro:\n%s", text)
	}
	if outcome.code != exitOK || !strings.Contains(outcome.stderr, "worker de correo iniciado") {
		t.Errorf("el worker debía arrancar y terminar sin error: %+v", outcome)
	}
	const sent = `
		SELECT count(*)
		FROM email_outbox
		WHERE status = 'sent'
		  AND subject_enc IS NULL
		  AND body_html_enc IS NULL
		  AND body_text_enc IS NULL`
	if count(t, database, sent) != 1 {
		t.Error("el correo debía quedar como enviado, sin asunto ni cuerpo")
	}
}

// TestServicesRefuseTheOwnerRole comprueba que un servicio no arranca si se le configura la
// conexión del rol dueño: ese rol se salta la seguridad por fila.
func TestServicesRefuseTheOwnerRole(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	environment := testEnvironment(t, database)
	environment["KONTO_DATABASE_URL"] = database.OwnerURL

	outcome := runCLI(t, context.Background(), environment, "worker")
	if outcome.code != exitError || strings.Contains(outcome.stderr, "worker de correo iniciado") {
		t.Errorf("el worker no debía arrancar con el rol dueño: %+v", outcome)
	}
	// El mensaje de error nunca repite la cadena de conexión (trae la contraseña).
	if strings.Contains(outcome.stderr, database.OwnerURL) {
		t.Error("el error no debe mostrar la cadena de conexión")
	}

	outcome = runCLI(t, context.Background(), environment, "api")
	if outcome.code != exitError || strings.Contains(outcome.stderr, "API iniciada") {
		t.Errorf("la API no debía arrancar con el rol dueño: %+v", outcome)
	}
	if strings.Contains(outcome.stderr, database.OwnerURL) {
		t.Error("el error no debe mostrar la cadena de conexión")
	}

	// Sin la llave maestra el worker no podría descifrar la cola: no arranca.
	withoutKey := testEnvironment(t, database)
	delete(withoutKey, "KONTO_DATA_KEY")
	outcome = runCLI(t, context.Background(), withoutKey, "worker")
	if outcome.code != exitError || !strings.Contains(outcome.stderr, "KONTO_DATA_KEY") || strings.Contains(outcome.stderr, "worker de correo iniciado") {
		t.Errorf("sin la llave maestra, el worker debía explicarlo y no arrancar: %+v", outcome)
	}
}

// freeAddress devuelve una dirección de esta máquina con un puerto libre. KONTO_LISTEN no
// acepta el puerto 0, así que la prueba elige uno antes de arrancar el servidor.
func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("no se pudo reservar un puerto: %v", err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("no se pudo liberar el puerto: %v", err)
	}
	return address
}

// fetch hace una petición HTTP y devuelve el estado, los encabezados y el cuerpo.
func fetch(t *testing.T, method string, target string, headers map[string]string, body string) (int, http.Header, string) {
	t.Helper()
	request, err := http.NewRequest(method, target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	answer, err := client.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	defer answer.Body.Close()
	content, err := io.ReadAll(answer.Body)
	if err != nil {
		t.Fatal(err)
	}
	return answer.StatusCode, answer.Header, string(content)
}

// TestAPICommand comprueba que «konto api» arranca el servidor completo (API, frontend y
// encabezados de seguridad) y termina en orden al recibir la señal.
func TestAPICommand(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	environment := testEnvironment(t, database)
	address := freeAddress(t)
	base := "http://" + address
	environment["KONTO_LISTEN"] = address
	environment["KONTO_PUBLIC_URL"] = base

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan result, 1)
	go func() { finished <- runCLI(t, ctx, environment, "api") }()

	// Espera a que el servidor responda.
	ready := false
	deadline := time.Now().Add(15 * time.Second)
	for !ready && time.Now().Before(deadline) {
		answer, err := http.Get(base + "/api/v1/health")
		if err == nil {
			ready = answer.StatusCode == http.StatusOK
			answer.Body.Close()
		}
		if !ready {
			select {
			case early := <-finished:
				t.Fatalf("la API terminó antes de responder: %+v", early)
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	if !ready {
		t.Fatal("la API no respondió a tiempo")
	}

	status, headers, body := fetch(t, http.MethodGet, base+"/api/v1/auth/session", nil, "")
	var state struct {
		Authenticated bool `json:"authenticated"`
	}
	if err := json.Unmarshal([]byte(body), &state); err != nil || status != http.StatusOK || state.Authenticated {
		t.Errorf("el estado de sesión de un visitante debía ser anónimo: %d %s", status, body)
	}
	if headers.Get("Content-Security-Policy") == "" || headers.Get("X-Content-Type-Options") != "nosniff" || headers.Get("Cache-Control") != "no-store" {
		t.Errorf("faltan encabezados de seguridad en la API: %v", headers)
	}
	if headers.Get("Strict-Transport-Security") != "" {
		t.Errorf("en desarrollo no se manda Strict-Transport-Security")
	}

	// Una petición que modifica datos sin venir de Konto se rechaza antes de llegar al acceso.
	status, _, body = fetch(t, http.MethodPost, base+"/api/v1/auth/login",
		map[string]string{"Content-Type": "application/json", "Origin": "https://malo.example.test"},
		`{"email":"nadie@example.test","password":"x"}`)
	if status != http.StatusForbidden || !strings.Contains(body, "origin_not_allowed") {
		t.Errorf("una petición de otro origen debía rechazarse: %d %s", status, body)
	}
	status, _, body = fetch(t, http.MethodPost, base+"/api/v1/auth/login",
		map[string]string{"Content-Type": "application/json", "Origin": base},
		`{"email":"nadie@example.test","password":"no-importa-cual"}`)
	if status != http.StatusUnauthorized || !strings.Contains(body, "invalid_credentials") {
		t.Errorf("el acceso con un correo desconocido debía rechazarse con 401: %d %s", status, body)
	}

	// El frontend: la aplicación si el binario la trae, o la página de «frontend no compilado».
	status, headers, body = fetch(t, http.MethodGet, base+"/admin/clientes", nil, "")
	if _, compiled := web.Dist(); compiled {
		if status != http.StatusOK || !strings.Contains(body, "<div id=\"root\">") {
			t.Errorf("una ruta de la aplicación debía recibir index.html: %d %s", status, body)
		}
	} else {
		if status != http.StatusServiceUnavailable || !strings.Contains(body, "El frontend no está compilado") {
			t.Errorf("sin frontend debía mostrarse la página provisional: %d %s", status, body)
		}
	}
	if !strings.HasPrefix(headers.Get("Content-Type"), "text/html") || headers.Get("Content-Security-Policy") == "" || headers.Get("X-Frame-Options") != "DENY" {
		t.Errorf("la página del frontend debe llevar su tipo y los encabezados de seguridad: %v", headers)
	}
	status, headers, body = fetch(t, http.MethodGet, base+"/api/v1/no-existe", nil, "")
	if status != http.StatusNotFound || !strings.Contains(body, "not_found") || !strings.HasPrefix(headers.Get("Content-Type"), "application/json") {
		t.Errorf("una ruta desconocida de la API responde un error en JSON: %d %s", status, body)
	}

	// Un segundo servidor en la misma dirección no puede arrancar y lo explica.
	second := runCLI(t, context.Background(), environment, "api")
	if second.code != exitError || !strings.Contains(second.stderr, "no se pudo abrir la dirección") {
		t.Errorf("con el puerto ocupado la API debía explicar el error: %+v", second)
	}

	cancel()
	var outcome result
	select {
	case outcome = <-finished:
	case <-time.After(30 * time.Second):
		t.Fatal("la API no terminó al recibir la señal")
	}
	if outcome.code != exitOK || !strings.Contains(outcome.stderr, "API iniciada") || !strings.Contains(outcome.stderr, "API detenida") {
		t.Errorf("la API debía arrancar y terminar sin error: %+v", outcome)
	}
	// El registro del servidor no trae la contraseña enviada ni la cadena de conexión.
	if strings.Contains(outcome.stderr, "no-importa-cual") || strings.Contains(outcome.stderr, database.AppURL) {
		t.Errorf("el registro de la API no debe traer secretos: %s", outcome.stderr)
	}
}

// TestAPICommandNeedsItsConfiguration comprueba que «konto api» no arranca si le falta algo.
func TestAPICommandNeedsItsConfiguration(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	for _, name := range []string{"KONTO_PUBLIC_URL", "KONTO_DATA_KEY", "KONTO_DATA_DIR", "KONTO_DATABASE_URL"} {
		environment := testEnvironment(t, database)
		delete(environment, name)
		outcome := runCLI(t, context.Background(), environment, "api")
		if outcome.code != exitError || !strings.Contains(outcome.stderr, name) || strings.Contains(outcome.stderr, "API iniciada") {
			t.Errorf("sin %s la API debía explicar qué falta y no arrancar: %+v", name, outcome)
		}
	}
}

// TestSendTestEmail comprueba «konto admin send-test-email» (paso 5 del prompt de la etapa 4):
// sin servidor de correo explica qué falta; con el servidor SMTP de prueba local manda el
// correo directo, sin pasar por la cola; y si el servidor no responde, lo dice.
func TestSendTestEmail(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	environment := testEnvironment(t, database)
	delete(environment, "KONTO_MAIL_DIR")

	outcome := runCLI(t, context.Background(), environment, "admin", "send-test-email", "--to", "ana@example.test")
	if outcome.code != exitError || !strings.Contains(outcome.stderr, "KONTO_SMTP_HOST") || !strings.Contains(outcome.stderr, "KONTO_SMTP_FROM") {
		t.Errorf("sin servidor de correo debía explicar qué variables faltan: %+v", outcome)
	}
	if outcome := runCLI(t, context.Background(), environment, "admin", "send-test-email", "--to", "no-es-correo"); outcome.code != exitUsage {
		t.Errorf("un correo inválido es un error de uso: %+v", outcome)
	}

	server := notifytest.StartSMTP(t)
	environment["KONTO_SMTP_HOST"] = "127.0.0.1"
	environment["KONTO_SMTP_PORT"] = strconv.Itoa(server.Port())
	environment["KONTO_SMTP_FROM"] = "Konto <avisos@konto.example.test>"
	outcome = runCLI(t, context.Background(), environment, "admin", "send-test-email", "--to", "ana@example.test")
	if outcome.code != exitOK || !strings.Contains(outcome.stdout, "Correo de prueba enviado a ana@example.test") {
		t.Fatalf("el correo de prueba debía salir: %+v", outcome)
	}
	deliveries := server.WaitFor(1, 5*time.Second)
	if len(deliveries) != 1 || deliveries[0].To[0] != "ana@example.test" || deliveries[0].From != "avisos@konto.example.test" {
		t.Fatalf("el servidor debía recibir un correo para ana@example.test: %+v", deliveries)
	}
	if !strings.Contains(deliveries[0].Data, "Correo de prueba de Konto (dev)") {
		t.Errorf("el correo recibido no es el de prueba:\n%s", deliveries[0].Data)
	}
	if count(t, database, "SELECT count(*) FROM email_outbox") != 0 {
		t.Error("el correo de prueba no pasa por la cola")
	}

	// Un servidor que no responde: el error lo dice, con el servidor que se intentó.
	closed := notifytest.StartSMTP(t)
	port := closed.Port()
	closed.Close()
	environment["KONTO_SMTP_PORT"] = strconv.Itoa(port)
	outcome = runCLI(t, context.Background(), environment, "admin", "send-test-email", "--to", "ana@example.test")
	if outcome.code != exitError || !strings.Contains(outcome.stderr, "no se pudo enviar el correo de prueba por 127.0.0.1:"+strconv.Itoa(port)) {
		t.Errorf("con el servidor caído debía explicar que no se pudo enviar: %+v", outcome)
	}
}

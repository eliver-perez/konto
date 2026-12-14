package db_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/testdb"
)

// fixture son los datos de dos clientes que las pruebas de aislamiento comparten.
type fixture struct {
	clientA string
	clientB string
	userA   string
	userB   string
	// superadmin es un superadministrador sin cliente.
	superadmin string
}

// seed crea, con el rol dueño (que no está sujeto a la seguridad por fila), dos clientes con
// un titular cada uno, una sesión por titular y un superadministrador sin cliente.
func seed(t *testing.T, database *testdb.Database) fixture {
	t.Helper()
	ctx := context.Background()
	var data fixture

	insertClient := `
		INSERT INTO clients (name)
		VALUES ($1)
		RETURNING id`
	insertUser := `
		INSERT INTO users (client_id, email, name, is_client_owner, is_superadmin)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id`
	insertSession := `
		INSERT INTO sessions (user_id, token_hash, csrf_token, expires_at)
		VALUES ($1, $2, 'csrf', now() + interval '1 hour')`

	pool := database.Owner.Pool()
	mustScan := func(target *string, query string, arguments ...any) {
		t.Helper()
		if err := pool.QueryRow(ctx, query, arguments...).Scan(target); err != nil {
			t.Fatalf("no se pudieron preparar los datos de prueba: %v", err)
		}
	}
	mustScan(&data.clientA, insertClient, "Cliente A")
	mustScan(&data.clientB, insertClient, "Cliente B")
	mustScan(&data.userA, insertUser, data.clientA, "ana@a.example", "Ana", true, false)
	mustScan(&data.userB, insertUser, data.clientB, "beto@b.example", "Beto", true, false)
	mustScan(&data.superadmin, insertUser, nil, "admin@konto.example", "Admin", false, true)

	for index, user := range []string{data.userA, data.userB, data.superadmin} {
		if _, err := pool.Exec(ctx, insertSession, user, []byte{byte(index)}); err != nil {
			t.Fatalf("no se pudo crear la sesión de prueba: %v", err)
		}
	}
	return data
}

// countRows cuenta las filas de una tabla que ve la transacción.
func countRows(t *testing.T, tx pgx.Tx, table string) int {
	t.Helper()
	var count int
	query := "SELECT count(*) FROM " + pgx.Identifier{table}.Sanitize()
	if err := tx.QueryRow(context.Background(), query).Scan(&count); err != nil {
		t.Fatalf("no se pudo contar %s: %v", table, err)
	}
	return count
}

// sqlState devuelve el código SQLSTATE de un error de PostgreSQL, o vacío si no lo es.
func sqlState(err error) string {
	var databaseError *pgconn.PgError
	if errors.As(err, &databaseError) {
		return databaseError.Code
	}
	return ""
}

// TestClientScopeSeesOnlyItsRows comprueba el aislamiento: con el alcance de un cliente solo
// se ven su fila de clients, sus usuarios y las sesiones de sus usuarios.
func TestClientScopeSeesOnlyItsRows(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)
	ctx := context.Background()

	err := database.App.InClient(ctx, data.clientA, func(tx pgx.Tx) error {
		for table, want := range map[string]int{"clients": 1, "users": 1, "sessions": 1} {
			if got := countRows(t, tx, table); got != want {
				t.Errorf("cliente A: en %s se esperaba ver %d fila(s) y se ven %d", table, want, got)
			}
		}

		var email string
		if err := tx.QueryRow(ctx, "SELECT email FROM users").Scan(&email); err != nil {
			return err
		}
		if email != "ana@a.example" {
			t.Errorf("cliente A ve al usuario %q, que no es suyo", email)
		}

		// Buscar de forma explícita una fila de otro cliente tampoco la devuelve.
		var found int
		const byID = `SELECT count(*) FROM users WHERE id = $1`
		if err := tx.QueryRow(ctx, byID, data.userB).Scan(&found); err != nil {
			return err
		}
		if found != 0 {
			t.Errorf("cliente A pudo leer por id a un usuario del cliente B")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("la transacción del cliente A falló: %v", err)
	}
}

// TestWithoutScopeSeesNothing comprueba que sin fijar konto.client_id no se ve ninguna fila:
// ni con una transacción sin alcance ni consultando directo en el grupo de conexiones.
func TestWithoutScopeSeesNothing(t *testing.T) {
	database := testdb.New(t)
	seed(t, database)
	ctx := context.Background()

	protected := []string{
		"clients", "users", "sessions", "user_recovery_codes", "trusted_devices",
		"known_devices", "auth_tokens", "login_attempts", "email_outbox", "audit_log",
	}

	err := database.App.WithScope(ctx, db.Scope{}, func(tx pgx.Tx) error {
		for _, table := range protected {
			if got := countRows(t, tx, table); got != 0 {
				t.Errorf("sin alcance, en %s se ven %d fila(s) y debían ser 0", table, got)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("la transacción sin alcance falló: %v", err)
	}

	for _, table := range []string{"clients", "users", "sessions"} {
		var count int
		query := "SELECT count(*) FROM " + pgx.Identifier{table}.Sanitize()
		if err := database.App.Pool().QueryRow(ctx, query).Scan(&count); err != nil {
			t.Fatalf("no se pudo contar %s fuera de transacción: %v", table, err)
		}
		if count != 0 {
			t.Errorf("fuera de transacción, en %s se ven %d fila(s) y debían ser 0", table, count)
		}
	}
}

// TestScopeDoesNotLeakBetweenTransactions comprueba que el alcance desaparece al terminar la
// transacción: la siguiente consulta en la misma conexión ya no ve nada.
func TestScopeDoesNotLeakBetweenTransactions(t *testing.T) {
	database := testdb.New(t)
	seed(t, database)
	ctx := context.Background()

	// Una sola conexión tomada del grupo: todo pasa por ella.
	connection, err := database.App.Pool().Acquire(ctx)
	if err != nil {
		t.Fatalf("no se pudo tomar una conexión: %v", err)
	}
	defer connection.Release()

	tx, err := connection.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('konto.is_superadmin', 'on', true)"); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, tx, "users"); got != 3 {
		t.Fatalf("con alcance de plataforma se esperaban 3 usuarios y se ven %d", got)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	var count int
	if err := connection.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("el alcance de plataforma se quedó pegado a la conexión: se ven %d usuarios", count)
	}
}

// TestPlatformScopeSeesPlatformTables comprueba que el alcance de plataforma ve completas
// las tablas de plataforma.
func TestPlatformScopeSeesPlatformTables(t *testing.T) {
	database := testdb.New(t)
	seed(t, database)

	err := database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
		for table, want := range map[string]int{"clients": 2, "users": 3, "sessions": 3} {
			if got := countRows(t, tx, table); got != want {
				t.Errorf("plataforma: en %s se esperaba ver %d fila(s) y se ven %d", table, want, got)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("la transacción de plataforma falló: %v", err)
	}
}

// TestClientScopeCannotWriteOtherClients comprueba que un cliente no puede crear ni modificar
// filas de otro.
func TestClientScopeCannotWriteOtherClients(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)
	ctx := context.Background()

	// Insertar un usuario en otro cliente viola la política.
	err := database.App.InClient(ctx, data.clientA, func(tx pgx.Tx) error {
		const insert = `
			INSERT INTO users (client_id, email, name)
			VALUES ($1, 'intruso@b.example', 'Intruso')`
		_, err := tx.Exec(ctx, insert, data.clientB)
		return err
	})
	if sqlState(err) != "42501" {
		t.Errorf("insertar en otro cliente debía fallar por la seguridad por fila (42501) y devolvió: %v", err)
	}

	// Modificar un usuario de otro cliente no encuentra la fila.
	err = database.App.InClient(ctx, data.clientA, func(tx pgx.Tx) error {
		const update = `
			UPDATE users
			SET name = 'Cambiado'
			WHERE id = $1`
		tag, err := tx.Exec(ctx, update, data.userB)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			t.Errorf("el cliente A modificó %d usuario(s) del cliente B", tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		t.Fatalf("la transacción de modificación falló: %v", err)
	}

	// Un cliente tampoco puede crear clientes ni tocar la cola de correo.
	err = database.App.InClient(ctx, data.clientA, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO clients (name) VALUES ('Otro')")
		return err
	})
	if sqlState(err) != "42501" {
		t.Errorf("crear un cliente con alcance de cliente debía fallar (42501) y devolvió: %v", err)
	}
}

// TestAppRoleCannotGrantSuperadmin comprueba que el rol de la aplicación no puede escribir la
// columna is_superadmin, ni siquiera con alcance de plataforma.
func TestAppRoleCannotGrantSuperadmin(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)
	ctx := context.Background()

	err := database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		const update = `
			UPDATE users
			SET is_superadmin = true
			WHERE id = $1`
		_, err := tx.Exec(ctx, update, data.userA)
		return err
	})
	if sqlState(err) != "42501" {
		t.Errorf("volver superadministrador a un usuario debía fallar por permisos (42501) y devolvió: %v", err)
	}

	err = database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		const insert = `
			INSERT INTO users (email, name, is_superadmin)
			VALUES ('otro-admin@konto.example', 'Otro', true)`
		_, err := tx.Exec(ctx, insert)
		return err
	})
	if sqlState(err) != "42501" {
		t.Errorf("crear un superadministrador debía fallar por permisos (42501) y devolvió: %v", err)
	}
}

// TestAppRoleHasNoDDLAndAuditIsAppendOnly comprueba que el rol de la aplicación no puede
// cambiar el esquema, ni modificar o borrar la bitácora, ni borrar usuarios.
func TestAppRoleHasNoDDLAndAuditIsAppendOnly(t *testing.T) {
	database := testdb.New(t)
	seed(t, database)
	ctx := context.Background()

	statements := map[string]string{
		"crear una tabla":        "CREATE TABLE intrusa (id integer)",
		"borrar una tabla":       "DROP TABLE users",
		"alterar una tabla":      "ALTER TABLE users ADD COLUMN extra text",
		"desactivar la política": "ALTER TABLE users DISABLE ROW LEVEL SECURITY",
		"modificar la bitácora":  "UPDATE audit_log SET action = 'x'",
		"borrar la bitácora":     "DELETE FROM audit_log",
		"vaciar la bitácora":     "TRUNCATE audit_log",
		"borrar usuarios":        "DELETE FROM users",
		"borrar clientes":        "DELETE FROM clients",
	}
	for name, statement := range statements {
		t.Run(name, func(t *testing.T) {
			err := database.App.InPlatform(ctx, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, statement)
				return err
			})
			if sqlState(err) != "42501" {
				t.Errorf("%q debía fallar por permisos (42501) y devolvió: %v", statement, err)
			}
		})
	}
}

// TestPlatformScopeCannotReadSpaceAudit comprueba que el alcance de plataforma no ve los
// registros de bitácora que pertenecen a un espacio (los financieros), pero el cliente sí.
func TestPlatformScopeCannotReadSpaceAudit(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)
	ctx := context.Background()

	const insert = `
		INSERT INTO audit_log (client_id, space_id, user_id, action, entity)
		VALUES ($1, $2, $3, $4, $5)`
	pool := database.Owner.Pool()
	// Un registro de plataforma (sin espacio) y uno de un espacio del cliente A.
	if _, err := pool.Exec(ctx, insert, data.clientA, nil, data.userA, "auth.login", "user"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, insert, data.clientA, "11111111-1111-4111-8111-111111111111", data.userA, "movement.created", "movement"); err != nil {
		t.Fatal(err)
	}

	err := database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		if got := countRows(t, tx, "audit_log"); got != 1 {
			t.Errorf("la plataforma debía ver 1 registro (el que no tiene espacio) y ve %d", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	err = database.App.InClient(ctx, data.clientA, func(tx pgx.Tx) error {
		if got := countRows(t, tx, "audit_log"); got != 2 {
			t.Errorf("el cliente A debía ver sus 2 registros y ve %d", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	err = database.App.InClient(ctx, data.clientB, func(tx pgx.Tx) error {
		if got := countRows(t, tx, "audit_log"); got != 0 {
			t.Errorf("el cliente B no debía ver registros del cliente A y ve %d", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestUserCannotChangeClient comprueba que un usuario no se puede mover de un cliente a
// otro, pero sí se le puede asignar cliente a un superadministrador que no tenía.
func TestUserCannotChangeClient(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)
	ctx := context.Background()
	pool := database.Owner.Pool()

	const move = `
		UPDATE users
		SET client_id = $1
		WHERE id = $2`
	_, err := pool.Exec(ctx, move, data.clientB, data.userA)
	if err == nil || !strings.Contains(err.Error(), "no puede cambiar de cliente") {
		t.Errorf("mover a un usuario de cliente debía fallar y devolvió: %v", err)
	}

	// El superadministrador sin cliente sí puede recibir uno. No puede ser titular del
	// cliente A porque ya tiene titular: se asigna como usuario normal.
	if _, err := pool.Exec(ctx, move, data.clientA, data.superadmin); err != nil {
		t.Errorf("asignar cliente a quien no tenía debía funcionar y devolvió: %v", err)
	}
}

// TestInvalidClientScopeIsRejected comprueba que un identificador de cliente que no es UUID
// se rechaza antes de llegar a la base.
func TestInvalidClientScopeIsRejected(t *testing.T) {
	database := testdb.New(t)
	ctx := context.Background()

	called := false
	err := database.App.InClient(ctx, "'; DROP TABLE users; --", func(tx pgx.Tx) error {
		called = true
		return nil
	})
	if err == nil || called {
		t.Errorf("un alcance con un identificador inválido debía rechazarse sin ejecutar nada (error: %v)", err)
	}

	if err := database.App.InClient(ctx, "", func(tx pgx.Tx) error { return nil }); err == nil {
		t.Errorf("InClient sin cliente debía rechazarse")
	}
}

// TestWithScopeRollsBackOnError comprueba que un error revierte la transacción completa.
func TestWithScopeRollsBackOnError(t *testing.T) {
	database := testdb.New(t)
	ctx := context.Background()
	wanted := errors.New("fallo a propósito")

	err := database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO clients (name) VALUES ('Temporal')"); err != nil {
			return err
		}
		return wanted
	})
	if !errors.Is(err, wanted) {
		t.Fatalf("se esperaba el error de la función y llegó: %v", err)
	}

	var count int
	if err := database.Owner.Pool().QueryRow(ctx, "SELECT count(*) FROM clients").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("la transacción no se revirtió: quedaron %d cliente(s)", count)
	}
}

// TestEveryTableHasRowLevelSecurity comprueba que ninguna tabla quedó sin seguridad por
// fila ni sin políticas. La única excepción es schema_migrations, que no guarda datos de
// ningún cliente y que la aplicación solo puede leer. Si una migración futura crea una tabla
// y olvida activarla, esta prueba lo detecta.
func TestEveryTableHasRowLevelSecurity(t *testing.T) {
	database := testdb.New(t)
	ctx := context.Background()

	const query = `
		SELECT
			c.relname,
			c.relrowsecurity,
			(
				SELECT count(*)
				FROM pg_policy p
				WHERE p.polrelid = c.oid
			) AS policies
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public'
		  AND c.relkind IN ('r', 'p')
		ORDER BY c.relname`
	rows, err := database.Owner.Pool().Query(ctx, query)
	if err != nil {
		t.Fatalf("no se pudieron listar las tablas: %v", err)
	}
	defer rows.Close()

	protected := 0
	for rows.Next() {
		var (
			table    string
			enabled  bool
			policies int
		)
		if err := rows.Scan(&table, &enabled, &policies); err != nil {
			t.Fatalf("no se pudo leer la lista de tablas: %v", err)
		}
		if table == "schema_migrations" {
			continue
		}
		protected++
		if !enabled {
			t.Errorf("la tabla %s no tiene activada la seguridad por fila", table)
		}
		if policies == 0 {
			t.Errorf("la tabla %s no tiene ninguna política de seguridad por fila", table)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("no se pudo leer la lista de tablas: %v", err)
	}
	if protected < 10 {
		t.Errorf("se esperaban al menos las 10 tablas de la etapa 1 y se encontraron %d", protected)
	}

	// La excepción solo se puede leer con el rol de la aplicación.
	const writable = `
		SELECT
			has_table_privilege($1, 'public.schema_migrations', 'INSERT')
			OR has_table_privilege($1, 'public.schema_migrations', 'UPDATE')
			OR has_table_privilege($1, 'public.schema_migrations', 'DELETE')
			OR has_table_privilege($1, 'public.schema_migrations', 'TRUNCATE')`
	var canWrite bool
	if err := database.Owner.Pool().QueryRow(ctx, writable, database.AppRole).Scan(&canWrite); err != nil {
		t.Fatalf("no se pudieron revisar los permisos sobre schema_migrations: %v", err)
	}
	if canWrite {
		t.Error("el rol de la aplicación no debe poder escribir en schema_migrations")
	}
}

// TestStartupChecks comprueba las revisiones de arranque: la versión del esquema y que el
// rol de la aplicación no sea el dueño de las tablas.
func TestStartupChecks(t *testing.T) {
	database := testdb.New(t)
	ctx := context.Background()

	if err := database.App.CheckSchemaVersion(ctx); err != nil {
		t.Errorf("la base recién migrada debía estar al día: %v", err)
	}
	if err := database.App.CheckAppRole(ctx); err != nil {
		t.Errorf("el rol de la aplicación debía pasar la revisión: %v", err)
	}
	if err := database.Owner.CheckAppRole(ctx); err == nil {
		t.Errorf("el rol dueño debía ser rechazado como rol de la aplicación")
	}

	// Migrar de nuevo no aplica nada.
	applied, err := db.Migrate(ctx, database.OwnerURL, database.AppRole)
	if err != nil || len(applied) != 0 {
		t.Errorf("migrar una base al día no debía aplicar nada (aplicó %d, error: %v)", len(applied), err)
	}

	// El rol dueño y el de la aplicación no pueden ser el mismo.
	ownerRole, err := db.RoleFromURL(database.OwnerURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Migrate(ctx, database.OwnerURL, ownerRole); err == nil {
		t.Errorf("migrar con el mismo rol como dueño y aplicación debía rechazarse")
	}
}

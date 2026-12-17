package db_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/testdb"
)

// Pruebas de las tablas de la importación de estados de cuenta (migración 0010, D-066): perfiles
// globales que solo cambia el panel, un mismo PDF una sola vez por espacio, quién ve y quién
// captura cada cosa, la cola del worker y la unión de una línea con un movimiento que ya existía.

// fakeSHA es un SHA-256 sintético en hexadecimal, distinto para cada letra.
func fakeSHA(letter string) string {
	return strings.Repeat(letter, 64)
}

// insertImport crea con el rol dueño un archivo y su importación en «Casa», con la tarjeta de
// seedLedger, subida por Ana. Devuelve el identificador de la importación.
func insertImport(t *testing.T, database *testdb.Database, data ledgerFixture, sha string, status string) string {
	t.Helper()
	const insertFile = `
		INSERT INTO stored_files (
			client_id,
			space_id,
			kind,
			path,
			sha256,
			size,
			mime,
			created_by
		)
		VALUES ($1, $2, 'statement_pdf', md5(random()::text) || '.bin', $3, 1024, 'application/pdf', $4)
		RETURNING id::text`
	file := ownerValue[string](t, database, insertFile, data.clientA, data.home, sha, data.ownerA)
	const insert = `
		INSERT INTO statement_imports (
			client_id,
			space_id,
			account_id,
			file_id,
			file_sha256,
			status,
			created_by
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id::text`
	return ownerValue[string](t, database, insert, data.clientA, data.home, data.card, file, sha, status, data.ownerA)
}

// TestStatementProfilesBelongToThePanel comprueba que el perfil genérico viene publicado, que un
// usuario con cliente lee los perfiles pero no los cambia, y que con alcance de plataforma se crean
// y se publican; una versión publicada no se cambia.
func TestStatementProfilesBelongToThePanel(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	ctx := context.Background()

	generic := ownerValue[int](t, database, `
		SELECT published_version
		FROM statement_profiles
		WHERE is_generic`)
	if generic != 1 {
		t.Fatalf("el perfil genérico debía venir publicado en su versión 1 y está en %d", generic)
	}
	err := asUser(database, data.clientA, data.memberA, func(tx pgx.Tx) error {
		if count := countRows(t, tx, "statement_profile_versions"); count != 1 {
			t.Errorf("el usuario debía ver la versión del genérico y ve %d", count)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	bank := ownerValue[string](t, database, `SELECT id::text FROM banks ORDER BY name LIMIT 1`)
	if _, err := run(database, data.clientA, data.ownerA, `
		INSERT INTO statement_profiles (bank_id, name, kind)
		VALUES ($1, 'Tarjeta', 'credit_card')`, bank); db.ErrorCode(err) != "42501" {
		t.Errorf("un titular no debía crear perfiles: %v", err)
	}
	if affected, err := run(database, data.clientA, data.ownerA, `UPDATE statement_profiles SET notes = 'x'`); err != nil || affected != 0 {
		t.Errorf("un titular no debía cambiar perfiles: %d %v", affected, err)
	}

	// Con alcance de plataforma: alta, versión 1 y publicación, en una transacción.
	var profile string
	err = database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		const insert = `
			INSERT INTO statement_profiles (bank_id, name, kind, draft_rules)
			VALUES ($1, 'Tarjeta clásica', 'credit_card', '{"detect": ["BANCO"]}')
			RETURNING id::text`
		if err := tx.QueryRow(ctx, insert, bank).Scan(&profile); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO statement_profile_versions (profile_id, version, rules)
			VALUES ($1, 1, '{"detect": ["BANCO"]}')`, profile); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE statement_profiles SET published_version = 1 WHERE id = $1`, profile)
		return err
	})
	if err != nil {
		t.Fatalf("el panel debía crear y publicar el perfil: %v", err)
	}
	// Publicar una versión que no existe se rechaza al confirmar.
	err = database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE statement_profiles SET published_version = 2 WHERE id = $1`, profile)
		return err
	})
	if db.ErrorCode(err) != "23503" {
		t.Errorf("publicar una versión inexistente debía rechazarse: %v", err)
	}
	err = database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE statement_profile_versions SET rules = '{}' WHERE profile_id = $1`, profile)
		return err
	})
	if db.ErrorCode(err) != "42501" {
		t.Errorf("una versión publicada no debía poder cambiarse: %v", err)
	}
}

// TestStatementImportsAreSpaceData comprueba que una importación la ven solo los miembros de su
// espacio, que el Lector no la cambia, que el mismo PDF no puede estar vivo dos veces en el espacio
// y que, descartado, se puede volver a subir.
func TestStatementImportsAreSpaceData(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)

	first := insertImport(t, database, data, fakeSHA("a"), "review")
	if got := visibleSpaces(t, database, data.clientB, data.ownerB, "statement_imports"); len(got) != 0 {
		t.Errorf("el cliente B no debía ver importaciones del A: %v", got)
	}
	if got := visibleSpaces(t, database, data.clientA, data.carla, "statement_imports"); len(got) != 0 {
		t.Errorf("Carla, sin rol en «Casa», no debía ver su importación: %v", got)
	}
	if got := visibleSpaces(t, database, data.clientA, data.memberA, "statement_imports"); len(got) != 1 {
		t.Errorf("Luis, Editor de «Casa», debía ver la importación: %v", got)
	}

	// El mismo archivo, vivo, se rechaza; descartado el primero, entra.
	const insertFile = `
		INSERT INTO stored_files (client_id, space_id, kind, path, sha256, size, mime)
		VALUES ($1, $2, 'statement_pdf', md5(random()::text) || '.bin', $3, 10, 'application/pdf')
		RETURNING id::text`
	file := ownerValue[string](t, database, insertFile, data.clientA, data.home, fakeSHA("a"))
	const again = `
		INSERT INTO statement_imports (client_id, space_id, account_id, file_id, file_sha256)
		VALUES ($1, $2, $3, $4, $5)`
	_, err := run(database, data.clientA, data.memberA, again, data.clientA, data.home, data.card, file, fakeSHA("a"))
	if !db.IsUniqueViolation(err, "statement_imports_one_live_file") {
		t.Errorf("el mismo PDF vivo dos veces en el espacio debía rechazarse: %v", err)
	}
	if err := ownerTry(database, `UPDATE statement_imports SET status = 'discarded' WHERE id = $1`, first); err != nil {
		t.Fatal(err)
	}
	if _, err := run(database, data.clientA, data.memberA, again, data.clientA, data.home, data.card, file, fakeSHA("a")); err != nil {
		t.Errorf("descartado el primero, el mismo PDF debía poder subirse otra vez: %v", err)
	}
	// El Lector (Luis en «Negocio») no captura importaciones.
	const businessCash = `SELECT id::text FROM accounts WHERE space_id = $1 AND kind = 'cash'`
	cash := spaceValue(t, database, businessCash, data.business)
	businessFile := ownerValue[string](t, database, insertFile, data.clientA, data.business, fakeSHA("b"))
	_, err = run(database, data.clientA, data.memberA, again, data.clientA, data.business, cash, businessFile, fakeSHA("b"))
	if db.ErrorCode(err) != "42501" {
		t.Errorf("el Lector no debía poder subir un estado de cuenta: %v", err)
	}
}

// TestStatementImportQueue comprueba la cola: solo el alcance de plataforma aparta importaciones,
// cada una una sola vez y en orden, con quién la subió; terminarla con error la deja fallida con
// su mensaje, y el panel ve la cola sin datos del estado de cuenta.
func TestStatementImportQueue(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	ctx := context.Background()
	first := insertImport(t, database, data, fakeSHA("c"), "queued")
	second := insertImport(t, database, data, fakeSHA("d"), "queued")

	if _, err := run(database, data.clientA, data.ownerA, `SELECT * FROM konto_claim_statement_import()`); db.ErrorCode(err) != "42501" {
		t.Errorf("un usuario no debía apartar importaciones: %v", err)
	}
	claim := func() (string, string) {
		var id, user string
		err := database.App.InPlatform(ctx, func(tx pgx.Tx) error {
			err := tx.QueryRow(ctx, `SELECT import_id::text, user_id::text FROM konto_claim_statement_import()`).Scan(&id, &user)
			if err == pgx.ErrNoRows {
				return nil
			}
			return err
		})
		if err != nil {
			t.Fatalf("no se pudo apartar una importación: %v", err)
		}
		return id, user
	}
	if id, user := claim(); id != first || user != data.ownerA {
		t.Errorf("la primera en la cola debía apartarse primero, con quien la subió: %s %s", id, user)
	}
	if id, _ := claim(); id != second {
		t.Errorf("la segunda debía apartarse después: %s", id)
	}
	if id, _ := claim(); id != "" {
		t.Errorf("con la cola vacía no debía apartarse nada: %s", id)
	}

	err := database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT konto_fail_statement_import($1, 'El PDF no tiene texto legible.')`, second)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	status := ownerValue[string](t, database, `SELECT status || ':' || error FROM statement_imports WHERE id = $1`, second)
	if status != "failed:El PDF no tiene texto legible." {
		t.Errorf("la importación debía quedar fallida con su mensaje: %s", status)
	}
	if ownerValue[bool](t, database, `
		SELECT f.delete_after IS NULL
		FROM stored_files f
		JOIN statement_imports i ON i.file_id = f.id
		WHERE i.id = $1`, second) {
		t.Error("el PDF de una importación fallida debía programarse para borrarse")
	}

	// Terminar con error una que ya está en revisión (otro lector la terminó) no la cambia ni
	// programa el borrado de su PDF.
	reviewed := insertImport(t, database, data, fakeSHA("e"), "review")
	err = database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT konto_fail_statement_import($1, 'El PDF no tiene texto legible.')`, reviewed)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !ownerValue[bool](t, database, `
		SELECT i.status = 'review' AND f.delete_after IS NULL
		FROM stored_files f
		JOIN statement_imports i ON i.file_id = f.id
		WHERE i.id = $1`, reviewed) {
		t.Error("una importación en revisión no debía cambiar ni programar el borrado de su PDF")
	}

	// Una importación que se quedó en proceso regresa a la cola.
	if err := ownerTry(database, `UPDATE statement_imports SET started_at = now() - interval '1 hour' WHERE id = $1`, first); err != nil {
		t.Fatal(err)
	}
	var requeued int
	err = database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT konto_requeue_stale_statement_imports(interval '10 minutes', 3)`).Scan(&requeued)
	})
	if err != nil || requeued != 1 {
		t.Errorf("la importación detenida debía regresar a la cola: %d %v", requeued, err)
	}

	var rows int
	err = database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM konto_statement_import_queue()`).Scan(&rows)
	})
	if err != nil || rows != 2 {
		t.Errorf("el panel debía ver la importación en cola y la fallida: %d %v", rows, err)
	}
	// Con alcance de usuario la cola no devuelve nada.
	err = asUser(database, data.clientA, data.ownerA, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM konto_statement_import_queue()`).Scan(&rows)
	})
	if err != nil || rows != 0 {
		t.Errorf("un usuario no debía ver la cola del panel: %d %v", rows, err)
	}
}

// TestLinkStatementLine comprueba que el Editor liga una línea a un movimiento que capturó otra
// persona (sin poder cambiar el movimiento), que el mismo movimiento no se liga dos veces y que
// la base no deja dos movimientos vivos con la misma línea en la cuenta.
func TestLinkStatementLine(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	imported := insertImport(t, database, data, fakeSHA("e"), "review")
	const insertCardExpense = `
		INSERT INTO transactions (
			client_id,
			space_id,
			account_id,
			date,
			description,
			direction,
			amount_cents,
			type,
			category_id,
			source,
			status,
			created_by
		)
		VALUES ($1, $2, $3, '2026-12-01', 'OXXO', 'out', 10000, 'expense', $4, 'manual', 'confirmed', $5)
		RETURNING id::text`
	expense := ownerValue[string](t, database, insertCardExpense, data.clientA, data.home, data.card, data.groceries, data.ownerA)
	link := `SELECT konto_link_statement_line($1, $2, $3)`
	if _, err := run(database, data.clientA, data.memberA, link, expense, imported, fakeSHA("1")); err != nil {
		t.Fatalf("el Editor debía poder unir la línea al gasto de Ana: %v", err)
	}
	if _, err := run(database, data.clientA, data.memberA, link, expense, imported, fakeSHA("2")); db.ErrorCode(err) != "KT011" {
		t.Errorf("un movimiento ya unido no debía unirse otra vez: %v", err)
	}
	if _, err := run(database, data.clientA, data.carla, link, expense, imported, fakeSHA("3")); db.ErrorCode(err) != "KT011" {
		t.Errorf("sin rol en el espacio no debía poder unirse: %v", err)
	}
	// Otro movimiento con la misma línea en la cuenta choca con el índice único.
	other := ownerValue[string](t, database, insertCardExpense, data.clientA, data.home, data.card, data.groceries, data.ownerA)
	err := ownerTry(database, `
		UPDATE transactions
		SET statement_import_id = $2, statement_line_hash = $3
		WHERE id = $1`, other, imported, fakeSHA("1"))
	if !db.IsUniqueViolation(err, "transactions_statement_line_unique") {
		t.Errorf("dos movimientos vivos con la misma línea debían rechazarse: %v", err)
	}
}

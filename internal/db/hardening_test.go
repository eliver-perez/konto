package db_test

import (
	"testing"

	"github.com/eliver-perez/konto/internal/testdb"
)

// Pruebas de la migración 0014: las correcciones de la revisión independiente de permisos y
// seguridad por fila del cierre de la etapa 8 (D-085). Cada una prueba lo que la base rechaza aunque
// la aplicación nunca lo pida, porque la aplicación valida antes; es la defensa de D-029 si
// alguien lograra correr SQL propio con el alcance de un usuario.

// stateLimitExceeded es el SQLSTATE program_limit_exceeded.
const stateLimitExceeded = "54000"

// insertStatementFile da de alta con el rol dueño un PDF de estado de cuenta en «Casa» y devuelve
// su identificador.
func insertStatementFile(t *testing.T, database *testdb.Database, data ledgerFixture, sha string) string {
	t.Helper()
	const insert = `
		INSERT INTO stored_files (
			client_id,
			space_id,
			kind,
			path,
			sha256,
			size,
			mime
		)
		VALUES ($1, $2, 'statement_pdf', md5(random()::text) || '.bin', $3, 1024, 'application/pdf')
		RETURNING id::text`
	return ownerValue[string](t, database, insert, data.clientA, data.home, sha)
}

// TestFilesKeepTheirKind comprueba que una importación solo apunta a un PDF de estado de cuenta y
// un CFDI solo a un XML de CFDI. Antes, un Editor podía crear una importación con el XML de un
// CFDI: su error chocaba con la regla de que un XML no se borra y detenía la revisión de la cola
// del worker para todos los clientes.
func TestFilesKeepTheirKind(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)

	const importFile = `
		INSERT INTO statement_imports (
			client_id,
			space_id,
			account_id,
			file_id,
			file_sha256
		)
		VALUES ($1, $2, $3, $4, $5)`
	xml := insertCFDIFile(t, database, data, data.home)
	if _, err := run(database, data.clientA, data.memberA, importFile, data.clientA, data.home, data.card, xml, fakeSHA("a")); sqlState(err) != stateForeignKey {
		t.Errorf("una importación con el XML de un CFDI debía rechazarse (23503) y devolvió: %v", err)
	}
	pdf := insertStatementFile(t, database, data, fakeSHA("b"))
	if _, err := run(database, data.clientA, data.memberA, importFile, data.clientA, data.home, data.card, pdf, fakeSHA("b")); err != nil {
		t.Errorf("el Editor debía poder crear una importación con su PDF: %v", err)
	}

	other := insertStatementFile(t, database, data, fakeSHA("d"))
	err := ownerTry(database, insertCFDI, data.clientA, data.home, "11111111-2222-4333-8444-555555555555", other, "PUE", "received", "pending")
	if sqlState(err) != stateForeignKey {
		t.Errorf("un CFDI con el PDF de un estado de cuenta debía rechazarse (23503) y devolvió: %v", err)
	}
}

// TestCardPeriodsHaveAHorizon comprueba que nadie, ni el Lector que llama a
// konto_ensure_card_periods para ver la tarjeta al día, genera periodos a más de diez años: antes,
// llamadas repetidas con fechas cada vez más lejanas llenaban la tabla.
func TestCardPeriodsHaveAHorizon(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)

	// Una tarjeta en «Negocio», donde Luis es Lector.
	const insertCard = `
		INSERT INTO accounts (
			client_id,
			space_id,
			kind,
			name,
			currency,
			opening_date,
			color,
			credit_limit_cents,
			statement_day,
			payment_due_rule,
			payment_due_days
		)
		VALUES ($1, $2, 'credit_card', 'Tarjeta del negocio', 'MXN', '2026-01-01', 'blue', 5000000, 10, 'days_after_statement', 20)
		RETURNING id::text`
	card := ownerValue[string](t, database, insertCard, data.clientA, data.business)

	const ensure = `SELECT konto_ensure_card_periods($1, (current_date + $2::integer))::text`
	var ignored string
	if err := call(database, data.clientA, data.memberA, &ignored, ensure, card, 5*365); err != nil {
		t.Fatalf("el Lector debía poder poner al día la tarjeta hasta cinco años adelante: %v", err)
	}
	before := ownerValue[int](t, database, `SELECT count(*) FROM card_periods WHERE account_id = $1`, card)
	if err := call(database, data.clientA, data.memberA, &ignored, ensure, card, 11*365); sqlState(err) != stateLimitExceeded {
		t.Errorf("generar periodos a once años debía rechazarse (54000) y devolvió: %v", err)
	}
	if after := ownerValue[int](t, database, `SELECT count(*) FROM card_periods WHERE account_id = $1`, card); after != before {
		t.Errorf("el rechazo no debía dejar periodos nuevos: había %d y hay %d", before, after)
	}
}

// TestLedgerHistoryNeedsACapturer comprueba que la historia de un movimiento, que cualquier
// miembro ve en su detalle, solo la escriben el Titular y el Editor: el Lector ya no deja ahí
// registros inventados.
func TestLedgerHistoryNeedsACapturer(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)

	const record = `
		INSERT INTO audit_log (client_id, space_id, user_id, action, entity, entity_id)
		VALUES ($1, $2, $3, 'transaction.updated', $4, gen_random_uuid())`
	for _, entity := range []string{"transaction", "transfer"} {
		if _, err := run(database, data.clientA, data.memberA, record, data.clientA, data.business, data.memberA, entity); sqlState(err) != stateDenied {
			t.Errorf("el Lector no debía dejar un registro de %s (42501) y devolvió: %v", entity, err)
		}
		if _, err := run(database, data.clientA, data.memberA, record, data.clientA, data.home, data.memberA, entity); err != nil {
			t.Errorf("el Editor debía poder dejar un registro de %s: %v", entity, err)
		}
	}
	if _, err := run(database, data.clientA, data.memberA, record, data.clientA, nil, data.memberA, "transaction"); sqlState(err) != stateDenied {
		t.Errorf("un registro de movimiento sin espacio debía rechazarse (42501) y devolvió: %v", err)
	}
}

// TestCardAlertsStayInTheirSpace comprueba que un aviso de pago mandado apunta a un periodo de su
// mismo espacio: Beto, en su espacio, no anota uno con el periodo de una tarjeta del cliente A.
func TestCardAlertsStayInTheirSpace(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	if _, err := run(database, data.clientA, data.ownerA, `SELECT konto_ensure_card_periods($1, current_date)`, data.card); err != nil {
		t.Fatalf("no se pudieron generar los periodos: %v", err)
	}
	period := ownerValue[string](t, database, `SELECT id::text FROM card_periods WHERE account_id = $1 LIMIT 1`, data.card)

	const insertAlert = `
		INSERT INTO card_due_alerts_sent (
			client_id,
			space_id,
			card_period_id,
			user_id,
			days_before
		)
		VALUES ($1, $2, $3, $4, 3)`
	if _, err := run(database, data.clientB, data.ownerB, insertAlert, data.clientB, data.foreign, period, data.ownerB); sqlState(err) != stateForeignKey {
		t.Errorf("un aviso con el periodo de otro espacio debía rechazarse (23503) y devolvió: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, insertAlert, data.clientA, data.home, period, data.ownerA); err != nil {
		t.Errorf("la titular debía poder anotar el aviso del periodo de su tarjeta: %v", err)
	}
}

// TestImportConfirmerAndLines comprueba que quién confirmó una importación lo fija la base (no
// se anota a otra persona) y que las líneas de una importación confirmada no se borran, mientras
// que las de una en revisión sí (al descartarla o volver a leerla).
func TestImportConfirmerAndLines(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	review := insertImport(t, database, data, fakeSHA("e"), "review")
	confirmedBy := func() string {
		return ownerValue[string](t, database, `SELECT coalesce(confirmed_by::text, '') FROM statement_imports WHERE id = $1`, review)
	}

	const forge = `UPDATE statement_imports SET confirmed_by = $2 WHERE id = $1`
	if _, err := run(database, data.clientA, data.memberA, forge, review, data.ownerB); err != nil {
		t.Fatalf("la actualización debía pasar sin cambiar quién confirmó: %v", err)
	}
	if got := confirmedBy(); got != "" {
		t.Errorf("una importación en revisión no debía quedar confirmada por nadie y quedó por %s", got)
	}
	const confirm = `
		UPDATE statement_imports
		SET
			status = 'confirmed',
			confirmed_at = now(),
			confirmed_by = $2
		WHERE id = $1`
	if _, err := run(database, data.clientA, data.memberA, confirm, review, data.ownerA); err != nil {
		t.Fatalf("el Editor debía poder confirmar la importación: %v", err)
	}
	if got := confirmedBy(); got != data.memberA {
		t.Errorf("la importación debía quedar confirmada por quien la confirmó (%s) y quedó por %s", data.memberA, got)
	}
	if _, err := run(database, data.clientA, data.ownerA, forge, review, data.ownerA); err != nil {
		t.Fatal(err)
	}
	if got := confirmedBy(); got != data.memberA {
		t.Errorf("cambiar después quién confirmó no debía tener efecto y quedó %s", got)
	}

	const insertLine = `
		INSERT INTO statement_import_lines (
			client_id,
			space_id,
			import_id,
			line_no,
			date,
			description,
			amount_cents,
			direction,
			line_hash
		)
		VALUES ($1, $2, $3, 1, '2026-12-01', 'OXXO', 10000, 'out', encode(sha256(random()::text::bytea), 'hex'))`
	pending := insertImport(t, database, data, fakeSHA("f"), "review")
	ownerExec(t, database, insertLine, data.clientA, data.home, review)
	ownerExec(t, database, insertLine, data.clientA, data.home, pending)
	const remove = `DELETE FROM statement_import_lines WHERE import_id = $1`
	if deleted, err := run(database, data.clientA, data.memberA, remove, review); err != nil || deleted != 0 {
		t.Errorf("las líneas de una importación confirmada no debían borrarse: %d borradas, error: %v", deleted, err)
	}
	if deleted, err := run(database, data.clientA, data.memberA, remove, pending); err != nil || deleted != 1 {
		t.Errorf("las líneas de una importación en revisión debían poder borrarse: %d borradas, error: %v", deleted, err)
	}
}

// TestClientOwnerMustBeAbleToEnter comprueba que la base solo reconoce al titular del cliente, y
// solo le abre el directorio, con su cliente activo y con sus dos pasos si el cliente los exige:
// las mismas condiciones con que entra a un espacio.
func TestClientOwnerMustBeAbleToEnter(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)
	isOwner := func() bool {
		t.Helper()
		var owner bool
		if err := call(database, data.clientA, data.ownerA, &owner, `SELECT konto_is_client_owner()`); err != nil {
			t.Fatal(err)
		}
		return owner
	}
	directory := func() int {
		t.Helper()
		var count int
		if err := call(database, data.clientA, data.ownerA, &count, `SELECT count(*)::int FROM client_directory`); err != nil {
			t.Fatal(err)
		}
		return count
	}
	if !isOwner() || directory() != 2 {
		t.Fatalf("Ana debía ser la titular y ver a los 2 usuarios de su cliente")
	}

	ownerExec(t, database, `UPDATE clients SET status = 'suspended' WHERE id = $1`, data.clientA)
	if isOwner() || directory() != 0 {
		t.Errorf("con el cliente suspendido, Ana no debía ser titular ni ver el directorio")
	}
	ownerExec(t, database, `UPDATE clients SET status = 'active', require_2fa = true WHERE id = $1`, data.clientA)
	if isOwner() || directory() != 0 {
		t.Errorf("sin sus dos pasos, exigidos por el cliente, Ana no debía ser titular ni ver el directorio")
	}
	ownerExec(t, database, `UPDATE users SET totp_secret_enc = '\x00', totp_enabled = true WHERE id = $1`, data.ownerA)
	if !isOwner() || directory() != 2 {
		t.Errorf("con sus dos pasos, Ana debía volver a ser titular y ver el directorio")
	}
}

// TestUserScopeWritesOnlyForItsOwnPeople comprueba que con alcance de usuario los intentos de
// acceso fallidos llevan el correo propio (con el de otro, lo bloquearía) y que la cola de correo
// solo acepta direcciones de usuarios del cliente.
func TestUserScopeWritesOnlyForItsOwnPeople(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)

	const attempt = `
		INSERT INTO login_attempts (kind, email, user_id, success)
		VALUES ('password', $1, $2, $3)`
	if _, err := run(database, data.clientA, data.memberA, attempt, "luis@a.example", data.memberA, false); err != nil {
		t.Errorf("Luis debía poder anotar su propio intento fallido: %v", err)
	}
	forged := map[string][]any{
		"con el correo de otro usuario del cliente": {"ana@a.example", data.memberA, false},
		"con el correo de otro cliente":             {"beto@b.example", data.memberA, false},
		"con un correo vacío":                       {"", data.memberA, false},
		"como acierto":                              {"luis@a.example", data.memberA, true},
	}
	for name, arguments := range forged {
		if _, err := run(database, data.clientA, data.memberA, attempt, arguments...); sqlState(err) != stateDenied {
			t.Errorf("un intento %s debía rechazarse (42501) y devolvió: %v", name, err)
		}
	}

	const mail = `
		INSERT INTO email_outbox (to_email, subject_enc, body_html_enc, body_text_enc, kind)
		VALUES ($1, '\x01', '\x02', '\x03', 'invitation')`
	for _, to := range []string{"luis@a.example", "ana@a.example"} {
		if _, err := run(database, data.clientA, data.memberA, mail, to); err != nil {
			t.Errorf("debía poder encolarse un correo a %s, usuario del cliente: %v", to, err)
		}
	}
	for _, to := range []string{"intruso@example.test", "beto@b.example"} {
		if _, err := run(database, data.clientA, data.memberA, mail, to); sqlState(err) != stateDenied {
			t.Errorf("un correo a %s, de fuera del cliente, debía rechazarse (42501) y devolvió: %v", to, err)
		}
	}
	// El superadministrador sin cliente solo se escribe a sí mismo.
	if _, err := run(database, "", data.superadmin, mail, "admin@konto.example"); err != nil {
		t.Errorf("el superadministrador debía poder encolarse un correo: %v", err)
	}
	if _, err := run(database, "", data.superadmin, mail, "ana@a.example"); sqlState(err) != stateDenied {
		t.Errorf("el superadministrador, con alcance de usuario, no debía escribir a un cliente (42501): %v", err)
	}
}

// TestRecurringSeriesDateFloor comprueba que una serie no lleva una fecha de siguiente cargo
// anterior a 1990: con una del año 1, la detección daba cientos de miles de vueltas por serie.
func TestRecurringSeriesDateFloor(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	const insert = `
		INSERT INTO recurring_series (
			client_id,
			space_id,
			name,
			frequency,
			typical_amount_cents,
			next_expected_date,
			status,
			source
		)
		VALUES ($1, $2, 'Renta', 'weekly', 50000, $3, 'confirmed', 'manual')`
	if err := ownerTry(database, insert, data.clientA, data.home, "0001-01-01"); sqlState(err) != stateCheck {
		t.Errorf("una serie con fecha del año 1 debía rechazarse (23514) y devolvió: %v", err)
	}
	if err := ownerTry(database, insert, data.clientA, data.home, "2026-12-05"); err != nil {
		t.Errorf("una serie con fecha de este año debía aceptarse: %v", err)
	}
}

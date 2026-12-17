package db_test

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/testdb"
)

// Pruebas de las tablas de CFDI (migraciones 0011 y 0012, D-076 y D-079): los RFC del espacio los
// administra su Titular, un CFDI es dato del espacio, un UUID está una vez por espacio, los XML no
// se borran, las reglas de las ligas con los movimientos y el estado que sigue a lo aplicado.

// insertCFDIFile crea con el rol dueño el archivo cifrado de un XML en un espacio del cliente A.
// Devuelve su identificador.
func insertCFDIFile(t *testing.T, database *testdb.Database, data ledgerFixture, space string) string {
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
		VALUES ($1, $2, 'cfdi_xml', md5(random()::text) || '.bin', $3, 2048, 'application/xml')
		RETURNING id::text`
	return ownerValue[string](t, database, insert, data.clientA, space, fakeSHA("c"))
}

// insertCFDI es la sentencia con la que las pruebas dan de alta una factura de ingreso de 1,160
// pesos: cliente, espacio, UUID, archivo, método de pago, sentido y estado.
const insertCFDI = `
	INSERT INTO cfdi_documents (
		client_id,
		space_id,
		uuid,
		version,
		kind,
		issuer_rfc,
		receiver_rfc,
		issue_date,
		currency,
		subtotal_cents,
		taxes_cents,
		total_cents,
		payment_method,
		file_id,
		direction,
		status
	)
	VALUES ($1, $2, $3, '4.0', 'I', 'ROPR800101ZZ9', 'CLI900101ZZ8', '2026-11-10', 'MXN', 100000, 16000, 116000, $5, $4, $6, $7)
	RETURNING id::text`

// newCFDI da de alta con el rol dueño una factura de ingreso en «Casa». Devuelve su identificador.
func newCFDI(t *testing.T, database *testdb.Database, data ledgerFixture, uuid string, method string, direction any, status string) string {
	t.Helper()
	file := insertCFDIFile(t, database, data, data.home)
	return ownerValue[string](t, database, insertCFDI, data.clientA, data.home, uuid, file, method, direction, status)
}

// TestSpaceTaxIDsBelongToTheOwner comprueba que los RFC de un espacio los ven sus miembros y los
// administra solo su Titular, con el formato del SAT, sin los genéricos y sin repetir.
func TestSpaceTaxIDsBelongToTheOwner(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	const insert = `
		INSERT INTO space_tax_ids (client_id, space_id, rfc, name)
		VALUES ($1, $2, $3, 'Ana Robles')`

	if _, err := run(database, data.clientA, data.ownerA, insert, data.clientA, data.home, "ROPA800101ZZ9"); err != nil {
		t.Fatalf("la Titular debía agregar un RFC: %v", err)
	}
	if _, err := run(database, data.clientA, data.memberA, insert, data.clientA, data.home, "LUIS800101ZZ9"); db.ErrorCode(err) != "42501" {
		t.Errorf("el Editor no debía agregar RFC: %v", err)
	}
	if got := visibleSpaces(t, database, data.clientA, data.memberA, "space_tax_ids"); len(got) != 1 {
		t.Errorf("el Editor debía ver el RFC de «Casa»: %v", got)
	}
	if got := visibleSpaces(t, database, data.clientB, data.ownerB, "space_tax_ids"); len(got) != 0 {
		t.Errorf("el cliente B no debía ver RFC del A: %v", got)
	}
	if affected, err := run(database, data.clientA, data.memberA, `DELETE FROM space_tax_ids`); err != nil || affected != 0 {
		t.Errorf("el Editor no debía borrar RFC: %d %v", affected, err)
	}

	cases := map[string]string{
		"ROPA800101ZZ9": stateUnique,
		"XAXX010101000": stateCheck,
		"XEXX010101000": stateCheck,
		"ropa800101zz9": stateCheck,
		"ROPA8001":      stateCheck,
	}
	for rfc, want := range cases {
		if _, err := run(database, data.clientA, data.ownerA, insert, data.clientA, data.home, rfc); db.ErrorCode(err) != want {
			t.Errorf("el RFC %q debía rechazarse con %s: %v", rfc, want, err)
		}
	}
	// Una persona moral (12 caracteres) con Ñ y & es válida.
	if _, err := run(database, data.clientA, data.ownerA, insert, data.clientA, data.home, "Ñ&A900101ZZ8"); err != nil {
		t.Errorf("un RFC de persona moral debía aceptarse: %v", err)
	}
}

// TestCFDIDocumentsAreSpaceData comprueba que un CFDI lo capturan el Titular y el Editor, lo ven
// solo los miembros de su espacio, que un UUID está una vez por espacio (en otro espacio sí puede
// estar), que lo leído del XML no cambia y que el XML nunca se programa para borrarse.
func TestCFDIDocumentsAreSpaceData(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	const uuid = "AAAAAAAA-0000-4000-8000-000000000001"

	file := insertCFDIFile(t, database, data, data.home)
	if _, err := run(database, data.clientA, data.memberA, insertCFDI, data.clientA, data.home, uuid, file, "PUE", "issued", "pending"); err != nil {
		t.Fatalf("el Editor debía capturar un CFDI: %v", err)
	}
	if got := visibleSpaces(t, database, data.clientA, data.carla, "cfdi_documents"); len(got) != 0 {
		t.Errorf("Carla, sin rol en «Casa», no debía ver sus CFDI: %v", got)
	}
	if got := visibleSpaces(t, database, data.clientB, data.ownerB, "cfdi_documents"); len(got) != 0 {
		t.Errorf("el cliente B no debía ver CFDI del A: %v", got)
	}

	// El mismo UUID otra vez en «Casa» se rechaza; en «Negocio» se acepta.
	again := insertCFDIFile(t, database, data, data.home)
	if _, err := run(database, data.clientA, data.ownerA, insertCFDI, data.clientA, data.home, uuid, again, "PUE", "issued", "pending"); db.ErrorCode(err) != stateUnique {
		t.Errorf("un UUID repetido en el espacio debía rechazarse: %v", err)
	}
	other := insertCFDIFile(t, database, data, data.business)
	if _, err := run(database, data.clientA, data.ownerA, insertCFDI, data.clientA, data.business, uuid, other, "PUE", "issued", "pending"); err != nil {
		t.Errorf("el mismo UUID en otro espacio debía aceptarse: %v", err)
	}

	// Un UUID en minúsculas o un RFC mal formado no entran.
	bad := insertCFDIFile(t, database, data, data.home)
	if _, err := run(database, data.clientA, data.ownerA, insertCFDI, data.clientA, data.home, "aaaaaaaa-0000-4000-8000-000000000002", bad, "PUE", "issued", "pending"); db.ErrorCode(err) != stateCheck {
		t.Errorf("un UUID en minúsculas debía rechazarse: %v", err)
	}

	// Lo leído del XML no se cambia; el sentido, la liga y el estado sí.
	if _, err := run(database, data.clientA, data.ownerA, `UPDATE cfdi_documents SET total_cents = 1`); db.ErrorCode(err) != "42501" {
		t.Errorf("el total de un CFDI no debía poder cambiarse: %v", err)
	}
	if affected, err := run(database, data.clientA, data.ownerA, `UPDATE cfdi_documents SET status = 'ignored' WHERE space_id = $1`, data.home); err != nil || affected != 1 {
		t.Errorf("la Titular debía poder ignorar el CFDI: %d %v", affected, err)
	}

	// El XML de un CFDI no se programa para borrarse ni se marca como borrado.
	if _, err := run(database, data.clientA, data.ownerA, `UPDATE stored_files SET delete_after = now() WHERE id = $1`, file); db.ErrorCode(err) != stateCheck {
		t.Errorf("el XML de un CFDI no debía programarse para borrarse: %v", err)
	}
}

// insertLink es la sentencia con la que las pruebas ligan a mano una factura con un movimiento:
// cliente, espacio, factura, movimiento, lo aplicado y lo que toma del movimiento.
const insertLink = `
	INSERT INTO cfdi_links (
		client_id,
		space_id,
		document_id,
		transaction_id,
		applied_cents,
		transaction_cents,
		equivalence,
		source
	)
	VALUES ($1, $2, $3, $4, $5, $6, 1, 'manual')`

// cfdiStatus lee con el rol dueño el estado de un CFDI.
func cfdiStatus(t *testing.T, database *testdb.Database, document string) string {
	t.Helper()
	return ownerValue[string](t, database, `SELECT status FROM cfdi_documents WHERE id = $1`, document)
}

// refreshCFDI recalcula, como el Editor, el estado de unos CFDI.
func refreshCFDI(t *testing.T, database *testdb.Database, data ledgerFixture, documents ...string) {
	t.Helper()
	if _, err := run(database, data.clientA, data.memberA, `SELECT konto_cfdi_refresh($1::uuid[])`, documents); err != nil {
		t.Fatalf("el Editor debía poder recalcular el estado de los CFDI: %v", err)
	}
}

// TestCFDILinkRules comprueba las reglas de las ligas (D-079): el Editor liga movimientos que no
// capturó, una factura se liga con varios movimientos y un movimiento con varias facturas, pero la
// misma pareja una sola vez a mano; una liga manual lleva factura y una de complemento su
// documento relacionado; el Lector no liga; el movimiento de una liga no cambia; al borrar el
// movimiento se quitan sus ligas y la factura recalcula su estado; no se liga un movimiento
// borrado ni uno de otro espacio (KT012).
func TestCFDILinkRules(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	first := ownerValue[string](t, database, insertExpense+` RETURNING id::text`, data.clientA, data.home, data.cash, data.groceries)
	second := ownerValue[string](t, database, insertExpense+` RETURNING id::text`, data.clientA, data.home, data.cash, data.groceries)
	pue := newCFDI(t, database, data, "AAAAAAAA-0000-4000-8000-000000000010", "PUE", "received", "pending")
	other := newCFDI(t, database, data, "AAAAAAAA-0000-4000-8000-000000000011", "PUE", "received", "pending")

	// Una factura con dos movimientos y un movimiento con dos facturas.
	if _, err := run(database, data.clientA, data.memberA, insertLink, data.clientA, data.home, pue, first, 6000, 6000); err != nil {
		t.Fatalf("el Editor debía ligar la factura a un movimiento que no capturó: %v", err)
	}
	if _, err := run(database, data.clientA, data.memberA, insertLink, data.clientA, data.home, pue, second, 4000, 4000); err != nil {
		t.Fatalf("una factura PUE debía poder ligarse con un segundo movimiento: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, insertLink, data.clientA, data.home, other, first, 4000, 4000); err != nil {
		t.Fatalf("un movimiento debía poder ligarse con una segunda factura: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, insertLink, data.clientA, data.home, pue, first, 100, 100); db.ErrorCode(err) != stateUnique {
		t.Errorf("la misma factura y el mismo movimiento no debían ligarse dos veces a mano: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, insertLink, data.clientA, data.home, nil, first, 100, 100); db.ErrorCode(err) != stateCheck {
		t.Errorf("una liga manual sin factura debía rechazarse: %v", err)
	}
	const complementWithoutLine = `
		INSERT INTO cfdi_links (client_id, space_id, document_id, transaction_id, applied_cents, transaction_cents, equivalence, source)
		VALUES ($1, $2, $3, $4, 100, 100, 1, 'complement')`
	if _, err := run(database, data.clientA, data.ownerA, complementWithoutLine, data.clientA, data.home, other, second); db.ErrorCode(err) != stateCheck {
		t.Errorf("una liga de complemento sin su documento relacionado debía rechazarse: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, insertLink, data.clientA, data.home, other, second, 0, 0); db.ErrorCode(err) != stateCheck {
		t.Errorf("una liga sin importes debía rechazarse: %v", err)
	}
	if got := visibleSpaces(t, database, data.clientA, data.carla, "cfdi_links"); len(got) != 0 {
		t.Errorf("Carla, sin rol en «Casa», no debía ver sus ligas: %v", got)
	}
	if _, err := run(database, data.clientA, data.ownerA, `UPDATE cfdi_links SET transaction_id = $1`, second); db.ErrorCode(err) != stateDenied {
		t.Errorf("el movimiento de una liga no debía poder cambiarse: %v", err)
	}
	if affected, err := run(database, data.clientA, data.memberA, `UPDATE cfdi_links SET applied_cents = 5000, transaction_cents = 5000 WHERE document_id = $1 AND transaction_id = $2`, pue, first); err != nil || affected != 1 {
		t.Errorf("el Editor debía poder corregir el importe de una liga: %d %v", affected, err)
	}

	// El Lector («Negocio» para Luis) no liga.
	businessCash := spaceValue(t, database, `SELECT id::text FROM accounts WHERE space_id = $1 AND kind = 'cash'`, data.business)
	businessGroceries := spaceValue(t, database, `SELECT id::text FROM categories WHERE space_id = $1 AND name = 'Supermercado'`, data.business)
	elsewhere := ownerValue[string](t, database, insertExpense+` RETURNING id::text`, data.clientA, data.business, businessCash, businessGroceries)
	businessFile := insertCFDIFile(t, database, data, data.business)
	businessInvoice := ownerValue[string](t, database, insertCFDI, data.clientA, data.business, "AAAAAAAA-0000-4000-8000-000000000012", businessFile, "PUE", "received", "pending")
	if _, err := run(database, data.clientA, data.memberA, insertLink, data.clientA, data.business, businessInvoice, elsewhere, 100, 100); db.ErrorCode(err) != stateDenied {
		t.Errorf("el Lector no debía ligar: %v", err)
	}

	// Lo aplicado decide el estado: 5,000 + 4,000 de 116,000 es pagada en parte.
	refreshCFDI(t, database, data, pue, other)
	if got := cfdiStatus(t, database, pue); got != "partial" {
		t.Errorf("con parte aplicada la factura debía quedar pagada en parte: %s", got)
	}

	// Al borrar el primer movimiento se quitan sus ligas; la factura conserva la del segundo.
	if _, err := run(database, data.clientA, data.ownerA, `UPDATE transactions SET deleted_at = now() WHERE id = $1`, first); err != nil {
		t.Fatalf("la Titular debía borrar el movimiento: %v", err)
	}
	links := ownerValue[int](t, database, `SELECT count(*)::int FROM cfdi_links WHERE transaction_id = $1`, first)
	if links != 0 {
		t.Errorf("al borrar el movimiento debían quitarse sus %d ligas", links)
	}
	if got := cfdiStatus(t, database, other); got != "pending" {
		t.Errorf("sin ligas la otra factura debía volver a pendiente: %s", got)
	}
	if got := cfdiStatus(t, database, pue); got != "partial" {
		t.Errorf("la factura debía seguir pagada en parte por su segundo movimiento: %s", got)
	}

	// No se liga un movimiento borrado ni uno de otro espacio, aunque quien liga pueda verlo.
	if _, err := run(database, data.clientA, data.ownerA, insertLink, data.clientA, data.home, other, first, 100, 100); db.ErrorCode(err) != "KT012" {
		t.Errorf("no debía ligarse un movimiento borrado: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, insertLink, data.clientA, data.home, other, elsewhere, 100, 100); db.ErrorCode(err) != "KT012" {
		t.Errorf("no debía ligarse un movimiento de otro espacio: %v", err)
	}
}

// insertPaymentDocument da de alta un complemento de pago en «Casa»: cliente, espacio, UUID y
// archivo.
const insertPaymentDocument = `
	INSERT INTO cfdi_documents (
		client_id,
		space_id,
		uuid,
		version,
		kind,
		issuer_rfc,
		receiver_rfc,
		issue_date,
		currency,
		payment_date,
		payment_currency,
		payment_amount_cents,
		file_id,
		direction
	)
	VALUES ($1, $2, $3, '4.0', 'P', 'ROPR800101ZZ9', 'CLI900101ZZ8', '2026-12-01', 'XXX', '2026-11-30', 'MXN', 116000, $4, 'issued')
	RETURNING id::text`

// insertPaymentLine guarda un documento relacionado de un complemento: cliente, espacio,
// complemento, posición (también la parcialidad), factura, saldo anterior, pagado e insoluto.
const insertPaymentLine = `
	INSERT INTO cfdi_payments (
		client_id,
		space_id,
		payment_document_id,
		position,
		related_uuid,
		related_document_id,
		payment_date,
		currency,
		installment,
		previous_balance_cents,
		paid_cents,
		balance_cents,
		payment_number,
		payment_currency,
		payment_amount_cents,
		payment_exchange_rate,
		equivalence
	)
	VALUES ($1, $2, $3, $4, 'AAAAAAAA-0000-4000-8000-000000000020', $5, '2026-11-30', 'MXN', $4, $6, $7, $8,
		1, 'MXN', $7, 1, 1)
	RETURNING id::text`

// TestCFDIAppliedAndStatus comprueba konto_cfdi_applied y konto_cfdi_refresh: una factura PPD
// sin pagos está pendiente; con un pago parcial, pagada en parte; con lo pagado igual al total,
// ligada. Un complemento ignorado o con error no cuenta. Un complemento queda ligado cuando cada
// pago tiene su movimiento. Una liga manual también suma, y al borrar su movimiento deja de
// sumar.
func TestCFDIAppliedAndStatus(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	invoice := newCFDI(t, database, data, "AAAAAAAA-0000-4000-8000-000000000020", "PPD", "issued", "pending")
	payment := ownerValue[string](t, database, insertPaymentDocument, data.clientA, data.home,
		"AAAAAAAA-0000-4000-8000-000000000021", insertCFDIFile(t, database, data, data.home))

	applied := func() int64 {
		t.Helper()
		var result int64
		err := asUser(database, data.clientA, data.memberA, func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT konto_cfdi_applied($1)`, invoice).Scan(&result)
		})
		if err != nil {
			t.Fatalf("no se pudo leer lo aplicado a la factura: %v", err)
		}
		return result
	}
	check := func(wantApplied int64, wantStatus string, when string) {
		t.Helper()
		refreshCFDI(t, database, data, invoice, payment)
		if got := applied(); got != wantApplied {
			t.Errorf("%s: lo aplicado debía ser %d y fue %d", when, wantApplied, got)
		}
		if got := cfdiStatus(t, database, invoice); got != wantStatus {
			t.Errorf("%s: la factura debía quedar %s y quedó %s", when, wantStatus, got)
		}
	}
	check(0, "pending", "sin pagos")

	var lines []string
	add := func(position int, previous, paid, balance int64) {
		t.Helper()
		var line string
		err := asUser(database, data.clientA, data.memberA, func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), insertPaymentLine, data.clientA, data.home, payment, position, invoice, previous, paid, balance).Scan(&line)
		})
		if err != nil {
			t.Fatalf("el Editor debía registrar el pago %d: %v", position, err)
		}
		lines = append(lines, line)
	}
	add(1, 116000, 50000, 66000)
	check(50000, "partial", "con un pago parcial")
	add(2, 66000, 66000, 0)
	check(116000, "linked", "con lo pagado igual al total")
	if got := cfdiStatus(t, database, payment); got != "pending" {
		t.Errorf("un complemento sin movimiento debía quedar pendiente: %s", got)
	}

	// Ignorado o con error, el complemento no cuenta.
	ownerExec(t, database, `UPDATE cfdi_documents SET status = 'ignored' WHERE id = $1`, payment)
	check(0, "pending", "con el complemento ignorado")
	ownerExec(t, database, `UPDATE cfdi_documents SET status = 'pending', payment_error = 'No cuadra.' WHERE id = $1`, payment)
	check(0, "pending", "con el complemento con error")
	ownerExec(t, database, `UPDATE cfdi_documents SET payment_error = NULL WHERE id = $1`, payment)

	// Con un movimiento para cada pago, el complemento queda ligado; la factura no suma dos veces.
	deposit := ownerValue[string](t, database, `
		INSERT INTO transactions (client_id, space_id, account_id, date, direction, amount_cents, type, category_id, source, status)
		VALUES ($1, $2, $3, '2026-11-30', 'in', 116000, 'income', $4, 'manual', 'confirmed')
		RETURNING id::text`, data.clientA, data.home, data.cash, data.salary)
	const complementLink = `
		INSERT INTO cfdi_links (client_id, space_id, document_id, transaction_id, applied_cents, transaction_cents, equivalence, source, payment_line_id)
		VALUES ($1, $2, $3, $4, $5, $5, 1, 'complement', $6)`
	if _, err := run(database, data.clientA, data.memberA, complementLink, data.clientA, data.home, invoice, deposit, 50000, lines[0]); err != nil {
		t.Fatalf("el Editor debía ligar el primer pago: %v", err)
	}
	refreshCFDI(t, database, data, payment)
	if got := cfdiStatus(t, database, payment); got != "pending" {
		t.Errorf("con un pago sin movimiento el complemento debía seguir pendiente: %s", got)
	}
	if _, err := run(database, data.clientA, data.memberA, complementLink, data.clientA, data.home, invoice, deposit, 66000, lines[1]); err != nil {
		t.Fatalf("el Editor debía ligar el segundo pago: %v", err)
	}
	if _, err := run(database, data.clientA, data.memberA, complementLink, data.clientA, data.home, invoice, deposit, 66000, lines[1]); db.ErrorCode(err) != stateUnique {
		t.Errorf("un pago no debía ligarse con dos movimientos: %v", err)
	}
	check(116000, "linked", "con los pagos ligados")
	if got := cfdiStatus(t, database, payment); got != "linked" {
		t.Errorf("con todos sus pagos ligados el complemento debía quedar ligado: %s", got)
	}

	// Una liga manual suma; al borrar su movimiento deja de sumar y el complemento se suelta.
	ownerExec(t, database, `UPDATE cfdi_documents SET status = 'ignored' WHERE id = $1`, payment)
	if _, err := run(database, data.clientA, data.ownerA, insertLink, data.clientA, data.home, invoice, deposit, 116000, 116000); err != nil {
		t.Fatalf("la Titular debía ligar a mano la factura: %v", err)
	}
	check(116000, "linked", "con la liga manual")
	if _, err := run(database, data.clientA, data.ownerA, `UPDATE transactions SET deleted_at = now() WHERE id = $1`, deposit); err != nil {
		t.Fatalf("la Titular debía borrar el movimiento: %v", err)
	}
	if got := cfdiStatus(t, database, invoice); got != "pending" {
		t.Errorf("al borrar el movimiento la factura debía volver a pendiente: %s", got)
	}
	if got := cfdiStatus(t, database, payment); got != "ignored" {
		t.Errorf("un complemento ignorado debía seguir ignorado: %s", got)
	}
}

// TestCFDILinksMigration comprueba la migración 0012 sobre CFDI de la etapa 7: la factura ligada
// conserva su liga (por su total, contra todo el movimiento); el complemento ligado reparte su
// movimiento entre sus pagos, también el de una factura que no está en Konto; los pagos guardan
// su Pago; y cada CFDI toma el estado de lo aplicado: una PPD que la 0011 daba por saldada con un
// saldo insoluto en cero, pero con pagos que no cubren su total, queda pagada en parte.
func TestCFDILinksMigration(t *testing.T) {
	database := migratedUpTo(t, 11)
	data := seedLedger(t, database)
	const insertOldCFDI = `
		INSERT INTO cfdi_documents (
			client_id, space_id, uuid, version, kind, issuer_rfc, receiver_rfc, issue_date, currency,
			subtotal_cents, taxes_cents, total_cents, payment_method, file_id, direction, status, transaction_id
		)
		VALUES ($1, $2, $3, '4.0', 'I', 'ROPR800101ZZ9', 'CLI900101ZZ8', '2026-11-10', 'MXN', 100000, 16000, 116000,
			$4, $5, 'issued', $6, $7)
		RETURNING id::text`
	income := func(amount int64) string {
		return ownerValue[string](t, database, `
			INSERT INTO transactions (client_id, space_id, account_id, date, direction, amount_cents, type, category_id, source, status)
			VALUES ($1, $2, $3, '2026-11-30', 'in', $4, 'income', $5, 'manual', 'confirmed')
			RETURNING id::text`, data.clientA, data.home, data.cash, amount, data.salary)
	}
	file := func() string { return insertCFDIFile(t, database, data, data.home) }

	// Una factura PUE ligada a un depósito con comisión (115,000 de 116,000).
	deposit := income(115000)
	pue := ownerValue[string](t, database, insertOldCFDI, data.clientA, data.home, "AAAAAAAA-0000-4000-8000-000000000030", "PUE", file(), "linked", deposit)
	// Dos PPD: una con un pago parcial y otra que su complemento deja en cero sin cubrir el total.
	partial := ownerValue[string](t, database, insertOldCFDI, data.clientA, data.home, "AAAAAAAA-0000-4000-8000-000000000031", "PPD", file(), "pending", nil)
	short := ownerValue[string](t, database, insertOldCFDI, data.clientA, data.home, "AAAAAAAA-0000-4000-8000-000000000032", "PPD", file(), "linked", nil)
	// Un complemento ligado a un depósito de 100,000: 50,000 a la primera PPD, 16,000 a la segunda y
	// 34,000 a una factura que no está en Konto.
	transfer := income(100000)
	const insertOldPayment = `
		INSERT INTO cfdi_documents (
			client_id, space_id, uuid, version, kind, issuer_rfc, receiver_rfc, issue_date, currency,
			payment_date, payment_currency, payment_amount_cents, file_id, direction, status, transaction_id
		)
		VALUES ($1, $2, 'AAAAAAAA-0000-4000-8000-000000000033', '4.0', 'P', 'ROPR800101ZZ9', 'CLI900101ZZ8', '2026-12-01',
			'XXX', '2026-11-30', 'MXN', 100000, $3, 'issued', 'linked', $4)
		RETURNING id::text`
	payment := ownerValue[string](t, database, insertOldPayment, data.clientA, data.home, file(), transfer)
	const insertOldLine = `
		INSERT INTO cfdi_payments (
			client_id, space_id, payment_document_id, position, related_uuid, related_document_id, payment_date,
			currency, installment, previous_balance_cents, paid_cents, balance_cents
		)
		VALUES ($1, $2, $3, $4, $5, $6, '2026-11-30', 'MXN', 1, $7, $8, $9)`
	ownerExec(t, database, insertOldLine, data.clientA, data.home, payment, 1, "AAAAAAAA-0000-4000-8000-000000000031", partial, 116000, 50000, 66000)
	ownerExec(t, database, insertOldLine, data.clientA, data.home, payment, 2, "AAAAAAAA-0000-4000-8000-000000000032", short, 16000, 16000, 0)
	ownerExec(t, database, insertOldLine, data.clientA, data.home, payment, 3, "AAAAAAAA-0000-4000-8000-000000000039", nil, 34000, 34000, 0)

	finishMigrations(t, database)

	const readLinks = `
		SELECT string_agg(
			concat_ws(':', coalesce(l.document_id::text, '-'), l.transaction_id, l.applied_cents, l.transaction_cents, l.source),
			' ' ORDER BY l.source DESC, l.applied_cents DESC
		)
		FROM cfdi_links l`
	want := strings.Join([]string{
		pue + ":" + deposit + ":116000:115000:manual",
		partial + ":" + transfer + ":50000:50000:complement",
		"-:" + transfer + ":34000:34000:complement",
		short + ":" + transfer + ":16000:16000:complement",
	}, " ")
	if got := ownerValue[string](t, database, readLinks); got != want {
		t.Errorf("las ligas migradas no son las esperadas:\n got %s\nwant %s", got, want)
	}
	statuses := map[string]string{pue: "linked", partial: "partial", short: "partial", payment: "linked"}
	for document, wantStatus := range statuses {
		if got := cfdiStatus(t, database, document); got != wantStatus {
			t.Errorf("el CFDI %s debía quedar %s y quedó %s", document, wantStatus, got)
		}
	}
	const readPayments = `
		SELECT string_agg(
			concat_ws(':', payment_number, payment_currency, payment_amount_cents, payment_exchange_rate::text, equivalence::text),
			' ' ORDER BY position
		)
		FROM cfdi_payments`
	wantPayments := "1:MXN:100000:1.000000:1.0000000000 1:MXN:100000:1.000000:1.0000000000 1:MXN:100000:1.000000:1.0000000000"
	if got := ownerValue[string](t, database, readPayments); got != wantPayments {
		t.Errorf("los pagos migrados no guardaron su Pago:\n got %s\nwant %s", got, wantPayments)
	}
}

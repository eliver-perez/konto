package db_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/testdb"
)

// Pruebas de las tablas de CFDI (migración 0011, D-076): los RFC del espacio los administra su
// Titular, un CFDI es dato del espacio, un UUID está una vez por espacio, los XML no se borran y
// las reglas de la liga con los movimientos.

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

// TestCFDILinkRules comprueba las reglas de la liga: ligar a un movimiento deja el CFDI «ligado»,
// un movimiento se liga con un solo CFDI, sin sentido no se liga, una PPD puede quedar ligada por
// sus complementos sin movimiento, al borrar el movimiento el CFDI se suelta y no se liga uno
// borrado ni uno de otro espacio (KT012).
func TestCFDILinkRules(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	transaction := ownerValue[string](t, database, insertExpense+` RETURNING id::text`, data.clientA, data.home, data.cash, data.groceries)
	pue := newCFDI(t, database, data, "AAAAAAAA-0000-4000-8000-000000000010", "PUE", "received", "pending")
	other := newCFDI(t, database, data, "AAAAAAAA-0000-4000-8000-000000000011", "PUE", "received", "pending")
	unknown := newCFDI(t, database, data, "AAAAAAAA-0000-4000-8000-000000000012", "PUE", nil, "pending")
	ppd := newCFDI(t, database, data, "AAAAAAAA-0000-4000-8000-000000000013", "PPD", "issued", "pending")

	const link = `
		UPDATE cfdi_documents
		SET
			transaction_id = $2,
			status = $3
		WHERE id = $1`
	if _, err := run(database, data.clientA, data.memberA, link, pue, transaction, "pending"); db.ErrorCode(err) != stateCheck {
		t.Errorf("un CFDI con movimiento debía estar ligado: %v", err)
	}
	if _, err := run(database, data.clientA, data.memberA, link, pue, transaction, "linked"); err != nil {
		t.Fatalf("el Editor debía ligar el CFDI a un movimiento que no capturó: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, link, other, transaction, "linked"); db.ErrorCode(err) != stateUnique {
		t.Errorf("un movimiento no debía ligarse con dos CFDI: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, link, unknown, nil, "linked"); db.ErrorCode(err) != stateCheck {
		t.Errorf("una factura PUE no debía quedar ligada sin movimiento: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, `UPDATE cfdi_documents SET status = 'linked' WHERE id = $1`, ppd); err != nil {
		t.Errorf("una factura PPD saldada debía poder quedar ligada sin movimiento: %v", err)
	}
	second := ownerValue[string](t, database, insertExpense+` RETURNING id::text`, data.clientA, data.home, data.cash, data.groceries)
	if _, err := run(database, data.clientA, data.ownerA, link, unknown, second, "linked"); db.ErrorCode(err) != stateCheck {
		t.Errorf("un CFDI sin sentido no debía ligarse: %v", err)
	}

	// Al borrar el movimiento, el CFDI vuelve a pendiente.
	if _, err := run(database, data.clientA, data.ownerA, `UPDATE transactions SET deleted_at = now() WHERE id = $1`, transaction); err != nil {
		t.Fatalf("la Titular debía borrar el movimiento: %v", err)
	}
	status := ownerValue[string](t, database, `
		SELECT status || ':' || coalesce(transaction_id::text, '-')
		FROM cfdi_documents
		WHERE id = $1`, pue)
	if status != "pending:-" {
		t.Errorf("al borrar el movimiento, el CFDI debía soltarse y quedar pendiente: %s", status)
	}

	// No se liga un movimiento borrado ni uno de otro espacio, aunque quien liga pueda verlo.
	if _, err := run(database, data.clientA, data.ownerA, link, other, transaction, "linked"); db.ErrorCode(err) != "KT012" {
		t.Errorf("un CFDI no debía ligarse con un movimiento borrado: %v", err)
	}
	businessCash := spaceValue(t, database, `SELECT id::text FROM accounts WHERE space_id = $1 AND kind = 'cash'`, data.business)
	businessGroceries := spaceValue(t, database, `SELECT id::text FROM categories WHERE space_id = $1 AND name = 'Supermercado'`, data.business)
	elsewhere := ownerValue[string](t, database, insertExpense+` RETURNING id::text`, data.clientA, data.business, businessCash, businessGroceries)
	if _, err := run(database, data.clientA, data.ownerA, link, other, elsewhere, "linked"); db.ErrorCode(err) != "KT012" {
		t.Errorf("un CFDI no debía ligarse con un movimiento de otro espacio: %v", err)
	}
}

// TestCFDIPaymentSettlement comprueba konto_cfdi_settled: una factura PPD sin pagos no está
// saldada; con un pago parcial tampoco; con el saldo en cero, sí, salvo que se ignore el
// complemento. Al borrar el movimiento que se
// ligó a mano a una PPD saldada, la factura sigue ligada por sus complementos.
func TestCFDIPaymentSettlement(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	invoice := newCFDI(t, database, data, "AAAAAAAA-0000-4000-8000-000000000020", "PPD", "issued", "pending")
	file := insertCFDIFile(t, database, data, data.home)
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
		VALUES ($1, $2, 'AAAAAAAA-0000-4000-8000-000000000021', '4.0', 'P', 'ROPR800101ZZ9', 'CLI900101ZZ8',
			'2026-12-01', 'XXX', '2026-11-30', 'MXN', 116000, $3, 'issued')
		RETURNING id::text`
	payment := ownerValue[string](t, database, insertPaymentDocument, data.clientA, data.home, file)

	settled := func() bool {
		t.Helper()
		var result bool
		err := asUser(database, data.clientA, data.memberA, func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT konto_cfdi_settled($1, 116000)`, invoice).Scan(&result)
		})
		if err != nil {
			t.Fatalf("no se pudo revisar si la factura está saldada: %v", err)
		}
		return result
	}
	if settled() {
		t.Error("una factura sin pagos no debía estar saldada")
	}
	const insertPayment = `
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
			balance_cents
		)
		VALUES ($1, $2, $3, $4, 'AAAAAAAA-0000-4000-8000-000000000020', $5, '2026-11-30', 'MXN', $4, $6, $7, $8)`
	if _, err := run(database, data.clientA, data.memberA, insertPayment, data.clientA, data.home, payment, 1, invoice, 116000, 50000, 66000); err != nil {
		t.Fatalf("el Editor debía registrar el pago: %v", err)
	}
	if settled() {
		t.Error("con un pago parcial la factura no debía estar saldada")
	}
	if _, err := run(database, data.clientA, data.memberA, insertPayment, data.clientA, data.home, payment, 2, invoice, 66000, 66000, 0); err != nil {
		t.Fatalf("el Editor debía registrar el segundo pago: %v", err)
	}
	if !settled() {
		t.Error("con el saldo en cero la factura debía estar saldada")
	}
	// Un complemento ignorado (cancelado o ajeno) no salda la factura.
	ownerExec(t, database, `UPDATE cfdi_documents SET status = 'ignored' WHERE id = $1`, payment)
	if settled() {
		t.Error("con su complemento ignorado la factura no debía estar saldada")
	}
	ownerExec(t, database, `UPDATE cfdi_documents SET status = 'pending' WHERE id = $1`, payment)

	// Ligada a mano a un movimiento que luego se borra: sigue ligada por sus complementos.
	transaction := ownerValue[string](t, database, `
		INSERT INTO transactions (client_id, space_id, account_id, date, direction, amount_cents, type, category_id, source, status)
		VALUES ($1, $2, $3, '2026-11-30', 'in', 116000, 'income', $4, 'manual', 'confirmed')
		RETURNING id::text`, data.clientA, data.home, data.cash, data.salary)
	ownerExec(t, database, `UPDATE cfdi_documents SET transaction_id = $2, status = 'linked' WHERE id = $1`, invoice, transaction)
	if _, err := run(database, data.clientA, data.ownerA, `UPDATE transactions SET deleted_at = now() WHERE id = $1`, transaction); err != nil {
		t.Fatalf("la Titular debía borrar el movimiento: %v", err)
	}
	status := ownerValue[string](t, database, `
		SELECT status || ':' || coalesce(transaction_id::text, '-')
		FROM cfdi_documents
		WHERE id = $1`, invoice)
	if status != "linked:-" {
		t.Errorf("la PPD saldada debía seguir ligada por sus complementos: %s", status)
	}
}

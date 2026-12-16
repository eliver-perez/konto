package db_test

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/testdb"
)

// Pruebas de las tablas de cuentas y movimientos (migración 0006, D-037): datos iniciales de
// cada espacio, quién ve y quién cambia cada cosa, y las reglas de integridad que quedan en la
// base aunque la aplicación se equivoque.

// ledgerFixture son los datos de las pruebas de movimientos: los espacios de seedSpaces y, en
// «Casa», lo necesario para capturar.
type ledgerFixture struct {
	spaceFixture
	// cash es la cuenta Efectivo de «Casa»; card, una tarjeta de crédito de «Casa» con el
	// plástico titular de Ana (plastic).
	cash    string
	card    string
	plastic string
	// groceries es la categoría de gasto «Supermercado» de «Casa» y salary la de ingreso
	// «Sueldo u honorarios».
	groceries string
	salary    string
	// ana es la persona de la titular en «Casa».
	ana string
	// foreignCash y foreignGroceries son la cuenta Efectivo y «Supermercado» de «Casa B».
	foreignCash      string
	foreignGroceries string
}

// spaceValue lee con el rol dueño un identificador de un espacio.
func spaceValue(t *testing.T, database *testdb.Database, query string, space string) string {
	t.Helper()
	return ownerValue[string](t, database, query, space)
}

// seedLedger prepara, con el rol dueño, una tarjeta con su plástico en «Casa» y lee los
// identificadores que usan las pruebas.
func seedLedger(t *testing.T, database *testdb.Database) ledgerFixture {
	t.Helper()
	data := ledgerFixture{spaceFixture: seedSpaces(t, database)}
	const cash = `SELECT id::text FROM accounts WHERE space_id = $1 AND kind = 'cash'`
	const groceries = `SELECT id::text FROM categories WHERE space_id = $1 AND name = 'Supermercado'`
	data.cash = spaceValue(t, database, cash, data.home)
	data.groceries = spaceValue(t, database, groceries, data.home)
	data.salary = spaceValue(t, database, `SELECT id::text FROM categories WHERE space_id = $1 AND name = 'Sueldo u honorarios'`, data.home)
	data.ana = spaceValue(t, database, `SELECT id::text FROM people WHERE space_id = $1 AND name = 'Ana'`, data.home)
	data.foreignCash = spaceValue(t, database, cash, data.foreign)
	data.foreignGroceries = spaceValue(t, database, groceries, data.foreign)

	// El efectivo de cada espacio nace con inicio de hoy. Se adelanta para que quepan los
	// movimientos de fecha fija de las pruebas: la base rechaza un movimiento antes del inicio
	// de su cuenta (D-058).
	const backdateCash = `
		UPDATE accounts
		SET opening_date = '2026-01-01'
		WHERE kind = 'cash'`
	if err := ownerTry(database, backdateCash); err != nil {
		t.Fatalf("no se pudo adelantar el inicio del efectivo: %v", err)
	}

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
		VALUES ($1, $2, 'credit_card', 'Tarjeta oro', 'MXN', '2026-01-01', 'blue', 5000000, 15, 'days_after_statement', 20)
		RETURNING id::text`
	data.card = ownerValue[string](t, database, insertCard, data.clientA, data.home)
	const insertPlastic = `
		INSERT INTO card_plastics (
			client_id,
			space_id,
			account_id,
			person_id,
			last4,
			is_additional
		)
		VALUES ($1, $2, $3, $4, '1234', false)
		RETURNING id::text`
	data.plastic = ownerValue[string](t, database, insertPlastic, data.clientA, data.home, data.card, data.ana)
	return data
}

// insertExpense es la sentencia con la que las pruebas capturan un gasto de 100 pesos.
const insertExpense = `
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
		status
	)
	VALUES ($1, $2, $3, '2026-12-01', 'OXXO', 'out', 10000, 'expense', $4, 'manual', 'confirmed')`

// ownerTry ejecuta una sentencia con el rol dueño y devuelve su error.
func ownerTry(database *testdb.Database, statement string, arguments ...any) error {
	_, err := database.Owner.Pool().Exec(context.Background(), statement, arguments...)
	return err
}

// visibleSpaces devuelve, ordenados, los espacios de las filas de una tabla que ve el usuario
// del alcance.
func visibleSpaces(t *testing.T, database *testdb.Database, clientID string, userID string, table string) []string {
	t.Helper()
	spaces := []string{}
	err := asUser(database, clientID, userID, func(tx pgx.Tx) error {
		query := "SELECT DISTINCT space_id::text FROM " + pgx.Identifier{table}.Sanitize() + " ORDER BY 1"
		rows, err := tx.Query(context.Background(), query)
		if err != nil {
			return err
		}
		spaces, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", table, err)
	}
	return spaces
}

// TestSpacesStartWithTheirDefaults comprueba los datos iniciales de la sección 7.10: cada
// espacio, los que ya existían y los nuevos, tiene sus categorías y su cuenta Efectivo, y la
// aplicación no puede volver a sembrarlos por su cuenta.
func TestSpacesStartWithTheirDefaults(t *testing.T) {
	database := testdb.New(t)
	data := seedSpaces(t, database)

	const summary = `
		SELECT
			count(*) FILTER (WHERE kind = 'expense' AND NOT is_system),
			count(*) FILTER (WHERE kind = 'expense' AND NOT is_system AND parent_id IS NULL),
			count(*) FILTER (WHERE is_system),
			count(*) FILTER (WHERE kind = 'income')
		FROM categories
		WHERE space_id = $1`
	for _, space := range []string{data.home, data.archived, data.foreign} {
		var expense, groups, system, income int
		err := database.Owner.Pool().QueryRow(context.Background(), summary, space).Scan(&expense, &groups, &system, &income)
		if err != nil {
			t.Fatal(err)
		}
		if expense != 34 || groups != 16 || system != 3 || income != 5 {
			t.Errorf("el espacio %s debía tener 34 categorías de gasto (16 grupos), 3 de sistema y 5 de ingreso, y tiene %d (%d), %d y %d",
				space, expense, groups, system, income)
		}
		const cash = `
			SELECT count(*)
			FROM accounts
			WHERE space_id = $1
			  AND kind = 'cash'
			  AND name = 'Efectivo'
			  AND currency = 'MXN'
			  AND opening_balance_cents = 0`
		if ownerValue[int](t, database, cash, space) != 1 {
			t.Errorf("el espacio %s debía tener su cuenta Efectivo en pesos", space)
		}
	}
	const keys = `
		SELECT string_agg(system_key, ',' ORDER BY system_key)
		FROM categories
		WHERE space_id = $1`
	if got := ownerValue[string](t, database, keys, data.home); got != "interest_fees,uncategorized,unrecorded" {
		t.Errorf("faltan categorías de sistema: %q", got)
	}

	// Un espacio que crea la titular con su alcance también nace con sus datos, a su nombre.
	created := db.NewID()
	_, err := run(database, data.clientA, data.ownerA, `INSERT INTO spaces (id, client_id, name) VALUES ($1, $2, 'Rancho')`, created, data.clientA)
	if err != nil {
		t.Fatal(err)
	}
	const byOwner = `SELECT count(*) FROM categories WHERE space_id = $1 AND created_by = $2`
	if ownerValue[int](t, database, byOwner, created, data.ownerA) != 42 {
		t.Error("el espacio nuevo debía nacer con sus 42 categorías, creadas a nombre de la titular")
	}

	// Sembrar otra vez no duplica nada, y la aplicación no puede llamar a la función.
	ownerExec(t, database, `SELECT konto_seed_space($1)`, data.home)
	if ownerValue[int](t, database, `SELECT count(*) FROM categories WHERE space_id = $1`, data.home) != 42 {
		t.Error("sembrar un espacio que ya tiene categorías no debía agregar nada")
	}
	if _, err := run(database, data.clientA, data.ownerA, `SELECT konto_seed_space($1)`, data.home); sqlState(err) != stateDenied {
		t.Errorf("la aplicación no debía poder sembrar un espacio: %v", err)
	}
}

// TestLedgerRowsAreVisibleOnlyWithRole comprueba que cada tabla del espacio muestra solo las
// filas de los espacios donde el usuario tiene rol, y que la plataforma no ve ninguna.
func TestLedgerRowsAreVisibleOnlyWithRole(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	// Un gasto en cada espacio, el archivado incluido.
	const cash = `SELECT id::text FROM accounts WHERE space_id = $1 AND kind = 'cash'`
	const groceries = `SELECT id::text FROM categories WHERE space_id = $1 AND name = 'Supermercado'`
	for space, client := range map[string]string{data.home: data.clientA, data.business: data.clientA, data.archived: data.clientA, data.foreign: data.clientB} {
		ownerExec(t, database, insertExpense, client, space, spaceValue(t, database, cash, space), spaceValue(t, database, groceries, space))
	}

	tables := []string{"accounts", "categories", "transactions"}
	cases := []struct {
		name   string
		client string
		user   string
		want   []string
	}{
		{"la titular del cliente A", data.clientA, data.ownerA, sorted(data.home, data.business, data.archived)},
		{"un Editor y Lector, sin el espacio archivado", data.clientA, data.memberA, sorted(data.home, data.business)},
		{"una Titular por rol de un solo espacio", data.clientA, data.carla, sorted(data.business)},
		{"el titular del cliente B", data.clientB, data.ownerB, sorted(data.foreign)},
		{"un alcance con el cliente de otro", data.clientB, data.ownerA, sorted()},
	}
	for _, test := range cases {
		for _, table := range tables {
			if got := visibleSpaces(t, database, test.client, test.user, table); !slices.Equal(got, test.want) {
				t.Errorf("%s en %s: debía ver %v y ve %v", test.name, table, test.want, got)
			}
		}
	}
	if got := visibleSpaces(t, database, data.clientA, data.ownerA, "card_plastics"); !slices.Equal(got, sorted(data.home)) {
		t.Errorf("la titular debía ver el plástico de «Casa»: %v", got)
	}
	if got := visibleSpaces(t, database, data.clientA, data.carla, "card_plastics"); len(got) != 0 {
		t.Errorf("sin rol en «Casa» no se ven sus plásticos: %v", got)
	}

	// La plataforma no ve nada de los espacios, pero sí los catálogos.
	err := database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
		for _, table := range append(tables, "card_plastics") {
			if count := countRows(t, tx, table); count != 0 {
				t.Errorf("la plataforma no debía ver filas de %s y ve %d", table, count)
			}
		}
		if countRows(t, tx, "banks") != 20 || countRows(t, tx, "currencies") != 4 {
			t.Error("la plataforma debía ver los catálogos completos")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// sorted devuelve los textos ordenados, para comparar listas de espacios.
func sorted(values ...string) []string {
	list := append([]string{}, values...)
	slices.Sort(list)
	return list
}

// TestOnlyTheSpaceOwnerConfiguresIt comprueba que las cuentas, plásticos, categorías, reglas,
// fuentes de ingreso y tipos de cambio solo los da de alta o cambia el Titular del espacio.
func TestOnlyTheSpaceOwnerConfiguresIt(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)

	inserts := map[string]struct {
		statement string
		arguments func(client string, space string) []any
	}{
		"una cuenta": {
			`INSERT INTO accounts (client_id, space_id, kind, name, currency, opening_date, color)
			 VALUES ($1, $2, 'debit', 'Nómina', 'MXN', '2026-01-01', 'teal')`,
			func(client string, space string) []any { return []any{client, space} },
		},
		"una categoría": {
			`INSERT INTO categories (client_id, space_id, name, kind, color) VALUES ($1, $2, 'Bebé', 'expense', 'pink')`,
			func(client string, space string) []any { return []any{client, space} },
		},
		"una fuente de ingreso": {
			`INSERT INTO income_sources (client_id, space_id, name, frequency) VALUES ($1, $2, 'Sueldo', 'biweekly')`,
			func(client string, space string) []any { return []any{client, space} },
		},
		"un tipo de cambio": {
			`INSERT INTO exchange_rates (client_id, space_id, currency, rate_date, rate) VALUES ($1, $2, 'USD', '2026-12-01', 17.5)`,
			func(client string, space string) []any { return []any{client, space} },
		},
		"una regla": {
			`INSERT INTO categorization_rules (client_id, space_id, match_type, pattern, category_id, priority, created_from)
			 VALUES ($1, $2, 'contains', 'OXXO', $3, 10, 'manual')`,
			func(client string, space string) []any {
				category := spaceValue(t, database, `SELECT id::text FROM categories WHERE space_id = $1 AND name = 'Supermercado'`, space)
				return []any{client, space, category}
			},
		},
	}
	for name, insert := range inserts {
		// El Editor de «Casa» no puede.
		if _, err := run(database, data.clientA, data.memberA, insert.statement, insert.arguments(data.clientA, data.home)...); sqlState(err) != stateDenied {
			t.Errorf("un Editor no debía dar de alta %s: %v", name, err)
		}
		// La Titular de «Negocio» no puede en «Casa», donde no tiene rol.
		if _, err := run(database, data.clientA, data.carla, insert.statement, insert.arguments(data.clientA, data.home)...); sqlState(err) != stateDenied {
			t.Errorf("sin rol en el espacio no se debía dar de alta %s: %v", name, err)
		}
		// La titular sí, y la Titular de «Negocio» en el suyo.
		if _, err := run(database, data.clientA, data.ownerA, insert.statement, insert.arguments(data.clientA, data.home)...); err != nil {
			t.Errorf("la titular debía poder dar de alta %s: %v", name, err)
		}
		if _, err := run(database, data.clientA, data.carla, insert.statement, insert.arguments(data.clientA, data.business)...); err != nil {
			t.Errorf("una Titular por rol debía poder dar de alta %s en su espacio: %v", name, err)
		}
	}
	plastic := `INSERT INTO card_plastics (client_id, space_id, account_id, person_id, is_additional) VALUES ($1, $2, $3, $4, true)`
	if _, err := run(database, data.clientA, data.memberA, plastic, data.clientA, data.home, data.card, data.ana); sqlState(err) != stateDenied {
		t.Errorf("un Editor no debía dar de alta un plástico: %v", err)
	}

	// Cambios del Editor: no tocan nada. Los del Titular sí.
	changes := []string{
		`UPDATE accounts SET name = 'Cartera' WHERE id = '` + data.cash + `'`,
		`UPDATE categories SET name = 'Súper' WHERE id = '` + data.groceries + `'`,
		`UPDATE card_plastics SET label = 'Mía' WHERE id = '` + data.plastic + `'`,
		`DELETE FROM categorization_rules WHERE space_id = '` + data.home + `'`,
		`DELETE FROM exchange_rates WHERE space_id = '` + data.home + `'`,
	}
	for _, change := range changes {
		if affected, err := run(database, data.clientA, data.memberA, change); err != nil || affected != 0 {
			t.Errorf("un Editor no debía cambiar la configuración (%s): %d filas, error %v", change, affected, err)
		}
		if affected, err := run(database, data.clientA, data.ownerA, change); err != nil || affected != 1 {
			t.Errorf("la titular debía poder cambiar la configuración (%s): %d filas, error %v", change, affected, err)
		}
	}

	// Ni el Titular mueve una cuenta a otro espacio, ni cambia su clase o su moneda, ni la
	// clave de una categoría de sistema.
	forbidden := []string{
		`UPDATE accounts SET space_id = '` + data.business + `' WHERE id = '` + data.cash + `'`,
		`UPDATE accounts SET kind = 'debit' WHERE id = '` + data.cash + `'`,
		`UPDATE accounts SET currency = 'USD' WHERE id = '` + data.cash + `'`,
		`UPDATE categories SET system_key = 'uncategorized' WHERE space_id = '` + data.home + `' AND system_key = 'unrecorded'`,
		`DELETE FROM accounts WHERE id = '` + data.cash + `'`,
		`DELETE FROM categories WHERE id = '` + data.groceries + `'`,
	}
	for _, change := range forbidden {
		if _, err := run(database, data.clientA, data.ownerA, change); sqlState(err) != stateDenied {
			t.Errorf("la base debía negar el permiso (%s): %v", change, err)
		}
	}
}

// TestTransactionsFollowTheirAuthor comprueba quién captura y quién cambia movimientos: el
// Titular y el Editor capturan; el Editor solo cambia lo suyo; el Lector solo ve; nadie borra.
func TestTransactionsFollowTheirAuthor(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)

	// El Lector de «Negocio» no captura.
	businessCash := spaceValue(t, database, `SELECT id::text FROM accounts WHERE space_id = $1 AND kind = 'cash'`, data.business)
	businessGroceries := spaceValue(t, database, `SELECT id::text FROM categories WHERE space_id = $1 AND name = 'Supermercado'`, data.business)
	if _, err := run(database, data.clientA, data.memberA, insertExpense, data.clientA, data.business, businessCash, businessGroceries); sqlState(err) != stateDenied {
		t.Errorf("un Lector no debía capturar: %v", err)
	}

	// El Editor y la titular capturan en «Casa»; cada movimiento queda a nombre de quien lo capturó.
	if _, err := run(database, data.clientA, data.memberA, insertExpense, data.clientA, data.home, data.cash, data.groceries); err != nil {
		t.Fatalf("un Editor debía poder capturar: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, insertExpense, data.clientA, data.home, data.cash, data.groceries); err != nil {
		t.Fatalf("la titular debía poder capturar: %v", err)
	}
	const byAuthor = `SELECT id::text FROM transactions WHERE created_by = $1`
	mine := ownerValue[string](t, database, byAuthor, data.memberA)
	theirs := ownerValue[string](t, database, byAuthor, data.ownerA)
	// Nadie captura a nombre de otro.
	impersonate := `INSERT INTO transactions (client_id, space_id, account_id, date, direction, amount_cents, type, category_id, source, status, created_by)
		VALUES ($1, $2, $3, '2026-12-01', 'out', 100, 'expense', $4, 'manual', 'confirmed', $5)`
	if _, err := run(database, data.clientA, data.memberA, impersonate, data.clientA, data.home, data.cash, data.groceries, data.ownerA); sqlState(err) != stateDenied {
		t.Errorf("nadie debía poder capturar a nombre de otro: %v", err)
	}

	edit := `UPDATE transactions SET notes = 'cambio' WHERE id = $1`
	if affected, err := run(database, data.clientA, data.memberA, edit, mine); err != nil || affected != 1 {
		t.Errorf("el Editor debía poder cambiar lo que capturó: %d, %v", affected, err)
	}
	if affected, err := run(database, data.clientA, data.memberA, edit, theirs); err != nil || affected != 0 {
		t.Errorf("el Editor no debía cambiar lo que capturó otro: %d, %v", affected, err)
	}
	if affected, err := run(database, data.clientA, data.ownerA, edit, mine); err != nil || affected != 1 {
		t.Errorf("la titular debía poder cambiar lo que capturó el Editor: %d, %v", affected, err)
	}
	// El cambio de la titular no le quita la autoría al Editor.
	if ownerValue[string](t, database, `SELECT created_by::text FROM transactions WHERE id = $1`, mine) != data.memberA {
		t.Error("cambiar un movimiento no debía cambiar quién lo capturó")
	}
	softDelete := `UPDATE transactions SET deleted_at = now() WHERE id = $1`
	if affected, err := run(database, data.clientA, data.memberA, softDelete, theirs); err != nil || affected != 0 {
		t.Errorf("el Editor no debía borrar lo que capturó otro: %d, %v", affected, err)
	}
	if affected, err := run(database, data.clientA, data.memberA, softDelete, mine); err != nil || affected != 1 {
		t.Errorf("el Editor debía poder borrar lo suyo: %d, %v", affected, err)
	}

	for _, statement := range []string{
		`DELETE FROM transactions WHERE id = '` + theirs + `'`,
		`UPDATE transactions SET space_id = '` + data.business + `' WHERE id = '` + theirs + `'`,
		`UPDATE transactions SET source = 'statement' WHERE id = '` + theirs + `'`,
		`UPDATE transactions SET created_by = '` + data.memberA + `' WHERE id = '` + theirs + `'`,
	} {
		if _, err := run(database, data.clientA, data.ownerA, statement); sqlState(err) != stateDenied {
			t.Errorf("la base debía negar el permiso (%s): %v", statement, err)
		}
	}
}

// TestTransactionIntegrity comprueba las reglas de integridad de un movimiento que quedan en la
// base: todo lo que usa es de su espacio, su categoría es del tipo que corresponde y las patas
// de una transferencia van juntas.
func TestTransactionIntegrity(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)

	const insert = `
		INSERT INTO transactions (
			client_id,
			space_id,
			account_id,
			date,
			direction,
			amount_cents,
			type,
			category_id,
			plastic_id,
			source,
			status
		)
		VALUES ($1, $2, $3, '2026-12-01', $4, 10000, $5, $6, $7, 'manual', 'confirmed')`
	cases := []struct {
		name      string
		account   string
		direction string
		kind      string
		category  any
		plastic   any
		state     string
	}{
		{"un gasto con una categoría de ingreso", data.cash, "out", "expense", data.salary, nil, stateForeignKey},
		{"un ingreso con una categoría de gasto", data.cash, "in", "income", data.groceries, nil, stateForeignKey},
		{"una cuenta de otro espacio", data.foreignCash, "out", "expense", data.groceries, nil, stateForeignKey},
		{"una categoría de otro espacio", data.cash, "out", "expense", data.foreignGroceries, nil, stateForeignKey},
		{"un plástico de otra cuenta", data.cash, "out", "expense", data.groceries, data.plastic, stateForeignKey},
		{"un gasto que entra", data.cash, "in", "expense", data.groceries, nil, stateCheck},
		{"una transferencia sin transferencia", data.cash, "out", "transfer", nil, nil, stateCheck},
	}
	for _, test := range cases {
		err := ownerTry(database, insert, data.clientA, data.home, test.account, test.direction, test.kind, test.category, test.plastic)
		if sqlState(err) != test.state {
			t.Errorf("%s: se esperaba el error %s y llegó %v", test.name, test.state, err)
		}
	}
	// Un cargo a la tarjeta con su plástico sí.
	if err := ownerTry(database, insert, data.clientA, data.home, data.card, "out", "expense", data.groceries, data.plastic); err != nil {
		t.Errorf("un cargo a la tarjeta con su plástico debía guardarse: %v", err)
	}

	// Transferencias: se revisan al confirmar la transacción.
	ctx := context.Background()
	const insertTransfer = `INSERT INTO transfers (id, client_id, space_id, kind) VALUES ($1, $2, $3, $4)`
	const insertLeg = `
		INSERT INTO transactions (
			client_id,
			space_id,
			account_id,
			date,
			direction,
			amount_cents,
			type,
			source,
			status,
			transfer_id
		)
		VALUES ($1, $2, $3, '2026-12-01', $4, 50000, $5, 'manual', 'confirmed', $6)`
	transfer := func(kind string, legType string, legs [][2]string, afterwards ...string) error {
		tx, err := database.Owner.Pool().Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(ctx) }()
		id := db.NewID()
		if _, err := tx.Exec(ctx, insertTransfer, id, data.clientA, data.home, kind); err != nil {
			return err
		}
		for _, leg := range legs {
			if _, err := tx.Exec(ctx, insertLeg, data.clientA, data.home, leg[0], leg[1], legType, id); err != nil {
				return err
			}
		}
		for _, statement := range afterwards {
			if _, err := tx.Exec(ctx, statement, id); err != nil {
				return err
			}
		}
		return tx.Commit(ctx)
	}
	complete := [][2]string{{data.cash, "out"}, {data.card, "in"}}
	if err := transfer("card_payment", "card_payment", complete); err != nil {
		t.Errorf("un pago de tarjeta con sus dos patas debía guardarse: %v", err)
	}
	broken := []struct {
		name       string
		kind       string
		legType    string
		legs       [][2]string
		afterwards []string
	}{
		{"sin patas", "transfer", "transfer", nil, nil},
		{"con una sola pata", "transfer", "transfer", [][2]string{{data.cash, "out"}}, nil},
		{"con las dos patas en la misma cuenta", "transfer", "transfer", [][2]string{{data.cash, "out"}, {data.cash, "in"}}, nil},
		{"con un tipo que no es el de su clase", "card_payment", "transfer", complete, nil},
		{"con una sola pata borrada", "card_payment", "card_payment", complete,
			[]string{`UPDATE transactions SET deleted_at = now() WHERE transfer_id = $1 AND direction = 'out'`}},
	}
	for _, test := range broken {
		if err := transfer(test.kind, test.legType, test.legs, test.afterwards...); sqlState(err) != stateCheck && sqlState(err) != stateUnique {
			t.Errorf("una transferencia %s no debía guardarse: %v", test.name, err)
		}
	}
	deleteBoth := `UPDATE transactions SET deleted_at = now() WHERE transfer_id = $1`
	if err := transfer("card_payment", "card_payment", complete, deleteBoth); err != nil {
		t.Errorf("las dos patas borradas juntas debían guardarse: %v", err)
	}
}

// TestCatalogsAreReadOnlyForClients comprueba que bancos y monedas los lee cualquier sesión de
// un cliente y solo los cambia la plataforma.
func TestCatalogsAreReadOnlyForClients(t *testing.T) {
	database := testdb.New(t)
	data := seedSpaces(t, database)

	err := asUser(database, data.clientA, data.memberA, func(tx pgx.Tx) error {
		if countRows(t, tx, "banks") != 20 || countRows(t, tx, "currencies") != 4 {
			t.Error("un usuario de un cliente debía ver los catálogos completos")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO banks (name, short_name) VALUES ('Banco Falso', 'Falso')`,
		`INSERT INTO currencies (code, name, symbol) VALUES ('JPY', 'Yen', '¥')`,
	} {
		if _, err := run(database, data.clientA, data.ownerA, statement); sqlState(err) != stateDenied {
			t.Errorf("un cliente no debía cambiar los catálogos (%s): %v", statement, err)
		}
	}
	if affected, err := run(database, data.clientA, data.ownerA, `UPDATE banks SET active = false`); err != nil || affected != 0 {
		t.Errorf("un cliente no debía desactivar bancos: %d, %v", affected, err)
	}

	ctx := context.Background()
	err = database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO banks (name, short_name, sort_order) VALUES ('Banco Nuevo', 'Nuevo', 300)`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE currencies SET active = false WHERE code = 'CAD'`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO currencies (code, name, symbol, decimals) VALUES ('JPY', 'Yen japonés', '¥', 0)`)
		return err
	})
	if err != nil {
		t.Errorf("la plataforma debía poder cambiar los catálogos: %v", err)
	}
	if err := database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM banks`)
		return err
	}); sqlState(err) != stateDenied {
		t.Errorf("los bancos no se borran, se desactivan: %v", err)
	}
}

// TestRuleHitsAndCategoryLevels comprueba el contador de las reglas, que puede sumar quien
// captura en el espacio y nadie más, y los dos niveles de categorías.
func TestRuleHitsAndCategoryLevels(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)

	const insertRule = `
		INSERT INTO categorization_rules (client_id, space_id, match_type, pattern, category_id, priority, created_from)
		VALUES ($1, $2, 'contains', 'OXXO', $3, 10, 'manual')
		RETURNING id::text`
	rule := ownerValue[string](t, database, insertRule, data.clientA, data.home, data.groceries)
	const hit = `SELECT konto_count_rule_hit($1)`
	for _, who := range []struct {
		name string
		user string
	}{{"el Editor", data.memberA}, {"la titular", data.ownerA}, {"alguien sin rol en el espacio", data.carla}} {
		if _, err := run(database, data.clientA, who.user, hit, rule); err != nil {
			t.Errorf("%s: sumar al contador no debía fallar: %v", who.name, err)
		}
	}
	if hits := ownerValue[int](t, database, `SELECT hits FROM categorization_rules WHERE id = $1`, rule); hits != 2 {
		t.Errorf("solo quienes capturan en el espacio debían sumar al contador: %d", hits)
	}

	// Dos niveles: una subcategoría no tiene subcategorías, y una categoría con
	// subcategorías no se vuelve subcategoría.
	const child = `SELECT id::text FROM categories WHERE space_id = $1 AND name = 'Luz'`
	light := spaceValue(t, database, child, data.home)
	housing := spaceValue(t, database, `SELECT id::text FROM categories WHERE space_id = $1 AND name = 'Vivienda'`, data.home)
	services := spaceValue(t, database, `SELECT id::text FROM categories WHERE space_id = $1 AND name = 'Servicios'`, data.home)
	if _, err := run(database, data.clientA, data.ownerA,
		`INSERT INTO categories (client_id, space_id, parent_id, name, kind, color) VALUES ($1, $2, $3, 'Recibo', 'expense', 'blue')`,
		data.clientA, data.home, light); sqlState(err) != stateCheck {
		t.Errorf("una subcategoría no debía tener subcategorías: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, `UPDATE categories SET parent_id = $1 WHERE id = $2`, housing, services); sqlState(err) != stateCheck {
		t.Errorf("una categoría con subcategorías no debía volverse subcategoría: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, `UPDATE categories SET parent_id = $1 WHERE id = $2`, data.salary, light); sqlState(err) != stateForeignKey {
		t.Errorf("una subcategoría de gasto no debía colgar de una de ingreso: %v", err)
	}
	// Las de sistema no se archivan.
	if _, err := run(database, data.clientA, data.ownerA, `UPDATE categories SET archived_at = now() WHERE space_id = $1 AND system_key = 'unrecorded'`, data.home); sqlState(err) != stateCheck {
		t.Errorf("una categoría de sistema no debía archivarse: %v", err)
	}
}

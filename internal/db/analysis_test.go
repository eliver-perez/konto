package db_test

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/testdb"
)

// Pruebas de las tablas de análisis de la etapa 8 (migración 0013, D-081): series recurrentes,
// topes, avisos mandados y las funciones con las que el worker encuentra a quién avisar. Se
// escriben a mano con el rol de la aplicación para comprobar que la base no depende de que la
// aplicación revise bien los roles.

// insertSeries es la sentencia con la que las pruebas dan de alta una serie detectada de un
// comercio en una cuenta, sugerida, de 199 pesos al mes.
const insertSeries = `
	INSERT INTO recurring_series (
		client_id,
		space_id,
		merchant_key,
		account_id,
		frequency,
		typical_amount_cents,
		status,
		source
	)
	VALUES ($1, $2, $3, $4, 'monthly', 19900, 'suggested', 'detected')`

// insertBudget es la sentencia con la que las pruebas ponen un tope de 3,000 pesos al mes.
const insertBudget = `
	INSERT INTO budgets (
		client_id,
		space_id,
		category_id,
		monthly_limit_cents
	)
	VALUES ($1, $2, $3, 300000)`

// TestRecurringSeriesRules comprueba quién ve y quién cambia las series recurrentes (cualquier
// miembro las ve; solo la Titular las da de alta y las cambia; nadie las borra) y las reglas de
// integridad que quedan en la base.
func TestRecurringSeriesRules(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)

	// La titular da de alta una serie en «Casa»; el Editor no, ni Carla, que no tiene rol ahí.
	if _, err := run(database, data.clientA, data.ownerA, insertSeries, data.clientA, data.home, "NETFLIX COM", data.cash); err != nil {
		t.Fatalf("la titular debía poder dar de alta una serie: %v", err)
	}
	if _, err := run(database, data.clientA, data.memberA, insertSeries, data.clientA, data.home, "SPOTIFY", data.cash); sqlState(err) != stateDenied {
		t.Errorf("un Editor no debía dar de alta una serie: %v", err)
	}
	if _, err := run(database, data.clientA, data.carla, insertSeries, data.clientA, data.home, "SPOTIFY", data.cash); sqlState(err) != stateDenied {
		t.Errorf("sin rol en el espacio no se debía dar de alta una serie: %v", err)
	}

	// La ve cualquier miembro de «Casa»; nadie de fuera.
	if got := visibleSpaces(t, database, data.clientA, data.memberA, "recurring_series"); !slices.Equal(got, []string{data.home}) {
		t.Errorf("el Editor debía ver la serie de «Casa»: %v", got)
	}
	for name, user := range map[string][2]string{
		"Carla": {data.clientA, data.carla},
		"Beto":  {data.clientB, data.ownerB},
	} {
		if got := visible(t, database, user[0], user[1], "recurring_series"); got != 0 {
			t.Errorf("%s no debía ver series de «Casa»: %d", name, got)
		}
	}

	// Una sola serie detectada por comercio y cuenta.
	if _, err := run(database, data.clientA, data.ownerA, insertSeries, data.clientA, data.home, "NETFLIX COM", data.cash); sqlState(err) != stateUnique {
		t.Errorf("no debía haber dos series detectadas del mismo comercio y cuenta: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, insertSeries, data.clientA, data.home, "NETFLIX COM", data.card); err != nil {
		t.Errorf("el mismo comercio en otra cuenta es otra serie: %v", err)
	}

	// Reglas de integridad.
	broken := map[string]struct {
		statement string
		arguments []any
		state     string
	}{
		"detectada sin cuenta": {
			`INSERT INTO recurring_series (client_id, space_id, merchant_key, frequency, typical_amount_cents, status, source)
			 VALUES ($1, $2, 'GYM', 'monthly', 50000, 'suggested', 'detected')`,
			[]any{data.clientA, data.home}, stateCheck,
		},
		"manual sugerida": {
			`INSERT INTO recurring_series (client_id, space_id, frequency, typical_amount_cents, status, source, name)
			 VALUES ($1, $2, 'monthly', 800000, 'suggested', 'manual', 'Renta')`,
			[]any{data.clientA, data.home}, stateCheck,
		},
		"confirmada sin nombre": {
			`INSERT INTO recurring_series (client_id, space_id, frequency, typical_amount_cents, status, source)
			 VALUES ($1, $2, 'monthly', 800000, 'confirmed', 'manual')`,
			[]any{data.clientA, data.home}, stateCheck,
		},
		"frecuencia desconocida": {
			`INSERT INTO recurring_series (client_id, space_id, frequency, typical_amount_cents, status, source, name)
			 VALUES ($1, $2, 'daily', 800000, 'confirmed', 'manual', 'Renta')`,
			[]any{data.clientA, data.home}, stateCheck,
		},
		"categoría de ingreso": {
			`INSERT INTO recurring_series (client_id, space_id, frequency, typical_amount_cents, status, source, name, category_id)
			 VALUES ($1, $2, 'monthly', 800000, 'confirmed', 'manual', 'Renta', $3)`,
			[]any{data.clientA, data.home, data.salary}, stateForeignKey,
		},
		"cuenta de otro espacio": {
			`INSERT INTO recurring_series (client_id, space_id, frequency, typical_amount_cents, status, source, name, account_id)
			 VALUES ($1, $2, 'monthly', 800000, 'confirmed', 'manual', 'Renta', $3)`,
			[]any{data.clientA, data.business, data.cash}, stateForeignKey,
		},
	}
	for name, attempt := range broken {
		if _, err := run(database, data.clientA, data.ownerA, attempt.statement, attempt.arguments...); sqlState(err) != attempt.state {
			t.Errorf("%s: se esperaba el error %s y llegó %v", name, attempt.state, err)
		}
	}
	const manual = `
		INSERT INTO recurring_series (client_id, space_id, frequency, typical_amount_cents, status, source, name, category_id)
		VALUES ($1, $2, 'monthly', 800000, 'confirmed', 'manual', 'Renta', $3)`
	if _, err := run(database, data.clientA, data.ownerA, manual, data.clientA, data.home, data.groceries); err != nil {
		t.Errorf("la titular debía poder dar de alta una serie manual sin cuenta: %v", err)
	}

	// El Editor no cambia nada; la titular confirma. El comercio no cambia y nada se borra.
	const confirm = `UPDATE recurring_series SET status = 'confirmed', name = 'Netflix' WHERE merchant_key = 'NETFLIX COM'`
	if affected, err := run(database, data.clientA, data.memberA, confirm); err != nil || affected != 0 {
		t.Errorf("un Editor no debía confirmar una serie: %d filas, error %v", affected, err)
	}
	if affected, err := run(database, data.clientA, data.ownerA, confirm); err != nil || affected != 2 {
		t.Errorf("la titular debía poder confirmar sus series: %d filas, error %v", affected, err)
	}
	for _, statement := range []string{
		`UPDATE recurring_series SET merchant_key = 'OTRO'`,
		`UPDATE recurring_series SET source = 'manual'`,
		`DELETE FROM recurring_series`,
	} {
		if _, err := run(database, data.clientA, data.ownerA, statement); sqlState(err) != stateDenied {
			t.Errorf("la base debía negar el permiso (%s): %v", statement, err)
		}
	}
}

// TestBudgetRules comprueba los topes: los ve cualquier miembro, los configura la Titular, uno
// por categoría de gasto, con su porcentaje de aviso entre 1 y 99, y no se borran.
func TestBudgetRules(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)

	if _, err := run(database, data.clientA, data.memberA, insertBudget, data.clientA, data.home, data.groceries); sqlState(err) != stateDenied {
		t.Errorf("un Editor no debía poner un tope: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, insertBudget, data.clientA, data.home, data.groceries); err != nil {
		t.Fatalf("la titular debía poder poner un tope: %v", err)
	}
	if got := visibleSpaces(t, database, data.clientA, data.memberA, "budgets"); !slices.Equal(got, []string{data.home}) {
		t.Errorf("el Editor debía ver el tope de «Casa»: %v", got)
	}
	if got := visible(t, database, data.clientB, data.ownerB, "budgets"); got != 0 {
		t.Errorf("Beto no debía ver topes de otro cliente: %d", got)
	}
	if _, err := run(database, data.clientA, data.ownerA, insertBudget, data.clientA, data.home, data.groceries); sqlState(err) != stateUnique {
		t.Errorf("no debía haber dos topes de la misma categoría: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, insertBudget, data.clientA, data.home, data.salary); sqlState(err) != stateForeignKey {
		t.Errorf("un tope debía ser de una categoría de gasto: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, insertBudget, data.clientA, data.business, data.groceries); sqlState(err) != stateForeignKey {
		t.Errorf("un tope debía ser de una categoría de su espacio: %v", err)
	}

	const raise = `UPDATE budgets SET monthly_limit_cents = 400000, alert_at_percent = 90`
	if affected, err := run(database, data.clientA, data.memberA, raise); err != nil || affected != 0 {
		t.Errorf("un Editor no debía cambiar un tope: %d filas, error %v", affected, err)
	}
	if affected, err := run(database, data.clientA, data.ownerA, raise); err != nil || affected != 1 {
		t.Errorf("la titular debía poder cambiar su tope: %d filas, error %v", affected, err)
	}
	if _, err := run(database, data.clientA, data.ownerA, `UPDATE budgets SET alert_at_percent = 100`); sqlState(err) != stateCheck {
		t.Errorf("el primer aviso debía quedar abajo del 100 %%: %v", err)
	}
	for _, statement := range []string{
		`UPDATE budgets SET category_id = '` + data.groceries + `'`,
		`DELETE FROM budgets`,
	} {
		if _, err := run(database, data.clientA, data.ownerA, statement); sqlState(err) != stateDenied {
			t.Errorf("la base debía negar el permiso (%s): %v", statement, err)
		}
	}
	creator := ownerValue[string](t, database, `SELECT coalesce(created_by::text, '') FROM budgets`)
	if creator != data.ownerA {
		t.Errorf("el tope debía quedar a nombre de la titular: %q", creator)
	}
}

// TestSentAlertsAreOwn comprueba que cada destinatario anota y ve solo sus avisos mandados, en
// los espacios donde el aviso le toca, y que no se repiten.
func TestSentAlertsAreOwn(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	budget := ownerValue[string](t, database, insertBudget+` RETURNING id::text`, data.clientA, data.home, data.groceries)
	series := ownerValue[string](t, database, insertSeries+` RETURNING id::text`, data.clientA, data.home, "NETFLIX COM", data.cash)

	const budgetSent = `
		INSERT INTO budget_alerts_sent (client_id, space_id, budget_id, user_id, month, threshold)
		VALUES ($1, $2, $3, $4, $5, 80)`
	if _, err := run(database, data.clientA, data.ownerA, budgetSent, data.clientA, data.home, budget, data.ownerA, "2026-12-01"); err != nil {
		t.Fatalf("la titular debía poder anotar su aviso de tope: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, budgetSent, data.clientA, data.home, budget, data.ownerA, "2026-12-01"); sqlState(err) != stateUnique {
		t.Errorf("el mismo aviso de tope no debía anotarse dos veces: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, budgetSent, data.clientA, data.home, budget, data.ownerA, "2026-12-15"); sqlState(err) != stateCheck {
		t.Errorf("el mes del aviso debía ser su primer día: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, budgetSent, data.clientA, data.home, budget, data.memberA, "2026-11-01"); sqlState(err) != stateDenied {
		t.Errorf("nadie debía anotar avisos a nombre de otro: %v", err)
	}
	if _, err := run(database, data.clientA, data.memberA, budgetSent, data.clientA, data.home, budget, data.memberA, "2026-11-01"); sqlState(err) != stateDenied {
		t.Errorf("el aviso de topes es de los Titulares: %v", err)
	}

	const recurringSent = `
		INSERT INTO recurring_alerts_sent (client_id, space_id, series_id, user_id, kind, reference_date)
		VALUES ($1, $2, $3, $4, $5, '2026-12-05')`
	if _, err := run(database, data.clientA, data.ownerA, recurringSent, data.clientA, data.home, series, data.ownerA, "new"); err != nil {
		t.Errorf("la titular debía poder anotar su aviso de recurrente: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, recurringSent, data.clientA, data.home, series, data.ownerA, "cancelled"); sqlState(err) != stateCheck {
		t.Errorf("el tipo de aviso de recurrente debía ser uno conocido: %v", err)
	}
	if _, err := run(database, data.clientA, data.memberA, recurringSent, data.clientA, data.home, series, data.memberA, "new"); sqlState(err) != stateDenied {
		t.Errorf("el aviso de recurrentes es de los Titulares: %v", err)
	}

	const weeklySent = `
		INSERT INTO weekly_summaries_sent (client_id, space_id, user_id, week_start)
		VALUES ($1, $2, $3, $4)`
	if _, err := run(database, data.clientA, data.memberA, weeklySent, data.clientA, data.home, data.memberA, "2026-12-14"); err != nil {
		t.Errorf("un Editor debía poder anotar su resumen semanal: %v", err)
	}
	if _, err := run(database, data.clientA, data.memberA, weeklySent, data.clientA, data.business, data.memberA, "2026-12-14"); sqlState(err) != stateDenied {
		t.Errorf("un Lector no recibe el resumen semanal: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, weeklySent, data.clientA, data.home, data.ownerA, "2026-12-15"); sqlState(err) != stateCheck {
		t.Errorf("la semana del resumen debía empezar en lunes: %v", err)
	}

	// Cada quien ve solo lo suyo.
	for _, table := range []string{"budget_alerts_sent", "recurring_alerts_sent", "weekly_summaries_sent"} {
		if got := visible(t, database, data.clientA, data.carla, table); got != 0 {
			t.Errorf("Carla no debía ver avisos de otros en %s: %d", table, got)
		}
	}
	if got := visible(t, database, data.clientA, data.memberA, "budget_alerts_sent"); got != 0 {
		t.Errorf("el Editor no debía ver los avisos de tope de la titular: %d", got)
	}
	if got := visible(t, database, data.clientA, data.ownerA, "weekly_summaries_sent"); got != 0 {
		t.Errorf("la titular no debía ver el resumen anotado del Editor: %d", got)
	}
}

// recipientRow es una fila de una función de destinatarios: «cliente usuario espacio».
type recipientRow = [3]string

// platformRecipients llama, con el alcance de plataforma, a una función de destinatarios.
func platformRecipients(t *testing.T, database *testdb.Database, function string) []recipientRow {
	t.Helper()
	list := []recipientRow{}
	err := database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
		query := "SELECT client_id::text, user_id::text, space_id::text FROM " + function + "()"
		rows, err := tx.Query(context.Background(), query)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (recipientRow, error) {
			var item recipientRow
			err := row.Scan(&item[0], &item[1], &item[2])
			return item, err
		})
		return err
	})
	if err != nil {
		t.Fatalf("no se pudo llamar a %s: %v", function, err)
	}
	slices.SortFunc(list, func(left, right recipientRow) int {
		return compareRows(left, right)
	})
	return list
}

// compareRows ordena dos filas de destinatarios por sus tres columnas.
func compareRows(left recipientRow, right recipientRow) int {
	for index := range left {
		if left[index] < right[index] {
			return -1
		}
		if left[index] > right[index] {
			return 1
		}
	}
	return 0
}

// sortedRows ordena una lista de filas esperadas igual que platformRecipients.
func sortedRows(rows ...recipientRow) []recipientRow {
	slices.SortFunc(rows, compareRows)
	return rows
}

// TestAnalysisRecipients comprueba a quién encuentra el worker para cada proceso: un Titular por
// espacio en uso para detectar recurrentes; los Titulares para los avisos de topes y de
// recurrentes; los Titulares y los Editores que lo pidieron para el resumen semanal. Con el
// alcance de un usuario las funciones no devuelven nada.
func TestAnalysisRecipients(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)

	// Detección: un Titular por espacio en uso (la titular del cliente donde lo es).
	want := sortedRows(
		recipientRow{data.clientA, data.ownerA, data.home},
		recipientRow{data.clientA, data.ownerA, data.business},
		recipientRow{data.clientB, data.ownerB, data.foreign},
	)
	if got := platformRecipients(t, database, "konto_recurring_detection_targets"); !slices.Equal(got, want) {
		t.Errorf("destinos de la detección:\n got %v\nwant %v", got, want)
	}

	// Topes y recurrentes: nadie mientras no haya topes ni series.
	for _, function := range []string{"konto_budget_alert_recipients", "konto_recurring_alert_recipients"} {
		if got := platformRecipients(t, database, function); len(got) != 0 {
			t.Errorf("%s no debía devolver a nadie sin datos: %v", function, got)
		}
	}
	ownerExec(t, database, insertBudget, data.clientA, data.home, data.groceries)
	ownerExec(t, database, insertSeries, data.clientA, data.home, "NETFLIX COM", data.cash)
	for _, function := range []string{"konto_budget_alert_recipients", "konto_recurring_alert_recipients"} {
		want := []recipientRow{{data.clientA, data.ownerA, data.home}}
		if got := platformRecipients(t, database, function); !slices.Equal(got, want) {
			t.Errorf("%s debía devolver solo a la titular de «Casa»: %v", function, got)
		}
	}

	// Al apagar el aviso, deja de recibirlo.
	const disable = `
		INSERT INTO notification_prefs (client_id, user_id, space_id, kind, enabled)
		VALUES ($1, $2, $3, $4, $5)`
	if _, err := run(database, data.clientA, data.ownerA, disable, data.clientA, data.ownerA, data.home, "budget", false); err != nil {
		t.Fatalf("la titular debía poder apagar el aviso de topes: %v", err)
	}
	if got := platformRecipients(t, database, "konto_budget_alert_recipients"); len(got) != 0 {
		t.Errorf("con el aviso apagado no debía haber destinatarios de topes: %v", got)
	}
	if _, err := run(database, data.clientA, data.ownerA, disable, data.clientA, data.ownerA, data.home, "otro", false); sqlState(err) != stateCheck {
		t.Errorf("el tipo de aviso debía ser uno conocido: %v", err)
	}

	// Resumen semanal: Titulares por omisión; el Editor solo si lo pide, y el Lector nunca.
	want = sortedRows(
		recipientRow{data.clientA, data.ownerA, data.home},
		recipientRow{data.clientA, data.ownerA, data.business},
		recipientRow{data.clientA, data.carla, data.business},
		recipientRow{data.clientB, data.ownerB, data.foreign},
	)
	if got := platformRecipients(t, database, "konto_weekly_summary_recipients"); !slices.Equal(got, want) {
		t.Errorf("destinatarios del resumen semanal:\n got %v\nwant %v", got, want)
	}
	for _, space := range []string{data.home, data.business} {
		if _, err := run(database, data.clientA, data.memberA, disable, data.clientA, data.memberA, space, "weekly_summary", true); err != nil {
			t.Fatalf("Luis debía poder pedir el resumen semanal: %v", err)
		}
	}
	want = sortedRows(append(want, recipientRow{data.clientA, data.memberA, data.home})...)
	if got := platformRecipients(t, database, "konto_weekly_summary_recipients"); !slices.Equal(got, want) {
		t.Errorf("el Editor que lo pidió debía recibir el resumen (y el Lector no):\n got %v\nwant %v", got, want)
	}

	// Con el alcance de un usuario, nada.
	var count int
	if err := call(database, data.clientA, data.ownerA, &count, `SELECT count(*) FROM konto_weekly_summary_recipients()`); err != nil || count != 0 {
		t.Errorf("un usuario no debía obtener destinatarios: %d, error %v", count, err)
	}
}

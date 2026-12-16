package db_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/testdb"
)

// stateNoCard es el código con el que la base rechaza generar o recalcular los periodos de una
// tarjeta que no existe o de un espacio donde quien llama no tiene el rol necesario.
const stateNoCard = "KT009"

// cardPeriod es un periodo de tarjeta tal como lo guarda la base.
type cardPeriod struct {
	start, statement, due string
}

// periodsOf devuelve los periodos de una tarjeta, del más antiguo al más nuevo, con el rol
// dueño.
func periodsOf(t *testing.T, database *testdb.Database, account string) []cardPeriod {
	t.Helper()
	const query = `
		SELECT
			to_char(period_start, 'YYYY-MM-DD'),
			to_char(statement_date, 'YYYY-MM-DD'),
			to_char(due_date, 'YYYY-MM-DD')
		FROM card_periods
		WHERE account_id = $1
		ORDER BY statement_date`
	rows, err := database.Owner.Pool().Query(context.Background(), query, account)
	if err != nil {
		t.Fatalf("no se pudieron leer los periodos: %v", err)
	}
	periods, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (cardPeriod, error) {
		var period cardPeriod
		err := row.Scan(&period.start, &period.statement, &period.due)
		return period, err
	})
	if err != nil {
		t.Fatalf("no se pudieron leer los periodos: %v", err)
	}
	return periods
}

// TestCardPeriodDates comprueba las fechas de corte y de límite de pago (sección 9.2): un día que
// no existe en el mes es el último del mes, y el límite de día fijo es el primero después del
// corte.
func TestCardPeriodDates(t *testing.T) {
	database := testdb.New(t)
	cases := []struct {
		name  string
		query string
		want  string
	}{
		{"corte 31 en febrero", `SELECT konto_day_in_month('2027-02-10', 31)`, "2027-02-28"},
		{"corte 31 en febrero bisiesto", `SELECT konto_day_in_month('2028-02-01', 31)`, "2028-02-29"},
		{"corte 30 en abril", `SELECT konto_day_in_month('2027-04-30', 30)`, "2027-04-30"},
		{"corte 15", `SELECT konto_day_in_month('2027-03-31', 15)`, "2027-03-15"},
		{"20 días después del corte", `SELECT konto_card_due_date('2027-01-31', 'days_after_statement', 20, NULL)`, "2027-02-20"},
		{"día fijo del mes siguiente", `SELECT konto_card_due_date('2027-01-20', 'fixed_day', NULL, 10)`, "2027-02-10"},
		{"día fijo del mismo mes", `SELECT konto_card_due_date('2027-01-05', 'fixed_day', NULL, 25)`, "2027-01-25"},
		{"día fijo igual al corte", `SELECT konto_card_due_date('2027-01-20', 'fixed_day', NULL, 20)`, "2027-02-20"},
		{"día fijo 31 en febrero", `SELECT konto_card_due_date('2027-01-31', 'fixed_day', NULL, 31)`, "2027-02-28"},
		{"fin de año", `SELECT konto_card_due_date('2026-12-28', 'fixed_day', NULL, 18)`, "2027-01-18"},
	}
	for _, test := range cases {
		got := ownerValue[time.Time](t, database, test.query).Format(time.DateOnly)
		if got != test.want {
			t.Errorf("%s: se esperaba %s y salió %s", test.name, test.want, got)
		}
	}
}

// TestEnsureCardPeriods comprueba que la base genera los periodos de una tarjeta desde el que
// contiene su inicio hasta la fecha pedida, que cualquier miembro (también el Lector) los
// genera, que nadie más puede, y que repetir la llamada no los duplica.
func TestEnsureCardPeriods(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	const insertCard = `
		INSERT INTO accounts (
			client_id,
			space_id,
			kind,
			name,
			currency,
			opening_date,
			color,
			statement_day,
			payment_due_rule,
			payment_due_days
		)
		VALUES ($1, $2, 'credit_card', 'Corte 31', 'MXN', '2026-12-05', 'red', 31, 'days_after_statement', 20)
		RETURNING id::text`
	card := ownerValue[string](t, database, insertCard, data.clientA, data.business)
	const ensure = `SELECT konto_ensure_card_periods($1, $2)`

	// Luis es Lector en «Negocio»: aun así ve los periodos al día.
	if _, err := run(database, data.clientA, data.memberA, ensure, card, "2027-03-15"); err != nil {
		t.Fatalf("el Lector debía poder generar los periodos: %v", err)
	}
	want := []cardPeriod{
		{"2026-12-01", "2026-12-31", "2027-01-20"},
		{"2027-01-01", "2027-01-31", "2027-02-20"},
		{"2027-02-01", "2027-02-28", "2027-03-20"},
		{"2027-03-01", "2027-03-31", "2027-04-20"},
	}
	if got := periodsOf(t, database, card); !equalPeriods(got, want) {
		t.Fatalf("los periodos no son los esperados:\n%v\n%v", got, want)
	}

	// Repetir no duplica; pedir más adelante agrega solo los que faltan.
	if _, err := run(database, data.clientA, data.carla, ensure, card, "2027-04-01"); err != nil {
		t.Fatalf("la Titular debía poder generar los periodos: %v", err)
	}
	if got := periodsOf(t, database, card); len(got) != 5 || got[4] != (cardPeriod{"2027-04-01", "2027-04-30", "2027-05-20"}) {
		t.Fatalf("debía agregarse solo el periodo de abril: %v", got)
	}

	// Si el inicio se mueve antes, se agregan los periodos anteriores.
	ownerExec(t, database, `UPDATE accounts SET opening_date = '2026-11-20' WHERE id = $1`, card)
	if _, err := run(database, data.clientA, data.memberA, ensure, card, "2027-01-01"); err != nil {
		t.Fatalf("no se pudieron generar los periodos anteriores: %v", err)
	}
	if got := periodsOf(t, database, card); len(got) != 6 || got[0] != (cardPeriod{"2026-11-01", "2026-11-30", "2026-12-20"}) {
		t.Fatalf("debía agregarse el periodo de noviembre: %v", got)
	}

	// Sin rol en el espacio, de otro cliente o con el alcance de plataforma, no.
	for name, try := range map[string]func() error{
		"Beto, de otro cliente": func() error {
			_, err := run(database, data.clientB, data.ownerB, ensure, card, "2027-06-01")
			return err
		},
		"la plataforma": func() error {
			return database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
				_, err := tx.Exec(context.Background(), ensure, card, "2027-06-01")
				return err
			})
		},
	} {
		if err := try(); sqlState(err) != stateNoCard {
			t.Errorf("%s no debía poder generar periodos: %v", name, err)
		}
	}

	// La aplicación no inserta periodos por su cuenta.
	const insertPeriod = `
		INSERT INTO card_periods (client_id, space_id, account_id, period_start, statement_date, due_date)
		VALUES ($1, $2, $3, '2027-06-01', '2027-06-30', '2027-07-20')`
	if _, err := run(database, data.clientA, data.ownerA, insertPeriod, data.clientA, data.business, card); sqlState(err) != stateDenied {
		t.Errorf("la aplicación no debía insertar periodos: %v", err)
	}
}

// TestRecalculateCardPeriods comprueba el recálculo al cambiar el día de corte: los periodos
// pasados no cambian, los demás conservan su identificador y toman las fechas nuevas, y solo el
// Titular puede pedirlo.
func TestRecalculateCardPeriods(t *testing.T) {
	database := testdb.New(t)
	data := seedLedger(t, database)
	// La tarjeta de «Casa» corta el 15 y se paga 20 días después; abre el 2026-01-01.
	if _, err := run(database, data.clientA, data.ownerA, `SELECT konto_ensure_card_periods($1, '2027-04-01')`, data.card); err != nil {
		t.Fatalf("no se pudieron generar los periodos: %v", err)
	}
	before := ownerValue[string](t, database, `SELECT id::text FROM card_periods WHERE account_id = $1 AND statement_date = '2027-03-15'`, data.card)

	ownerExec(t, database, `UPDATE accounts SET statement_day = 5, payment_due_rule = 'fixed_day', payment_due_days = NULL, payment_due_day = 25 WHERE id = $1`, data.card)
	const recalculate = `SELECT konto_recalculate_card_periods($1, '2027-02-10')`
	if _, err := run(database, data.clientA, data.memberA, recalculate, data.card); sqlState(err) != stateNoCard {
		t.Errorf("el Editor no debía poder recalcular periodos: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, recalculate, data.card); err != nil {
		t.Fatalf("la Titular debía poder recalcular los periodos: %v", err)
	}

	periods := periodsOf(t, database, data.card)
	last := len(periods)
	got := periods[last-4:]
	want := []cardPeriod{
		// El último corte pasado (15 de enero) no cambia.
		{"2026-12-16", "2027-01-15", "2027-02-04"},
		// El de febrero se alarga hasta el primer 5 que no es anterior a hoy (10 de febrero).
		{"2027-01-16", "2027-03-05", "2027-03-25"},
		{"2027-03-06", "2027-04-05", "2027-04-25"},
		{"2027-04-06", "2027-05-05", "2027-05-25"},
	}
	if !equalPeriods(got, want) {
		t.Fatalf("el recálculo no dejó los periodos esperados:\n%v\n%v", got, want)
	}
	after := ownerValue[string](t, database, `SELECT id::text FROM card_periods WHERE account_id = $1 AND statement_date = '2027-04-05'`, data.card)
	if after != before {
		t.Errorf("el periodo recalculado debía conservar su identificador: %s y %s", before, after)
	}
}

// equalPeriods compara dos listas de periodos.
func equalPeriods(got []cardPeriod, want []cardPeriod) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range got {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}

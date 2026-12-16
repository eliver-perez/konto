package httpapi_test

import (
	"net/http"
	"sync"
	"testing"

	"github.com/eliver-perez/konto/internal/db"
)

// movementsBeforeOpening cuenta los movimientos vivos de una cuenta anteriores a su inicio, con
// la conexión del dueño. Siempre debe ser cero.
func (f *fixture) movementsBeforeOpening(accountID string) int {
	f.t.Helper()
	const query = `
		SELECT count(*)
		FROM transactions t
		JOIN accounts a
			ON a.id = t.account_id
		WHERE a.id = $1
		  AND t.deleted_at IS NULL
		  AND t.date < a.opening_date`
	return f.count(query, accountID)
}

// TestOpeningDateAndCaptureAreSerialized comprueba que mover el inicio de una cuenta mientras
// alguien captura en ella no deja movimientos antes del inicio (D-058, paso 2 del prompt de la
// etapa 5). Captura el Editor, que no puede bloquear la fila de la cuenta por su cuenta.
//
// Para que la carrera ocurra siempre, la prueba retiene la fila de la cuenta con FOR UPDATE desde
// la conexión del dueño y deja que las dos peticiones lleguen a esperarla, en el orden de cada
// caso. Al soltarla, la primera de la fila sigue primero.
//
//   - Primero el cambio de inicio: el Titular bloquea la cuenta, no encuentra movimientos antes
//     del inicio nuevo y lo guarda. La captura ya revisó su fecha contra el inicio anterior y
//     espera para insertar. Sin la migración 0007 la captura se insertaba al confirmarse el
//     cambio, antes del inicio nuevo (falla comprobada quitando los disparadores); con ella, la
//     base revisa contra el inicio que quedó y la rechaza en el campo de la fecha.
//   - Primero la captura: se guarda, y el cambio de inicio la ve y se rechaza.
func TestOpeningDateAndCaptureAreSerialized(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		openingFirst bool
	}{
		{name: "primero el cambio de inicio", openingFirst: true},
		{name: "primero la captura", openingFirst: false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			s := f.newLedgerScenario()

			hold, err := f.database.Owner.Pool().Begin(f.ctx)
			if err != nil {
				t.Fatalf("no se pudo abrir la transacción que retiene la cuenta: %v", err)
			}
			defer func() {
				_ = hold.Rollback(f.ctx)
			}()
			const lockAccount = `
				SELECT id
				FROM accounts
				WHERE id = $1
				FOR UPDATE`
			if _, err := hold.Exec(f.ctx, lockAccount, s.cash.ID); err != nil {
				t.Fatalf("no se pudo retener la cuenta: %v", err)
			}

			// Cada petición, en su gorrutina; las respuestas se revisan al final, desde la prueba.
			var wait sync.WaitGroup
			var opening, capture *response
			moveOpening := func() {
				wait.Add(1)
				go func() {
					defer wait.Done()
					opening = s.rosa.put(s.base+"/accounts/"+s.cash.ID, map[string]any{"name": "Efectivo", "opening_date": "2026-11-20"})
				}()
			}
			captureEarly := func() {
				wait.Add(1)
				go func() {
					defer wait.Done()
					capture = s.luis.post(s.base+"/transactions", map[string]any{
						"type":         "expense",
						"account_id":   s.cash.ID,
						"amount_cents": 5000,
						"date":         "2026-11-10",
					})
				}()
			}
			if test.openingFirst {
				moveOpening()
				f.waitForLockWaiters(1)
				captureEarly()
			} else {
				captureEarly()
				f.waitForLockWaiters(1)
				moveOpening()
			}
			f.waitForLockWaiters(2)
			if err := hold.Rollback(f.ctx); err != nil {
				t.Fatalf("no se pudo soltar la cuenta: %v", err)
			}
			wait.Wait()

			if test.openingFirst {
				opening.expect(http.StatusOK)
				failure := capture.expectError(http.StatusBadRequest, "validation_failed")
				if want := "La cuenta «Efectivo» empieza el 2026-11-20: el movimiento no puede ser anterior."; failure.Fields["date"] != want {
					t.Errorf("la captura debía rechazarse en la fecha con «%s»: %+v", want, failure.Fields)
				}
			} else {
				capture.expect(http.StatusCreated)
				failure := opening.expectError(http.StatusBadRequest, "validation_failed")
				if failure.Fields["opening_date"] == "" {
					t.Errorf("el cambio de inicio debía rechazarse en la fecha de inicio: %+v", failure.Fields)
				}
			}
			if got := f.movementsBeforeOpening(s.cash.ID); got != 0 {
				t.Errorf("quedaron %d movimientos antes del inicio de la cuenta", got)
			}
		})
	}
}

// TestDatabaseKeepsMovementsAfterOpening comprueba que la base misma, sin pasar por la
// aplicación, rechaza un movimiento vivo antes del inicio de su cuenta (KT007) y un inicio
// posterior a un movimiento vivo (KT008), y que los borrados no cuentan (D-058).
func TestDatabaseKeepsMovementsAfterOpening(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newLedgerScenario()
	early := s.rosa.capture(s, map[string]any{"type": "expense", "account_id": s.cash.ID, "amount_cents": 5000, "date": "2026-11-10"})
	pool := f.database.Owner.Pool()

	const moveOpening = `
		UPDATE accounts
		SET opening_date = $2
		WHERE id = $1`
	_, err := pool.Exec(f.ctx, moveOpening, s.cash.ID, "2026-11-20")
	if got := db.ErrorCode(err); got != "KT008" {
		t.Errorf("mover el inicio después de un movimiento vivo debía fallar con KT008: %v", err)
	}

	const moveMovement = `
		UPDATE transactions
		SET date = $2
		WHERE id = $1`
	_, err = pool.Exec(f.ctx, moveMovement, early.ID, "2026-10-31")
	if got := db.ErrorCode(err); got != "KT007" {
		t.Errorf("mover un movimiento antes del inicio debía fallar con KT007: %v", err)
	}

	// Borrado, el movimiento ya no detiene el cambio de inicio, pero no se puede restaurar.
	s.rosa.remove(s.base + "/transactions/" + early.ID).expect(http.StatusOK)
	if _, err := pool.Exec(f.ctx, moveOpening, s.cash.ID, "2026-11-20"); err != nil {
		t.Fatalf("con el movimiento borrado, el inicio debía poder moverse: %v", err)
	}
	const restore = `
		UPDATE transactions
		SET deleted_at = NULL
		WHERE id = $1`
	_, err = pool.Exec(f.ctx, restore, early.ID)
	if got := db.ErrorCode(err); got != "KT007" {
		t.Errorf("restaurar un movimiento antes del inicio debía fallar con KT007: %v", err)
	}
	if got := f.movementsBeforeOpening(s.cash.ID); got != 0 {
		t.Errorf("quedaron %d movimientos antes del inicio de la cuenta", got)
	}
}

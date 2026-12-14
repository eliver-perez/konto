package auth

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// holdHasher ocupa todos los lugares del calculador de hash, de modo que ninguna petición
// pueda verificar una contraseña hasta que la prueba los suelte. Sirve para acomodar varias
// peticiones «a la vez»: todas pasan su primera revisión y se quedan esperando turno, que es
// justo la situación en la que un límite mal hecho se deja rebasar. La función que devuelve
// suelta los lugares; se puede llamar más de una vez.
func (f *fixture) holdHasher() (release func()) {
	f.t.Helper()
	slots := f.service.hasher.slots
	for index := 0; index < cap(slots); index++ {
		slots <- struct{}{}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			for index := 0; index < cap(slots); index++ {
				<-slots
			}
		})
	}
}

// settle espera lo suficiente para que las peticiones recién lanzadas lleguen a su turno de
// espera en el calculador de hash. Si alguna no alcanzara a llegar, la prueba sigue siendo
// válida: esa petición se encuentra el estado ya cambiado desde su primera revisión.
func settle() {
	time.Sleep(300 * time.Millisecond)
}

// TestIPLimitHoldsUnderConcurrency comprueba que el límite por dirección IP no se rebasa con
// peticiones simultáneas: de cincuenta inicios de sesión lanzados a la vez desde la misma
// dirección, solo veinte llegan a verificar la contraseña.
func TestIPLimitHoldsUnderConcurrency(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	attacker := info("198.51.100.7")
	const parallel = 50

	release := f.holdHasher()
	defer release()
	results := make(chan error, parallel)
	for index := 0; index < parallel; index++ {
		go func(index int) {
			email := fmt.Sprintf("nadie%d@example.test", index)
			_, err := f.service.Login(f.ctx, email, "una-contraseña-cualquiera", attacker)
			results <- err
		}(index)
	}

	// Las que rebasan el límite se rechazan antes de verificar nada, así que responden aunque
	// el calculador esté ocupado. Las otras veinte se quedan esperando su turno.
	deadline := time.After(10 * time.Second)
	for rejected := 0; rejected < parallel-IPAttemptLimit; rejected++ {
		select {
		case err := <-results:
			if !errors.Is(err, ErrTooManyAttempts) {
				t.Fatalf("respuesta inesperada antes de verificar las contraseñas: %v", err)
			}
		case <-deadline:
			t.Fatalf("solo se rechazaron %d de las %d peticiones que rebasan el límite", rejected, parallel-IPAttemptLimit)
		}
	}

	release()
	for verified := 0; verified < IPAttemptLimit; verified++ {
		if err := <-results; !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("las peticiones dentro del límite debían verificarse: %v", err)
		}
	}
	const recorded = `
		SELECT count(*)
		FROM login_attempts
		WHERE ip = '198.51.100.7'`
	if got := f.count(recorded); got != IPAttemptLimit {
		t.Errorf("se anotaron %d intentos desde la dirección y debían ser %d", got, IPAttemptLimit)
	}
}

// TestResetRequestLimitsHoldUnderConcurrency comprueba que los límites de «¿Olvidaste tu
// contraseña?» aguantan peticiones simultáneas: tres correos por cuenta aunque lleguen veinte
// solicitudes a la vez, y veinte solicitudes por dirección IP.
func TestResetRequestLimitsHoldUnderConcurrency(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.activeUser("ana@example.test")

	// Veinte solicitudes a la vez para la misma cuenta, cada una desde otra dirección.
	const parallel = 20
	start := make(chan struct{})
	failures := make([]error, parallel)
	var group sync.WaitGroup
	for index := 0; index < parallel; index++ {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			<-start
			request := info(fmt.Sprintf("198.51.100.%d", index+1))
			failures[index] = f.service.RequestPasswordReset(f.ctx, "ana@example.test", request)
		}(index)
	}
	close(start)
	group.Wait()
	for _, err := range failures {
		if err != nil {
			t.Errorf("la solicitud debía responder sin error: %v", err)
		}
	}
	if got := f.mailCount("password_reset", "ana@example.test"); got != ResetRequestLimit {
		t.Errorf("salieron %d correos de restablecimiento y el máximo es %d", got, ResetRequestLimit)
	}

	// Treinta solicitudes a la vez desde una sola dirección, para treinta correos distintos.
	const burst = 30
	attacker := info("203.0.113.99")
	start = make(chan struct{})
	failures = make([]error, burst)
	for index := 0; index < burst; index++ {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			<-start
			email := fmt.Sprintf("nadie%d@example.test", index)
			failures[index] = f.service.RequestPasswordReset(f.ctx, email, attacker)
		}(index)
	}
	close(start)
	group.Wait()
	accepted, limited := 0, 0
	for _, err := range failures {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, ErrTooManyAttempts):
			limited++
		default:
			t.Errorf("respuesta inesperada: %v", err)
		}
	}
	if accepted != IPAttemptLimit || limited != burst-IPAttemptLimit {
		t.Errorf("pasaron %d solicitudes y se limitaron %d; se esperaban %d y %d",
			accepted, limited, IPAttemptLimit, burst-IPAttemptLimit)
	}
}

// TestConcurrentWrongConfirmations comprueba que el bloqueo por intentos fallidos tampoco se
// puede burlar dentro de una sesión: de veinte cambios de contraseña lanzados a la vez con la
// contraseña actual equivocada, cuatro se anotan como fallo, el quinto bloquea la cuenta y
// cierra las sesiones, y los demás ya no cuentan ni vuelven a bloquear.
func TestConcurrentWrongConfirmations(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, userID := f.activeUser("ana@example.test")
	request := info("203.0.113.10")
	session := f.login("ana@example.test", testPassword, request)
	identity := session.Session.Identity
	const parallel = 20

	release := f.holdHasher()
	defer release()
	failures := make([]error, parallel)
	var group sync.WaitGroup
	for index := 0; index < parallel; index++ {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			guess := fmt.Sprintf("contraseña-equivocada-%d", index)
			failures[index] = f.service.ChangePassword(f.ctx, identity, guess, testOtherPassword, request)
		}(index)
	}
	settle()
	release()
	group.Wait()

	wrong, rejected := 0, 0
	for _, err := range failures {
		var lockedError *LockedError
		switch {
		case errors.Is(err, ErrWrongPassword):
			wrong++
		case errors.As(err, &lockedError), errors.Is(err, ErrNotAuthenticated):
			rejected++
		default:
			t.Errorf("respuesta inesperada: %v", err)
		}
	}
	if wrong != MaxFailedAttempts-1 || rejected != parallel-MaxFailedAttempts+1 {
		t.Errorf("%d «contraseña incorrecta» y %d rechazos; se esperaban %d y %d",
			wrong, rejected, MaxFailedAttempts-1, parallel-MaxFailedAttempts+1)
	}
	if got := f.auditCount("auth.locked", userID); got != 1 {
		t.Errorf("la cuenta se bloqueó %d veces y debía ser una", got)
	}
	if got := f.mailCount("account_locked", "ana@example.test"); got != 1 {
		t.Errorf("salieron %d correos de bloqueo y debía ser uno", got)
	}
	const recorded = `
		SELECT count(*)
		FROM login_attempts
		WHERE user_id = $1
		  AND NOT success`
	if got := f.count(recorded, userID); got != MaxFailedAttempts {
		t.Errorf("se anotaron %d intentos fallidos y debían ser %d", got, MaxFailedAttempts)
	}
	f.expectNoSession(session.Session.Token, "la sesión desde la que se falló")
}

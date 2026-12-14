package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fastParams son parámetros de Argon2id mínimos, para que las pruebas no tarden. En
// producción se usan los de DefaultHashParams.
var fastParams = HashParams{Memory: 64, Time: 1, Threads: 1, SaltLength: 16, KeyLength: 32}

// TestCheckPasswordPolicy comprueba las reglas de las contraseñas nuevas.
func TestCheckPasswordPolicy(t *testing.T) {
	cases := []struct {
		name     string
		password string
		accepted bool
	}{
		{"muy corta", "abc123", false},
		{"nueve caracteres", "abcdefgh1", false},
		{"diez caracteres poco comunes", "zq7!kLm2pX", true},
		{"frase larga", "mi gato come pescado los martes", true},
		{"común de la lista", "1234567890", false},
		{"común con mayúsculas", "QWERTYUIOP", false},
		{"demasiado larga", strings.Repeat("a", MaxPasswordLength+1), false},
		{"diez caracteres con acentos", "ñandúñandú", true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := CheckPasswordPolicy(testCase.password)
			if testCase.accepted && err != nil {
				t.Errorf("debía aceptarse y se rechazó: %v", err)
			}
			if !testCase.accepted {
				var policy *PolicyError
				if !errors.As(err, &policy) {
					t.Errorf("debía rechazarse con PolicyError y devolvió: %v", err)
				}
			}
		})
	}
}

// TestCommonPasswordListIsComplete comprueba que el binario trae la lista completa: 10,000
// líneas. El conjunto es un poco menor porque algunas entradas solo difieren en mayúsculas
// («Password» y «password») y la comparación no las distingue.
func TestCommonPasswordListIsComplete(t *testing.T) {
	lines := strings.Count(commonPasswordsFile, "\n")
	if lines != 10000 {
		t.Errorf("el archivo de contraseñas comunes debía traer 10,000 líneas y trae %d", lines)
	}
	if count := len(commonPasswords()); count < 9500 {
		t.Errorf("el conjunto de contraseñas comunes debía traer más de 9,500 entradas y trae %d", count)
	}
}

// TestHashAndVerify comprueba el ciclo completo del hash de contraseñas.
func TestHashAndVerify(t *testing.T) {
	ctx := context.Background()
	hasher := NewHasher(fastParams)

	encoded, err := hasher.Hash(ctx, "una contraseña segura")
	if err != nil {
		t.Fatalf("Hash devolvió un error inesperado: %v", err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Errorf("el hash no guarda el algoritmo y los parámetros: %q", encoded)
	}
	if strings.Contains(encoded, "una contraseña segura") {
		t.Error("el hash contiene la contraseña en claro")
	}

	matches, needsRehash, err := hasher.Verify(ctx, "una contraseña segura", encoded)
	if err != nil || !matches || needsRehash {
		t.Errorf("la contraseña correcta debía verificar sin pedir recálculo (matches=%v, needsRehash=%v, err=%v)", matches, needsRehash, err)
	}

	matches, _, err = hasher.Verify(ctx, "otra contraseña", encoded)
	if err != nil || matches {
		t.Errorf("una contraseña distinta no debía verificar (matches=%v, err=%v)", matches, err)
	}
}

// TestHashUsesRandomSalt comprueba que dos hash de la misma contraseña son distintos.
func TestHashUsesRandomSalt(t *testing.T) {
	ctx := context.Background()
	hasher := NewHasher(fastParams)
	first, _ := hasher.Hash(ctx, "misma contraseña")
	second, _ := hasher.Hash(ctx, "misma contraseña")
	if first == second {
		t.Error("dos hash de la misma contraseña salieron iguales: la sal no es aleatoria")
	}
}

// TestVerifyDetectsOldParams comprueba que un hash calculado con otros parámetros se sigue
// verificando y pide recalcularse.
func TestVerifyDetectsOldParams(t *testing.T) {
	ctx := context.Background()
	oldHasher := NewHasher(fastParams)
	encoded, err := oldHasher.Hash(ctx, "contraseña vieja")
	if err != nil {
		t.Fatal(err)
	}

	stronger := fastParams
	stronger.Memory = 128
	newHasher := NewHasher(stronger)
	matches, needsRehash, err := newHasher.Verify(ctx, "contraseña vieja", encoded)
	if err != nil || !matches {
		t.Fatalf("el hash viejo debía seguir verificando (matches=%v, err=%v)", matches, err)
	}
	if !needsRehash {
		t.Error("un hash con parámetros viejos debía pedir recalcularse")
	}
}

// TestVerifyRejectsMalformedHashes comprueba que un hash dañado se rechaza con error, sin
// intentar cálculos absurdos.
func TestVerifyRejectsMalformedHashes(t *testing.T) {
	ctx := context.Background()
	hasher := NewHasher(fastParams)
	malformed := []string{
		"",
		"texto cualquiera",
		"$argon2i$v=19$m=64,t=1,p=1$c2FsdHNhbHQ$aGFzaGhhc2hoYXNoaGFzaA",
		"$argon2id$v=18$m=64,t=1,p=1$c2FsdHNhbHQ$aGFzaGhhc2hoYXNoaGFzaA",
		"$argon2id$v=19$m=64,t=1$c2FsdHNhbHQ$aGFzaGhhc2hoYXNoaGFzaA",
		"$argon2id$v=19$m=99999999,t=1,p=1$c2FsdHNhbHQ$aGFzaGhhc2hoYXNoaGFzaA",
		"$argon2id$v=19$m=64,t=999,p=1$c2FsdHNhbHQ$aGFzaGhhc2hoYXNoaGFzaA",
		"$argon2id$v=19$m=64,t=1,p=1$!!!$aGFzaGhhc2hoYXNoaGFzaA",
		"$argon2id$v=19$m=64,t=1,p=1$c2FsdHNhbHQ$",
	}
	for _, encoded := range malformed {
		if _, _, err := hasher.Verify(ctx, "x", encoded); err == nil {
			t.Errorf("el hash %q debía rechazarse", encoded)
		}
	}
}

// TestHasherStopsWaitingWhenCancelled comprueba que una petición cancelada no se queda
// esperando su turno para calcular.
func TestHasherStopsWaitingWhenCancelled(t *testing.T) {
	hasher := NewHasher(fastParams)
	// Se ocupan todos los lugares del semáforo.
	for range maxConcurrentHashes {
		hasher.slots <- struct{}{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := hasher.Hash(ctx, "contraseña"); !errors.Is(err, context.Canceled) {
		t.Errorf("con el contexto cancelado se esperaba context.Canceled y llegó: %v", err)
	}
}

// fillSlots ocupa todos los lugares de cálculo de un Hasher, como si hubiera cuatro hash en
// curso. Las pruebas de la fila de espera parten de ahí.
func fillSlots(hasher *Hasher) {
	for range maxConcurrentHashes {
		hasher.slots <- struct{}{}
	}
}

// TestHasherWaitsForItsTurn comprueba el caso normal de la fila: sin lugar libre el cálculo
// espera, y en cuanto se desocupa uno se hace y deja la fila.
func TestHasherWaitsForItsTurn(t *testing.T) {
	hasher := NewHasher(fastParams)
	fillSlots(hasher)

	done := make(chan error, 1)
	go func() {
		_, err := hasher.Hash(context.Background(), "contraseña")
		done <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(hasher.waiting) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(hasher.waiting) != 1 {
		t.Fatal("el cálculo debía quedarse formado en la fila")
	}

	<-hasher.slots
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("al desocuparse un lugar el cálculo debía hacerse: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("el cálculo siguió esperando con un lugar libre")
	}
	if len(hasher.waiting) != 0 {
		t.Error("al terminar debía salir de la fila")
	}
	if len(hasher.slots) != maxConcurrentHashes-1 {
		t.Errorf("al terminar debía devolver su lugar: quedaron %d ocupados", len(hasher.slots))
	}
}

// TestHasherRejectsWhenQueueIsFull comprueba que la fila tiene tope: con los lugares ocupados
// y la fila llena, un cálculo más se rechaza de inmediato en lugar de quedarse detenido.
func TestHasherRejectsWhenQueueIsFull(t *testing.T) {
	hasher := NewHasher(fastParams)
	fillSlots(hasher)
	for range maxWaitingHashes {
		hasher.waiting <- struct{}{}
	}

	started := time.Now()
	if err := hasher.Burn(context.Background(), "contraseña"); !errors.Is(err, ErrBusy) {
		t.Errorf("con la fila llena se esperaba ErrBusy y llegó: %v", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Errorf("el rechazo debía ser inmediato y tardó %s", elapsed)
	}
	if len(hasher.waiting) != maxWaitingHashes || len(hasher.slots) != maxConcurrentHashes {
		t.Error("el cálculo rechazado no debía ocupar ni liberar lugares")
	}
}

// TestHasherGivesUpAfterWaiting comprueba que un cálculo no espera turno para siempre: pasado
// el tiempo máximo se rechaza y deja su sitio en la fila.
func TestHasherGivesUpAfterWaiting(t *testing.T) {
	hasher := NewHasher(fastParams)
	hasher.waitTimeout = 50 * time.Millisecond
	fillSlots(hasher)

	_, _, err := hasher.Verify(context.Background(), "contraseña", "$argon2id$v=19$m=64,t=1,p=1$c2FsdHNhbHRzYWx0c2FsdA$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g")
	if !errors.Is(err, ErrBusy) {
		t.Errorf("al agotarse la espera se esperaba ErrBusy y llegó: %v", err)
	}
	if len(hasher.waiting) != 0 {
		t.Error("quien deja de esperar debía salir de la fila")
	}
	if len(hasher.slots) != maxConcurrentHashes {
		t.Error("quien deja de esperar no debía liberar un lugar que no tomó")
	}
}

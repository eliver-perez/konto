package seal

import (
	"bytes"
	"errors"
	"testing"
)

// testKey devuelve una llave maestra de prueba con todos sus bytes iguales a fill.
func testKey(fill byte) []byte {
	return bytes.Repeat([]byte{fill}, masterKeySize)
}

// TestSealAndOpen comprueba el ciclo completo: lo cifrado se abre con el mismo contexto.
func TestSealAndOpen(t *testing.T) {
	box, err := New(testKey(1), "totp")
	if err != nil {
		t.Fatalf("New devolvió un error inesperado: %v", err)
	}
	secret := []byte("secreto de prueba")

	sealed, err := box.Seal(secret, "usuario-1")
	if err != nil {
		t.Fatalf("Seal devolvió un error inesperado: %v", err)
	}
	if bytes.Contains(sealed, secret) {
		t.Fatal("el dato cifrado contiene el texto original")
	}

	opened, err := box.Open(sealed, "usuario-1")
	if err != nil {
		t.Fatalf("Open devolvió un error inesperado: %v", err)
	}
	if !bytes.Equal(opened, secret) {
		t.Errorf("se esperaba %q y se abrió %q", secret, opened)
	}
}

// TestSealIsRandomized comprueba que cifrar dos veces lo mismo da resultados distintos.
func TestSealIsRandomized(t *testing.T) {
	box, err := New(testKey(1), "totp")
	if err != nil {
		t.Fatal(err)
	}
	first, _ := box.Seal([]byte("igual"), "contexto")
	second, _ := box.Seal([]byte("igual"), "contexto")
	if bytes.Equal(first, second) {
		t.Error("dos cifrados del mismo dato salieron idénticos: el nonce no es aleatorio")
	}
}

// TestOpenRejectsWrongInputs comprueba que no abre con otro contexto, otra llave, otro
// propósito ni con el dato alterado, y que siempre responde con el mismo error.
func TestOpenRejectsWrongInputs(t *testing.T) {
	box, err := New(testKey(1), "totp")
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal([]byte("secreto"), "usuario-1")
	if err != nil {
		t.Fatal(err)
	}

	otherKey, _ := New(testKey(2), "totp")
	otherPurpose, _ := New(testKey(1), "files")
	tampered := append([]byte(nil), sealed...)
	tampered[len(tampered)-1] ^= 0x01
	wrongVersion := append([]byte(nil), sealed...)
	wrongVersion[0] = 9

	cases := []struct {
		name    string
		box     *Box
		data    []byte
		context string
	}{
		{"otro contexto", box, sealed, "usuario-2"},
		{"otra llave maestra", otherKey, sealed, "usuario-1"},
		{"otro propósito", otherPurpose, sealed, "usuario-1"},
		{"dato alterado", box, tampered, "usuario-1"},
		{"versión desconocida", box, wrongVersion, "usuario-1"},
		{"dato demasiado corto", box, sealed[:10], "usuario-1"},
		{"dato vacío", box, nil, "usuario-1"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := testCase.box.Open(testCase.data, testCase.context)
			if !errors.Is(err, ErrOpen) {
				t.Errorf("se esperaba ErrOpen y llegó: %v", err)
			}
		})
	}
}

// TestNewValidatesInputs comprueba que New rechaza una llave de otro tamaño o sin propósito.
func TestNewValidatesInputs(t *testing.T) {
	if _, err := New(make([]byte, 16), "totp"); err == nil {
		t.Error("una llave de 16 bytes debía rechazarse")
	}
	if _, err := New(testKey(1), ""); err == nil {
		t.Error("un propósito vacío debía rechazarse")
	}
}

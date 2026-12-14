package auth

import (
	"bytes"
	"net/url"
	"strings"
	"testing"
	"time"
)

// rfcSecret es el secreto de los ejemplos de los RFC 4226 y 6238 (el texto ASCII
// «12345678901234567890»).
var rfcSecret = []byte("12345678901234567890")

// TestTOTPCodeMatchesRFC4226 comprueba el cálculo contra los valores del apéndice D del RFC
// 4226 (HOTP de 6 dígitos para los contadores 0 a 9).
func TestTOTPCodeMatchesRFC4226(t *testing.T) {
	expected := []string{
		"755224", "287082", "359152", "969429", "338314",
		"254676", "287922", "162583", "399871", "520489",
	}
	for counter, want := range expected {
		if got := totpCode(rfcSecret, int64(counter)); got != want {
			t.Errorf("contador %d: se esperaba %s y salió %s", counter, want, got)
		}
	}
}

// TestTOTPCodeMatchesRFC6238 comprueba el cálculo contra los valores del apéndice B del RFC
// 6238 para SHA-1. El RFC da códigos de 8 dígitos; los de 6 son sus últimos 6 dígitos.
func TestTOTPCodeMatchesRFC6238(t *testing.T) {
	cases := []struct {
		unix int64
		want string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
		{20000000000, "353130"},
	}
	for _, testCase := range cases {
		step := totpStep(time.Unix(testCase.unix, 0))
		if got := totpCode(rfcSecret, step); got != testCase.want {
			t.Errorf("instante %d: se esperaba %s y salió %s", testCase.unix, testCase.want, got)
		}
	}
}

// TestVerifyTOTPWindow comprueba que se aceptan el periodo actual y sus vecinos, y nada más.
func TestVerifyTOTPWindow(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	current := totpStep(now)

	for offset := int64(-2); offset <= 2; offset++ {
		code := totpCode(rfcSecret, current+offset)
		step, ok := verifyTOTP(rfcSecret, code, now, 0)
		wantOK := offset >= -1 && offset <= 1
		if ok != wantOK {
			t.Errorf("periodo %+d: aceptado=%v y se esperaba %v", offset, ok, wantOK)
		}
		if ok && step != current+offset {
			t.Errorf("periodo %+d: devolvió el periodo %d y se esperaba %d", offset, step, current+offset)
		}
	}
}

// TestVerifyTOTPRejectsReplay comprueba que un código ya usado no se acepta otra vez.
func TestVerifyTOTPRejectsReplay(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	code := totpCode(rfcSecret, totpStep(now))

	step, ok := verifyTOTP(rfcSecret, code, now, 0)
	if !ok {
		t.Fatal("el código vigente debía aceptarse la primera vez")
	}
	if _, ok := verifyTOTP(rfcSecret, code, now, step); ok {
		t.Error("el mismo código se aceptó dos veces")
	}
	// El código del periodo anterior tampoco, porque es anterior al último usado.
	previous := totpCode(rfcSecret, totpStep(now)-1)
	if _, ok := verifyTOTP(rfcSecret, previous, now, step); ok {
		t.Error("se aceptó un código anterior al último usado")
	}
	// El del periodo siguiente sí.
	next := totpCode(rfcSecret, totpStep(now)+1)
	if _, ok := verifyTOTP(rfcSecret, next, now, step); !ok {
		t.Error("el código del periodo siguiente debía aceptarse")
	}
}

// TestVerifyTOTPRejectsBadInput comprueba que solo se aceptan textos con forma de código.
func TestVerifyTOTPRejectsBadInput(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	for _, code := range []string{"", "12345", "1234567", "abcdef", "12 456", "１２３４５６"} {
		if _, ok := verifyTOTP(rfcSecret, code, now, 0); ok {
			t.Errorf("el texto %q no debía aceptarse como código", code)
		}
	}
}

// TestNormalizeCode comprueba que se quitan los espacios que el usuario teclea.
func TestNormalizeCode(t *testing.T) {
	for input, want := range map[string]string{
		"123456":    "123456",
		"123 456":   "123456",
		" 123 456 ": "123456",
		"12\t34 56": "123456",
	} {
		if got := normalizeCode(input); got != want {
			t.Errorf("normalizeCode(%q) = %q y se esperaba %q", input, got, want)
		}
	}
}

// TestNewTOTPSecretIsRandom comprueba el tamaño del secreto y que no se repite.
func TestNewTOTPSecretIsRandom(t *testing.T) {
	first, err := newTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	second, _ := newTOTPSecret()
	if len(first) != totpSecretSize {
		t.Errorf("el secreto debía medir %d bytes y mide %d", totpSecretSize, len(first))
	}
	if bytes.Equal(first, second) {
		t.Error("dos secretos salieron iguales")
	}
}

// TestTOTPURI comprueba que la dirección otpauth:// trae lo que las apps autenticadoras esperan.
func TestTOTPURI(t *testing.T) {
	uri := totpURI(rfcSecret, "Konto", "ana@ejemplo.mx")
	parsed, err := url.Parse(uri)
	if err != nil {
		t.Fatalf("la dirección no se pudo interpretar: %v", err)
	}
	if parsed.Scheme != "otpauth" || parsed.Host != "totp" {
		t.Errorf("esquema o tipo inesperados: %s", uri)
	}
	if parsed.Path != "/Konto:ana@ejemplo.mx" {
		t.Errorf("etiqueta inesperada: %q", parsed.Path)
	}
	query := parsed.Query()
	// GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ es «12345678901234567890» en base32.
	if query.Get("secret") != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" {
		t.Errorf("secreto inesperado: %q", query.Get("secret"))
	}
	if query.Get("issuer") != "Konto" || query.Get("digits") != "6" || query.Get("period") != "30" || query.Get("algorithm") != "SHA1" {
		t.Errorf("parámetros inesperados: %v", query)
	}
	if strings.Contains(query.Get("secret"), "=") {
		t.Error("el secreto no debe llevar relleno")
	}
}

// TestQRPNG comprueba que el código QR sale como una imagen PNG.
func TestQRPNG(t *testing.T) {
	image, err := qrPNG(totpURI(rfcSecret, "Konto", "ana@ejemplo.mx"))
	if err != nil {
		t.Fatalf("qrPNG devolvió un error inesperado: %v", err)
	}
	pngSignature := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if !bytes.HasPrefix(image, pngSignature) {
		t.Error("el resultado no empieza con la firma de PNG")
	}
}

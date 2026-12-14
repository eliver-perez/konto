package auth

import (
	"bytes"
	"net/netip"
	"strings"
	"testing"
)

// TestNewTokenFormat comprueba la forma del token y que su hash es el que se busca después.
func TestNewTokenFormat(t *testing.T) {
	plain, hash := newToken()
	if !validTokenFormat(plain) {
		t.Errorf("el token generado no tiene la forma esperada: %q", plain)
	}
	if len(hash) != 32 || !bytes.Equal(hash, hashToken(plain)) {
		t.Error("el hash del token no coincide con hashToken")
	}
	other, _ := newToken()
	if other == plain {
		t.Error("dos tokens salieron iguales")
	}
}

// TestValidTokenFormat comprueba que se descarta lo que no tiene forma de token.
func TestValidTokenFormat(t *testing.T) {
	valid, _ := newToken()
	invalid := []string{
		"",
		"corto",
		valid + "x",
		valid[:len(valid)-1] + "=",
		valid[:len(valid)-1] + "/",
		strings.Repeat(" ", tokenLength),
	}
	for _, token := range invalid {
		if validTokenFormat(token) {
			t.Errorf("el texto %q no debía aceptarse como token", token)
		}
	}
}

// TestRecoveryCodes comprueba la cantidad, la forma y la unicidad de los códigos de
// recuperación, y que cada código en claro corresponde a su hash.
func TestRecoveryCodes(t *testing.T) {
	plain, hashes := newRecoveryCodes()
	if len(plain) != RecoveryCodeCount || len(hashes) != RecoveryCodeCount {
		t.Fatalf("se esperaban %d códigos y hay %d (hash: %d)", RecoveryCodeCount, len(plain), len(hashes))
	}
	seen := map[string]bool{}
	for index, code := range plain {
		if len(code) != 19 || strings.Count(code, "-") != 3 {
			t.Errorf("el código %q no tiene la forma xxxx-xxxx-xxxx-xxxx", code)
		}
		if seen[code] {
			t.Errorf("el código %q está repetido", code)
		}
		seen[code] = true

		normalized, ok := normalizeRecoveryCode(code)
		if !ok {
			t.Errorf("el código %q no se reconoce al normalizarlo", code)
			continue
		}
		if !bytes.Equal(hashRecoveryCode(normalized), hashes[index]) {
			t.Errorf("el hash del código %q no coincide con el guardado", code)
		}
	}
}

// TestNormalizeRecoveryCode comprueba que se aceptan mayúsculas, espacios y la falta de
// guiones, y que se rechaza lo que no es un código.
func TestNormalizeRecoveryCode(t *testing.T) {
	accepted := map[string]string{
		"abcd-efgh-jkmn-pqrs":   "abcdefghjkmnpqrs",
		"ABCD-EFGH-JKMN-PQRS":   "abcdefghjkmnpqrs",
		"abcdefghjkmnpqrs":      "abcdefghjkmnpqrs",
		" abcd efgh jkmn pqrs ": "abcdefghjkmnpqrs",
		"2345-6789-abcd-efgh":   "23456789abcdefgh",
	}
	for input, want := range accepted {
		got, ok := normalizeRecoveryCode(input)
		if !ok || got != want {
			t.Errorf("normalizeRecoveryCode(%q) = %q, %v; se esperaba %q", input, got, ok, want)
		}
	}
	rejected := []string{
		"",
		"123456",
		"abcd-efgh-jkmn",
		"abcd-efgh-jkmn-pqrs-tuvw",
		"abcd-efgh-jkmn-pqr0",
		"abcd-efgh-jkmn-pqrl",
		"abcd_efgh_jkmn_pqrs",
	}
	for _, input := range rejected {
		if _, ok := normalizeRecoveryCode(input); ok {
			t.Errorf("el texto %q no debía aceptarse como código de recuperación", input)
		}
	}
}

// TestDeviceLabel comprueba la descripción de los navegadores más comunes.
func TestDeviceLabel(t *testing.T) {
	cases := map[string]string{
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36":                      "Chrome en macOS",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.1 Safari/605.1.15":                      "Safari en macOS",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 19_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.1 Mobile/15E148 Safari/604.1":    "Safari en iPhone",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 19_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/143.0.0.0 Mobile/15E148 Safari/604.1": "Chrome en iPhone",
		"Mozilla/5.0 (Linux; Android 16; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Mobile Safari/537.36":                      "Chrome en Android",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36 Edg/143.0.0.0":              "Edge en Windows",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:145.0) Gecko/20100101 Firefox/145.0":                                                           "Firefox en Windows",
		"Mozilla/5.0 (X11; Linux x86_64; rv:145.0) Gecko/20100101 Firefox/145.0":                                                                     "Firefox en Linux",
		"Mozilla/5.0 (Linux; Android 16; SM-S938B) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/29.0 Chrome/136.0.0.0 Mobile Safari/537.36": "Samsung Internet en Android",
		"curl/8.7.1": "curl",
		"":           "Dispositivo desconocido",
	}
	for userAgent, want := range cases {
		if got := DeviceLabel(userAgent); got != want {
			t.Errorf("DeviceLabel(%q) = %q y se esperaba %q", userAgent, got, want)
		}
	}
}

// TestApproximateIP comprueba que la dirección se muestra sin su parte final.
func TestApproximateIP(t *testing.T) {
	cases := map[string]string{
		"189.203.45.67":          "189.203.45.x",
		"127.0.0.1":              "127.0.0.x",
		"::ffff:189.203.45.67":   "189.203.45.x",
		"2806:2f0:9121:4a00::17": "2806:2f0:9121::/48",
	}
	for input, want := range cases {
		if got := ApproximateIP(netip.MustParseAddr(input)); got != want {
			t.Errorf("ApproximateIP(%s) = %q y se esperaba %q", input, got, want)
		}
	}
	if got := ApproximateIP(netip.Addr{}); got != "" {
		t.Errorf("una dirección desconocida debía dar vacío y dio %q", got)
	}
}

// TestNormalizeEmail comprueba la forma canónica del correo.
func TestNormalizeEmail(t *testing.T) {
	if got := NormalizeEmail("  Ana.Pérez@Ejemplo.MX "); got != "ana.pérez@ejemplo.mx" {
		t.Errorf("correo normalizado inesperado: %q", got)
	}
}

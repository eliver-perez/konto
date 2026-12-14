package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // TOTP (RFC 6238) usa HMAC-SHA1: es lo que entienden todas las apps autenticadoras.
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"

	"rsc.io/qr"
)

// Parámetros de TOTP (sección 5.4): RFC 6238 con 6 dígitos y periodo de 30 segundos.
const (
	totpDigits     = 6
	totpPeriod     = 30
	totpSecretSize = 20
	// totpSkew es cuántos periodos antes y después del actual se aceptan, para tolerar relojes
	// desfasados y el tiempo que tarda el usuario en teclear.
	totpSkew = 1
)

// secretEncoding es la forma en que se escribe el secreto para las apps autenticadoras:
// base32 sin relleno.
var secretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newTOTPSecret genera un secreto TOTP al azar.
func newTOTPSecret() ([]byte, error) {
	secret := make([]byte, totpSecretSize)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("no se pudo generar el secreto: %w", err)
	}
	return secret, nil
}

// totpStep devuelve el número de periodo de 30 segundos que corresponde a un instante.
func totpStep(at time.Time) int64 {
	return at.Unix() / totpPeriod
}

// totpCode calcula el código de un periodo (HOTP, RFC 4226, con el periodo como contador).
func totpCode(secret []byte, step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))

	mac := hmac.New(sha1.New, secret)
	mac.Write(counter[:])
	sum := mac.Sum(nil)

	// Truncamiento dinámico: los 4 bits bajos del último byte dicen dónde empiezan los 31
	// bits que se convierten en el código.
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, value%1000000)
}

// verifyTOTP comprueba un código contra el secreto en el instante now. Acepta el periodo
// actual y los vecinos, pero nunca un periodo menor o igual a lastStep: un código ya usado
// no se acepta otra vez (RFC 6238, sección 5.2).
//
// Devuelve el periodo con el que coincidió, para guardarlo como nuevo lastStep.
func verifyTOTP(secret []byte, code string, now time.Time, lastStep int64) (step int64, ok bool) {
	if !isTOTPCode(code) {
		return 0, false
	}
	current := totpStep(now)
	matched := int64(-1)
	// Se revisan siempre todos los periodos, para que el tiempo no dependa de cuál coincide.
	for candidate := current - totpSkew; candidate <= current+totpSkew; candidate++ {
		expected := totpCode(secret, candidate)
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 && candidate > lastStep {
			matched = candidate
		}
	}
	if matched < 0 {
		return 0, false
	}
	return matched, true
}

// isTOTPCode dice si un texto tiene la forma de un código TOTP: exactamente 6 dígitos.
func isTOTPCode(code string) bool {
	if len(code) != totpDigits {
		return false
	}
	for index := 0; index < len(code); index++ {
		if code[index] < '0' || code[index] > '9' {
			return false
		}
	}
	return true
}

// normalizeCode quita los espacios que el usuario pudo teclear dentro de un código
// («123 456»).
func normalizeCode(code string) string {
	return strings.Join(strings.Fields(code), "")
}

// encodeTOTPSecret escribe el secreto en base32, que es como se captura a mano en una app
// autenticadora.
func encodeTOTPSecret(secret []byte) string {
	return secretEncoding.EncodeToString(secret)
}

// totpURI arma la dirección otpauth:// que codifica el código QR. issuer es el nombre que
// muestra la app autenticadora («Konto») y account el correo del usuario.
func totpURI(secret []byte, issuer string, account string) string {
	parameters := url.Values{}
	parameters.Set("secret", encodeTOTPSecret(secret))
	parameters.Set("issuer", issuer)
	parameters.Set("algorithm", "SHA1")
	parameters.Set("digits", fmt.Sprint(totpDigits))
	parameters.Set("period", fmt.Sprint(totpPeriod))
	label := url.PathEscape(issuer + ":" + account)
	return "otpauth://totp/" + label + "?" + parameters.Encode()
}

// qrPNG genera el código QR de un texto como imagen PNG. El QR se genera en el servidor para
// que el secreto no pase por ningún servicio externo.
func qrPNG(text string) ([]byte, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, fmt.Errorf("no se pudo generar el código QR: %w", err)
	}
	// 6 pixeles por módulo: nítido en pantalla sin que la imagen pese de más.
	code.Scale = 6
	return code.PNG(), nil
}

// CodeForSecret calcula el código TOTP que una app autenticadora mostraría en el instante
// indicado para un secreto escrito en base32. No interviene en la verificación: lo usan las
// pruebas, que hacen el papel de la app del usuario.
func CodeForSecret(base32Secret string, at time.Time) (string, error) {
	secret, err := secretEncoding.DecodeString(strings.ToUpper(strings.TrimSpace(base32Secret)))
	if err != nil {
		return "", fmt.Errorf("el secreto no es base32 válido: %w", err)
	}
	return totpCode(secret, totpStep(at)), nil
}

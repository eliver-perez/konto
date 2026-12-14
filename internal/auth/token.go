package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// tokenBytes es el tamaño de los tokens aleatorios: sesiones, dispositivos y enlaces de un
// solo uso (sección 5.2: 32 bytes).
const tokenBytes = 32

// tokenLength es la longitud del token ya escrito en base64 para URL, sin relleno.
const tokenLength = 43

// newToken genera un token aleatorio. Devuelve el valor que se entrega al usuario (en una
// cookie o en un enlace) y su hash SHA-256, que es lo único que se guarda en la base: quien
// lea la base no puede reconstruir el token.
func newToken() (plain string, hash []byte) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		// Sin generador de números al azar no hay seguridad posible: mejor detenerse.
		panic("no se pudieron generar bytes al azar: " + err.Error())
	}
	plain = base64.RawURLEncoding.EncodeToString(raw)
	return plain, hashToken(plain)
}

// hashToken calcula el hash con el que se busca un token en la base.
func hashToken(plain string) []byte {
	sum := sha256.Sum256([]byte(plain))
	return sum[:]
}

// validTokenFormat dice si un texto tiene la forma de un token: 43 caracteres de base64 para
// URL. Permite descartar basura sin consultar la base.
func validTokenFormat(plain string) bool {
	if len(plain) != tokenLength {
		return false
	}
	for index := 0; index < len(plain); index++ {
		character := plain[index]
		isLetter := (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')
		isDigit := character >= '0' && character <= '9'
		if !isLetter && !isDigit && character != '-' && character != '_' {
			return false
		}
	}
	return true
}

// newCSRFToken genera el token que acompaña a una sesión para proteger las peticiones que
// modifican datos (encabezado X-CSRF-Token).
func newCSRFToken() string {
	plain, _ := newToken()
	return plain
}

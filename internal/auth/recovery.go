package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"strings"
)

// Forma de los códigos de recuperación (sección 5.4): 10 códigos de un solo uso.
const (
	// RecoveryCodeCount es cuántos códigos se generan cada vez.
	RecoveryCodeCount = 10
	// recoveryCodeLength es el número de caracteres de un código, sin contar los guiones.
	recoveryCodeLength = 16
	// recoveryGroupSize es cada cuántos caracteres se pone un guion: xxxx-xxxx-xxxx-xxxx.
	recoveryGroupSize = 4
)

// recoveryAlphabet son los 31 caracteres de los códigos: letras y números que no se
// confunden entre sí al leerlos o copiarlos (sin 0, 1, i, l, o).
//
// 16 caracteres de un alfabeto de 31 dan unos 79 bits de azar: aunque alguien obtuviera los
// hash guardados, no podría encontrar los códigos por fuerza bruta.
const recoveryAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

// newRecoveryCodes genera los códigos de recuperación. Devuelve los códigos como se le
// muestran al usuario (una sola vez) y los hash que se guardan.
func newRecoveryCodes() (plain []string, hashes [][]byte) {
	plain = make([]string, 0, RecoveryCodeCount)
	hashes = make([][]byte, 0, RecoveryCodeCount)
	for range RecoveryCodeCount {
		code := randomRecoveryCode()
		plain = append(plain, formatRecoveryCode(code))
		hashes = append(hashes, hashRecoveryCode(code))
	}
	return plain, hashes
}

// randomRecoveryCode genera los 16 caracteres de un código, todos igual de probables.
func randomRecoveryCode() string {
	// Para que cada carácter sea igual de probable se descartan los bytes que caen en el
	// último tramo incompleto (248 = 31 × 8).
	const limit = 248
	code := make([]byte, 0, recoveryCodeLength)
	buffer := make([]byte, 32)
	for len(code) < recoveryCodeLength {
		if _, err := rand.Read(buffer); err != nil {
			panic("no se pudieron generar bytes al azar: " + err.Error())
		}
		for _, value := range buffer {
			if value >= limit {
				continue
			}
			code = append(code, recoveryAlphabet[int(value)%len(recoveryAlphabet)])
			if len(code) == recoveryCodeLength {
				break
			}
		}
	}
	return string(code)
}

// formatRecoveryCode separa el código en grupos de 4 con guiones, para leerlo mejor.
func formatRecoveryCode(code string) string {
	var formatted strings.Builder
	for index := 0; index < len(code); index += recoveryGroupSize {
		if index > 0 {
			formatted.WriteByte('-')
		}
		formatted.WriteString(code[index : index+recoveryGroupSize])
	}
	return formatted.String()
}

// normalizeRecoveryCode deja un código tecleado por el usuario en su forma canónica:
// minúsculas, sin guiones ni espacios. Devuelve false si no tiene la forma de un código.
func normalizeRecoveryCode(input string) (string, bool) {
	var code strings.Builder
	for _, character := range strings.ToLower(input) {
		if character == '-' || character == ' ' || character == '\t' {
			continue
		}
		if !strings.ContainsRune(recoveryAlphabet, character) {
			return "", false
		}
		code.WriteRune(character)
	}
	if code.Len() != recoveryCodeLength {
		return "", false
	}
	return code.String(), true
}

// hashRecoveryCode calcula el hash con el que se guarda y se busca un código (en su forma
// canónica). SHA-256 basta porque el código es aleatorio y largo.
func hashRecoveryCode(code string) []byte {
	sum := sha256.Sum256([]byte("konto-recovery:" + code))
	return sum[:]
}

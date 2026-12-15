// Package merchant convierte la descripción de un movimiento en la clave de su comercio
// (merchant_key, sección 12.1 de la especificación).
//
// La descripción que pone un banco cambia de un cargo a otro aunque sea el mismo comercio:
// trae números de referencia, de autorización, folios, fechas, el número de sucursal o el
// prefijo del procesador de pagos. La clave quita todo eso para que «NETFLIX.COM 866-579» y
// «NETFLIX.COM 866-123» sean el mismo comercio. La usan las reglas de categorización (sección
// 8.5) y, en etapas siguientes, el análisis de cargos recurrentes y gasto hormiga.
//
// Las reglas viven aquí, con pruebas (merchant_test.go). Cambiarlas cambia las claves de los
// movimientos nuevos, no las de los que ya están guardados.
package merchant

import (
	"regexp"
	"strings"
	"unicode"
)

// MaxLength es el largo máximo de una clave, en caracteres.
const MaxLength = 100

// accents son las letras con acento, diéresis o tilde que se escriben en español (o que
// aparecen en las descripciones de los bancos), con su letra sin marca, ya en mayúsculas.
var accents = map[rune]rune{
	'Á': 'A', 'À': 'A', 'Â': 'A', 'Ä': 'A', 'Ã': 'A',
	'É': 'E', 'È': 'E', 'Ê': 'E', 'Ë': 'E',
	'Í': 'I', 'Ì': 'I', 'Î': 'I', 'Ï': 'I',
	'Ó': 'O', 'Ò': 'O', 'Ô': 'O', 'Ö': 'O', 'Õ': 'O',
	'Ú': 'U', 'Ù': 'U', 'Û': 'U', 'Ü': 'U',
	'Ñ': 'N', 'Ç': 'C',
}

// processorPrefix reconoce el prefijo de un procesador de pagos al inicio de la descripción,
// pegado a un asterisco: «CLIP*TACOS EL GÜERO», «MERPAGO *FARMACIA». El nombre del comercio es
// lo que sigue.
var processorPrefix = regexp.MustCompile(`^(CLIP|MERPAGO|MERCADOPAGO|MP|SR|PAYPAL|IZETTLE|ZETTLE|SQ|SUMUP|OPENPAY|CONEKTA|BILLPOCKET|GETNET|STRIPE)\s*\*\s*`)

// separators son los caracteres que separan palabras: todo lo que no es letra, dígito o espacio.
var separators = regexp.MustCompile(`[^A-Z0-9 ]+`)

// shortDate reconoce una fecha escrita como día y mes abreviado, con o sin año: «15DIC»,
// «03ENE26», «1FEB2026».
var shortDate = regexp.MustCompile(`^[0-9]{1,2}(ENE|FEB|MAR|ABR|MAY|JUN|JUL|AGO|SEP|SET|OCT|NOV|DIC)([0-9]{2}|[0-9]{4})?$`)

// referenceWords son palabras que solo anuncian un número de referencia, autorización o folio;
// se quitan junto con el número.
var referenceWords = map[string]bool{
	"AUT":          true,
	"AUTH":         true,
	"AUTORIZ":      true,
	"AUTORIZACION": true,
	"REF":          true,
	"REFERENCIA":   true,
	"FOLIO":        true,
	"RASTREO":      true,
	"TRX":          true,
	"OPER":         true,
	"OPERACION":    true,
}

// Key devuelve la clave del comercio de una descripción: en mayúsculas, sin acentos, sin
// números de referencia, autorización, folios ni fechas, sin el prefijo del procesador de
// pagos y con los espacios compactados. Una descripción sin nada reconocible da una clave vacía.
//
// Ejemplos: «NETFLIX.COM 866-579» → «NETFLIX COM»; «OXXO GASOLINERA 1234 MTY» → «OXXO
// GASOLINERA MTY»; «CLIP*Tacos El Güero» → «TACOS EL GUERO».
func Key(description string) string {
	text := plain(description)
	if rest := processorPrefix.ReplaceAllString(text, ""); hasLetter(rest) {
		text = rest
	}
	text = separators.ReplaceAllString(text, " ")

	words := []string{}
	for _, word := range strings.Fields(text) {
		if isReference(word) || referenceWords[word] {
			continue
		}
		words = append(words, word)
	}
	key := strings.Join(words, " ")
	if runes := []rune(key); len(runes) > MaxLength {
		key = strings.TrimSpace(string(runes[:MaxLength]))
	}
	return key
}

// plain pasa el texto a mayúsculas y le quita acentos, diéresis y tildes.
func plain(text string) string {
	var builder strings.Builder
	builder.Grow(len(text))
	for _, letter := range strings.ToUpper(text) {
		if replacement, ok := accents[letter]; ok {
			letter = replacement
		}
		builder.WriteRune(letter)
	}
	return builder.String()
}

// hasLetter dice si el texto tiene al menos una letra.
func hasLetter(text string) bool {
	for _, letter := range text {
		if unicode.IsLetter(letter) {
			return true
		}
	}
	return false
}

// isReference dice si una palabra es un número de referencia, de autorización, de sucursal, un
// folio o una fecha: tiene al menos tantos dígitos como letras («866», «REF123456», «A12»), o
// es una fecha corta («15DIC»). Una palabra con pocos dígitos entre muchas letras se conserva:
// es parte del nombre («7ELEVEN»).
func isReference(word string) bool {
	if shortDate.MatchString(word) {
		return true
	}
	digits, letters := 0, 0
	for _, letter := range word {
		switch {
		case unicode.IsDigit(letter):
			digits++
		case unicode.IsLetter(letter):
			letters++
		}
	}
	return digits > 0 && digits >= letters
}

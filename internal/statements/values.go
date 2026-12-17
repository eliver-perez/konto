package statements

import (
	"regexp"
	"strings"
	"time"
	"unicode"
)

// maxAmountDigits limita las cifras de un importe para no desbordar los centavos.
const maxAmountDigits = 15

// parseAmount lee un importe impreso y lo devuelve en centavos, siempre positivo (el signo lo
// decide la dirección). Acepta el signo de pesos, espacios y separadores de miles. El separador
// decimal es el último punto o coma seguido de exactamente dos cifras: así se leen igual 1,234.56
// y 1.234,56, y se toleran los errores comunes del OCR (1.234.56 o 1,234,56). Por eso el
// decimal_separator de un perfil no cambia la lectura de importes.
func parseAmount(text string) (int64, bool) {
	value := strings.Map(func(character rune) rune {
		if character == '$' || unicode.IsSpace(character) {
			return -1
		}
		return character
	}, text)
	value = strings.Trim(value, "+-")
	if len(value) < 4 {
		return 0, false
	}
	if separator := value[len(value)-3]; separator != '.' && separator != ',' {
		return 0, false
	}
	var cents int64
	digits := 0
	for index := 0; index < len(value); index++ {
		character := value[index]
		switch {
		case character >= '0' && character <= '9':
			digits++
			if digits > maxAmountDigits {
				return 0, false
			}
			cents = cents*10 + int64(character-'0')
		case (character == '.' || character == ',') && index > 0:
			// Separador de miles o el decimal: las posiciones ya se revisaron.
		default:
			return 0, false
		}
	}
	if digits < 3 {
		return 0, false
	}
	return cents, true
}

// Meses en español y su equivalente en inglés, que es lo que entiende time.Parse. Los nombres
// completos van primero para que «MARZO» no se lea como «MAR» más «ZO».
var spanishMonths = []struct{ spanish, english string }{
	{"ENERO", "JANUARY"}, {"FEBRERO", "FEBRUARY"}, {"MARZO", "MARCH"}, {"ABRIL", "APRIL"},
	{"MAYO", "MAY"}, {"JUNIO", "JUNE"}, {"JULIO", "JULY"}, {"AGOSTO", "AUGUST"},
	{"SEPTIEMBRE", "SEPTEMBER"}, {"SETIEMBRE", "SEPTEMBER"}, {"OCTUBRE", "OCTOBER"},
	{"NOVIEMBRE", "NOVEMBER"}, {"DICIEMBRE", "DECEMBER"},
	{"ENE", "JAN"}, {"ABR", "APR"}, {"AGO", "AUG"}, {"SEPT", "SEP"}, {"SET", "SEP"}, {"DIC", "DEC"},
}

// monthWord es una palabra de una fecha que puede ser un mes: letras, con algún cero que el OCR
// confundió con una O.
var monthWord = regexp.MustCompile(`[A-Z0]*[A-Z][A-Z0]*`)

// monthNames son los meses que una palabra corregida puede llegar a ser, en los dos idiomas.
var monthNames = map[string]bool{}

func init() {
	for _, month := range spanishMonths {
		monthNames[month.spanish] = true
		monthNames[month.english] = true
	}
	for month := time.January; month <= time.December; month++ {
		name := strings.ToUpper(month.String())
		monthNames[name] = true
		monthNames[name[:3]] = true
	}
}

// normalizeDate prepara una fecha impresa para time.Parse: mayúsculas, espacios sencillos, un
// cero leído en lugar de una O dentro del nombre del mes («0CT» es «OCT») y, si el perfil está
// en español, el mes traducido al inglés.
func normalizeDate(value string, spanish bool) string {
	value = strings.ToUpper(strings.Join(strings.Fields(value), " "))
	value = strings.TrimRight(value, ".:,;")
	return monthWord.ReplaceAllStringFunc(value, func(word string) string {
		fixed := strings.ReplaceAll(word, "0", "O")
		fixed = strings.TrimSuffix(fixed, ".")
		if !monthNames[fixed] {
			return word
		}
		if spanish {
			for _, month := range spanishMonths {
				if fixed == month.spanish {
					return month.english
				}
			}
		}
		return fixed
	})
}

// hasYear dice si un formato de fecha de Go trae el año.
func hasYear(layout string) bool {
	return strings.Contains(layout, "06")
}

// parseDate lee una fecha impresa con alguno de los formatos y la devuelve como AAAA-MM-DD. Si el
// formato no trae año, lo deduce con reference (AAAA-MM-DD): el año que deja la fecha más cerca
// de la referencia. inferred dice si el año se dedujo.
func parseDate(value string, formats []string, spanish bool, reference string) (date string, inferred bool, ok bool) {
	normalized := normalizeDate(value, spanish)
	if normalized == "" {
		return "", false, false
	}
	// Los meses se leen sin importar mayúsculas, pero el texto fijo del formato («de») no: se
	// prueba el valor en mayúsculas y en minúsculas.
	for _, layout := range formats {
		parsed, err := time.Parse(layout, normalized)
		if err != nil {
			parsed, err = time.Parse(layout, strings.ToLower(normalized))
		}
		if err != nil {
			continue
		}
		if hasYear(layout) {
			if parsed.Year() < 1990 || parsed.Year() > 2100 {
				continue
			}
			return parsed.Format(time.DateOnly), false, true
		}
		withYear, found := closestYear(parsed.Month(), parsed.Day(), reference)
		if !found {
			continue
		}
		return withYear, true, true
	}
	return "", false, false
}

// closestYear pone a un día y mes el año que lo deja más cerca de la fecha de referencia: un
// movimiento del 28 de diciembre en un corte del 5 de enero es del año anterior; una fecha límite
// del 9 de enero en un corte del 20 de diciembre es del año siguiente.
func closestYear(month time.Month, day int, reference string) (string, bool) {
	anchor, err := time.Parse(time.DateOnly, reference)
	if err != nil {
		return "", false
	}
	best := time.Time{}
	bestDistance := time.Duration(1<<63 - 1)
	for year := anchor.Year() - 1; year <= anchor.Year()+1; year++ {
		candidate := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
		if candidate.Month() != month || candidate.Day() != day {
			// El 29 de febrero de un año que no es bisiesto.
			continue
		}
		distance := candidate.Sub(anchor)
		if distance < 0 {
			distance = -distance
		}
		if distance < bestDistance {
			best, bestDistance = candidate, distance
		}
	}
	if best.IsZero() {
		return "", false
	}
	return best.Format(time.DateOnly), true
}

// normalizeText prepara un texto para compararlo sin importar mayúsculas ni espacios.
func normalizeText(text string) string {
	return strings.ToUpper(strings.Join(strings.Fields(text), " "))
}

// cleanDescription deja una descripción en un solo renglón, sin espacios de más ni signos sueltos
// en las orillas, y con un máximo de 500 caracteres (como la columna de la base).
func cleanDescription(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	text = strings.Trim(text, " -|:;,")
	if runes := []rune(text); len(runes) > 500 {
		text = string(runes[:500])
	}
	return text
}

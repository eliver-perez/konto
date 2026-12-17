package extract

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ocrWord es una palabra que reconoció Tesseract, con su posición en la imagen (en pixeles) y su
// confianza (0 a 100).
type ocrWord struct {
	left, top, width int
	confidence       float64
	text             string
}

// ocrLine son las palabras de un renglón de Tesseract.
type ocrLine struct {
	top   int
	words []ocrWord
}

// parseTSV arma los renglones de una página a partir de la salida TSV de Tesseract. Para que el
// texto se parezca al de pdftotext -layout (y los perfiles lean igual el PDF de texto y el
// escaneado), cada palabra se coloca en la columna que le toca por su posición: el ancho de un
// carácter es la mediana del ancho de las letras de la página y la columna cero es la palabra más
// a la izquierda. La confianza del renglón es la media de la de sus palabras.
func parseTSV(output string) []Line {
	groups := map[string]*ocrLine{}
	var order []string
	var widths []float64
	minLeft := math.MaxInt
	for _, row := range strings.Split(output, "\n") {
		fields := strings.Split(row, "\t")
		if len(fields) < 12 || fields[0] != "5" {
			continue
		}
		text := strings.TrimSpace(fields[11])
		confidence, err := strconv.ParseFloat(fields[10], 64)
		if text == "" || err != nil || confidence < 0 || isSpeck(text, confidence) {
			continue
		}
		left, errLeft := strconv.Atoi(fields[6])
		top, errTop := strconv.Atoi(fields[7])
		width, errWidth := strconv.Atoi(fields[8])
		if errLeft != nil || errTop != nil || errWidth != nil {
			continue
		}
		key := fields[2] + "/" + fields[3] + "/" + fields[4]
		group, ok := groups[key]
		if !ok {
			group = &ocrLine{top: top}
			groups[key] = group
			order = append(order, key)
		}
		group.top = min(group.top, top)
		group.words = append(group.words, ocrWord{left: left, top: top, width: width, confidence: confidence, text: text})
		if count := utf8.RuneCountInString(text); count >= 2 {
			widths = append(widths, float64(width)/float64(count))
		}
		minLeft = min(minLeft, left)
	}
	if len(order) == 0 {
		return nil
	}
	charWidth := median(widths)
	if charWidth <= 0 {
		charWidth = 1
	}
	list := make([]*ocrLine, 0, len(order))
	for _, key := range order {
		list = append(list, groups[key])
	}
	sort.SliceStable(list, func(a, b int) bool { return list[a].top < list[b].top })
	lines := make([]Line, 0, len(list))
	for _, group := range list {
		lines = append(lines, layoutLine(group, minLeft, charWidth))
	}
	return lines
}

// specksConfidence es la confianza por debajo de la cual una «palabra» que solo tiene signos
// (un punto, dos puntos, una coma) se toma por una mancha del escaneo y se descarta.
const specksConfidence = 60

// isSpeck dice si una palabra del OCR es una mancha: solo signos, sin letras ni cifras, y con poca
// confianza.
func isSpeck(text string, confidence float64) bool {
	if confidence >= specksConfidence {
		return false
	}
	return !hasLetterOrDigit(text)
}

// layoutLine escribe las palabras de un renglón en sus columnas y calcula su confianza de 0 a 1.
// Dos palabras con un hueco de menos de dos caracteres van separadas por un solo espacio (las de
// una misma frase); con un hueco mayor, la palabra va en su columna, con al menos dos espacios,
// como en pdftotext -layout.
func layoutLine(group *ocrLine, minLeft int, charWidth float64) Line {
	sort.SliceStable(group.words, func(a, b int) bool { return group.words[a].left < group.words[b].left })
	group.words = trimStrays(group.words, charWidth)
	var text strings.Builder
	length := 0
	total := 0.0
	previousEnd := 0
	for index, word := range group.words {
		column := int(math.Round(float64(word.left-minLeft) / charWidth))
		gap := float64(word.left - previousEnd)
		switch {
		case index == 0:
			text.WriteString(strings.Repeat(" ", max(column, 0)))
			length = max(column, 0)
		case gap < 2*charWidth:
			text.WriteByte(' ')
			length++
		default:
			spaces := max(column-length, 2)
			text.WriteString(strings.Repeat(" ", spaces))
			length += spaces
		}
		previousEnd = word.left + word.width
		text.WriteString(word.text)
		length += utf8.RuneCountInString(word.text)
		total += word.confidence
	}
	confidence := total / float64(len(group.words)) / 100
	return Line{Text: text.String(), Confidence: math.Max(0, math.Min(1, confidence))}
}

// strayGap es el hueco, en caracteres, que separa del resto del renglón a un signo suelto al
// principio o al final: un guion o unos dos puntos a tres o más caracteres de la palabra vecina
// son una mancha del escaneo, no parte del texto.
const strayGap = 3

// trimStrays quita las «palabras» de solo signos que quedaron sueltas al principio o al final de
// un renglón, lejos de las demás. Los signos pegados al texto, como el + de +120.00 o el (+) de
// «(+) CARGOS», se quedan.
func trimStrays(words []ocrWord, charWidth float64) []ocrWord {
	stray := func(word ocrWord, gap int) bool {
		return !hasLetterOrDigit(word.text) && float64(gap) >= strayGap*charWidth
	}
	for len(words) > 1 && stray(words[0], words[1].left-(words[0].left+words[0].width)) {
		words = words[1:]
	}
	for len(words) > 1 {
		last, previous := words[len(words)-1], words[len(words)-2]
		if !stray(last, last.left-(previous.left+previous.width)) {
			break
		}
		words = words[:len(words)-1]
	}
	return words
}

// hasLetterOrDigit dice si un texto tiene al menos una letra o una cifra.
func hasLetterOrDigit(text string) bool {
	return strings.ContainsFunc(text, func(character rune) bool {
		return unicode.IsLetter(character) || unicode.IsDigit(character)
	})
}

// median devuelve la mediana de unos números, o cero si no hay.
func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

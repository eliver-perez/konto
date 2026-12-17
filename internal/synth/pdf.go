// Package synth genera estados de cuenta sintéticos en PDF para las pruebas de la importación
// (sección 18 de la especificación): bancos de prueba inventados, con datos inventados, en una
// versión con texto y en otra rasterizada (solo imágenes) para probar el OCR. Nunca se usan PDF
// reales.
//
// El PDF se escribe a mano, sin dependencias: páginas tamaño carta con texto en las fuentes
// estándar Courier y Helvetica (no se incrustan) y, en la versión rasterizada, una imagen en
// grises por página.
package synth

import (
	"bytes"
	"fmt"
	"strings"
)

// Tamaño de página carta, en puntos.
const (
	pageWidth  = 612.0
	pageHeight = 792.0
)

// Fuentes estándar de PDF que usan los estados de cuenta sintéticos.
const (
	// FontMono es Courier: las tablas de movimientos van en fuente de ancho fijo para que
	// pdftotext -layout conserve sus columnas.
	FontMono = "F1"
	// FontSans es Helvetica en negritas: los títulos.
	FontSans = "F2"
)

// Text es un texto en una página: su posición (en puntos, desde la esquina inferior izquierda),
// su fuente y su tamaño.
type Text struct {
	X, Y  float64
	Font  string
	Size  float64
	Value string
}

// textPage es una página de texto.
type textPage struct {
	texts []Text
}

// imagePage es una página que es solo una imagen en grises, en JPEG.
type imagePage struct {
	width, height int
	jpeg          []byte
}

// document junta las páginas de un PDF y lo escribe.
type document struct {
	objects [][]byte
}

// add agrega un objeto y devuelve su número.
func (doc *document) add(body []byte) int {
	doc.objects = append(doc.objects, body)
	return len(doc.objects)
}

// set cambia el cuerpo de un objeto ya reservado.
func (doc *document) set(number int, body []byte) {
	doc.objects[number-1] = body
}

// stream arma un objeto de flujo con su diccionario.
func stream(dictionary string, data []byte) []byte {
	var body bytes.Buffer
	fmt.Fprintf(&body, "<< %s /Length %d >>\nstream\n", dictionary, len(data))
	body.Write(data)
	body.WriteString("\nendstream")
	return body.Bytes()
}

// bytes escribe el PDF completo: encabezado, objetos, tabla de referencias y cola.
func (doc *document) bytes(root int) []byte {
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(doc.objects))
	for index, body := range doc.objects {
		offsets[index] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n", index+1)
		out.Write(body)
		out.WriteString("\nendobj\n")
	}
	start := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(doc.objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(doc.objects)+1, root, start)
	return out.Bytes()
}

// TextPDF escribe un PDF con páginas de texto.
func TextPDF(pages [][]Text) []byte {
	list := make([]textPage, len(pages))
	for index, texts := range pages {
		list[index] = textPage{texts: texts}
	}
	return writePDF(list, nil)
}

// imagePDF escribe un PDF con una imagen por página.
func imagePDF(pages []imagePage) []byte {
	return writePDF(nil, pages)
}

// writePDF escribe un PDF con páginas de texto o de imagen (unas u otras).
func writePDF(texts []textPage, images []imagePage) []byte {
	doc := &document{}
	catalog := doc.add(nil)
	pagesNode := doc.add(nil)
	mono := doc.add([]byte("<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding /WinAnsiEncoding >>"))
	sans := doc.add([]byte("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>"))
	var kids []string
	for _, page := range texts {
		content := doc.add(stream("", textContent(page.texts)))
		resources := fmt.Sprintf("<< /Font << /%s %d 0 R /%s %d 0 R >> >>", FontMono, mono, FontSans, sans)
		number := doc.add([]byte(fmt.Sprintf(
			"<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %.0f %.0f] /Resources %s /Contents %d 0 R >>",
			pagesNode, pageWidth, pageHeight, resources, content)))
		kids = append(kids, fmt.Sprintf("%d 0 R", number))
	}
	for _, page := range images {
		image := doc.add(stream(fmt.Sprintf(
			"/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /DCTDecode",
			page.width, page.height), page.jpeg))
		drawing := []byte(fmt.Sprintf("q %.0f 0 0 %.0f 0 0 cm /Im1 Do Q", pageWidth, pageHeight))
		content := doc.add(stream("", drawing))
		number := doc.add([]byte(fmt.Sprintf(
			"<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %.0f %.0f] /Resources << /XObject << /Im1 %d 0 R >> >> /Contents %d 0 R >>",
			pagesNode, pageWidth, pageHeight, image, content)))
		kids = append(kids, fmt.Sprintf("%d 0 R", number))
	}
	doc.set(pagesNode, []byte(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids))))
	doc.set(catalog, []byte(fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesNode)))
	return doc.bytes(catalog)
}

// textContent arma el flujo de contenido de una página de texto.
func textContent(texts []Text) []byte {
	var out bytes.Buffer
	for _, text := range texts {
		fmt.Fprintf(&out, "BT /%s %.1f Tf %.2f %.2f Td (%s) Tj ET\n", text.Font, text.Size, text.X, text.Y, escape(text.Value))
	}
	return out.Bytes()
}

// escape pasa un texto a la codificación WinAnsi de las fuentes estándar y escapa los caracteres
// especiales de las cadenas de PDF. Para el español basta Latin-1 (acentos, ñ, ¿, ¡), que WinAnsi
// comparte; lo demás se cambia por «?».
func escape(value string) string {
	var out strings.Builder
	for _, character := range value {
		switch {
		case character == '\\' || character == '(' || character == ')':
			out.WriteByte('\\')
			out.WriteRune(character)
		case character >= 0x20 && character < 0x7f, character >= 0xa0 && character <= 0xff:
			out.WriteByte(byte(character))
		default:
			out.WriteByte('?')
		}
	}
	return out.String()
}

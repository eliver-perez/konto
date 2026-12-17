// Package extract saca el texto de un estado de cuenta en PDF (sección 10.2 de la
// especificación): primero el texto que trae el PDF, página por página, y para las páginas
// escaneadas, OCR con Tesseract.
//
// Usa los programas de Poppler (pdfinfo, pdftotext y pdftoppm) y tesseract como procesos
// externos, con las reglas de la sección 5.5: cada uno con tiempo límite, en un directorio
// temporal propio que se borra al terminar, con una ruta absoluta (nunca un shell) y con
// argumentos fijos; lo único que viene del usuario es el contenido del PDF, que se escribe en
// un archivo del temporal.
package extract

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Métodos de extracción (statement_imports.extraction_method).
const (
	// MethodText es el texto que trae el PDF.
	MethodText = "text"
	// MethodOCR es el texto reconocido en la imagen de una página escaneada.
	MethodOCR = "ocr"
)

// Valores por omisión de Options (sección 10.2).
const (
	// DefaultFileTimeout es el tiempo máximo para todo un archivo.
	DefaultFileTimeout = 120 * time.Second
	// DefaultPageTimeout es el tiempo máximo para el OCR de una página.
	DefaultPageTimeout = 30 * time.Second
	// DefaultMinUsefulChars es cuántas letras o cifras necesita una página para no ser escaneada.
	DefaultMinUsefulChars = 40
	// DefaultMaxPages es el número máximo de páginas de un PDF (sección 5.5).
	DefaultMaxPages = 30
	// DefaultLanguage es el idioma de Tesseract: español.
	DefaultLanguage = "spa"
	// ocrResolution son los puntos por pulgada de la imagen para el OCR.
	ocrResolution = 300
	// maxToolOutput es lo más que se lee de la salida de un programa (una página de texto o de
	// TSV de Tesseract cabe de sobra).
	maxToolOutput = 4 << 20
)

// Errores de Extract que se pueden explicar al usuario. Los demás son fallas del sistema.
var (
	// ErrUnreadable: el archivo no se pudo abrir como PDF (dañado o no es un PDF).
	ErrUnreadable = errors.New("el PDF no se pudo leer")
	// ErrPassword: el PDF pide contraseña para abrirlo.
	ErrPassword = errors.New("el PDF está protegido con contraseña")
	// ErrTooManyPages: el PDF pasa del máximo de páginas.
	ErrTooManyPages = errors.New("el PDF tiene demasiadas páginas")
	// ErrTimeout: se acabó el tiempo para leer el archivo o una página.
	ErrTimeout = errors.New("se acabó el tiempo para leer el PDF")
	// ErrNoText: ni el texto del PDF ni el OCR encontraron nada.
	ErrNoText = errors.New("el PDF no tiene texto legible")
)

// Line es un renglón de texto de una página.
type Line struct {
	Text string `json:"text"`
	// Confidence va de 0 a 1: 1 en el texto del PDF; en OCR, la confianza media que dio
	// Tesseract a las palabras del renglón.
	Confidence float64 `json:"confidence"`
}

// Page es una página del PDF con sus renglones, en orden.
type Page struct {
	// Number empieza en 1.
	Number int    `json:"number"`
	Method string `json:"method"`
	Lines  []Line `json:"lines"`
}

// Document es el texto de un PDF: sus páginas y el método, que es MethodOCR si alguna página se
// leyó con OCR.
type Document struct {
	Method string `json:"method"`
	Pages  []Page `json:"pages"`
}

// Options ajusta la extracción. Los ceros toman los valores por omisión.
type Options struct {
	FileTimeout    time.Duration
	PageTimeout    time.Duration
	MinUsefulChars int
	MaxPages       int
	Language       string
	// TempDir es la carpeta donde se crea el temporal de cada extracción; vacía, la del sistema.
	TempDir string
	// Pdftotext, Pdftoppm y Tesseract son las rutas configuradas de los programas
	// (KONTO_PDFTOTEXT, KONTO_PDFTOPPM y KONTO_TESSERACT); vacías, se buscan en el PATH. pdfinfo
	// se busca junto a pdftotext, porque vienen en el mismo paquete.
	Pdftotext string
	Pdftoppm  string
	Tesseract string
}

// tools son las rutas absolutas de los programas externos.
type tools struct {
	pdfinfo   string
	pdftotext string
	pdftoppm  string
	tesseract string
}

// Extractor saca el texto de los PDF con los programas instalados.
type Extractor struct {
	options Options
	tools   tools
}

// New busca los programas (en la ruta configurada o en el PATH) y prepara el extractor. Si falta
// alguno, dice cuál y qué paquete instalar.
func New(options Options) (*Extractor, error) {
	if options.FileTimeout <= 0 {
		options.FileTimeout = DefaultFileTimeout
	}
	if options.PageTimeout <= 0 {
		options.PageTimeout = DefaultPageTimeout
	}
	if options.MinUsefulChars <= 0 {
		options.MinUsefulChars = DefaultMinUsefulChars
	}
	if options.MaxPages <= 0 {
		options.MaxPages = DefaultMaxPages
	}
	if options.Language == "" {
		options.Language = DefaultLanguage
	}
	pdfinfo := ""
	if options.Pdftotext != "" {
		pdfinfo = filepath.Join(filepath.Dir(options.Pdftotext), "pdfinfo")
	}
	var found tools
	for _, tool := range []struct {
		name       string
		configured string
		target     *string
		install    string
	}{
		{"pdfinfo", pdfinfo, &found.pdfinfo, "poppler-utils"},
		{"pdftotext", options.Pdftotext, &found.pdftotext, "poppler-utils"},
		{"pdftoppm", options.Pdftoppm, &found.pdftoppm, "poppler-utils"},
		{"tesseract", options.Tesseract, &found.tesseract, "tesseract-ocr y tesseract-ocr-spa"},
	} {
		lookup := tool.name
		if tool.configured != "" {
			lookup = tool.configured
		}
		path, err := exec.LookPath(lookup)
		if err != nil {
			return nil, fmt.Errorf("extracción: no se encontró %s; instala %s", tool.name, tool.install)
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("extracción: ruta de %s: %w", tool.name, err)
		}
		*tool.target = absolute
	}
	return &Extractor{options: options, tools: found}, nil
}

// Extract saca el texto de un PDF: valida que se pueda abrir y que no pase del máximo de páginas,
// lee cada página con pdftotext -layout y pasa a OCR las que tienen menos de MinUsefulChars
// letras o cifras. Todo corre en un temporal propio que se borra al terminar.
func (extractor *Extractor) Extract(ctx context.Context, pdf []byte) (Document, error) {
	ctx, cancel := context.WithTimeout(ctx, extractor.options.FileTimeout)
	defer cancel()
	workdir, err := os.MkdirTemp(extractor.options.TempDir, "konto-extraccion-*")
	if err != nil {
		return Document{}, fmt.Errorf("extracción: no se pudo crear el temporal: %w", err)
	}
	defer os.RemoveAll(workdir)
	input := filepath.Join(workdir, "estado.pdf")
	if err := os.WriteFile(input, pdf, 0o600); err != nil {
		return Document{}, fmt.Errorf("extracción: no se pudo escribir el PDF temporal: %w", err)
	}
	pages, err := extractor.pageCount(ctx, workdir, input)
	if err != nil {
		return Document{}, err
	}
	document := Document{Method: MethodText}
	useful := 0
	for number := 1; number <= pages; number++ {
		page, err := extractor.readPage(ctx, workdir, input, number)
		if err != nil {
			return Document{}, err
		}
		if page.Method == MethodOCR {
			document.Method = MethodOCR
		}
		useful += usefulChars(page.Lines)
		document.Pages = append(document.Pages, page)
	}
	if useful == 0 {
		return Document{}, ErrNoText
	}
	return document, nil
}

// pageCount pide a pdfinfo el número de páginas y revisa el máximo.
func (extractor *Extractor) pageCount(ctx context.Context, workdir string, input string) (int, error) {
	output, stderr, err := extractor.run(ctx, workdir, extractor.tools.pdfinfo, input)
	if err != nil {
		if errors.Is(err, ErrTimeout) {
			return 0, err
		}
		if strings.Contains(strings.ToLower(stderr), "password") {
			return 0, ErrPassword
		}
		return 0, ErrUnreadable
	}
	for _, line := range strings.Split(string(output), "\n") {
		value, found := strings.CutPrefix(line, "Pages:")
		if !found {
			continue
		}
		pages, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || pages < 1 {
			return 0, ErrUnreadable
		}
		if pages > extractor.options.MaxPages {
			return 0, ErrTooManyPages
		}
		return pages, nil
	}
	return 0, ErrUnreadable
}

// readPage lee una página con pdftotext -layout y, si tiene muy poco texto, con OCR.
func (extractor *Extractor) readPage(ctx context.Context, workdir string, input string, number int) (Page, error) {
	page := strconv.Itoa(number)
	output, _, err := extractor.run(ctx, workdir, extractor.tools.pdftotext,
		"-layout", "-enc", "UTF-8", "-f", page, "-l", page, input, "-")
	if err != nil {
		if errors.Is(err, ErrTimeout) {
			return Page{}, err
		}
		return Page{}, ErrUnreadable
	}
	lines := textLines(string(output))
	if usefulChars(lines) >= extractor.options.MinUsefulChars {
		return Page{Number: number, Method: MethodText, Lines: lines}, nil
	}
	ocr, err := extractor.ocrPage(ctx, workdir, input, number)
	if err != nil {
		return Page{}, err
	}
	return Page{Number: number, Method: MethodOCR, Lines: ocr}, nil
}

// ocrPage convierte una página en imagen en grises a 300 puntos por pulgada y la lee con
// Tesseract (modo de bloque uniforme, --psm 6), con su propio tiempo límite. Tesseract aplica a
// la imagen en grises un umbral local (Sauvola, thresholding_method=2: con el Otsu global el ruido
// del escaneo cambiaba cifras, como 8.15 por «8= 15») y sigue los renglones con poca inclinación.
// Se le da la resolución para que no la adivine. La imagen va en
// PGM, sin comprimir: comprimir en PNG la imagen de una página escaneada tarda segundos.
func (extractor *Extractor) ocrPage(ctx context.Context, workdir string, input string, number int) ([]Line, error) {
	ctx, cancel := context.WithTimeout(ctx, extractor.options.PageTimeout)
	defer cancel()
	page := strconv.Itoa(number)
	prefix := filepath.Join(workdir, "pagina-"+page)
	_, _, err := extractor.run(ctx, workdir, extractor.tools.pdftoppm,
		"-r", strconv.Itoa(ocrResolution), "-gray", "-singlefile", "-f", page, "-l", page, input, prefix)
	if err != nil {
		if errors.Is(err, ErrTimeout) {
			return nil, err
		}
		return nil, ErrUnreadable
	}
	image := prefix + ".pgm"
	defer os.Remove(image)
	output, _, err := extractor.run(ctx, workdir, extractor.tools.tesseract,
		image, "stdout", "-l", extractor.options.Language, "--psm", "6", "--dpi", strconv.Itoa(ocrResolution),
		"-c", "thresholding_method=2", "tsv")
	if err != nil {
		if errors.Is(err, ErrTimeout) {
			return nil, err
		}
		return nil, fmt.Errorf("extracción: tesseract falló en la página %d: %w", number, err)
	}
	return parseTSV(string(output)), nil
}

// run corre un programa sin shell, en el temporal, con un entorno mínimo (sin las variables de
// Konto) y la salida limitada. Devuelve la salida, el error de diagnóstico y ErrTimeout si se
// acabó el tiempo.
func (extractor *Extractor) run(ctx context.Context, workdir string, program string, arguments ...string) ([]byte, string, error) {
	command := exec.CommandContext(ctx, program, arguments...)
	command.Dir = workdir
	command.Env = []string{
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"HOME=" + workdir,
		"TMPDIR=" + workdir,
		// Tesseract usa OpenMP: un hilo por proceso, para que dos importaciones no se coman la CPU.
		"OMP_THREAD_LIMIT=1",
	}
	command.WaitDelay = 2 * time.Second
	var stdout, stderr limitedBuffer
	stdout.limit, stderr.limit = maxToolOutput, 64<<10
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	if ctx.Err() != nil {
		return nil, "", ErrTimeout
	}
	if err != nil {
		return nil, stderr.String(), fmt.Errorf("%s: %w", filepath.Base(program), err)
	}
	if stdout.overflow {
		return nil, "", fmt.Errorf("%s: la salida pasó del máximo", filepath.Base(program))
	}
	return stdout.Bytes(), stderr.String(), nil
}

// limitedBuffer guarda hasta limit bytes y descarta el resto, anotando que se pasó.
type limitedBuffer struct {
	bytes.Buffer
	limit    int
	overflow bool
}

// Write guarda lo que cabe y descarta lo demás sin fallar, para que el programa termine.
func (buffer *limitedBuffer) Write(data []byte) (int, error) {
	room := buffer.limit - buffer.Len()
	if room < len(data) {
		buffer.overflow = true
		if room > 0 {
			buffer.Buffer.Write(data[:room])
		}
		return len(data), nil
	}
	return buffer.Buffer.Write(data)
}

var _ io.Writer = (*limitedBuffer)(nil)

// textLines parte la salida de pdftotext en renglones: quita el salto de página y los espacios
// del final, y conserva la sangría del principio (los perfiles la usan para las líneas de
// continuación). Los renglones vacíos se conservan para que la numeración coincida con el texto.
func textLines(output string) []Line {
	output = strings.ReplaceAll(output, "\f", "")
	output = strings.ReplaceAll(output, "\r", "")
	output = strings.TrimRight(output, "\n ")
	if output == "" {
		return nil
	}
	raw := strings.Split(output, "\n")
	lines := make([]Line, 0, len(raw))
	for _, text := range raw {
		lines = append(lines, Line{Text: strings.TrimRight(text, " \t"), Confidence: 1})
	}
	return lines
}

// usefulChars cuenta las letras y cifras de unos renglones.
func usefulChars(lines []Line) int {
	count := 0
	for _, line := range lines {
		for _, character := range line.Text {
			if unicode.IsLetter(character) || unicode.IsDigit(character) {
				count++
			}
		}
	}
	return count
}

package extract_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/extract"
	"github.com/eliver-perez/konto/internal/synth"
)

// newExtractor prepara el extractor, o salta la prueba si faltan Poppler o Tesseract (a menos que
// KONTO_REQUIRE_OCR=1 los exija).
func newExtractor(t *testing.T) *extract.Extractor {
	t.Helper()
	extractor, err := extract.New(extract.Options{TempDir: t.TempDir()})
	if err != nil {
		if os.Getenv("KONTO_REQUIRE_OCR") == "1" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	return extractor
}

// samplePage es una página sintética con un renglón con sangría y acentos.
func samplePage() []synth.Text {
	lines := []string{
		"BANCO DE PRUEBA SINTETICO",
		"FECHA DE CORTE: 05-NOV-2026",
		"08-OCT-2026  SUPERMERCADO LA CANASTA            1,234.50",
		"             SUCURSAL CENTRO NUMERO 12",
		"10-OCT-2026  CAFETERÍA EL AÑO NUEVO                 85.00",
	}
	texts := make([]synth.Text, 0, len(lines))
	for index, line := range lines {
		texts = append(texts, synth.Text{X: 54, Y: 720 - float64(index)*14, Font: synth.FontMono, Size: 10, Value: line})
	}
	return texts
}

// TestExtractText comprueba la lectura de un PDF con texto: conserva la sangría y los acentos y
// cada renglón lleva confianza 1.
func TestExtractText(t *testing.T) {
	extractor := newExtractor(t)
	document, err := extractor.Extract(context.Background(), synth.TextPDF([][]synth.Text{samplePage()}))
	if err != nil {
		t.Fatal(err)
	}
	if document.Method != extract.MethodText || len(document.Pages) != 1 {
		t.Fatalf("debía leerse una página de texto: %+v", document)
	}
	text := joined(document)
	for _, want := range []string{"FECHA DE CORTE: 05-NOV-2026", "CAFETERÍA EL AÑO NUEVO", "\n             SUCURSAL CENTRO"} {
		if !strings.Contains(text, want) {
			t.Errorf("el texto debía tener %q:\n%s", want, text)
		}
	}
	for _, line := range document.Pages[0].Lines {
		if line.Confidence != 1 {
			t.Errorf("un renglón de texto debía tener confianza 1: %+v", line)
		}
	}
}

// TestExtractOCR comprueba que una página escaneada (solo imagen) se lee con OCR, con la confianza
// de cada renglón y la sangría aproximada.
func TestExtractOCR(t *testing.T) {
	extractor := newExtractor(t)
	scanned, err := synth.Rasterize(context.Background(), synth.TextPDF([][]synth.Text{samplePage()}), 1)
	if err != nil {
		t.Fatal(err)
	}
	document, err := extractor.Extract(context.Background(), scanned)
	if err != nil {
		t.Fatal(err)
	}
	if document.Method != extract.MethodOCR || document.Pages[0].Method != extract.MethodOCR {
		t.Fatalf("la página escaneada debía leerse con OCR: %+v", document)
	}
	text := joined(document)
	t.Logf("texto del OCR:\n%s", text)
	for _, want := range []string{"05-NOV-2026", "SUPERMERCADO LA CANASTA", "1,234.50", "85.00"} {
		if !strings.Contains(text, want) {
			t.Errorf("el OCR debía leer %q:\n%s", want, text)
		}
	}
	for _, line := range document.Pages[0].Lines {
		if line.Confidence <= 0 || line.Confidence > 1 {
			t.Errorf("la confianza del OCR debía ir de 0 a 1: %+v", line)
		}
		if strings.Contains(line.Text, "SUCURSAL") && !strings.HasPrefix(line.Text, "     ") {
			t.Errorf("la línea de continuación debía conservar su sangría: %q", line.Text)
		}
	}
}

// TestExtractRejects comprueba los errores que se explican al usuario: un archivo que no es PDF y
// un PDF con más páginas de las permitidas.
func TestExtractRejects(t *testing.T) {
	extractor := newExtractor(t)
	if _, err := extractor.Extract(context.Background(), []byte("%PDF-1.4 dañado")); !errors.Is(err, extract.ErrUnreadable) {
		t.Errorf("un PDF dañado debía dar ErrUnreadable: %v", err)
	}
	limited, err := extract.New(extract.Options{TempDir: t.TempDir(), MaxPages: 1})
	if err != nil {
		t.Fatal(err)
	}
	two := synth.TextPDF([][]synth.Text{samplePage(), samplePage()})
	if _, err := limited.Extract(context.Background(), two); !errors.Is(err, extract.ErrTooManyPages) {
		t.Errorf("un PDF con más páginas de las permitidas debía rechazarse: %v", err)
	}
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("sin Poppler")
	}
}

// joined junta el texto de todas las páginas.
func joined(document extract.Document) string {
	var out strings.Builder
	for _, page := range document.Pages {
		for _, line := range page.Lines {
			out.WriteString(line.Text)
			out.WriteByte('\n')
		}
	}
	return out.String()
}

// Comando gen-statements: escribe en una carpeta los estados de cuenta sintéticos de los bancos de
// prueba inventados (internal/synth), cada uno en versión de texto y en versión rasterizada para
// probar el OCR. Sirven para probar a mano la importación y el probador de perfiles; las pruebas
// automáticas los generan en memoria y no necesitan estos archivos.
//
// Uso:
//
//	go run ./scripts/gen-statements [-out .local/estados-sinteticos] [-text-only]
//
// La carpeta por omisión está dentro de .local/, que no se sube al repositorio. La versión
// rasterizada necesita pdftoppm (Poppler).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/eliver-perez/konto/internal/synth"
)

// main lee las opciones, escribe los PDF y termina con código 1 si algo falla.
func main() {
	out := flag.String("out", filepath.Join(".local", "estados-sinteticos"), "carpeta donde se escriben los PDF")
	textOnly := flag.Bool("text-only", false, "escribir solo la versión de texto (no necesita Poppler)")
	flag.Parse()
	if err := run(*out, *textOnly); err != nil {
		fmt.Fprintln(os.Stderr, "gen-statements:", err)
		os.Exit(1)
	}
}

// run escribe <nombre>-texto.pdf y, si se pidió, <nombre>-escaneado.pdf por cada estado de cuenta
// sintético, y dice qué escribió.
func run(out string, textOnly bool) error {
	if err := os.MkdirAll(out, 0o700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	for _, statement := range synth.Statements() {
		textPath := filepath.Join(out, statement.Name+"-texto.pdf")
		if err := os.WriteFile(textPath, statement.TextPDF(), 0o600); err != nil {
			return err
		}
		fmt.Println(textPath)
		if textOnly {
			continue
		}
		scanned, err := statement.ScannedPDF(ctx)
		if err != nil {
			return fmt.Errorf("%s: %w", statement.Name, err)
		}
		scannedPath := filepath.Join(out, statement.Name+"-escaneado.pdf")
		if err := os.WriteFile(scannedPath, scanned, 0o600); err != nil {
			return err
		}
		fmt.Println(scannedPath)
	}
	return nil
}

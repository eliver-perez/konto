// Comando gen-cfdi: escribe en testdata/cfdi/ los CFDI sintéticos de internal/synth (con RFC, nombres
// y UUID inventados), el ZIP de muestra con las facturas de noviembre y una copia repetida, y dos
// archivos que Konto debe rechazar. Sirven para probar a mano la subida de CFDI; las pruebas
// automáticas generan los mismos archivos en memoria y comprueban que los de testdata/cfdi/ siguen
// iguales.
//
// Uso:
//
//	go run ./scripts/gen-cfdi [-out testdata/cfdi]
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/eliver-perez/konto/internal/synth"
)

// main lee las opciones, escribe los archivos y termina con código 1 si algo falla.
func main() {
	out := flag.String("out", filepath.Join("testdata", "cfdi"), "carpeta donde se escriben los archivos")
	flag.Parse()
	if err := run(*out); err != nil {
		fmt.Fprintln(os.Stderr, "gen-cfdi:", err)
		os.Exit(1)
	}
}

// run escribe cada archivo de synth.CFDIFiles y dice qué escribió.
func run(out string) error {
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	for _, file := range synth.CFDIFiles() {
		path := filepath.Join(out, file.Name)
		if err := os.WriteFile(path, file.Data, 0o644); err != nil {
			return err
		}
		fmt.Println(path)
	}
	return nil
}

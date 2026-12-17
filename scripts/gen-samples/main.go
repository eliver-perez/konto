// Comando gen-samples: escribe en una carpeta el material sintético con el que la guía de
// instalación (docs/INSTALACION_VPS.md) comprueba en el VPS de pruebas lo que no se puede probar en
// la Mac: la lectura de un estado de cuenta con el Poppler y el Tesseract de Ubuntu, por texto y por
// OCR, y la subida de un ZIP de CFDI cerca del límite de 20 MB a través de Nginx. Todo es inventado
// (bancos, RFC, UUID e importes) y se sube desde el navegador de la Mac: nada de esto va al VPS por
// otro camino.
//
// Uso:
//
//	go run ./scripts/gen-samples [-out .local/muestras-instalacion]
//
// Escribe:
//
//	imaginaria-tarjeta-texto.pdf      estado de cuenta de «Banca Imaginaria» con texto
//	imaginaria-tarjeta-escaneado.pdf  el mismo, rasterizado: solo se lee con OCR
//	perfil-tarjeta-imaginaria.json    su perfil de lectura, para importarlo en el panel
//	cfdi-lote-grande.zip              200 facturas recibidas por el RFC ROPR800101ZZ9
//
// La carpeta por omisión está dentro de .local/, que no se sube al repositorio. La versión
// escaneada necesita pdftoppm (Poppler).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/eliver-perez/konto/internal/profiles"
	"github.com/eliver-perez/konto/internal/synth"
)

// sampleStatement es el estado de cuenta sintético que se usa en la guía.
const sampleStatement = "imaginaria-tarjeta"

// main lee las opciones, escribe los archivos y termina con código 1 si algo falla.
func main() {
	out := flag.String("out", filepath.Join(".local", "muestras-instalacion"), "carpeta donde se escriben los archivos")
	flag.Parse()
	if err := run(*out); err != nil {
		fmt.Fprintln(os.Stderr, "gen-samples:", err)
		os.Exit(1)
	}
}

// run escribe los cuatro archivos y un resumen de lo que la guía espera ver con cada uno.
func run(out string) error {
	if err := os.MkdirAll(out, 0o700); err != nil {
		return err
	}
	statement, err := findStatement(sampleStatement)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	scanned, err := statement.ScannedPDF(ctx)
	if err != nil {
		return fmt.Errorf("versión escaneada (necesita pdftoppm de Poppler): %w", err)
	}
	profile, err := profileExport(filepath.Join("testdata", "profiles", sampleStatement+".json"))
	if err != nil {
		return err
	}
	batch := synth.LargeBatchZIP()

	files := []struct {
		name string
		data []byte
	}{
		{sampleStatement + "-texto.pdf", statement.TextPDF()},
		{sampleStatement + "-escaneado.pdf", scanned},
		{"perfil-tarjeta-imaginaria.json", profile},
		{"cfdi-lote-grande.zip", batch},
	}
	for _, file := range files {
		path := filepath.Join(out, file.name)
		if err := os.WriteFile(path, file.data, 0o600); err != nil {
			return err
		}
		fmt.Printf("%s (%d bytes)\n", path, len(file.data))
	}
	fmt.Printf("\nEl estado de cuenta tiene %d movimientos. El lote trae %d facturas recibidas por %s.\n",
		len(statement.Movements), synth.LargeBatchCount, synth.RFCRosa)
	return nil
}

// findStatement busca un estado de cuenta sintético por su nombre.
func findStatement(name string) (synth.Statement, error) {
	for _, statement := range synth.Statements() {
		if statement.Name == name {
			return statement, nil
		}
	}
	return synth.Statement{}, fmt.Errorf("no existe el estado de cuenta sintético %q", name)
}

// profileExport arma el archivo de exportación del perfil (el mismo formato que baja «Exportar» en
// el panel) con las reglas de testdata/profiles. El banco va por su nombre corto, «Imaginaria»:
// debe existir en el catálogo antes de importarlo.
func profileExport(rulesPath string) ([]byte, error) {
	rules, err := os.ReadFile(rulesPath)
	if err != nil {
		return nil, fmt.Errorf("reglas del perfil (corre el comando desde la carpeta del repositorio): %w", err)
	}
	if !json.Valid(rules) {
		return nil, fmt.Errorf("%s no es JSON válido", rulesPath)
	}
	exported := profiles.Export{
		Format:        profiles.ExportFormat,
		FormatVersion: profiles.ExportFormatVersion,
		Name:          "Tarjeta Imaginaria",
		Bank:          "Imaginaria",
		Kind:          profiles.KindCreditCard,
		Notes:         "Perfil sintético para comprobar la instalación (docs/INSTALACION_VPS.md).",
		Rules:         json.RawMessage(rules),
	}
	data, err := json.MarshalIndent(exported, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

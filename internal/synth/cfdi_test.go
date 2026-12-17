package synth

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestCFDIFilesUpToDate comprueba que los archivos de testdata/cfdi/ son los que genera
// scripts/gen-cfdi: si se cambia el generador, hay que volver a correrlo.
func TestCFDIFilesUpToDate(t *testing.T) {
	folder := filepath.Join("..", "..", "testdata", "cfdi")
	expected := []string{}
	for _, file := range CFDIFiles() {
		expected = append(expected, file.Name)
		data, err := os.ReadFile(filepath.Join(folder, file.Name))
		if err != nil {
			t.Errorf("falta %s: corre «go run ./scripts/gen-cfdi»: %v", file.Name, err)
			continue
		}
		if !bytes.Equal(data, file.Data) {
			t.Errorf("%s no es el que genera internal/synth: corre «go run ./scripts/gen-cfdi»", file.Name)
		}
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !slices.Contains(expected, entry.Name()) {
			t.Errorf("testdata/cfdi/%s no lo genera internal/synth: bórralo o agrégalo al generador", entry.Name())
		}
	}
}

// TestBatchZIP comprueba el ZIP de muestra: las facturas de noviembre y la copia repetida.
func TestBatchZIP(t *testing.T) {
	data := BatchZIP()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.File) != len(BatchNames)+1 {
		t.Fatalf("el ZIP debía tener %d archivos y tiene %d", len(BatchNames)+1, len(reader.File))
	}
	if !bytes.Equal(BatchZIP(), data) {
		t.Error("el ZIP de muestra debía salir igual cada vez")
	}
}

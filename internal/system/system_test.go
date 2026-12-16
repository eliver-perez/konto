package system

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// fakeTool escribe en una carpeta temporal un ejecutable que imprime text en el error estándar
// (como poppler) o en la salida (como tesseract) y termina con el código dado.
func fakeTool(t *testing.T, name string, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestToolDetection comprueba cómo se reportan las herramientas para leer PDF: la versión es la
// primera línea que escriben (en la salida o en el error, aunque terminen con error); una ruta
// configurada que no existe se dice; y una que no responde también.
func TestToolDetection(t *testing.T) {
	reporter := New(Settings{}, nil, nil)
	ctx := context.Background()

	poppler := fakeTool(t, "pdftotext", `echo "pdftotext version 24.02.0" >&2; echo "Copyright 2005-2024" >&2; exit 99`)
	tool := reporter.tool(ctx, "pdftotext", poppler, "-v")
	if !tool.Found || tool.Path != poppler || tool.Version != "pdftotext version 24.02.0" || tool.Problem != "" {
		t.Errorf("pdftotext debía encontrarse con su versión: %+v", tool)
	}

	tesseract := fakeTool(t, "tesseract", `echo ""; echo "tesseract 5.3.4"; echo " leptonica-1.82.0"`)
	tool = reporter.tool(ctx, "tesseract", tesseract, "--version")
	if !tool.Found || tool.Version != "tesseract 5.3.4" {
		t.Errorf("tesseract debía encontrarse con su versión: %+v", tool)
	}

	missing := filepath.Join(t.TempDir(), "no-existe")
	tool = reporter.tool(ctx, "pdftoppm", missing, "-v")
	if tool.Found || tool.Path != missing || tool.Problem == "" {
		t.Errorf("una ruta configurada que no existe debía reportarse: %+v", tool)
	}

	silent := fakeTool(t, "pdftoppm", `exit 3`)
	tool = reporter.tool(ctx, "pdftoppm", silent, "-v")
	if !tool.Found || tool.Version != "" || tool.Problem == "" {
		t.Errorf("una herramienta que no dice su versión debía reportarse: %+v", tool)
	}
}

// TestBackupMarker comprueba la lectura de la marca de respaldo sin ella, con forma inválida y
// con forma correcta.
func TestBackupMarker(t *testing.T) {
	dataDir := t.TempDir()
	reporter := New(Settings{DataDir: dataDir}, nil, nil)
	if backup := reporter.backup(); backup.Found || backup.Problem == "" {
		t.Errorf("sin marca no hay respaldo: %+v", backup)
	}
	path := filepath.Join(dataDir, BackupStatusFile)
	if err := os.WriteFile(path, []byte("no es json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if backup := reporter.backup(); backup.Found || backup.Problem == "" {
		t.Errorf("una marca inválida no cuenta: %+v", backup)
	}
	// Una marca de un script anterior a 0.5.0, sin el dato del cifrado: el respaldo no está cifrado.
	if err := os.WriteFile(path, []byte(`{"finished_at":"2026-12-15T09:30:00Z","dump":"a/b/konto_test.dump","dump_bytes":10}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if backup := reporter.backup(); !backup.Found || backup.Dump != "konto_test.dump" || backup.DumpBytes != 10 || backup.Encrypted {
		t.Errorf("la marca anterior debía leerse como respaldo sin cifrar: %+v", backup)
	}
	marker := `{"finished_at":"2026-12-15T09:30:00Z","dump":"a/b/konto_test.dump.age","dump_bytes":10,"encryption":"age"}`
	if err := os.WriteFile(path, []byte(marker), 0o644); err != nil {
		t.Fatal(err)
	}
	if backup := reporter.backup(); !backup.Found || backup.Dump != "konto_test.dump.age" || !backup.Encrypted {
		t.Errorf("la marca correcta debía leerse como respaldo cifrado: %+v", backup)
	}
}

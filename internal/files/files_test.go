package files

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testKey es una llave maestra sintética de 32 bytes.
var testKey = bytes.Repeat([]byte{7}, 32)

// TestSaveOpenRemove comprueba que un archivo se guarda cifrado con un nombre al azar y permisos
// 0600, que se lee igual, que copiado encima de otro no descifra y que borrarlo dos veces no falla.
func TestSaveOpenRemove(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := NewStore(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("%PDF-1.4\nEstado de cuenta sintético con SALDO AL CORTE 1,234.56\n%%EOF\n")
	stored, err := store.Save(content)
	if err != nil {
		t.Fatal(err)
	}
	if !namePattern.MatchString(stored.Name) || stored.Size != int64(len(content)) || stored.SHA256 != Digest(content) {
		t.Errorf("datos del archivo guardado inesperados: %+v", stored)
	}
	path := filepath.Join(dir, "uploads", stored.Name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("SALDO")) || bytes.Contains(raw, []byte("%PDF")) {
		t.Error("el archivo en disco no debía tener texto legible")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("el archivo debía tener permisos 0600: %v %v", info.Mode(), err)
	}
	folder, err := os.Stat(filepath.Join(dir, "uploads"))
	if err != nil || folder.Mode().Perm() != 0o700 {
		t.Errorf("la carpeta debía tener permisos 0700: %v %v", folder.Mode(), err)
	}
	opened, err := store.Open(stored.Name)
	if err != nil || !bytes.Equal(opened, content) {
		t.Fatalf("el archivo debía leerse igual: %v", err)
	}

	// Un archivo copiado encima de otro no descifra: el cifrado va ligado al nombre.
	other, err := store.Save([]byte("%PDF-1.4 otro"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "uploads", other.Name), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(other.Name); err == nil {
		t.Error("un archivo copiado encima de otro no debía descifrar")
	}

	if err := store.Remove(stored.Name); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove(stored.Name); err != nil {
		t.Errorf("borrar un archivo que ya no está no debía fallar: %v", err)
	}
	if _, err := store.Open(stored.Name); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("un archivo borrado debía dar ErrNotExist: %v", err)
	}
	// Ningún nombre fuera de la forma esperada llega al disco.
	for _, name := range []string{"../config.env", "a.bin", strings.Repeat("a", 32) + ".pdf", ""} {
		if _, err := store.Open(name); err == nil || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("el nombre %q debía rechazarse antes de tocar el disco: %v", name, err)
		}
	}
}

// TestCheckPDF comprueba que el tipo se reconoce por el contenido y no por el nombre, y los
// límites de tamaño.
func TestCheckPDF(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		content []byte
		want    error
	}{
		{"pdf", []byte("%PDF-1.7\n..."), nil},
		{"pdf con basura antes", append(bytes.Repeat([]byte{' '}, 500), []byte("%PDF-1.4")...), nil},
		{"vacío", nil, ErrEmpty},
		{"imagen con nombre de pdf", []byte("\x89PNG\r\n\x1a\n...."), ErrNotPDF},
		{"marca después del primer kilobyte", append(bytes.Repeat([]byte{' '}, 2000), []byte("%PDF-1.4")...), ErrNotPDF},
		{"demasiado grande", append([]byte("%PDF-1.4"), make([]byte, MaxPDFBytes)...), ErrTooLarge},
	}
	for _, test := range cases {
		if err := CheckPDF(test.content); !errors.Is(err, test.want) {
			t.Errorf("%s: se esperaba %v y salió %v", test.name, test.want, err)
		}
	}
}

// TestNewStoreNeedsAbsolutePath comprueba que el almacén exige una carpeta absoluta y una llave
// válida.
func TestNewStoreNeedsAbsolutePath(t *testing.T) {
	t.Parallel()
	if _, err := NewStore("datos", testKey); err == nil {
		t.Error("una carpeta relativa debía rechazarse")
	}
	if _, err := NewStore(t.TempDir(), []byte("corta")); err == nil {
		t.Error("una llave corta debía rechazarse")
	}
}

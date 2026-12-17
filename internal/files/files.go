// Package files guarda cifrados los archivos que suben los usuarios: los estados de cuenta en PDF
// y, desde la etapa 7, los XML de CFDI (sección 5.6 de la especificación).
//
// Cada archivo se cifra con AES-256-GCM (internal/seal, propósito «files») y se escribe en
// KONTO_DATA_DIR/uploads/ con un nombre al azar. La base guarda ese nombre, el tamaño, el SHA-256
// del original y el tipo (tabla stored_files). El cifrado se liga al nombre: un archivo copiado
// encima de otro no descifra. Nada que escriba el usuario llega a una ruta del disco.
package files

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/eliver-perez/konto/internal/seal"
)

// Límites de los PDF que se suben (sección 5.5).
const (
	// MaxPDFBytes es el tamaño máximo de un PDF: 15 MB.
	MaxPDFBytes = 15 << 20
	// MaxPDFPages es el número máximo de páginas de un PDF.
	MaxPDFPages = 30
)

// Tipos de archivo (stored_files.kind y mime).
const (
	// KindStatementPDF es un estado de cuenta en PDF.
	KindStatementPDF = "statement_pdf"
	// MimePDF es el tipo de un PDF.
	MimePDF = "application/pdf"
	// KindCFDIXML es el XML de un CFDI. No se borra nunca (sección 5.6).
	KindCFDIXML = "cfdi_xml"
	// MimeXML es el tipo de un XML.
	MimeXML = "application/xml"
)

// uploadsFolder es la carpeta de los archivos dentro de KONTO_DATA_DIR.
const uploadsFolder = "uploads"

// sealPurpose es el propósito de la llave derivada con la que se cifran los archivos.
const sealPurpose = "files"

// namePattern es la forma de un nombre de archivo en disco: 32 caracteres hexadecimales al azar y
// la extensión .bin. Es la misma regla que stored_files_path_valid en la base.
var namePattern = regexp.MustCompile(`^[0-9a-f]{32}\.bin$`)

// ErrNotPDF es el error de CheckPDF cuando el contenido no es un PDF, diga lo que diga su nombre.
var ErrNotPDF = errors.New("el archivo no es un PDF")

// ErrTooLarge es el error de CheckPDF cuando el PDF pasa de MaxPDFBytes.
var ErrTooLarge = errors.New("el archivo pasa del tamaño máximo")

// ErrEmpty es el error de CheckPDF cuando el archivo está vacío.
var ErrEmpty = errors.New("el archivo está vacío")

// Store guarda, lee y borra archivos cifrados en una carpeta.
type Store struct {
	dir string
	box *seal.Box
}

// NewStore prepara el almacén en dataDir/uploads con la llave maestra. No crea la carpeta: se crea
// (con permisos 0700) al guardar el primer archivo, para que los procesos que solo leen o borran no
// necesiten permiso de escritura en dataDir.
func NewStore(dataDir string, masterKey []byte) (*Store, error) {
	if dataDir == "" || !filepath.IsAbs(dataDir) {
		return nil, fmt.Errorf("archivos: la carpeta de datos debe ser una ruta absoluta y vale %q", dataDir)
	}
	box, err := seal.New(masterKey, sealPurpose)
	if err != nil {
		return nil, fmt.Errorf("archivos: %w", err)
	}
	return &Store{dir: filepath.Join(dataDir, uploadsFolder), box: box}, nil
}

// NewCleaner prepara el almacén de dataDir/uploads solo para borrar archivos, sin la llave
// maestra: es lo que necesita «konto maintenance», que no descifra nada. Save y Open fallan.
func NewCleaner(dataDir string) (*Store, error) {
	if dataDir == "" || !filepath.IsAbs(dataDir) {
		return nil, fmt.Errorf("archivos: la carpeta de datos debe ser una ruta absoluta y vale %q", dataDir)
	}
	return &Store{dir: filepath.Join(dataDir, uploadsFolder)}, nil
}

// errNoKey es el error de Save y Open en un almacén preparado solo para borrar.
var errNoKey = errors.New("archivos: el almacén no tiene la llave para cifrar ni descifrar")

// Stored son los datos de un archivo ya guardado, para la tabla stored_files.
type Stored struct {
	// Name es el nombre del archivo cifrado dentro de la carpeta (stored_files.path).
	Name string
	// SHA256 es el SHA-256 del contenido original, en hexadecimal.
	SHA256 string
	// Size es el tamaño del original, en bytes.
	Size int64
}

// Save cifra content y lo escribe con un nombre nuevo al azar. La escritura es atómica: un archivo
// a medias nunca queda con su nombre final. Devuelve el nombre, el SHA-256 y el tamaño.
func (store *Store) Save(content []byte) (Stored, error) {
	if store.box == nil {
		return Stored{}, errNoKey
	}
	name, err := randomName()
	if err != nil {
		return Stored{}, err
	}
	sealed, err := store.box.Seal(content, name)
	if err != nil {
		return Stored{}, fmt.Errorf("archivos: no se pudo cifrar: %w", err)
	}
	if err := os.MkdirAll(store.dir, 0o700); err != nil {
		return Stored{}, fmt.Errorf("archivos: no se pudo crear la carpeta: %w", err)
	}
	if err := writeAtomically(filepath.Join(store.dir, name), sealed); err != nil {
		return Stored{}, err
	}
	return Stored{Name: name, SHA256: Digest(content), Size: int64(len(content))}, nil
}

// Open lee y descifra un archivo guardado. Devuelve fs.ErrNotExist si ya no está.
func (store *Store) Open(name string) ([]byte, error) {
	if store.box == nil {
		return nil, errNoKey
	}
	if !namePattern.MatchString(name) {
		return nil, fmt.Errorf("archivos: nombre inválido")
	}
	sealed, err := os.ReadFile(filepath.Join(store.dir, name))
	if err != nil {
		return nil, fmt.Errorf("archivos: no se pudo leer: %w", err)
	}
	content, err := store.box.Open(sealed, name)
	if err != nil {
		return nil, fmt.Errorf("archivos: no se pudo descifrar: %w", err)
	}
	return content, nil
}

// Remove borra un archivo guardado. Si ya no estaba, no es un error.
func (store *Store) Remove(name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("archivos: nombre inválido")
	}
	err := os.Remove(filepath.Join(store.dir, name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("archivos: no se pudo borrar: %w", err)
	}
	return nil
}

// Digest es el SHA-256 de un contenido, en hexadecimal: así se reconoce un PDF que ya se subió.
func Digest(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// CheckPDF revisa que un contenido sea de verdad un PDF (por su contenido, no por su nombre) y que
// no pase del tamaño máximo. Un PDF empieza con «%PDF-»; se acepta basura antes, dentro del primer
// kilobyte, como hacen los lectores de PDF. El número de páginas lo revisa la extracción.
func CheckPDF(content []byte) error {
	switch {
	case len(content) == 0:
		return ErrEmpty
	case len(content) > MaxPDFBytes:
		return ErrTooLarge
	}
	head := content[:min(len(content), 1024)]
	if !bytes.Contains(head, []byte("%PDF-")) {
		return ErrNotPDF
	}
	return nil
}

// randomName genera un nombre de archivo al azar con la forma de namePattern.
func randomName() (string, error) {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("archivos: no se pudo generar el nombre: %w", err)
	}
	return hex.EncodeToString(random) + ".bin", nil
}

// temporaryPrefix es el principio del nombre de un temporal de writeAtomically. Si el proceso se
// cae a media escritura, el temporal se queda; el barrido de huérfanos lo borra (orphans.go).
const temporaryPrefix = ".escribiendo-"

// writeAtomically escribe data en path con permisos 0600: primero en un temporal de la misma
// carpeta, lo pasa a disco y luego lo renombra.
func writeAtomically(path string, data []byte) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), temporaryPrefix+"*")
	if err != nil {
		return fmt.Errorf("archivos: no se pudo crear el temporal: %w", err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(temporary.Name())
		}
	}()
	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("archivos: no se pudieron fijar los permisos: %w", err)
	}
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("archivos: no se pudo escribir: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("archivos: no se pudo pasar a disco: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("archivos: no se pudo cerrar: %w", err)
	}
	if err := os.Rename(temporary.Name(), path); err != nil {
		return fmt.Errorf("archivos: no se pudo renombrar: %w", err)
	}
	keep = true
	return nil
}

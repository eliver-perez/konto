package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ageHeaderLine es la primera línea de todo archivo cifrado con age (formato v1).
const ageHeaderLine = "age-encryption.org/v1\n"

// readableRunLimit es el largo a partir del cual una tira de caracteres imprimibles cuenta como
// texto legible dentro de un archivo cifrado. En bytes al azar, una tira de 32 caracteres
// imprimibles sale con probabilidad de alrededor de 1 en 10^14 por posición: con este límite la
// prueba no falla por casualidad y cualquier texto real (un correo, un nombre de tabla) se nota.
const readableRunLimit = 32

// ageKeyPair es un par de llaves de age generado para la prueba: el archivo con la llave privada
// (lo que recibe --identity), la llave pública (lo que va en KONTO_BACKUP_AGE_RECIPIENT) y el
// texto de la llave privada, para comprobar que nunca aparece donde no debe.
type ageKeyPair struct {
	identityFile string
	recipient    string
	secret       string
}

// newAgeKeyPair genera un par de llaves X25519 con age-keygen en la carpeta indicada, que debe
// ser temporal: las llaves de prueba nunca se guardan en el repositorio. Usa -pq=false, como la
// guía de despliegue, porque el age 1.1 de Ubuntu 24.04 no entiende las llaves post-cuánticas;
// un age-keygen anterior a la 1.3 no conoce esa opción y de por sí genera llaves X25519.
func newAgeKeyPair(t *testing.T, directory string, name string) ageKeyPair {
	t.Helper()
	identityFile := filepath.Join(directory, name+".key")
	if output, err := exec.Command("age-keygen", "-pq=false", "-o", identityFile).CombinedOutput(); err != nil {
		if fallback, err := exec.Command("age-keygen", "-o", identityFile).CombinedOutput(); err != nil {
			t.Fatalf("age-keygen no generó la llave de prueba: %v\n%s\n%s", err, output, fallback)
		}
	}
	public, err := exec.Command("age-keygen", "-y", identityFile).Output()
	if err != nil {
		t.Fatalf("age-keygen no dio la llave pública de prueba: %v", err)
	}
	recipient := strings.TrimSpace(string(public))
	if !strings.HasPrefix(recipient, "age1") || strings.HasPrefix(recipient, "age1pq1") {
		t.Fatalf("la llave pública de prueba no es X25519: %q", recipient)
	}
	content, err := os.ReadFile(identityFile)
	if err != nil {
		t.Fatalf("no se pudo leer la llave privada de prueba: %v", err)
	}
	var secret string
	for _, line := range strings.Split(string(content), "\n") {
		if strings.HasPrefix(line, "AGE-SECRET-KEY-") {
			secret = strings.TrimSpace(line)
		}
	}
	if secret == "" {
		t.Fatalf("el archivo de la llave de prueba no tiene la llave privada:\n%s", content)
	}
	return ageKeyPair{identityFile: identityFile, recipient: recipient, secret: secret}
}

// assertAgeEncrypted comprueba que un archivo del respaldo está cifrado con age para el número
// de llaves públicas indicado y que no tiene texto legible: ni ninguno de los textos prohibidos
// (en todo el archivo) ni tiras largas de caracteres imprimibles después del encabezado. El
// encabezado de age sí es texto (las llaves efímeras en base64), pero no lleva datos.
func assertAgeEncrypted(t *testing.T, path string, recipients int, forbidden []string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", path, err)
	}
	name := filepath.Base(path)
	if !bytes.HasPrefix(content, []byte(ageHeaderLine)) {
		t.Fatalf("%s no empieza como un archivo de age: %q", name, content[:min(len(content), 40)])
	}
	macLine := bytes.Index(content, []byte("\n--- "))
	if macLine < 0 {
		t.Fatalf("%s no tiene el final del encabezado de age", name)
	}
	headerEnd := bytes.IndexByte(content[macLine+1:], '\n')
	if headerEnd < 0 {
		t.Fatalf("%s termina dentro del encabezado de age", name)
	}
	header := content[:macLine+1+headerEnd+1]
	payload := content[len(header):]
	if got := bytes.Count(header, []byte("\n-> X25519 ")); got != recipients {
		t.Errorf("%s está cifrado para %d llaves públicas X25519; se esperaban %d", name, got, recipients)
	}
	if len(payload) == 0 {
		t.Errorf("%s no tiene contenido después del encabezado de age", name)
	}
	for _, text := range forbidden {
		if bytes.Contains(content, []byte(text)) {
			t.Errorf("%s contiene texto legible: %q", name, text)
		}
	}
	if run, at := longestPrintableRun(payload); run >= readableRunLimit {
		t.Errorf("%s tiene %d caracteres legibles seguidos: %q", name, run, payload[at:at+run])
	}
}

// longestPrintableRun devuelve el largo y el inicio de la tira más larga de caracteres ASCII
// imprimibles (del espacio a la tilde) en los datos.
func longestPrintableRun(data []byte) (length int, start int) {
	current, currentStart := 0, 0
	for index, value := range data {
		if value >= 0x20 && value <= 0x7e {
			if current == 0 {
				currentStart = index
			}
			current++
			if current > length {
				length, start = current, currentStart
			}
			continue
		}
		current = 0
	}
	return length, start
}

// requireAge detiene la prueba si faltan age o age-keygen: el respaldo no corre sin cifrado.
func requireAge(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"age", "age-keygen"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("no se encontró %s, que necesita la prueba del respaldo (en la Mac: brew install age)", tool)
		}
	}
}

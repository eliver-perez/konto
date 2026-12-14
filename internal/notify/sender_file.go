package notify

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Sender entrega un correo a su destinatario.
type Sender interface {
	// Send entrega el mensaje. Si devuelve un error, el worker lo reintenta más tarde.
	Send(ctx context.Context, message Message) error
}

// unsafeFileCharacters son los caracteres que no se dejan en el nombre de un archivo.
var unsafeFileCharacters = regexp.MustCompile(`[^a-zA-Z0-9@._-]+`)

// FileSender es el modo de desarrollo: en lugar de enviar el correo, lo escribe en una
// carpeta (.local/mail/). Por cada correo deja dos archivos con el mismo nombre:
//
//   - .txt: destinatario, asunto y el cuerpo en texto, para copiar el enlace;
//   - .html: el correo como se vería, para abrirlo en el navegador.
//
// Los nombres empiezan con la fecha, así que el último correo es el último de la lista.
type FileSender struct {
	directory string
}

// NewFileSender crea el modo de desarrollo que escribe los correos en directory.
func NewFileSender(directory string) *FileSender {
	return &FileSender{directory: directory}
}

// Send escribe el correo en la carpeta. Los archivos traen enlaces de un solo uso, así que
// solo los puede leer el usuario (permisos 0600).
func (sender *FileSender) Send(_ context.Context, message Message) error {
	if err := os.MkdirAll(sender.directory, 0o700); err != nil {
		return fmt.Errorf("no se pudo crear la carpeta de correos: %w", err)
	}

	suffix := make([]byte, 3)
	if _, err := rand.Read(suffix); err != nil {
		return fmt.Errorf("no se pudo generar el nombre del archivo: %w", err)
	}
	now := time.Now()
	base := fmt.Sprintf("%s_%s_%s_%s",
		now.Format("20060102-150405.000"),
		unsafeFileCharacters.ReplaceAllString(message.Kind, "-"),
		unsafeFileCharacters.ReplaceAllString(message.To, "-"),
		hex.EncodeToString(suffix),
	)
	path := filepath.Join(sender.directory, base)

	var text strings.Builder
	text.WriteString("Para: " + message.To + "\n")
	text.WriteString("Asunto: " + message.Subject + "\n")
	text.WriteString("Tipo: " + message.Kind + "\n")
	text.WriteString("Fecha: " + now.Format("2006-01-02 15:04:05 -0700") + "\n")
	text.WriteString("\n")
	text.WriteString(message.Text)

	if err := os.WriteFile(path+".txt", []byte(text.String()), 0o600); err != nil {
		return fmt.Errorf("no se pudo escribir el correo: %w", err)
	}
	if err := os.WriteFile(path+".html", []byte(message.HTML), 0o600); err != nil {
		return fmt.Errorf("no se pudo escribir el correo: %w", err)
	}
	return nil
}

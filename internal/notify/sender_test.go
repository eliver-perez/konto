package notify

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/config"
)

// sampleMessage es un correo sintético con acentos, para probar la codificación.
func sampleMessage() Message {
	return Invitation(
		Recipient{Email: "rosa@example.test", Name: "Rosa Núñez"},
		"https://konto.example.test/invitacion#token=AbC_123-xyz",
		48*time.Hour,
		"Familia Núñez",
	)
}

// TestFileSenderWritesBothFiles comprueba el modo de desarrollo: un .txt y un .html por
// correo, legibles solo por el usuario, con el enlace completo en el texto.
func TestFileSenderWritesBothFiles(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "correo")
	sender := NewFileSender(directory)
	message := sampleMessage()
	if err := sender.Send(context.Background(), message); err != nil {
		t.Fatalf("no se pudo escribir el correo: %v", err)
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("se esperaban 2 archivos y hay %d", len(entries))
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.Contains(name, "_invitation_rosa@example.test_") {
			t.Errorf("el nombre del archivo debe decir el tipo y el destinatario: %s", name)
		}
		stat, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		if stat.Mode().Perm() != 0o600 {
			t.Errorf("%s debe tener permisos 0600 y tiene %o", name, stat.Mode().Perm())
		}
		content, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil {
			t.Fatal(err)
		}
		switch filepath.Ext(name) {
		case ".txt":
			text := string(content)
			for _, want := range []string{
				"Para: rosa@example.test\n",
				"Asunto: Tu invitación a Konto\n",
				"Tipo: invitation\n",
				"https://konto.example.test/invitacion#token=AbC_123-xyz",
			} {
				if !strings.Contains(text, want) {
					t.Errorf("al archivo de texto le falta %q:\n%s", want, text)
				}
			}
		case ".html":
			if string(content) != message.HTML {
				t.Error("el archivo HTML debe ser el cuerpo HTML del correo")
			}
		default:
			t.Errorf("archivo inesperado: %s", name)
		}
	}
	if stat, err := os.Stat(directory); err != nil || stat.Mode().Perm() != 0o700 {
		t.Errorf("la carpeta de correos debe tener permisos 0700 (error: %v)", err)
	}
}

// TestFileSenderKeepsFilesInsideDirectory comprueba que un destinatario o un tipo con rutas
// no puede escribir fuera de la carpeta de correos.
func TestFileSenderKeepsFilesInsideDirectory(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "correo")
	sender := NewFileSender(directory)
	message := sampleMessage()
	message.To = "../../fuera@example.test"
	message.Kind = "../tipo/raro"
	if err := sender.Send(context.Background(), message); err != nil {
		t.Fatalf("no se pudo escribir el correo: %v", err)
	}
	inside, err := os.ReadDir(directory)
	if err != nil || len(inside) != 2 {
		t.Fatalf("los dos archivos debían quedar dentro de la carpeta (error: %v)", err)
	}
	outside, err := os.ReadDir(root)
	if err != nil || len(outside) != 1 {
		t.Errorf("no debía escribirse nada fuera de la carpeta de correos: %v", outside)
	}
}

// fakeSMTPServer es un servidor SMTP mínimo que corre dentro de la prueba y guarda lo que
// recibe. Atiende una conexión a la vez, que es lo que hace el envío de Konto.
type fakeSMTPServer struct {
	listener net.Listener
	// certificate activa STARTTLS cuando no es nil.
	certificate *tls.Certificate
	// rejectRecipient hace que el servidor rechace al destinatario.
	rejectRecipient bool

	mutex sync.Mutex
	// Lo recibido en la última entrega.
	from       string
	recipients []string
	data       string
	username   string
	password   string
	usedTLS    bool
	deliveries int
}

// startFakeSMTP arranca el servidor falso en un puerto libre de la propia máquina.
func startFakeSMTP(t *testing.T, certificate *tls.Certificate) *fakeSMTPServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("no se pudo abrir el servidor SMTP de prueba: %v", err)
	}
	server := &fakeSMTPServer{listener: listener, certificate: certificate}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			server.serve(connection)
		}
	}()
	return server
}

// settings devuelve la configuración SMTP que apunta al servidor falso.
func (server *fakeSMTPServer) settings() config.SMTP {
	_, portText, _ := net.SplitHostPort(server.listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	return config.SMTP{Host: "127.0.0.1", Port: port, From: "Konto <avisos@konto.example.test>"}
}

// serve atiende una conexión con el subconjunto de SMTP que usa el envío.
func (server *fakeSMTPServer) serve(connection net.Conn) {
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(10 * time.Second))
	reader := bufio.NewReader(connection)
	reply := func(line string) { _, _ = io.WriteString(connection, line+"\r\n") }
	secure := false

	reply("220 prueba.konto.example.test ESMTP")
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		command := strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(command)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			reply("250-prueba.konto.example.test")
			if server.certificate != nil && !secure {
				reply("250-STARTTLS")
			}
			reply("250-AUTH PLAIN")
			reply("250 8BITMIME")
		case upper == "STARTTLS":
			reply("220 listo para TLS")
			secured := tls.Server(connection, &tls.Config{Certificates: []tls.Certificate{*server.certificate}})
			if err := secured.Handshake(); err != nil {
				return
			}
			connection = secured
			reader = bufio.NewReader(connection)
			secure = true
		case strings.HasPrefix(upper, "AUTH PLAIN"):
			decoded, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(command[len("AUTH PLAIN"):]))
			parts := strings.Split(string(decoded), "\x00")
			server.mutex.Lock()
			if len(parts) == 3 {
				server.username, server.password = parts[1], parts[2]
			}
			server.mutex.Unlock()
			reply("235 autenticado")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			server.mutex.Lock()
			server.from = command[len("MAIL FROM:"):]
			server.recipients = nil
			server.usedTLS = secure
			server.mutex.Unlock()
			reply("250 remitente aceptado")
		case strings.HasPrefix(upper, "RCPT TO:"):
			if server.rejectRecipient {
				reply("550 buzón inexistente")
				continue
			}
			server.mutex.Lock()
			server.recipients = append(server.recipients, command[len("RCPT TO:"):])
			server.mutex.Unlock()
			reply("250 destinatario aceptado")
		case upper == "DATA":
			reply("354 adelante")
			var data strings.Builder
			for {
				dataLine, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if dataLine == ".\r\n" {
					break
				}
				data.WriteString(strings.TrimPrefix(dataLine, "."))
			}
			server.mutex.Lock()
			server.data = data.String()
			server.deliveries++
			server.mutex.Unlock()
			reply("250 mensaje aceptado")
		case upper == "QUIT":
			reply("221 adiós")
			return
		default:
			reply("502 comando no reconocido")
		}
	}
}

// testCertificate genera un certificado autofirmado para 127.0.0.1 y el conjunto de
// autoridades que lo reconoce.
func testCertificate(t *testing.T) (*tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Servidor SMTP de prueba"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

// decodeParts separa un correo recibido en sus encabezados y sus dos cuerpos ya decodificados.
func decodeParts(t *testing.T, raw string) (header mail.Header, text string, html string) {
	t.Helper()
	parsed, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("el correo recibido no se pudo interpretar: %v", err)
	}
	mediaType, params, err := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" {
		t.Fatalf("el correo debía ser multipart/alternative: %q (error: %v)", mediaType, err)
	}
	reader := multipart.NewReader(parsed.Body, params["boundary"])
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("no se pudo leer una parte del correo: %v", err)
		}
		if part.Header.Get("Content-Transfer-Encoding") != "quoted-printable" {
			t.Errorf("cada parte debía ir en quoted-printable: %v", part.Header)
		}
		body, err := io.ReadAll(quotedprintable.NewReader(part))
		if err != nil {
			t.Fatalf("no se pudo decodificar una parte del correo: %v", err)
		}
		partType, partParams, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if !strings.EqualFold(partParams["charset"], "utf-8") {
			t.Errorf("cada parte debía declararse en UTF-8: %v", part.Header)
		}
		switch partType {
		case "text/plain":
			text = string(body)
		case "text/html":
			html = string(body)
		default:
			t.Errorf("parte inesperada: %s", partType)
		}
	}
	return parsed.Header, text, html
}

// TestSMTPSenderDeliversOverTLS comprueba el envío real por SMTP contra el servidor falso:
// sube a TLS con STARTTLS, se autentica y entrega el correo con sus dos versiones intactas.
func TestSMTPSenderDeliversOverTLS(t *testing.T) {
	certificate, authorities := testCertificate(t)
	server := startFakeSMTP(t, certificate)
	settings := server.settings()
	settings.User, settings.Password = "konto", "clave-smtp-de-prueba"

	sender, err := NewSMTPSender(settings)
	if err != nil {
		t.Fatal(err)
	}
	sender.rootCAs = authorities
	message := sampleMessage()
	if err := sender.Send(context.Background(), message); err != nil {
		t.Fatalf("el envío debía salir bien: %v", err)
	}

	server.mutex.Lock()
	defer server.mutex.Unlock()
	if !server.usedTLS {
		t.Error("el correo debía viajar cifrado (STARTTLS)")
	}
	if server.username != "konto" || server.password != "clave-smtp-de-prueba" {
		t.Error("el servidor no recibió el usuario y la contraseña")
	}
	if !strings.Contains(server.from, "<avisos@konto.example.test>") {
		t.Errorf("remitente del sobre: %q", server.from)
	}
	if len(server.recipients) != 1 || !strings.Contains(server.recipients[0], "<rosa@example.test>") {
		t.Errorf("destinatarios del sobre: %v", server.recipients)
	}

	header, text, html := decodeParts(t, server.data)
	// El servidor falso entrega los saltos de línea como CRLF; el contenido es el mismo.
	if strings.ReplaceAll(text, "\r\n", "\n") != message.Text {
		t.Errorf("el cuerpo de texto llegó distinto:\n%s", text)
	}
	if strings.ReplaceAll(html, "\r\n", "\n") != message.HTML {
		t.Error("el cuerpo HTML llegó distinto")
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(header.Get("Subject"))
	if err != nil || subject != "Tu invitación a Konto" {
		t.Errorf("asunto recibido: %q (error: %v)", subject, err)
	}
	from, err := mail.ParseAddress(header.Get("From"))
	if err != nil || from.Address != "avisos@konto.example.test" || from.Name != "Konto" {
		t.Errorf("encabezado From: %q", header.Get("From"))
	}
	if to, err := mail.ParseAddress(header.Get("To")); err != nil || to.Address != "rosa@example.test" {
		t.Errorf("encabezado To: %q", header.Get("To"))
	}
	if _, err := header.Date(); err != nil {
		t.Errorf("encabezado Date inválido: %v", err)
	}
	if id := header.Get("Message-ID"); !strings.HasSuffix(id, "@konto.example.test>") {
		t.Errorf("encabezado Message-ID: %q", id)
	}
	if header.Get("Auto-Submitted") != "auto-generated" || header.Get("MIME-Version") != "1.0" {
		t.Errorf("faltan encabezados del correo automático: %v", header)
	}
}

// TestSMTPSenderRefusesUntrustedOrPlainServers comprueba que no se envía nada si el servidor
// no ofrece cifrado o si su certificado no es de confianza.
func TestSMTPSenderRefusesUntrustedOrPlainServers(t *testing.T) {
	plain := startFakeSMTP(t, nil)
	sender, err := NewSMTPSender(plain.settings())
	if err != nil {
		t.Fatal(err)
	}
	err = sender.Send(context.Background(), sampleMessage())
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Errorf("sin STARTTLS el envío debía rechazarse: %v", err)
	}

	// Con certificado, pero sin que el cliente confíe en su autoridad.
	certificate, _ := testCertificate(t)
	untrusted := startFakeSMTP(t, certificate)
	sender, err = NewSMTPSender(untrusted.settings())
	if err != nil {
		t.Fatal(err)
	}
	if err := sender.Send(context.Background(), sampleMessage()); err == nil {
		t.Error("un certificado que no es de confianza debía rechazarse")
	}

	for _, server := range []*fakeSMTPServer{plain, untrusted} {
		server.mutex.Lock()
		if server.deliveries != 0 {
			t.Error("no debía entregarse ningún correo")
		}
		server.mutex.Unlock()
	}
}

// TestSMTPSenderReportsRejection comprueba que el rechazo del servidor llega como error (el
// worker lo reintenta) y que un servidor apagado también.
func TestSMTPSenderReportsRejection(t *testing.T) {
	server := startFakeSMTP(t, nil)
	server.rejectRecipient = true
	sender, err := NewSMTPSender(server.settings())
	if err != nil {
		t.Fatal(err)
	}
	sender.allowPlaintext = true
	if err := sender.Send(context.Background(), sampleMessage()); err == nil || !strings.Contains(err.Error(), "destinatario") {
		t.Errorf("el rechazo del destinatario debía reportarse: %v", err)
	}

	server.rejectRecipient = false
	if err := sender.Send(context.Background(), sampleMessage()); err != nil {
		t.Errorf("el envío en claro permitido por la prueba debía salir bien: %v", err)
	}

	settings := server.settings()
	server.listener.Close()
	down, err := NewSMTPSender(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := down.Send(context.Background(), sampleMessage()); err == nil {
		t.Error("con el servidor apagado el envío debía fallar")
	}

	if _, err := NewSMTPSender(config.SMTP{Host: "127.0.0.1", Port: 587, From: "sin arroba"}); err == nil {
		t.Error("un remitente inválido debía rechazarse al crear el envío")
	}
}

package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/eliver-perez/konto/internal/config"
)

// Tiempos límite del envío por SMTP.
const (
	smtpDialTimeout = 15 * time.Second
	smtpSendTimeout = 60 * time.Second
)

// implicitTLSPort es el puerto en el que la conexión empieza cifrada (SMTPS). En los demás
// se empieza en claro y se sube a TLS con STARTTLS.
const implicitTLSPort = 465

// SMTPSender entrega los correos por SMTP, siempre con TLS.
type SMTPSender struct {
	settings config.SMTP
	// from es el remitente ya interpretado: su dirección va en el sobre y el nombre completo
	// en el encabezado.
	from *mail.Address
	// allowPlaintext permite enviar sin TLS a un servidor que no ofrece STARTTLS. Lo activa
	// config.SMTP.LocalPlaintext (desarrollo y servidor local) y lo usan las pruebas.
	allowPlaintext bool
	// rootCAs son las autoridades con las que se valida el certificado del servidor. Nil usa
	// las del sistema; las pruebas ponen la de su servidor falso.
	rootCAs *x509.CertPool
}

// NewSMTPSender crea el envío por SMTP con la configuración indicada.
func NewSMTPSender(settings config.SMTP) (*SMTPSender, error) {
	from, err := mail.ParseAddress(settings.From)
	if err != nil {
		return nil, errors.New("la dirección del remitente (KONTO_SMTP_FROM) no es válida")
	}
	return &SMTPSender{settings: settings, from: from, allowPlaintext: settings.LocalPlaintext}, nil
}

// Send entrega el mensaje. Abre una conexión por correo: el volumen de Konto es bajo y así
// no hay conexiones a medias que cuidar.
func (sender *SMTPSender) Send(ctx context.Context, message Message) error {
	recipient, err := mail.ParseAddress(message.To)
	if err != nil {
		return errors.New("la dirección del destinatario no es válida")
	}
	body, err := sender.buildMessage(recipient, message)
	if err != nil {
		return err
	}

	address := net.JoinHostPort(sender.settings.Host, strconv.Itoa(sender.settings.Port))
	dialer := &net.Dialer{Timeout: smtpDialTimeout}
	tlsConfig := &tls.Config{
		ServerName: sender.settings.Host,
		MinVersion: tls.VersionTLS12,
		RootCAs:    sender.rootCAs,
	}

	var connection net.Conn
	if sender.settings.Port == implicitTLSPort {
		secure := &tls.Dialer{NetDialer: dialer, Config: tlsConfig}
		connection, err = secure.DialContext(ctx, "tcp", address)
	} else {
		connection, err = dialer.DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return fmt.Errorf("no se pudo conectar al servidor de correo: %w", err)
	}
	defer connection.Close()
	if err := connection.SetDeadline(time.Now().Add(smtpSendTimeout)); err != nil {
		return fmt.Errorf("no se pudo fijar el tiempo límite del envío: %w", err)
	}

	client, err := smtp.NewClient(connection, sender.settings.Host)
	if err != nil {
		return fmt.Errorf("el servidor de correo no respondió al saludo: %w", err)
	}
	defer client.Close()

	if sender.settings.Port != implicitTLSPort {
		supported, _ := client.Extension("STARTTLS")
		switch {
		case supported:
			if err := client.StartTLS(tlsConfig); err != nil {
				return fmt.Errorf("no se pudo cifrar la conexión con el servidor de correo (STARTTLS): %w", err)
			}
		case !sender.allowPlaintext:
			return errors.New("el servidor de correo no ofrece STARTTLS: Konto no envía correo sin cifrar")
		}
	}

	if sender.settings.User != "" {
		auth := smtp.PlainAuth("", sender.settings.User, sender.settings.Password, sender.settings.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("el servidor de correo rechazó el usuario o la contraseña: %w", err)
		}
	}
	if err := client.Mail(sender.from.Address); err != nil {
		return fmt.Errorf("el servidor de correo rechazó al remitente: %w", err)
	}
	if err := client.Rcpt(recipient.Address); err != nil {
		return fmt.Errorf("el servidor de correo rechazó al destinatario: %w", err)
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("el servidor de correo no aceptó el mensaje: %w", err)
	}
	if _, err := writer.Write(body); err != nil {
		return fmt.Errorf("no se pudo enviar el mensaje: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("el servidor de correo no confirmó el mensaje: %w", err)
	}
	// Quit solo es cortesía: el mensaje ya fue aceptado.
	_ = client.Quit()
	return nil
}

// buildMessage arma el correo completo (encabezados y cuerpo) en formato MIME, con las dos
// versiones del cuerpo: texto y HTML.
func (sender *SMTPSender) buildMessage(recipient *mail.Address, message Message) ([]byte, error) {
	var parts bytes.Buffer
	writer := multipart.NewWriter(&parts)
	if err := writePart(writer, "text/plain; charset=utf-8", message.Text); err != nil {
		return nil, err
	}
	if err := writePart(writer, "text/html; charset=utf-8", message.HTML); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("no se pudo cerrar el cuerpo del correo: %w", err)
	}

	messageID, err := newMessageID(sender.from.Address)
	if err != nil {
		return nil, err
	}

	var full bytes.Buffer
	writeHeader(&full, "From", sender.from.String())
	writeHeader(&full, "To", recipient.String())
	writeHeader(&full, "Subject", mime.QEncoding.Encode("utf-8", singleLine(message.Subject)))
	writeHeader(&full, "Date", time.Now().Format(time.RFC1123Z))
	writeHeader(&full, "Message-ID", messageID)
	writeHeader(&full, "MIME-Version", "1.0")
	// Marca el correo como automático, para que no lo contesten las respuestas automáticas.
	writeHeader(&full, "Auto-Submitted", "auto-generated")
	writeHeader(&full, "Content-Type", "multipart/alternative; boundary="+writer.Boundary())
	full.WriteString("\r\n")
	full.Write(parts.Bytes())
	return full.Bytes(), nil
}

// writeHeader escribe un encabezado del correo.
func writeHeader(buffer *bytes.Buffer, name string, value string) {
	buffer.WriteString(name)
	buffer.WriteString(": ")
	buffer.WriteString(value)
	buffer.WriteString("\r\n")
}

// writePart agrega una versión del cuerpo, codificada como quoted-printable.
func writePart(writer *multipart.Writer, contentType string, body string) error {
	header := textproto.MIMEHeader{}
	header.Set("Content-Type", contentType)
	header.Set("Content-Transfer-Encoding", "quoted-printable")
	part, err := writer.CreatePart(header)
	if err != nil {
		return fmt.Errorf("no se pudo crear una parte del correo: %w", err)
	}
	encoder := quotedprintable.NewWriter(part)
	if _, err := encoder.Write([]byte(body)); err != nil {
		return fmt.Errorf("no se pudo codificar el cuerpo del correo: %w", err)
	}
	if err := encoder.Close(); err != nil {
		return fmt.Errorf("no se pudo codificar el cuerpo del correo: %w", err)
	}
	return nil
}

// newMessageID genera el identificador único del correo, con el dominio del remitente.
func newMessageID(fromAddress string) (string, error) {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("no se pudo generar el identificador del correo: %w", err)
	}
	domain := "konto.invalid"
	if _, after, found := strings.Cut(fromAddress, "@"); found && after != "" {
		domain = after
	}
	return "<" + hex.EncodeToString(random) + "@" + domain + ">", nil
}

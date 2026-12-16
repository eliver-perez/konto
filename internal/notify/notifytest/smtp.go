package notifytest

import (
	"bufio"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Delivery es un correo que recibió el servidor SMTP de prueba.
type Delivery struct {
	// From y To son el remitente y los destinatarios del sobre, sin los picos.
	From string
	To   []string
	// Data es el mensaje completo: encabezados y cuerpo MIME.
	Data string
}

// SMTPServer es un servidor SMTP mínimo y sin cifrar que corre dentro de una prueba, en la
// propia máquina, y guarda lo que recibe. Konto solo le habla sin cifrar en desarrollo y con un
// servidor local (D-050), que es como lo usan las pruebas de la consola y de punta a punta.
type SMTPServer struct {
	listener net.Listener

	mutex      sync.Mutex
	deliveries []Delivery
}

// StartSMTP arranca el servidor de prueba en un puerto libre de 127.0.0.1. Se cierra solo al
// terminar la prueba.
func StartSMTP(t testing.TB) *SMTPServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("no se pudo abrir el servidor SMTP de prueba: %v", err)
	}
	server := &SMTPServer{listener: listener}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go server.serve(connection)
		}
	}()
	return server
}

// Port devuelve el puerto en el que escucha.
func (server *SMTPServer) Port() int {
	_, text, _ := net.SplitHostPort(server.listener.Addr().String())
	port, _ := strconv.Atoi(text)
	return port
}

// Close deja de aceptar conexiones. Sirve para probar un servidor que no responde.
func (server *SMTPServer) Close() {
	server.listener.Close()
}

// Deliveries devuelve una copia de los correos recibidos, en orden.
func (server *SMTPServer) Deliveries() []Delivery {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	return append([]Delivery(nil), server.deliveries...)
}

// WaitFor espera hasta que haya al menos count correos recibidos o pase timeout, y devuelve
// los que haya.
func (server *SMTPServer) WaitFor(count int, timeout time.Duration) []Delivery {
	deadline := time.Now().Add(timeout)
	for {
		deliveries := server.Deliveries()
		if len(deliveries) >= count || time.Now().After(deadline) {
			return deliveries
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// serve atiende una conexión con el subconjunto de SMTP que usa el envío de Konto.
func (server *SMTPServer) serve(connection net.Conn) {
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(30 * time.Second))
	reader := bufio.NewReader(connection)
	reply := func(line string) { _, _ = io.WriteString(connection, line+"\r\n") }
	var current Delivery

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
			reply("250-AUTH PLAIN")
			reply("250 8BITMIME")
		case strings.HasPrefix(upper, "AUTH PLAIN"):
			reply("235 autenticado")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			current = Delivery{From: envelopeAddress(command[len("MAIL FROM:"):])}
			reply("250 remitente aceptado")
		case strings.HasPrefix(upper, "RCPT TO:"):
			current.To = append(current.To, envelopeAddress(command[len("RCPT TO:"):]))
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
			current.Data = data.String()
			server.mutex.Lock()
			server.deliveries = append(server.deliveries, current)
			server.mutex.Unlock()
			current = Delivery{}
			reply("250 mensaje aceptado")
		case upper == "RSET", upper == "NOOP":
			reply("250 bien")
		case upper == "QUIT":
			reply("221 adiós")
			return
		default:
			reply("502 comando no reconocido")
		}
	}
}

// envelopeAddress saca la dirección de un MAIL FROM o RCPT TO: lo que va entre los picos, sin
// los parámetros que siguen (como BODY=8BITMIME).
func envelopeAddress(argument string) string {
	argument = strings.TrimSpace(argument)
	start := strings.Index(argument, "<")
	end := strings.Index(argument, ">")
	if start >= 0 && end > start {
		return argument[start+1 : end]
	}
	if fields := strings.Fields(argument); len(fields) > 0 {
		return fields[0]
	}
	return ""
}

package e2e

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/auth"
)

// program dice cómo correr el binario de Konto: su ruta, sus variables de entorno y su
// carpeta de trabajo. El entorno es exactamente el indicado: no hereda el de quien corre la
// prueba, para que la configuración local del desarrollador no intervenga.
type program struct {
	binary      string
	environment []string
	workDir     string
}

// run corre un comando del binario hasta que termina y devuelve lo que escribió en la salida
// estándar. Si el comando falla, falla la prueba.
func (p program) run(t *testing.T, arguments ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	command := exec.CommandContext(ctx, p.binary, arguments...)
	command.Env = p.environment
	command.Dir = p.workDir
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("konto %s falló: %v\n%s", strings.Join(arguments, " "), err, stderr.String())
	}
	return stdout.String()
}

// start arranca un servicio del binario (api o worker) y lo deja corriendo. Devuelve la
// función que lo detiene con SIGINT, como haría systemd, y comprueba que salga sin error; la
// prueba puede llamarla para reiniciar el servicio con otra configuración y, si no lo hace, se
// llama sola al terminar.
func (p program) start(t *testing.T, service string) (stop func()) {
	t.Helper()

	command := exec.Command(p.binary, service)
	command.Env = p.environment
	command.Dir = p.workDir
	output := &lockedBuffer{}
	command.Stdout = output
	command.Stderr = output
	if err := command.Start(); err != nil {
		t.Fatalf("no se pudo arrancar konto %s: %v", service, err)
	}
	finished := make(chan error, 1)
	go func() { finished <- command.Wait() }()

	var once sync.Once
	stop = func() {
		once.Do(func() {
			_ = command.Process.Signal(os.Interrupt)
			select {
			case err := <-finished:
				if err != nil {
					t.Errorf("konto %s no terminó limpio al detenerlo: %v", service, err)
				}
			case <-time.After(30 * time.Second):
				_ = command.Process.Kill()
				<-finished
				t.Errorf("konto %s no se detuvo con SIGINT en 30 segundos", service)
			}
			if t.Failed() {
				t.Logf("salida de konto %s:\n%s", service, output.String())
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

// with devuelve una copia del programa con las variables de entorno indicadas cambiadas
// («NOMBRE=valor») o quitadas («NOMBRE=» sin valor), para correrlo con otra configuración.
func (p program) with(changes ...string) program {
	names := make(map[string]bool, len(changes))
	for _, change := range changes {
		name, _, _ := strings.Cut(change, "=")
		names[name] = true
	}
	environment := make([]string, 0, len(p.environment)+len(changes))
	for _, variable := range p.environment {
		name, _, _ := strings.Cut(variable, "=")
		if !names[name] {
			environment = append(environment, variable)
		}
	}
	for _, change := range changes {
		if name, value, _ := strings.Cut(change, "="); value != "" {
			environment = append(environment, name+"="+value)
		}
	}
	p.environment = environment
	return p
}

// lockedBuffer es un búfer que se puede escribir desde el proceso y leer desde la prueba al
// mismo tiempo.
type lockedBuffer struct {
	mutex  sync.Mutex
	buffer bytes.Buffer
}

// Write agrega texto al búfer.
func (b *lockedBuffer) Write(data []byte) (int, error) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.buffer.Write(data)
}

// String devuelve lo escrito hasta ahora.
func (b *lockedBuffer) String() string {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.buffer.String()
}

// freeAddress devuelve una dirección local (127.0.0.1:puerto) que nadie está usando, para
// que la prueba no choque con una API de desarrollo que ya esté corriendo.
func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("no se pudo reservar un puerto local: %v", err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("no se pudo liberar el puerto local: %v", err)
	}
	return address
}

// waitForHealth espera a que la API conteste su ruta de salud.
func waitForHealth(t *testing.T, baseURL string) {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(30 * time.Second)
	for {
		answer, err := client.Get(baseURL + "/api/v1/health")
		if err == nil {
			answer.Body.Close()
			if answer.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("la API no respondió en %s a los 30 segundos de arrancarla", baseURL)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// waitForMail espera a que el worker escriba en la carpeta de correos un mensaje del tipo y
// destinatario indicados, y devuelve su texto. Si mustContain no está vacío, espera además
// a que el texto lo incluya (el archivo podría leerse a medio escribir).
func waitForMail(t *testing.T, directory string, kind string, recipient string, mustContain string) string {
	t.Helper()
	marker := "_" + kind + "_" + recipient + "_"
	deadline := time.Now().Add(30 * time.Second)
	for {
		entries, _ := os.ReadDir(directory)
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasSuffix(name, ".txt") || !strings.Contains(name, marker) {
				continue
			}
			content, err := os.ReadFile(filepath.Join(directory, name))
			if err == nil && len(content) > 0 && strings.Contains(string(content), mustContain) {
				return string(content)
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no llegó el correo %q para %s a los 30 segundos", kind, recipient)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// linkToken saca de un texto (la salida de un comando o un correo) el token del enlace que
// apunta a la pantalla indicada, por ejemplo /invitacion.
func linkToken(t *testing.T, text string, baseURL string, path string) string {
	t.Helper()
	pattern := regexp.MustCompile(regexp.QuoteMeta(baseURL+path+"#token=") + `([A-Za-z0-9_-]{43})`)
	match := pattern.FindStringSubmatch(text)
	if match == nil {
		t.Fatalf("el texto no trae un enlace a %s%s", baseURL, path)
	}
	return match[1]
}

// totpPeriod es la duración, en segundos, de cada código de la app autenticadora (RFC 6238).
const totpPeriod = 30

// authenticator hace el papel de la app autenticadora del usuario.
//
// El servidor acepta el código del periodo actual y los de sus dos vecinos, pero nunca uno
// de un periodo ya usado o anterior a él. Por eso recuerda el último periodo que entregó y
// da siempre un código de un periodo posterior.
type authenticator struct {
	secret   string
	lastStep int64
}

// code devuelve un código que el servidor acepta en este momento. Usa el periodo más
// antiguo que siga disponible, así tres accesos seguidos no tienen que esperar; solo si ya
// se usaron los tres periodos aceptables espera al siguiente.
func (a *authenticator) code(t *testing.T) string {
	t.Helper()
	for {
		now := time.Now()
		current := now.Unix() / totpPeriod
		oldest := current - 1
		if now.Unix()%totpPeriod >= totpPeriod-3 {
			// El periodo está por cambiar: el vecino anterior podría dejar de aceptarse
			// mientras viaja la petición.
			oldest = current
		}
		step := max(oldest, a.lastStep+1)
		if step <= current+1 {
			a.lastStep = step
			code, err := auth.CodeForSecret(a.secret, time.Unix(step*totpPeriod, 0))
			if err != nil {
				t.Fatalf("no se pudo calcular el código de verificación: %v", err)
			}
			return code
		}
		time.Sleep(500 * time.Millisecond)
	}
}

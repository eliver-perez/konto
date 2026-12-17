package config

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// validKey es una llave maestra de prueba: 32 bytes en base64.
var validKey = base64.StdEncoding.EncodeToString(make([]byte, DataKeySize))

// devEnvironment devuelve un entorno de desarrollo completo y válido, que cada prueba ajusta.
func devEnvironment() map[string]string {
	return map[string]string{
		"KONTO_ENV":                "dev",
		"KONTO_PUBLIC_URL":         "http://localhost:8720",
		"KONTO_LISTEN":             "127.0.0.1:8720",
		"KONTO_DATABASE_URL":       "postgres://konto_app_dev:secreto@127.0.0.1:55720/konto_dev",
		"KONTO_OWNER_DATABASE_URL": "postgres://konto_owner_dev:secreto@127.0.0.1:55720/konto_dev",
		"KONTO_DATA_DIR":           "/tmp/konto/data",
		"KONTO_DATA_KEY":           validKey,
		"KONTO_MAIL_DIR":           "/tmp/konto/mail",
	}
}

// getenvFrom convierte un mapa en la función que Load espera.
func getenvFrom(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

// TestLoadValidDev comprueba que una configuración de desarrollo completa se acepta y que
// pasa las comprobaciones de todos los subcomandos.
func TestLoadValidDev(t *testing.T) {
	config, err := Load(getenvFrom(devEnvironment()))
	if err != nil {
		t.Fatalf("Load devolvió un error inesperado: %v", err)
	}
	if !config.IsDev() || config.SecureCookies() {
		t.Errorf("en dev se esperaba IsDev=true y SecureCookies=false")
	}
	if len(config.DataKey) != DataKeySize {
		t.Errorf("la llave debe tener %d bytes y tiene %d", DataKeySize, len(config.DataKey))
	}
	for name, check := range map[string]func() error{
		"RequireAPI":       config.RequireAPI,
		"RequireWorker":    config.RequireWorker,
		"RequireOwner":     config.RequireOwner,
		"RequireMigrate":   config.RequireMigrate,
		"RequireDataKey":   config.RequireDataKey,
		"RequirePublicURL": config.RequirePublicURL,
	} {
		if err := check(); err != nil {
			t.Errorf("%s devolvió un error inesperado: %v", name, err)
		}
	}
}

// TestLoadRejectsInvalidValues recorre los valores inválidos y comprueba que el mensaje
// nombra la variable culpable.
func TestLoadRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name     string
		variable string
		value    string
		wantText string
	}{
		{"entorno vacío", "KONTO_ENV", "", "KONTO_ENV"},
		{"entorno desconocido", "KONTO_ENV", "staging", "KONTO_ENV"},
		{"url sin esquema", "KONTO_PUBLIC_URL", "konto.sicrat.com", "KONTO_PUBLIC_URL"},
		{"url con ruta", "KONTO_PUBLIC_URL", "http://localhost:8720/app", "KONTO_PUBLIC_URL"},
		{"url con otro esquema", "KONTO_PUBLIC_URL", "ftp://localhost", "KONTO_PUBLIC_URL"},
		{"listen sin puerto", "KONTO_LISTEN", "127.0.0.1", "KONTO_LISTEN"},
		{"listen con puerto inválido", "KONTO_LISTEN", "127.0.0.1:99999", "KONTO_LISTEN"},
		{"conexión con otro esquema", "KONTO_DATABASE_URL", "mysql://u:p@h/db", "KONTO_DATABASE_URL"},
		{"conexión sin base", "KONTO_OWNER_DATABASE_URL", "postgres://u:p@h:5432/", "KONTO_OWNER_DATABASE_URL"},
		{"carpeta de datos relativa", "KONTO_DATA_DIR", "datos", "KONTO_DATA_DIR"},
		{"llave que no es base64", "KONTO_DATA_KEY", "no es base64!", "KONTO_DATA_KEY"},
		{"llave corta", "KONTO_DATA_KEY", base64.StdEncoding.EncodeToString(make([]byte, 16)), "KONTO_DATA_KEY"},
		{"carpeta de correo relativa", "KONTO_MAIL_DIR", "correo", "KONTO_MAIL_DIR"},
		{"proxy inválido", "KONTO_TRUSTED_PROXIES", "127.0.0.1, no-es-ip", "KONTO_TRUSTED_PROXIES"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			environment := devEnvironment()
			environment[testCase.variable] = testCase.value
			_, err := Load(getenvFrom(environment))
			if err == nil {
				t.Fatalf("se esperaba un error por %s=%q", testCase.variable, testCase.value)
			}
			if !strings.Contains(err.Error(), testCase.wantText) {
				t.Errorf("el error debe nombrar %s y dice: %v", testCase.wantText, err)
			}
		})
	}
}

// TestLoadNeverEchoesSecrets comprueba que los errores de la llave y de las conexiones no
// repiten el valor recibido.
func TestLoadNeverEchoesSecrets(t *testing.T) {
	const secret = "contraseña-muy-secreta"
	cases := map[string]string{
		"KONTO_DATABASE_URL":       "mysql://usuario:" + secret + "@host/base",
		"KONTO_OWNER_DATABASE_URL": "postgres://usuario:" + secret + "@host",
		"KONTO_DATA_KEY":           secret,
	}
	for variable, value := range cases {
		environment := devEnvironment()
		environment[variable] = value
		_, err := Load(getenvFrom(environment))
		if err == nil {
			t.Fatalf("se esperaba un error por %s", variable)
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("el error de %s repite el secreto: %v", variable, err)
		}
	}
}

// TestLoadProductionRules comprueba las reglas que solo aplican fuera de desarrollo.
func TestLoadProductionRules(t *testing.T) {
	production := func() map[string]string {
		environment := devEnvironment()
		environment["KONTO_ENV"] = "prod"
		environment["KONTO_PUBLIC_URL"] = "https://konto.sicrat.com"
		environment["KONTO_LISTEN"] = "127.0.0.1:8721"
		environment["KONTO_SMTP_HOST"] = "smtp.example.com"
		environment["KONTO_SMTP_FROM"] = "Konto <avisos@example.com>"
		delete(environment, "KONTO_MAIL_DIR")
		return environment
	}

	config, err := Load(getenvFrom(production()))
	if err != nil {
		t.Fatalf("la configuración de producción válida fue rechazada: %v", err)
	}
	if !config.SecureCookies() {
		t.Errorf("en prod las cookies deben llevar Secure")
	}
	if config.SMTP.Port != defaultSMTPPort {
		t.Errorf("el puerto SMTP por omisión debe ser %d y es %d", defaultSMTPPort, config.SMTP.Port)
	}
	if config.PublicURL != "https://konto.sicrat.com" {
		t.Errorf("PublicURL inesperada: %q", config.PublicURL)
	}

	rejected := []struct {
		name     string
		variable string
		value    string
	}{
		{"http en producción", "KONTO_PUBLIC_URL", "http://konto.sicrat.com"},
		{"escuchar fuera de la máquina", "KONTO_LISTEN", "0.0.0.0:8721"},
		{"carpeta de correo en producción", "KONTO_MAIL_DIR", "/tmp/mail"},
		{"remitente inválido", "KONTO_SMTP_FROM", "no es un correo"},
		{"usuario SMTP sin contraseña", "KONTO_SMTP_USER", "usuario"},
		{"puerto SMTP inválido", "KONTO_SMTP_PORT", "abc"},
	}
	for _, testCase := range rejected {
		t.Run(testCase.name, func(t *testing.T) {
			environment := production()
			environment[testCase.variable] = testCase.value
			if _, err := Load(getenvFrom(environment)); err == nil {
				t.Errorf("se esperaba un error por %s=%q", testCase.variable, testCase.value)
			}
		})
	}
}

// TestRequireListsMissingVariables comprueba que el error dice exactamente qué variables faltan.
func TestRequireListsMissingVariables(t *testing.T) {
	config, err := Load(getenvFrom(map[string]string{"KONTO_ENV": "dev"}))
	if err != nil {
		t.Fatalf("Load devolvió un error inesperado: %v", err)
	}

	err = config.RequireAPI()
	if err == nil {
		t.Fatal("RequireAPI debía fallar con la configuración vacía")
	}
	for _, name := range []string{"KONTO_PUBLIC_URL", "KONTO_LISTEN", "KONTO_DATABASE_URL", "KONTO_DATA_DIR", "KONTO_DATA_KEY"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("el error debe nombrar %s y dice: %v", name, err)
		}
	}

	if err := config.RequireOwner(); err == nil || !strings.Contains(err.Error(), "KONTO_OWNER_DATABASE_URL") {
		t.Errorf("RequireOwner debe pedir KONTO_OWNER_DATABASE_URL y dice: %v", err)
	}
	if err := config.RequireMigrate(); err == nil {
		t.Error("RequireMigrate debía fallar con la configuración vacía")
	}
}

// TestWorkerRunsWithoutMailServer comprueba que el worker no exige servidor de correo (D-048)
// y cómo se decide la forma de entregar: SMTP, la carpeta de desarrollo o ninguna.
func TestWorkerRunsWithoutMailServer(t *testing.T) {
	environment := devEnvironment()
	delete(environment, "KONTO_MAIL_DIR")
	config, err := Load(getenvFrom(environment))
	if err != nil {
		t.Fatalf("Load devolvió un error inesperado: %v", err)
	}
	if err := config.RequireWorker(); err != nil {
		t.Errorf("sin carpeta de correo ni SMTP, el worker debe poder arrancar: %v", err)
	}
	if got := config.MailDelivery(); got != DeliveryNone {
		t.Errorf("sin carpeta de correo ni SMTP no hay a dónde entregar, y dice %q", got)
	}

	environment = devEnvironment()
	config, err = Load(getenvFrom(environment))
	if err != nil || config.MailDelivery() != DeliveryFolder {
		t.Errorf("con KONTO_MAIL_DIR se entrega en la carpeta (error: %v)", err)
	}
	environment["KONTO_SMTP_HOST"] = "smtp.example.com"
	environment["KONTO_SMTP_FROM"] = "Konto <avisos@example.com>"
	config, err = Load(getenvFrom(environment))
	if err != nil || config.MailDelivery() != DeliverySMTP {
		t.Errorf("con KONTO_SMTP_HOST se entrega por SMTP, aunque haya carpeta (error: %v)", err)
	}
}

// TestWorkerAndConsoleNeedTheDataKey comprueba que quien lee o escribe la cola de correo exige
// la llave maestra: el worker descifra con ella los correos y la consola cifra los que encola.
func TestWorkerAndConsoleNeedTheDataKey(t *testing.T) {
	environment := devEnvironment()
	delete(environment, "KONTO_DATA_KEY")
	config, err := Load(getenvFrom(environment))
	if err != nil {
		t.Fatalf("Load devolvió un error inesperado: %v", err)
	}
	if err := config.RequireWorker(); err == nil || !strings.Contains(err.Error(), "KONTO_DATA_KEY") {
		t.Errorf("sin la llave maestra, el worker debe pedir KONTO_DATA_KEY y dice: %v", err)
	}
	if err := config.RequireDataKey(); err == nil || !strings.Contains(err.Error(), "KONTO_DATA_KEY") {
		t.Errorf("RequireDataKey debe pedir KONTO_DATA_KEY y dice: %v", err)
	}

	// El worker lee los PDF subidos de la carpeta de datos (etapa 6).
	environment = devEnvironment()
	delete(environment, "KONTO_DATA_DIR")
	config, err = Load(getenvFrom(environment))
	if err != nil {
		t.Fatalf("Load devolvió un error inesperado: %v", err)
	}
	if err := config.RequireWorker(); err == nil || !strings.Contains(err.Error(), "KONTO_DATA_DIR") {
		t.Errorf("sin carpeta de datos, el worker debe pedir KONTO_DATA_DIR y dice: %v", err)
	}
}

// TestTrustedProxies comprueba que se aceptan direcciones sueltas y rangos.
func TestTrustedProxies(t *testing.T) {
	environment := devEnvironment()
	environment["KONTO_TRUSTED_PROXIES"] = "127.0.0.1, 10.0.0.0/8, ::1"
	config, err := Load(getenvFrom(environment))
	if err != nil {
		t.Fatalf("Load devolvió un error inesperado: %v", err)
	}
	if len(config.TrustedProxies) != 3 {
		t.Fatalf("se esperaban 3 proxies y hay %d", len(config.TrustedProxies))
	}
	if config.TrustedProxies[0].String() != "127.0.0.1/32" || config.TrustedProxies[1].String() != "10.0.0.0/8" {
		t.Errorf("proxies inesperados: %v", config.TrustedProxies)
	}
}

// TestParseEnvFile comprueba el formato de los archivos .env.
func TestParseEnvFile(t *testing.T) {
	content := strings.Join([]string{
		"# comentario",
		"; otro comentario",
		"",
		"KONTO_ENV=dev",
		"  KONTO_LISTEN = 127.0.0.1:8720  ",
		`KONTO_SMTP_FROM="Konto <avisos@example.com>"`,
		"KONTO_DATA_KEY='abc=def=='",
		"KONTO_EMPTY=",
	}, "\n")
	values, err := ParseEnvFile(content)
	if err != nil {
		t.Fatalf("ParseEnvFile devolvió un error inesperado: %v", err)
	}
	want := map[string]string{
		"KONTO_ENV":       "dev",
		"KONTO_LISTEN":    "127.0.0.1:8720",
		"KONTO_SMTP_FROM": "Konto <avisos@example.com>",
		"KONTO_DATA_KEY":  "abc=def==",
		"KONTO_EMPTY":     "",
	}
	if len(values) != len(want) {
		t.Fatalf("se esperaban %d variables y hay %d: %v", len(want), len(values), values)
	}
	for name, value := range want {
		if values[name] != value {
			t.Errorf("%s: se esperaba %q y vale %q", name, value, values[name])
		}
	}
}

// TestParseEnvFileErrorHidesContent comprueba que una línea mal formada se reporta por su
// número, sin repetir su contenido.
func TestParseEnvFileErrorHidesContent(t *testing.T) {
	_, err := ParseEnvFile("KONTO_ENV=dev\nesto no es una variable secreto123\n")
	if err == nil {
		t.Fatal("se esperaba un error por la línea mal formada")
	}
	if !strings.Contains(err.Error(), "línea 2") {
		t.Errorf("el error debe decir la línea 2 y dice: %v", err)
	}
	if strings.Contains(err.Error(), "secreto123") {
		t.Errorf("el error repite el contenido de la línea: %v", err)
	}
}

// TestLookupPrecedence comprueba que el entorno real gana a los archivos y que, entre
// archivos, gana el último.
func TestLookupPrecedence(t *testing.T) {
	directory := t.TempDir()
	first := filepath.Join(directory, "config.env")
	second := filepath.Join(directory, "owner.env")
	if err := os.WriteFile(first, []byte("A=archivo1\nB=archivo1\nC=archivo1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("B=archivo2\nC=archivo2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	environ := func(name string) (string, bool) {
		if name == "C" {
			return "entorno", true
		}
		return "", false
	}

	getenv, err := Lookup(environ, []string{first, second})
	if err != nil {
		t.Fatalf("Lookup devolvió un error inesperado: %v", err)
	}
	for name, want := range map[string]string{"A": "archivo1", "B": "archivo2", "C": "entorno", "D": ""} {
		if got := getenv(name); got != want {
			t.Errorf("%s: se esperaba %q y vale %q", name, want, got)
		}
	}

	if _, err := Lookup(environ, []string{filepath.Join(directory, "no-existe.env")}); err == nil {
		t.Error("se esperaba un error por el archivo que no existe")
	}
}

// TestLocalPlaintextOnlyInDevelopment comprueba que el envío sin cifrar a un servidor SMTP solo
// se permite en desarrollo y con un servidor de la propia máquina (D-050).
func TestLocalPlaintextOnlyInDevelopment(t *testing.T) {
	cases := []struct {
		env, host string
		want      bool
	}{
		{"dev", "127.0.0.1", true},
		{"dev", "localhost", true},
		{"dev", "::1", true},
		{"dev", "smtp.example.com", false},
		{"dev", "192.0.2.10", false},
		{"test", "127.0.0.1", false},
		{"prod", "localhost", false},
	}
	for _, test := range cases {
		environment := devEnvironment()
		environment["KONTO_ENV"] = test.env
		if test.env != "dev" {
			environment["KONTO_PUBLIC_URL"] = "https://konto-test.sicrat.com"
			delete(environment, "KONTO_MAIL_DIR")
		}
		environment["KONTO_SMTP_HOST"] = test.host
		environment["KONTO_SMTP_FROM"] = "Konto <avisos@example.com>"
		config, err := Load(getenvFrom(environment))
		if err != nil {
			t.Fatalf("%s con %s: Load falló: %v", test.env, test.host, err)
		}
		if config.SMTP.LocalPlaintext != test.want {
			t.Errorf("%s con %s: LocalPlaintext es %v y debía ser %v", test.env, test.host, config.SMTP.LocalPlaintext, test.want)
		}
	}
}

// TestDeployExamplesLoad comprueba que los ejemplos de deploy/ son configuración válida para
// el entorno de pruebas con solo cambiar los CAMBIAR, que arrancan sin servidor de correo
// (D-048) y que documentan todas las variables que lee el binario.
func TestDeployExamplesLoad(t *testing.T) {
	examples := []string{
		filepath.Join("..", "..", "deploy", "config.env.example"),
		filepath.Join("..", "..", "deploy", "owner.env.example"),
	}
	values := make(map[string]string)
	var documented strings.Builder
	for _, path := range examples {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("no se pudo leer %s: %v", path, err)
		}
		documented.Write(content)
		parsed, err := ParseEnvFile(string(content))
		if err != nil {
			t.Fatalf("%s no tiene el formato de EnvironmentFile: %v", path, err)
		}
		for name, value := range parsed {
			values[name] = value
		}
	}
	// Lo que el propietario cambia al instalar.
	for name, value := range values {
		if strings.Contains(value, "CAMBIAR") {
			values[name] = strings.ReplaceAll(value, "CAMBIAR", "secreto")
		}
	}
	values["KONTO_DATA_KEY"] = validKey

	loaded, err := Load(func(name string) string { return values[name] })
	if err != nil {
		t.Fatalf("los ejemplos de deploy/ no cargan: %v", err)
	}
	if loaded.Env != "test" || loaded.IsDev() {
		t.Errorf("los ejemplos son del entorno de pruebas y cargaron como %q", loaded.Env)
	}
	if got := loaded.MailDelivery(); got != DeliveryNone {
		t.Errorf("el primer despliegue va sin servidor de correo y cargó con entrega %q", got)
	}
	for _, check := range []func() error{loaded.RequireAPI, loaded.RequireWorker, loaded.RequireOwner} {
		if err := check(); err != nil {
			t.Errorf("con los ejemplos falta configuración: %v", err)
		}
	}
	if len(loaded.TrustedProxies) != 1 || loaded.TrustedProxies[0].String() != "127.0.0.1/32" {
		t.Errorf("KONTO_TRUSTED_PROXIES debe listar solo a Nginx (127.0.0.1) y quedó %v", loaded.TrustedProxies)
	}

	// Cada variable que lee el binario está documentada en algún ejemplo.
	source, err := os.ReadFile("config.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, match := range regexp.MustCompile(`get\("(KONTO_[A-Z_]+)"\)`).FindAllStringSubmatch(string(source), -1) {
		if !strings.Contains(documented.String(), match[1]) {
			t.Errorf("la variable %s no está documentada en deploy/config.env.example ni en owner.env.example", match[1])
		}
	}
}

// TestProxyWithoutTrust comprueba cuándo se avisa que falta declarar el proxy de confianza:
// solo fuera de desarrollo, escuchando en una dirección local y sin KONTO_TRUSTED_PROXIES.
func TestProxyWithoutTrust(t *testing.T) {
	cases := []struct {
		name    string
		env     string
		listen  string
		proxies string
		want    bool
	}{
		{"pruebas detrás de Nginx sin declararlo", "test", "127.0.0.1:8720", "", true},
		{"pruebas con Nginx declarado", "test", "127.0.0.1:8720", "127.0.0.1", false},
		{"desarrollo en la Mac", "dev", "127.0.0.1:8720", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			values := map[string]string{
				"KONTO_ENV":             tc.env,
				"KONTO_PUBLIC_URL":      "https://konto-test.sicrat.com",
				"KONTO_LISTEN":          tc.listen,
				"KONTO_DATABASE_URL":    "postgres://konto_app_test:secreto@127.0.0.1:5432/konto_test",
				"KONTO_DATA_DIR":        "/srv/konto/test/data",
				"KONTO_DATA_KEY":        validKey,
				"KONTO_TRUSTED_PROXIES": tc.proxies,
			}
			if tc.env == "dev" {
				values["KONTO_PUBLIC_URL"] = "http://localhost:8720"
			}
			loaded, err := Load(func(name string) string { return values[name] })
			if err != nil {
				t.Fatalf("la configuración debía cargar: %v", err)
			}
			if got := loaded.ProxyWithoutTrust(); got != tc.want {
				t.Errorf("ProxyWithoutTrust() = %v; se esperaba %v", got, tc.want)
			}
		})
	}
}

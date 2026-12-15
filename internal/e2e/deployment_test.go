package e2e

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/testdb"
)

// deployment es una instalación de Konto para una prueba: el binario compilado, su base
// temporal vacía y sus carpetas de trabajo.
type deployment struct {
	// konto corre el binario con el entorno de esta instalación.
	konto program
	// baseURL es la dirección pública de la instalación.
	baseURL string
	// mailDir es la carpeta donde el worker escribe los correos en lugar de enviarlos.
	mailDir string
	// database es la base temporal. Las pruebas la consultan directamente solo para revisar
	// cómo quedó guardado algo que la API no enseña.
	database *testdb.Database
}

// newDeployment prepara una instalación nueva sobre una base vacía. No corre nada: cada
// prueba decide cuándo migrar y cuándo arrancar la API y el worker. Omite la prueba si no se
// indicó el binario.
func newDeployment(t *testing.T) deployment {
	t.Helper()

	binary := os.Getenv("KONTO_E2E_BIN")
	if binary == "" {
		t.Skip("prueba de punta a punta omitida: define KONTO_E2E_BIN con la ruta del binario, o corre scripts/e2e.sh")
	}
	if !filepath.IsAbs(binary) {
		t.Fatalf("KONTO_E2E_BIN debe ser una ruta absoluta, y vale %q", binary)
	}
	if _, err := os.Stat(binary); err != nil {
		t.Fatalf("no existe el binario de KONTO_E2E_BIN: %v", err)
	}

	database := testdb.NewEmpty(t)
	workDir := t.TempDir()
	mailDir := filepath.Join(workDir, "mail")
	address := freeAddress(t)
	baseURL := "http://" + address

	return deployment{
		konto: program{
			binary:  binary,
			workDir: workDir,
			environment: []string{
				"PATH=" + os.Getenv("PATH"),
				"KONTO_ENV=dev",
				"KONTO_PUBLIC_URL=" + baseURL,
				"KONTO_LISTEN=" + address,
				"KONTO_DATABASE_URL=" + database.AppURL,
				"KONTO_OWNER_DATABASE_URL=" + database.OwnerURL,
				"KONTO_DATA_DIR=" + filepath.Join(workDir, "data"),
				"KONTO_DATA_KEY=" + randomDataKey(t),
				"KONTO_MAIL_DIR=" + mailDir,
			},
		},
		baseURL:  baseURL,
		mailDir:  mailDir,
		database: database,
	}
}

// openDatabase abre una conexión a la base temporal de la instalación, que ya debe estar
// migrada, y la cierra al terminar la prueba.
func openDatabase(t *testing.T, url string, name string) *db.DB {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	database, err := db.Open(ctx, url, name)
	if err != nil {
		t.Fatalf("no se pudo abrir la base de la instalación: %v", err)
	}
	t.Cleanup(database.Close)
	return database
}

// randomDataKey genera una llave maestra de cifrado para la corrida: 32 bytes en base64.
func randomDataKey(t *testing.T) string {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("no se pudo generar la llave de cifrado de la prueba: %v", err)
	}
	return base64.StdEncoding.EncodeToString(key)
}

// acceptInvitation abre en un navegador nuevo el enlace de invitación que trae el texto (la
// salida de un comando o un correo) y define la contraseña. Devuelve el navegador, ya con la
// sesión del usuario, y la descripción de esa sesión.
func acceptInvitation(t *testing.T, baseURL string, text string, password string) (*browser, sessionState) {
	t.Helper()
	token := linkToken(t, text, baseURL, "/invitacion")
	user := newBrowser(t, baseURL)
	user.post("/api/v1/auth/link/check", map[string]string{"token": token, "kind": "invitation"}).
		expect(http.StatusOK)
	state := user.session(http.MethodPost, "/api/v1/auth/invitation/accept",
		map[string]string{"token": token, "password": password})
	if !state.Authenticated || state.User == nil {
		t.Fatalf("al aceptar la invitación debe quedar la sesión del usuario: %+v", state)
	}
	return user, state
}

// activateTwoFactor activa la verificación en dos pasos del usuario del navegador, que
// todavía no la tiene, y devuelve su app autenticadora.
func activateTwoFactor(t *testing.T, user *browser, password string) *authenticator {
	t.Helper()
	var setup struct {
		Secret string `json:"secret"`
	}
	user.post("/api/v1/account/2fa/setup", map[string]string{"password": password}).
		expect(http.StatusOK).decode(&setup)
	app := &authenticator{secret: setup.Secret}
	confirmAuthenticator(t, user, app)
	return app
}

// confirmAuthenticator confirma con un código la app autenticadora que el usuario acaba de
// escanear y comprueba que se entreguen los códigos de recuperación nuevos.
func confirmAuthenticator(t *testing.T, user *browser, app *authenticator) {
	t.Helper()
	var enabled struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	user.post("/api/v1/account/2fa/enable", map[string]string{"code": app.code(t)}).
		expect(http.StatusOK).decode(&enabled)
	if len(enabled.RecoveryCodes) != 10 {
		t.Fatalf("deben entregarse 10 códigos de recuperación y llegaron %d", len(enabled.RecoveryCodes))
	}
	if state := user.currentSession(); !state.Authenticated || state.MustEnableTwoFactor || !state.User.TwoFactorEnabled {
		t.Fatalf("con la verificación activa la sesión debe seguir abierta y sin pendientes: %+v", state)
	}
}

// signIn inicia sesión en un navegador nuevo con correo y contraseña. Si la cuenta tiene la
// verificación en dos pasos, app es su app autenticadora; si no, va en nil.
func signIn(t *testing.T, baseURL string, email string, password string, app *authenticator) *browser {
	t.Helper()
	user := newBrowser(t, baseURL)
	state := user.session(http.MethodPost, "/api/v1/auth/login",
		map[string]string{"email": email, "password": password})
	if app != nil {
		if state.Authenticated || !state.PendingTwoFactor {
			t.Fatalf("%s tiene la verificación en dos pasos: el acceso debe pedir el código: %+v", email, state)
		}
		state = user.session(http.MethodPost, "/api/v1/auth/login/2fa",
			map[string]any{"code": app.code(t), "remember": false})
	}
	if !state.Authenticated || state.PendingTwoFactor {
		t.Fatalf("%s debe poder iniciar sesión: %+v", email, state)
	}
	return user
}

// containsAny dice si un texto incluye alguna de las frases, y cuál.
func containsAny(text string, phrases []string) (string, bool) {
	for _, phrase := range phrases {
		if strings.Contains(text, phrase) {
			return phrase, true
		}
	}
	return "", false
}

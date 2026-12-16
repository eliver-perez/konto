package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/system"
)

// backupStampPattern es el nombre de la carpeta de un respaldo: la fecha en UTC.
var backupStampPattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z$`)

// TestBackupAndRestore comprueba el respaldo diario y la prueba de restauración (sección 17.3)
// con el mismo script que corre el VPS, deploy/konto-backup.sh: un fallo no borra respaldos
// anteriores, un respaldo correcto guarda la base y los archivos subidos, deja la marca que
// lee el estado del sistema sin seguir enlaces simbólicos que haya preparado el usuario del
// servicio, y aplica la retención; la restauración en una base temporal recupera todo sin
// tocar la base del entorno, también cuando esa base ya no existe (emergencia).
func TestBackupAndRestore(t *testing.T) {
	install := newDeployment(t)
	konto := install.konto
	script := backupScript(t)
	dataDir := filepath.Join(konto.workDir, "data")
	backupDir := filepath.Join(konto.workDir, "backups")
	sourceDatabase := databaseName(t, install.database.OwnerURL)
	environment := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"KONTO_OWNER_DATABASE_URL=" + install.database.OwnerURL,
		"KONTO_DATA_DIR=" + dataDir,
		"KONTO_BACKUP_DIR=" + backupDir,
	}

	step(t, "Instalación con datos: base migrada, superadministrador y dos archivos subidos")
	konto.run(t, "migrate")
	konto.run(t, "admin", "create-superadmin", "--email", "respaldo@example.test", "--name", "Respaldo")
	uploads := filepath.Join(dataDir, "uploads", "espacio")
	if err := os.MkdirAll(uploads, 0o700); err != nil {
		t.Fatalf("no se pudo crear la carpeta de archivos subidos: %v", err)
	}
	for _, name := range []string{"estado-1.bin", "estado-2.bin"} {
		if err := os.WriteFile(filepath.Join(uploads, name), randomBytes(t, 2048), 0o600); err != nil {
			t.Fatalf("no se pudo escribir un archivo subido de prueba: %v", err)
		}
	}

	step(t, "Un respaldo que falla no borra los respaldos anteriores ni deja la marca")
	expired := filepath.Join(backupDir, "20200101T000000Z")
	if err := os.MkdirAll(expired, 0o700); err != nil {
		t.Fatalf("no se pudo crear el respaldo viejo de prueba: %v", err)
	}
	broken := append([]string{}, environment...)
	broken = append(broken, "KONTO_OWNER_DATABASE_URL="+withPassword(t, install.database.OwnerURL, "incorrecta"))
	if output, err := runBackupScript(script, broken, "backup"); err == nil {
		t.Fatalf("el respaldo con una contraseña incorrecta no falló:\n%s", output)
	} else if !strings.Contains(output, "Los respaldos anteriores quedan intactos") {
		t.Errorf("el respaldo fallido no lo dijo con claridad:\n%s", output)
	}
	if got := backupEntries(t, backupDir); strings.Join(got, ",") != "20200101T000000Z" {
		t.Fatalf("después del fallo la carpeta de respaldos tiene %v; debía quedar solo el respaldo anterior", got)
	}
	if _, err := os.Stat(filepath.Join(dataDir, system.BackupStatusFile)); !os.IsNotExist(err) {
		t.Fatalf("el respaldo fallido dejó la marca de respaldo correcto (err=%v)", err)
	}

	step(t, "El respaldo correcto guarda la base y los archivos, y borra el que pasó de 14 días")
	// En el VPS el script corre como root y la carpeta de datos es del usuario del servicio, que
	// podría preparar enlaces simbólicos: uno con el nombre fijo que usaba antes el archivo
	// temporal, apuntando a un archivo ajeno, y la propia marca apuntando a otra carpeta. El
	// script no debe escribir a través de ninguno de los dos.
	victim := filepath.Join(t.TempDir(), "victima.txt")
	if err := os.WriteFile(victim, []byte("intacto\n"), 0o600); err != nil {
		t.Fatalf("no se pudo escribir el archivo de prueba: %v", err)
	}
	elsewhere := t.TempDir()
	marker := filepath.Join(dataDir, system.BackupStatusFile)
	if err := os.Symlink(victim, filepath.Join(dataDir, ".backup-status.json.tmp")); err != nil {
		t.Fatalf("no se pudo crear el enlace de prueba: %v", err)
	}
	if err := os.Symlink(elsewhere, marker); err != nil {
		t.Fatalf("no se pudo crear el enlace de prueba: %v", err)
	}
	output, err := runBackupScript(script, environment, "backup")
	if err != nil {
		t.Fatalf("el respaldo falló: %v\n%s", err, output)
	}
	if content, err := os.ReadFile(victim); err != nil || string(content) != "intacto\n" {
		t.Fatalf("el respaldo escribió a través de un enlace simbólico: %q (err=%v)", content, err)
	}
	if moved, err := os.ReadDir(elsewhere); err != nil || len(moved) != 0 {
		t.Fatalf("el respaldo dejó archivos en la carpeta a la que apuntaba la marca: %v (err=%v)", moved, err)
	}
	if info, err := os.Lstat(marker); err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o644 {
		t.Fatalf("la marca debe ser un archivo normal con permisos 0644: %v (err=%v)", info, err)
	}
	entries := backupEntries(t, backupDir)
	if len(entries) != 1 || !backupStampPattern.MatchString(entries[0]) {
		t.Fatalf("la carpeta de respaldos tiene %v; se esperaba solo el respaldo nuevo", entries)
	}
	latest := filepath.Join(backupDir, entries[0])
	dumpName := sourceDatabase + "-" + entries[0] + ".dump"
	for _, name := range []string{dumpName, "uploads.tar", "MANIFEST", "SHA256SUMS"} {
		info, err := os.Stat(filepath.Join(latest, name))
		if err != nil {
			t.Fatalf("al respaldo le falta %s: %v", name, err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s tiene permisos %v: solo su dueño debe poder leerlo", name, info.Mode().Perm())
		}
	}

	step(t, "El estado del sistema lee la marca que dejó el script")
	database := openDatabase(t, install.database.AppURL, "konto-e2e-backup")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	status, err := system.New(system.Settings{Env: "dev", DataDir: dataDir}, database, nil).Report(ctx)
	if err != nil {
		t.Fatalf("no se pudo armar el estado del sistema: %v", err)
	}
	backup := status.Backup
	if !backup.Found || backup.Dump != dumpName || backup.DumpBytes <= 0 || backup.Stale || backup.Problem != "" {
		t.Fatalf("el estado del sistema no reconoce el respaldo: %+v", backup)
	}

	step(t, "La prueba de restauración recupera la base y los archivos en una base temporal")
	target := fmt.Sprintf("konto_t_%d_%s", time.Now().Unix(), hex.EncodeToString(randomBytes(t, 4)))
	output, err = runBackupScript(script, environment, "restore-test", "--target-db", target)
	if err != nil {
		t.Fatalf("la prueba de restauración falló: %v\n%s", err, output)
	}
	for _, want := range []string{
		"Sumas SHA-256 correctas.",
		"Esquema versión ",
		"    users 1\n",
		"Archivos subidos extraídos: 2, como en el original.",
		"Prueba de restauración correcta.",
		"Base temporal " + target + " borrada.",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("la salida de la prueba de restauración no dice %q:\n%s", want, output)
		}
	}

	step(t, "La prueba de restauración funciona aunque ya no exista la base del entorno (emergencia)")
	missingDatabase := "konto_x_" + hex.EncodeToString(randomBytes(t, 4))
	missing := append([]string{}, environment...)
	missing = append(missing, "KONTO_OWNER_DATABASE_URL="+withDatabase(t, install.database.OwnerURL, missingDatabase))
	target = fmt.Sprintf("konto_t_%d_%s", time.Now().Unix(), hex.EncodeToString(randomBytes(t, 4)))
	output, err = runBackupScript(script, missing, "restore-test", "--from", latest, "--target-db", target)
	if err != nil {
		t.Fatalf("la prueba de restauración sin la base del entorno falló: %v\n%s", err, output)
	}
	for _, want := range []string{
		"No se pudo abrir la base " + missingDatabase + "; el catálogo se consulta en postgres.",
		"Prueba de restauración correcta.",
		"Base temporal " + target + " borrada.",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("la salida de la prueba de restauración no dice %q:\n%s", want, output)
		}
	}

	step(t, "La prueba de restauración nunca usa la base del entorno ni las del propio PostgreSQL")
	output, err = runBackupScript(script, environment, "restore-test", "--target-db", sourceDatabase)
	if err == nil || !strings.Contains(output, "no puede ser la base del entorno") {
		t.Fatalf("la prueba de restauración aceptó la base del entorno como destino (err=%v):\n%s", err, output)
	}
	output, err = runBackupScript(script, environment, "restore-test", "--target-db", "template1")
	if err == nil || !strings.Contains(output, "que es del propio PostgreSQL") {
		t.Fatalf("la prueba de restauración aceptó template1 como destino (err=%v):\n%s", err, output)
	}
}

// backupScript devuelve la ruta absoluta de deploy/konto-backup.sh. Las pruebas corren en la
// carpeta del paquete, dos niveles abajo de la raíz del repositorio.
func backupScript(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "..", "deploy", "konto-backup.sh"))
	if err != nil {
		t.Fatalf("no se pudo resolver la ruta del script de respaldo: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("no existe el script de respaldo: %v", err)
	}
	return path
}

// runBackupScript corre el script de respaldo con exactamente el entorno indicado y devuelve
// su salida estándar y de errores juntas.
func runBackupScript(script string, environment []string, arguments ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, script, arguments...)
	command.Env = environment
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	err := command.Run()
	return output.String(), err
}

// backupEntries lista lo que hay en la carpeta de respaldos, sin los archivos ocultos: el
// candado de flock (.flock), que en Linux se queda aunque el respaldo haya terminado.
func backupEntries(t *testing.T, directory string) []string {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf("no se pudo leer la carpeta de respaldos: %v", err)
	}
	var names []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		names = append(names, entry.Name())
	}
	return names
}

// databaseName saca el nombre de la base de una cadena de conexión.
func databaseName(t *testing.T, connection string) string {
	t.Helper()
	parsed, err := url.Parse(connection)
	if err != nil {
		t.Fatalf("cadena de conexión no válida: %v", err)
	}
	return strings.TrimPrefix(parsed.Path, "/")
}

// withPassword devuelve la cadena de conexión con otra contraseña.
func withPassword(t *testing.T, connection string, password string) string {
	t.Helper()
	parsed, err := url.Parse(connection)
	if err != nil {
		t.Fatalf("cadena de conexión no válida: %v", err)
	}
	parsed.User = url.UserPassword(parsed.User.Username(), password)
	return parsed.String()
}

// withDatabase devuelve la cadena de conexión apuntando a otra base.
func withDatabase(t *testing.T, connection string, database string) string {
	t.Helper()
	parsed, err := url.Parse(connection)
	if err != nil {
		t.Fatalf("cadena de conexión no válida: %v", err)
	}
	parsed.Path = "/" + database
	return parsed.String()
}

// randomBytes devuelve n bytes al azar: el contenido de los archivos subidos de prueba, que en
// la instalación real ya vienen cifrados.
func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	data := make([]byte, n)
	if _, err := rand.Read(data); err != nil {
		t.Fatalf("no se pudieron generar bytes al azar: %v", err)
	}
	return data
}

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

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/system"
)

// backupStampPattern es el nombre de la carpeta de un respaldo: la fecha en UTC.
var backupStampPattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z$`)

// TestBackupAndRestore comprueba el respaldo diario y la prueba de restauración (sección 17.3)
// con el mismo script que corre el VPS, deploy/konto-backup.sh: sin llave pública de age el
// respaldo no corre; un fallo no borra respaldos anteriores; un respaldo correcto guarda la base
// y los archivos subidos cifrados con age, sin texto legible, deja la marca que lee el estado del
// sistema sin seguir enlaces simbólicos que haya preparado el usuario del servicio, y aplica la
// retención; la restauración pide la llave privada, rechaza la equivocada y recupera todo en una
// base temporal sin tocar la base del entorno, también cuando esa base ya no existe
// (emergencia). Las llaves de age son de prueba y viven en una carpeta temporal.
func TestBackupAndRestore(t *testing.T) {
	requireAge(t)
	install := newDeployment(t)
	konto := install.konto
	script := backupScript(t)
	dataDir := filepath.Join(konto.workDir, "data")
	backupDir := filepath.Join(konto.workDir, "backups")
	sourceDatabase := databaseName(t, install.database.OwnerURL)
	keys := t.TempDir()
	owner := newAgeKeyPair(t, keys, "propietario")
	spare := newAgeKeyPair(t, keys, "reserva")
	outsider := newAgeKeyPair(t, keys, "ajena")
	withoutRecipient := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"KONTO_OWNER_DATABASE_URL=" + install.database.OwnerURL,
		"KONTO_DATA_DIR=" + dataDir,
		"KONTO_BACKUP_DIR=" + backupDir,
	}
	environment := append([]string{}, withoutRecipient...)
	environment = append(environment, "KONTO_BACKUP_AGE_RECIPIENT="+owner.recipient+","+spare.recipient)

	step(t, "Instalación con datos: base migrada, superadministrador y tres archivos subidos")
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
	// Los archivos subidos reales ya vienen cifrados; este es texto a propósito, para comprobar
	// que el respaldo tampoco lo deja legible.
	readable := "Estado de cuenta sintetico de prueba MARCADOR-RESPALDO-KONTO\n"
	if err := os.WriteFile(filepath.Join(uploads, "nota.txt"), []byte(readable), 0o600); err != nil {
		t.Fatalf("no se pudo escribir el archivo de texto de prueba: %v", err)
	}

	step(t, "Sin llave pública de age, o con una llave privada en su lugar, el respaldo no corre")
	output, err := runBackupScript(script, withoutRecipient, "backup")
	if err == nil || !strings.Contains(output, "Falta KONTO_BACKUP_AGE_RECIPIENT") ||
		!strings.Contains(output, "El respaldo no corrió.") {
		t.Fatalf("el respaldo sin llave pública no se negó con claridad (err=%v):\n%s", err, output)
	}
	withSecret := append([]string{}, withoutRecipient...)
	withSecret = append(withSecret, "KONTO_BACKUP_AGE_RECIPIENT="+owner.secret)
	output, err = runBackupScript(script, withSecret, "backup")
	if err == nil || !strings.Contains(output, "tiene una llave PRIVADA") {
		t.Fatalf("el respaldo aceptó una llave privada como destinatario (err=%v):\n%s", err, output)
	}
	if strings.Contains(output, owner.secret) {
		t.Fatalf("el mensaje de error repite la llave privada:\n%s", output)
	}
	if _, err := os.Stat(backupDir); !os.IsNotExist(err) {
		t.Fatalf("el respaldo que no corrió creó la carpeta de respaldos (err=%v)", err)
	}

	step(t, "Un respaldo que falla no borra los respaldos anteriores ni deja la marca")
	expired := filepath.Join(backupDir, "20200101T000000Z")
	if err := os.MkdirAll(expired, 0o700); err != nil {
		t.Fatalf("no se pudo crear el respaldo viejo de prueba: %v", err)
	}
	// Uno de hace 20 días: la retención por omisión es de 30 días, porque la copia fuera del VPS
	// se hace a mano y sin fecha fija, así que debe conservarse.
	recent := time.Now().UTC().AddDate(0, 0, -20).Format("20060102T150405Z")
	if err := os.MkdirAll(filepath.Join(backupDir, recent), 0o700); err != nil {
		t.Fatalf("no se pudo crear el respaldo reciente de prueba: %v", err)
	}
	previous := "20200101T000000Z," + recent
	broken := append([]string{}, environment...)
	broken = append(broken, "KONTO_OWNER_DATABASE_URL="+withPassword(t, install.database.OwnerURL, "incorrecta"))
	if output, err := runBackupScript(script, broken, "backup"); err == nil {
		t.Fatalf("el respaldo con una contraseña incorrecta no falló:\n%s", output)
	} else if !strings.Contains(output, "Los respaldos anteriores quedan intactos") {
		t.Errorf("el respaldo fallido no lo dijo con claridad:\n%s", output)
	}
	if got := backupEntries(t, backupDir); strings.Join(got, ",") != previous {
		t.Fatalf("después del fallo la carpeta de respaldos tiene %v; debían quedar solo los respaldos anteriores", got)
	}
	if _, err := os.Stat(filepath.Join(dataDir, system.BackupStatusFile)); !os.IsNotExist(err) {
		t.Fatalf("el respaldo fallido dejó la marca de respaldo correcto (err=%v)", err)
	}

	step(t, "Si no se puede crear la tubería con nombre, el respaldo se detiene sin escribir nada en claro")
	// Un disco que no admite FIFO (CIFS, sshfs, exFAT) se simula con un mkfifo que falla: sin la
	// revisión, tee escribiría el volcado en un archivo normal.
	shims := t.TempDir()
	if err := os.WriteFile(filepath.Join(shims, "mkfifo"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatalf("no se pudo escribir el mkfifo de prueba: %v", err)
	}
	noFifo := append([]string{}, environment...)
	noFifo = append(noFifo, "PATH="+shims+string(os.PathListSeparator)+os.Getenv("PATH"))
	output, err = runBackupScript(script, noFifo, "backup")
	if err == nil || !strings.Contains(output, "No se pudo crear la tubería con nombre") {
		t.Fatalf("el respaldo sin FIFO no se detuvo con claridad (err=%v):\n%s", err, output)
	}
	if got := backupEntries(t, backupDir); strings.Join(got, ",") != previous {
		t.Fatalf("después del fallo sin FIFO la carpeta de respaldos tiene %v", got)
	}
	leftovers, err := filepath.Glob(filepath.Join(backupDir, ".partial-*"))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("el respaldo sin FIFO dejó carpetas a medias: %v (err=%v)", leftovers, err)
	}

	step(t, "El respaldo correcto guarda la base y los archivos cifrados, borra el que pasó de 30 días y conserva el de hace 20")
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
	output, err = runBackupScript(script, environment, "backup")
	if err != nil {
		t.Fatalf("el respaldo falló: %v\n%s", err, output)
	}
	if !strings.Contains(output, "cifrado con age") {
		t.Errorf("el registro del respaldo no dice que va cifrado:\n%s", output)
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
	if len(entries) != 2 || entries[0] != recent || !backupStampPattern.MatchString(entries[1]) {
		t.Fatalf("la carpeta de respaldos tiene %v; se esperaban el de hace 20 días y el nuevo", entries)
	}
	if !strings.Contains(output, "Respaldos con más de 30 días borrados: 1.") {
		t.Errorf("el respaldo no dijo que borró el respaldo vencido con la retención de 30 días:\n%s", output)
	}
	latest := filepath.Join(backupDir, entries[1])
	dumpName := sourceDatabase + "-" + entries[1] + ".dump.age"
	// En el orden de os.ReadDir: por bytes, las mayúsculas primero.
	expected := []string{"MANIFEST", "SHA256SUMS", dumpName, "uploads.tar.age"}
	stored, err := os.ReadDir(latest)
	if err != nil {
		t.Fatalf("no se pudo leer la carpeta del respaldo: %v", err)
	}
	var names []string
	for _, entry := range stored {
		names = append(names, entry.Name())
	}
	if strings.Join(names, ",") != strings.Join(expected, ",") {
		t.Fatalf("el respaldo tiene %v; se esperaba exactamente %v (sin temporales ni copias sin cifrar)", names, expected)
	}
	for _, name := range expected {
		info, err := os.Stat(filepath.Join(latest, name))
		if err != nil {
			t.Fatalf("al respaldo le falta %s: %v", name, err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s tiene permisos %v: solo su dueño debe poder leerlo", name, info.Mode().Perm())
		}
	}

	step(t, "Los archivos del respaldo no tienen texto legible y el MANIFEST solo lleva metadatos")
	assertAgeEncrypted(t, filepath.Join(latest, dumpName), 2, []string{
		"PGDMP", "respaldo@example.test", "schema_migrations", "CREATE TABLE",
	})
	assertAgeEncrypted(t, filepath.Join(latest, "uploads.tar.age"), 2, []string{
		"ustar", "uploads/", "estado-1.bin", "MARCADOR-RESPALDO-KONTO",
	})
	manifest, err := os.ReadFile(filepath.Join(latest, "MANIFEST"))
	if err != nil {
		t.Fatalf("no se pudo leer el MANIFEST: %v", err)
	}
	for _, want := range []string{
		"encryption=age\n",
		"recipients=" + owner.recipient + "," + spare.recipient + "\n",
		"dump_file=" + dumpName + "\n",
		"uploads_file=uploads.tar.age\n",
		"uploads_files=3\n",
	} {
		if !bytes.Contains(manifest, []byte(want)) {
			t.Errorf("el MANIFEST no dice %q:\n%s", want, manifest)
		}
	}
	for _, pair := range []ageKeyPair{owner, spare} {
		if bytes.Contains(manifest, []byte(pair.secret)) || strings.Contains(output, pair.secret) {
			t.Fatalf("una llave privada quedó en el MANIFEST o en el registro del respaldo")
		}
	}

	step(t, "El estado del sistema lee la marca que dejó el script y sabe que va cifrado")
	database := openDatabase(t, install.database.AppURL, "konto-e2e-backup")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	status, err := system.New(system.Settings{Env: "dev", DataDir: dataDir}, database, nil).Report(ctx)
	if err != nil {
		t.Fatalf("no se pudo armar el estado del sistema: %v", err)
	}
	backup := status.Backup
	if !backup.Found || backup.Dump != dumpName || backup.DumpBytes <= 0 || backup.Stale ||
		!backup.Encrypted || backup.Problem != "" {
		t.Fatalf("el estado del sistema no reconoce el respaldo cifrado: %+v", backup)
	}

	step(t, "La prueba de restauración pide la llave privada y rechaza la equivocada sin crear nada")
	target := fmt.Sprintf("konto_t_%d_%s", time.Now().Unix(), hex.EncodeToString(randomBytes(t, 4)))
	output, err = runBackupScript(script, environment, "restore-test", "--target-db", target)
	if err == nil || !strings.Contains(output, "restore-test necesita la llave privada de age: --identity ARCHIVO") {
		t.Fatalf("la prueba de restauración corrió sin llave privada (err=%v):\n%s", err, output)
	}
	output, err = runBackupScript(script, environment,
		"restore-test", "--identity", outsider.identityFile, "--target-db", target)
	if err == nil || !strings.Contains(output, "no abre") || !strings.Contains(output, "no identity matched") {
		t.Fatalf("la prueba de restauración no rechazó con claridad la llave equivocada (err=%v):\n%s", err, output)
	}
	if strings.Contains(output, outsider.secret) {
		t.Fatalf("el mensaje de error repite la llave privada:\n%s", output)
	}
	var created int
	if err := database.Pool().QueryRow(ctx, `
		SELECT count(*)
		FROM pg_database
		WHERE datname = $1`, target).Scan(&created); err != nil || created != 0 {
		t.Fatalf("con la llave equivocada se creó la base temporal %s (count=%d, err=%v)", target, created, err)
	}

	step(t, "Con la llave privada de reserva, la prueba de restauración recupera la base y los archivos")
	output, err = runBackupScript(script, environment,
		"restore-test", "--identity", spare.identityFile, "--target-db", target)
	if err != nil {
		t.Fatalf("la prueba de restauración falló: %v\n%s", err, output)
	}
	for _, want := range []string{
		"Sumas SHA-256 correctas.",
		"La llave privada descifra el respaldo.",
		"Esquema versión ",
		"    users 1\n",
		"Archivos subidos descifrados y leídos: 3, como en el original.",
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
	output, err = runBackupScript(script, missing,
		"restore-test", "--identity", owner.identityFile, "--from", latest, "--target-db", target)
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

	step(t, "Con --no-owner restaura sin dueños ni permisos de los roles del respaldo (un respaldo del VPS en la Mac)")
	target = fmt.Sprintf("konto_t_%d_%s", time.Now().Unix(), hex.EncodeToString(randomBytes(t, 4)))
	output, err = runBackupScript(script, environment,
		"restore-test", "--identity", owner.identityFile, "--target-db", target, "--keep", "--no-owner")
	if err != nil || !strings.Contains(output, "Prueba de restauración correcta.") {
		t.Fatalf("la prueba de restauración con --no-owner falló: %v\n%s", err, output)
	}
	ctx = context.Background()
	source, err := pgx.Connect(ctx, install.database.OwnerURL)
	if err != nil {
		t.Fatalf("no se pudo abrir la base del entorno: %v", err)
	}
	defer source.Close(ctx)
	t.Cleanup(func() {
		_, _ = source.Exec(context.Background(), "DROP DATABASE IF EXISTS "+pgx.Identifier{target}.Sanitize()+" WITH (FORCE)")
	})
	restored, err := pgx.Connect(ctx, withDatabase(t, install.database.OwnerURL, target))
	if err != nil {
		t.Fatalf("no se pudo abrir la base restaurada: %v", err)
	}
	const grants = `
		SELECT
			(SELECT count(*) FROM information_schema.role_table_grants WHERE grantee = $1)
			+ (SELECT count(*) FROM information_schema.role_column_grants WHERE grantee = $1)`
	var originalGrants, restoredGrants int
	if err := source.QueryRow(ctx, grants, install.database.AppRole).Scan(&originalGrants); err != nil {
		t.Fatalf("no se pudieron contar los permisos: %v", err)
	}
	if err := restored.QueryRow(ctx, grants, install.database.AppRole).Scan(&restoredGrants); err != nil {
		t.Fatalf("no se pudieron contar los permisos: %v", err)
	}
	restored.Close(ctx)
	if originalGrants == 0 || restoredGrants != 0 {
		t.Errorf("el rol de la aplicación tiene %d permisos en la base y %d en la restaurada con --no-owner; se esperaban algunos y ninguno",
			originalGrants, restoredGrants)
	}

	step(t, "La prueba de restauración nunca usa la base del entorno ni las del propio PostgreSQL")
	output, err = runBackupScript(script, environment,
		"restore-test", "--identity", owner.identityFile, "--target-db", sourceDatabase)
	if err == nil || !strings.Contains(output, "no puede ser la base del entorno") {
		t.Fatalf("la prueba de restauración aceptó la base del entorno como destino (err=%v):\n%s", err, output)
	}
	output, err = runBackupScript(script, environment,
		"restore-test", "--identity", owner.identityFile, "--target-db", "template1")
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

// Package system arma el estado del sistema que ve el superadministrador en el panel
// (sección 16, paso 7 del prompt de la etapa 4): versión, esquema, entorno, correo,
// herramientas para leer PDF, espacio en disco y último respaldo correcto.
//
// Nada de lo que reporta es financiero ni secreto: no lleva contraseñas, la llave maestra, el
// usuario del SMTP ni el contenido de ningún correo.
package system

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/version"
)

// BackupStatusFile es el nombre de la marca que deja el script de respaldo en KONTO_DATA_DIR
// cuando termina bien (deploy/konto-backup.sh, D-052). Konto solo la lee.
const BackupStatusFile = "backup-status.json"

// backupStaleAfter es cuánto puede pasar desde el último respaldo correcto antes de avisar: el
// respaldo es diario, con margen para un retraso del temporizador.
const backupStaleAfter = 26 * time.Hour

// toolTimeout es lo más que se espera a que una herramienta diga su versión.
const toolTimeout = 5 * time.Second

// Settings es lo que el estado del sistema necesita saber de la configuración.
type Settings struct {
	// Env es el entorno: dev, test o prod.
	Env string
	// DataDir es KONTO_DATA_DIR.
	DataDir string
	// MailDelivery es config.Config.MailDelivery(): smtp, folder o none.
	MailDelivery string
	// SMTPServer es «servidor:puerto»; vacío sin SMTP. Nunca lleva el usuario ni la contraseña.
	SMTPServer string
	// Pdftotext, Pdftoppm y Tesseract son las rutas configuradas de las herramientas; vacías
	// se buscan en el PATH.
	Pdftotext string
	Pdftoppm  string
	Tesseract string
}

// Reporter arma el estado del sistema.
type Reporter struct {
	settings Settings
	database *db.DB
	clock    func() time.Time
	// runTool corre una herramienta y devuelve lo que escribió (salida y error juntos). Las
	// pruebas lo sustituyen.
	runTool func(ctx context.Context, path string, argument string) (string, error)
}

// New crea el informe con la configuración y la conexión de la aplicación. clock nil usa
// time.Now.
func New(settings Settings, database *db.DB, clock func() time.Time) *Reporter {
	if clock == nil {
		clock = time.Now
	}
	return &Reporter{settings: settings, database: database, clock: clock, runTool: runTool}
}

// MailDelivery dice cómo se entrega el correo: smtp, folder o none.
func (reporter *Reporter) MailDelivery() string {
	return reporter.settings.MailDelivery
}

// Status es el estado del sistema.
type Status struct {
	Version   string    `json:"version"`
	Env       string    `json:"env"`
	Schema    Schema    `json:"schema"`
	Mail      Mail      `json:"mail"`
	Imports   Imports   `json:"imports"`
	Tools     []Tool    `json:"tools"`
	Disk      Disk      `json:"disk"`
	Backup    Backup    `json:"backup"`
	CheckedAt time.Time `json:"checked_at"`
}

// Schema es la última migración aplicada y la que espera este binario.
type Schema struct {
	Version   int        `json:"version"`
	Name      string     `json:"name"`
	AppliedAt *time.Time `json:"applied_at"`
	Expected  int        `json:"expected"`
}

// Mail es cómo se entrega el correo y cuánto espera en la cola.
type Mail struct {
	// Delivery es smtp, folder o none.
	Delivery string `json:"delivery"`
	// Server es «servidor:puerto» del SMTP; vacío sin SMTP.
	Server  string `json:"server"`
	Pending int    `json:"pending"`
	Failed  int    `json:"failed"`
	// OldestPending es la fecha de alta del pendiente más antiguo, si hay.
	OldestPending *time.Time `json:"oldest_pending"`
}

// Tool es una herramienta externa para leer PDF (se usan desde la etapa 6).
type Tool struct {
	Name string `json:"name"`
	// Path es la ruta donde se encontró, o la configurada si no se encontró.
	Path    string `json:"path"`
	Found   bool   `json:"found"`
	Version string `json:"version"`
	// Problem explica por qué no se encontró o no respondió.
	Problem string `json:"problem"`
}

// Disk es el espacio del sistema de archivos donde está KONTO_DATA_DIR.
type Disk struct {
	Path       string `json:"path"`
	FreeBytes  uint64 `json:"free_bytes"`
	TotalBytes uint64 `json:"total_bytes"`
	Problem    string `json:"problem"`
}

// Backup es el último respaldo correcto, según la marca del script de respaldo.
type Backup struct {
	Found      bool       `json:"found"`
	FinishedAt *time.Time `json:"finished_at"`
	// Dump es el nombre del archivo de la base y DumpBytes su tamaño.
	Dump      string `json:"dump"`
	DumpBytes int64  `json:"dump_bytes"`
	// Encrypted dice que el respaldo se cifró con age (desde la versión 0.5.0 siempre); una marca
	// sin ese dato es de un script anterior, que guardaba la base sin cifrar.
	Encrypted bool `json:"encrypted"`
	// Stale dice que el último respaldo correcto tiene más de 26 horas.
	Stale   bool   `json:"stale"`
	Problem string `json:"problem"`
}

// Imports es la cola de importaciones de estados de cuenta (sección 16): cuántas hay en cola, en
// proceso y fallidas en las últimas 24 horas, y la lista de las que están en cola, en proceso o
// fallaron en los últimos 30 días. Solo el cliente, el estado, las fechas y el error: nada del
// estado de cuenta.
type Imports struct {
	Queued         int          `json:"queued"`
	Processing     int          `json:"processing"`
	FailedRecently int          `json:"failed_recently"`
	Items          []ImportItem `json:"items"`
}

// ImportItem es una importación de la cola, como la ve el superadministrador.
type ImportItem struct {
	ID         string     `json:"id"`
	ClientName string     `json:"client_name"`
	Status     string     `json:"status"`
	Attempts   int        `json:"attempts"`
	QueuedAt   time.Time  `json:"queued_at"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	Error      string     `json:"error"`
}

// readImports lee la cola de importaciones con las funciones de plataforma de la base, que solo
// devuelven datos de la cola.
func readImports(ctx context.Context, tx pgx.Tx) (Imports, error) {
	imports := Imports{Items: []ImportItem{}}
	const counts = `
		SELECT
			queued,
			processing,
			failed_recently
		FROM konto_statement_import_counts()`
	err := tx.QueryRow(ctx, counts).Scan(&imports.Queued, &imports.Processing, &imports.FailedRecently)
	if err != nil {
		return Imports{}, fmt.Errorf("sistema: no se pudo contar la cola de importaciones: %w", err)
	}
	const queue = `
		SELECT
			id,
			client_name,
			status,
			attempts,
			queued_at,
			started_at,
			finished_at,
			error
		FROM konto_statement_import_queue()`
	rows, err := tx.Query(ctx, queue)
	if err != nil {
		return Imports{}, fmt.Errorf("sistema: no se pudo leer la cola de importaciones: %w", err)
	}
	imports.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (ImportItem, error) {
		var item ImportItem
		var attempts int16
		err := row.Scan(&item.ID, &item.ClientName, &item.Status, &attempts, &item.QueuedAt, &item.StartedAt, &item.FinishedAt, &item.Error)
		item.Attempts = int(attempts)
		return item, err
	})
	if err != nil {
		return Imports{}, fmt.Errorf("sistema: no se pudo leer la cola de importaciones: %w", err)
	}
	return imports, nil
}

// Report arma el estado. Lo que no se puede averiguar (una herramienta que no está, una marca
// de respaldo que no existe) se reporta en su sección, no como error: el informe sirve
// justamente para ver qué falta. Solo falla si la base no responde.
func (reporter *Reporter) Report(ctx context.Context) (Status, error) {
	status := Status{
		Version:   version.String(),
		Env:       reporter.settings.Env,
		CheckedAt: reporter.clock().UTC(),
		Mail: Mail{
			Delivery: reporter.settings.MailDelivery,
			Server:   reporter.settings.SMTPServer,
		},
	}
	expected, err := db.LatestVersion()
	if err != nil {
		return Status{}, err
	}
	status.Schema.Expected = expected
	err = reporter.database.InPlatform(ctx, func(tx pgx.Tx) error {
		const lastMigration = `
			SELECT
				version,
				name,
				applied_at
			FROM schema_migrations
			ORDER BY version DESC
			LIMIT 1`
		var appliedAt time.Time
		err := tx.QueryRow(ctx, lastMigration).Scan(&status.Schema.Version, &status.Schema.Name, &appliedAt)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("sistema: no se pudo leer la última migración: %w", err)
		}
		if err == nil {
			status.Schema.AppliedAt = &appliedAt
		}
		const queue = `
			SELECT
				count(*) FILTER (WHERE status = 'pending'),
				count(*) FILTER (WHERE status = 'failed'),
				min(created_at) FILTER (WHERE status = 'pending')
			FROM email_outbox`
		err = tx.QueryRow(ctx, queue).Scan(&status.Mail.Pending, &status.Mail.Failed, &status.Mail.OldestPending)
		if err != nil {
			return fmt.Errorf("sistema: no se pudo contar la cola de correo: %w", err)
		}
		status.Imports, err = readImports(ctx, tx)
		return err
	})
	if err != nil {
		return Status{}, err
	}

	status.Tools = []Tool{
		reporter.tool(ctx, "pdftotext", reporter.settings.Pdftotext, "-v"),
		reporter.tool(ctx, "pdftoppm", reporter.settings.Pdftoppm, "-v"),
		reporter.tool(ctx, "tesseract", reporter.settings.Tesseract, "--version"),
	}
	status.Disk = diskUsage(reporter.settings.DataDir)
	status.Backup = reporter.backup()
	return status, nil
}

// tool busca una herramienta (en la ruta configurada o en el PATH) y le pide su versión. La
// versión es la primera línea que escribe; las de poppler la escriben en el error estándar y
// algunas terminan con un código distinto de cero, así que se toma lo que digan.
func (reporter *Reporter) tool(ctx context.Context, name string, configured string, argument string) Tool {
	result := Tool{Name: name, Path: configured}
	lookup := name
	if configured != "" {
		lookup = configured
	}
	path, err := exec.LookPath(lookup)
	if err != nil {
		if configured != "" {
			result.Problem = "No se encontró en la ruta configurada."
		} else {
			result.Problem = "No se encontró en el PATH."
		}
		return result
	}
	result.Path, result.Found = path, true
	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()
	output, runErr := reporter.runTool(ctx, path, argument)
	result.Version = firstLine(output)
	if result.Version == "" && runErr != nil {
		result.Problem = "Se encontró, pero no respondió al pedirle su versión."
	}
	return result
}

// runTool corre la herramienta con un solo argumento, sin shell, y devuelve su salida y su
// error estándar juntos.
func runTool(ctx context.Context, path string, argument string) (string, error) {
	command := exec.CommandContext(ctx, path, argument)
	command.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C"}
	output, err := command.CombinedOutput()
	return string(output), err
}

// firstLine devuelve la primera línea con texto, recortada a 120 caracteres.
func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(line) > 120 {
			line = line[:120]
		}
		return line
	}
	return ""
}

// backupStatus es la forma de la marca de respaldo (BackupStatusFile).
type backupStatus struct {
	FinishedAt time.Time `json:"finished_at"`
	Dump       string    `json:"dump"`
	DumpBytes  int64     `json:"dump_bytes"`
	// Encryption es el cifrado del respaldo: «age», o vacío en las marcas anteriores a 0.5.0.
	Encryption string `json:"encryption"`
}

// backup lee la marca del último respaldo correcto.
func (reporter *Reporter) backup() Backup {
	if reporter.settings.DataDir == "" {
		return Backup{Problem: "KONTO_DATA_DIR no está configurado."}
	}
	path := filepath.Join(reporter.settings.DataDir, BackupStatusFile)
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Backup{Problem: "Todavía no hay ningún respaldo correcto registrado."}
	}
	if err != nil {
		return Backup{Problem: "No se pudo leer la marca del último respaldo."}
	}
	var marker backupStatus
	if err := json.Unmarshal(content, &marker); err != nil || marker.FinishedAt.IsZero() {
		return Backup{Problem: "La marca del último respaldo no tiene la forma esperada."}
	}
	finished := marker.FinishedAt.UTC()
	return Backup{
		Found:      true,
		FinishedAt: &finished,
		Dump:       filepath.Base(marker.Dump),
		DumpBytes:  marker.DumpBytes,
		Encrypted:  marker.Encryption == "age",
		Stale:      reporter.clock().Sub(finished) > backupStaleAfter,
	}
}

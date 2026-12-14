// Package cli implementa los subcomandos del binario konto: api, migrate, worker,
// maintenance, admin y version.
//
// cmd/konto solo conecta este paquete con el sistema operativo. Aquí todo recibe sus
// entradas y salidas por parámetro, para poder probarlo.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/eliver-perez/konto/internal/config"
	"github.com/eliver-perez/konto/internal/version"
)

// Códigos de salida del programa.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

// usageText es la ayuda general.
const usageText = `Konto — control claro de tu dinero.

Uso:
  konto [--env-file ARCHIVO]... <subcomando> [opciones]

Subcomandos:
  api           servidor HTTP con la API y el frontend
  migrate       aplica las migraciones que falten en la base
  worker        procesa la cola de correo
  maintenance   limpieza diaria (sesiones, enlaces y registros vencidos)
  admin         tareas de administración por consola (konto admin help)
  version       muestra la versión

Configuración:
  Se lee de variables de entorno (KONTO_*) y de los archivos indicados con --env-file, que
  se puede repetir. Las variables de entorno ganan a los archivos.

  En desarrollo, si no se indica --env-file ni está definida KONTO_ENV, se leen solos
  .local/config.env y .local/owner.env de la carpeta actual (los genera scripts/dev-db.sh).

  Cada variable está documentada en deploy/config.env.example y deploy/owner.env.example.
`

// Environment es lo que el programa recibe del sistema operativo.
type Environment struct {
	// Args son los argumentos, sin el nombre del programa.
	Args []string
	// Stdout y Stderr son las salidas.
	Stdout io.Writer
	Stderr io.Writer
	// LookupEnv busca una variable de entorno (os.LookupEnv).
	LookupEnv func(string) (string, bool)
	// WorkDir es la carpeta de trabajo: ahí se busca .local/config.env en desarrollo.
	WorkDir string
	// Operator es el usuario del sistema que corre el comando, para la bitácora.
	Operator string
}

// runner reúne el entorno y las opciones generales ya interpretadas.
type runner struct {
	env      Environment
	envFiles []string
}

// Run ejecuta el subcomando indicado en los argumentos y devuelve el código de salida.
func Run(ctx context.Context, env Environment) int {
	run := &runner{env: env}

	arguments, err := run.parseGlobalOptions(env.Args)
	if err != nil {
		fmt.Fprintf(env.Stderr, "ERROR: %v\n\n%s", err, usageText)
		return exitUsage
	}
	if len(arguments) == 0 {
		fmt.Fprint(env.Stderr, usageText)
		return exitUsage
	}

	name, rest := arguments[0], arguments[1:]
	var command func(context.Context, []string) error
	switch name {
	case "api":
		command = run.commandAPI
	case "migrate":
		command = run.commandMigrate
	case "worker":
		command = run.commandWorker
	case "maintenance":
		command = run.commandMaintenance
	case "admin":
		command = run.commandAdmin
	case "version":
		fmt.Fprintf(env.Stdout, "konto %s\n", version.String())
		return exitOK
	case "help", "-h", "--help":
		fmt.Fprint(env.Stdout, usageText)
		return exitOK
	default:
		fmt.Fprintf(env.Stderr, "ERROR: subcomando desconocido: %q\n\n%s", name, usageText)
		return exitUsage
	}

	if err := command(ctx, rest); err != nil {
		var usage usageError
		if errors.As(err, &usage) {
			fmt.Fprintf(env.Stderr, "ERROR: %v\n", err)
			return exitUsage
		}
		fmt.Fprintf(env.Stderr, "ERROR: %v\n", err)
		return exitError
	}
	return exitOK
}

// usageError marca un error de uso (argumentos equivocados): el programa sale con código 2.
type usageError struct {
	message string
}

// Error devuelve el mensaje del error de uso.
func (err usageError) Error() string {
	return err.message
}

// usagef crea un error de uso con formato.
func usagef(format string, arguments ...any) error {
	return usageError{message: fmt.Sprintf(format, arguments...)}
}

// parseGlobalOptions separa las opciones generales (--env-file), que van antes del
// subcomando, y devuelve el resto de los argumentos.
func (run *runner) parseGlobalOptions(arguments []string) ([]string, error) {
	for len(arguments) > 0 {
		argument := arguments[0]
		switch {
		case argument == "--env-file":
			if len(arguments) < 2 {
				return nil, errors.New("--env-file necesita la ruta de un archivo")
			}
			run.envFiles = append(run.envFiles, arguments[1])
			arguments = arguments[2:]
		case strings.HasPrefix(argument, "--env-file="):
			path := strings.TrimPrefix(argument, "--env-file=")
			if path == "" {
				return nil, errors.New("--env-file necesita la ruta de un archivo")
			}
			run.envFiles = append(run.envFiles, path)
			arguments = arguments[1:]
		default:
			return arguments, nil
		}
	}
	return arguments, nil
}

// loadConfig lee y valida la configuración. withOwner indica si el subcomando usa la
// conexión del rol dueño: solo entonces se lee .local/owner.env en desarrollo, para que la
// API y el worker nunca tengan esa conexión a la mano.
func (run *runner) loadConfig(withOwner bool) (*config.Config, error) {
	files := run.envFiles
	automatic := false
	// unconfigured: no hay archivos indicados, ni KONTO_ENV en el entorno, ni .local/config.env.
	unconfigured := false
	if len(files) == 0 {
		if _, defined := run.env.LookupEnv("KONTO_ENV"); !defined {
			files = run.developmentFiles(withOwner)
			automatic = len(files) > 0
			unconfigured = !automatic
		}
	}

	getenv, err := config.Lookup(run.env.LookupEnv, files)
	if err != nil {
		return nil, err
	}
	loaded, err := config.Load(getenv)
	if err != nil {
		if unconfigured {
			return nil, fmt.Errorf("configuración: %w (no se indicó --env-file ni existe .local/config.env: en la Mac corre primero scripts/dev-db.sh start)", err)
		}
		return nil, fmt.Errorf("configuración: %w", err)
	}
	// La lectura automática de .local/ es una comodidad de la Mac. Fuera de desarrollo los
	// archivos se indican siempre de forma explícita.
	if automatic && !loaded.IsDev() {
		return nil, errors.New("configuración: .local/config.env solo se lee solo con KONTO_ENV=dev; en test y prod indica los archivos con --env-file")
	}
	return loaded, nil
}

// developmentFiles devuelve los archivos .env de desarrollo que existan en la carpeta de
// trabajo: .local/config.env y, si el subcomando usa el rol dueño, .local/owner.env.
func (run *runner) developmentFiles(withOwner bool) []string {
	var files []string
	configFile := filepath.Join(run.env.WorkDir, ".local", "config.env")
	if !fileExists(configFile) {
		return nil
	}
	files = append(files, configFile)
	ownerFile := filepath.Join(run.env.WorkDir, ".local", "owner.env")
	if withOwner && fileExists(ownerFile) {
		files = append(files, ownerFile)
	}
	return files
}

// fileExists dice si la ruta existe y es un archivo normal.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// newLogger crea el registro de eventos de los servicios (api y worker): texto legible en
// desarrollo y JSON en test y prod, siempre a la salida de errores, que systemd guarda en el
// journal.
func (run *runner) newLogger(loaded *config.Config) *slog.Logger {
	if loaded.IsDev() {
		return slog.New(slog.NewTextHandler(run.env.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	return slog.New(slog.NewJSONHandler(run.env.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
}

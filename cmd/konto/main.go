// Command konto es el binario único de Konto: sirve la API con el frontend incrustado, aplica
// las migraciones, procesa la cola de correo y ofrece las tareas de administración por consola.
//
// Subcomandos: api, migrate, worker, maintenance, admin y version. La lógica está en
// internal/cli; aquí solo se conecta con el sistema operativo.
package main

import (
	"context"
	"os"
	"os/signal"
	"os/user"
	"syscall"

	"github.com/eliver-perez/konto/internal/cli"
)

// main conecta el programa con el sistema operativo (argumentos, salidas, variables de
// entorno y señales) y sale con el código que devuelve internal/cli.
func main() {
	// SIGINT (Ctrl+C) y SIGTERM (systemd) detienen los servicios de forma ordenada.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)

	workDir, err := os.Getwd()
	if err != nil {
		workDir = "."
	}
	code := cli.Run(ctx, cli.Environment{
		Args:      os.Args[1:],
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
		LookupEnv: os.LookupEnv,
		WorkDir:   workDir,
		Operator:  operator(),
	})
	stop()
	os.Exit(code)
}

// operator devuelve el usuario del sistema que ejecuta el comando, para la bitácora de las
// tareas de administración. Si el comando se corrió con sudo, es quien llamó a sudo.
func operator() string {
	if name := os.Getenv("SUDO_USER"); name != "" {
		return name
	}
	if current, err := user.Current(); err == nil && current.Username != "" {
		return current.Username
	}
	return os.Getenv("USER")
}

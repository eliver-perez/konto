package cli

import (
	"context"
	"flag"
	"fmt"

	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/version"
)

// commandWorker implementa «konto worker»: entrega los correos de la cola hasta que recibe
// SIGINT o SIGTERM. Usa la conexión del rol de la aplicación y la llave maestra, con la que
// descifra cada correo en el momento de enviarlo.
func (run *runner) commandWorker(ctx context.Context, arguments []string) error {
	flags := flag.NewFlagSet("worker", flag.ContinueOnError)
	flags.SetOutput(run.env.Stderr)
	flags.Usage = func() {
		fmt.Fprint(run.env.Stderr, "Uso: konto worker\n\nEntrega los correos de la cola. Corre hasta recibir SIGINT o SIGTERM.\n")
	}
	if err := flags.Parse(arguments); err != nil {
		return usagef("opciones inválidas para worker")
	}
	if flags.NArg() > 0 {
		return usagef("worker no recibe argumentos")
	}

	loaded, err := run.loadConfig(false)
	if err != nil {
		return err
	}
	if err := loaded.RequireWorker(); err != nil {
		return fmt.Errorf("configuración: %w", err)
	}
	sender, delivery, err := newMailSender(loaded)
	if err != nil {
		return fmt.Errorf("configuración: %w", err)
	}
	queue, err := notify.NewQueue(loaded.DataKey)
	if err != nil {
		return fmt.Errorf("configuración: %w", err)
	}
	database, err := openAppDatabase(ctx, loaded, "konto-worker")
	if err != nil {
		return err
	}
	defer database.Close()

	logger := run.newLogger(loaded)
	logger.Info("worker de correo iniciado", "version", version.String(), "entorno", loaded.Env, "entrega", delivery)
	err = notify.NewWorker(database, queue, sender, logger).Run(ctx)
	logger.Info("worker de correo detenido")
	return err
}

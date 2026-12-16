package cli

import (
	"context"
	"flag"
	"fmt"
	"sync"

	"github.com/eliver-perez/konto/internal/alerts"
	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/spaces"
	"github.com/eliver-perez/konto/internal/version"
)

// commandWorker implementa «konto worker»: entrega los correos de la cola y revisa cada hora
// los avisos de límite de pago de tarjeta (etapa 5), hasta que recibe SIGINT o SIGTERM. Usa la
// conexión del rol de la aplicación y la llave maestra, con la que cifra los avisos al encolarlos
// y descifra cada correo en el momento de enviarlo.
//
// Sin servidor de correo (KONTO_SMTP_HOST vacío, y fuera de desarrollo sin KONTO_MAIL_DIR) el
// worker arranca igual, comprueba la base, lo dice una vez en el registro y no entrega la cola:
// los correos quedan pendientes, sin gastar reintentos, hasta que se configure el servidor y se
// reinicie el worker (D-048). Los avisos de pago sí se siguen revisando y encolando: así salen en
// cuanto haya servidor, mientras sigan vigentes.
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

	// Los avisos de pago corren aparte de la entrega, cada uno a su ritmo.
	ledgerService := ledger.NewService(spaces.NewService(database, nil), nil)
	job := alerts.NewJob(database, ledgerService, queue, loaded.PublicURL, logger)
	var background sync.WaitGroup
	background.Add(1)
	go func() {
		defer background.Done()
		job.Run(ctx)
	}()
	defer background.Wait()

	if sender == nil {
		logger.Warn("no hay servidor de correo configurado: los correos quedan pendientes en la cola " +
			"hasta que se definan las variables KONTO_SMTP_* y se reinicie el worker")
		<-ctx.Done()
		logger.Info("worker de correo detenido")
		return nil
	}
	err = notify.NewWorker(database, queue, sender, logger).Run(ctx)
	logger.Info("worker de correo detenido")
	return err
}

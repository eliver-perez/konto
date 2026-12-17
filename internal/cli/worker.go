package cli

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"sync"

	"github.com/eliver-perez/konto/internal/alerts"
	"github.com/eliver-perez/konto/internal/config"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/extract"
	"github.com/eliver-perez/konto/internal/files"
	"github.com/eliver-perez/konto/internal/importer"
	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/spaces"
	"github.com/eliver-perez/konto/internal/version"
)

// commandWorker implementa «konto worker»: entrega los correos de la cola, revisa cada hora
// los avisos de límite de pago de tarjeta (etapa 5) y procesa la cola de importaciones de estados
// de cuenta (etapa 6, dos a la vez), hasta que recibe SIGINT o SIGTERM. Usa la conexión del rol de
// la aplicación y la llave maestra, con la que cifra los avisos al encolarlos, descifra cada
// correo en el momento de enviarlo y descifra los PDF subidos.
//
// Si faltan los programas para leer PDF (Poppler y Tesseract), el worker arranca igual, lo dice
// en el registro y no procesa importaciones: se quedan en cola hasta que se instalen y se
// reinicie el worker. El estado del sistema del panel dice qué programa falta.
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

	// Los avisos de pago, el análisis (recurrentes, topes y resumen semanal) y las importaciones
	// corren aparte de la entrega, cada uno a su ritmo.
	ledgerService := ledger.NewService(spaces.NewService(database, nil), nil)
	job := alerts.NewJob(database, ledgerService, queue, loaded.PublicURL, logger)
	analysis := alerts.NewAnalysisJob(database, ledgerService, queue, loaded.PublicURL, logger)
	var background sync.WaitGroup
	background.Add(2)
	go func() {
		defer background.Done()
		job.Run(ctx)
	}()
	go func() {
		defer background.Done()
		analysis.Run(ctx)
	}()
	defer background.Wait()
	imports, err := newImportJob(loaded, database, ledgerService, queue, logger)
	switch {
	case err != nil:
		logger.Error("no se procesarán importaciones de estados de cuenta: quedan en cola", "error", err)
	default:
		background.Add(1)
		go func() {
			defer background.Done()
			imports.Run(ctx)
		}()
	}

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

// newImportJob arma la cola de importaciones: el almacén de archivos cifrados y el extractor de
// texto, con las rutas configuradas de los programas.
func newImportJob(loaded *config.Config, database *db.DB, ledgerService *ledger.Service, queue *notify.Queue, logger *slog.Logger) (*importer.Job, error) {
	store, err := files.NewStore(loaded.DataDir, loaded.DataKey)
	if err != nil {
		return nil, err
	}
	extractor, err := extract.New(extract.Options{
		Pdftotext: loaded.Pdftotext,
		Pdftoppm:  loaded.Pdftoppm,
		Tesseract: loaded.Tesseract,
	})
	if err != nil {
		return nil, err
	}
	return importer.New(importer.Options{
		Database:  database,
		Ledger:    ledgerService,
		Store:     store,
		Extractor: extractor,
		DataKey:   loaded.DataKey,
		Queue:     queue,
		PublicURL: loaded.PublicURL,
		Logger:    logger,
	})
}

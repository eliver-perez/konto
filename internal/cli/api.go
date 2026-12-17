package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/config"
	"github.com/eliver-perez/konto/internal/extract"
	"github.com/eliver-perez/konto/internal/files"
	"github.com/eliver-perez/konto/internal/httpapi"
	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/profiles"
	"github.com/eliver-perez/konto/internal/spaces"
	"github.com/eliver-perez/konto/internal/system"
	"github.com/eliver-perez/konto/internal/version"
	"github.com/eliver-perez/konto/internal/webui"
	"github.com/eliver-perez/konto/web"
)

// Tiempos límite del servidor HTTP. Evitan que una conexión lenta o abandonada ocupe
// recursos para siempre.
const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second
	writeTimeout      = 60 * time.Second
	idleTimeout       = 120 * time.Second
	// shutdownTimeout es lo que se espera, al detener el servidor, a que terminen las
	// peticiones en curso.
	shutdownTimeout = 15 * time.Second
	// maxHeaderBytes es el tamaño máximo de los encabezados de una petición.
	maxHeaderBytes = 64 * 1024
)

// commandAPI implementa «konto api»: el servidor HTTP que atiende la API y el frontend
// incrustado. Corre hasta recibir SIGINT o SIGTERM y entonces termina las peticiones en
// curso antes de salir. Usa la conexión del rol de la aplicación.
func (run *runner) commandAPI(ctx context.Context, arguments []string) error {
	flags := flag.NewFlagSet("api", flag.ContinueOnError)
	flags.SetOutput(run.env.Stderr)
	flags.Usage = func() {
		fmt.Fprint(run.env.Stderr, "Uso: konto api\n\nSirve la API y el frontend. Corre hasta recibir SIGINT o SIGTERM.\n")
	}
	if err := flags.Parse(arguments); err != nil {
		return usagef("opciones inválidas para api")
	}
	if flags.NArg() > 0 {
		return usagef("api no recibe argumentos")
	}

	loaded, err := run.loadConfig(false)
	if err != nil {
		return err
	}
	if err := loaded.RequireAPI(); err != nil {
		return fmt.Errorf("configuración: %w", err)
	}
	database, err := openAppDatabase(ctx, loaded, "konto-api")
	if err != nil {
		return err
	}
	defer database.Close()

	mail, err := notify.NewQueue(loaded.DataKey)
	if err != nil {
		return err
	}
	access, err := auth.NewService(auth.Options{
		Database:  database,
		DataKey:   loaded.DataKey,
		Mail:      mail,
		PublicURL: loaded.PublicURL,
		Issuer:    totpIssuer(loaded),
	})
	if err != nil {
		return err
	}
	dist, _ := web.Dist()
	static, err := webui.New(dist)
	if err != nil {
		return err
	}
	logger := run.newLogger(loaded)
	spacesService := spaces.NewService(database, nil)
	platformService := platform.NewService(database, access, mail, nil)
	if loaded.MailDelivery() == config.DeliveryNone {
		// Sin servidor de correo, el panel entrega a mano los enlaces de invitación (D-049).
		platformService.WithoutMailServer()
	}
	store, err := files.NewStore(loaded.DataDir, loaded.DataKey)
	if err != nil {
		return fmt.Errorf("archivos: %w", err)
	}
	handler, err := httpapi.New(httpapi.Options{
		Access:   access,
		Platform: platformService,
		Spaces:   spacesService,
		Ledger:   ledger.NewService(spacesService, nil),
		Files:    store,
		Profiles: profiles.NewService(profiles.Options{
			Database: database,
			Extract: extract.Options{
				Pdftotext: loaded.Pdftotext,
				Pdftoppm:  loaded.Pdftoppm,
				Tesseract: loaded.Tesseract,
			},
		}),
		System:         system.New(systemSettings(loaded), database, nil),
		Database:       database,
		Logger:         logger,
		PublicURL:      loaded.PublicURL,
		Development:    loaded.IsDev(),
		TrustedProxies: loaded.TrustedProxies,
		Static:         static,
	})
	if err != nil {
		return err
	}

	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	listener, err := net.Listen("tcp", loaded.Listen)
	if err != nil {
		return fmt.Errorf("no se pudo abrir la dirección %s: %w", loaded.Listen, err)
	}
	logger.Info("API iniciada",
		"version", version.String(),
		"entorno", loaded.Env,
		"direccion", listener.Addr().String(),
		"url", loaded.PublicURL,
		"frontend_compilado", static.Compiled(),
	)
	if loaded.MailDelivery() == config.DeliveryNone {
		logger.Warn("no hay servidor de correo configurado: los correos esperan en la cola y el panel muestra " +
			"el enlace al reenviar una invitación")
	}
	if loaded.ProxyWithoutTrust() {
		logger.Warn("la API escucha en una dirección local y KONTO_TRUSTED_PROXIES está vacío: detrás de Nginx " +
			"todos los usuarios se verían con la dirección del proxy y compartirían el límite de intentos por IP; " +
			"define KONTO_TRUSTED_PROXIES=127.0.0.1")
	}
	if !static.Compiled() {
		logger.Warn("el binario no trae el frontend: se muestra la página de frontend no compilado (scripts/build.sh lo compila)")
	}

	failed := make(chan error, 1)
	go func() {
		failed <- server.Serve(listener)
	}()
	select {
	case err := <-failed:
		// Serve solo regresa por un error: nadie pidió detener el servidor.
		return fmt.Errorf("el servidor HTTP se detuvo: %w", err)
	case <-ctx.Done():
	}

	// El contexto del programa ya está cancelado: el cierre ordenado usa uno propio.
	shutdownContext, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownContext); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("el servidor HTTP no terminó a tiempo las peticiones en curso: %w", err)
	}
	logger.Info("API detenida")
	return nil
}

// systemSettings toma de la configuración lo que necesita el estado del sistema del panel. No
// pasa contraseñas ni la llave maestra: del SMTP, solo el servidor y el puerto.
func systemSettings(loaded *config.Config) system.Settings {
	settings := system.Settings{
		Env:          loaded.Env,
		DataDir:      loaded.DataDir,
		MailDelivery: loaded.MailDelivery(),
		Pdftotext:    loaded.Pdftotext,
		Pdftoppm:     loaded.Pdftoppm,
		Tesseract:    loaded.Tesseract,
	}
	if loaded.SMTP.Host != "" {
		settings.SMTPServer = fmt.Sprintf("%s:%d", loaded.SMTP.Host, loaded.SMTP.Port)
	}
	return settings
}

// totpIssuer devuelve el nombre con el que Konto aparece en las apps autenticadoras. Fuera
// de producción lleva el entorno, para no confundir las cuentas de prueba con la real.
func totpIssuer(loaded *config.Config) string {
	if loaded.Env == config.EnvProd {
		return "Konto"
	}
	return "Konto (" + loaded.Env + ")"
}

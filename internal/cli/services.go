package cli

import (
	"context"
	"fmt"

	"github.com/eliver-perez/konto/internal/config"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/notify"
)

// openAppDatabase abre la conexión del rol de la aplicación para un servicio (api o worker)
// y comprueba, antes de atender nada, que el rol está sujeto a la seguridad por fila y que el
// esquema es el que este binario espera. Si algo no cuadra, el servicio no arranca.
func openAppDatabase(ctx context.Context, loaded *config.Config, applicationName string) (*db.DB, error) {
	database, err := db.Open(ctx, loaded.DatabaseURL, applicationName)
	if err != nil {
		return nil, fmt.Errorf("base de datos: %w", err)
	}
	if err := database.CheckAppRole(ctx); err != nil {
		database.Close()
		return nil, fmt.Errorf("base de datos: %w", err)
	}
	if err := database.CheckSchemaVersion(ctx); err != nil {
		database.Close()
		return nil, fmt.Errorf("base de datos: %w", err)
	}
	return database, nil
}

// openOwnerDatabase abre la conexión del rol dueño para una tarea por consola y comprueba
// que el esquema está al día.
func openOwnerDatabase(ctx context.Context, loaded *config.Config, applicationName string) (*db.DB, error) {
	database, err := db.Open(ctx, loaded.OwnerDatabaseURL, applicationName)
	if err != nil {
		return nil, fmt.Errorf("base de datos: %w", err)
	}
	if err := database.CheckSchemaVersion(ctx); err != nil {
		database.Close()
		return nil, fmt.Errorf("base de datos: %w", err)
	}
	return database, nil
}

// newMailSender elige cómo se entrega el correo: por SMTP si hay servidor configurado y, si
// no, en la carpeta de desarrollo (KONTO_MAIL_DIR). Devuelve también una descripción para el
// registro de arranque. Sin ninguna de las dos, el Sender es nil: no hay a dónde entregar.
func newMailSender(loaded *config.Config) (notify.Sender, string, error) {
	switch loaded.MailDelivery() {
	case config.DeliverySMTP:
		sender, err := notify.NewSMTPSender(loaded.SMTP)
		if err != nil {
			return nil, "", err
		}
		return sender, fmt.Sprintf("SMTP %s:%d", loaded.SMTP.Host, loaded.SMTP.Port), nil
	case config.DeliveryFolder:
		return notify.NewFileSender(loaded.MailDir), "carpeta " + loaded.MailDir, nil
	default:
		return nil, "sin servidor de correo", nil
	}
}

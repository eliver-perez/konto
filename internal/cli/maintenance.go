package cli

import (
	"context"
	"flag"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/files"
	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/platform"
)

// commandMaintenance implementa «konto maintenance»: la limpieza diaria de lo que ya venció
// (sesiones, enlaces, dispositivos recordados, intentos de acceso, correos ya entregados y
// envíos de invitación que ya no cuentan para el tope diario del cliente), el borrado de los
// archivos subidos que pasaron su delete_after (D-067), el de los archivos huérfanos de más de
// 24 horas (sin registro, de una subida que se cayó; etapa 8) y el vencimiento de los correos que
// pasaron su vigencia sin enviarse (D-048), que así no se quedan pendientes mientras no hay
// servidor de correo. Usa la conexión del rol dueño, porque
// el rol de la aplicación no puede borrar en esas tablas. La bitácora no se toca nunca.
func (run *runner) commandMaintenance(ctx context.Context, arguments []string) error {
	flags := flag.NewFlagSet("maintenance", flag.ContinueOnError)
	flags.SetOutput(run.env.Stderr)
	flags.Usage = func() {
		fmt.Fprint(run.env.Stderr, "Uso: konto maintenance\n\nBorra sesiones, enlaces, intentos de acceso, envíos de invitación, correos y archivos subidos que ya vencieron, borra los archivos sin registro de más de 24 horas y da por fallidos los correos pendientes que pasaron su vigencia. Está pensado para correr una vez al día.\n")
	}
	if err := flags.Parse(arguments); err != nil {
		return usagef("opciones inválidas para maintenance")
	}
	if flags.NArg() > 0 {
		return usagef("maintenance no recibe argumentos")
	}

	loaded, err := run.loadConfig(true)
	if err != nil {
		return err
	}
	if err := loaded.RequireOwner(); err != nil {
		return fmt.Errorf("configuración: %w", err)
	}
	database, err := openOwnerDatabase(ctx, loaded, "konto-maintenance")
	if err != nil {
		return err
	}
	defer database.Close()

	// Los archivos vencidos se borran del disco si hay carpeta de datos (en el VPS siempre la hay;
	// la unidad de systemd le da permiso de escribir solo en uploads).
	var cleaner *files.Store
	if loaded.DataDir != "" {
		cleaner, err = files.NewCleaner(loaded.DataDir)
		if err != nil {
			return fmt.Errorf("configuración: %w", err)
		}
	}
	now := time.Now()
	var access auth.PurgeResult
	var mails, expired, invitationSends, removedFiles int64
	var orphans files.OrphanResult
	err = database.InPlatform(ctx, func(tx pgx.Tx) error {
		var err error
		access, err = auth.Purge(ctx, tx, now)
		if err != nil {
			return err
		}
		invitationSends, err = platform.PurgeInvitationSends(ctx, tx, now)
		if err != nil {
			return err
		}
		expired, err = notify.Expire(ctx, tx)
		if err != nil {
			return err
		}
		mails, err = notify.Purge(ctx, tx, now)
		if err != nil || cleaner == nil {
			return err
		}
		removedFiles, err = files.PurgeExpired(ctx, tx, cleaner, now)
		if err != nil {
			return err
		}
		orphans, err = files.PurgeOrphans(ctx, tx, cleaner, now)
		return err
	})
	if err != nil {
		return err
	}

	fmt.Fprintln(run.env.Stdout, "Mantenimiento terminado. Registros borrados:")
	fmt.Fprintf(run.env.Stdout, "  sesiones cerradas o vencidas:      %d\n", access.Sessions)
	fmt.Fprintf(run.env.Stdout, "  enlaces usados o vencidos:         %d\n", access.Tokens)
	fmt.Fprintf(run.env.Stdout, "  dispositivos recordados vencidos:  %d\n", access.TrustedDevices)
	fmt.Fprintf(run.env.Stdout, "  navegadores sin uso:               %d\n", access.KnownDevices)
	fmt.Fprintf(run.env.Stdout, "  intentos de acceso antiguos:       %d\n", access.LoginAttempts)
	fmt.Fprintf(run.env.Stdout, "  envíos de invitación antiguos:     %d\n", invitationSends)
	fmt.Fprintf(run.env.Stdout, "  correos ya entregados o fallidos:  %d\n", mails)
	if cleaner != nil {
		fmt.Fprintf(run.env.Stdout, "  archivos subidos vencidos:         %d\n", removedFiles)
		fmt.Fprintf(run.env.Stdout, "  archivos sin registro (huérfanos): %d\n", orphans.Removed)
		fmt.Fprintf(run.env.Stdout, "  temporales de escrituras truncas:  %d\n", orphans.Temporaries)
	} else {
		fmt.Fprintln(run.env.Stdout, "  archivos subidos: sin KONTO_DATA_DIR, no se revisaron")
	}
	fmt.Fprintf(run.env.Stdout, "Correos pendientes que vencieron sin enviarse (quedan como fallidos): %d\n", expired)
	return nil
}

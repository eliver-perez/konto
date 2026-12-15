package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/platform"
)

// adminUsageText es la ayuda de «konto admin».
const adminUsageText = `Uso:
  konto admin create-superadmin --email CORREO --name "NOMBRE"
      Da de alta un superadministrador e imprime su enlace de invitación, de un solo uso,
      para que defina su contraseña. Si ya existe y no ha aceptado la invitación, imprime
      un enlace nuevo.

  konto admin reset-2fa --email CORREO
      Quita la verificación en dos pasos de un usuario que perdió su teléfono y sus códigos
      de recuperación. Cierra sus sesiones y le avisa por correo.

Estas tareas usan la conexión del rol dueño (KONTO_OWNER_DATABASE_URL) y quedan en la bitácora.
`

// commandAdmin implementa «konto admin»: reparte entre sus tareas.
func (run *runner) commandAdmin(ctx context.Context, arguments []string) error {
	if len(arguments) == 0 {
		fmt.Fprint(run.env.Stderr, adminUsageText)
		return usagef("falta la tarea de admin")
	}
	switch arguments[0] {
	case "create-superadmin":
		return run.adminCreateSuperadmin(ctx, arguments[1:])
	case "reset-2fa":
		return run.adminResetTwoFactor(ctx, arguments[1:])
	case "help", "-h", "--help":
		fmt.Fprint(run.env.Stdout, adminUsageText)
		return nil
	default:
		fmt.Fprint(run.env.Stderr, adminUsageText)
		return usagef("tarea de admin desconocida: %q", arguments[0])
	}
}

// adminCreateSuperadmin implementa «konto admin create-superadmin».
func (run *runner) adminCreateSuperadmin(ctx context.Context, arguments []string) error {
	flags := flag.NewFlagSet("admin create-superadmin", flag.ContinueOnError)
	flags.SetOutput(run.env.Stderr)
	flags.Usage = func() { fmt.Fprint(run.env.Stderr, adminUsageText) }
	email := flags.String("email", "", "correo del superadministrador")
	name := flags.String("name", "", "nombre del superadministrador")
	if err := flags.Parse(arguments); err != nil {
		return usagef("opciones inválidas para admin create-superadmin")
	}
	if flags.NArg() > 0 || *email == "" || *name == "" {
		return usagef("uso: konto admin create-superadmin --email CORREO --name \"NOMBRE\"")
	}

	loaded, err := run.loadConfig(true)
	if err != nil {
		return err
	}
	if err := loaded.RequireOwner(); err != nil {
		return fmt.Errorf("configuración: %w", err)
	}
	if err := loaded.RequirePublicURL(); err != nil {
		return fmt.Errorf("configuración: %w (hace falta para armar el enlace de invitación)", err)
	}
	database, err := openOwnerDatabase(ctx, loaded, "konto-admin")
	if err != nil {
		return err
	}
	defer database.Close()

	var result platform.SuperadminResult
	err = database.InPlatform(ctx, func(tx pgx.Tx) error {
		var err error
		result, err = platform.CreateSuperadmin(ctx, tx, platform.SuperadminInput{
			Email:     *email,
			Name:      *name,
			Operator:  run.env.Operator,
			PublicURL: loaded.PublicURL,
			Now:       time.Now(),
		})
		return err
	})
	if err != nil {
		return consoleError(err)
	}

	if result.Reissued {
		fmt.Fprintf(run.env.Stdout, "El superadministrador %s <%s> ya existía y no ha definido su contraseña.\n", result.Name, result.Email)
		fmt.Fprintln(run.env.Stdout, "Se generó un enlace nuevo; el anterior ya no sirve.")
	} else {
		fmt.Fprintf(run.env.Stdout, "Superadministrador creado: %s <%s>\n", result.Name, result.Email)
	}
	fmt.Fprintln(run.env.Stdout)
	fmt.Fprintln(run.env.Stdout, "Enlace de invitación (un solo uso):")
	fmt.Fprintf(run.env.Stdout, "  %s\n", result.Link)
	fmt.Fprintln(run.env.Stdout)
	fmt.Fprintf(run.env.Stdout, "Vence el %s.\n", result.Expires.Local().Format("2006-01-02 a las 15:04 (MST)"))
	fmt.Fprintln(run.env.Stdout, "Ábrelo en el navegador para definir la contraseña. Después activa la verificación en")
	fmt.Fprintln(run.env.Stdout, "dos pasos desde «Mi cuenta»: sin ella no se puede usar el panel /admin.")
	return nil
}

// adminResetTwoFactor implementa «konto admin reset-2fa».
func (run *runner) adminResetTwoFactor(ctx context.Context, arguments []string) error {
	flags := flag.NewFlagSet("admin reset-2fa", flag.ContinueOnError)
	flags.SetOutput(run.env.Stderr)
	flags.Usage = func() { fmt.Fprint(run.env.Stderr, adminUsageText) }
	email := flags.String("email", "", "correo del usuario")
	if err := flags.Parse(arguments); err != nil {
		return usagef("opciones inválidas para admin reset-2fa")
	}
	if flags.NArg() > 0 || *email == "" {
		return usagef("uso: konto admin reset-2fa --email CORREO")
	}

	loaded, err := run.loadConfig(true)
	if err != nil {
		return err
	}
	if err := loaded.RequireOwner(); err != nil {
		return fmt.Errorf("configuración: %w", err)
	}
	if err := loaded.RequireDataKey(); err != nil {
		return fmt.Errorf("configuración: %w (el aviso al usuario se guarda cifrado en la cola de correo)", err)
	}
	mail, err := notify.NewQueue(loaded.DataKey)
	if err != nil {
		return fmt.Errorf("configuración: %w", err)
	}
	database, err := openOwnerDatabase(ctx, loaded, "konto-admin")
	if err != nil {
		return err
	}
	defer database.Close()

	var user platform.User
	err = database.InPlatform(ctx, func(tx pgx.Tx) error {
		var err error
		user, err = platform.ResetTwoFactorByEmail(ctx, tx, mail, *email, run.env.Operator, time.Now())
		return err
	})
	if errors.Is(err, platform.ErrNotFound) {
		return errors.New("no hay ningún usuario con ese correo")
	}
	if err != nil {
		return consoleError(err)
	}

	fmt.Fprintf(run.env.Stdout, "Se quitó la verificación en dos pasos de %s <%s>.\n", user.Name, user.Email)
	fmt.Fprintln(run.env.Stdout, "Se cerraron sus sesiones y se le avisó por correo. En su siguiente inicio de sesión")
	fmt.Fprintln(run.env.Stdout, "solo se le pedirá la contraseña; conviene que la active de nuevo desde «Mi cuenta».")
	return nil
}

// consoleError adapta a la consola los errores de plataforma cuyos mensajes están pensados
// para una pantalla: los devuelve tal cual, sin envolver.
func consoleError(err error) error {
	var validation *platform.ValidationError
	var conflict *platform.ConflictError
	switch {
	case errors.As(err, &validation):
		return errors.New(validation.Error())
	case errors.As(err, &conflict):
		return errors.New(conflict.Message)
	default:
		return err
	}
}

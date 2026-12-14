package cli

import (
	"context"
	"flag"
	"fmt"

	"github.com/eliver-perez/konto/internal/db"
)

// commandMigrate implementa «konto migrate»: aplica, con el rol dueño, las migraciones que
// falten. El rol que recibe los permisos es el usuario de KONTO_DATABASE_URL.
func (run *runner) commandMigrate(ctx context.Context, arguments []string) error {
	flags := flag.NewFlagSet("migrate", flag.ContinueOnError)
	flags.SetOutput(run.env.Stderr)
	flags.Usage = func() {
		fmt.Fprint(run.env.Stderr, "Uso: konto migrate\n\nAplica las migraciones que falten. Solo avanza: no hay marcha atrás.\n")
	}
	if err := flags.Parse(arguments); err != nil {
		return usagef("opciones inválidas para migrate")
	}
	if flags.NArg() > 0 {
		return usagef("migrate no recibe argumentos")
	}

	loaded, err := run.loadConfig(true)
	if err != nil {
		return err
	}
	if err := loaded.RequireMigrate(); err != nil {
		return fmt.Errorf("configuración: %w", err)
	}
	appRole, err := db.RoleFromURL(loaded.DatabaseURL)
	if err != nil {
		return fmt.Errorf("KONTO_DATABASE_URL: %w", err)
	}

	applied, err := db.Migrate(ctx, loaded.OwnerDatabaseURL, appRole)
	for _, migration := range applied {
		fmt.Fprintf(run.env.Stdout, "Aplicada: %s\n", migration.Name)
	}
	if err != nil {
		return err
	}
	latest, err := db.LatestVersion()
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		fmt.Fprintf(run.env.Stdout, "La base ya estaba al día (versión %d).\n", latest)
		return nil
	}
	fmt.Fprintf(run.env.Stdout, "Base al día (versión %d). Permisos para el rol %s.\n", latest, appRole)
	return nil
}

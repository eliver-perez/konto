package db

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/migrations"
)

// migrationLock es el número del candado consultivo que evita que dos «konto migrate» corran
// a la vez sobre la misma base.
const migrationLock int64 = 8720000001

// appRolePlaceholder es el texto que cada migración usa en lugar del nombre del rol de la
// aplicación. Se sustituye al aplicar.
const appRolePlaceholder = "{{app_role}}"

// roleNamePattern es la forma admitida del nombre de un rol de PostgreSQL. Es más estricta
// que la de PostgreSQL a propósito: el nombre se escribe dentro de las migraciones.
var roleNamePattern = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// migrationFilePattern es la forma del nombre de un archivo de migración: cuatro dígitos, un
// guion bajo, una descripción en minúsculas y la extensión .sql.
var migrationFilePattern = regexp.MustCompile(`^([0-9]{4})_[a-z0-9_]+\.sql$`)

// Migration es una migración incluida en el binario.
type Migration struct {
	// Version es el número del archivo (0001 es la versión 1).
	Version int
	// Name es el nombre del archivo, por ejemplo 0001_plataforma_y_acceso.sql.
	Name string
}

// Migrations devuelve las migraciones incluidas en el binario, en orden. Exige que la
// numeración empiece en 1 y no tenga huecos ni repetidos: así el orden nunca es ambiguo.
func Migrations() ([]Migration, error) {
	return listMigrations(migrations.Files)
}

// listMigrations hace el trabajo de Migrations sobre cualquier sistema de archivos, para
// poder probarlo con archivos de ejemplo.
func listMigrations(files fs.FS) ([]Migration, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, fmt.Errorf("no se pudieron leer las migraciones: %w", err)
	}
	var list []Migration
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		match := migrationFilePattern.FindStringSubmatch(entry.Name())
		if match == nil {
			return nil, fmt.Errorf("la migración %q no tiene un nombre admitido (por ejemplo 0002_espacios.sql)", entry.Name())
		}
		version, _ := strconv.Atoi(match[1])
		list = append(list, Migration{Version: version, Name: entry.Name()})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	for index, migration := range list {
		if migration.Version != index+1 {
			return nil, fmt.Errorf("la numeración de las migraciones debe ser 1, 2, 3...: se esperaba la %04d y está %s", index+1, migration.Name)
		}
	}
	return list, nil
}

// LatestVersion es la versión de esquema que este binario espera encontrar en la base.
func LatestVersion() (int, error) {
	list, err := Migrations()
	if err != nil {
		return 0, err
	}
	return len(list), nil
}

// RoleFromURL devuelve el usuario de una cadena de conexión. Sirve para saber a quién dar
// permisos: el usuario de KONTO_DATABASE_URL es el rol de la aplicación.
func RoleFromURL(url string) (string, error) {
	connConfig, err := pgx.ParseConfig(url)
	if err != nil {
		return "", errors.New("la cadena de conexión a PostgreSQL no es válida")
	}
	if !roleNamePattern.MatchString(connConfig.User) {
		return "", fmt.Errorf("el usuario %q de la conexión no tiene un nombre admitido (minúsculas, números y guion bajo)", connConfig.User)
	}
	return connConfig.User, nil
}

// Migrate aplica, en orden, las migraciones que falten. Solo avanza: no hay marcha atrás.
//
// ownerURL es la conexión del rol dueño de la base y appRole el nombre del rol de la
// aplicación, que recibe los permisos. Cada migración corre en su propia transacción, junto
// con su anotación en schema_migrations: o se aplica completa o no se aplica.
//
// Devuelve las migraciones que aplicó en esta llamada.
func Migrate(ctx context.Context, ownerURL string, appRole string) ([]Migration, error) {
	return migrateUpTo(ctx, ownerURL, appRole, allMigrations)
}

// allMigrations le dice a migrateUpTo que aplique todas las migraciones del binario.
const allMigrations = 0

// migrateUpTo hace el trabajo de Migrate y se detiene al llegar a la versión indicada
// (allMigrations: sin límite). El límite existe para probar las migraciones que transforman
// datos: la prueba aplica hasta la versión anterior, siembra datos con el esquema viejo y
// comprueba qué queda de ellos al aplicar la siguiente. El programa siempre migra completo.
func migrateUpTo(ctx context.Context, ownerURL string, appRole string, limit int) ([]Migration, error) {
	if !roleNamePattern.MatchString(appRole) {
		return nil, fmt.Errorf("el rol de la aplicación %q no tiene un nombre admitido", appRole)
	}
	connConfig, err := pgx.ParseConfig(ownerURL)
	if err != nil {
		return nil, errors.New("la cadena de conexión del rol dueño no es válida")
	}
	if connConfig.User == appRole {
		return nil, errors.New("el rol dueño y el de la aplicación son el mismo: la aplicación no debe ser dueña de las tablas")
	}
	connConfig.RuntimeParams["application_name"] = "konto-migrate"

	list, err := Migrations()
	if err != nil {
		return nil, err
	}

	connection, err := pgx.ConnectConfig(ctx, connConfig)
	if err != nil {
		return nil, fmt.Errorf("no se pudo conectar como rol dueño: %w", scrubError(err))
	}
	defer connection.Close(context.WithoutCancel(ctx))

	// El candado se suelta solo al cerrar la conexión, pase lo que pase.
	if _, err := connection.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLock); err != nil {
		return nil, fmt.Errorf("no se pudo tomar el candado de migraciones: %w", err)
	}

	if err := prepareControlTable(ctx, connection, appRole); err != nil {
		return nil, err
	}

	applied, err := appliedVersions(ctx, connection)
	if err != nil {
		return nil, err
	}
	// Las migraciones aplicadas deben ser exactamente las primeras del binario.
	for index, version := range applied {
		if version != index+1 {
			return nil, fmt.Errorf("la tabla schema_migrations tiene un hueco: se esperaba la versión %d y está la %d", index+1, version)
		}
	}
	if len(applied) > len(list) {
		return nil, fmt.Errorf("la base está en la versión %d y este binario solo conoce hasta la %d: usa un binario más nuevo", len(applied), len(list))
	}

	var done []Migration
	for _, migration := range list[len(applied):] {
		if limit != allMigrations && migration.Version > limit {
			break
		}
		if err := applyMigration(ctx, connection, migration, appRole); err != nil {
			return done, err
		}
		done = append(done, migration)
	}

	if err := checkAppRoleCannotCreate(ctx, connection, appRole); err != nil {
		return done, err
	}
	return done, nil
}

// prepareControlTable crea, si falta, la tabla que anota las migraciones aplicadas, y deja
// que el rol de la aplicación la lea (la API comprueba la versión al arrancar).
func prepareControlTable(ctx context.Context, connection *pgx.Conn, appRole string) error {
	const createTable = `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version     integer     PRIMARY KEY,
			name        text        NOT NULL,
			applied_at  timestamptz NOT NULL DEFAULT now()
		)`
	if _, err := connection.Exec(ctx, createTable); err != nil {
		return fmt.Errorf("no se pudo crear la tabla schema_migrations: %w", err)
	}
	// El nombre ya pasó por roleNamePattern; además se escribe entre comillas dobles.
	grant := "GRANT SELECT ON schema_migrations TO " + pgx.Identifier{appRole}.Sanitize()
	if _, err := connection.Exec(ctx, grant); err != nil {
		return fmt.Errorf("no se pudo dar permiso de lectura sobre schema_migrations al rol %s (¿existe el rol?): %w", appRole, err)
	}
	return nil
}

// appliedVersions devuelve, en orden, las versiones ya aplicadas en la base.
func appliedVersions(ctx context.Context, querier interface {
	Query(ctx context.Context, sql string, arguments ...any) (pgx.Rows, error)
}) ([]int, error) {
	const query = `
		SELECT version
		FROM schema_migrations
		ORDER BY version`
	rows, err := querier.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("no se pudo consultar schema_migrations: %w", err)
	}
	versions, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer schema_migrations: %w", err)
	}
	return versions, nil
}

// applyMigration aplica un archivo dentro de una transacción y lo anota como aplicado.
func applyMigration(ctx context.Context, connection *pgx.Conn, migration Migration, appRole string) error {
	raw, err := fs.ReadFile(migrations.Files, migration.Name)
	if err != nil {
		return fmt.Errorf("no se pudo leer la migración %s: %w", migration.Name, err)
	}
	script := strings.ReplaceAll(string(raw), appRolePlaceholder, pgx.Identifier{appRole}.Sanitize())

	tx, err := connection.Begin(ctx)
	if err != nil {
		return fmt.Errorf("no se pudo abrir la transacción de la migración %s: %w", migration.Name, err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	// Sin argumentos, pgx usa el protocolo simple, que admite varias sentencias en un texto.
	if _, err := tx.Exec(ctx, script); err != nil {
		return fmt.Errorf("la migración %s falló: %w", migration.Name, err)
	}
	const record = `
		INSERT INTO schema_migrations (version, name)
		VALUES ($1, $2)`
	if _, err := tx.Exec(ctx, record, migration.Version, migration.Name); err != nil {
		return fmt.Errorf("no se pudo anotar la migración %s: %w", migration.Name, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("no se pudo confirmar la migración %s: %w", migration.Name, err)
	}
	return nil
}

// checkAppRoleCannotCreate comprueba, al final, que el rol de la aplicación no puede crear
// objetos en el esquema public (sección 3.4). Si puede, la base se creó con permisos de más
// y hay que corregirlo antes de usarla.
func checkAppRoleCannotCreate(ctx context.Context, connection *pgx.Conn, appRole string) error {
	var canCreate bool
	const query = `SELECT has_schema_privilege($1, 'public', 'CREATE')`
	if err := connection.QueryRow(ctx, query, appRole).Scan(&canCreate); err != nil {
		return fmt.Errorf("no se pudieron revisar los permisos del rol %s: %w", appRole, err)
	}
	if canCreate {
		return fmt.Errorf("el rol %s puede crear objetos en el esquema public: corre, como dueño de la base, REVOKE CREATE ON SCHEMA public FROM PUBLIC (y revisa que el rol no tenga CREATE directo)", appRole)
	}
	return nil
}

// SchemaVersion devuelve la versión del esquema de la base: el número de migraciones
// aplicadas. Si la tabla de control no existe, la base está vacía y devuelve 0.
func (database *DB) SchemaVersion(ctx context.Context) (int, error) {
	var exists bool
	const tableExists = `SELECT to_regclass('public.schema_migrations') IS NOT NULL`
	if err := database.pool.QueryRow(ctx, tableExists).Scan(&exists); err != nil {
		return 0, fmt.Errorf("no se pudo consultar la versión del esquema: %w", err)
	}
	if !exists {
		return 0, nil
	}
	versions, err := appliedVersions(ctx, database.pool)
	if err != nil {
		return 0, err
	}
	return len(versions), nil
}

// CheckSchemaVersion comprueba que la base está exactamente en la versión que este binario
// espera. La API y el worker se niegan a arrancar si no: con un esquema atrasado fallarían
// las consultas, y con uno adelantado el binario podría escribir datos con la forma vieja.
func (database *DB) CheckSchemaVersion(ctx context.Context) error {
	expected, err := LatestVersion()
	if err != nil {
		return err
	}
	current, err := database.SchemaVersion(ctx)
	if err != nil {
		return err
	}
	switch {
	case current < expected:
		return fmt.Errorf("la base está en la versión %d y este binario espera la %d: faltan migraciones, corre «konto migrate»", current, expected)
	case current > expected:
		return fmt.Errorf("la base está en la versión %d y este binario espera la %d: la base es más nueva, usa un binario más nuevo", current, expected)
	}
	return nil
}

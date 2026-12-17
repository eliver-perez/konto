// Package db abre las conexiones a PostgreSQL, aplica las migraciones y da las transacciones
// «con alcance», que son la única forma en que la aplicación toca los datos.
//
// El aislamiento lo impone la base con seguridad por fila (sección 3.4 de la especificación):
// cada transacción fija konto.client_id, konto.user_id y konto.is_superadmin, y las políticas
// de cada tabla comparan sus filas con esos valores. Así quedan separados los clientes entre
// sí y, dentro de un cliente, las credenciales de cada usuario (D-029).
package db

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DB es el acceso a la base de datos: un grupo de conexiones con un mismo rol de PostgreSQL.
type DB struct {
	pool *pgxpool.Pool
}

// Open abre un grupo de conexiones y comprueba que la base responde.
//
// Todas las conexiones trabajan en UTC y se identifican con applicationName en
// pg_stat_activity (por ejemplo «konto-api»).
func Open(ctx context.Context, url string, applicationName string) (*DB, error) {
	poolConfig, err := pgxpool.ParseConfig(url)
	if err != nil {
		// El error de pgx puede repetir la cadena de conexión, que trae la contraseña.
		return nil, errors.New("la cadena de conexión a PostgreSQL no es válida")
	}
	poolConfig.ConnConfig.RuntimeParams["timezone"] = "UTC"
	poolConfig.ConnConfig.RuntimeParams["application_name"] = applicationName
	// Una petición nunca debe quedarse esperando un candado ni una transacción abierta para siempre.
	poolConfig.ConnConfig.RuntimeParams["lock_timeout"] = "30s"
	poolConfig.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "120s"
	poolConfig.MaxConnIdleTime = 5 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("no se pudo preparar la conexión a PostgreSQL: %w", err)
	}
	pingContext, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingContext); err != nil {
		pool.Close()
		return nil, fmt.Errorf("PostgreSQL no responde: %w", scrubError(err))
	}
	return &DB{pool: pool}, nil
}

// Close cierra todas las conexiones.
func (database *DB) Close() {
	database.pool.Close()
}

// Pool devuelve el grupo de conexiones, para las pocas consultas que no pasan por una
// transacción con alcance (comprobaciones de arranque).
func (database *DB) Pool() *pgxpool.Pool {
	return database.pool
}

// Scope es el alcance con el que una transacción ve los datos.
//
// Se construye con UserScope o PlatformScope. El valor cero no ve ninguna fila protegida.
type Scope struct {
	clientID   string
	userID     string
	superadmin bool
}

// uuidPattern es la forma de un UUID en texto. Los identificadores del alcance viajan como
// parámetros, pero se revisan antes de mandarlos para detectar errores de programación.
var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// IsUUID dice si un texto tiene la forma de un UUID. Sirve para descartar, antes de consultar
// la base, identificadores que llegan de fuera (la dirección de una petición) y no lo son:
// PostgreSQL respondería con un error en vez de «no existe».
func IsUUID(text string) bool {
	return uuidPattern.MatchString(text)
}

// NewID genera un identificador nuevo (UUID versión 4) con el generador aleatorio del sistema.
// Sirve cuando la aplicación necesita conocer el identificador de una fila antes de
// insertarla, o no puede pedírselo a la base con RETURNING porque el alcance con el que
// inserta no tiene permiso de leer la fila.
func NewID() string {
	var raw [16]byte
	// crypto/rand.Read no devuelve error: si el sistema no puede dar bytes aleatorios, detiene
	// el programa.
	_, _ = rand.Read(raw[:])
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16])
}

// UserScope es el alcance de un usuario con sesión: la transacción ve la fila del propio
// usuario y sus credenciales, la fila de su cliente y, de los espacios de ese cliente, lo que
// su rol permita. De los demás usuarios del cliente solo ve el directorio (nombre y correo).
// Es el alcance de toda petición de un usuario, aunque sea superadministrador.
//
// clientID va vacío para un superadministrador que no pertenece a ningún cliente. Los dos
// valores tienen que ser los del mismo usuario: con un cliente que no es el suyo, el alcance
// no ve nada.
func UserScope(clientID string, userID string) Scope {
	return Scope{clientID: clientID, userID: userID}
}

// PlatformScope es el alcance de plataforma: la transacción ve completas las tablas de
// plataforma (clientes, usuarios, acceso, cola de correo y bitácora de plataforma).
//
// Lo usan las peticiones del superadministrador en el panel /admin y los procesos del propio
// sistema que todavía no saben de qué cliente se trata o que atienden a todos: el inicio de
// sesión, la resolución de la sesión y la cola de correo. Las tablas financieras no tienen
// excepción de plataforma, así que este alcance nunca las ve.
func PlatformScope() Scope {
	return Scope{superadmin: true}
}

// WithScope ejecuta work dentro de una transacción con el alcance indicado.
//
// Fija konto.client_id, konto.user_id y konto.is_superadmin con alcance de transacción
// (equivale a SET LOCAL): al terminar la transacción los valores desaparecen, así que la
// conexión vuelve limpia al grupo. Siempre fija los tres, para que ningún valor anterior
// pueda colarse.
//
// Si work devuelve un error, la transacción se revierte completa.
func (database *DB) WithScope(ctx context.Context, scope Scope, work func(tx pgx.Tx) error) error {
	if scope.clientID != "" && !uuidPattern.MatchString(scope.clientID) {
		return errors.New("el identificador del cliente del alcance no es un UUID")
	}
	if scope.userID != "" && !uuidPattern.MatchString(scope.userID) {
		return errors.New("el identificador del usuario del alcance no es un UUID")
	}
	superadmin := "off"
	if scope.superadmin {
		superadmin = "on"
	}

	tx, err := database.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("no se pudo abrir la transacción: %w", err)
	}
	// Rollback después de Commit no hace nada: así toda salida anticipada revierte.
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	const setScope = `
		SELECT
			set_config('konto.client_id', $1, true),
			set_config('konto.user_id', $2, true),
			set_config('konto.is_superadmin', $3, true)`
	if _, err := tx.Exec(ctx, setScope, scope.clientID, scope.userID, superadmin); err != nil {
		return fmt.Errorf("no se pudo fijar el alcance de la transacción: %w", err)
	}
	if err := work(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("no se pudo confirmar la transacción: %w", err)
	}
	return nil
}

// InPlatform ejecuta work en una transacción con alcance de plataforma. Es un atajo de
// WithScope(ctx, PlatformScope(), work).
func (database *DB) InPlatform(ctx context.Context, work func(tx pgx.Tx) error) error {
	return database.WithScope(ctx, PlatformScope(), work)
}

// InUser ejecuta work en una transacción con el alcance de un usuario. Es un atajo de
// WithScope(ctx, UserScope(clientID, userID), work) que además exige al usuario: sin él, el
// alcance no vería nada y el error sería difícil de encontrar.
func (database *DB) InUser(ctx context.Context, clientID string, userID string, work func(tx pgx.Tx) error) error {
	if userID == "" {
		return errors.New("falta el identificador del usuario para abrir la transacción")
	}
	return database.WithScope(ctx, UserScope(clientID, userID), work)
}

// CheckAppRole comprueba que el rol con el que se conectó la aplicación es seguro: no es
// superusuario, no puede saltarse la seguridad por fila y no es dueño de las tablas ni
// miembro del rol dueño (PostgreSQL trata como dueño, y por tanto exento de las políticas, a
// todo rol que hereda del dueño). Con un rol así las políticas no se aplicarían, de modo que
// la API se niega a arrancar.
func (database *DB) CheckAppRole(ctx context.Context) error {
	const query = `
		SELECT
			current_user,
			r.rolsuper,
			r.rolbypassrls,
			EXISTS (
				SELECT 1
				FROM pg_tables t
				WHERE t.schemaname = 'public'
				  AND pg_has_role(current_user, t.tableowner, 'MEMBER')
			) AS owns_tables
		FROM pg_roles r
		WHERE r.rolname = current_user`
	var (
		role       string
		superuser  bool
		bypassRLS  bool
		ownsTables bool
	)
	if err := database.pool.QueryRow(ctx, query).Scan(&role, &superuser, &bypassRLS, &ownsTables); err != nil {
		return fmt.Errorf("no se pudo revisar el rol de la aplicación: %w", err)
	}
	switch {
	case superuser:
		return fmt.Errorf("el rol %q es superusuario de PostgreSQL: la aplicación debe conectarse con el rol de la aplicación (konto_app_<entorno>)", role)
	case bypassRLS:
		return fmt.Errorf("el rol %q puede saltarse la seguridad por fila (BYPASSRLS): la aplicación debe conectarse con el rol de la aplicación", role)
	case ownsTables:
		return fmt.Errorf("el rol %q es dueño de las tablas o miembro del rol dueño: KONTO_DATABASE_URL debe usar el rol de la aplicación, que no hereda de ningún otro", role)
	}
	return nil
}

// IsUniqueViolation dice si un error es la violación de una restricción de unicidad
// (SQLSTATE 23505). name es el nombre de la restricción o del índice; vacío acepta cualquiera.
func IsUniqueViolation(err error, name string) bool {
	var databaseError *pgconn.PgError
	if !errors.As(err, &databaseError) || databaseError.Code != "23505" {
		return false
	}
	return name == "" || databaseError.ConstraintName == name
}

// IsForeignKeyViolation dice si un error es la violación de una llave foránea (SQLSTATE 23503).
// name es el nombre de la restricción; vacío acepta cualquiera.
func IsForeignKeyViolation(err error, name string) bool {
	var databaseError *pgconn.PgError
	if !errors.As(err, &databaseError) || databaseError.Code != "23503" {
		return false
	}
	return name == "" || databaseError.ConstraintName == name
}

// ErrorCode devuelve el código SQLSTATE de un error de PostgreSQL, o vacío si el error no
// viene de la base. Sirve para reconocer los códigos propios de las funciones de las
// migraciones (KT001 en adelante) y los rechazos por permisos (42501).
func ErrorCode(err error) string {
	var databaseError *pgconn.PgError
	if errors.As(err, &databaseError) {
		return databaseError.Code
	}
	return ""
}

// ErrorMessage devuelve el mensaje de un error de PostgreSQL, o vacío si el error no viene de
// la base. Solo se muestra al usuario el de los códigos propios (KT001 en adelante), que las
// migraciones escriben en español para eso.
func ErrorMessage(err error) string {
	var databaseError *pgconn.PgError
	if errors.As(err, &databaseError) {
		return databaseError.Message
	}
	return ""
}

// scrubError reduce un error de conexión a su causa (por ejemplo «connection refused» o
// «password authentication failed»), sin la descripción de la conexión que pgx antepone. Esa
// descripción no trae la contraseña, pero así el mensaje queda corto y no depende de eso.
func scrubError(err error) error {
	var databaseError *pgconn.PgError
	if errors.As(err, &databaseError) {
		return fmt.Errorf("%s (SQLSTATE %s)", databaseError.Message, databaseError.Code)
	}
	var connectError *pgconn.ConnectError
	if errors.As(err, &connectError) {
		if cause := errors.Unwrap(connectError); cause != nil {
			return fmt.Errorf("no se pudo conectar: %w", cause)
		}
		return errors.New("no se pudo conectar")
	}
	return err
}

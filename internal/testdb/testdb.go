// Package testdb da a las pruebas de integración una base de datos temporal, recién migrada.
//
// Cada llamada a New crea una base propia (konto_t_<fecha>_<azar>) en el clúster local de
// desarrollo y la borra al terminar la prueba, así que las pruebas pueden correr en paralelo
// sin estorbarse y nunca tocan konto_dev.
//
// Las conexiones salen de KONTO_TEST_OWNER_DATABASE_URL y KONTO_TEST_DATABASE_URL o, si no
// están, de .local/owner.env y .local/config.env (los genera scripts/dev-db.sh). Si la base
// no está disponible, la prueba se omite; con KONTO_REQUIRE_DB=1, falla.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/config"
	"github.com/eliver-perez/konto/internal/db"
)

// staleAfter es la edad a partir de la cual una base temporal se considera abandonada (de
// una corrida de pruebas interrumpida) y se borra.
const staleAfter = time.Hour

// temporaryNamePattern reconoce las bases temporales y extrae su fecha de creación.
var temporaryNamePattern = regexp.MustCompile(`^konto_t_([0-9]+)_[0-9a-f]+$`)

// sweepOnce hace que la limpieza de bases abandonadas corra una sola vez por proceso.
var sweepOnce sync.Once

// Database es una base temporal con sus dos conexiones.
type Database struct {
	// Owner se conecta con el rol dueño: no está sujeto a la seguridad por fila. Las pruebas
	// lo usan para preparar datos y para revisar el resultado.
	Owner *db.DB
	// App se conecta con el rol de la aplicación, sujeto a la seguridad por fila: es la
	// conexión que usa el código que se prueba.
	App *db.DB
	// OwnerURL y AppURL son las cadenas de conexión de la base temporal.
	OwnerURL string
	AppURL   string
	// AppRole es el nombre del rol de la aplicación.
	AppRole string
}

// New crea una base temporal, le aplica todas las migraciones y devuelve sus conexiones.
// La base se borra sola al terminar la prueba.
func New(t testing.TB) *Database {
	t.Helper()

	database := create(t)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if _, err := db.Migrate(ctx, database.OwnerURL, database.AppRole); err != nil {
		t.Fatalf("no se pudieron aplicar las migraciones a la base temporal: %v", err)
	}

	var err error
	database.Owner, err = db.Open(ctx, database.OwnerURL, "konto-test-owner")
	if err != nil {
		t.Fatalf("no se pudo abrir la base temporal como dueño: %v", err)
	}
	t.Cleanup(database.Owner.Close)

	database.App, err = db.Open(ctx, database.AppURL, "konto-test-app")
	if err != nil {
		t.Fatalf("no se pudo abrir la base temporal como aplicación: %v", err)
	}
	t.Cleanup(database.App.Close)

	return database
}

// NewEmpty crea una base temporal vacía, sin migraciones y sin abrir conexiones: Owner y App
// quedan en nil y solo sirven OwnerURL, AppURL y AppRole. La usa la prueba de punta a punta,
// en la que es el propio binario quien aplica las migraciones. La base se borra sola al
// terminar la prueba.
func NewEmpty(t testing.TB) *Database {
	t.Helper()
	return create(t)
}

// create crea la base temporal y registra su borrado. No aplica migraciones ni abre los
// grupos de conexiones.
func create(t testing.TB) *Database {
	t.Helper()

	ownerBase, appBase, err := baseURLs()
	if err != nil {
		unavailable(t, err)
	}
	appRole, err := db.RoleFromURL(appBase)
	if err != nil {
		unavailable(t, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	admin, err := connect(ctx, ownerBase)
	if err != nil {
		unavailable(t, fmt.Errorf("no se pudo conectar a la base local (¿corre scripts/dev-db.sh start?): %w", err))
	}
	defer admin.Close(context.Background())

	sweepOnce.Do(func() { dropStaleDatabases(ctx, admin) })

	name := fmt.Sprintf("konto_t_%d_%s", time.Now().Unix(), randomHex(4))
	create := "CREATE DATABASE " + pgx.Identifier{name}.Sanitize() + " ENCODING 'UTF8' TEMPLATE template0"
	if _, err := admin.Exec(ctx, create); err != nil {
		t.Fatalf("no se pudo crear la base temporal %s: %v", name, err)
	}
	t.Cleanup(func() { dropDatabase(t, ownerBase, name) })

	return &Database{
		OwnerURL: withDatabase(ownerBase, name),
		AppURL:   withDatabase(appBase, name),
		AppRole:  appRole,
	}
}

// unavailable omite la prueba porque no hay base local, o la hace fallar si se exigió con
// KONTO_REQUIRE_DB=1.
func unavailable(t testing.TB, reason error) {
	t.Helper()
	if os.Getenv("KONTO_REQUIRE_DB") == "1" {
		t.Fatalf("KONTO_REQUIRE_DB=1 y la base local no está disponible: %v", reason)
	}
	t.Skipf("prueba de integración omitida (sin base local): %v", reason)
}

// baseURLs devuelve las cadenas de conexión del rol dueño y del rol de la aplicación con las
// que se crean las bases temporales.
func baseURLs() (owner string, app string, err error) {
	owner = os.Getenv("KONTO_TEST_OWNER_DATABASE_URL")
	app = os.Getenv("KONTO_TEST_DATABASE_URL")
	if owner != "" && app != "" {
		return owner, app, nil
	}

	root, err := repositoryRoot()
	if err != nil {
		return "", "", err
	}
	owner, err = valueFromEnvFile(filepath.Join(root, ".local", "owner.env"), "KONTO_OWNER_DATABASE_URL")
	if err != nil {
		return "", "", err
	}
	app, err = valueFromEnvFile(filepath.Join(root, ".local", "config.env"), "KONTO_DATABASE_URL")
	if err != nil {
		return "", "", err
	}
	return owner, app, nil
}

// repositoryRoot busca hacia arriba, desde la carpeta de la prueba, la carpeta que tiene go.mod.
func repositoryRoot() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(directory, "go.mod")); err == nil {
			return directory, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", errors.New("no se encontró la raíz del repositorio (go.mod)")
		}
		directory = parent
	}
}

// valueFromEnvFile lee una variable de un archivo .env.
func valueFromEnvFile(path string, name string) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("no existe %s (corre scripts/dev-db.sh start)", path)
	}
	values, err := config.ParseEnvFile(string(content))
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	if values[name] == "" {
		return "", fmt.Errorf("en %s falta %s", path, name)
	}
	return values[name], nil
}

// connect abre una conexión sencilla (sin grupo) con la cadena indicada.
func connect(ctx context.Context, databaseURL string) (*pgx.Conn, error) {
	connConfig, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return nil, errors.New("la cadena de conexión de pruebas no es válida")
	}
	connConfig.RuntimeParams["application_name"] = "konto-test-admin"
	return pgx.ConnectConfig(ctx, connConfig)
}

// withDatabase devuelve la misma cadena de conexión apuntando a otra base.
func withDatabase(databaseURL string, name string) string {
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		// baseURLs ya validó la cadena al conectar; aquí no puede fallar.
		panic("cadena de conexión de pruebas inválida")
	}
	parsed.Path = "/" + name
	return parsed.String()
}

// Reintentos del borrado de una base temporal: hasta unos 10 segundos en total.
const (
	dropAttempts = 40
	dropPause    = 250 * time.Millisecond
)

// dropDatabase borra una base temporal.
//
// WITH (FORCE) cierra las conexiones que queden, pero el rol dueño solo puede cerrar las
// suyas. Las del rol de la aplicación las cierra la prueba justo antes (database.App.Close),
// y el servidor tarda un instante en darlas por terminadas; si el borrado llega en ese
// instante, PostgreSQL lo rechaza con «permission denied to terminate process». Pasa sobre
// todo con muchas pruebas a la vez. Por eso el borrado se reintenta unos segundos.
//
// Si aun así no se pudo, la prueba falla: una base que se queda sin borrar no debe pasar
// inadvertida. (De todos modos, la siguiente corrida la borra cuando cumple una hora; ver
// dropStaleDatabases.)
func dropDatabase(t testing.TB, ownerBase string, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := connect(ctx, ownerBase)
	if err != nil {
		t.Errorf("no se pudo conectar para borrar la base temporal %s: %v", name, err)
		return
	}
	defer admin.Close(context.Background())

	drop := "DROP DATABASE IF EXISTS " + pgx.Identifier{name}.Sanitize() + " WITH (FORCE)"
	for attempt := 1; ; attempt++ {
		_, err = admin.Exec(ctx, drop)
		if err == nil {
			return
		}
		if attempt >= dropAttempts || ctx.Err() != nil {
			break
		}
		time.Sleep(dropPause)
	}
	t.Errorf("no se pudo borrar la base temporal %s: %v", name, err)
}

// dropStaleDatabases borra las bases temporales abandonadas por corridas interrumpidas. Solo
// toca bases con el prefijo konto_t_ y con más de una hora.
func dropStaleDatabases(ctx context.Context, admin *pgx.Conn) {
	const query = `
		SELECT datname
		FROM pg_database
		WHERE datname LIKE 'konto\_t\_%'`
	rows, err := admin.Query(ctx, query)
	if err != nil {
		return
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return
	}
	limit := time.Now().Add(-staleAfter).Unix()
	for _, name := range names {
		match := temporaryNamePattern.FindStringSubmatch(name)
		if match == nil {
			continue
		}
		created, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil || created > limit {
			continue
		}
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
	}
}

// randomHex devuelve n bytes al azar en hexadecimal.
func randomHex(n int) string {
	buffer := make([]byte, n)
	if _, err := rand.Read(buffer); err != nil {
		panic("no se pudieron generar bytes al azar: " + err.Error())
	}
	return hex.EncodeToString(buffer)
}

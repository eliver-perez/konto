package db_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/testdb"
)

// Pruebas de la protección entre usuarios de un mismo cliente (D-029): con el alcance de un
// usuario, ni el código ni una consulta escrita a mano pueden leer o cambiar las credenciales
// de otro, y el titular del cliente solo hace sobre sus usuarios lo que permite la sección 6.3.

// credentialTables son las tablas con credenciales de un usuario, además de su fila de users.
var credentialTables = []string{"user_recovery_codes", "sessions", "trusted_devices", "known_devices", "auth_tokens"}

// Códigos de error de las funciones del titular (migración 0002).
const (
	stateDenied       = "42501"
	stateLimitReached = "KT001"
	stateNoSuchUser   = "KT002"
	stateWrongStatus  = "KT003"
	// stateDisabledByPlatform: al usuario lo desactivó la plataforma, no su titular.
	stateDisabledByPlatform = "KT004"
)

// seedCredentials le da a cada usuario del fixture una fila de cada tipo de credencial: los
// secretos de dos pasos, un código de recuperación, un dispositivo recordado, un navegador
// conocido y un enlace de restablecimiento. La sesión ya la creó seed.
func seedCredentials(t *testing.T, database *testdb.Database, data fixture) {
	t.Helper()
	ctx := context.Background()
	statements := []string{
		`UPDATE users
		 SET
			totp_secret_enc = $2,
			totp_pending_enc = $2,
			totp_enabled = true
		 WHERE id = $1`,
		`INSERT INTO user_recovery_codes (user_id, code_hash)
		 VALUES ($1, $2)`,
		`INSERT INTO trusted_devices (user_id, token_hash, expires_at)
		 VALUES ($1, $2, now() + interval '90 days')`,
		`INSERT INTO known_devices (user_id, token_hash)
		 VALUES ($1, $2)`,
		`INSERT INTO auth_tokens (user_id, kind, token_hash, expires_at)
		 VALUES ($1, 'password_reset', $2, now() + interval '30 minutes')`,
	}
	for index, user := range []string{data.ownerA, data.memberA, data.ownerB, data.superadmin} {
		for _, statement := range statements {
			if _, err := database.Owner.Pool().Exec(ctx, statement, user, []byte{0xC0, byte(index)}); err != nil {
				t.Fatalf("no se pudieron preparar las credenciales de prueba: %v", err)
			}
		}
	}
}

// ownerValue lee un valor con el rol dueño, que ve la base completa: sirve para comprobar
// cómo quedaron de verdad los datos.
func ownerValue[T any](t *testing.T, database *testdb.Database, query string, arguments ...any) T {
	t.Helper()
	var value T
	if err := database.Owner.Pool().QueryRow(context.Background(), query, arguments...).Scan(&value); err != nil {
		t.Fatalf("no se pudo leer con el rol dueño: %v", err)
	}
	return value
}

// ownerExec ejecuta una sentencia de preparación con el rol dueño.
func ownerExec(t *testing.T, database *testdb.Database, statement string, arguments ...any) {
	t.Helper()
	if _, err := database.Owner.Pool().Exec(context.Background(), statement, arguments...); err != nil {
		t.Fatalf("no se pudo preparar el dato de prueba: %v", err)
	}
}

// credentialSnapshot resume todas las credenciales de un usuario en un texto: si cualquier
// columna de cualquiera de sus filas cambia, el resumen cambia.
func credentialSnapshot(t *testing.T, database *testdb.Database, userID string) string {
	t.Helper()
	const userQuery = `
		SELECT md5(u::text)
		FROM users u
		WHERE u.id = $1`
	snapshot := ownerValue[string](t, database, userQuery, userID)
	for _, table := range credentialTables {
		query := `
			SELECT count(*)::text || ':' || coalesce(md5(string_agg(r::text, '|' ORDER BY r.id)), '')
			FROM ` + pgx.Identifier{table}.Sanitize() + ` r
			WHERE r.user_id = $1`
		snapshot += " " + ownerValue[string](t, database, query, userID)
	}
	return snapshot
}

// run ejecuta una sentencia con el alcance de un usuario y devuelve las filas que afectó.
func run(database *testdb.Database, clientID string, userID string, statement string, arguments ...any) (int64, error) {
	var affected int64
	err := asUser(database, clientID, userID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(context.Background(), statement, arguments...)
		if err != nil {
			return err
		}
		affected = tag.RowsAffected()
		return nil
	})
	return affected, err
}

// call ejecuta, con el alcance de un usuario, una consulta que devuelve un solo valor (la
// llamada a una función del titular) y lo deja en result.
func call(database *testdb.Database, clientID string, userID string, result any, query string, arguments ...any) error {
	return asUser(database, clientID, userID, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), query, arguments...).Scan(result)
	})
}

// pair es un usuario que intenta algo sobre las credenciales de otro.
type pair struct {
	name        string
	actorClient string
	actor       string
	victim      string
}

// crossUserPairs son los intentos que las pruebas repiten: la titular contra su usuario
// (el caso que más importa: quien más permisos tiene en el cliente), el usuario contra la
// titular, y un usuario contra el de otro cliente.
func crossUserPairs(data fixture) []pair {
	return []pair{
		{"la titular sobre su usuario", data.clientA, data.ownerA, data.memberA},
		{"el usuario sobre la titular", data.clientA, data.memberA, data.ownerA},
		{"la titular sobre el titular de otro cliente", data.clientA, data.ownerA, data.ownerB},
	}
}

// TestUserScopeCannotReadOtherUsersCredentials comprueba que, con el alcance de un usuario,
// las credenciales de otro no se pueden leer: ni contando, ni buscando por su identificador,
// ni con un JOIN escrito a mano.
func TestUserScopeCannotReadOtherUsersCredentials(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)
	seedCredentials(t, database, data)
	ctx := context.Background()

	for _, attempt := range crossUserPairs(data) {
		t.Run(attempt.name, func(t *testing.T) {
			err := asUser(database, attempt.actorClient, attempt.actor, func(tx pgx.Tx) error {
				// De cada tabla ve una sola fila, la suya, y ninguna de la víctima.
				for _, table := range credentialTables {
					if got := countRows(t, tx, table); got != 1 {
						t.Errorf("en %s debía ver solo su fila y ve %d", table, got)
					}
					var found int
					query := "SELECT count(*) FROM " + pgx.Identifier{table}.Sanitize() + " WHERE user_id = $1"
					if err := tx.QueryRow(ctx, query, attempt.victim).Scan(&found); err != nil {
						return err
					}
					if found != 0 {
						t.Errorf("leyó %d fila(s) de %s de otro usuario", found, table)
					}
				}

				// Los secretos de la fila de users, pedidos por nombre.
				const secrets = `
					SELECT
						password_hash,
						totp_secret_enc,
						totp_pending_enc
					FROM users
					WHERE id = $1`
				var hash *string
				var secret, pending []byte
				err := tx.QueryRow(ctx, secrets, attempt.victim).Scan(&hash, &secret, &pending)
				if !errors.Is(err, pgx.ErrNoRows) {
					t.Errorf("la consulta de los secretos de otro usuario debía quedar vacía y devolvió: hash=%v, error=%v", hash, err)
				}

				// Un JOIN no abre otro camino: cada tabla aplica su propia política.
				const joined = `
					SELECT count(*)
					FROM sessions s
					JOIN users u
						ON u.id = s.user_id
					WHERE u.id = $1`
				var sessions int
				if err := tx.QueryRow(ctx, joined, attempt.victim).Scan(&sessions); err != nil {
					return err
				}
				if sessions != 0 {
					t.Errorf("un JOIN dejó ver %d sesión(es) de otro usuario", sessions)
				}

				// Tampoco una subconsulta que intente sacar el dato por otra fila.
				const smuggled = `
					SELECT (
						SELECT u.password_hash
						FROM users u
						WHERE u.id = $1
					)
					FROM users me`
				var leaked *string
				if err := tx.QueryRow(ctx, smuggled, attempt.victim).Scan(&leaked); err != nil {
					return err
				}
				if leaked != nil {
					t.Errorf("una subconsulta dejó leer la contraseña de otro usuario")
				}
				return nil
			})
			if err != nil {
				t.Fatalf("la transacción falló: %v", err)
			}
		})
	}
}

// TestUserScopeCannotModifyOtherUsersCredentials comprueba que, con el alcance de un usuario,
// las credenciales de otro no se pueden cambiar, borrar ni suplantar, y que al final siguen
// exactamente como estaban.
func TestUserScopeCannotModifyOtherUsersCredentials(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)
	seedCredentials(t, database, data)

	// Sentencias dirigidas a la víctima ($1): no deben encontrar ninguna fila.
	targeted := []string{
		`UPDATE users SET password_hash = 'robada' WHERE id = $1`,
		`UPDATE users SET totp_secret_enc = NULL, totp_pending_enc = NULL, totp_enabled = false WHERE id = $1`,
		`UPDATE users SET failed_attempts = 4, locked_until = now() + interval '1 day' WHERE id = $1`,
		`UPDATE sessions SET revoked_at = now() WHERE user_id = $1`,
		`UPDATE sessions SET csrf_token = 'conocido', pending_2fa = false WHERE user_id = $1`,
		`UPDATE user_recovery_codes SET used_at = now() WHERE user_id = $1`,
		`DELETE FROM user_recovery_codes WHERE user_id = $1`,
		`DELETE FROM trusted_devices WHERE user_id = $1`,
		`UPDATE trusted_devices SET expires_at = now() + interval '10 years' WHERE user_id = $1`,
		`UPDATE known_devices SET label = 'otro' WHERE user_id = $1`,
		`UPDATE auth_tokens SET token_hash = '\x00', expires_at = now() + interval '1 year' WHERE user_id = $1`,
		`DELETE FROM auth_tokens WHERE user_id = $1`,
	}
	// Sentencias que intentan crear una credencial a nombre de la víctima ($1) o pasarle una
	// propia ($2 es quien lo intenta): la política las rechaza.
	forged := []string{
		`INSERT INTO sessions (user_id, token_hash, csrf_token, expires_at)
		 VALUES ($1, '\xAA01', 'csrf', now() + interval '1 hour')`,
		`INSERT INTO auth_tokens (user_id, kind, token_hash, expires_at)
		 VALUES ($1, 'password_reset', '\xAA02', now() + interval '1 hour')`,
		`INSERT INTO auth_tokens (user_id, kind, token_hash, expires_at)
		 VALUES ($1, 'invitation', '\xAA03', now() + interval '1 hour')`,
		`INSERT INTO trusted_devices (user_id, token_hash, expires_at)
		 VALUES ($1, '\xAA04', now() + interval '1 hour')`,
		`INSERT INTO user_recovery_codes (user_id, code_hash)
		 VALUES ($1, '\xAA05')`,
		`INSERT INTO known_devices (user_id, token_hash)
		 VALUES ($1, '\xAA06')`,
		`UPDATE sessions SET user_id = $1 WHERE user_id = $2`,
		`UPDATE trusted_devices SET user_id = $1 WHERE user_id = $2`,
	}

	for _, attempt := range crossUserPairs(data) {
		t.Run(attempt.name, func(t *testing.T) {
			before := credentialSnapshot(t, database, attempt.victim)

			for _, statement := range targeted {
				affected, err := run(database, attempt.actorClient, attempt.actor, statement, attempt.victim)
				if err != nil {
					t.Errorf("%s\n\tdebía no encontrar filas y devolvió: %v", statement, err)
				}
				if affected != 0 {
					t.Errorf("%s\n\tafectó %d fila(s) de otro usuario", statement, affected)
				}
			}
			for _, statement := range forged {
				arguments := []any{attempt.victim}
				if statement[:6] == "UPDATE" {
					arguments = append(arguments, attempt.actor)
				}
				_, err := run(database, attempt.actorClient, attempt.actor, statement, arguments...)
				if sqlState(err) != stateDenied {
					t.Errorf("%s\n\tdebía rechazarse por la seguridad por fila (42501) y devolvió: %v", statement, err)
				}
			}

			if after := credentialSnapshot(t, database, attempt.victim); after != before {
				t.Errorf("las credenciales de la víctima cambiaron:\nantes:   %s\ndespués: %s", before, after)
			}
		})
	}

	// Una sentencia sin filtro solo alcanza las filas propias: no hay forma de «pasarse».
	affected, err := run(database, data.clientA, data.ownerA, `UPDATE sessions SET user_agent = 'marcada'`)
	if err != nil || affected != 1 {
		t.Errorf("una modificación sin filtro debía tocar solo la sesión propia: %d fila(s), error: %v", affected, err)
	}
	const marked = `
		SELECT count(*)
		FROM sessions
		WHERE user_agent = 'marcada'`
	if got := ownerValue[int](t, database, marked); got != 1 {
		t.Errorf("quedaron marcadas %d sesiones y debía ser solo la propia", got)
	}
}

// TestUserScopeCannotChangeOwnIdentity comprueba que, sobre su propia fila, un usuario cambia
// sus credenciales pero no quién es: ni su cliente, ni su correo, ni su nombre, ni su estado,
// ni se vuelve titular o superadministrador.
func TestUserScopeCannotChangeOwnIdentity(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)

	forbidden := map[string][]any{
		`UPDATE users SET is_client_owner = true WHERE id = $1`: {data.memberA},
		`UPDATE users SET status = 'invited' WHERE id = $1`:     {data.memberA},
		`UPDATE users SET email = 'otro@a.example' WHERE id = $1`: {
			data.memberA,
		},
		`UPDATE users SET name = 'Otro Nombre' WHERE id = $1`:    {data.memberA},
		`UPDATE users SET revoked_by_owner = true WHERE id = $1`: {data.memberA},
		`UPDATE users SET client_id = $2 WHERE id = $1`:          {data.memberA, data.clientB},
		`UPDATE users SET is_superadmin = true WHERE id = $1`:    {data.memberA},
		`UPDATE users SET id = gen_random_uuid() WHERE id = $1`:  {data.memberA},
	}
	before := credentialSnapshot(t, database, data.memberA)
	for statement, arguments := range forbidden {
		_, err := run(database, data.clientA, data.memberA, statement, arguments...)
		if sqlState(err) != stateDenied {
			t.Errorf("%s\n\tdebía rechazarse (42501) y devolvió: %v", statement, err)
		}
	}
	if after := credentialSnapshot(t, database, data.memberA); after != before {
		t.Errorf("la fila del usuario cambió a pesar de los rechazos")
	}

	// Sus credenciales sí las cambia: es lo que hace Mi cuenta.
	allowed := []string{
		`UPDATE users SET password_hash = 'hash-nuevo', password_changed_at = now() WHERE id = $1`,
		`UPDATE users SET totp_pending_enc = '\x01' WHERE id = $1`,
		`UPDATE users SET failed_attempts = failed_attempts + 1 WHERE id = $1`,
	}
	for _, statement := range allowed {
		affected, err := run(database, data.clientA, data.memberA, statement, data.memberA)
		if err != nil || affected != 1 {
			t.Errorf("%s\n\tdebía aplicarse a la fila propia: %d fila(s), error: %v", statement, affected, err)
		}
	}

	// El alcance de plataforma (el panel) sigue pudiendo cambiar el nombre y el estado.
	err := database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
		const rename = `
			UPDATE users
			SET
				name = 'Luis Robles',
				status = 'disabled'
			WHERE id = $1`
		_, err := tx.Exec(context.Background(), rename, data.memberA)
		return err
	})
	if err != nil {
		t.Errorf("el alcance de plataforma debía poder cambiar el nombre y el estado: %v", err)
	}
}

// TestMismatchedScopeSeesNothing comprueba que un alcance armado con un cliente que no es el
// del usuario no ve nada: ni la fila del usuario, ni la del cliente, ni el directorio.
func TestMismatchedScopeSeesNothing(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)
	seedCredentials(t, database, data)
	const stranger = "22222222-2222-4222-8222-222222222222"

	scopes := map[string][2]string{
		"Ana con el cliente B":             {data.clientB, data.ownerA},
		"Beto con el cliente A":            {data.clientA, data.ownerB},
		"Ana sin cliente":                  {"", data.ownerA},
		"el superadministrador con uno":    {data.clientA, data.superadmin},
		"un usuario que no existe":         {data.clientA, stranger},
		"un cliente que no existe":         {stranger, data.ownerA},
		"usuario y cliente que no existen": {stranger, stranger},
	}
	tables := append([]string{"users", "clients", "client_directory", "client_users", "audit_log"}, credentialTables...)
	for name, scope := range scopes {
		err := asUser(database, scope[0], scope[1], func(tx pgx.Tx) error {
			for _, table := range tables {
				if got := countRows(t, tx, table); got != 0 {
					t.Errorf("%s: en %s se ven %d fila(s) y debían ser 0", name, table, got)
				}
			}
			var owner bool
			if err := tx.QueryRow(context.Background(), "SELECT konto_is_client_owner()").Scan(&owner); err != nil {
				return err
			}
			if owner {
				t.Errorf("%s: no debía contar como titular del cliente", name)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("%s: la transacción falló: %v", name, err)
		}
	}
}

// columnsOf devuelve los nombres de las columnas de una tabla o vista, en orden.
func columnsOf(t *testing.T, database *testdb.Database, relation string) []string {
	t.Helper()
	const query = `
		SELECT array_agg(column_name::text ORDER BY ordinal_position)
		FROM information_schema.columns
		WHERE table_schema = 'public'
		  AND table_name = $1`
	return ownerValue[[]string](t, database, query, relation)
}

// TestClientDirectoryViews comprueba las dos vistas con las que se ven los demás usuarios del
// cliente: el directorio, para cualquier usuario activo, y la lista completa, solo para el
// titular. Ninguna trae columnas del acceso.
func TestClientDirectoryViews(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)
	seedCredentials(t, database, data)
	ctx := context.Background()

	// La lista de columnas es exacta: si una migración agrega una, hay que decidir aquí si se
	// puede mostrar a los demás usuarios del cliente.
	wantDirectory := []string{"id", "client_id", "name", "email", "status", "is_client_owner"}
	if got := columnsOf(t, database, "client_directory"); !slices.Equal(got, wantDirectory) {
		t.Errorf("columnas de client_directory: %v, se esperaban %v", got, wantDirectory)
	}
	wantUsers := append(slices.Clone(wantDirectory), "revoked_by_owner", "two_factor_enabled", "created_at", "invitation_expires_at")
	if got := columnsOf(t, database, "client_users"); !slices.Equal(got, wantUsers) {
		t.Errorf("columnas de client_users: %v, se esperaban %v", got, wantUsers)
	}

	emails := func(clientID string, userID string, view string) []string {
		t.Helper()
		var list []string
		err := asUser(database, clientID, userID, func(tx pgx.Tx) error {
			query := "SELECT email FROM " + pgx.Identifier{view}.Sanitize() + " ORDER BY email"
			rows, err := tx.Query(ctx, query)
			if err != nil {
				return err
			}
			list, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		})
		if err != nil {
			t.Fatalf("no se pudo consultar %s: %v", view, err)
		}
		return list
	}
	clientA := []string{"ana@a.example", "luis@a.example"}

	if got := emails(data.clientA, data.memberA, "client_directory"); !slices.Equal(got, clientA) {
		t.Errorf("el usuario debía ver en el directorio a los dos usuarios de su cliente: %v", got)
	}
	if got := emails(data.clientB, data.ownerB, "client_directory"); !slices.Equal(got, []string{"beto@b.example"}) {
		t.Errorf("el titular del cliente B debía verse solo a sí mismo: %v", got)
	}
	if got := emails("", data.superadmin, "client_directory"); len(got) != 0 {
		t.Errorf("un superadministrador sin cliente no tiene directorio: %v", got)
	}

	if got := emails(data.clientA, data.ownerA, "client_users"); !slices.Equal(got, clientA) {
		t.Errorf("la titular debía ver la lista completa de su cliente: %v", got)
	}
	if got := emails(data.clientA, data.memberA, "client_users"); len(got) != 0 {
		t.Errorf("quien no es titular no debía ver la lista completa: %v", got)
	}
	err := database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		for _, view := range []string{"client_directory", "client_users"} {
			if got := countRows(t, tx, view); got != 0 {
				t.Errorf("con alcance de plataforma %s debía quedar vacía y tiene %d fila(s)", view, got)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// La lista del titular dice si cada usuario tiene los dos pasos y hasta cuándo vale su
	// invitación; nada más del acceso.
	ownerExec(t, database, `UPDATE users SET totp_enabled = false WHERE id = $1`, data.memberA)
	ownerExec(t, database, `
		INSERT INTO auth_tokens (user_id, kind, token_hash, expires_at)
		VALUES ($1, 'invitation', '\xBB01', '2030-01-02 03:04:05+00')`, data.memberA)
	err = asUser(database, data.clientA, data.ownerA, func(tx pgx.Tx) error {
		const query = `
			SELECT
				two_factor_enabled,
				invitation_expires_at IS NOT NULL
			FROM client_users
			WHERE id = $1`
		var twoFactor, invited bool
		if err := tx.QueryRow(ctx, query, data.memberA).Scan(&twoFactor, &invited); err != nil {
			return err
		}
		if twoFactor || !invited {
			t.Errorf("la lista del titular no refleja el estado del usuario: dos pasos=%v, invitación=%v", twoFactor, invited)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Un usuario desactivado ya no ve el directorio, aunque alguien abriera una transacción
	// con su alcance.
	ownerExec(t, database, `UPDATE users SET status = 'disabled' WHERE id = $1`, data.memberA)
	if got := emails(data.clientA, data.memberA, "client_directory"); len(got) != 0 {
		t.Errorf("un usuario desactivado no debía ver el directorio: %v", got)
	}
}

// TestOwnerFunctionsRequireTheOwner comprueba que las funciones del titular rechazan a
// cualquiera que no sea el titular activo del cliente del alcance, y que no dejan nada hecho.
func TestOwnerFunctionsRequireTheOwner(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)
	seedCredentials(t, database, data)
	ctx := context.Background()
	hash := make([]byte, 32)

	calls := map[string][]any{
		`SELECT konto_owner_set_require_2fa(true)`:                                      nil,
		`SELECT konto_owner_invite_user('nueva@a.example', 'Nueva')`:                    nil,
		`SELECT konto_owner_issue_invitation($1, $2, now() + interval '2 days', now())`: {data.memberA, hash},
		`SELECT konto_owner_revoke_access($1, now())`:                                   {data.memberA},
		`SELECT konto_owner_restore_access($1)`:                                         {data.memberA},
	}
	scopes := map[string]db.Scope{
		"un usuario que no es titular":     db.UserScope(data.clientA, data.memberA),
		"el titular de otro cliente":       db.UserScope(data.clientA, data.ownerB),
		"la titular con otro cliente":      db.UserScope(data.clientB, data.ownerA),
		"un superadministrador":            db.UserScope("", data.superadmin),
		"el alcance de plataforma":         db.PlatformScope(),
		"una transacción sin alcance":      {},
		"un cliente sin usuario (etapa 1)": db.UserScope(data.clientA, ""),
	}
	before := credentialSnapshot(t, database, data.memberA)
	for scopeName, scope := range scopes {
		for statement, arguments := range calls {
			err := database.App.WithScope(ctx, scope, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, statement, arguments...)
				return err
			})
			if sqlState(err) != stateDenied {
				t.Errorf("%s: %s\n\tdebía rechazarse (42501) y devolvió: %v", scopeName, statement, err)
			}
		}
	}

	// Una titular desactivada tampoco pasa, aunque quedara una transacción con su alcance.
	ownerExec(t, database, `UPDATE users SET status = 'disabled' WHERE id = $1`, data.ownerA)
	for statement, arguments := range calls {
		_, err := run(database, data.clientA, data.ownerA, statement, arguments...)
		if sqlState(err) != stateDenied {
			t.Errorf("titular desactivada: %s\n\tdebía rechazarse (42501) y devolvió: %v", statement, err)
		}
	}

	// La función de apoyo no se puede llamar directo con el rol de la aplicación.
	_, err := run(database, data.clientA, data.memberA, `SELECT konto_require_client_owner()`)
	if sqlState(err) != stateDenied {
		t.Errorf("konto_require_client_owner no debía poder ejecutarse con el rol de la aplicación: %v", err)
	}

	if after := credentialSnapshot(t, database, data.memberA); after != before {
		t.Errorf("un rechazo dejó cambios en el usuario")
	}
	if ownerValue[bool](t, database, `SELECT bool_or(require_2fa) FROM clients`) {
		t.Errorf("un rechazo dejó activada la exigencia de dos pasos")
	}
	if got := ownerValue[int](t, database, `SELECT count(*) FROM users`); got != 4 {
		t.Errorf("un rechazo dejó usuarios nuevos: hay %d", got)
	}
}

// invite da de alta a un usuario con la función del titular y devuelve su identificador.
func invite(database *testdb.Database, clientID string, ownerID string, email string, name string) (string, error) {
	var id string
	err := call(database, clientID, ownerID, &id, `SELECT konto_owner_invite_user($1, $2)`, email, name)
	return id, err
}

// TestOwnerInvitesUpToTheLimit comprueba el alta de usuarios adicionales por el titular: el
// usuario queda como invitado en su cliente, y el límite del cliente se respeta.
func TestOwnerInvitesUpToTheLimit(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)

	// Un correo que ya tiene cuenta (aquí, en otro cliente) choca con la unicidad.
	_, err := invite(database, data.clientA, data.ownerA, "beto@b.example", "Beto")
	if !db.IsUniqueViolation(err, "users_email_unique") {
		t.Errorf("invitar un correo ya registrado debía chocar con users_email_unique: %v", err)
	}

	// El cliente A admite 2 usuarios adicionales y ya tiene a Luis: cabe una más.
	eva, err := invite(database, data.clientA, data.ownerA, "eva@a.example", "Eva")
	if err != nil {
		t.Fatalf("la titular debía poder invitar a su segundo usuario adicional: %v", err)
	}
	const created = `
		SELECT
			client_id = $2
			AND status = 'invited'
			AND NOT is_client_owner
			AND NOT is_superadmin
			AND password_hash IS NULL
			AND name = 'Eva'
		FROM users
		WHERE id = $1`
	if !ownerValue[bool](t, database, created, eva, data.clientA) {
		t.Errorf("la usuaria invitada no quedó como se esperaba")
	}

	if _, err := invite(database, data.clientA, data.ownerA, "ivan@a.example", "Iván"); sqlState(err) != stateLimitReached {
		t.Errorf("el tercer usuario adicional debía rechazarse por el límite (KT001) y devolvió: %v", err)
	}
	if got := ownerValue[int](t, database, `SELECT count(*) FROM users WHERE client_id = $1`, data.clientA); got != 3 {
		t.Errorf("el cliente A debía quedarse con 3 usuarios y tiene %d", got)
	}

	// Un usuario desactivado deja de contar para el límite.
	ownerExec(t, database, `UPDATE users SET status = 'disabled' WHERE id = $1`, data.memberA)
	if _, err := invite(database, data.clientA, data.ownerA, "ivan@a.example", "Iván"); err != nil {
		t.Errorf("con un usuario desactivado debía caber otro: %v", err)
	}

	// Con el límite en cero no cabe nadie, y el otro cliente no se ve afectado por nada de esto.
	ownerExec(t, database, `UPDATE clients SET max_extra_users = 0 WHERE id = $1`, data.clientB)
	if _, err := invite(database, data.clientB, data.ownerB, "nadie@b.example", "Nadie"); sqlState(err) != stateLimitReached {
		t.Errorf("con límite cero la invitación debía rechazarse (KT001) y devolvió: %v", err)
	}
	if got := ownerValue[int](t, database, `SELECT count(*) FROM users WHERE client_id = $1`, data.clientB); got != 1 {
		t.Errorf("el cliente B debía seguir con 1 usuario y tiene %d", got)
	}
}

// TestOwnerIssuesInvitationOnlyForInvitedUsers comprueba que el titular puede dejar un enlace
// de invitación a quien todavía no la acepta, y nunca a una cuenta que ya tiene credenciales.
func TestOwnerIssuesInvitationOnlyForInvitedUsers(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)
	seedCredentials(t, database, data)

	const issue = `SELECT konto_owner_issue_invitation($1, $2, now() + interval '2 days', now())`
	first, second := make([]byte, 32), make([]byte, 32)
	first[0], second[0] = 1, 2

	eva, err := invite(database, data.clientA, data.ownerA, "eva@a.example", "Eva")
	if err != nil {
		t.Fatal(err)
	}
	for _, hash := range [][]byte{first, second} {
		if _, err := run(database, data.clientA, data.ownerA, issue, eva, hash); err != nil {
			t.Fatalf("la titular debía poder dejar la invitación: %v", err)
		}
	}
	// Reenviar anula el enlace anterior: solo queda el último.
	const pending = `
		SELECT array_agg(token_hash ORDER BY created_at)
		FROM auth_tokens
		WHERE user_id = $1
		  AND kind = 'invitation'
		  AND used_at IS NULL`
	if got := ownerValue[[][]byte](t, database, pending, eva); len(got) != 1 || !slices.Equal(got[0], second) {
		t.Errorf("debía quedar solo el último enlace de invitación: %x", got)
	}

	rejected := map[string]struct {
		user  string
		hash  []byte
		state string
	}{
		"un usuario activo (tendría un enlace a su cuenta)": {data.memberA, first, stateWrongStatus},
		"la propia titular":                         {data.ownerA, first, stateWrongStatus},
		"un superadministrador invitado al cliente": {data.superadmin, first, stateWrongStatus},
		"un usuario de otro cliente":                {data.ownerB, first, stateNoSuchUser},
		"un usuario que no existe":                  {"33333333-3333-4333-8333-333333333333", first, stateNoSuchUser},
		"un hash con otra forma":                    {eva, []byte{1, 2, 3}, "22023"},
	}
	// Un superadministrador que pertenece al cliente y que todavía no acepta su invitación:
	// su cuenta es de la plataforma, y su enlace no lo pone el titular.
	ownerExec(t, database, `UPDATE users SET client_id = $1, status = 'invited' WHERE id = $2`, data.clientA, data.superadmin)
	before := credentialSnapshot(t, database, data.memberA)
	for name, attempt := range rejected {
		_, err := run(database, data.clientA, data.ownerA, issue, attempt.user, attempt.hash)
		if sqlState(err) != attempt.state {
			t.Errorf("%s: debía rechazarse con %s y devolvió: %v", name, attempt.state, err)
		}
	}
	if after := credentialSnapshot(t, database, data.memberA); after != before {
		t.Errorf("un rechazo cambió las credenciales de un usuario activo")
	}
}

// TestOwnerRevokesAndRestoresAccess comprueba la baja de la sección 6.3 hecha por el titular:
// el usuario queda desactivado, sin sesiones, sin dispositivos recordados y sin enlaces; su
// contraseña y sus dos pasos no se tocan, y al restaurarlo vuelve a entrar con ellos.
func TestOwnerRevokesAndRestoresAccess(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)
	seedCredentials(t, database, data)

	const revoke = `SELECT konto_owner_revoke_access($1, '2026-12-14 18:00:00+00')`
	const restore = `SELECT konto_owner_restore_access($1)`
	const untouched = `
		SELECT password_hash || ':' || encode(totp_secret_enc, 'hex') || ':' || totp_enabled::text
		FROM users
		WHERE id = $1`
	secrets := ownerValue[string](t, database, untouched, data.memberA)

	var closed int
	if err := call(database, data.clientA, data.ownerA, &closed, revoke, data.memberA); err != nil {
		t.Fatalf("la titular debía poder revocar el acceso de su usuario: %v", err)
	}
	if closed != 1 {
		t.Errorf("debía cerrarse la sesión del usuario: cerró %d", closed)
	}
	checks := map[string]string{
		"el usuario debía quedar desactivado": `
			SELECT status = 'disabled' FROM users WHERE id = $1`,
		"debía quedar la marca de que lo revocó la titular": `
			SELECT revoked_by_owner FROM users WHERE id = $1`,
		"sus sesiones debían quedar cerradas a la hora indicada": `
			SELECT bool_and(revoked_at = '2026-12-14 18:00:00+00') FROM sessions WHERE user_id = $1`,
		"sus dispositivos recordados debían olvidarse": `
			SELECT count(*) = 0 FROM trusted_devices WHERE user_id = $1`,
		"sus enlaces pendientes debían anularse": `
			SELECT count(*) = 0 FROM auth_tokens WHERE user_id = $1 AND used_at IS NULL`,
		"sus códigos de recuperación no se tocan": `
			SELECT count(*) = 1 FROM user_recovery_codes WHERE user_id = $1`,
	}
	for message, query := range checks {
		if !ownerValue[bool](t, database, query, data.memberA) {
			t.Error(message)
		}
	}
	if got := ownerValue[string](t, database, untouched, data.memberA); got != secrets {
		t.Errorf("revocar el acceso no debía tocar la contraseña ni los dos pasos")
	}
	// Las sesiones de los demás siguen abiertas.
	if got := ownerValue[int](t, database, `SELECT count(*) FROM sessions WHERE revoked_at IS NULL`); got != 3 {
		t.Errorf("debían seguir abiertas las 3 sesiones de los demás usuarios y hay %d", got)
	}

	// A quién no se le puede revocar.
	ownerExec(t, database, `UPDATE users SET client_id = $1 WHERE id = $2`, data.clientA, data.superadmin)
	rejected := map[string]struct {
		user  string
		state string
	}{
		"quien ya lo tiene revocado":          {data.memberA, stateWrongStatus},
		"la propia titular":                   {data.ownerA, stateWrongStatus},
		"un superadministrador del cliente":   {data.superadmin, stateWrongStatus},
		"un usuario de otro cliente":          {data.ownerB, stateNoSuchUser},
		"un usuario que no existe en la base": {"33333333-3333-4333-8333-333333333333", stateNoSuchUser},
	}
	for name, attempt := range rejected {
		_, err := run(database, data.clientA, data.ownerA, revoke, attempt.user)
		if sqlState(err) != attempt.state {
			t.Errorf("revocar a %s debía rechazarse con %s y devolvió: %v", name, attempt.state, err)
		}
	}
	if got := ownerValue[int](t, database, `SELECT count(*) FROM sessions WHERE revoked_at IS NULL`); got != 3 {
		t.Errorf("un rechazo cerró sesiones: quedan %d abiertas", got)
	}

	// Restaurar: quien ya tenía contraseña vuelve a «activo», con sus mismas credenciales.
	var status string
	if err := call(database, data.clientA, data.ownerA, &status, restore, data.memberA); err != nil || status != "active" {
		t.Fatalf("restaurar a quien tenía contraseña debía dejarlo activo: %q, error: %v", status, err)
	}
	if got := ownerValue[string](t, database, untouched, data.memberA); got != secrets {
		t.Errorf("restaurar el acceso no debía tocar la contraseña ni los dos pasos")
	}
	if ownerValue[bool](t, database, `SELECT revoked_by_owner FROM users WHERE id = $1`, data.memberA) {
		t.Errorf("al restaurar debía quitarse la marca de la revocación")
	}

	// Sin la hora no se revoca: las sesiones se contarían como cerradas y seguirían abiertas.
	if _, err := run(database, data.clientA, data.ownerA, `SELECT konto_owner_revoke_access($1, NULL)`, data.memberA); sqlState(err) != "22023" {
		t.Errorf("revocar sin la hora debía rechazarse (22023) y devolvió: %v", err)
	}

	// A quien desactivó la plataforma (sin la marca) la titular no lo restaura.
	ownerExec(t, database, `UPDATE users SET status = 'disabled' WHERE id = $1`, data.memberA)
	if _, err := run(database, data.clientA, data.ownerA, restore, data.memberA); sqlState(err) != stateDisabledByPlatform {
		t.Errorf("restaurar a quien desactivó la plataforma debía rechazarse (KT004) y devolvió: %v", err)
	}
	if got := ownerValue[string](t, database, `SELECT status FROM users WHERE id = $1`, data.memberA); got != "disabled" {
		t.Errorf("el usuario desactivado por la plataforma debía seguir así y quedó %q", got)
	}
	ownerExec(t, database, `UPDATE users SET status = 'active' WHERE id = $1`, data.memberA)

	// La marca solo puede estar en un usuario desactivado.
	if _, err := database.Owner.Pool().Exec(context.Background(), `UPDATE users SET revoked_by_owner = true WHERE id = $1`, data.memberA); sqlState(err) != "23514" {
		t.Errorf("la marca en un usuario activo debía rechazarse (23514) y devolvió: %v", err)
	}

	for name, user := range map[string]string{"quien no lo tiene revocado": data.memberA, "la propia titular": data.ownerA} {
		if _, err := run(database, data.clientA, data.ownerA, restore, user); sqlState(err) != stateWrongStatus {
			t.Errorf("restaurar a %s debía rechazarse (KT003) y devolvió: %v", name, err)
		}
	}
	if _, err := run(database, data.clientA, data.ownerA, restore, data.ownerB); sqlState(err) != stateNoSuchUser {
		t.Errorf("restaurar a un usuario de otro cliente debía rechazarse (KT002) y devolvió: %v", err)
	}
}

// TestOwnerRestoreRespectsLimit comprueba que restaurar el acceso cuenta para el límite de
// usuarios adicionales, y que quien nunca aceptó su invitación vuelve a «invitado».
func TestOwnerRestoreRespectsLimit(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)

	const revoke = `SELECT konto_owner_revoke_access($1, now())`
	const restore = `SELECT konto_owner_restore_access($1)`

	// Luis sale y entran Eva e Iván: el cliente queda lleno (2 adicionales).
	if _, err := run(database, data.clientA, data.ownerA, revoke, data.memberA); err != nil {
		t.Fatal(err)
	}
	eva, err := invite(database, data.clientA, data.ownerA, "eva@a.example", "Eva")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := invite(database, data.clientA, data.ownerA, "ivan@a.example", "Iván"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(database, data.clientA, data.ownerA, restore, data.memberA); sqlState(err) != stateLimitReached {
		t.Errorf("restaurar con el cliente lleno debía rechazarse (KT001) y devolvió: %v", err)
	}
	if got := ownerValue[string](t, database, `SELECT status FROM users WHERE id = $1`, data.memberA); got != "disabled" {
		t.Errorf("el usuario debía seguir desactivado y quedó %q", got)
	}

	// Al revocar a Eva, que nunca aceptó, se libera un lugar y Luis ya cabe.
	if _, err := run(database, data.clientA, data.ownerA, revoke, eva); err != nil {
		t.Fatalf("debía poder revocarse a una usuaria invitada: %v", err)
	}
	var status string
	if err := call(database, data.clientA, data.ownerA, &status, restore, data.memberA); err != nil || status != "active" {
		t.Errorf("con un lugar libre el usuario debía restaurarse: %q, error: %v", status, err)
	}

	// Eva no cabe de vuelta; con más lugar vuelve a «invitada», porque no tiene contraseña.
	if _, err := run(database, data.clientA, data.ownerA, restore, eva); sqlState(err) != stateLimitReached {
		t.Errorf("restaurar a Eva con el cliente lleno debía rechazarse (KT001) y devolvió: %v", err)
	}
	ownerExec(t, database, `UPDATE clients SET max_extra_users = 3 WHERE id = $1`, data.clientA)
	if err := call(database, data.clientA, data.ownerA, &status, restore, eva); err != nil || status != "invited" {
		t.Errorf("quien nunca aceptó su invitación debía volver a «invitado»: %q, error: %v", status, err)
	}
}

// TestOwnerSetsRequireTwoFactor comprueba que el titular activa y desactiva la exigencia de
// dos pasos de su cliente, y solo del suyo; y que para activarla necesita tener los suyos
// (D-036).
func TestOwnerSetsRequireTwoFactor(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)

	const set = `SELECT konto_owner_set_require_2fa($1)`
	var previous bool
	if err := call(database, data.clientA, data.ownerA, &previous, set, true); sqlState(err) != "KT005" {
		t.Fatalf("sin sus dos pasos, la titular no debía poder exigirlos (KT005): %v", err)
	}
	if ownerValue[bool](t, database, `SELECT require_2fa FROM clients WHERE id = $1`, data.clientA) {
		t.Fatal("el rechazo no debía cambiar el cliente")
	}
	if err := call(database, data.clientA, data.ownerA, &previous, set, false); err != nil {
		t.Errorf("quitar la exigencia no pide nada: %v", err)
	}
	ownerExec(t, database, `UPDATE users SET totp_secret_enc = '\x00', totp_enabled = true WHERE id = $1`, data.ownerA)

	steps := []struct {
		value    bool
		previous bool
	}{{true, false}, {true, true}, {false, true}, {true, false}}
	for _, step := range steps {
		var previous bool
		if err := call(database, data.clientA, data.ownerA, &previous, set, step.value); err != nil {
			t.Fatalf("la titular debía poder cambiar la exigencia de dos pasos: %v", err)
		}
		if previous != step.previous {
			t.Errorf("al poner %v debía devolver el valor anterior %v y devolvió %v", step.value, step.previous, previous)
		}
		if got := ownerValue[bool](t, database, `SELECT require_2fa FROM clients WHERE id = $1`, data.clientA); got != step.value {
			t.Errorf("el cliente A debía quedar con require_2fa = %v", step.value)
		}
	}
	if ownerValue[bool](t, database, `SELECT require_2fa FROM clients WHERE id = $1`, data.clientB) {
		t.Errorf("el cliente B no debía cambiar")
	}

	// La fila del cliente se lee con el alcance de cualquiera de sus usuarios.
	var required bool
	if err := call(database, data.clientA, data.memberA, &required, `SELECT require_2fa FROM clients`); err != nil || !required {
		t.Errorf("el usuario debía leer la exigencia de su cliente: %v, error: %v", required, err)
	}
}

// TestUserScopeLeavesOnlyItsOwnTrail comprueba lo que una petición con alcance de usuario
// puede dejar escrito en las tablas del sistema: intentos de acceso y registros de bitácora
// propios, y correos en la cola; nada de eso lo puede leer ni modificar después.
func TestUserScopeLeavesOnlyItsOwnTrail(t *testing.T) {
	database := testdb.New(t)
	data := seed(t, database)

	const attempt = `
		INSERT INTO login_attempts (kind, email, user_id, success)
		VALUES ('password', 'ana@a.example', $1, false)`
	if _, err := run(database, data.clientA, data.ownerA, attempt, data.ownerA); err != nil {
		t.Errorf("un usuario debía poder anotar su propio intento fallido: %v", err)
	}
	for name, user := range map[string]any{"otro usuario": data.memberA, "nadie": nil} {
		if _, err := run(database, data.clientA, data.ownerA, attempt, user); sqlState(err) != stateDenied {
			t.Errorf("anotar un intento a nombre de %s debía rechazarse (42501) y devolvió: %v", name, err)
		}
	}

	const mail = `
		INSERT INTO email_outbox (to_email, subject_enc, body_html_enc, body_text_enc, kind, status)
		VALUES ('luis@a.example', '\x01', '\x02', '\x03', 'invitation', $1)`
	if _, err := run(database, data.clientA, data.ownerA, mail, "pending"); err != nil {
		t.Errorf("una petición con sesión debía poder encolar un correo: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, mail, "sent"); sqlState(err) != stateDenied {
		t.Errorf("encolar un correo ya marcado como enviado debía rechazarse (42501) y devolvió: %v", err)
	}

	const record = `
		INSERT INTO audit_log (client_id, space_id, user_id, action)
		VALUES ($1, $2, $3, 'auth.password_changed')`
	if _, err := run(database, data.clientA, data.ownerA, record, data.clientA, nil, data.ownerA); err != nil {
		t.Errorf("un usuario debía poder dejar su propio registro de bitácora: %v", err)
	}
	const space = "44444444-4444-4444-8444-444444444444"
	forged := map[string][]any{
		"a nombre de otro usuario":    {data.clientA, nil, data.memberA},
		"en otro cliente":             {data.clientB, nil, data.ownerA},
		"sin cliente":                 {nil, nil, data.ownerA},
		"sin usuario":                 {data.clientA, nil, nil},
		"en un espacio que no existe": {data.clientA, space, data.ownerA},
	}
	for name, arguments := range forged {
		if _, err := run(database, data.clientA, data.ownerA, record, arguments...); sqlState(err) != stateDenied {
			t.Errorf("un registro de bitácora %s debía rechazarse (42501) y devolvió: %v", name, err)
		}
	}
	// El superadministrador sin cliente deja los suyos sin cliente.
	if _, err := run(database, "", data.superadmin, record, nil, nil, data.superadmin); err != nil {
		t.Errorf("un superadministrador sin cliente debía poder dejar su registro: %v", err)
	}

	// Lo escrito existe, pero con alcance de usuario no se lee, ni se modifica, ni se borra.
	for table, want := range map[string]int{"login_attempts": 1, "email_outbox": 1, "audit_log": 2} {
		query := "SELECT count(*) FROM " + pgx.Identifier{table}.Sanitize()
		if got := ownerValue[int](t, database, query); got != want {
			t.Errorf("en %s debían quedar %d fila(s) y hay %d", table, want, got)
		}
	}
	err := asUser(database, data.clientA, data.ownerA, func(tx pgx.Tx) error {
		for _, table := range []string{"login_attempts", "email_outbox", "audit_log"} {
			if got := countRows(t, tx, table); got != 0 {
				t.Errorf("con alcance de usuario se leen %d fila(s) de %s", got, table)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	silent := []string{
		`UPDATE login_attempts SET success = true`,
		`UPDATE email_outbox SET to_email = 'intruso@example.test', status = 'pending'`,
	}
	for _, statement := range silent {
		affected, err := run(database, data.clientA, data.ownerA, statement)
		if err != nil || affected != 0 {
			t.Errorf("%s\n\tno debía tocar ninguna fila: %d fila(s), error: %v", statement, affected, err)
		}
	}
}

// TestSecurityDefinerFunctionsAreLockedDown comprueba, sobre el esquema completo, que toda
// función que corre con los permisos del dueño (SECURITY DEFINER) fija su search_path y no
// la puede ejecutar cualquiera, y que toda vista es una barrera de seguridad. Si una
// migración futura agrega una función o una vista y olvida alguna de las dos cosas, esta
// prueba lo detecta.
func TestSecurityDefinerFunctionsAreLockedDown(t *testing.T) {
	database := testdb.New(t)
	ctx := context.Background()

	const functions = `
		SELECT
			p.oid::regprocedure::text,
			EXISTS (
				SELECT 1
				FROM unnest(coalesce(p.proconfig, '{}')) AS setting
				WHERE setting LIKE 'search_path=%'
			) AS fixes_search_path,
			has_function_privilege('public', p.oid, 'EXECUTE') AS open_to_public
		FROM pg_proc p
		JOIN pg_namespace n
			ON n.oid = p.pronamespace
		WHERE n.nspname = 'public'
		  AND p.prosecdef
		ORDER BY 1`
	rows, err := database.Owner.Pool().Query(ctx, functions)
	if err != nil {
		t.Fatalf("no se pudieron listar las funciones: %v", err)
	}
	found := 0
	for rows.Next() {
		var name string
		var fixesPath, open bool
		if err := rows.Scan(&name, &fixesPath, &open); err != nil {
			t.Fatal(err)
		}
		found++
		if !fixesPath {
			t.Errorf("la función %s es SECURITY DEFINER y no fija search_path", name)
		}
		if open {
			t.Errorf("la función %s es SECURITY DEFINER y la puede ejecutar PUBLIC", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if found < 7 {
		t.Errorf("se esperaban al menos las 6 funciones del titular (migración 0002) y la del rol en un espacio (0004), y se encontraron %d", found)
	}

	const views = `
		SELECT c.relname::text
		FROM pg_class c
		JOIN pg_namespace n
			ON n.oid = c.relnamespace
		WHERE n.nspname = 'public'
		  AND c.relkind = 'v'
		  AND NOT coalesce(c.reloptions, '{}') @> ARRAY['security_barrier=true']
		ORDER BY 1`
	open, err := pgxCollectStrings(ctx, database, views)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 0 {
		t.Errorf("estas vistas no tienen security_barrier: %v", open)
	}
}

// TestFunctionsFixTheirSearchPath comprueba que toda función del esquema que resuelve nombres
// al ejecutarse (las de plpgsql y las de SQL con el cuerpo como texto) fija su search_path,
// corra como el dueño o como quien la llama. Sin él, un disparador resolvería «regclass» o el
// nombre de otra función en los esquemas que eligiera la sesión que lo dispara, los
// temporales incluidos (D-035). Las funciones de SQL con cuerpo estándar (RETURN …) quedan
// fuera: sus nombres se resuelven al crearlas.
func TestFunctionsFixTheirSearchPath(t *testing.T) {
	database := testdb.New(t)
	const query = `
		SELECT p.oid::regprocedure::text
		FROM pg_proc p
		JOIN pg_namespace n
			ON n.oid = p.pronamespace
		JOIN pg_language l
			ON l.oid = p.prolang
		WHERE n.nspname = 'public'
		  AND (l.lanname = 'plpgsql' OR (l.lanname = 'sql' AND p.prosqlbody IS NULL))
		  AND NOT EXISTS (
			  SELECT 1
			  FROM unnest(coalesce(p.proconfig, '{}')) AS setting
			  WHERE setting LIKE 'search_path=%'
		  )
		  AND NOT EXISTS (
			  SELECT 1
			  FROM pg_depend d
			  WHERE d.objid = p.oid
			    AND d.deptype = 'e'
		  )
		ORDER BY 1`
	open, err := pgxCollectStrings(context.Background(), database, query)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 0 {
		t.Errorf("estas funciones no fijan su search_path: %v", open)
	}

	// Y sí hay funciones que revisar: los disparadores de guarda están entre ellas.
	const guards = `
		SELECT count(*)
		FROM pg_proc p
		JOIN pg_namespace n
			ON n.oid = p.pronamespace
		WHERE n.nspname = 'public'
		  AND p.proname IN ('users_guard_identity', 'spaces_guard_client_owner_fields', 'set_row_actor', 'set_updated_at', 'users_keep_client')
		  AND EXISTS (
			  SELECT 1
			  FROM unnest(coalesce(p.proconfig, '{}')) AS setting
			  WHERE setting = 'search_path=pg_catalog, public, pg_temp'
		  )`
	if got := ownerValue[int](t, database, guards); got != 5 {
		t.Errorf("los 5 disparadores debían fijar search_path = pg_catalog, public, pg_temp y lo fijan %d", got)
	}
}

// pgxCollectStrings corre con el rol dueño una consulta de una sola columna de texto.
func pgxCollectStrings(ctx context.Context, database *testdb.Database, query string) ([]string, error) {
	rows, err := database.Owner.Pool().Query(ctx, query)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

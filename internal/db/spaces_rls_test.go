package db_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/testdb"
)

// Pruebas de las reglas de los espacios que viven en la base (migración 0004, D-031): quién
// tiene qué rol, qué ve y qué puede cambiar cada quien, con consultas escritas a mano y el rol
// de la aplicación. La aplicación revisa lo mismo en internal/spaces; aquí se comprueba que la
// base no depende de que la aplicación lo haga bien.

// Códigos de error que devuelven las reglas de los espacios.
const (
	stateForeignKey = "23503"
	stateUnique     = "23505"
	stateCheck      = "23514"
)

// spaceFixture son los datos de las pruebas de espacios: los de seed y, además, los espacios
// de los dos clientes con sus miembros.
type spaceFixture struct {
	fixture
	// carla es usuaria del cliente A y Titular, por rol, del espacio «Negocio».
	carla string
	// home («Casa») y business («Negocio») son espacios en uso del cliente A; archived
	// («Viejo») es un espacio archivado del mismo cliente.
	home     string
	business string
	archived string
	// foreign («Casa B») es un espacio del cliente B.
	foreign string
}

// seedSpaces prepara, con el rol dueño, los espacios y sus miembros:
//
//	Ana   titular del cliente A: Titular de todos sus espacios, sin fila de miembro.
//	Luis  Editor en «Casa», Lector en «Negocio» y Editor en «Viejo» (archivado).
//	Carla Titular en «Negocio»; sin rol en «Casa».
//	Beto  titular del cliente B: Titular de «Casa B».
//
// Cada espacio tiene la persona de su titular y «Casa», además, una persona sin usuario.
func seedSpaces(t *testing.T, database *testdb.Database) spaceFixture {
	t.Helper()
	data := spaceFixture{fixture: seed(t, database)}

	const insertUser = `
		INSERT INTO users (
			client_id,
			email,
			name,
			status,
			password_hash
		)
		VALUES ($1, 'carla@a.example', 'Carla', 'active', 'hash-sintetico-de-carla')
		RETURNING id`
	data.carla = ownerValue[string](t, database, insertUser, data.clientA)

	const insertSpace = `
		INSERT INTO spaces (
			client_id,
			name,
			archived_at
		)
		VALUES ($1, $2, CASE WHEN $3 THEN now() END)
		RETURNING id`
	data.home = ownerValue[string](t, database, insertSpace, data.clientA, "Casa", false)
	data.business = ownerValue[string](t, database, insertSpace, data.clientA, "Negocio", false)
	data.archived = ownerValue[string](t, database, insertSpace, data.clientA, "Viejo", true)
	data.foreign = ownerValue[string](t, database, insertSpace, data.clientB, "Casa B", false)

	const insertMember = `
		INSERT INTO space_members (
			space_id,
			user_id,
			client_id,
			role
		)
		VALUES ($1, $2, $3, $4)`
	ownerExec(t, database, insertMember, data.home, data.memberA, data.clientA, "editor")
	ownerExec(t, database, insertMember, data.business, data.memberA, data.clientA, "viewer")
	ownerExec(t, database, insertMember, data.archived, data.memberA, data.clientA, "editor")
	ownerExec(t, database, insertMember, data.business, data.carla, data.clientA, "owner")

	const insertPerson = `
		INSERT INTO people (
			client_id,
			space_id,
			name,
			user_id,
			color
		)
		VALUES ($1, $2, $3, $4, 'blue')`
	ownerExec(t, database, insertPerson, data.clientA, data.home, "Ana", data.ownerA)
	ownerExec(t, database, insertPerson, data.clientA, data.home, "Hijo", nil)
	ownerExec(t, database, insertPerson, data.clientA, data.business, "Ana", data.ownerA)
	ownerExec(t, database, insertPerson, data.clientA, data.archived, "Ana", data.ownerA)
	ownerExec(t, database, insertPerson, data.clientB, data.foreign, "Beto", data.ownerB)
	return data
}

// roleIn devuelve el rol efectivo que la base le da al usuario del alcance en un espacio, o
// vacío si no tiene ninguno.
func roleIn(t *testing.T, database *testdb.Database, clientID string, userID string, space string) string {
	t.Helper()
	var role string
	const query = `SELECT coalesce(konto_space_role($1), '')`
	if err := call(database, clientID, userID, &role, query, space); err != nil {
		t.Fatalf("no se pudo consultar el rol: %v", err)
	}
	return role
}

// visible cuenta las filas de una tabla que ve el usuario del alcance.
func visible(t *testing.T, database *testdb.Database, clientID string, userID string, table string) int {
	t.Helper()
	var count int
	query := "SELECT count(*) FROM " + pgx.Identifier{table}.Sanitize()
	if err := call(database, clientID, userID, &count, query); err != nil {
		t.Fatalf("no se pudo contar %s: %v", table, err)
	}
	return count
}

// TestSpaceRole comprueba la función que define el rol efectivo (sección 6.2): el titular del
// cliente es Titular de todos los espacios de su cliente, los demás tienen el rol que se les
// dio, y sin rol no hay nada. También los casos en que nadie debe tener rol.
func TestSpaceRole(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	data := seedSpaces(t, database)

	cases := []struct {
		name   string
		client string
		user   string
		space  string
		want   string
	}{
		{"la titular del cliente, en un espacio suyo", data.clientA, data.ownerA, data.home, "owner"},
		{"la titular del cliente, en otro espacio suyo", data.clientA, data.ownerA, data.business, "owner"},
		{"la titular del cliente, en un espacio archivado", data.clientA, data.ownerA, data.archived, "owner"},
		{"la titular del cliente, en un espacio de otro cliente", data.clientA, data.ownerA, data.foreign, ""},
		{"un Editor, en su espacio", data.clientA, data.memberA, data.home, "editor"},
		{"el mismo usuario, Lector en otro espacio", data.clientA, data.memberA, data.business, "viewer"},
		{"un miembro, en un espacio archivado", data.clientA, data.memberA, data.archived, ""},
		{"un usuario de otro cliente", data.clientA, data.memberA, data.foreign, ""},
		{"una Titular por rol, en su espacio", data.clientA, data.carla, data.business, "owner"},
		{"la misma usuaria, sin rol en otro espacio de su cliente", data.clientA, data.carla, data.home, ""},
		{"el titular de otro cliente, en su espacio", data.clientB, data.ownerB, data.foreign, "owner"},
		{"el titular de otro cliente, en un espacio ajeno", data.clientB, data.ownerB, data.home, ""},
		{"un superadministrador sin cliente", "", data.superadmin, data.home, ""},
		{"un alcance con el cliente de otro", data.clientB, data.ownerA, data.home, ""},
		{"un alcance con el cliente de otro, en un espacio de ese cliente", data.clientB, data.ownerA, data.foreign, ""},
		{"un espacio que no existe", data.clientA, data.ownerA, "11111111-1111-4111-8111-111111111111", ""},
	}
	for _, test := range cases {
		if got := roleIn(t, database, test.client, test.user, test.space); got != test.want {
			t.Errorf("%s: se esperaba el rol %q y la base da %q", test.name, test.want, got)
		}
	}

	// Con alcance de plataforma, o sin alcance, nadie tiene rol en ningún espacio.
	ctx := context.Background()
	for name, scope := range map[string]db.Scope{"de plataforma": db.PlatformScope(), "vacío": {}} {
		err := database.App.WithScope(ctx, scope, func(tx pgx.Tx) error {
			var role string
			const query = `SELECT coalesce(konto_space_role($1), '')`
			if err := tx.QueryRow(ctx, query, data.home).Scan(&role); err != nil {
				return err
			}
			if role != "" {
				t.Errorf("con alcance %s la base da el rol %q", name, role)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// Quien no está activo no tiene rol, aunque conserve su fila de miembro.
	const setStatus = `
		UPDATE users
		SET status = $2
		WHERE id = $1`
	for _, status := range []string{"disabled", "invited"} {
		ownerExec(t, database, setStatus, data.memberA, status)
		if got := roleIn(t, database, data.clientA, data.memberA, data.home); got != "" {
			t.Errorf("un usuario en estado %q conserva el rol %q", status, got)
		}
	}
	ownerExec(t, database, setStatus, data.memberA, "active")
	if got := roleIn(t, database, data.clientA, data.memberA, data.home); got != "editor" {
		t.Errorf("al volver a estar activo debía recuperar su rol y tiene %q", got)
	}

	// Quien está obligado a tener la verificación en dos pasos y no la tiene activa se queda
	// sin rol hasta activarla: cuando su cliente la exige (también su titular) y cuando es
	// superadministrador.
	const requireTwoFactor = `
		UPDATE clients
		SET require_2fa = $2
		WHERE id = $1`
	const enableTwoFactor = `
		UPDATE users
		SET
			totp_secret_enc = '\x01',
			totp_enabled = true
		WHERE id = $1`
	ownerExec(t, database, requireTwoFactor, data.clientA, true)
	for name, user := range map[string]string{"la titular": data.ownerA, "un Editor": data.memberA} {
		if got := roleIn(t, database, data.clientA, user, data.home); got != "" {
			t.Errorf("con los dos pasos exigidos y sin activarlos, %s conserva el rol %q", name, got)
		}
	}
	if got := visible(t, database, data.clientA, data.memberA, "spaces"); got != 0 {
		t.Errorf("sin los dos pasos exigidos, un miembro no debía ver ningún espacio y ve %d", got)
	}
	ownerExec(t, database, enableTwoFactor, data.memberA)
	if got := roleIn(t, database, data.clientA, data.memberA, data.home); got != "editor" {
		t.Errorf("al activar los dos pasos debía recuperar su rol y tiene %q", got)
	}
	if got := roleIn(t, database, data.clientA, data.ownerA, data.home); got != "" {
		t.Errorf("la titular sigue sin los dos pasos y tiene el rol %q", got)
	}
	ownerExec(t, database, requireTwoFactor, data.clientA, false)
	if got := roleIn(t, database, data.clientA, data.ownerA, data.home); got != "owner" {
		t.Errorf("sin la exigencia, la titular debía recuperar su rol y tiene %q", got)
	}
	// Un superadministrador que además es usuario de un cliente siempre está obligado.
	const makeSuperadmin = `
		UPDATE users
		SET is_superadmin = true
		WHERE id = $1`
	ownerExec(t, database, makeSuperadmin, data.carla)
	if got := roleIn(t, database, data.clientA, data.carla, data.business); got != "" {
		t.Errorf("una superadministradora sin dos pasos conserva el rol %q", got)
	}
	ownerExec(t, database, enableTwoFactor, data.carla)
	if got := roleIn(t, database, data.clientA, data.carla, data.business); got != "owner" {
		t.Errorf("con los dos pasos activos debía recuperar su rol y tiene %q", got)
	}

	// Con el cliente suspendido nadie tiene rol, ni su titular.
	const suspend = `
		UPDATE clients
		SET status = 'suspended'
		WHERE id = $1`
	ownerExec(t, database, suspend, data.clientA)
	for name, user := range map[string]string{"la titular": data.ownerA, "un miembro": data.memberA} {
		if got := roleIn(t, database, data.clientA, user, data.home); got != "" {
			t.Errorf("con el cliente suspendido, %s conserva el rol %q", name, got)
		}
	}
}

// TestSpacesAreVisibleOnlyWithRole comprueba que cada quien ve solo los espacios donde tiene
// rol, con sus personas, y de los miembros lo que le toca: el Titular la lista completa y los
// demás su propia fila. La plataforma no ve ningún espacio.
func TestSpacesAreVisibleOnlyWithRole(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	data := seedSpaces(t, database)
	ctx := context.Background()

	cases := []struct {
		name    string
		client  string
		user    string
		spaces  int
		members int
		people  int
	}{
		// Ana ve sus tres espacios (también el archivado), todas las filas de miembros y las personas.
		{"Ana (titular del cliente A)", data.clientA, data.ownerA, 3, 4, 4},
		// Luis ve «Casa» y «Negocio» (no el archivado), sus dos filas de miembro y las personas de los dos.
		{"Luis (Editor y Lector)", data.clientA, data.memberA, 2, 2, 3},
		// Carla ve «Negocio», sus dos miembros (es Titular) y su persona.
		{"Carla (Titular de «Negocio»)", data.clientA, data.carla, 1, 2, 1},
		{"Beto (titular del cliente B)", data.clientB, data.ownerB, 1, 0, 1},
		{"el superadministrador sin cliente", "", data.superadmin, 0, 0, 0},
		{"un alcance con el cliente de otro", data.clientB, data.ownerA, 0, 0, 0},
	}
	for _, test := range cases {
		for table, want := range map[string]int{"spaces": test.spaces, "space_members": test.members, "people": test.people} {
			if got := visible(t, database, test.client, test.user, table); got != want {
				t.Errorf("%s: en %s debía ver %d fila(s) y ve %d", test.name, table, want, got)
			}
		}
	}

	// Luis ve de «Negocio» solo su propia fila de miembro, no la de Carla.
	var others int
	const otherMembers = `
		SELECT count(*)
		FROM space_members
		WHERE user_id <> $1`
	if err := call(database, data.clientA, data.memberA, &others, otherMembers, data.memberA); err != nil {
		t.Fatal(err)
	}
	if others != 0 {
		t.Errorf("un Lector no debía ver a los demás miembros y ve %d", others)
	}

	// Buscar por identificador un espacio ajeno, o sus personas, tampoco devuelve nada.
	const bySpace = `
		SELECT
			(SELECT count(*) FROM spaces WHERE id = $1)
			+ (SELECT count(*) FROM people WHERE space_id = $1)
			+ (SELECT count(*) FROM space_members WHERE space_id = $1)`
	for name, probe := range map[string][3]string{
		"Carla, en un espacio de su cliente donde no tiene rol": {data.clientA, data.carla, data.home},
		"Luis, en el espacio archivado donde era miembro":       {data.clientA, data.memberA, data.archived},
		"Ana, en un espacio de otro cliente":                    {data.clientA, data.ownerA, data.foreign},
	} {
		var found int
		if err := call(database, probe[0], probe[1], &found, bySpace, probe[2]); err != nil {
			t.Fatal(err)
		}
		if found != 0 {
			t.Errorf("%s: no debía ver nada y ve %d fila(s)", name, found)
		}
	}

	// El alcance de plataforma no tiene excepción en estas tablas: ni las lee ni escribe en ellas.
	err := database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		for _, table := range []string{"spaces", "space_members", "people"} {
			if got := countRows(t, tx, table); got != 0 {
				t.Errorf("la plataforma ve %d fila(s) de %s y no debía ver ninguna", got, table)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		const insert = `
			INSERT INTO spaces (id, client_id, name, timezone)
			VALUES ($1, $2, 'De plataforma', 'America/Monterrey')`
		_, err := tx.Exec(ctx, insert, db.NewID(), data.clientA)
		return err
	})
	if sqlState(err) != stateDenied {
		t.Errorf("la plataforma no debía poder crear espacios: %v", err)
	}
}

// TestOnlyTheClientOwnerManagesSpaces comprueba quién crea, renombra y archiva espacios: solo
// el titular del cliente, y solo en su cliente. Un Titular de espacio cambia la zona horaria,
// y nadie mueve un espacio de cliente ni lo borra.
func TestOnlyTheClientOwnerManagesSpaces(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	data := seedSpaces(t, database)

	const insert = `
		INSERT INTO spaces (id, client_id, name, timezone)
		VALUES ($1, $2, $3, 'America/Monterrey')`
	created := db.NewID()
	if _, err := run(database, data.clientA, data.ownerA, insert, created, data.clientA, "Rancho"); err != nil {
		t.Fatalf("la titular del cliente debía poder crear un espacio: %v", err)
	}
	// La base anota quién lo creó, sin que la aplicación lo diga.
	const author = `
		SELECT count(*)
		FROM spaces
		WHERE id = $1
		  AND created_by = $2
		  AND updated_by = $2`
	if ownerValue[int](t, database, author, created, data.ownerA) != 1 {
		t.Error("el espacio debía quedar con su autora en created_by y updated_by")
	}
	if got := roleIn(t, database, data.clientA, data.ownerA, created); got != "owner" {
		t.Errorf("la titular debía ser Titular del espacio que acaba de crear y tiene %q", got)
	}

	denied := []struct {
		name   string
		client string
		user   string
		target string
	}{
		{"un Editor", data.clientA, data.memberA, data.clientA},
		{"una Titular de espacio que no es titular del cliente", data.clientA, data.carla, data.clientA},
		{"la titular, en otro cliente", data.clientA, data.ownerA, data.clientB},
		{"el titular de otro cliente", data.clientB, data.ownerB, data.clientA},
		{"un alcance con el cliente de otro", data.clientB, data.ownerA, data.clientB},
		{"el superadministrador sin cliente", "", data.superadmin, data.clientA},
	}
	for _, test := range denied {
		_, err := run(database, test.client, test.user, insert, db.NewID(), test.target, "Intruso")
		if sqlState(err) != stateDenied {
			t.Errorf("%s no debía poder crear un espacio: %v", test.name, err)
		}
	}

	// Un nombre repetido entre los espacios en uso del cliente se rechaza; el de uno archivado no.
	if _, err := run(database, data.clientA, data.ownerA, insert, db.NewID(), data.clientA, "CASA"); sqlState(err) != stateUnique {
		t.Errorf("un nombre repetido debía rechazarse: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, insert, db.NewID(), data.clientA, "viejo"); err != nil {
		t.Errorf("el nombre de un espacio archivado sí se puede volver a usar: %v", err)
	}

	const rename = `
		UPDATE spaces
		SET name = $2
		WHERE id = $1`
	const archive = `
		UPDATE spaces
		SET archived_at = now()
		WHERE id = $1`
	const restore = `
		UPDATE spaces
		SET archived_at = NULL
		WHERE id = $1`
	const setTimezone = `
		UPDATE spaces
		SET timezone = $2
		WHERE id = $1`

	// Carla es Titular de «Negocio»: cambia su zona horaria, pero no lo renombra ni lo archiva.
	if affected, err := run(database, data.clientA, data.carla, setTimezone, data.business, "America/Tijuana"); err != nil || affected != 1 {
		t.Errorf("una Titular de espacio debía poder cambiar la zona horaria: %d (error: %v)", affected, err)
	}
	if _, err := run(database, data.clientA, data.carla, rename, data.business, "De Carla"); sqlState(err) != stateDenied {
		t.Errorf("una Titular de espacio no debía poder renombrarlo: %v", err)
	}
	if _, err := run(database, data.clientA, data.carla, archive, data.business); sqlState(err) != stateDenied {
		t.Errorf("una Titular de espacio no debía poder archivarlo: %v", err)
	}
	// En un espacio donde no es Titular no cambia nada: la base ni siquiera encuentra la fila.
	for name, probe := range map[string][3]string{
		"Carla, sin rol en «Casa»":                 {data.clientA, data.carla, data.home},
		"Luis, Editor en «Casa»":                   {data.clientA, data.memberA, data.home},
		"Luis, Lector en «Negocio»":                {data.clientA, data.memberA, data.business},
		"Beto, titular de otro cliente, en «Casa»": {data.clientB, data.ownerB, data.home},
	} {
		affected, err := run(database, probe[0], probe[1], setTimezone, probe[2], "Europe/Madrid")
		if err != nil || affected != 0 {
			t.Errorf("%s no debía cambiar la zona horaria: %d (error: %v)", name, affected, err)
		}
	}

	// La titular del cliente sí renombra, archiva y restaura.
	for name, statement := range map[string]string{"renombrar": rename, "archivar": archive} {
		arguments := []any{data.business}
		if statement == rename {
			arguments = append(arguments, "Negocio familiar")
		}
		if affected, err := run(database, data.clientA, data.ownerA, statement, arguments...); err != nil || affected != 1 {
			t.Errorf("la titular del cliente debía poder %s el espacio: %d (error: %v)", name, affected, err)
		}
	}
	// Archivado, deja de existir para su Titular por rol y para sus miembros.
	for name, user := range map[string]string{"Carla": data.carla, "Luis": data.memberA} {
		if got := roleIn(t, database, data.clientA, user, data.business); got != "" {
			t.Errorf("%s conserva el rol %q en un espacio archivado", name, got)
		}
	}
	if affected, err := run(database, data.clientA, data.ownerA, restore, data.business); err != nil || affected != 1 {
		t.Errorf("la titular del cliente debía poder restaurar el espacio: %d (error: %v)", affected, err)
	}
	if got := roleIn(t, database, data.clientA, data.carla, data.business); got != "owner" {
		t.Errorf("al restaurar el espacio, su Titular por rol debía recuperarlo y tiene %q", got)
	}
	const final = `
		SELECT name || ' / ' || timezone
		FROM spaces
		WHERE id = $1`
	if got := ownerValue[string](t, database, final, data.business); got != "Negocio familiar / America/Tijuana" {
		t.Errorf("el espacio quedó como %q", got)
	}

	// Nadie mueve un espacio a otro cliente, cambia quién lo creó, ni lo borra: el rol de la
	// aplicación no tiene esos permisos.
	forbidden := map[string]string{
		"moverlo de cliente":     `UPDATE spaces SET client_id = '` + data.clientB + `' WHERE id = $1`,
		"cambiar quién lo creó":  `UPDATE spaces SET created_by = '` + data.memberA + `' WHERE id = $1`,
		"cambiar su moneda base": `UPDATE spaces SET base_currency = 'USD' WHERE id = $1`,
		"borrarlo":               `DELETE FROM spaces WHERE id = $1`,
	}
	for name, statement := range forbidden {
		if _, err := run(database, data.clientA, data.ownerA, statement, data.home); sqlState(err) != stateDenied {
			t.Errorf("%s debía fallar por permisos: %v", name, err)
		}
	}
}

// TestSpaceMembersRules comprueba quién administra a los miembros de un espacio: su Titular
// a los Editores y Lectores, y solo el titular del cliente da o quita el rol Titular.
func TestSpaceMembersRules(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	data := seedSpaces(t, database)

	// Dora es otra usuaria del cliente A, sin rol en ningún espacio.
	const insertUser = `
		INSERT INTO users (
			client_id,
			email,
			name,
			status,
			password_hash
		)
		VALUES ($1, 'dora@a.example', 'Dora', 'active', 'hash-sintetico-de-dora')
		RETURNING id`
	dora := ownerValue[string](t, database, insertUser, data.clientA)

	const add = `
		INSERT INTO space_members (space_id, user_id, client_id, role)
		VALUES ($1, $2, $3, $4)`
	const change = `
		UPDATE space_members
		SET role = $3
		WHERE space_id = $1
		  AND user_id = $2`
	const remove = `
		DELETE FROM space_members
		WHERE space_id = $1
		  AND user_id = $2`
	const currentRole = `
		SELECT coalesce((
			SELECT role
			FROM space_members
			WHERE space_id = $1
			  AND user_id = $2
		), '')`

	// Carla, Titular de «Negocio», agrega a Dora como Editora, la pasa a Lectora y la quita.
	if _, err := run(database, data.clientA, data.carla, add, data.business, dora, data.clientA, "editor"); err != nil {
		t.Fatalf("una Titular de espacio debía poder agregar a una Editora: %v", err)
	}
	const author = `
		SELECT count(*)
		FROM space_members
		WHERE space_id = $1
		  AND user_id = $2
		  AND created_by = $3`
	if ownerValue[int](t, database, author, data.business, dora, data.carla) != 1 {
		t.Error("la fila de miembro debía quedar con su autora")
	}
	if affected, err := run(database, data.clientA, data.carla, change, data.business, dora, "viewer"); err != nil || affected != 1 {
		t.Errorf("una Titular de espacio debía poder cambiar el rol de una Editora: %d (error: %v)", affected, err)
	}

	// Pero no da el rol Titular, ni al agregar ni al cambiar.
	if _, err := run(database, data.clientA, data.carla, change, data.business, dora, "owner"); sqlState(err) != stateDenied {
		t.Errorf("una Titular de espacio no debía poder dar el rol Titular: %v", err)
	}
	if affected, err := run(database, data.clientA, data.carla, remove, data.business, dora); err != nil || affected != 1 {
		t.Errorf("una Titular de espacio debía poder quitar a una Lectora: %d (error: %v)", affected, err)
	}
	if _, err := run(database, data.clientA, data.carla, add, data.business, dora, data.clientA, "owner"); sqlState(err) != stateDenied {
		t.Errorf("una Titular de espacio no debía poder agregar a otra Titular: %v", err)
	}

	// Ni toca a quien ya es Titular: no puede cambiarse el rol ni quitarse (la base no le
	// deja ver esas filas para modificarlas).
	if affected, err := run(database, data.clientA, data.carla, change, data.business, data.carla, "editor"); err != nil || affected != 0 {
		t.Errorf("una Titular de espacio no debía poder cambiar su propio rol: %d (error: %v)", affected, err)
	}
	if affected, err := run(database, data.clientA, data.carla, remove, data.business, data.carla); err != nil || affected != 0 {
		t.Errorf("una Titular de espacio no debía poder quitarse: %d (error: %v)", affected, err)
	}
	// Ni administra otro espacio de su cliente.
	if _, err := run(database, data.clientA, data.carla, add, data.home, dora, data.clientA, "viewer"); sqlState(err) != stateDenied {
		t.Errorf("una Titular de «Negocio» no debía poder agregar miembros a «Casa»: %v", err)
	}

	// Un Editor o un Lector no administra miembros.
	if _, err := run(database, data.clientA, data.memberA, add, data.home, dora, data.clientA, "viewer"); sqlState(err) != stateDenied {
		t.Errorf("un Editor no debía poder agregar miembros: %v", err)
	}
	if affected, err := run(database, data.clientA, data.memberA, change, data.home, data.memberA, "owner"); err != nil || affected != 0 {
		t.Errorf("un Editor no debía poder cambiar su rol: %d (error: %v)", affected, err)
	}
	if affected, err := run(database, data.clientA, data.memberA, remove, data.business, data.carla); err != nil || affected != 0 {
		t.Errorf("un Lector no debía poder quitar a la Titular: %d (error: %v)", affected, err)
	}
	if got := ownerValue[string](t, database, currentRole, data.home, data.memberA); got != "editor" {
		t.Errorf("el rol de Luis en «Casa» cambió a %q", got)
	}

	// La titular del cliente sí da y quita el rol Titular.
	if _, err := run(database, data.clientA, data.ownerA, add, data.home, dora, data.clientA, "owner"); err != nil {
		t.Errorf("la titular del cliente debía poder dar el rol Titular: %v", err)
	}
	if got := roleIn(t, database, data.clientA, dora, data.home); got != "owner" {
		t.Errorf("Dora debía ser Titular de «Casa» y tiene %q", got)
	}
	if affected, err := run(database, data.clientA, data.ownerA, change, data.business, data.carla, "editor"); err != nil || affected != 1 {
		t.Errorf("la titular del cliente debía poder quitar el rol Titular: %d (error: %v)", affected, err)
	}
	if affected, err := run(database, data.clientA, data.ownerA, remove, data.home, dora); err != nil || affected != 1 {
		t.Errorf("la titular del cliente debía poder quitar a una Titular: %d (error: %v)", affected, err)
	}

	// Un miembro siempre es un usuario del mismo cliente que el espacio.
	crossClient := []struct {
		name   string
		space  string
		user   string
		client string
		want   string
	}{
		{"un usuario de otro cliente", data.home, data.ownerB, data.clientA, stateForeignKey},
		{"un usuario de otro cliente, con su cliente en la fila", data.home, data.ownerB, data.clientB, stateForeignKey},
		{"un espacio de otro cliente", data.foreign, dora, data.clientA, stateDenied},
		{"un superadministrador sin cliente", data.home, data.superadmin, data.clientA, stateForeignKey},
	}
	for _, test := range crossClient {
		_, err := run(database, data.clientA, data.ownerA, add, test.space, test.user, test.client, "viewer")
		if sqlState(err) != test.want {
			t.Errorf("agregar a %s debía fallar con %s: %v", test.name, test.want, err)
		}
	}

	// Un rol que no existe se rechaza, y un usuario no tiene dos filas en el mismo espacio.
	if _, err := run(database, data.clientA, data.ownerA, add, data.home, dora, data.clientA, "admin"); sqlState(err) != stateCheck {
		t.Errorf("un rol desconocido debía rechazarse: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, add, data.home, data.memberA, data.clientA, "viewer"); sqlState(err) != stateUnique {
		t.Errorf("una segunda fila del mismo usuario debía rechazarse: %v", err)
	}

	// Nadie mueve una fila de miembro a otro espacio o a otro usuario.
	for name, statement := range map[string]string{
		"a otro espacio": `UPDATE space_members SET space_id = '` + data.business + `' WHERE space_id = $1 AND user_id = $2`,
		"a otro usuario": `UPDATE space_members SET user_id = '` + dora + `' WHERE space_id = $1 AND user_id = $2`,
	} {
		if _, err := run(database, data.clientA, data.ownerA, statement, data.home, data.memberA); sqlState(err) != stateDenied {
			t.Errorf("mover una fila de miembro %s debía fallar por permisos: %v", name, err)
		}
	}
}

// TestPeopleRules comprueba las personas: las ve cualquier miembro del espacio, solo su
// Titular las administra, y no salen de su espacio ni de su cliente.
func TestPeopleRules(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	data := seedSpaces(t, database)

	const add = `
		INSERT INTO people (id, client_id, space_id, name, user_id, color)
		VALUES ($1, $2, $3, $4, $5, 'green')`
	const rename = `
		UPDATE people
		SET name = $2
		WHERE space_id = $1
		  AND name = 'Hijo'`
	const archive = `
		UPDATE people
		SET archived_at = now()
		WHERE space_id = $1
		  AND name = $2`

	// Un Editor ve las personas de su espacio, pero no las cambia.
	if got := visible(t, database, data.clientA, data.memberA, "people"); got != 3 {
		t.Errorf("Luis debía ver las 3 personas de sus dos espacios y ve %d", got)
	}
	if _, err := run(database, data.clientA, data.memberA, add, db.NewID(), data.clientA, data.home, "Abuela", nil); sqlState(err) != stateDenied {
		t.Errorf("un Editor no debía poder crear personas: %v", err)
	}
	if affected, err := run(database, data.clientA, data.memberA, rename, data.home, "Hija"); err != nil || affected != 0 {
		t.Errorf("un Editor no debía poder renombrar personas: %d (error: %v)", affected, err)
	}
	// Carla es Titular de «Negocio», pero no tiene rol en «Casa».
	if _, err := run(database, data.clientA, data.carla, add, db.NewID(), data.clientA, data.home, "Abuela", nil); sqlState(err) != stateDenied {
		t.Errorf("sin rol en el espacio no se debían poder crear personas: %v", err)
	}

	// La Titular crea personas con y sin usuario ligado, las renombra y las archiva.
	linked := db.NewID()
	if _, err := run(database, data.clientA, data.carla, add, linked, data.clientA, data.business, "Luis", data.memberA); err != nil {
		t.Fatalf("una Titular debía poder crear una persona ligada a un usuario: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, add, db.NewID(), data.clientA, data.home, "Abuela", nil); err != nil {
		t.Fatalf("la titular debía poder crear una persona sin usuario: %v", err)
	}
	if affected, err := run(database, data.clientA, data.ownerA, rename, data.home, "Hija"); err != nil || affected != 1 {
		t.Errorf("la titular debía poder renombrar una persona: %d (error: %v)", affected, err)
	}
	const author = `
		SELECT count(*)
		FROM people
		WHERE id = $1
		  AND created_by = $2
		  AND updated_by = $2`
	if ownerValue[int](t, database, author, linked, data.carla) != 1 {
		t.Error("la persona debía quedar con su autora en created_by y updated_by")
	}

	// Reglas de los datos: un usuario tiene una sola persona por espacio, los nombres en uso
	// no se repiten y el color es una clave de la paleta.
	if _, err := run(database, data.clientA, data.carla, add, db.NewID(), data.clientA, data.business, "Luis Dos", data.memberA); sqlState(err) != stateUnique {
		t.Errorf("una segunda persona del mismo usuario debía rechazarse: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, add, db.NewID(), data.clientA, data.home, "ABUELA", nil); sqlState(err) != stateUnique {
		t.Errorf("un nombre repetido debía rechazarse: %v", err)
	}
	if affected, err := run(database, data.clientA, data.ownerA, archive, data.home, "Abuela"); err != nil || affected != 1 {
		t.Fatalf("la titular debía poder archivar una persona: %d (error: %v)", affected, err)
	}
	if _, err := run(database, data.clientA, data.ownerA, add, db.NewID(), data.clientA, data.home, "Abuela", nil); err != nil {
		t.Errorf("el nombre de una persona archivada sí se puede volver a usar: %v", err)
	}
	const badColor = `
		INSERT INTO people (id, client_id, space_id, name, color)
		VALUES ($1, $2, $3, 'Con estilo', '#ff0000; background: url(x)')`
	if _, err := run(database, data.clientA, data.ownerA, badColor, db.NewID(), data.clientA, data.home); sqlState(err) != stateCheck {
		t.Errorf("un color que no es una clave de la paleta debía rechazarse: %v", err)
	}

	// Una persona no se liga a un usuario de otro cliente ni se crea en un espacio ajeno.
	if _, err := run(database, data.clientA, data.ownerA, add, db.NewID(), data.clientA, data.home, "Beto", data.ownerB); sqlState(err) != stateForeignKey {
		t.Errorf("ligar una persona a un usuario de otro cliente debía rechazarse: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, add, db.NewID(), data.clientB, data.foreign, "Intrusa", nil); sqlState(err) != stateDenied {
		t.Errorf("crear una persona en un espacio de otro cliente debía rechazarse: %v", err)
	}
	if _, err := run(database, data.clientA, data.ownerA, add, db.NewID(), data.clientB, data.home, "Cruzada", nil); sqlState(err) != stateForeignKey {
		t.Errorf("una persona con el cliente de otro debía rechazarse: %v", err)
	}

	// Nadie mueve una persona de espacio, la atribuye a otro autor ni la borra.
	forbidden := map[string]string{
		"moverla de espacio":    `UPDATE people SET space_id = '` + data.business + `' WHERE id = $1`,
		"moverla de cliente":    `UPDATE people SET client_id = '` + data.clientB + `' WHERE id = $1`,
		"cambiar quién la creó": `UPDATE people SET created_by = '` + data.memberA + `' WHERE id = $1`,
		"borrarla":              `DELETE FROM people WHERE id = $1`,
	}
	for name, statement := range forbidden {
		if _, err := run(database, data.clientA, data.carla, statement, linked); sqlState(err) != stateDenied {
			t.Errorf("%s debía fallar por permisos: %v", name, err)
		}
	}
}

// TestSpaceAuditRules comprueba la bitácora de un espacio: quien tiene rol deja registros a
// su nombre, y solo el Titular los lee.
func TestSpaceAuditRules(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	data := seedSpaces(t, database)

	const record = `
		INSERT INTO audit_log (client_id, space_id, user_id, action, entity)
		VALUES ($1, $2, $3, 'person.updated', 'person')`

	allowed := []struct {
		name   string
		client string
		user   string
		space  string
	}{
		{"la titular del cliente", data.clientA, data.ownerA, data.home},
		{"un Editor", data.clientA, data.memberA, data.home},
		{"un Lector", data.clientA, data.memberA, data.business},
		{"una Titular por rol", data.clientA, data.carla, data.business},
		{"la titular del cliente, en un espacio archivado", data.clientA, data.ownerA, data.archived},
	}
	for _, test := range allowed {
		if _, err := run(database, test.client, test.user, record, test.client, test.space, test.user); err != nil {
			t.Errorf("%s debía poder dejar su registro en la bitácora del espacio: %v", test.name, err)
		}
	}

	denied := []struct {
		name   string
		client string
		user   string
		// row es el cliente, el espacio y el usuario que se intentan escribir.
		row  [3]string
		want string
	}{
		{"sin rol en el espacio", data.clientA, data.carla, [3]string{data.clientA, data.home, data.carla}, stateDenied},
		{"en un espacio archivado donde era miembro", data.clientA, data.memberA, [3]string{data.clientA, data.archived, data.memberA}, stateDenied},
		{"a nombre de otro usuario", data.clientA, data.memberA, [3]string{data.clientA, data.home, data.ownerA}, stateDenied},
		{"en un espacio de otro cliente", data.clientA, data.ownerA, [3]string{data.clientA, data.foreign, data.ownerA}, stateDenied},
		{"con el cliente de otro", data.clientA, data.ownerA, [3]string{data.clientB, data.foreign, data.ownerA}, stateDenied},
		{"en un espacio que no existe", data.clientA, data.ownerA, [3]string{data.clientA, "11111111-1111-4111-8111-111111111111", data.ownerA}, stateDenied},
	}
	for _, test := range denied {
		_, err := run(database, test.client, test.user, record, test.row[0], test.row[1], test.row[2])
		if sqlState(err) != test.want {
			t.Errorf("un registro %s debía fallar con %s: %v", test.name, test.want, err)
		}
	}

	// Lectura: la titular del cliente lee la bitácora de todos sus espacios; una Titular por
	// rol, la del suyo; los demás, ninguna.
	readers := []struct {
		name   string
		client string
		user   string
		want   int
	}{
		{"Ana (titular del cliente A)", data.clientA, data.ownerA, 5},
		{"Carla (Titular de «Negocio»)", data.clientA, data.carla, 2},
		{"Luis (Editor y Lector)", data.clientA, data.memberA, 0},
		{"Beto (titular del cliente B)", data.clientB, data.ownerB, 0},
		{"el superadministrador sin cliente", "", data.superadmin, 0},
	}
	for _, test := range readers {
		if got := visible(t, database, test.client, test.user, "audit_log"); got != test.want {
			t.Errorf("%s debía leer %d registro(s) de bitácora y lee %d", test.name, test.want, got)
		}
	}
	ctx := context.Background()
	err := database.App.InPlatform(ctx, func(tx pgx.Tx) error {
		if got := countRows(t, tx, "audit_log"); got != 0 {
			t.Errorf("la plataforma no debía leer la bitácora de ningún espacio y lee %d registro(s)", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// La bitácora no se modifica ni se borra, tampoco por su Titular. El identificador y la
	// fecha de un registro los pone la base: el rol de la aplicación no puede escribirlos.
	for name, statement := range map[string]string{
		"modificar": `UPDATE audit_log SET action = 'otra' WHERE space_id = $1 AND client_id = $2 AND $3::uuid IS NOT NULL`,
		"borrar":    `DELETE FROM audit_log WHERE space_id = $1 AND client_id = $2 AND $3::uuid IS NOT NULL`,
		"fechar":    `INSERT INTO audit_log (client_id, space_id, user_id, action, created_at) VALUES ($2, $1, $3, 'x', now() + interval '1 year')`,
		"numerar":   `INSERT INTO audit_log (id, client_id, space_id, user_id, action) VALUES (gen_random_uuid(), $2, $1, $3, 'x')`,
	} {
		if _, err := run(database, data.clientA, data.ownerA, statement, data.home, data.clientA, data.ownerA); sqlState(err) != stateDenied {
			t.Errorf("%s la bitácora debía fallar por permisos: %v", name, err)
		}
	}

	// Un registro de un espacio lleva siempre su cliente (lo exige la base, también al dueño).
	const orphan = `
		INSERT INTO audit_log (space_id, action)
		VALUES ($1, 'sin.cliente')`
	if _, err := database.Owner.Pool().Exec(ctx, orphan, data.home); db.ErrorCode(err) != stateCheck {
		t.Errorf("un registro de un espacio sin cliente debía rechazarse: %v", err)
	}
}

// TestLastSpaceIsAPreferenceOfEachUser comprueba que cada quien guarda su último espacio en su
// propia fila, que solo puede ser un espacio de su cliente, y que no cambia el de nadie más.
func TestLastSpaceIsAPreferenceOfEachUser(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	data := seedSpaces(t, database)

	const remember = `
		UPDATE users
		SET last_space_id = $2
		WHERE id = $1`
	if affected, err := run(database, data.clientA, data.memberA, remember, data.memberA, data.business); err != nil || affected != 1 {
		t.Fatalf("un usuario debía poder guardar su último espacio: %d (error: %v)", affected, err)
	}
	const stored = `
		SELECT coalesce(last_space_id::text, '')
		FROM users
		WHERE id = $1`
	if got := ownerValue[string](t, database, stored, data.memberA); got != data.business {
		t.Errorf("el último espacio de Luis quedó como %q", got)
	}
	if _, err := run(database, data.clientA, data.memberA, remember, data.memberA, data.foreign); sqlState(err) != stateForeignKey {
		t.Errorf("guardar como último espacio uno de otro cliente debía rechazarse: %v", err)
	}
	if affected, err := run(database, data.clientA, data.memberA, remember, data.ownerA, data.business); err != nil || affected != 0 {
		t.Errorf("un usuario no debía poder cambiar el último espacio de otro: %d (error: %v)", affected, err)
	}
	if got := ownerValue[string](t, database, stored, data.ownerA); got != "" {
		t.Errorf("el último espacio de Ana cambió a %q", got)
	}
}

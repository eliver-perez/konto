package audit_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/testdb"
)

// seed son los datos sintéticos sobre los que se escriben los registros de prueba.
type seed struct {
	clientID string
	adminID  string
	userID   string
}

// prepare crea un cliente, un superadministrador y un usuario del cliente.
func prepare(t *testing.T, database *testdb.Database) seed {
	t.Helper()
	ctx := context.Background()
	var data seed
	const insertClient = `
		INSERT INTO clients (name)
		VALUES ('Familia Robles')
		RETURNING id`
	if err := database.Owner.Pool().QueryRow(ctx, insertClient).Scan(&data.clientID); err != nil {
		t.Fatalf("no se pudo crear el cliente: %v", err)
	}
	const insertAdmin = `
		INSERT INTO users (
			email,
			name,
			is_superadmin
		)
		VALUES ('raiz@example.test', 'Raíz Admin', true)
		RETURNING id`
	if err := database.Owner.Pool().QueryRow(ctx, insertAdmin).Scan(&data.adminID); err != nil {
		t.Fatalf("no se pudo crear el superadministrador: %v", err)
	}
	const insertUser = `
		INSERT INTO users (
			client_id,
			email,
			name,
			is_client_owner
		)
		VALUES ($1, 'rosa@example.test', 'Rosa Robles', true)
		RETURNING id`
	if err := database.Owner.Pool().QueryRow(ctx, insertUser, data.clientID).Scan(&data.userID); err != nil {
		t.Fatalf("no se pudo crear el usuario: %v", err)
	}
	return data
}

// record escribe un registro con alcance de plataforma, como lo hace la aplicación.
func record(t *testing.T, database *testdb.Database, entry audit.Entry) {
	t.Helper()
	err := database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
		return audit.Record(context.Background(), tx, entry)
	})
	if err != nil {
		t.Fatalf("no se pudo escribir el registro %s: %v", entry.Action, err)
	}
}

// list consulta la bitácora de plataforma.
func list(t *testing.T, database *testdb.Database, filter audit.Filter) audit.Page {
	t.Helper()
	var page audit.Page
	err := database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
		var err error
		page, err = audit.ListPlatform(context.Background(), tx, filter)
		return err
	})
	if err != nil {
		t.Fatalf("no se pudo consultar la bitácora: %v", err)
	}
	return page
}

// TestRecordAndList comprueba que un registro se guarda completo y se lista con los nombres
// de quien lo hizo, de la entidad afectada y del cliente.
func TestRecordAndList(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	data := prepare(t, database)

	record(t, database, audit.Entry{
		ClientID: data.clientID,
		UserID:   data.adminID,
		Action:   audit.ActionUserDisabled,
		Entity:   audit.EntityUser,
		EntityID: data.userID,
		Before:   map[string]any{"status": "active"},
		After:    map[string]any{"status": "disabled"},
		IP:       netip.MustParseAddr("::ffff:203.0.113.7"),
	})
	record(t, database, audit.Entry{
		UserID:   data.adminID,
		Action:   audit.ActionClientSuspended,
		Entity:   audit.EntityClient,
		EntityID: data.clientID,
	})
	record(t, database, audit.Entry{
		Action: audit.ActionLoginFailed,
		After:  map[string]any{"email": "fantasma@example.test", "reason": "unknown_email"},
	})

	page := list(t, database, audit.Filter{})
	if len(page.Items) != 3 || page.NextCursor != "" {
		t.Fatalf("se esperaban 3 registros en una sola página: %+v", page)
	}
	byAction := map[string]audit.Item{}
	for _, item := range page.Items {
		byAction[item.Action] = item
	}

	disabled := byAction[audit.ActionUserDisabled]
	if disabled.ActorID != data.adminID || disabled.ActorName != "Raíz Admin" || disabled.ActorEmail != "raiz@example.test" {
		t.Errorf("el registro no dice quién hizo la acción: %+v", disabled)
	}
	if disabled.Target != "rosa@example.test" || disabled.ClientName != "Familia Robles" || disabled.EntityID != data.userID {
		t.Errorf("el registro no describe al usuario afectado: %+v", disabled)
	}
	if disabled.IP != "203.0.113.7" {
		t.Errorf("la dirección IP debía guardarse en su forma IPv4: %q", disabled.IP)
	}
	var before, after map[string]string
	if err := json.Unmarshal(disabled.Before, &before); err != nil || before["status"] != "active" {
		t.Errorf("el estado anterior no se guardó: %s", disabled.Before)
	}
	if err := json.Unmarshal(disabled.After, &after); err != nil || after["status"] != "disabled" {
		t.Errorf("el estado nuevo no se guardó: %s", disabled.After)
	}

	suspended := byAction[audit.ActionClientSuspended]
	if suspended.Target != "Familia Robles" || suspended.ClientName != "" || suspended.IP != "" {
		t.Errorf("registro de plataforma sobre un cliente: %+v", suspended)
	}
	if string(suspended.Before) != "null" || string(suspended.After) != "null" {
		t.Errorf("sin antes ni después, el JSON debe ser null: %s / %s", suspended.Before, suspended.After)
	}

	failed := byAction[audit.ActionLoginFailed]
	if failed.ActorID != "" || failed.ActorName != "" || failed.Target != "" || failed.EntityID != "" {
		t.Errorf("un intento sin cuenta no tiene usuario ni entidad: %+v", failed)
	}
}

// TestListFilters comprueba los filtros de categoría, búsqueda y fechas.
func TestListFilters(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	data := prepare(t, database)

	record(t, database, audit.Entry{UserID: data.userID, ClientID: data.clientID, Action: audit.ActionLogin, Entity: audit.EntityUser, EntityID: data.userID})
	record(t, database, audit.Entry{UserID: data.adminID, Action: audit.ActionClientCreated, Entity: audit.EntityClient, EntityID: data.clientID})
	record(t, database, audit.Entry{UserID: data.adminID, ClientID: data.clientID, Action: audit.ActionUserInvited, Entity: audit.EntityUser, EntityID: data.userID})
	record(t, database, audit.Entry{Action: audit.ActionLoginFailed, After: map[string]any{"email": "fantasma_100%@example.test"}})

	count := func(filter audit.Filter) int {
		t.Helper()
		return len(list(t, database, filter).Items)
	}

	categories := map[string]int{"auth": 2, "client": 1, "user": 1, "superadmin": 0, "": 4, "au": 0, "%": 0, "a_th": 0}
	for category, want := range categories {
		if got := count(audit.Filter{Category: category}); got != want {
			t.Errorf("categoría %q: %d registros, se esperaban %d", category, got, want)
		}
	}

	searches := map[string]int{
		"rosa":           2, // como autora del inicio de sesión y como usuaria invitada
		"ROBLES":         3, // nombre del cliente (dueño del registro o entidad) y de la usuaria
		"raiz@example":   2, // quien hizo las acciones de plataforma
		"fantasma":       1, // el correo de un intento sin cuenta
		"fantasma_100%@": 1, // los comodines se buscan como texto
		"fantasma%100":   0,
		"nadie":          0,
		"   ":            4,
	}
	for search, want := range searches {
		if got := count(audit.Filter{Search: search}); got != want {
			t.Errorf("búsqueda %q: %d registros, se esperaban %d", search, got, want)
		}
	}
	if got := count(audit.Filter{Category: "auth", Search: "rosa"}); got != 1 {
		t.Errorf("categoría y búsqueda juntas: %d registros, se esperaba 1", got)
	}

	now := time.Now()
	if got := count(audit.Filter{From: now.Add(-time.Hour), To: now.Add(time.Hour)}); got != 4 {
		t.Errorf("rango que contiene todo: %d registros", got)
	}
	if got := count(audit.Filter{To: now.Add(-time.Hour)}); got != 0 {
		t.Errorf("rango anterior a todo: %d registros", got)
	}
	if got := count(audit.Filter{From: now.Add(time.Hour)}); got != 0 {
		t.Errorf("rango posterior a todo: %d registros", got)
	}
}

// TestListPagination comprueba que las páginas recorren todos los registros, del más
// reciente al más antiguo, sin repetir ni saltarse ninguno.
func TestListPagination(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	data := prepare(t, database)

	const total = 23
	for index := 0; index < total; index++ {
		record(t, database, audit.Entry{
			UserID: data.adminID,
			Action: audit.ActionClientUpdated,
			Entity: audit.EntityClient,
			After:  map[string]any{"n": index},
		})
	}
	// Varios registros con la misma fecha exacta: el cursor desempata por identificador.
	const sameInstant = `
		UPDATE audit_log
		SET created_at = date_trunc('second', created_at)`
	if _, err := database.Owner.Pool().Exec(context.Background(), sameInstant); err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	var previous audit.Item
	cursor := ""
	pages := 0
	for {
		page := list(t, database, audit.Filter{Limit: 5, Cursor: cursor})
		pages++
		for _, item := range page.Items {
			if seen[item.ID] {
				t.Fatalf("el registro %s salió en dos páginas", item.ID)
			}
			seen[item.ID] = true
			if previous.ID != "" {
				ordered := item.CreatedAt.Before(previous.CreatedAt) ||
					(item.CreatedAt.Equal(previous.CreatedAt) && item.ID < previous.ID)
				if !ordered {
					t.Fatalf("los registros no van del más reciente al más antiguo: %v después de %v", item, previous)
				}
			}
			previous = item
		}
		if page.NextCursor == "" {
			break
		}
		if len(page.Items) != 5 {
			t.Fatalf("una página con continuación debía venir completa: %d registros", len(page.Items))
		}
		cursor = page.NextCursor
		if pages > total {
			t.Fatal("la paginación no termina")
		}
	}
	if len(seen) != total || pages != 5 {
		t.Errorf("se recorrieron %d registros en %d páginas; se esperaban %d en 5", len(seen), pages, total)
	}

	if got := len(list(t, database, audit.Filter{Limit: 1000}).Items); got != total {
		t.Errorf("un tamaño de página excesivo se recorta, pero aquí cabían los %d: %d", total, got)
	}
}

// TestListRejectsInvalidCursor comprueba que un cursor inventado se rechaza con su error.
func TestListRejectsInvalidCursor(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	// El último tiene la forma correcta (fecha|36 caracteres), pero el identificador no es un
	// UUID: antes llegaba a la consulta y fallaba con un error interno.
	notUUID := base64.RawURLEncoding.EncodeToString([]byte("2026-12-14T18:00:00Z|" + strings.Repeat("x", 36)))
	for _, cursor := range []string{"###", "bm8tZXMtdW4tY3Vyc29y", "MjAyNi0xMi0xNFQxODowMDowMFp8Y29ydG8", notUUID} {
		err := database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
			_, err := audit.ListPlatform(context.Background(), tx, audit.Filter{Cursor: cursor})
			return err
		})
		if !errors.Is(err, audit.ErrInvalidCursor) {
			t.Errorf("el cursor %q debía rechazarse: %v", cursor, err)
		}
	}
}

// TestUserScopeCannotReadPlatformRecords comprueba que, con el alcance de un usuario, la
// bitácora de plataforma (los registros sin espacio: accesos, usuarios y clientes) no se
// lee, ni siquiera los registros del propio usuario o de su cliente. Esa bitácora es del
// superadministrador (sección 14).
func TestUserScopeCannotReadPlatformRecords(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	data := prepare(t, database)
	record(t, database, audit.Entry{UserID: data.userID, ClientID: data.clientID, Action: audit.ActionLogin})
	record(t, database, audit.Entry{UserID: data.adminID, Action: audit.ActionClientCreated})

	visible := func(clientID string, userID string) int {
		t.Helper()
		count := 0
		err := database.App.InUser(context.Background(), clientID, userID, func(tx pgx.Tx) error {
			const query = `
				SELECT count(*)
				FROM audit_log`
			return tx.QueryRow(context.Background(), query).Scan(&count)
		})
		if err != nil {
			t.Fatalf("no se pudo contar con alcance de usuario: %v", err)
		}
		return count
	}
	if got := visible(data.clientID, data.userID); got != 0 {
		t.Errorf("la titular del cliente no debía leer la bitácora de plataforma y ve %d registro(s)", got)
	}
	if got := visible("", data.adminID); got != 0 {
		t.Errorf("el superadministrador, con su alcance de usuario, no debía leerla y ve %d registro(s)", got)
	}
	if got := len(list(t, database, audit.Filter{}).Items); got != 2 {
		t.Errorf("con alcance de plataforma debían verse los 2 registros y se ven %d", got)
	}

	// La bitácora solo crece: la aplicación no puede modificarla ni borrarla.
	for _, statement := range []string{
		"UPDATE audit_log SET action = 'otra'",
		"DELETE FROM audit_log",
	} {
		err := database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), statement)
			return err
		})
		if err == nil {
			t.Errorf("la aplicación no debía poder ejecutar: %s", statement)
		}
	}
}

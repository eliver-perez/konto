package db

import (
	"strings"
	"testing"
	"testing/fstest"
)

// TestListMigrationsOrder comprueba que las migraciones salen en orden y con su versión.
func TestListMigrationsOrder(t *testing.T) {
	files := fstest.MapFS{
		"0002_espacios.sql":   {Data: []byte("SELECT 2;")},
		"0001_plataforma.sql": {Data: []byte("SELECT 1;")},
		"embed.go":            {Data: []byte("package migrations")},
	}
	list, err := listMigrations(files)
	if err != nil {
		t.Fatalf("listMigrations devolvió un error inesperado: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("se esperaban 2 migraciones y hay %d", len(list))
	}
	if list[0].Version != 1 || list[0].Name != "0001_plataforma.sql" || list[1].Version != 2 {
		t.Errorf("orden inesperado: %+v", list)
	}
}

// TestListMigrationsRejectsBadNumbering comprueba que se rechazan huecos, repetidos y nombres
// que no siguen la forma 0001_descripcion.sql.
func TestListMigrationsRejectsBadNumbering(t *testing.T) {
	cases := map[string]fstest.MapFS{
		"hueco": {
			"0001_a.sql": {},
			"0003_c.sql": {},
		},
		"repetido": {
			"0001_a.sql": {},
			"0001_b.sql": {},
		},
		"no empieza en 1": {
			"0002_b.sql": {},
		},
		"nombre sin número": {
			"plataforma.sql": {},
		},
		"nombre con mayúsculas": {
			"0001_Plataforma.sql": {},
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := listMigrations(files); err == nil {
				t.Errorf("se esperaba un error")
			}
		})
	}
}

// TestEmbeddedMigrationsAreValid comprueba que las migraciones reales del binario tienen una
// numeración válida y usan el marcador del rol de la aplicación.
func TestEmbeddedMigrationsAreValid(t *testing.T) {
	list, err := Migrations()
	if err != nil {
		t.Fatalf("las migraciones del binario no son válidas: %v", err)
	}
	if len(list) == 0 {
		t.Fatal("el binario no trae ninguna migración")
	}
	latest, err := LatestVersion()
	if err != nil || latest != len(list) {
		t.Errorf("LatestVersion debe ser %d y es %d (error: %v)", len(list), latest, err)
	}
}

// TestRoleFromURL comprueba que el rol sale del usuario de la cadena de conexión y que los
// errores no repiten la cadena.
func TestRoleFromURL(t *testing.T) {
	role, err := RoleFromURL("postgres://konto_app_dev:secreto@127.0.0.1:55720/konto_dev")
	if err != nil || role != "konto_app_dev" {
		t.Errorf("se esperaba konto_app_dev y salió %q (error: %v)", role, err)
	}

	for _, invalid := range []string{
		"postgres://Rol-Raro:secreto@127.0.0.1:5432/base",
		"postgres://rol; DROP TABLE users:secreto@127.0.0.1:5432/base",
	} {
		_, err := RoleFromURL(invalid)
		if err == nil {
			t.Errorf("se esperaba un error para un nombre de rol no admitido")
			continue
		}
		if strings.Contains(err.Error(), "secreto") {
			t.Errorf("el error repite la contraseña: %v", err)
		}
	}
}

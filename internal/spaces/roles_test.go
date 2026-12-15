package spaces_test

import (
	"testing"

	"github.com/eliver-perez/konto/internal/spaces"
)

// permissionRow es un renglón de la tabla de la sección 6.2: una acción y si la permite cada rol.
type permissionRow struct {
	name   string
	action spaces.Action
	owner  bool
	editor bool
	viewer bool
}

// permissionTable es la tabla de la sección 6.2 de la especificación, copiada renglón por
// renglón y en su mismo orden. Está escrita a mano, sin apoyarse en el código que prueba: si
// alguien cambia un permiso en roles.go, esta tabla lo delata.
var permissionTable = []permissionRow{
	{"ver movimientos, reportes y tablero", spaces.ActionView, true, true, true},
	{"capturar movimientos, importar estados de cuenta y CFDI", spaces.ActionCapture, true, true, false},
	{"editar o borrar movimientos capturados por él mismo", spaces.ActionEditOwnMovements, true, true, false},
	{"editar o borrar movimientos de otros", spaces.ActionEditOthersMovements, true, false, false},
	{"identificar movimientos importados (categoría y persona)", spaces.ActionIdentifyImported, true, true, false},
	{"cuentas, tarjetas, categorías, topes, reglas, personas", spaces.ActionConfigure, true, false, false},
	{"miembros del espacio y sus roles", spaces.ActionManageMembers, true, false, false},
	{"ver la bitácora del espacio", spaces.ActionViewAudit, true, false, false},
}

// allowedBy devuelve lo que la tabla espera para un rol en un renglón.
func (row permissionRow) allowedBy(role spaces.Role) bool {
	switch role {
	case spaces.RoleOwner:
		return row.owner
	case spaces.RoleEditor:
		return row.editor
	case spaces.RoleViewer:
		return row.viewer
	default:
		return false
	}
}

// TestPermissionTable comprueba completa la tabla de permisos de la sección 6.2: cada acción
// con cada rol.
func TestPermissionTable(t *testing.T) {
	t.Parallel()
	for _, row := range permissionTable {
		for _, role := range spaces.Roles {
			if got, want := role.Can(row.action), row.allowedBy(role); got != want {
				t.Errorf("%s con el rol %s: se obtuvo %v y la tabla dice %v", row.name, role.Label(), got, want)
			}
		}
	}
}

// TestPermissionTableIsComplete comprueba que la tabla de la prueba y la del código hablan de
// las mismas acciones y de los mismos roles: ni sobra ni falta ninguno.
func TestPermissionTableIsComplete(t *testing.T) {
	t.Parallel()
	if len(spaces.Actions) != len(permissionTable) {
		t.Fatalf("el código tiene %d acciones y la sección 6.2 tiene %d renglones", len(spaces.Actions), len(permissionTable))
	}
	seen := map[spaces.Action]bool{}
	for index, row := range permissionTable {
		if spaces.Actions[index] != row.action {
			t.Errorf("la acción %d del código no es «%s»", index+1, row.name)
		}
		if seen[row.action] {
			t.Errorf("la acción «%s» está repetida", row.name)
		}
		seen[row.action] = true
	}

	want := []spaces.Role{spaces.RoleOwner, spaces.RoleEditor, spaces.RoleViewer}
	if len(spaces.Roles) != len(want) {
		t.Fatalf("se esperaban los roles %v y hay %v", want, spaces.Roles)
	}
	for index, role := range want {
		if spaces.Roles[index] != role {
			t.Errorf("el rol %d debía ser %q y es %q", index+1, role, spaces.Roles[index])
		}
	}
}

// TestUnknownRoleOrActionAllowsNothing comprueba que lo que no está en la tabla no se permite:
// un rol vacío o inventado no puede nada, y una acción inventada no la puede nadie.
func TestUnknownRoleOrActionAllowsNothing(t *testing.T) {
	t.Parallel()
	for _, role := range []spaces.Role{"", "admin", "Owner", "OWNER", " owner"} {
		if role.Valid() {
			t.Errorf("el rol %q no debía ser válido", role)
		}
		for _, row := range permissionTable {
			if role.Can(row.action) {
				t.Errorf("el rol %q no debía permitir «%s»", role, row.name)
			}
		}
	}
	for _, action := range []spaces.Action{0, -1, spaces.Action(len(spaces.Actions) + 1), 1000} {
		for _, role := range spaces.Roles {
			if role.Can(action) {
				t.Errorf("la acción inventada %d no debía permitirse al rol %s", action, role.Label())
			}
		}
	}
}

// TestRoleLabels comprueba los nombres con los que se muestran los roles.
func TestRoleLabels(t *testing.T) {
	t.Parallel()
	labels := map[spaces.Role]string{
		spaces.RoleOwner:  "Titular",
		spaces.RoleEditor: "Editor",
		spaces.RoleViewer: "Lector",
		"otro":            "",
	}
	for role, want := range labels {
		if got := role.Label(); got != want {
			t.Errorf("el rol %q debía mostrarse como %q y se muestra como %q", role, want, got)
		}
	}
}

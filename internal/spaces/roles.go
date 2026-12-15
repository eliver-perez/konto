package spaces

// Role es el rol de un usuario en un espacio (sección 6.2 de la especificación). No hay
// permisos sueltos: todo lo que alguien puede hacer en un espacio sale de su rol.
type Role string

// Roles de un espacio. Los valores son los de la columna role de space_members y los que
// devuelve la función konto_space_role de la base.
const (
	// RoleOwner es el Titular: administra el espacio completo.
	RoleOwner Role = "owner"
	// RoleEditor es el Editor: captura e identifica movimientos.
	RoleEditor Role = "editor"
	// RoleViewer es el Lector: solo consulta.
	RoleViewer Role = "viewer"
)

// Roles son los roles que existen, del que más puede al que menos.
var Roles = []Role{RoleOwner, RoleEditor, RoleViewer}

// Valid dice si el valor es uno de los roles que existen.
func (role Role) Valid() bool {
	for _, known := range Roles {
		if role == known {
			return true
		}
	}
	return false
}

// Label devuelve el nombre del rol como se le muestra al usuario.
func (role Role) Label() string {
	switch role {
	case RoleOwner:
		return "Titular"
	case RoleEditor:
		return "Editor"
	case RoleViewer:
		return "Lector"
	default:
		return ""
	}
}

// Action es una de las acciones de la tabla de permisos de la sección 6.2. Cada ruta de un
// espacio declara cuál representa, y el rol decide si se permite.
type Action int

// Acciones de la tabla de permisos, en el orden de la sección 6.2.
const (
	// ActionView es ver movimientos, reportes y tablero, y lo que hace falta para verlos (el
	// propio espacio y sus personas).
	ActionView Action = iota + 1
	// ActionCapture es capturar movimientos e importar estados de cuenta y CFDI.
	ActionCapture
	// ActionEditOwnMovements es editar o borrar los movimientos que capturó uno mismo.
	ActionEditOwnMovements
	// ActionEditOthersMovements es editar o borrar los movimientos de otros.
	ActionEditOthersMovements
	// ActionIdentifyImported es identificar los movimientos importados (categoría y persona).
	ActionIdentifyImported
	// ActionConfigure es administrar cuentas, tarjetas, categorías, topes, reglas y personas:
	// la configuración del espacio (sección 15.3), que incluye su zona horaria.
	ActionConfigure
	// ActionManageMembers es administrar a los miembros del espacio y sus roles.
	ActionManageMembers
	// ActionViewAudit es ver la bitácora del espacio.
	ActionViewAudit
)

// Actions son todas las acciones de la tabla de permisos.
var Actions = []Action{
	ActionView,
	ActionCapture,
	ActionEditOwnMovements,
	ActionEditOthersMovements,
	ActionIdentifyImported,
	ActionConfigure,
	ActionManageMembers,
	ActionViewAudit,
}

// permissions es la tabla de la sección 6.2: por cada acción, los roles que la permiten. Lo
// que no está aquí no se permite.
var permissions = map[Action]map[Role]bool{
	ActionView:                {RoleOwner: true, RoleEditor: true, RoleViewer: true},
	ActionCapture:             {RoleOwner: true, RoleEditor: true},
	ActionEditOwnMovements:    {RoleOwner: true, RoleEditor: true},
	ActionEditOthersMovements: {RoleOwner: true},
	ActionIdentifyImported:    {RoleOwner: true, RoleEditor: true},
	ActionConfigure:           {RoleOwner: true},
	ActionManageMembers:       {RoleOwner: true},
	ActionViewAudit:           {RoleOwner: true},
}

// Can dice si el rol permite la acción, según la tabla de la sección 6.2. Un rol o una acción
// que no existen no permiten nada.
func (role Role) Can(action Action) bool {
	return permissions[action][role]
}

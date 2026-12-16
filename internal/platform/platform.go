// Package platform contiene la administración de clientes y de sus usuarios:
//
//   - lo que hace el superadministrador en el panel /admin (clientes y usuarios, sección 6.1
//     de la especificación) y por consola (alta de superadministradores), con alcance de
//     plataforma;
//   - lo que hace el titular de un cliente sobre el suyo (sección 6.3): invitar a sus
//     usuarios, reenviarles la invitación, revocarles o restaurarles el acceso y exigir la
//     verificación en dos pasos. Corre con el alcance del propio titular y por medio de las
//     funciones konto_owner_* de la base, que nunca tocan las credenciales de nadie (D-029).
//
// Aquí no hay nada financiero: el superadministrador administra clientes y accesos, pero no
// ve los movimientos ni los archivos de ningún cliente (sección 3.4).
package platform

import (
	"encoding/base64"
	"errors"
	"net/netip"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/notify"
)

// Límites y valores por omisión de los clientes.
const (
	// MaxNameLength es el largo máximo del nombre de un cliente o de una persona.
	MaxNameLength = 100
	// DefaultMaxExtraUsers es el límite de usuarios adicionales de un cliente nuevo: el
	// titular más dos (sección 6.1).
	DefaultMaxExtraUsers = 2
	// MaxExtraUsersLimit es el tope que se puede configurar. Coincide con la restricción de
	// la tabla clients.
	MaxExtraUsersLimit = 50
	// DefaultTimezone es la zona horaria de un cliente nuevo.
	DefaultTimezone = "America/Monterrey"
)

// Estados de un cliente (columna status de clients).
const (
	ClientActive    = "active"
	ClientSuspended = "suspended"
)

// Tamaño de página de las listas del panel.
const (
	defaultPageSize = 50
	maxPageSize     = 200
)

// Errores de las operaciones de plataforma. Sus mensajes se pueden mostrar al usuario.
var (
	// ErrNotFound indica que el cliente o el usuario no existe.
	ErrNotFound = errors.New("No se encontró el elemento.")
	// ErrSelf indica una operación que un superadministrador no puede hacer sobre su propia
	// cuenta desde el panel (desactivarse o quitarse la verificación en dos pasos).
	ErrSelf = errors.New("No puedes hacer esta operación sobre tu propia cuenta.")
	// ErrInvalidCursor indica un cursor de paginación que no es válido.
	ErrInvalidCursor = errors.New("El cursor de paginación no es válido.")
	// ErrNotClientOwner indica una operación reservada al titular del cliente.
	ErrNotClientOwner = errors.New("Solo el titular del cliente puede hacer esto.")
	// ErrTwoFactorSetupRequired indica que el usuario está obligado a activar la verificación
	// en dos pasos y todavía no lo hace: mientras tanto solo entra a Mi cuenta, para activarla.
	ErrTwoFactorSetupRequired = errors.New("Activa la verificación en dos pasos para continuar.")
)

// ConflictError es el error de una operación que no aplica en el estado actual: suspender un
// cliente ya suspendido, reenviar la invitación de quien ya la aceptó, etcétera.
type ConflictError struct {
	Message string
}

// Error devuelve el mensaje para el usuario.
func (err *ConflictError) Error() string {
	return err.Message
}

// LimitError es el error de una operación que rebasó un tope que se libera solo con el
// tiempo, como las invitaciones del día. Until es cuándo se vuelve a poder.
type LimitError struct {
	Message string
	Until   time.Time
}

// Error devuelve el mensaje para el usuario.
func (err *LimitError) Error() string {
	return err.Message
}

// ValidationError es el error de unos datos de entrada que no cumplen las reglas. Fields
// lleva, por cada campo con problema, el mensaje que se muestra junto a él.
type ValidationError struct {
	Fields map[string]string
}

// Error devuelve los mensajes de todos los campos, en orden, para la consola y los registros.
func (err *ValidationError) Error() string {
	names := make([]string, 0, len(err.Fields))
	for name := range err.Fields {
		names = append(names, name)
	}
	sort.Strings(names)
	messages := make([]string, 0, len(names))
	for _, name := range names {
		messages = append(messages, err.Fields[name])
	}
	return strings.Join(messages, " ")
}

// fieldErrors junta los problemas de los campos de una entrada.
type fieldErrors map[string]string

// add anota el problema de un campo.
func (fields fieldErrors) add(field string, message string) {
	fields[field] = message
}

// err devuelve un ValidationError si se anotó algún problema, o nil.
func (fields fieldErrors) err() error {
	if len(fields) == 0 {
		return nil
	}
	return &ValidationError{Fields: fields}
}

// Actor es quien hace una operación en el panel: un superadministrador con sesión.
type Actor struct {
	// UserID es el identificador del superadministrador.
	UserID string
	// IP es la dirección desde la que hace la petición, para la bitácora.
	IP netip.Addr
}

// Caller es un usuario con sesión que hace una operación sobre su propio cliente o sobre uno
// de sus espacios. De él salen el alcance de la transacción (su cliente y su usuario) y el
// autor que queda en la bitácora.
type Caller struct {
	// Identity es el usuario de la sesión.
	Identity auth.Identity
	// IP es la dirección desde la que hace la petición, para la bitácora.
	IP netip.Addr
}

// Service reúne las operaciones del panel del superadministrador y las del titular de un
// cliente sobre el suyo.
type Service struct {
	database *db.DB
	access   *auth.Service
	mail     *notify.Queue
	clock    func() time.Time
	// manualInvitations dice que no hay servidor de correo: el panel entrega a mano los
	// enlaces de invitación (D-049).
	manualInvitations bool
}

// NewService crea el servicio de plataforma. access es el servicio de acceso, con el que se
// crean los enlaces de invitación, y mail la cola en la que se dejan los correos. clock
// devuelve la hora actual; nil usa time.Now.
func NewService(database *db.DB, access *auth.Service, mail *notify.Queue, clock func() time.Time) *Service {
	if clock == nil {
		clock = time.Now
	}
	return &Service{database: database, access: access, mail: mail, clock: clock}
}

// WithoutMailServer indica que no hay servidor de correo configurado (D-049). Desde entonces,
// reenviar una invitación desde el panel devuelve el enlace nuevo para copiarlo en lugar de
// dejarlo en la cola. Se llama una vez, al armar la API, antes de atender peticiones.
func (service *Service) WithoutMailServer() *Service {
	service.manualInvitations = true
	return service
}

// now devuelve la hora actual en UTC, con la precisión de PostgreSQL (microsegundos).
func (service *Service) now() time.Time {
	return service.clock().UTC().Truncate(time.Microsecond)
}

// cleanName deja un nombre (de cliente o de persona) listo para guardarse: sin espacios
// alrededor ni espacios repetidos. Devuelve false si queda vacío, es demasiado largo o trae
// caracteres de control.
func cleanName(name string) (string, bool) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > MaxNameLength {
		return "", false
	}
	for _, character := range name {
		if unicode.IsControl(character) || character == utf8.RuneError {
			return "", false
		}
	}
	return name, true
}

// CleanName es cleanName para los demás paquetes: la misma regla vale para el nombre de un
// espacio o de una persona.
func CleanName(name string) (string, bool) {
	return cleanName(name)
}

// ValidTimezone es validTimezone para los demás paquetes: la zona horaria de un espacio
// cumple la misma regla que la de un cliente.
func ValidTimezone(name string) bool {
	return validTimezone(name)
}

// cleanEmail normaliza un correo y dice si tiene forma válida.
func cleanEmail(email string) (string, bool) {
	email = auth.NormalizeEmail(email)
	return email, auth.ValidEmail(email)
}

// validTimezone dice si un texto es el nombre de una zona horaria conocida, por ejemplo
// «America/Monterrey».
func validTimezone(name string) bool {
	if name == "" || name == "Local" || len(name) > 64 {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

// pageSize devuelve el tamaño de página a usar para el que se pidió.
func pageSize(requested int) int {
	switch {
	case requested <= 0:
		return defaultPageSize
	case requested > maxPageSize:
		return maxPageSize
	default:
		return requested
	}
}

// encodeCursor convierte la llave de orden del último elemento de una página en el cursor de
// la página siguiente.
func encodeCursor(key string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(key))
}

// decodeCursor recupera la llave de orden de un cursor. El cursor vacío es la primera página.
func decodeCursor(cursor string) (string, error) {
	if cursor == "" {
		return "", nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(raw) == 0 || !utf8.Valid(raw) {
		return "", ErrInvalidCursor
	}
	return string(raw), nil
}

// likeEscaper hace que los comodines de LIKE (% y _) que vengan en un texto se tomen como
// texto literal.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// likePattern convierte un texto de búsqueda en un patrón de ILIKE que lo busca en cualquier
// parte. El texto vacío devuelve vacío (sin filtro).
func likePattern(search string) string {
	search = strings.TrimSpace(search)
	if search == "" {
		return ""
	}
	return "%" + likeEscaper.Replace(search) + "%"
}

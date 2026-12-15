// Package ledger contiene lo financiero de un espacio (secciones 7.4, 7.5 y 8 de la
// especificación): cuentas y tarjetas con sus plásticos, categorías, movimientos,
// transferencias, reglas de categorización, fuentes de ingreso y verificaciones de saldo.
//
// Toda operación entra por spaces.InSpace con la acción de la tabla de permisos que le
// corresponde: este paquete no decide roles. La base repite la regla en sus políticas, así que
// un error aquí no expone datos de otro espacio.
//
// Los errores de validación, de conflicto y de «no existe» son los del paquete platform, y los
// de permisos los del paquete spaces, para que la API los traduzca en un solo lugar.
package ledger

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Límites de los datos financieros.
const (
	// MaxAmountCents es el importe más alto que se acepta, en centavos: diez mil millones de
	// unidades. Sirve para atajar errores de captura (un importe con ceros de más).
	MaxAmountCents int64 = 1_000_000_000_000
	// MaxLabelLength es el largo máximo de la etiqueta de un plástico.
	MaxLabelLength = 50
)

// Colors son las claves de la paleta de colores de cuentas y categorías. Es la misma paleta de
// las personas (D-017): la interfaz traduce cada clave a un color del tema claro y del oscuro.
var Colors = spaces.PersonColors

// last4Pattern es la forma de los últimos cuatro dígitos de una cuenta o de un plástico.
var last4Pattern = regexp.MustCompile(`^[0-9]{4}$`)

// Service reúne las operaciones financieras de un espacio.
type Service struct {
	spaces *spaces.Service
	clock  func() time.Time
}

// NewService crea el servicio financiero. spaces es el servicio de espacios, que da la única
// puerta de entrada a un espacio (InSpace). clock devuelve la hora actual; nil usa time.Now.
func NewService(spacesService *spaces.Service, clock func() time.Time) *Service {
	if clock == nil {
		clock = time.Now
	}
	return &Service{spaces: spacesService, clock: clock}
}

// now devuelve la hora actual en UTC, con la precisión de PostgreSQL (microsegundos).
func (service *Service) now() time.Time {
	return service.clock().UTC().Truncate(time.Microsecond)
}

// today devuelve la fecha de hoy en la zona horaria del espacio, que es la que manda en las
// fechas de los movimientos (sección 3.5).
func (service *Service) today(access spaces.Access) time.Time {
	location, err := time.LoadLocation(access.Space.Timezone)
	if err != nil {
		location = time.UTC
	}
	now := service.now().In(location)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// configure corre work como un cambio a la configuración del espacio: lo hace su Titular, y
// no en un espacio archivado.
func (service *Service) configure(ctx context.Context, caller platform.Caller, spaceID string, work func(tx pgx.Tx, access spaces.Access) error) error {
	need := spaces.Need{Action: spaces.ActionConfigure, Write: true}
	return service.spaces.InSpace(ctx, caller, spaceID, need, work)
}

// view corre work como una consulta: la hace cualquier miembro del espacio.
func (service *Service) view(ctx context.Context, caller platform.Caller, spaceID string, work func(tx pgx.Tx, access spaces.Access) error) error {
	return service.spaces.InSpace(ctx, caller, spaceID, spaces.Need{Action: spaces.ActionView}, work)
}

// record escribe en la bitácora del espacio una acción de quien entró a él.
func record(ctx context.Context, tx pgx.Tx, access spaces.Access, action string, entity string, entityID string, before any, after any) error {
	return audit.Record(ctx, tx, audit.Entry{
		ClientID: access.Caller.Identity.ClientID,
		SpaceID:  access.Space.ID,
		UserID:   access.Caller.Identity.UserID,
		Action:   action,
		Entity:   entity,
		EntityID: entityID,
		Before:   before,
		After:    after,
		IP:       access.Caller.IP,
	})
}

// recordChanges escribe en la bitácora un cambio, solo con los campos que cambiaron. Si nada
// cambió no escribe nada y devuelve false.
func recordChanges(ctx context.Context, tx pgx.Tx, access spaces.Access, action string, entity string, entityID string, before map[string]any, after map[string]any) (bool, error) {
	changedBefore, changedAfter := audit.Changes(before, after)
	if changedAfter == nil {
		return false, nil
	}
	return true, record(ctx, tx, access, action, entity, entityID, changedBefore, changedAfter)
}

// problems junta los problemas de validación de una petición, por campo, y el primer error de
// la base que aparezca al revisarlos. Así una revisión señala todos los campos de una vez.
type problems struct {
	fields  map[string]string
	failure error
}

// newProblems crea una lista de problemas vacía.
func newProblems() *problems {
	return &problems{fields: map[string]string{}}
}

// add anota un problema en un campo. Si el campo ya tenía uno, se queda el primero.
func (list *problems) add(field string, message string) {
	if _, taken := list.fields[field]; !taken {
		list.fields[field] = message
	}
}

// addError anota el resultado de una revisión: nada si es nil, un problema del campo si es
// un problemError, y cualquier otro error como falla de la base.
func (list *problems) addError(field string, err error) {
	var reason problemError
	switch {
	case err == nil:
	case errors.As(err, &reason):
		list.add(field, string(reason))
	case list.failure == nil:
		list.failure = err
	}
}

// err devuelve la falla de la base si hubo una; si no, un platform.ValidationError con los
// problemas, o nil si no hay ninguno.
func (list *problems) err() error {
	if list.failure != nil {
		return list.failure
	}
	if len(list.fields) == 0 {
		return nil
	}
	return &platform.ValidationError{Fields: list.fields}
}

// problemError es un problema de validación que una revisión devuelve sin saber en qué campo
// se anota. Su texto se muestra al usuario.
type problemError string

// Error devuelve el mensaje del problema.
func (reason problemError) Error() string {
	return string(reason)
}

// problem crea un problemError.
func problem(message string) error {
	return problemError(message)
}

// cleanText deja un texto corto (una etiqueta) listo para guardarse: sin espacios alrededor ni
// repetidos y sin caracteres de control. Devuelve false si queda vacío o pasa del largo.
func cleanText(text string, maxLength int) (string, bool) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || utf8.RuneCountInString(text) > maxLength {
		return "", false
	}
	for _, character := range text {
		if unicode.IsControl(character) || character == utf8.RuneError {
			return "", false
		}
	}
	return text, true
}

// validColor dice si un color es una clave de la paleta.
func validColor(color string) bool {
	return slices.Contains(Colors, color)
}

// validAmount dice si un importe en centavos está dentro del rango que se acepta. allowNegative
// permite importes negativos (un saldo inicial en contra).
func validAmount(cents int64, allowNegative bool) bool {
	if cents < 0 && !allowNegative {
		return false
	}
	return cents >= -MaxAmountCents && cents <= MaxAmountCents
}

// parseDate lee una fecha AAAA-MM-DD. Devuelve false si no tiene esa forma o no existe.
func parseDate(text string) (time.Time, bool) {
	date, err := time.Parse(time.DateOnly, strings.TrimSpace(text))
	if err != nil {
		return time.Time{}, false
	}
	return date, true
}

// nullable convierte un texto vacío en NULL.
func nullable(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// textOrNil convierte un texto vacío en un puntero nulo, para las respuestas en JSON.
func textOrNil(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// textOf devuelve el texto de un puntero, o vacío si es nulo.
func textOf(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

// nextColor devuelve el primer color de la paleta que no usa ninguna fila en uso de la consulta
// dada (que devuelve la columna color), o el que sigue en la rueda si ya se usan todos.
func nextColor(ctx context.Context, tx pgx.Tx, query string, arguments ...any) (string, error) {
	rows, err := tx.Query(ctx, query, arguments...)
	if err != nil {
		return "", fmt.Errorf("finanzas: no se pudieron leer los colores en uso: %w", err)
	}
	used, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", fmt.Errorf("finanzas: no se pudieron leer los colores en uso: %w", err)
	}
	for _, color := range Colors {
		if !slices.Contains(used, color) {
			return color, nil
		}
	}
	return Colors[len(used)%len(Colors)], nil
}

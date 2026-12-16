package audit

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
)

// Límites del tamaño de página de la consulta de bitácora.
const (
	defaultPageSize = 50
	maxPageSize     = 200
)

// ErrInvalidCursor es el error de una consulta cuyo cursor de paginación no es válido.
var ErrInvalidCursor = errors.New("el cursor de paginación no es válido")

// Filter son los filtros de la consulta de bitácora de plataforma.
type Filter struct {
	// Category filtra por el prefijo de la acción: «auth», «client», «user» o «superadmin».
	// Vacío no filtra.
	Category string
	// Search busca en el nombre y el correo de quien hizo la acción, del usuario afectado, en
	// el nombre del cliente y en el correo de los intentos de acceso sin cuenta. Vacío no filtra.
	Search string
	// From y To acotan la fecha: desde From (incluido) hasta To (excluido). El valor cero no acota.
	From time.Time
	To   time.Time
	// Cursor es el valor de NextCursor de la página anterior. Vacío pide la primera página.
	Cursor string
	// Limit es el tamaño de página. Cero usa el tamaño por omisión.
	Limit int
}

// Item es un registro de bitácora listo para mostrarse.
type Item struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Action    string    `json:"action"`
	Entity    string    `json:"entity"`
	EntityID  string    `json:"entity_id"`
	// Actor es quien hizo la acción. Vacío si no hubo usuario.
	ActorID    string `json:"actor_id"`
	ActorName  string `json:"actor_name"`
	ActorEmail string `json:"actor_email"`
	// Target describe la entidad afectada: el correo del usuario, el nombre del cliente o del
	// banco, o el código de la moneda.
	Target string `json:"target"`
	// ClientName es el cliente al que pertenece el registro. Vacío en acciones de plataforma.
	ClientName string          `json:"client_name"`
	IP         string          `json:"ip"`
	Before     json.RawMessage `json:"before"`
	After      json.RawMessage `json:"after"`
}

// Page es una página de registros, de más reciente a más antiguo.
type Page struct {
	Items []Item `json:"items"`
	// NextCursor es el cursor de la página siguiente. Vacío si ya no hay más.
	NextCursor string `json:"next_cursor"`
}

// ListPlatform devuelve una página de la bitácora de plataforma: clientes, usuarios, catálogo y
// accesos. La transacción debe tener alcance de plataforma; la política de la tabla ya
// excluye los registros de espacios (lo financiero), y la consulta lo repite por claridad.
func ListPlatform(ctx context.Context, tx pgx.Tx, filter Filter) (Page, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = defaultPageSize
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}

	var cursorTime any
	var cursorID any
	if filter.Cursor != "" {
		at, id, err := decodeCursor(filter.Cursor)
		if err != nil {
			return Page{}, err
		}
		cursorTime, cursorID = at, id
	}

	const query = `
		SELECT
			a.id,
			a.created_at,
			a.action,
			a.entity,
			coalesce(a.entity_id::text, ''),
			coalesce(a.user_id::text, ''),
			coalesce(actor.name, ''),
			coalesce(actor.email, ''),
			coalesce(
				target_user.email,
				target_client.name,
				target_bank.name,
				CASE WHEN a.entity = 'currency' THEN a.after ->> 'code' END,
				''
			),
			coalesce(owner_client.name, ''),
			coalesce(host(a.ip), ''),
			a.before,
			a.after
		FROM audit_log a
		LEFT JOIN users actor
			ON actor.id = a.user_id
		LEFT JOIN users target_user
			ON a.entity = 'user' AND target_user.id = a.entity_id
		LEFT JOIN clients target_client
			ON a.entity = 'client' AND target_client.id = a.entity_id
		LEFT JOIN banks target_bank
			ON a.entity = 'bank' AND target_bank.id = a.entity_id
		LEFT JOIN clients owner_client
			ON owner_client.id = a.client_id
		WHERE a.space_id IS NULL
		  AND ($1 = '' OR a.action LIKE $1)
		  AND (
				$2 = ''
				OR actor.name ILIKE $2
				OR actor.email ILIKE $2
				OR target_user.email ILIKE $2
				OR target_user.name ILIKE $2
				OR target_client.name ILIKE $2
				OR target_bank.name ILIKE $2
				OR owner_client.name ILIKE $2
				OR a.after ->> 'email' ILIKE $2
		  )
		  AND ($3::timestamptz IS NULL OR a.created_at >= $3)
		  AND ($4::timestamptz IS NULL OR a.created_at < $4)
		  AND ($5::timestamptz IS NULL OR (a.created_at, a.id) < ($5, $6::uuid))
		ORDER BY a.created_at DESC, a.id DESC
		LIMIT $7`

	// Se pide una fila de más para saber si hay página siguiente.
	rows, err := tx.Query(ctx, query,
		categoryPattern(filter.Category),
		likePattern(filter.Search),
		timeOrNull(filter.From),
		timeOrNull(filter.To),
		cursorTime,
		cursorID,
		limit+1,
	)
	if err != nil {
		return Page{}, fmt.Errorf("bitácora: no se pudo consultar: %w", err)
	}
	defer rows.Close()

	page := Page{Items: []Item{}}
	for rows.Next() {
		var item Item
		var before, after []byte
		err := rows.Scan(
			&item.ID,
			&item.CreatedAt,
			&item.Action,
			&item.Entity,
			&item.EntityID,
			&item.ActorID,
			&item.ActorName,
			&item.ActorEmail,
			&item.Target,
			&item.ClientName,
			&item.IP,
			&before,
			&after,
		)
		if err != nil {
			return Page{}, fmt.Errorf("bitácora: no se pudo leer un registro: %w", err)
		}
		item.Before = rawOrNull(before)
		item.After = rawOrNull(after)
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("bitácora: no se pudo leer la consulta: %w", err)
	}

	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		last := page.Items[limit-1]
		page.NextCursor = encodeCursor(last.CreatedAt, last.ID)
	}
	return page, nil
}

// likeEscaper hace que los comodines de LIKE (% y _) que vengan en un texto se tomen como
// texto literal.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// likePattern convierte el texto de búsqueda en un patrón de ILIKE que lo busca en cualquier
// parte.
func likePattern(search string) string {
	search = strings.TrimSpace(search)
	if search == "" {
		return ""
	}
	return "%" + likeEscaper.Replace(search) + "%"
}

// categoryPattern convierte una categoría («auth», «client»…) en el patrón de LIKE de sus
// acciones («auth.%»). Vacía no filtra.
func categoryPattern(category string) string {
	category = strings.TrimSpace(category)
	if category == "" {
		return ""
	}
	return likeEscaper.Replace(category) + ".%"
}

// timeOrNull convierte la fecha cero en NULL.
func timeOrNull(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

// rawOrNull devuelve el JSON tal cual, o «null» si la columna venía vacía.
func rawOrNull(value []byte) json.RawMessage {
	if len(value) == 0 {
		return json.RawMessage("null")
	}
	return json.RawMessage(value)
}

// encodeCursor arma el cursor de paginación con la fecha y el identificador del último
// registro de la página.
func encodeCursor(at time.Time, id string) string {
	raw := at.UTC().Format(time.RFC3339Nano) + "|" + id
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeCursor interpreta un cursor producido por encodeCursor. El identificador tiene que
// tener la forma de un UUID: si no, la consulta fallaría al convertirlo y respondería con un
// error interno en lugar de decir que el cursor no es válido.
func decodeCursor(cursor string) (time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}
	stamp, id, found := strings.Cut(string(raw), "|")
	if !found || !db.IsUUID(id) {
		return time.Time{}, "", ErrInvalidCursor
	}
	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}
	return at, id, nil
}

// SpaceFilter son los filtros de la bitácora de un espacio (sección 14): fecha, usuario, tipo
// de entidad y acción.
type SpaceFilter struct {
	// UserID deja solo lo que hizo ese usuario. Vacío no filtra.
	UserID string
	// Entity deja solo los registros de ese tipo de entidad (una de SpaceEntities). Vacío no filtra.
	Entity string
	// Action deja solo los registros de esa acción (una de SpaceActions). Vacío no filtra.
	Action string
	// From y To acotan la fecha: desde From (incluido) hasta To (excluido). El valor cero no acota.
	From time.Time
	To   time.Time
	// Cursor es el valor de NextCursor de la página anterior. Vacío pide la primera página.
	Cursor string
	// Limit es el tamaño de página. Cero usa el tamaño por omisión.
	Limit int
}

// ListSpace devuelve una página de la bitácora de un espacio, de lo más reciente a lo más
// antiguo. La transacción debe tener el alcance de un usuario que sea Titular del espacio: la
// política de la tabla no deja leerla a nadie más, y quien llama ya lo comprobó con el
// servicio de autorización.
//
// Los nombres de quien hizo cada cosa y del usuario afectado salen del directorio del cliente
// (la vista client_directory), no de la tabla users, que con alcance de usuario solo deja ver
// la fila propia.
func ListSpace(ctx context.Context, tx pgx.Tx, spaceID string, filter SpaceFilter) (Page, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = defaultPageSize
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}

	var cursorTime any
	var cursorID any
	if filter.Cursor != "" {
		at, id, err := decodeCursor(filter.Cursor)
		if err != nil {
			return Page{}, err
		}
		cursorTime, cursorID = at, id
	}

	const query = `
		SELECT
			a.id,
			a.created_at,
			a.action,
			a.entity,
			coalesce(a.entity_id::text, ''),
			coalesce(a.user_id::text, ''),
			coalesce(actor.name, ''),
			coalesce(actor.email, ''),
			coalesce(
				target_person.name,
				target_member.name,
				target_space.name,
				target_account.name,
				target_category.name,
				plastic_account.name || ' · ' || plastic_person.name,
				nullif(target_transaction.description, ''),
				to_char(target_transaction.date, 'YYYY-MM-DD'),
				nullif(transfer_leg.description, ''),
				to_char(transfer_leg.date, 'YYYY-MM-DD'),
				target_rate.currency || ' · ' || to_char(target_rate.rate_date, 'YYYY-MM-DD'),
				CASE
					WHEN a.entity = 'exchange_rate' THEN (a.before ->> 'currency') || ' · ' || (a.before ->> 'rate_date')
				END,
				target_rule.pattern,
				target_income.name,
				check_account.name || ' · ' || target_check.check_date::text,
				period_account.name || ' · ' || to_char(target_period.statement_date, 'YYYY-MM-DD'),
				plan_account.name || ' · ' || nullif(plan_purchase.description, ''),
				plan_account.name || ' · ' || to_char(plan_purchase.date, 'YYYY-MM-DD'),
				CASE
					WHEN a.entity = 'rule' THEN a.before ->> 'pattern'
				END,
				''
			),
			coalesce(host(a.ip), ''),
			a.before,
			a.after
		FROM audit_log a
		LEFT JOIN client_directory actor
			ON actor.id = a.user_id
		LEFT JOIN people target_person
			ON a.entity = 'person' AND target_person.id = a.entity_id
		LEFT JOIN client_directory target_member
			ON a.entity = 'member' AND target_member.id = a.entity_id
		LEFT JOIN spaces target_space
			ON a.entity = 'space' AND target_space.id = a.entity_id
		LEFT JOIN accounts target_account
			ON a.entity = 'account' AND target_account.id = a.entity_id
		LEFT JOIN categories target_category
			ON a.entity = 'category' AND target_category.id = a.entity_id
		LEFT JOIN card_plastics target_plastic
			ON a.entity = 'plastic' AND target_plastic.id = a.entity_id
		LEFT JOIN accounts plastic_account
			ON plastic_account.id = target_plastic.account_id
		LEFT JOIN people plastic_person
			ON plastic_person.id = target_plastic.person_id
		LEFT JOIN transactions target_transaction
			ON a.entity = 'transaction' AND target_transaction.id = a.entity_id
		LEFT JOIN transactions transfer_leg
			ON a.entity = 'transfer' AND transfer_leg.transfer_id = a.entity_id AND transfer_leg.direction = 'out'
		LEFT JOIN exchange_rates target_rate
			ON a.entity = 'exchange_rate' AND target_rate.id = a.entity_id
		LEFT JOIN categorization_rules target_rule
			ON a.entity = 'rule' AND target_rule.id = a.entity_id
		LEFT JOIN income_sources target_income
			ON a.entity = 'income_source' AND target_income.id = a.entity_id
		LEFT JOIN balance_checks target_check
			ON a.entity = 'balance_check' AND target_check.id = a.entity_id
		LEFT JOIN accounts check_account
			ON check_account.id = target_check.account_id
		LEFT JOIN card_periods target_period
			ON a.entity = 'card_period' AND target_period.id = a.entity_id
		LEFT JOIN accounts period_account
			ON period_account.id = target_period.account_id
		LEFT JOIN installment_plans target_plan
			ON a.entity = 'installment_plan' AND target_plan.id = a.entity_id
		LEFT JOIN accounts plan_account
			ON plan_account.id = target_plan.account_id
		LEFT JOIN transactions plan_purchase
			ON plan_purchase.installment_plan_id = target_plan.id AND plan_purchase.type = 'expense'
		WHERE a.space_id = $1
		  AND ($2::uuid IS NULL OR a.user_id = $2)
		  AND ($3::text IS NULL OR a.entity = $3)
		  AND ($4::text IS NULL OR a.action = $4)
		  AND ($5::timestamptz IS NULL OR a.created_at >= $5)
		  AND ($6::timestamptz IS NULL OR a.created_at < $6)
		  AND ($7::timestamptz IS NULL OR (a.created_at, a.id) < ($7, $8::uuid))
		ORDER BY a.created_at DESC, a.id DESC
		LIMIT $9`

	// Se pide una fila de más para saber si hay página siguiente.
	rows, err := tx.Query(ctx, query,
		spaceID,
		nullable(filter.UserID),
		nullable(filter.Entity),
		nullable(filter.Action),
		timeOrNull(filter.From),
		timeOrNull(filter.To),
		cursorTime,
		cursorID,
		limit+1,
	)
	if err != nil {
		return Page{}, fmt.Errorf("bitácora: no se pudo consultar la del espacio: %w", err)
	}
	defer rows.Close()

	page := Page{Items: []Item{}}
	for rows.Next() {
		var item Item
		var before, after []byte
		err := rows.Scan(
			&item.ID,
			&item.CreatedAt,
			&item.Action,
			&item.Entity,
			&item.EntityID,
			&item.ActorID,
			&item.ActorName,
			&item.ActorEmail,
			&item.Target,
			&item.IP,
			&before,
			&after,
		)
		if err != nil {
			return Page{}, fmt.Errorf("bitácora: no se pudo leer un registro: %w", err)
		}
		item.Before = rawOrNull(before)
		item.After = rawOrNull(after)
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("bitácora: no se pudo leer la consulta: %w", err)
	}

	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		last := page.Items[limit-1]
		page.NextCursor = encodeCursor(last.CreatedAt, last.ID)
	}
	return page, nil
}

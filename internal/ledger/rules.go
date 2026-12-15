package ledger

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/merchant"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Formas de comparar de una regla (sección 8.5). «Contiene» y «empieza con» comparan el
// comercio normalizado (sección 12.1), así que no importan mayúsculas, acentos ni folios; la
// expresión regular se compara con la descripción original, sin distinguir mayúsculas.
const (
	MatchContains   = "contains"
	MatchStartsWith = "starts_with"
	MatchRegex      = "regex"
)

// Orígenes de una regla: la escribió el Titular o salió de corregir un movimiento.
const (
	RuleManual  = "manual"
	RuleLearned = "learned"
)

// Límites de las reglas.
const (
	// MaxPatternLength es el largo máximo del texto de una regla, como en la tabla.
	MaxPatternLength = 200
	// ruleTestScan es cuántos movimientos recientes revisa la prueba de una regla, y
	// ruleTestMatches cuántas coincidencias devuelve como mucho.
	ruleTestScan    = 500
	ruleTestMatches = 50
)

// interestKeywords son las palabras clave que proponen la categoría de sistema «Intereses y
// comisiones» en cualquier espacio (sección 8.5), ya normalizadas como merchant.Key. Se buscan
// como palabras completas dentro del comercio normalizado.
var interestKeywords = []string{
	"INTERES",
	"INTERESES",
	"COMISION",
	"COMISIONES",
	"IVA COMISION",
	"IVA INTERES",
	"IVA INTERESES",
	"ANUALIDAD",
	"CARGO POR PAGO TARDIO",
	"PAGO TARDIO",
	"CUOTA ANUAL",
	"MEMBRESIA ANUAL",
}

// Rule es una regla de categorización del espacio, con los nombres de lo que propone.
type Rule struct {
	ID          string  `json:"id"`
	MatchType   string  `json:"match_type"`
	Pattern     string  `json:"pattern"`
	AccountID   *string `json:"account_id"`
	AccountName string  `json:"account_name"`
	CategoryID  string  `json:"category_id"`
	// CategoryName y CategoryKind son los de la categoría que propone.
	CategoryName string    `json:"category_name"`
	CategoryKind string    `json:"category_kind"`
	PersonID     *string   `json:"person_id"`
	PersonName   string    `json:"person_name"`
	IsBusiness   *bool     `json:"is_business"`
	Priority     int       `json:"priority"`
	Hits         int       `json:"hits"`
	CreatedFrom  string    `json:"created_from"`
	CreatedAt    time.Time `json:"created_at"`
}

// RuleInput son los datos de una regla en el alta y en la edición (que manda todos).
type RuleInput struct {
	MatchType string
	Pattern   string
	// AccountID limita la regla a los movimientos de una cuenta. Vacío aplica a todas.
	AccountID  string
	CategoryID string
	// PersonID e IsBusiness, si vienen, también se proponen.
	PersonID   string
	IsBusiness *bool
	// Priority es el orden en que se prueban las reglas, de menor a mayor. Nil conserva el
	// actual o, en el alta, la pone al final.
	Priority *int
}

// RuleTest es el resultado de probar una regla contra los movimientos recientes del espacio.
type RuleTest struct {
	// Scanned es cuántos movimientos se revisaron (los más recientes).
	Scanned int `json:"scanned"`
	// Items son los que coinciden, hasta 50, de lo más reciente a lo más antiguo.
	Items []Transaction `json:"items"`
}

// ruleColumns es la lista de columnas con las que se lee una regla. Va con ruleFrom.
const ruleColumns = `
			r.id,
			r.match_type,
			r.pattern,
			coalesce(r.account_id::text, ''),
			coalesce(a.name, ''),
			r.category_id,
			c.name,
			c.kind,
			coalesce(r.person_id::text, ''),
			coalesce(p.name, ''),
			r.is_business,
			r.priority,
			r.hits,
			r.created_from,
			r.created_at`

// ruleFrom es el origen de las consultas de reglas: la regla con su cuenta, categoría y persona.
const ruleFrom = `
		FROM categorization_rules r
		JOIN categories c
			ON c.id = r.category_id
		LEFT JOIN accounts a
			ON a.id = r.account_id
		LEFT JOIN people p
			ON p.id = r.person_id`

// scanRule lee una fila con las columnas de ruleColumns.
func scanRule(row pgx.Row) (Rule, error) {
	var (
		rule            Rule
		account, person string
	)
	err := row.Scan(
		&rule.ID,
		&rule.MatchType,
		&rule.Pattern,
		&account,
		&rule.AccountName,
		&rule.CategoryID,
		&rule.CategoryName,
		&rule.CategoryKind,
		&person,
		&rule.PersonName,
		&rule.IsBusiness,
		&rule.Priority,
		&rule.Hits,
		&rule.CreatedFrom,
		&rule.CreatedAt,
	)
	rule.AccountID = textOrNil(account)
	rule.PersonID = textOrNil(person)
	return rule, err
}

// findRule lee una regla del espacio. lock bloquea su fila. Devuelve platform.ErrNotFound si no
// existe en ese espacio.
func findRule(ctx context.Context, tx pgx.Tx, spaceID string, id string, lock bool) (Rule, error) {
	if !db.IsUUID(id) {
		return Rule{}, platform.ErrNotFound
	}
	query := `
		SELECT` + ruleColumns + ruleFrom + `
		WHERE r.space_id = $1
		  AND r.id = $2`
	if lock {
		query += `
		FOR UPDATE OF r`
	}
	rule, err := scanRule(tx.QueryRow(ctx, query, spaceID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Rule{}, platform.ErrNotFound
	}
	if err != nil {
		return Rule{}, fmt.Errorf("finanzas: no se pudo leer la regla: %w", err)
	}
	return rule, nil
}

// Rules devuelve las reglas del espacio en el orden en que se prueban. Las ve cualquier
// miembro; las administra el Titular.
func (service *Service) Rules(ctx context.Context, caller platform.Caller, spaceID string) ([]Rule, error) {
	var rules []Rule
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		var err error
		rules, err = listRules(ctx, tx, access.Space.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return rules, nil
}

// listRules lee las reglas de un espacio por prioridad y, en empate, de la más antigua a la
// más nueva.
func listRules(ctx context.Context, tx pgx.Tx, spaceID string) ([]Rule, error) {
	query := `
		SELECT` + ruleColumns + ruleFrom + `
		WHERE r.space_id = $1
		ORDER BY
			r.priority,
			r.created_at,
			r.id`
	rows, err := tx.Query(ctx, query, spaceID)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron listar las reglas: %w", err)
	}
	rules, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Rule, error) {
		return scanRule(row)
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudo leer una regla: %w", err)
	}
	return rules, nil
}

// CreateRule da de alta una regla manual. Es parte de la configuración del espacio: la hace su
// Titular.
func (service *Service) CreateRule(ctx context.Context, caller platform.Caller, spaceID string, input RuleInput) (Rule, error) {
	var created Rule
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		row := checkRule(ctx, tx, access.Space.ID, input, nil, problems)
		if err := problems.err(); err != nil {
			return err
		}
		if input.Priority == nil {
			last, err := edgePriority(ctx, tx, access.Space.ID, "max")
			if err != nil {
				return err
			}
			row.priority = last + 10
		}
		id, err := insertRule(ctx, tx, access, row, RuleManual)
		if err != nil {
			return err
		}
		created, err = findRule(ctx, tx, access.Space.ID, id, false)
		return err
	})
	if err != nil {
		return Rule{}, err
	}
	return created, nil
}

// UpdateRule cambia una regla. Una regla aprendida que el Titular edita sigue contando como
// aprendida: su origen no cambia.
func (service *Service) UpdateRule(ctx context.Context, caller platform.Caller, spaceID string, ruleID string, input RuleInput) (Rule, error) {
	var updated Rule
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		current, err := findRule(ctx, tx, access.Space.ID, ruleID, true)
		if err != nil {
			return err
		}
		problems := newProblems()
		row := checkRule(ctx, tx, access.Space.ID, input, &current, problems)
		if err := problems.err(); err != nil {
			return err
		}
		before := ruleFieldsOf(current)
		after := row.fields()
		if _, changed := audit.Changes(before, after); changed != nil {
			const save = `
				UPDATE categorization_rules
				SET
					match_type = $2,
					pattern = $3,
					account_id = $4,
					category_id = $5,
					person_id = $6,
					is_business = $7,
					priority = $8
				WHERE id = $1`
			_, err := tx.Exec(ctx, save,
				current.ID,
				row.matchType,
				row.pattern,
				nullable(row.accountID),
				row.categoryID,
				nullable(row.personID),
				row.isBusiness,
				row.priority,
			)
			if err != nil {
				return err
			}
			if _, err := recordChanges(ctx, tx, access, audit.ActionRuleUpdated, audit.EntityRule, current.ID, before, after); err != nil {
				return err
			}
		}
		updated, err = findRule(ctx, tx, access.Space.ID, current.ID, false)
		return err
	})
	if err != nil {
		return Rule{}, err
	}
	return updated, nil
}

// DeleteRule borra una regla. Los movimientos que categorizó no cambian.
func (service *Service) DeleteRule(ctx context.Context, caller platform.Caller, spaceID string, ruleID string) error {
	return service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		current, err := findRule(ctx, tx, access.Space.ID, ruleID, true)
		if err != nil {
			return err
		}
		const remove = `
			DELETE FROM categorization_rules
			WHERE id = $1`
		if _, err := tx.Exec(ctx, remove, current.ID); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionRuleDeleted, audit.EntityRule, current.ID, ruleFieldsOf(current), nil)
	})
}

// MoveRule sube o baja una regla un lugar en el orden en que se prueban, intercambiando su
// prioridad con la de su vecina. up indica hacia dónde.
func (service *Service) MoveRule(ctx context.Context, caller platform.Caller, spaceID string, ruleID string, up bool) ([]Rule, error) {
	var rules []Rule
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		if _, err := findRule(ctx, tx, access.Space.ID, ruleID, true); err != nil {
			return err
		}
		ordered, err := listRules(ctx, tx, access.Space.ID)
		if err != nil {
			return err
		}
		index := -1
		for position, rule := range ordered {
			if rule.ID == ruleID {
				index = position
			}
		}
		neighbor := index + 1
		if up {
			neighbor = index - 1
		}
		if neighbor >= 0 && neighbor < len(ordered) {
			// Se renumera toda la lista de 10 en 10 con las dos intercambiadas: así un empate de
			// prioridades no deja el cambio sin efecto.
			ordered[index], ordered[neighbor] = ordered[neighbor], ordered[index]
			const save = `
				UPDATE categorization_rules
				SET priority = $2
				WHERE id = $1
				  AND priority <> $2`
			for position, rule := range ordered {
				if _, err := tx.Exec(ctx, save, rule.ID, (position+1)*10); err != nil {
					return err
				}
			}
			err := record(ctx, tx, access, audit.ActionRuleUpdated, audit.EntityRule, ruleID,
				map[string]any{"position": index + 1},
				map[string]any{"position": neighbor + 1},
			)
			if err != nil {
				return err
			}
		}
		rules, err = listRules(ctx, tx, access.Space.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return rules, nil
}

// TestRule prueba una regla (guardada o no) contra los movimientos recientes del espacio y
// devuelve los que coinciden. No cambia nada. La usa el Titular al administrar las reglas.
func (service *Service) TestRule(ctx context.Context, caller platform.Caller, spaceID string, input RuleInput) (RuleTest, error) {
	result := RuleTest{Items: []Transaction{}}
	need := spaces.Need{Action: spaces.ActionConfigure}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		matcher := compileMatcher(input.MatchType, input.Pattern, input.AccountID, problems)
		if input.AccountID != "" && !db.IsUUID(input.AccountID) {
			problems.add("account_id", "Elige una cuenta del espacio.")
		}
		if err := problems.err(); err != nil {
			return err
		}
		query := `
			SELECT` + transactionColumns + transactionFrom + `
			WHERE t.space_id = $1
			  AND t.deleted_at IS NULL
			  AND t.type IN ('expense', 'income', 'refund')
			ORDER BY
				t.date DESC,
				t.created_at DESC,
				t.id DESC
			LIMIT $2`
		rows, err := tx.Query(ctx, query, access.Space.ID, ruleTestScan)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudieron leer los movimientos recientes: %w", err)
		}
		recent, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Transaction, error) {
			return scanTransaction(row)
		})
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo leer un movimiento: %w", err)
		}
		result.Scanned = len(recent)
		for _, item := range recent {
			if len(result.Items) == ruleTestMatches {
				break
			}
			if matcher.matches(item.AccountID, item.Description, item.MerchantKey) {
				item.CanEdit = canEdit(access, item)
				result.Items = append(result.Items, item)
			}
		}
		return nil
	})
	if err != nil {
		return RuleTest{}, err
	}
	return result, nil
}

// LearnRule crea la regla «aprendida» de un movimiento: los movimientos futuros con su mismo
// comercio (merchant_key) se proponen en su categoría (sección 8.5, «¿aplicar a futuros?»).
// Si ya hay una regla aprendida para ese comercio, se le cambia la categoría. Las aprendidas
// van antes que las demás: son correcciones puntuales del Titular.
func (service *Service) LearnRule(ctx context.Context, caller platform.Caller, spaceID string, transactionID string) (Rule, error) {
	var learned Rule
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		item, err := findTransaction(ctx, tx, access.Space.ID, transactionID, false)
		if err != nil {
			return err
		}
		if item.Type != TypeExpense && item.Type != TypeIncome && item.Type != TypeRefund {
			return &platform.ConflictError{Message: "Solo los gastos, ingresos y devoluciones se categorizan con reglas."}
		}
		if item.MerchantKey == "" || item.CategoryID == nil {
			return &platform.ConflictError{Message: "Este movimiento no tiene un comercio reconocible para crear una regla."}
		}
		const existing = `
			SELECT id
			FROM categorization_rules
			WHERE space_id = $1
			  AND created_from = 'learned'
			  AND match_type = 'contains'
			  AND pattern = $2
			  AND account_id IS NULL
			FOR UPDATE`
		var ruleID string
		err = tx.QueryRow(ctx, existing, access.Space.ID, item.MerchantKey).Scan(&ruleID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			first, err := edgePriority(ctx, tx, access.Space.ID, "min")
			if err != nil {
				return err
			}
			// Va antes que todas; si ya se llegó al límite de prioridad, comparte la primera.
			priority := first - 10
			if priority < -platform.MaxSortOrder {
				priority = first
			}
			row := ruleRow{
				matchType:  MatchContains,
				pattern:    item.MerchantKey,
				categoryID: *item.CategoryID,
				priority:   priority,
			}
			if ruleID, err = insertRule(ctx, tx, access, row, RuleLearned); err != nil {
				return err
			}
		case err != nil:
			return fmt.Errorf("finanzas: no se pudo buscar la regla aprendida: %w", err)
		default:
			current, err := findRule(ctx, tx, access.Space.ID, ruleID, true)
			if err != nil {
				return err
			}
			if current.CategoryID != *item.CategoryID {
				const save = `
					UPDATE categorization_rules
					SET category_id = $2
					WHERE id = $1`
				if _, err := tx.Exec(ctx, save, ruleID, *item.CategoryID); err != nil {
					return err
				}
				err := record(ctx, tx, access, audit.ActionRuleUpdated, audit.EntityRule, ruleID,
					map[string]any{"category_id": current.CategoryID},
					map[string]any{"category_id": *item.CategoryID},
				)
				if err != nil {
					return err
				}
			}
		}
		learned, err = findRule(ctx, tx, access.Space.ID, ruleID, false)
		return err
	})
	if err != nil {
		return Rule{}, err
	}
	return learned, nil
}

// ruleRow son los valores ya validados de una regla.
type ruleRow struct {
	matchType  string
	pattern    string
	accountID  string
	categoryID string
	personID   string
	isBusiness *bool
	priority   int
}

// insertRule guarda una regla nueva, ya validada, y deja su alta en la bitácora. Devuelve su
// identificador.
func insertRule(ctx context.Context, tx pgx.Tx, access spaces.Access, row ruleRow, createdFrom string) (string, error) {
	id := db.NewID()
	const insert = `
		INSERT INTO categorization_rules (
			id,
			client_id,
			space_id,
			match_type,
			pattern,
			account_id,
			category_id,
			person_id,
			is_business,
			priority,
			created_from
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`
	_, err := tx.Exec(ctx, insert,
		id,
		access.Caller.Identity.ClientID,
		access.Space.ID,
		row.matchType,
		row.pattern,
		nullable(row.accountID),
		row.categoryID,
		nullable(row.personID),
		row.isBusiness,
		row.priority,
		createdFrom,
	)
	if err != nil {
		return "", err
	}
	after := row.fields()
	after["created_from"] = createdFrom
	return id, record(ctx, tx, access, audit.ActionRuleCreated, audit.EntityRule, id, nil, after)
}

// edgePriority devuelve la prioridad más baja («min») o más alta («max») de las reglas del
// espacio, o cero si no hay reglas.
func edgePriority(ctx context.Context, tx pgx.Tx, spaceID string, edge string) (int, error) {
	query := `
		SELECT coalesce(max(priority), 0)
		FROM categorization_rules
		WHERE space_id = $1`
	if edge == "min" {
		query = `
		SELECT coalesce(min(priority), 0)
		FROM categorization_rules
		WHERE space_id = $1`
	}
	var priority int
	if err := tx.QueryRow(ctx, query, spaceID).Scan(&priority); err != nil {
		return 0, fmt.Errorf("finanzas: no se pudo leer la prioridad de las reglas: %w", err)
	}
	return priority, nil
}

// checkRule valida los datos de una regla y los deja listos para guardarse. current es la regla
// como está (nil en el alta): su cuenta, categoría y persona se aceptan aunque se hayan
// archivado. Los problemas (y una falla de la base, si la hay) se anotan en problems.
func checkRule(ctx context.Context, tx pgx.Tx, spaceID string, input RuleInput, current *Rule, problems *problems) ruleRow {
	row := ruleRow{matchType: input.MatchType, isBusiness: input.IsBusiness}
	compileMatcher(input.MatchType, input.Pattern, "", problems)
	row.pattern = strings.TrimSpace(input.Pattern)

	if input.AccountID != "" {
		account, err := findAccount(ctx, tx, spaceID, input.AccountID, false)
		kept := current != nil && textOf(current.AccountID) == input.AccountID
		switch {
		case errors.Is(err, platform.ErrNotFound):
			problems.add("account_id", "Elige una cuenta del espacio.")
		case err != nil:
			problems.addError("account_id", err)
		case account.ArchivedAt != nil && !kept:
			problems.add("account_id", "Esa cuenta está archivada.")
		default:
			row.accountID = account.ID
		}
	}

	if input.CategoryID == "" {
		problems.add("category_id", "Elige la categoría que propone la regla.")
	} else {
		category, err := findCategory(ctx, tx, spaceID, input.CategoryID, false)
		kept := current != nil && current.CategoryID == input.CategoryID
		switch {
		case errors.Is(err, platform.ErrNotFound):
			problems.add("category_id", "Elige una categoría del espacio.")
		case err != nil:
			problems.addError("category_id", err)
		case category.ArchivedAt != nil && !kept:
			problems.add("category_id", "Esa categoría está archivada.")
		default:
			row.categoryID = category.ID
		}
	}

	if input.PersonID != "" {
		kept := ""
		if current != nil {
			kept = textOf(current.PersonID)
		}
		problems.addError("person_id", checkPerson(ctx, tx, spaceID, input.PersonID, kept))
		row.personID = input.PersonID
	}

	switch {
	case input.Priority != nil && (*input.Priority < -platform.MaxSortOrder || *input.Priority > platform.MaxSortOrder):
		problems.add("priority", fmt.Sprintf("La prioridad va de %d a %d.", -platform.MaxSortOrder, platform.MaxSortOrder))
	case input.Priority != nil:
		row.priority = *input.Priority
	case current != nil:
		row.priority = current.Priority
	}
	return row
}

// fields son los campos de la regla que guarda la bitácora.
func (row ruleRow) fields() map[string]any {
	var business any
	if row.isBusiness != nil {
		business = *row.isBusiness
	}
	return map[string]any{
		"match_type":  row.matchType,
		"pattern":     row.pattern,
		"account_id":  nullable(row.accountID),
		"category_id": row.categoryID,
		"person_id":   nullable(row.personID),
		"is_business": business,
		"priority":    row.priority,
	}
}

// ruleFieldsOf son los campos de una regla guardada, con las mismas claves y tipos que
// ruleRow.fields, para compararlos.
func ruleFieldsOf(rule Rule) map[string]any {
	return ruleRow{
		matchType:  rule.MatchType,
		pattern:    rule.Pattern,
		accountID:  textOf(rule.AccountID),
		categoryID: rule.CategoryID,
		personID:   textOf(rule.PersonID),
		isBusiness: rule.IsBusiness,
		priority:   rule.Priority,
	}.fields()
}

// matcher es una regla lista para comparar con movimientos.
type matcher struct {
	matchType string
	// key es el texto de la regla normalizado como merchant.Key (contiene y empieza con).
	key string
	// expression es la expresión regular compilada, sin distinguir mayúsculas.
	expression *regexp.Regexp
	accountID  string
}

// compileMatcher valida la forma y el texto de una regla y la deja lista para comparar. Los
// problemas se anotan en problems.
func compileMatcher(matchType string, pattern string, accountID string, problems *problems) matcher {
	result := matcher{matchType: matchType, accountID: accountID}
	pattern = strings.TrimSpace(pattern)
	if pattern == "" || len([]rune(pattern)) > MaxPatternLength {
		problems.add("pattern", fmt.Sprintf("Escribe el texto que busca la regla (máximo %d caracteres).", MaxPatternLength))
		return result
	}
	switch matchType {
	case MatchContains, MatchStartsWith:
		result.key = merchant.Key(pattern)
		if result.key == "" {
			problems.add("pattern", "El texto no tiene nada que comparar: los números de referencia, folios y fechas se ignoran.")
		}
	case MatchRegex:
		expression, err := regexp.Compile("(?i)" + pattern)
		if err != nil {
			problems.add("pattern", "La expresión regular no es válida.")
		}
		result.expression = expression
	default:
		problems.add("match_type", "Elige cómo compara la regla: contiene, empieza con o expresión regular.")
	}
	return result
}

// matches dice si un movimiento coincide con la regla.
func (rule matcher) matches(accountID string, description string, merchantKey string) bool {
	if rule.accountID != "" && rule.accountID != accountID {
		return false
	}
	switch rule.matchType {
	case MatchContains:
		return rule.key != "" && containsWords(merchantKey, rule.key)
	case MatchStartsWith:
		return rule.key != "" && (merchantKey == rule.key || strings.HasPrefix(merchantKey, rule.key+" "))
	case MatchRegex:
		return rule.expression != nil && rule.expression.MatchString(description)
	}
	return false
}

// containsWords dice si las palabras de phrase aparecen seguidas y completas en text (los dos
// normalizados como merchant.Key): «OXXO» está en «OXXO GASOLINERA», pero no en «OXXOGAS».
func containsWords(text string, phrase string) bool {
	return strings.Contains(" "+text+" ", " "+phrase+" ")
}

// proposal es lo que las reglas proponen para un movimiento nuevo sin categoría.
type proposal struct {
	// ruleID es la regla que coincidió (vacía si fue una palabra clave o nada).
	ruleID     string
	categoryID string
	personID   string
	isBusiness *bool
}

// propose busca qué proponer para un movimiento nuevo sin categoría (sección 8.5): la primera
// regla del espacio que coincide, por prioridad, con una categoría en uso del tipo del
// movimiento; si ninguna, y es un gasto o una devolución con una palabra clave de intereses y
// comisiones, esa categoría de sistema.
func propose(ctx context.Context, tx pgx.Tx, spaceID string, kind string, accountID string, description string) (proposal, error) {
	categoryKind := CategoryExpense
	if kind == TypeIncome {
		categoryKind = CategoryIncome
	}
	key := merchant.Key(description)
	const query = `
		SELECT
			r.id,
			r.match_type,
			r.pattern,
			coalesce(r.account_id::text, ''),
			r.category_id,
			coalesce(p.id::text, ''),
			r.is_business
		FROM categorization_rules r
		JOIN categories c
			ON c.id = r.category_id
		LEFT JOIN people p
			ON p.id = r.person_id AND p.archived_at IS NULL
		WHERE r.space_id = $1
		  AND c.kind = $2
		  AND c.archived_at IS NULL
		ORDER BY
			r.priority,
			r.created_at,
			r.id`
	rows, err := tx.Query(ctx, query, spaceID, categoryKind)
	if err != nil {
		return proposal{}, fmt.Errorf("finanzas: no se pudieron leer las reglas: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			found                           proposal
			matchType, pattern, ruleAccount string
		)
		err := rows.Scan(&found.ruleID, &matchType, &pattern, &ruleAccount, &found.categoryID, &found.personID, &found.isBusiness)
		if err != nil {
			return proposal{}, fmt.Errorf("finanzas: no se pudo leer una regla: %w", err)
		}
		rule := compileMatcher(matchType, pattern, ruleAccount, newProblems())
		if rule.matches(accountID, description, key) {
			return found, nil
		}
	}
	if err := rows.Err(); err != nil {
		return proposal{}, fmt.Errorf("finanzas: no se pudieron leer las reglas: %w", err)
	}
	if categoryKind == CategoryExpense && key != "" {
		for _, keyword := range interestKeywords {
			if containsWords(key, keyword) {
				id, err := systemCategory(ctx, tx, spaceID, SystemInterestFees)
				return proposal{categoryID: id}, err
			}
		}
	}
	return proposal{}, nil
}

// countRuleHit suma una aplicación a una regla. Lo hace una función de la base porque el
// Editor, que también captura, no puede cambiar las reglas.
func countRuleHit(ctx context.Context, tx pgx.Tx, ruleID string) error {
	const count = `
		SELECT konto_count_rule_hit($1)`
	if _, err := tx.Exec(ctx, count, ruleID); err != nil {
		return fmt.Errorf("finanzas: no se pudo contar la aplicación de la regla: %w", err)
	}
	return nil
}

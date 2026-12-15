package ledger

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
)

// Tipos de categoría (sección 7.5).
const (
	CategoryExpense = "expense"
	CategoryIncome  = "income"
)

// Claves de las categorías de sistema (sección 7.10): las crea Konto en cada espacio, no se
// archivan y no llevan subcategorías.
const (
	SystemUnrecorded    = "unrecorded"
	SystemInterestFees  = "interest_fees"
	SystemUncategorized = "uncategorized"
)

// CategoryIcons son las claves de los íconos que puede llevar una categoría. La interfaz
// traduce cada una a su dibujo; las primeras son las de las categorías iniciales.
var CategoryIcons = []string{
	"home", "bolt", "cart", "utensils", "car", "heart", "book", "ticket", "repeat", "shirt",
	"sofa", "paw", "gift", "plane", "shield", "receipt", "percent", "question", "tag",
	"briefcase", "invoice", "undo", "coins", "plus", "baby", "dumbbell", "phone", "tools",
	"music", "star", "wallet", "bank", "chart", "bus", "coffee", "beer", "game", "camera",
}

// Category es una categoría de gasto o de ingreso de un espacio. Las subcategorías llevan
// ParentID; hay solo dos niveles.
type Category struct {
	ID         string     `json:"id"`
	ParentID   *string    `json:"parent_id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	Color      string     `json:"color"`
	Icon       *string    `json:"icon"`
	IsSystem   bool       `json:"is_system"`
	SystemKey  *string    `json:"system_key"`
	SortOrder  int        `json:"sort_order"`
	ArchivedAt *time.Time `json:"archived_at"`
}

// CategoryFields son los datos de una categoría que se capturan en el alta y se pueden cambiar
// después. La edición manda todos (como el formulario).
type CategoryFields struct {
	Name string
	// ParentID hace de la categoría una subcategoría de otra del mismo tipo. Vacío la deja en
	// el primer nivel.
	ParentID string
	// Color es una clave de Colors. Vacío conserva el actual o, en el alta, toma el de la
	// categoría madre o uno libre.
	Color string
	// Icon es una clave de CategoryIcons. Vacío deja la categoría sin ícono.
	Icon string
	// SortOrder es la posición entre sus hermanas. Nil conserva la actual o, en el alta, la
	// pone al final.
	SortOrder *int
}

// CategoryInput son los datos del alta de una categoría. El tipo no cambia después: los
// movimientos ya capturados dependen de él.
type CategoryInput struct {
	Kind string
	CategoryFields
}

// categoryRow son los valores ya validados de las columnas que se pueden cambiar.
type categoryRow struct {
	name      string
	parentID  string
	color     string
	icon      string
	sortOrder int
}

// categoryColumns es la lista de columnas con las que se lee una categoría.
const categoryColumns = `
			id,
			coalesce(parent_id::text, ''),
			name,
			kind,
			color,
			coalesce(icon, ''),
			is_system,
			coalesce(system_key, ''),
			sort_order,
			archived_at`

// scanCategory lee una fila con las columnas de categoryColumns.
func scanCategory(row pgx.Row) (Category, error) {
	var (
		category                Category
		parent, icon, systemKey string
	)
	err := row.Scan(
		&category.ID,
		&parent,
		&category.Name,
		&category.Kind,
		&category.Color,
		&icon,
		&category.IsSystem,
		&systemKey,
		&category.SortOrder,
		&category.ArchivedAt,
	)
	category.ParentID = textOrNil(parent)
	category.Icon = textOrNil(icon)
	category.SystemKey = textOrNil(systemKey)
	return category, err
}

// findCategory lee una categoría del espacio. lock bloquea su fila. Devuelve
// platform.ErrNotFound si no existe en ese espacio.
func findCategory(ctx context.Context, tx pgx.Tx, spaceID string, id string, lock bool) (Category, error) {
	if !db.IsUUID(id) {
		return Category{}, platform.ErrNotFound
	}
	query := `
		SELECT` + categoryColumns + `
		FROM categories
		WHERE space_id = $1
		  AND id = $2`
	if lock {
		query += `
		FOR UPDATE`
	}
	category, err := scanCategory(tx.QueryRow(ctx, query, spaceID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Category{}, platform.ErrNotFound
	}
	if err != nil {
		return Category{}, fmt.Errorf("finanzas: no se pudo leer la categoría: %w", err)
	}
	return category, nil
}

// Categories devuelve las categorías de un espacio, de gasto y de ingreso, con las archivadas
// al final de cada tipo. Van en el orden de sort_order; la interfaz arma el árbol con ParentID.
func (service *Service) Categories(ctx context.Context, caller platform.Caller, spaceID string) ([]Category, error) {
	var categories []Category
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		query := `
			SELECT` + categoryColumns + `
			FROM categories
			WHERE space_id = $1
			ORDER BY
				kind,
				(archived_at IS NOT NULL),
				sort_order,
				lower(name),
				id`
		rows, err := tx.Query(ctx, query, access.Space.ID)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudieron listar las categorías: %w", err)
		}
		categories, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Category, error) {
			return scanCategory(row)
		})
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo leer una categoría: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return categories, nil
}

// CreateCategory da de alta una categoría o subcategoría en el espacio. Es parte de la
// configuración del espacio: la hace su Titular.
func (service *Service) CreateCategory(ctx context.Context, caller platform.Caller, spaceID string, input CategoryInput) (Category, error) {
	var created Category
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		problems := newProblems()
		kind := input.Kind
		if kind != CategoryExpense && kind != CategoryIncome {
			problems.add("kind", "Elige si la categoría es de gasto o de ingreso.")
			kind = CategoryExpense
		}
		row := checkCategory(ctx, tx, access.Space.ID, kind, input.CategoryFields, nil, problems)
		if err := problems.err(); err != nil {
			return err
		}
		id := db.NewID()
		const insert = `
			INSERT INTO categories (
				id,
				client_id,
				space_id,
				parent_id,
				name,
				kind,
				color,
				icon,
				sort_order
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
		_, err := tx.Exec(ctx, insert,
			id,
			access.Caller.Identity.ClientID,
			access.Space.ID,
			nullable(row.parentID),
			row.name,
			kind,
			row.color,
			nullable(row.icon),
			row.sortOrder,
		)
		if err != nil {
			return err
		}
		after := row.fields()
		after["kind"] = kind
		if err := record(ctx, tx, access, audit.ActionCategoryCreated, audit.EntityCategory, id, nil, after); err != nil {
			return err
		}
		created, err = findCategory(ctx, tx, access.Space.ID, id, false)
		return err
	})
	if err != nil {
		return Category{}, categoryConflict(err)
	}
	return created, nil
}

// UpdateCategory cambia el nombre, la categoría madre, el color, el ícono o la posición de una
// categoría en uso. El tipo no cambia, y una de sistema se queda en el primer nivel.
func (service *Service) UpdateCategory(ctx context.Context, caller platform.Caller, spaceID string, categoryID string, fields CategoryFields) (Category, error) {
	return service.changeCategory(ctx, caller, spaceID, categoryID, func(tx pgx.Tx, access spaces.Access, current Category) error {
		if current.ArchivedAt != nil {
			return &platform.ConflictError{Message: "La categoría está archivada: restáurala para cambiarla."}
		}
		problems := newProblems()
		row := checkCategory(ctx, tx, access.Space.ID, current.Kind, fields, &current, problems)
		if err := problems.err(); err != nil {
			return err
		}
		before := categoryFieldsOf(current)
		after := row.fields()
		if _, changed := audit.Changes(before, after); changed == nil {
			return nil
		}
		const save = `
			UPDATE categories
			SET
				parent_id = $2,
				name = $3,
				color = $4,
				icon = $5,
				sort_order = $6
			WHERE id = $1`
		_, err := tx.Exec(ctx, save, current.ID, nullable(row.parentID), row.name, row.color, nullable(row.icon), row.sortOrder)
		if err != nil {
			return err
		}
		_, err = recordChanges(ctx, tx, access, audit.ActionCategoryUpdated, audit.EntityCategory, current.ID, before, after)
		return err
	})
}

// ArchiveCategory archiva una categoría: deja de ofrecerse al capturar, pero sus movimientos
// la conservan. Las de sistema no se archivan, y una categoría con subcategorías en uso
// tampoco (primero se archivan o se mueven). Archivar una ya archivada no hace nada.
func (service *Service) ArchiveCategory(ctx context.Context, caller platform.Caller, spaceID string, categoryID string) (Category, error) {
	return service.changeCategory(ctx, caller, spaceID, categoryID, func(tx pgx.Tx, access spaces.Access, current Category) error {
		if current.ArchivedAt != nil {
			return nil
		}
		if current.IsSystem {
			return &platform.ConflictError{Message: "Las categorías de sistema no se archivan."}
		}
		const children = `
			SELECT count(*)
			FROM categories
			WHERE space_id = $1
			  AND parent_id = $2
			  AND archived_at IS NULL`
		var inUse int
		if err := tx.QueryRow(ctx, children, access.Space.ID, current.ID).Scan(&inUse); err != nil {
			return fmt.Errorf("finanzas: no se pudieron contar las subcategorías: %w", err)
		}
		if inUse > 0 {
			return &platform.ConflictError{Message: fmt.Sprintf("«%s» tiene subcategorías en uso: primero archívalas o muévelas.", current.Name)}
		}
		const archive = `
			UPDATE categories
			SET archived_at = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, archive, current.ID, service.now()); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionCategoryArchived, audit.EntityCategory, current.ID, nil, nil)
	})
}

// RestoreCategory vuelve a poner en uso una categoría archivada. Si es subcategoría, su madre
// tiene que estar en uso.
func (service *Service) RestoreCategory(ctx context.Context, caller platform.Caller, spaceID string, categoryID string) (Category, error) {
	return service.changeCategory(ctx, caller, spaceID, categoryID, func(tx pgx.Tx, access spaces.Access, current Category) error {
		if current.ArchivedAt == nil {
			return nil
		}
		if current.ParentID != nil {
			parent, err := findCategory(ctx, tx, access.Space.ID, *current.ParentID, false)
			if err != nil {
				return err
			}
			if parent.ArchivedAt != nil {
				return &platform.ConflictError{Message: fmt.Sprintf("Primero restaura «%s», la categoría a la que pertenece.", parent.Name)}
			}
		}
		const restore = `
			UPDATE categories
			SET archived_at = NULL
			WHERE id = $1`
		if _, err := tx.Exec(ctx, restore, current.ID); err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionCategoryRestored, audit.EntityCategory, current.ID, nil, nil)
	})
}

// changeCategory es el molde de los cambios a una categoría: entra al espacio como Titular, lee
// la categoría con su fila bloqueada, corre el cambio y la devuelve como quedó.
func (service *Service) changeCategory(ctx context.Context, caller platform.Caller, spaceID string, categoryID string, work func(tx pgx.Tx, access spaces.Access, current Category) error) (Category, error) {
	var updated Category
	err := service.configure(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		current, err := findCategory(ctx, tx, access.Space.ID, categoryID, true)
		if err != nil {
			return err
		}
		if err := work(tx, access, current); err != nil {
			return err
		}
		updated, err = findCategory(ctx, tx, access.Space.ID, categoryID, false)
		return err
	})
	if err != nil {
		return Category{}, categoryConflict(err)
	}
	return updated, nil
}

// categoryConflict traduce el choque con el índice de nombres de categorías a un error de
// validación. Devuelve el mismo error si no es ese.
func categoryConflict(err error) error {
	if db.IsUniqueViolation(err, "categories_name_unique") {
		return &platform.ValidationError{Fields: map[string]string{"name": "Ya hay una categoría en uso con ese nombre en el mismo nivel."}}
	}
	return err
}

// checkCategory valida los datos de una categoría del tipo dado y los deja listos para
// guardarse. current es la categoría como está (nil en el alta). Los problemas (y una falla de
// la base, si la hay) se anotan en problems.
func checkCategory(ctx context.Context, tx pgx.Tx, spaceID string, kind string, fields CategoryFields, current *Category, problems *problems) categoryRow {
	row := categoryRow{}

	if name, ok := cleanText(fields.Name, platform.MaxNameLength); ok {
		row.name = name
	} else {
		problems.add("name", fmt.Sprintf("Escribe el nombre de la categoría (máximo %d caracteres).", platform.MaxNameLength))
	}

	var parent *Category
	if fields.ParentID != "" {
		found, err := checkParent(ctx, tx, spaceID, kind, fields.ParentID, current)
		problems.addError("parent_id", err)
		if err == nil {
			parent = &found
			row.parentID = found.ID
		}
	}
	if current != nil && fields.ParentID != "" {
		if current.IsSystem {
			problems.add("parent_id", "Las categorías de sistema se quedan en el primer nivel.")
		} else {
			problems.addError("parent_id", checkHasNoChildren(ctx, tx, spaceID, current))
		}
	}

	switch {
	case fields.Color != "" && !validColor(fields.Color):
		problems.add("color", "El color no es válido.")
	case fields.Color != "":
		row.color = fields.Color
	case current != nil:
		row.color = current.Color
	case parent != nil:
		row.color = parent.Color
	default:
		const used = `
			SELECT color
			FROM categories
			WHERE space_id = $1
			  AND kind = $2
			  AND parent_id IS NULL
			  AND NOT is_system
			  AND archived_at IS NULL`
		color, err := nextColor(ctx, tx, used, spaceID, kind)
		problems.addError("color", err)
		row.color = color
	}

	if fields.Icon != "" && !slices.Contains(CategoryIcons, fields.Icon) {
		problems.add("icon", "El ícono no es válido.")
	}
	row.icon = fields.Icon

	switch {
	case fields.SortOrder != nil && (*fields.SortOrder < 0 || *fields.SortOrder > platform.MaxSortOrder):
		problems.add("sort_order", fmt.Sprintf("La posición va de 0 a %d.", platform.MaxSortOrder))
	case fields.SortOrder != nil:
		row.sortOrder = *fields.SortOrder
	case current != nil && textOf(current.ParentID) == row.parentID:
		row.sortOrder = current.SortOrder
	default:
		// Al final de sus hermanas, antes de las de sistema (que van de 900 en adelante).
		const last = `
			SELECT coalesce(max(sort_order), 0)
			FROM categories
			WHERE space_id = $1
			  AND kind = $2
			  AND parent_id IS NOT DISTINCT FROM $3::uuid
			  AND NOT is_system`
		var highest int
		err := tx.QueryRow(ctx, last, spaceID, kind, nullable(row.parentID)).Scan(&highest)
		if err != nil {
			problems.addError("sort_order", fmt.Errorf("finanzas: no se pudo calcular la posición: %w", err))
		}
		row.sortOrder = min(highest+10, platform.MaxSortOrder)
	}
	return row
}

// checkParent revisa que la categoría madre propuesta sea del espacio, del mismo tipo, de
// primer nivel, no de sistema y esté en uso (salvo que ya fuera la madre de current).
func checkParent(ctx context.Context, tx pgx.Tx, spaceID string, kind string, parentID string, current *Category) (Category, error) {
	parent, err := findCategory(ctx, tx, spaceID, parentID, false)
	if errors.Is(err, platform.ErrNotFound) {
		return Category{}, problem("Elige una categoría del espacio.")
	}
	if err != nil {
		return Category{}, err
	}
	kept := current != nil && textOf(current.ParentID) == parent.ID
	switch {
	case current != nil && parent.ID == current.ID:
		return Category{}, problem("Una categoría no puede ser subcategoría de sí misma.")
	case parent.Kind != kind:
		return Category{}, problem("La categoría madre tiene que ser del mismo tipo (gasto o ingreso).")
	case parent.ParentID != nil:
		return Category{}, problem("Solo hay dos niveles: elige una categoría del primer nivel.")
	case parent.IsSystem:
		return Category{}, problem("Las categorías de sistema no llevan subcategorías.")
	case parent.ArchivedAt != nil && !kept:
		return Category{}, problem("Esa categoría está archivada.")
	}
	return parent, nil
}

// checkHasNoChildren revisa que una categoría que se quiere volver subcategoría no tenga
// subcategorías propias (en uso o archivadas), porque solo hay dos niveles.
func checkHasNoChildren(ctx context.Context, tx pgx.Tx, spaceID string, current *Category) error {
	const children = `
		SELECT EXISTS (
			SELECT 1
			FROM categories
			WHERE space_id = $1
			  AND parent_id = $2
		)`
	var has bool
	if err := tx.QueryRow(ctx, children, spaceID, current.ID).Scan(&has); err != nil {
		return fmt.Errorf("finanzas: no se pudieron revisar las subcategorías: %w", err)
	}
	if has {
		return problem("Esta categoría tiene subcategorías: no puede volverse subcategoría.")
	}
	return nil
}

// fields son los campos de la categoría que guarda la bitácora.
func (row categoryRow) fields() map[string]any {
	return map[string]any{
		"name":       row.name,
		"parent_id":  nullable(row.parentID),
		"color":      row.color,
		"icon":       nullable(row.icon),
		"sort_order": row.sortOrder,
	}
}

// categoryFieldsOf son los campos de una categoría guardada, con las mismas claves y tipos que
// categoryRow.fields, para compararlos.
func categoryFieldsOf(category Category) map[string]any {
	return categoryRow{
		name:      category.Name,
		parentID:  textOf(category.ParentID),
		color:     category.Color,
		icon:      textOf(category.Icon),
		sortOrder: category.SortOrder,
	}.fields()
}

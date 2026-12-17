package profiles

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/statements"
)

// starterRules es el borrador de un perfil nuevo: unas reglas que ya se pueden probar y que el
// superadministrador ajusta en el probador al texto del banco.
const starterRules = `{
  "detect": ["NOMBRE DEL BANCO"],
  "date_formats": ["02/01/2006"],
  "month_names": "es",
  "decimal_separator": ".",
  "summary": {
    "statement_date": "(?i)fecha de corte:?\\s*(?P<value>\\d{2}/\\d{2}/\\d{4})"
  },
  "movements": {
    "line": "^\\s*(?P<date>\\d{2}/\\d{2}/\\d{4})\\s+(?P<description>.+?)\\s+(?P<amount>[\\d,]+\\.\\d{2})\\s*$"
  }
}`

// ProfileInput son los datos de un perfil nuevo. Rules vacío usa el borrador inicial.
type ProfileInput struct {
	Name   string
	BankID string
	Kind   string
	Notes  string
	Rules  json.RawMessage
}

// ProfileUpdate son los datos que cambian de un perfil; nil deja lo que tiene.
type ProfileUpdate struct {
	Name   *string
	BankID *string
	Kind   *string
	Notes  *string
	Active *bool
}

// problems junta los errores por campo de una petición.
type problems map[string]string

// err devuelve el error de validación, o nil si no hubo problemas.
func (found problems) err() error {
	if len(found) == 0 {
		return nil
	}
	return &platform.ValidationError{Fields: found}
}

// cleanName revisa y limpia el nombre de un perfil.
func cleanName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	return name, name != "" && utf8.RuneCountInString(name) <= maxNameLength
}

// cleanNotes revisa y limpia las notas de un perfil o de una versión.
func cleanNotes(notes string) (string, bool) {
	notes = strings.TrimSpace(notes)
	return notes, utf8.RuneCountInString(notes) <= maxNotesLength
}

// rulesObject revisa que unas reglas sean un objeto JSON de hasta statements.MaxRulesBytes. No
// revisa que se puedan usar: un borrador puede estar a medias.
func rulesObject(raw json.RawMessage) ([]byte, string) {
	trimmed := bytes.TrimSpace(raw)
	switch {
	case len(trimmed) > statements.MaxRulesBytes:
		return nil, fmt.Sprintf("Las reglas pasan de %d KB.", statements.MaxRulesBytes>>10)
	case !json.Valid(trimmed):
		return nil, "Las reglas no son un JSON válido."
	case len(trimmed) == 0 || trimmed[0] != '{':
		return nil, "Las reglas deben ser un objeto JSON, entre llaves."
	}
	return trimmed, ""
}

// checkBank revisa que el banco exista en el catálogo.
func checkBank(ctx context.Context, tx pgx.Tx, bankID string) (bool, error) {
	if !db.IsUUID(bankID) {
		return false, nil
	}
	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM banks
			WHERE id = $1
		)`
	var exists bool
	if err := tx.QueryRow(ctx, query, bankID).Scan(&exists); err != nil {
		return false, fmt.Errorf("perfiles: no se pudo revisar el banco: %w", err)
	}
	return exists, nil
}

// validKind dice si una clase de cuenta es de las que lee un perfil.
func validKind(kind string) bool {
	return kind == KindCreditCard || kind == KindDebit
}

// profileFields son los datos de un perfil que se anotan en la bitácora.
func profileFields(item Profile) map[string]any {
	return map[string]any{
		"name":    item.Name,
		"bank_id": item.BankID,
		"kind":    item.Kind,
		"active":  item.Active,
		"notes":   item.Notes,
	}
}

// nameTaken traduce el nombre repetido de un banco a un error del campo.
func nameTaken(err error) error {
	if db.IsUniqueViolation(err, "statement_profiles_name_unique") {
		return &platform.ValidationError{Fields: map[string]string{"name": "Ese banco ya tiene un perfil con ese nombre."}}
	}
	return err
}

// Create da de alta un perfil de un banco y una clase de cuenta, con su borrador (el que se manda
// o el inicial). Nace sin publicar: las importaciones no lo usan hasta publicar una versión.
func (service *Service) Create(ctx context.Context, actor platform.Actor, input ProfileInput) (Detail, error) {
	found := problems{}
	name, ok := cleanName(input.Name)
	if !ok {
		found["name"] = fmt.Sprintf("Escribe el nombre del perfil (máximo %d caracteres).", maxNameLength)
	}
	if !validKind(input.Kind) {
		found["kind"] = "Elige si lee estados de cuenta de tarjeta de crédito o de débito."
	}
	notes, ok := cleanNotes(input.Notes)
	if !ok {
		found["notes"] = fmt.Sprintf("Las notas admiten hasta %d caracteres.", maxNotesLength)
	}
	rules := []byte(starterRules)
	if len(bytes.TrimSpace(input.Rules)) > 0 {
		var problem string
		if rules, problem = rulesObject(input.Rules); problem != "" {
			found["rules"] = problem
		}
	}
	var detail Detail
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		exists, err := checkBank(ctx, tx, input.BankID)
		if err != nil {
			return err
		}
		if !exists {
			found["bank_id"] = "Elige un banco del catálogo."
		}
		if err := found.err(); err != nil {
			return err
		}
		id := db.NewID()
		const insert = `
			INSERT INTO statement_profiles (
				id,
				bank_id,
				name,
				kind,
				notes,
				draft_rules
			)
			VALUES ($1, $2, $3, $4, $5, $6)`
		if _, err := tx.Exec(ctx, insert, id, input.BankID, name, input.Kind, notes, rules); err != nil {
			return nameTaken(err)
		}
		if detail, err = readDetail(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			UserID:   actor.UserID,
			Action:   audit.ActionStatementProfileCreated,
			Entity:   audit.EntityStatementProfile,
			EntityID: id,
			After:    profileFields(detail.Profile),
			IP:       actor.IP,
		})
	})
	return detail, err
}

// Update cambia el nombre, el banco, la clase, las notas o si un perfil está activo. Uno inactivo
// no se ofrece ni se prueba al importar. El genérico no tiene banco ni clase y no se desactiva:
// es el último recurso de toda importación.
func (service *Service) Update(ctx context.Context, actor platform.Actor, id string, update ProfileUpdate) (Detail, error) {
	var detail Detail
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		current, err := findProfile(ctx, tx, id, true)
		if err != nil {
			return err
		}
		next, found := current, problems{}
		if update.Name != nil {
			next.Name = cleanUpdateName(*update.Name, found)
		}
		if update.Notes != nil {
			notes, ok := cleanNotes(*update.Notes)
			if !ok {
				found["notes"] = fmt.Sprintf("Las notas admiten hasta %d caracteres.", maxNotesLength)
			}
			next.Notes = notes
		}
		if update.Active != nil {
			if current.Generic && !*update.Active {
				found["active"] = "El perfil genérico no se desactiva: lee lo que ningún otro reconoce."
			}
			next.Active = *update.Active
		}
		if update.BankID != nil || update.Kind != nil {
			if current.Generic {
				found["bank_id"] = "El perfil genérico no tiene banco ni clase de cuenta."
			} else if err := applyBankAndKind(ctx, tx, &next, update, found); err != nil {
				return err
			}
		}
		if err := found.err(); err != nil {
			return err
		}
		const change = `
			UPDATE statement_profiles
			SET
				name = $2,
				bank_id = $3,
				kind = $4,
				notes = $5,
				active = $6
			WHERE id = $1`
		if _, err := tx.Exec(ctx, change, id, next.Name, next.BankID, next.Kind, next.Notes, next.Active); err != nil {
			return nameTaken(err)
		}
		if detail, err = readDetail(ctx, tx, id); err != nil {
			return err
		}
		before, after := audit.Changes(profileFields(current), profileFields(detail.Profile))
		if len(after) == 0 {
			return nil
		}
		return audit.Record(ctx, tx, audit.Entry{
			UserID:   actor.UserID,
			Action:   audit.ActionStatementProfileUpdated,
			Entity:   audit.EntityStatementProfile,
			EntityID: id,
			Before:   before,
			After:    after,
			IP:       actor.IP,
		})
	})
	return detail, err
}

// cleanUpdateName revisa el nombre nuevo de un perfil y anota el problema si lo hay.
func cleanUpdateName(name string, found problems) string {
	clean, ok := cleanName(name)
	if !ok {
		found["name"] = fmt.Sprintf("Escribe el nombre del perfil (máximo %d caracteres).", maxNameLength)
	}
	return clean
}

// applyBankAndKind cambia el banco o la clase de un perfil que no es el genérico.
func applyBankAndKind(ctx context.Context, tx pgx.Tx, next *Profile, update ProfileUpdate, found problems) error {
	if update.BankID != nil {
		exists, err := checkBank(ctx, tx, *update.BankID)
		if err != nil {
			return err
		}
		if !exists {
			found["bank_id"] = "Elige un banco del catálogo."
		}
		bankID := *update.BankID
		next.BankID = &bankID
	}
	if update.Kind != nil {
		if !validKind(*update.Kind) {
			found["kind"] = "Elige si lee estados de cuenta de tarjeta de crédito o de débito."
		}
		kind := *update.Kind
		next.Kind = &kind
	}
	return nil
}

// SaveDraft guarda el borrador de reglas de un perfil. Basta con que sea un objeto JSON: los
// problemas para usarlo vienen en el detalle y se corrigen antes de publicar. No se anota en la
// bitácora (se guarda muchas veces mientras se ajusta); sí la publicación.
func (service *Service) SaveDraft(ctx context.Context, actor platform.Actor, id string, raw json.RawMessage) (Detail, error) {
	rules, problem := rulesObject(raw)
	if problem != "" {
		return Detail{}, &platform.ValidationError{Fields: map[string]string{"rules": problem}}
	}
	return service.changeDraft(ctx, id, rules)
}

// DiscardDraft borra el borrador de un perfil: el editor vuelve a partir de la versión publicada.
func (service *Service) DiscardDraft(ctx context.Context, actor platform.Actor, id string) (Detail, error) {
	return service.changeDraft(ctx, id, nil)
}

// changeDraft guarda o borra (nil) el borrador de un perfil.
func (service *Service) changeDraft(ctx context.Context, id string, rules []byte) (Detail, error) {
	var detail Detail
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		if _, err := findProfile(ctx, tx, id, true); err != nil {
			return err
		}
		const change = `
			UPDATE statement_profiles
			SET draft_rules = $2
			WHERE id = $1`
		if _, err := tx.Exec(ctx, change, id, rules); err != nil {
			return fmt.Errorf("perfiles: no se pudo guardar el borrador: %w", err)
		}
		var err error
		detail, err = readDetail(ctx, tx, id)
		return err
	})
	return detail, err
}

// Publish publica el borrador como la versión siguiente: las importaciones nuevas la usan desde
// ese momento y las anteriores conservan la versión con que se leyeron. El borrador debe poderse
// usar; al publicar se borra.
func (service *Service) Publish(ctx context.Context, actor platform.Actor, id string, notes string) (Detail, error) {
	notes, ok := cleanNotes(notes)
	if !ok {
		return Detail{}, &platform.ValidationError{Fields: map[string]string{
			"notes": fmt.Sprintf("Las notas admiten hasta %d caracteres.", maxNotesLength),
		}}
	}
	var detail Detail
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		current, err := findProfile(ctx, tx, id, true)
		if err != nil {
			return err
		}
		const draftQuery = `
			SELECT draft_rules
			FROM statement_profiles
			WHERE id = $1`
		var draft []byte
		if err := tx.QueryRow(ctx, draftQuery, id).Scan(&draft); err != nil {
			return fmt.Errorf("perfiles: no se pudo leer el borrador: %w", err)
		}
		if draft == nil {
			return &platform.ConflictError{Message: "No hay borrador que publicar."}
		}
		if found := problemsOf(draft, current.Generic); len(found) > 0 {
			return &platform.ValidationError{Fields: map[string]string{"rules": problemText(found)}}
		}
		version := current.PublishedVersion + 1
		const insert = `
			INSERT INTO statement_profile_versions (
				profile_id,
				version,
				rules,
				notes,
				published_by
			)
			VALUES ($1, $2, $3, $4, $5)`
		if _, err := tx.Exec(ctx, insert, id, version, draft, notes, actor.UserID); err != nil {
			return fmt.Errorf("perfiles: no se pudo guardar la versión: %w", err)
		}
		const publish = `
			UPDATE statement_profiles
			SET
				published_version = $2,
				draft_rules = NULL
			WHERE id = $1`
		if _, err := tx.Exec(ctx, publish, id, version); err != nil {
			return fmt.Errorf("perfiles: no se pudo publicar la versión: %w", err)
		}
		if detail, err = readDetail(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			UserID:   actor.UserID,
			Action:   audit.ActionStatementProfilePublished,
			Entity:   audit.EntityStatementProfile,
			EntityID: id,
			After:    map[string]any{"name": current.Name, "version": version, "notes": notes},
			IP:       actor.IP,
		})
	})
	return detail, err
}

// problemText junta los problemas de unas reglas en un mensaje para el campo.
func problemText(found []statements.Problem) string {
	parts := make([]string, 0, len(found))
	for _, problem := range found {
		if problem.Field == "" {
			parts = append(parts, problem.Message)
			continue
		}
		parts = append(parts, problem.Field+": "+problem.Message)
	}
	return "Las reglas tienen problemas: " + strings.Join(parts, "; ") + "."
}

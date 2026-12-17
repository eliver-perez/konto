package profiles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/platform"
)

// Formato del archivo de exportación de un perfil.
const (
	ExportFormat        = "konto-statement-profile"
	ExportFormatVersion = 1
)

// Fuentes de las reglas que se exportan.
const (
	SourcePublished = "published"
	SourceDraft     = "draft"
)

// Export es un perfil en un archivo JSON, para pasarlo de un entorno a otro (de pruebas a
// producción) o guardarlo aparte. El banco va por su nombre corto, porque los identificadores
// cambian entre bases. No lleva datos de ningún estado de cuenta: solo reglas.
type Export struct {
	Format        string `json:"format"`
	FormatVersion int    `json:"format_version"`
	Name          string `json:"name"`
	// Bank es el nombre corto del banco; vacío en el genérico.
	Bank    string `json:"bank,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Generic bool   `json:"generic,omitempty"`
	Notes   string `json:"notes"`
	// Version es la versión publicada que se exportó; 0 si es el borrador.
	Version int             `json:"version"`
	Rules   json.RawMessage `json:"rules"`
}

// Export arma el archivo de un perfil con sus reglas publicadas (source published, la opción por
// omisión) o con su borrador (draft).
func (service *Service) Export(ctx context.Context, actor platform.Actor, id string, source string) (Export, error) {
	var exported Export
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		detail, err := readDetail(ctx, tx, id)
		if err != nil {
			return err
		}
		exported = Export{
			Format:        ExportFormat,
			FormatVersion: ExportFormatVersion,
			Name:          detail.Name,
			Bank:          detail.BankName,
			Generic:       detail.Generic,
			Notes:         detail.Notes,
		}
		if detail.Kind != nil {
			exported.Kind = *detail.Kind
		}
		switch source {
		case SourceDraft:
			if detail.DraftRules == nil {
				return &platform.ConflictError{Message: "El perfil no tiene borrador."}
			}
			exported.Rules = detail.DraftRules
		case "", SourcePublished:
			if detail.PublishedRules == nil {
				return &platform.ConflictError{Message: "El perfil no tiene versión publicada: exporta el borrador."}
			}
			exported.Rules, exported.Version = detail.PublishedRules, detail.PublishedVersion
		default:
			return &platform.ValidationError{Fields: map[string]string{"source": "Elige las reglas publicadas o el borrador."}}
		}
		return nil
	})
	return exported, err
}

// Import recibe el archivo de un perfil. Si el banco ya tiene un perfil con ese nombre, las reglas
// del archivo pasan a ser su borrador; si no, se crea el perfil con ellas como borrador. Nunca se
// publica solo: hay que probarlo y publicarlo. El genérico se reconoce por su marca. Devuelve el
// detalle y si el perfil se creó.
func (service *Service) Import(ctx context.Context, actor platform.Actor, file Export) (Detail, bool, error) {
	found := problems{}
	if file.Format != ExportFormat || file.FormatVersion != ExportFormatVersion {
		return Detail{}, false, &platform.ValidationError{Fields: map[string]string{
			"file": "El archivo no es un perfil de lectura de Konto.",
		}}
	}
	rules, problem := rulesObject(file.Rules)
	if problem != "" {
		found["rules"] = problem
	}
	name, ok := cleanName(file.Name)
	if !ok && !file.Generic {
		found["name"] = fmt.Sprintf("El nombre del perfil debe tener de 1 a %d caracteres.", maxNameLength)
	}
	notes, ok := cleanNotes(file.Notes)
	if !ok {
		found["notes"] = fmt.Sprintf("Las notas admiten hasta %d caracteres.", maxNotesLength)
	}
	if !file.Generic && !validKind(file.Kind) {
		found["kind"] = "La clase de cuenta debe ser credit_card o debit."
	}
	var detail Detail
	created := false
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		var bankID *string
		if !file.Generic {
			id, err := bankByName(ctx, tx, file.Bank)
			if err != nil {
				return err
			}
			if id == "" {
				found["bank"] = fmt.Sprintf("El banco «%s» no está en el catálogo: agrégalo antes de importar el perfil.", file.Bank)
			}
			bankID = &id
		}
		if err := found.err(); err != nil {
			return err
		}
		id, err := sameProfile(ctx, tx, file.Generic, bankID, name)
		if err != nil {
			return err
		}
		if id == "" {
			created = true
			id = db.NewID()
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
			if _, err := tx.Exec(ctx, insert, id, *bankID, name, file.Kind, notes, rules); err != nil {
				return nameTaken(err)
			}
		} else {
			const change = `
				UPDATE statement_profiles
				SET draft_rules = $2
				WHERE id = $1`
			if _, err := tx.Exec(ctx, change, id, rules); err != nil {
				return fmt.Errorf("perfiles: no se pudo guardar el borrador importado: %w", err)
			}
		}
		if detail, err = readDetail(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			UserID:   actor.UserID,
			Action:   audit.ActionStatementProfileImported,
			Entity:   audit.EntityStatementProfile,
			EntityID: id,
			After: map[string]any{
				"name":    detail.Name,
				"created": created,
				"version": file.Version,
			},
			IP: actor.IP,
		})
	})
	if err != nil {
		return Detail{}, false, err
	}
	return detail, created, nil
}

// bankByName busca un banco del catálogo por su nombre corto o su nombre, sin importar
// mayúsculas. Devuelve vacío si no está.
func bankByName(ctx context.Context, tx pgx.Tx, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	const query = `
		SELECT id
		FROM banks
		WHERE lower(short_name) = lower($1)
		   OR lower(name) = lower($1)
		ORDER BY lower(short_name) = lower($1) DESC
		LIMIT 1`
	var id string
	err := tx.QueryRow(ctx, query, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("perfiles: no se pudo buscar el banco: %w", err)
	}
	return id, nil
}

// sameProfile busca el perfil que el archivo reemplaza: el genérico, o el del mismo banco con el
// mismo nombre. Lo aparta para cambiarlo. Devuelve vacío si no hay.
func sameProfile(ctx context.Context, tx pgx.Tx, generic bool, bankID *string, name string) (string, error) {
	const query = `
		SELECT id
		FROM statement_profiles
		WHERE CASE
			WHEN $1 THEN is_generic
			ELSE bank_id = $2::uuid AND lower(name) = lower($3)
		END
		FOR UPDATE`
	var id string
	err := tx.QueryRow(ctx, query, generic, bankID, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		if generic {
			return "", errors.New("perfiles: no existe el perfil genérico")
		}
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("perfiles: no se pudo buscar el perfil: %w", err)
	}
	return id, nil
}

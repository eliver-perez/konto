// Package profiles administra los perfiles de lectura de estados de cuenta desde el panel del
// superadministrador (secciones 10.3, 10.4, 10.8 y 16 de la especificación): la lista, el borrador
// de reglas, las versiones publicadas, la exportación e importación en JSON y el probador, que lee
// un PDF de prueba sin guardarlo. Las importaciones de los espacios usan siempre la versión
// publicada; el borrador solo lo ve el panel.
package profiles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/extract"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/statements"
)

// Clases de cuenta de un perfil que no es el genérico.
const (
	KindCreditCard = "credit_card"
	KindDebit      = "debit"
)

// Límites de los datos de un perfil, los mismos que revisa la base.
const (
	maxNameLength  = 120
	maxNotesLength = 2000
)

// Service atiende los perfiles de lectura del panel. Lee y escribe con el alcance de plataforma:
// solo el superadministrador llega aquí (las rutas son de /api/v1/admin/).
type Service struct {
	database *db.DB
	tester   *tester
	clock    func() time.Time
}

// Options son las dependencias del servicio. Extract son las rutas de los programas para el
// probador; el extractor se arma al usarlo, así la API arranca aunque falten los programas.
type Options struct {
	Database *db.DB
	Extract  extract.Options
	// Clock da la hora; nil usa la del sistema.
	Clock func() time.Time
}

// NewService arma el servicio de perfiles.
func NewService(options Options) *Service {
	clock := options.Clock
	if clock == nil {
		clock = time.Now
	}
	return &Service{
		database: options.Database,
		tester: &tester{
			options:   options.Extract,
			documents: map[string]testDocument{},
			busy:      make(chan struct{}, 1),
			mutex:     sync.Mutex{},
		},
		clock: clock,
	}
}

// Profile es un perfil en la lista del panel.
type Profile struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	BankID   *string `json:"bank_id"`
	BankName string  `json:"bank_name"`
	// Kind es credit_card o debit; null en el genérico.
	Kind    *string `json:"kind"`
	Generic bool    `json:"generic"`
	Active  bool    `json:"active"`
	Notes   string  `json:"notes"`
	// PublishedVersion es la versión que usan las importaciones; 0 si nunca se ha publicado.
	PublishedVersion int       `json:"published_version"`
	HasDraft         bool      `json:"has_draft"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// Version es una versión publicada de un perfil, sin sus reglas.
type Version struct {
	Version         int       `json:"version"`
	Notes           string    `json:"notes"`
	PublishedAt     time.Time `json:"published_at"`
	PublishedByName string    `json:"published_by_name"`
}

// VersionRules es una versión publicada con sus reglas, para verla o usarla como borrador.
type VersionRules struct {
	Version
	Rules json.RawMessage `json:"rules"`
}

// Detail es un perfil con su borrador, las reglas publicadas y sus versiones. Las reglas vienen
// con sangría, en el orden de los campos de statements.Rules, para el editor del panel.
type Detail struct {
	Profile
	// DraftRules es el borrador; null si no hay.
	DraftRules json.RawMessage `json:"draft_rules"`
	// DraftProblems son los problemas del borrador: con alguno no se puede publicar.
	DraftProblems []statements.Problem `json:"draft_problems"`
	// PublishedRules son las reglas de la versión vigente; null si nunca se ha publicado.
	PublishedRules json.RawMessage `json:"published_rules"`
	Versions       []Version       `json:"versions"`
}

// profileColumns son las columnas de la lista; profileFrom, su origen.
const profileColumns = `
	p.id,
	p.name,
	p.bank_id,
	coalesce(b.short_name, ''),
	p.kind,
	p.is_generic,
	p.active,
	p.notes,
	p.published_version,
	p.draft_rules IS NOT NULL,
	p.updated_at`

const profileFrom = `
	FROM statement_profiles p
	LEFT JOIN banks b
		ON b.id = p.bank_id`

// scanProfile lee un perfil con las columnas de profileColumns.
func scanProfile(row pgx.Row) (Profile, error) {
	var item Profile
	err := row.Scan(
		&item.ID,
		&item.Name,
		&item.BankID,
		&item.BankName,
		&item.Kind,
		&item.Generic,
		&item.Active,
		&item.Notes,
		&item.PublishedVersion,
		&item.HasDraft,
		&item.UpdatedAt,
	)
	return item, err
}

// List devuelve todos los perfiles: el genérico primero y luego por banco y nombre.
func (service *Service) List(ctx context.Context, actor platform.Actor) ([]Profile, error) {
	var list []Profile
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		query := `SELECT` + profileColumns + profileFrom + `
			ORDER BY
				p.is_generic DESC,
				b.short_name,
				p.name`
		rows, err := tx.Query(ctx, query)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Profile, error) {
			return scanProfile(row)
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("perfiles: no se pudo leer la lista: %w", err)
	}
	return list, nil
}

// findProfile lee un perfil; con lock lo aparta para cambiarlo.
func findProfile(ctx context.Context, tx pgx.Tx, id string, lock bool) (Profile, error) {
	if !db.IsUUID(id) {
		return Profile{}, platform.ErrNotFound
	}
	query := `SELECT` + profileColumns + profileFrom + `
		WHERE p.id = $1`
	if lock {
		query += `
		FOR UPDATE OF p`
	}
	item, err := scanProfile(tx.QueryRow(ctx, query, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Profile{}, platform.ErrNotFound
	}
	if err != nil {
		return Profile{}, fmt.Errorf("perfiles: no se pudo leer el perfil: %w", err)
	}
	return item, nil
}

// Get devuelve un perfil con su borrador, sus reglas publicadas y sus versiones.
func (service *Service) Get(ctx context.Context, actor platform.Actor, id string) (Detail, error) {
	var detail Detail
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		var err error
		detail, err = readDetail(ctx, tx, id)
		return err
	})
	return detail, err
}

// readDetail arma el detalle de un perfil dentro de una transacción.
func readDetail(ctx context.Context, tx pgx.Tx, id string) (Detail, error) {
	item, err := findProfile(ctx, tx, id, false)
	if err != nil {
		return Detail{}, err
	}
	detail := Detail{Profile: item, DraftProblems: []statements.Problem{}}
	const rules = `
		SELECT
			p.draft_rules,
			v.rules
		FROM statement_profiles p
		LEFT JOIN statement_profile_versions v
			ON v.profile_id = p.id
			AND v.version = p.published_version
		WHERE p.id = $1`
	var draft, published []byte
	if err := tx.QueryRow(ctx, rules, id).Scan(&draft, &published); err != nil {
		return Detail{}, fmt.Errorf("perfiles: no se pudieron leer las reglas: %w", err)
	}
	if draft != nil {
		detail.DraftRules = pretty(draft)
		detail.DraftProblems = problemsOf(draft, item.Generic)
	}
	if published != nil {
		detail.PublishedRules = pretty(published)
	}
	const versions = `
		SELECT
			v.version,
			v.notes,
			v.published_at,
			coalesce(u.name, '')
		FROM statement_profile_versions v
		LEFT JOIN users u
			ON u.id = v.published_by
		WHERE v.profile_id = $1
		ORDER BY v.version DESC`
	rows, err := tx.Query(ctx, versions, id)
	if err != nil {
		return Detail{}, fmt.Errorf("perfiles: no se pudieron leer las versiones: %w", err)
	}
	detail.Versions, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Version, error) {
		var version Version
		err := row.Scan(&version.Version, &version.Notes, &version.PublishedAt, &version.PublishedByName)
		return version, err
	})
	if err != nil {
		return Detail{}, fmt.Errorf("perfiles: no se pudieron leer las versiones: %w", err)
	}
	return detail, nil
}

// GetVersion devuelve una versión publicada con sus reglas.
func (service *Service) GetVersion(ctx context.Context, actor platform.Actor, id string, version string) (VersionRules, error) {
	number, err := strconv.Atoi(version)
	if err != nil || number <= 0 || !db.IsUUID(id) {
		return VersionRules{}, platform.ErrNotFound
	}
	var found VersionRules
	err = service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		const query = `
			SELECT
				v.version,
				v.notes,
				v.published_at,
				coalesce(u.name, ''),
				v.rules
			FROM statement_profile_versions v
			LEFT JOIN users u
				ON u.id = v.published_by
			WHERE v.profile_id = $1
			  AND v.version = $2`
		var rules []byte
		err := tx.QueryRow(ctx, query, id, number).Scan(
			&found.Version.Version,
			&found.Notes,
			&found.PublishedAt,
			&found.PublishedByName,
			&rules,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("perfiles: no se pudo leer la versión: %w", err)
		}
		found.Rules = pretty(rules)
		return nil
	})
	return found, err
}

// pretty devuelve unas reglas con sangría de dos espacios. Si cumplen la forma de
// statements.Rules las reordena como sus campos (la base guarda el JSON con las claves en otro
// orden); si no, solo les pone sangría. No escapa < ni >, que llevan los grupos de las
// expresiones.
func pretty(raw []byte) json.RawMessage {
	var rules statements.Rules
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&rules); err == nil {
		var out bytes.Buffer
		encoder := json.NewEncoder(&out)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(rules); err == nil {
			return json.RawMessage(bytes.TrimSpace(out.Bytes()))
		}
	}
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return json.RawMessage(raw)
	}
	return json.RawMessage(out.Bytes())
}

// problemsOf devuelve los problemas de unas reglas, vacío si se pueden usar.
func problemsOf(raw []byte, generic bool) []statements.Problem {
	_, err := statements.Compile(raw, generic)
	var rulesError *statements.RulesError
	if errors.As(err, &rulesError) {
		return rulesError.Problems
	}
	if err != nil {
		return []statements.Problem{{Message: err.Error()}}
	}
	return []statements.Problem{}
}

package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/files"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/spaces"
	"github.com/eliver-perez/konto/internal/statements"
)

// Estados de una importación de estado de cuenta (statement_imports.status, sección 7.7).
const (
	ImportQueued     = "queued"
	ImportProcessing = "processing"
	ImportReview     = "review"
	ImportConfirmed  = "confirmed"
	ImportFailed     = "failed"
	ImportDiscarded  = "discarded"
)

// maxFileNameLength es el largo máximo del nombre del archivo que se guarda para mostrarlo.
const maxFileNameLength = 200

// StatementImport es una importación de estado de cuenta como la ve un miembro del espacio.
type StatementImport struct {
	ID          string `json:"id"`
	AccountID   string `json:"account_id"`
	AccountName string `json:"account_name"`
	AccountKind string `json:"account_kind"`
	// ProfileID es el perfil que eligió el usuario o, ya leída, el que se usó; nulo mientras
	// Konto lo elige. ProfileVersion es la versión con la que se leyó.
	ProfileID      *string `json:"profile_id"`
	ProfileName    string  `json:"profile_name"`
	ProfileVersion *int    `json:"profile_version"`
	Generic        bool    `json:"generic"`
	FileName       string  `json:"file_name"`
	Status         string  `json:"status"`
	// ExtractionMethod es text u ocr, ya leída.
	ExtractionMethod *string              `json:"extraction_method"`
	PageCount        *int                 `json:"page_count"`
	Summary          statements.Summary   `json:"summary"`
	Warnings         []statements.Warning `json:"warnings"`
	// Totals compara la suma de las líneas con los totales del resumen (sección 10.7).
	Totals ImportTotals `json:"totals"`
	// CardPeriodID es el periodo de la tarjeta que tomó los datos del resumen al confirmar.
	CardPeriodID *string `json:"card_period_id"`
	// Error es el motivo, si falló: un texto fijo de Konto.
	Error       string     `json:"error"`
	LineCount   int        `json:"line_count"`
	QueuedAt    time.Time  `json:"queued_at"`
	FinishedAt  *time.Time `json:"finished_at"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
	CreatedBy   *string    `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
}

// StatementUpload es un PDF que sube un usuario para importarlo a una cuenta.
type StatementUpload struct {
	AccountID string
	// ProfileID es el perfil que eligió; vacío, Konto lo elige al leer.
	ProfileID string
	FileName  string
	Data      []byte
}

// StatementProfileOption es un perfil que el usuario puede elegir al subir un estado de cuenta.
type StatementProfileOption struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	BankID   *string `json:"bank_id"`
	BankName string  `json:"bank_name"`
	Kind     *string `json:"kind"`
	Generic  bool    `json:"generic"`
	Version  int     `json:"version"`
}

// importColumns son las columnas con las que se lee una importación.
const importColumns = `
		i.id,
		i.account_id,
		a.name,
		a.kind,
		i.profile_id,
		coalesce(p.name, ''),
		i.profile_version,
		coalesce(p.is_generic, false),
		i.file_name,
		i.status,
		i.extraction_method,
		i.page_count,
		i.summary,
		i.warnings,
		i.error,
		(
			SELECT count(*)
			FROM statement_import_lines l
			WHERE l.import_id = i.id
		),
		(
			SELECT coalesce(sum(l.amount_cents) FILTER (WHERE l.direction = 'out'), 0)
			FROM statement_import_lines l
			WHERE l.import_id = i.id
		),
		(
			SELECT coalesce(sum(l.amount_cents) FILTER (WHERE l.direction = 'in'), 0)
			FROM statement_import_lines l
			WHERE l.import_id = i.id
		),
		i.card_period_id,
		i.queued_at,
		i.finished_at,
		i.confirmed_at,
		i.created_by,
		i.created_at`

// importFrom es el origen de la lectura de una importación, con su cuenta y su perfil.
const importFrom = `
	FROM statement_imports i
	JOIN accounts a
		ON a.id = i.account_id
	LEFT JOIN statement_profiles p
		ON p.id = i.profile_id`

// scanImport lee una importación con las columnas de importColumns.
func scanImport(row pgx.Row) (StatementImport, error) {
	var (
		item     StatementImport
		summary  []byte
		warnings []byte
		lines    int64
	)
	err := row.Scan(&item.ID, &item.AccountID, &item.AccountName, &item.AccountKind, &item.ProfileID, &item.ProfileName,
		&item.ProfileVersion, &item.Generic, &item.FileName, &item.Status, &item.ExtractionMethod, &item.PageCount,
		&summary, &warnings, &item.Error, &lines, &item.Totals.ChargesCents, &item.Totals.CreditsCents,
		&item.CardPeriodID, &item.QueuedAt, &item.FinishedAt, &item.ConfirmedAt, &item.CreatedBy, &item.CreatedAt)
	if err != nil {
		return StatementImport{}, err
	}
	item.LineCount = int(lines)
	if err := json.Unmarshal(summary, &item.Summary); err != nil {
		return StatementImport{}, fmt.Errorf("finanzas: resumen de la importación ilegible: %w", err)
	}
	if err := json.Unmarshal(warnings, &item.Warnings); err != nil {
		return StatementImport{}, fmt.Errorf("finanzas: avisos de la importación ilegibles: %w", err)
	}
	if item.Warnings == nil {
		item.Warnings = []statements.Warning{}
	}
	item.Totals.check(item.Summary)
	return item, nil
}

// ImportTotals son las sumas de las líneas leídas (todas, se importen o no: el estado de cuenta
// las trae todas) y si cuadran con los totales del resumen.
type ImportTotals struct {
	ChargesCents int64 `json:"charges_cents"`
	CreditsCents int64 `json:"credits_cents"`
	// Checked dice si el resumen trae los dos totales para comparar; Balanced, si cuadran.
	Checked  bool `json:"checked"`
	Balanced bool `json:"balanced"`
}

// check compara las sumas con los totales del resumen, si los trae los dos.
func (totals *ImportTotals) check(summary statements.Summary) {
	if summary.TotalChargesCents == nil || summary.TotalCreditsCents == nil {
		return
	}
	totals.Checked = true
	totals.Balanced = *summary.TotalChargesCents == totals.ChargesCents && *summary.TotalCreditsCents == totals.CreditsCents
}

// findImport lee una importación del espacio; con lock la bloquea hasta el final de la
// transacción.
func findImport(ctx context.Context, tx pgx.Tx, spaceID string, importID string, lock bool) (StatementImport, error) {
	if !db.IsUUID(importID) {
		return StatementImport{}, platform.ErrNotFound
	}
	query := `
		SELECT` + importColumns + importFrom + `
		WHERE i.space_id = $1
		  AND i.id = $2`
	if lock {
		query += `
		FOR UPDATE OF i`
	}
	item, err := scanImport(tx.QueryRow(ctx, query, spaceID, importID))
	if errors.Is(err, pgx.ErrNoRows) {
		return StatementImport{}, platform.ErrNotFound
	}
	if err != nil {
		return StatementImport{}, fmt.Errorf("finanzas: no se pudo leer la importación: %w", err)
	}
	return item, nil
}

// StatementImports devuelve las importaciones del espacio, de la más reciente a la más
// antigua; con accountID, solo las de esa cuenta. Las ve cualquier miembro.
func (service *Service) StatementImports(ctx context.Context, caller platform.Caller, spaceID string, accountID string) ([]StatementImport, error) {
	if accountID != "" && !db.IsUUID(accountID) {
		return []StatementImport{}, nil
	}
	list := []StatementImport{}
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		query := `
			SELECT` + importColumns + importFrom + `
			WHERE i.space_id = $1
			  AND ($2::uuid IS NULL OR i.account_id = $2)
			ORDER BY i.created_at DESC, i.id
			LIMIT 200`
		rows, err := tx.Query(ctx, query, access.Space.ID, nullable(accountID))
		if err != nil {
			return fmt.Errorf("finanzas: no se pudieron leer las importaciones: %w", err)
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (StatementImport, error) {
			return scanImport(row)
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// StatementImport devuelve una importación del espacio. La ve cualquier miembro.
func (service *Service) StatementImport(ctx context.Context, caller platform.Caller, spaceID string, importID string) (StatementImport, error) {
	var item StatementImport
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		var err error
		item, err = findImport(ctx, tx, access.Space.ID, importID, false)
		return err
	})
	return item, err
}

// StatementProfileOptions devuelve los perfiles publicados y activos que se pueden elegir al
// subir un estado de cuenta: primero los del banco y tipo de la cuenta (si se da una), luego los
// demás y al final el genérico.
func (service *Service) StatementProfileOptions(ctx context.Context, caller platform.Caller, spaceID string, accountID string) ([]StatementProfileOption, error) {
	list := []StatementProfileOption{}
	err := service.view(ctx, caller, spaceID, func(tx pgx.Tx, access spaces.Access) error {
		var bankID, kind *string
		if accountID != "" {
			account, err := findAccount(ctx, tx, access.Space.ID, accountID, false)
			if err != nil {
				return err
			}
			bankID, kind = account.BankID, &account.Kind
		}
		const query = `
			SELECT
				p.id,
				p.name,
				p.bank_id,
				coalesce(b.short_name, ''),
				p.kind,
				p.is_generic,
				p.published_version
			FROM statement_profiles p
			LEFT JOIN banks b
				ON b.id = p.bank_id
			WHERE p.active
			  AND p.published_version > 0
			ORDER BY
				p.is_generic,
				(p.bank_id IS NOT DISTINCT FROM $1::uuid AND p.kind IS NOT DISTINCT FROM $2::text) DESC,
				b.short_name,
				p.name`
		rows, err := tx.Query(ctx, query, bankID, kind)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudieron leer los perfiles de lectura: %w", err)
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (StatementProfileOption, error) {
			var item StatementProfileOption
			err := row.Scan(&item.ID, &item.Name, &item.BankID, &item.BankName, &item.Kind, &item.Generic, &item.Version)
			return item, err
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// pdfProblem traduce el resultado de files.CheckPDF a un mensaje para el usuario.
func pdfProblem(err error) string {
	switch {
	case errors.Is(err, files.ErrEmpty):
		return "El archivo está vacío."
	case errors.Is(err, files.ErrTooLarge):
		return fmt.Sprintf("El archivo pasa de %d MB.", files.MaxPDFBytes>>20)
	default:
		return "Solo se aceptan archivos PDF."
	}
}

// cleanFileName deja el nombre del archivo listo para mostrarse: sin carpetas, sin caracteres de
// control y con un largo máximo. Solo se muestra; nunca llega a una ruta del disco.
func cleanFileName(name string) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return -1
		}
		return character
	}, name)
	name = strings.TrimSpace(name)
	if runes := []rune(name); len(runes) > maxFileNameLength {
		name = string(runes[:maxFileNameLength])
	}
	if name == "" {
		name = "estado-de-cuenta.pdf"
	}
	return name
}

// UploadStatement recibe el PDF de un estado de cuenta y lo deja en la cola (sección 10.1,
// pasos 1 a 3): revisa que sea un PDF, que la cuenta sea una tarjeta o una cuenta de débito del
// espacio y que el mismo archivo no se haya importado ya; lo guarda cifrado y crea la
// importación en cola. Lo hacen el Titular y el Editor. Si algo falla después de guardar el
// archivo, el archivo se borra.
func (service *Service) UploadStatement(ctx context.Context, caller platform.Caller, spaceID string, store *files.Store, input StatementUpload) (StatementImport, error) {
	problems := newProblems()
	if err := files.CheckPDF(input.Data); err != nil {
		problems.add("file", pdfProblem(err))
	}
	if input.ProfileID != "" && !db.IsUUID(input.ProfileID) {
		problems.add("profile_id", "Elige un perfil de lectura de la lista.")
	}
	if err := problems.err(); err != nil {
		return StatementImport{}, err
	}
	if store == nil {
		return StatementImport{}, errors.New("finanzas: falta el almacén de archivos")
	}
	digest := files.Digest(input.Data)
	fileName := cleanFileName(input.FileName)
	var (
		saved   string
		created StatementImport
	)
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		account, err := findAccount(ctx, tx, access.Space.ID, input.AccountID, false)
		switch {
		case errors.Is(err, platform.ErrNotFound):
			problems.add("account_id", "Elige una cuenta del espacio.")
		case err != nil:
			return err
		case account.Kind != KindCreditCard && account.Kind != KindDebit:
			problems.add("account_id", "Solo se importan estados de cuenta de tarjetas de crédito y de cuentas de débito.")
		case account.ArchivedAt != nil:
			problems.add("account_id", "La cuenta está archivada.")
		}
		if input.ProfileID != "" {
			usable, err := profileUsable(ctx, tx, input.ProfileID)
			if err != nil {
				return err
			}
			if !usable {
				problems.add("profile_id", "Elige un perfil de lectura publicado.")
			}
		}
		if err := problems.err(); err != nil {
			return err
		}
		if err := checkNewFile(ctx, tx, access.Space.ID, digest); err != nil {
			return err
		}
		stored, err := store.Save(input.Data)
		if err != nil {
			return err
		}
		saved = stored.Name
		fileID, importID := db.NewID(), db.NewID()
		const insertFile = `
			INSERT INTO stored_files (
				id,
				client_id,
				space_id,
				kind,
				path,
				sha256,
				size,
				mime
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
		_, err = tx.Exec(ctx, insertFile, fileID, access.Caller.Identity.ClientID, access.Space.ID, files.KindStatementPDF,
			stored.Name, stored.SHA256, stored.Size, files.MimePDF)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo guardar el archivo: %w", err)
		}
		const insertImport = `
			INSERT INTO statement_imports (
				id,
				client_id,
				space_id,
				account_id,
				profile_id,
				file_id,
				file_sha256,
				file_name
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
		_, err = tx.Exec(ctx, insertImport, importID, access.Caller.Identity.ClientID, access.Space.ID, account.ID,
			nullable(input.ProfileID), fileID, digest, fileName)
		if db.IsUniqueViolation(err, "statement_imports_one_live_file") {
			return duplicateFile()
		}
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo crear la importación: %w", err)
		}
		created, err = findImport(ctx, tx, access.Space.ID, importID, false)
		if err != nil {
			return err
		}
		return record(ctx, tx, access, audit.ActionStatementImportUploaded, audit.EntityStatementImport, importID, nil, map[string]any{
			"account_id": account.ID,
			"file_name":  fileName,
		})
	})
	if err != nil {
		if saved != "" {
			_ = store.Remove(saved)
		}
		return StatementImport{}, err
	}
	return created, nil
}

// duplicateFile es el error de un PDF que ya se importó (o se está importando) en el espacio.
func duplicateFile() error {
	return &platform.ConflictError{Message: "Este archivo ya se subió en este espacio. Búscalo en las importaciones; si lo descartaste, puedes volver a subirlo."}
}

// checkNewFile revisa que el mismo archivo (mismo SHA-256) no esté vivo en el espacio: en cola,
// en proceso, en revisión o confirmado (sección 10.1, paso 2). El índice único lo vuelve a
// exigir si dos subidas llegan a la vez.
func checkNewFile(ctx context.Context, tx pgx.Tx, spaceID string, digest string) error {
	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM statement_imports
			WHERE space_id = $1
			  AND file_sha256 = $2
			  AND status IN ('queued', 'processing', 'review', 'confirmed')
		)`
	var exists bool
	if err := tx.QueryRow(ctx, query, spaceID, digest).Scan(&exists); err != nil {
		return fmt.Errorf("finanzas: no se pudo revisar si el archivo ya se subió: %w", err)
	}
	if exists {
		return duplicateFile()
	}
	return nil
}

// profileUsable dice si un perfil está activo y publicado.
func profileUsable(ctx context.Context, tx pgx.Tx, profileID string) (bool, error) {
	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM statement_profiles
			WHERE id = $1
			  AND active
			  AND published_version > 0
		)`
	var usable bool
	if err := tx.QueryRow(ctx, query, profileID).Scan(&usable); err != nil {
		return false, fmt.Errorf("finanzas: no se pudo revisar el perfil de lectura: %w", err)
	}
	return usable, nil
}

// StatementWork es lo que el worker necesita para leer una importación: dónde está el archivo,
// la cuenta y los perfiles que puede usar.
type StatementWork struct {
	ImportID    string
	SpaceName   string
	AccountID   string
	AccountName string
	AccountKind string
	// FilePath es el nombre del archivo cifrado en la carpeta de subidas.
	FilePath string
	// Today es la fecha de la subida en la zona del espacio (AAAA-MM-DD): con ella se deduce el
	// año si el estado de cuenta no trae fecha de corte.
	Today string
	// Chosen dice que el usuario eligió el perfil: entonces Profiles tiene solo ese. Si no, son
	// los del banco y tipo de la cuenta, en orden, y al final el genérico.
	Chosen   bool
	Profiles []WorkProfile
}

// WorkProfile es una versión publicada de un perfil, con sus reglas.
type WorkProfile struct {
	ID      string
	Name    string
	Version int
	Generic bool
	Rules   json.RawMessage
}

// StatementWork lee, con el alcance de quien subió el archivo, lo que el worker necesita para
// leer una importación en proceso. Exige que quien la subió todavía pueda capturar en el espacio.
func (service *Service) StatementWork(ctx context.Context, caller platform.Caller, spaceID string, importID string) (StatementWork, error) {
	var work StatementWork
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		item, err := findImport(ctx, tx, access.Space.ID, importID, false)
		if err != nil {
			return err
		}
		if item.Status != ImportProcessing {
			return &platform.ConflictError{Message: "La importación no está en proceso."}
		}
		account, err := findAccount(ctx, tx, access.Space.ID, item.AccountID, false)
		if err != nil {
			return err
		}
		const fileQuery = `
			SELECT
				f.path
			FROM statement_imports i
			JOIN stored_files f
				ON f.id = i.file_id
			WHERE i.id = $1
			  AND f.deleted_at IS NULL`
		if err := tx.QueryRow(ctx, fileQuery, item.ID).Scan(&work.FilePath); err != nil {
			return fmt.Errorf("finanzas: no se encontró el archivo de la importación: %w", err)
		}
		location, err := time.LoadLocation(access.Space.Timezone)
		if err != nil {
			location = time.UTC
		}
		work.ImportID = item.ID
		work.SpaceName = access.Space.Name
		work.AccountID = account.ID
		work.AccountName = account.Name
		work.AccountKind = account.Kind
		work.Today = item.CreatedAt.In(location).Format(time.DateOnly)
		work.Chosen = item.ProfileID != nil
		work.Profiles, err = workProfiles(ctx, tx, item.ProfileID, account)
		return err
	})
	return work, err
}

// workProfiles lee las versiones publicadas de los perfiles que puede usar una importación: el
// que eligió el usuario o, si no eligió, los activos del banco y tipo de la cuenta y al final el
// genérico.
func workProfiles(ctx context.Context, tx pgx.Tx, chosen *string, account Account) ([]WorkProfile, error) {
	const query = `
		SELECT
			p.id,
			p.name,
			v.version,
			p.is_generic,
			v.rules
		FROM statement_profiles p
		JOIN statement_profile_versions v
			ON v.profile_id = p.id
			AND v.version = p.published_version
		WHERE CASE
			WHEN $1::uuid IS NOT NULL THEN p.id = $1
			ELSE p.active AND (p.is_generic OR (p.bank_id = $2::uuid AND p.kind = $3))
		END
		ORDER BY p.is_generic, p.name`
	rows, err := tx.Query(ctx, query, chosen, account.BankID, account.Kind)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los perfiles de la importación: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (WorkProfile, error) {
		var item WorkProfile
		err := row.Scan(&item.ID, &item.Name, &item.Version, &item.Generic, &item.Rules)
		return item, err
	})
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer los perfiles de la importación: %w", err)
	}
	if len(list) == 0 {
		return nil, &platform.ConflictError{Message: "No hay un perfil de lectura publicado para leer este estado de cuenta."}
	}
	return list, nil
}

// StatementReading es lo que el worker leyó de un estado de cuenta.
type StatementReading struct {
	ProfileID      string
	ProfileVersion int
	Method         string
	PageCount      int
	// TextEnc es el texto extraído, cifrado por el worker.
	TextEnc []byte
	Result  statements.Result
}

// SaveStatementReading guarda, con el alcance de quien subió el archivo, lo que se leyó: las
// líneas con su huella, el resumen y los avisos, y deja la importación en revisión. after corre
// en la misma transacción (el worker encola ahí el aviso por correo).
func (service *Service) SaveStatementReading(ctx context.Context, caller platform.Caller, spaceID string, importID string, reading StatementReading, after func(tx pgx.Tx, access spaces.Access, saved StatementImport) error) (StatementImport, error) {
	var saved StatementImport
	need := spaces.Need{Action: spaces.ActionCapture, Write: true}
	err := service.spaces.InSpace(ctx, caller, spaceID, need, func(tx pgx.Tx, access spaces.Access) error {
		item, err := findImport(ctx, tx, access.Space.ID, importID, true)
		if err != nil {
			return err
		}
		if item.Status != ImportProcessing {
			return &platform.ConflictError{Message: "La importación no está en proceso."}
		}
		// Un intento anterior pudo dejar líneas si se cortó después de guardarlas.
		if _, err := tx.Exec(ctx, `DELETE FROM statement_import_lines WHERE import_id = $1`, item.ID); err != nil {
			return fmt.Errorf("finanzas: no se pudieron limpiar las líneas de la importación: %w", err)
		}
		if err := insertImportLines(ctx, tx, access, item, reading.Result.Lines); err != nil {
			return err
		}
		summary, err := json.Marshal(reading.Result.Summary)
		if err != nil {
			return err
		}
		warnings, err := json.Marshal(reading.Result.Warnings)
		if err != nil {
			return err
		}
		const update = `
			UPDATE statement_imports
			SET
				profile_id = $2,
				profile_version = $3,
				status = 'review',
				extraction_method = $4,
				page_count = $5,
				text_enc = $6,
				summary = $7,
				warnings = $8,
				error = '',
				finished_at = now()
			WHERE id = $1`
		_, err = tx.Exec(ctx, update, item.ID, reading.ProfileID, reading.ProfileVersion, reading.Method, reading.PageCount,
			reading.TextEnc, summary, warnings)
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo guardar la lectura: %w", err)
		}
		saved, err = findImport(ctx, tx, access.Space.ID, item.ID, false)
		if err != nil {
			return err
		}
		if after != nil {
			return after(tx, access, saved)
		}
		return nil
	})
	return saved, err
}

// insertImportLines concilia las líneas leídas (sección 10.6) y las guarda en orden, cada una
// con su huella, su decisión y lo que se propone para importarla.
func insertImportLines(ctx context.Context, tx pgx.Tx, access spaces.Access, item StatementImport, lines []statements.Line) error {
	lines, err := knownCurrencies(ctx, tx, lines)
	if err != nil {
		return err
	}
	hashes, reviews, err := reviewLines(ctx, tx, access, item, lines)
	if err != nil {
		return err
	}
	const insert = `
		INSERT INTO statement_import_lines (
			id,
			client_id,
			space_id,
			import_id,
			line_no,
			page,
			text_line,
			date,
			description,
			amount_cents,
			direction,
			kind,
			original_currency,
			original_amount_cents,
			plastic_last4,
			installment_number,
			installment_months,
			confidence,
			proposed_category_id,
			proposed_person_id,
			match_transaction_id,
			match_reason,
			decision,
			line_hash
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22,
			$23, $24)`
	for index, line := range lines {
		review := reviews[index]
		var installmentNumber, installmentMonths any
		if line.InstallmentMonths > 0 {
			installmentNumber, installmentMonths = line.InstallmentNumber, line.InstallmentMonths
		}
		var originalAmount any
		if line.OriginalCurrency != "" {
			originalAmount = line.OriginalAmountCents
		}
		_, err := tx.Exec(ctx, insert, db.NewID(), access.Caller.Identity.ClientID, access.Space.ID, item.ID, index+1,
			line.Page, line.TextLine, line.Date, line.Description, line.AmountCents, line.Direction, line.Kind,
			nullable(line.OriginalCurrency), originalAmount, nullable(line.PlasticLast4), installmentNumber,
			installmentMonths, line.Confidence, nullable(review.categoryID), nullable(review.personID),
			nullable(review.matchID), nullable(review.matchReason), review.decision, hashes[index])
		if err != nil {
			return fmt.Errorf("finanzas: no se pudo guardar la línea %d de la importación: %w", index+1, err)
		}
	}
	return nil
}

// knownCurrencies lee el catálogo de monedas y deja la moneda extranjera solo en las líneas
// cuya moneda está en él (withKnownCurrencies). Se hace antes de calcular las huellas, así que la
// misma línea da siempre la misma huella.
func knownCurrencies(ctx context.Context, tx pgx.Tx, lines []statements.Line) ([]statements.Line, error) {
	rows, err := tx.Query(ctx, `
		SELECT code
		FROM currencies`)
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer las monedas: %w", err)
	}
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("finanzas: no se pudieron leer las monedas: %w", err)
	}
	known := map[string]bool{}
	for _, code := range codes {
		known[code] = true
	}
	return withKnownCurrencies(lines, known), nil
}

// withKnownCurrencies deja la moneda extranjera solo en las líneas cuya moneda está en known
// (las líneas y los movimientos referencian el catálogo). El lector acepta cualquier código de
// tres letras: una moneda que Konto no tiene, o un código mal leído por el OCR («U5D»), no debe
// tumbar la importación. En esas líneas el importe original pasa a la descripción, para no
// perderlo, y el importe en pesos queda igual. Devuelve una copia; las líneas recibidas no
// cambian.
func withKnownCurrencies(lines []statements.Line, known map[string]bool) []statements.Line {
	checked := make([]statements.Line, len(lines))
	for index, line := range lines {
		if line.OriginalCurrency != "" && !known[line.OriginalCurrency] {
			line.Description = fmt.Sprintf("%s %s %d.%02d", line.Description, line.OriginalCurrency,
				line.OriginalAmountCents/100, line.OriginalAmountCents%100)
			line.OriginalCurrency, line.OriginalAmountCents = "", 0
		}
		checked[index] = line
	}
	return checked
}

// LineHash es la huella de una línea de estado de cuenta (sección 10.6): SHA-256 de la cuenta,
// la fecha, el importe con su dirección, la descripción normalizada y el número de ocurrencia
// de esa misma combinación en el archivo. Dos estados de cuenta con periodos encimados dan la
// misma huella para el mismo movimiento; dos compras iguales el mismo día, huellas distintas.
// occurrences lleva la cuenta de las combinaciones ya vistas en el archivo.
func LineHash(accountID string, line statements.Line, occurrences map[string]int) string {
	amount := line.AmountCents
	if line.Direction == statements.DirectionIn {
		amount = -amount
	}
	key := fmt.Sprintf("%s|%s|%d|%s", accountID, line.Date, amount, normalizeDescription(line.Description))
	occurrences[key]++
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d", key, occurrences[key])))
	return hex.EncodeToString(sum[:])
}

// normalizeDescription deja solo letras y cifras en mayúsculas, separadas por un espacio: así un
// guion o un espacio de más (frecuentes en el OCR) no cambian la huella.
func normalizeDescription(text string) string {
	fields := strings.FieldsFunc(strings.ToUpper(text), func(character rune) bool {
		return !unicode.IsLetter(character) && !unicode.IsDigit(character)
	})
	return strings.Join(fields, " ")
}

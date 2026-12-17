// Package importer procesa en el worker la cola de importaciones de estados de cuenta (sección
// 10.1, pasos 3 y 4): aparta cada importación en cola, descifra su PDF, saca el texto (con OCR si
// hace falta), elige el perfil, lee el resumen y los movimientos, guarda el resultado y avisa por
// correo a quien la subió.
//
// Con el alcance de plataforma solo aparta y termina con error, que son operaciones de la cola
// sin datos del estado de cuenta. Todo lo demás corre con el alcance de quien subió el archivo,
// como en los avisos de pago (internal/alerts), así que el worker solo ve lo que esa persona
// puede ver.
package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/extract"
	"github.com/eliver-perez/konto/internal/files"
	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/seal"
	"github.com/eliver-perez/konto/internal/spaces"
	"github.com/eliver-perez/konto/internal/statements"
)

// Ajustes de la cola.
const (
	// Workers es cuántas importaciones se procesan a la vez (prompt de la etapa 6: máximo 2): el
	// OCR usa un núcleo por página y el VPS es pequeño.
	Workers = 2
	// PollInterval es cada cuánto se busca trabajo cuando la cola está vacía.
	PollInterval = 5 * time.Second
	// StaleAfter es cuánto puede llevar una importación en proceso antes de darla por
	// interrumpida: más que ProcessTimeout, así que una que pasa de StaleAfter ya no la atiende
	// ningún lector.
	StaleAfter = 10 * time.Minute
	// ProcessTimeout es el tiempo máximo para procesar una importación (extraer, leer y
	// guardar). Es menor que StaleAfter para que la revisión periódica de la cola nunca devuelva
	// una importación que un lector sigue procesando.
	ProcessTimeout = 8 * time.Minute
	// RequeueEvery es cada cuánto se revisa la cola en busca de importaciones interrumpidas.
	// Además de al arrancar: si el worker se reinició a la mitad de una lectura, la importación
	// todavía no pasa de StaleAfter y hay que volver a revisarla después.
	RequeueEvery = time.Minute
	// MaxAttempts es cuántas veces se intenta una importación interrumpida antes de darla por
	// fallida.
	MaxAttempts = 3
	// TextSealPurpose es el propósito con el que se cifra el texto extraído (statement_imports.text_enc).
	TextSealPurpose = "statement-text"
)

// Mensajes fijos de error de una importación: es lo único que ve el superadministrador en el
// panel, así que nunca llevan datos del estado de cuenta.
const (
	failNoAccess   = "Quien subió el archivo ya no puede capturar en el espacio."
	failNoFile     = "No se encontró el archivo. Vuelve a subirlo."
	failPassword   = "El PDF está protegido con contraseña: quítasela y vuelve a subirlo."
	failUnreadable = "El archivo no se pudo abrir como PDF."
	failTooMany    = "El PDF tiene demasiadas páginas (el máximo es 30)."
	failTimeout    = "Se acabó el tiempo para leer el PDF. Intenta con un archivo más pequeño."
	failNoText     = "El PDF no tiene texto legible, ni con OCR."
	failNoProfile  = "No hay un perfil de lectura publicado para este estado de cuenta."
	failInternal   = "No se pudo procesar el estado de cuenta por un error de Konto."
)

// Ledger es la parte de ledger.Service que usa la cola: preparar el trabajo y guardar la lectura,
// las dos con el alcance de quien subió el archivo. Es una interfaz para que las pruebas puedan
// simular lo que pasa entre una y otra (por ejemplo, que esa persona pierda su rol a media lectura).
type Ledger interface {
	StatementWork(ctx context.Context, caller platform.Caller, spaceID string, importID string) (ledger.StatementWork, error)
	SaveStatementReading(ctx context.Context, caller platform.Caller, spaceID string, importID string, reading ledger.StatementReading, after func(tx pgx.Tx, access spaces.Access, saved ledger.StatementImport) error) (ledger.StatementImport, error)
}

// Job atiende la cola de importaciones.
type Job struct {
	database  *db.DB
	ledger    Ledger
	store     *files.Store
	extractor *extract.Extractor
	text      *seal.Box
	queue     *notify.Queue
	publicURL string
	logger    *slog.Logger
	poll      time.Duration
	requeue   time.Duration
}

// Options son las dependencias de la cola de importaciones.
type Options struct {
	Database *db.DB
	// Ledger es normalmente un *ledger.Service.
	Ledger    Ledger
	Store     *files.Store
	Extractor *extract.Extractor
	// DataKey es la llave maestra: con ella se cifra el texto extraído.
	DataKey []byte
	Queue   *notify.Queue
	// PublicURL es la dirección pública, para el enlace del correo; vacía, sin enlace.
	PublicURL string
	Logger    *slog.Logger
	// PollInterval es cada cuánto se busca trabajo con la cola vacía; cero usa PollInterval.
	PollInterval time.Duration
	// RequeueEvery es cada cuánto se revisa la cola en busca de importaciones interrumpidas;
	// cero usa RequeueEvery. Las pruebas lo acortan para no esperar un minuto.
	RequeueEvery time.Duration
}

// New prepara la cola de importaciones.
func New(options Options) (*Job, error) {
	if options.Database == nil || options.Ledger == nil || options.Store == nil || options.Extractor == nil ||
		options.Queue == nil || options.Logger == nil {
		return nil, errors.New("importaciones: faltan dependencias")
	}
	box, err := seal.New(options.DataKey, TextSealPurpose)
	if err != nil {
		return nil, fmt.Errorf("importaciones: %w", err)
	}
	poll := options.PollInterval
	if poll <= 0 {
		poll = PollInterval
	}
	requeue := options.RequeueEvery
	if requeue <= 0 {
		requeue = RequeueEvery
	}
	return &Job{
		database:  options.Database,
		ledger:    options.Ledger,
		store:     options.Store,
		extractor: options.Extractor,
		text:      box,
		queue:     options.Queue,
		publicURL: options.PublicURL,
		logger:    options.Logger,
		poll:      poll,
		requeue:   requeue,
	}, nil
}

// claimed es una importación apartada: solo identificadores.
type claimed struct {
	importID string
	clientID string
	spaceID  string
	userID   string
}

// Run atiende la cola con Workers lectores y, aparte, devuelve a la cola las importaciones
// interrumpidas (al arrancar y cada RequeueEvery), hasta que el contexto se cancela.
func (job *Job) Run(ctx context.Context) {
	var group sync.WaitGroup
	group.Add(1)
	go func() {
		defer group.Done()
		job.requeueLoop(ctx)
	}()
	for range Workers {
		group.Add(1)
		go func() {
			defer group.Done()
			job.loop(ctx)
		}()
	}
	group.Wait()
}

// requeueLoop revisa la cola al arrancar y luego cada RequeueEvery (o lo que diga Options). Sin la revisión periódica,
// una importación cortada por un reinicio rápido (menos de StaleAfter) se quedaría en proceso
// hasta el siguiente arranque, sin poder descartarse ni volver a subirse.
func (job *Job) requeueLoop(ctx context.Context) {
	for ctx.Err() == nil {
		if requeued, err := job.Requeue(ctx); err != nil && ctx.Err() == nil {
			job.logger.Error("no se pudo revisar la cola de importaciones", "error", err)
		} else if requeued > 0 {
			job.logger.Info("importaciones interrumpidas devueltas a la cola", "cantidad", requeued)
		}
		select {
		case <-ctx.Done():
		case <-time.After(job.requeue):
		}
	}
}

// loop procesa importaciones mientras haya y, con la cola vacía, espera PollInterval.
func (job *Job) loop(ctx context.Context) {
	for ctx.Err() == nil {
		processed, err := job.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			job.logger.Error("no se pudo apartar una importación", "error", err)
		}
		if processed {
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(job.poll):
		}
	}
}

// Requeue devuelve a la cola las importaciones que se quedaron en proceso (el worker se detuvo a
// la mitad) y da por fallidas las que agotaron sus intentos.
func (job *Job) Requeue(ctx context.Context) (int, error) {
	var requeued int
	err := job.database.InPlatform(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT konto_requeue_stale_statement_imports($1, $2)`, StaleAfter, MaxAttempts).Scan(&requeued)
	})
	return requeued, err
}

// RunOnce aparta una importación y la procesa. Dice si había una. Un error al procesarla termina
// la importación como fallida; solo devuelve error si no se pudo apartar.
func (job *Job) RunOnce(ctx context.Context) (bool, error) {
	item, found, err := job.claim(ctx)
	if err != nil || !found {
		return false, err
	}
	job.process(ctx, item)
	return true, nil
}

// claim aparta la siguiente importación en cola, con el alcance de plataforma.
func (job *Job) claim(ctx context.Context) (claimed, bool, error) {
	var (
		item  claimed
		found bool
	)
	err := job.database.InPlatform(ctx, func(tx pgx.Tx) error {
		var userID *string
		err := tx.QueryRow(ctx, `
			SELECT
				import_id,
				client_id,
				space_id,
				user_id
			FROM konto_claim_statement_import()`).Scan(&item.importID, &item.clientID, &item.spaceID, &userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		if userID != nil {
			item.userID = *userID
		}
		return nil
	})
	return item, found, err
}

// failure es el motivo por el que una importación no se pudo leer: el mensaje fijo para el
// usuario y el error interno para el registro.
type failure struct {
	message string
	cause   error
}

// Error devuelve el error interno.
func (reason *failure) Error() string {
	if reason.cause == nil {
		return reason.message
	}
	return reason.cause.Error()
}

// process lee una importación apartada y guarda el resultado; si algo falla, la termina con su
// motivo y avisa a quien la subió. El trabajo tiene ProcessTimeout; el fallo se anota con el
// contexto del worker, que sigue vivo aunque ese tiempo se acabe.
func (job *Job) process(ctx context.Context, item claimed) {
	started := time.Now()
	logger := job.logger.With("importacion", item.importID, "espacio", item.spaceID)
	if item.userID == "" {
		job.fail(ctx, item, nil, &failure{message: failNoAccess})
		return
	}
	workCtx, cancel := context.WithTimeout(ctx, ProcessTimeout)
	defer cancel()
	caller := platform.Caller{Identity: auth.Identity{UserID: item.userID, ClientID: item.clientID}}
	work, err := job.ledger.StatementWork(workCtx, caller, item.spaceID, item.importID)
	if err != nil {
		job.fail(ctx, item, nil, failureOf(workCtx, err))
		return
	}
	saved, err := job.read(workCtx, caller, item, work)
	if err != nil {
		job.fail(ctx, item, &work, failureOf(workCtx, err))
		return
	}
	logger.Info("importación leída", "movimientos", saved.LineCount, "metodo", derefText(saved.ExtractionMethod),
		"duracion", time.Since(started).Round(time.Millisecond))
}

// read descifra el PDF, saca el texto, elige el perfil, lee y guarda. El aviso por correo se
// encola en la misma transacción que el resultado.
func (job *Job) read(ctx context.Context, caller platform.Caller, item claimed, work ledger.StatementWork) (ledger.StatementImport, error) {
	pdf, err := job.store.Open(work.FilePath)
	if err != nil {
		return ledger.StatementImport{}, &failure{message: failNoFile, cause: err}
	}
	document, err := job.extractor.Extract(ctx, pdf)
	if err != nil {
		return ledger.StatementImport{}, extractFailure(err)
	}
	profile, chosen, err := chooseProfile(work, document, job.logger)
	if err != nil {
		return ledger.StatementImport{}, err
	}
	result := statements.Read(document, profile, statements.Options{AccountKind: work.AccountKind, Today: work.Today})
	plain, err := json.Marshal(document)
	if err != nil {
		return ledger.StatementImport{}, err
	}
	sealed, err := job.text.Seal(plain, item.importID)
	if err != nil {
		return ledger.StatementImport{}, err
	}
	reading := ledger.StatementReading{
		ProfileID:      chosen.ID,
		ProfileVersion: chosen.Version,
		Method:         document.Method,
		PageCount:      len(document.Pages),
		TextEnc:        sealed,
		Result:         result,
	}
	return job.ledger.SaveStatementReading(ctx, caller, item.spaceID, item.importID, reading,
		func(tx pgx.Tx, access spaces.Access, saved ledger.StatementImport) error {
			to, err := readRecipient(ctx, tx, item.userID, access.Space.Timezone)
			if err != nil {
				return err
			}
			notice := notify.StatementNotice{
				SpaceName:   access.Space.Name,
				AccountName: work.AccountName,
				Lines:       saved.LineCount,
				Link:        ImportLink(job.publicURL, item.spaceID, item.importID),
			}
			return job.queue.Enqueue(ctx, tx, notify.StatementReady(to, notice))
		})
}

// chooseProfile elige el perfil con que se lee: el que eligió el usuario o, si no eligió, el
// primero de los del banco de la cuenta que reconozca el formato; si ninguno, el genérico. Un
// perfil publicado con reglas que ya no compilan se salta (no debería pasar: se validan al
// publicar).
func chooseProfile(work ledger.StatementWork, document extract.Document, logger *slog.Logger) (*statements.Profile, ledger.WorkProfile, error) {
	for _, candidate := range work.Profiles {
		profile, err := statements.Compile(candidate.Rules, candidate.Generic)
		if err != nil {
			logger.Error("perfil de lectura publicado con reglas inválidas", "perfil", candidate.ID, "version", candidate.Version, "error", err)
			continue
		}
		if work.Chosen || profile.Detects(document) {
			return profile, candidate, nil
		}
	}
	return nil, ledger.WorkProfile{}, &failure{message: failNoProfile}
}

// failureOf traduce un error al preparar o guardar la lectura al motivo para el usuario: si
// quien subió el archivo ya no puede capturar en el espacio (también si lo perdió mientras se
// leía), si se acabó ProcessTimeout o un conflicto con su mensaje. Con ProcessTimeout vencido,
// cualquier error es consecuencia de eso. Un motivo ya decidido (de la extracción o del perfil)
// se respeta; lo demás es un error de Konto.
func failureOf(workCtx context.Context, err error) *failure {
	if errors.Is(workCtx.Err(), context.DeadlineExceeded) {
		return &failure{message: failTimeout, cause: err}
	}
	var reason *failure
	if errors.As(err, &reason) {
		return reason
	}
	reason = &failure{message: failInternal, cause: err}
	var conflict *platform.ConflictError
	switch {
	case errors.Is(err, platform.ErrNotFound), errors.Is(err, spaces.ErrForbidden), errors.Is(err, spaces.ErrArchived),
		errors.Is(err, spaces.ErrTwoFactorSetupRequired), errors.Is(err, auth.ErrNotAuthenticated):
		reason.message = failNoAccess
	case errors.As(err, &conflict):
		reason.message = conflict.Message
	}
	return reason
}

// extractFailure traduce un error de la extracción al motivo para el usuario.
func extractFailure(err error) error {
	reason := &failure{message: failInternal, cause: err}
	switch {
	case errors.Is(err, extract.ErrPassword):
		reason.message = failPassword
	case errors.Is(err, extract.ErrUnreadable):
		reason.message = failUnreadable
	case errors.Is(err, extract.ErrTooManyPages):
		reason.message = failTooMany
	case errors.Is(err, extract.ErrTimeout):
		reason.message = failTimeout
	case errors.Is(err, extract.ErrNoText):
		reason.message = failNoText
	}
	return reason
}

// fail termina la importación con su motivo (alcance de plataforma) y, si se sabe de qué cuenta
// era, avisa por correo a quien la subió (con su propio alcance). El aviso es lo de menos: si no
// se puede encolar, solo se anota en el registro.
func (job *Job) fail(ctx context.Context, item claimed, work *ledger.StatementWork, reason *failure) {
	logger := job.logger.With("importacion", item.importID, "espacio", item.spaceID)
	if reason.message == failInternal {
		logger.Error("no se pudo procesar una importación", "error", reason.cause)
	} else {
		logger.Warn("importación fallida", "motivo", reason.message, "error", reason.cause)
	}
	// Con el contexto cancelado (el worker se detiene) la importación se queda en proceso: la
	// revisión de la cola la devuelve cuando pasa de StaleAfter.
	if ctx.Err() != nil {
		return
	}
	err := job.database.InPlatform(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT konto_fail_statement_import($1, $2)`, item.importID, reason.message)
		return err
	})
	if err != nil {
		logger.Error("no se pudo marcar la importación como fallida", "error", err)
		return
	}
	if work == nil || item.userID == "" {
		return
	}
	err = job.database.InUser(ctx, item.clientID, item.userID, func(tx pgx.Tx) error {
		to, err := readRecipient(ctx, tx, item.userID, "")
		if err != nil {
			return err
		}
		notice := notify.StatementNotice{
			SpaceName:   work.SpaceName,
			AccountName: work.AccountName,
			Error:       reason.message,
			Link:        ImportLink(job.publicURL, item.spaceID, item.importID),
		}
		return job.queue.Enqueue(ctx, tx, notify.StatementFailed(to, notice))
	})
	if err != nil {
		logger.Warn("no se pudo encolar el aviso de importación fallida", "error", err)
	}
}

// readRecipient lee el correo y el nombre de quien subió el archivo, con su propio alcance.
func readRecipient(ctx context.Context, tx pgx.Tx, userID string, timezone string) (notify.Recipient, error) {
	const query = `
		SELECT
			email,
			name
		FROM users
		WHERE id = $1`
	to := notify.Recipient{Timezone: timezone}
	if err := tx.QueryRow(ctx, query, userID).Scan(&to.Email, &to.Name); err != nil {
		return notify.Recipient{}, fmt.Errorf("importaciones: no se pudo leer el destinatario: %w", err)
	}
	return to, nil
}

// ImportLink es la dirección de una importación en Konto, con el espacio que la aplicación debe
// abrir: «https://…/importaciones/{importación}?espacio={espacio}». Vacía sin dirección pública.
func ImportLink(publicURL string, spaceID string, importID string) string {
	if publicURL == "" {
		return ""
	}
	return publicURL + "/importaciones/" + url.PathEscape(importID) + "?espacio=" + url.QueryEscape(spaceID)
}

// OpenText descifra el texto extraído de una importación (text_enc). Lo usan la vista previa y
// el probador.
func OpenText(dataKey []byte, importID string, sealed []byte) (extract.Document, error) {
	box, err := seal.New(dataKey, TextSealPurpose)
	if err != nil {
		return extract.Document{}, err
	}
	plain, err := box.Open(sealed, importID)
	if err != nil {
		return extract.Document{}, err
	}
	var document extract.Document
	err = json.Unmarshal(plain, &document)
	return document, err
}

// derefText devuelve el texto de un puntero, o vacío.
func derefText(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

package notify

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/testdb"
)

// recordingSender es un Sender de prueba: guarda lo que se le pide enviar y falla cuando la
// prueba se lo indica.
type recordingSender struct {
	mutex sync.Mutex
	sent  []Message
	// failWith hace que cada envío falle con este error.
	failWith error
	// onSend, si está, se llama al empezar cada envío.
	onSend func()
}

// Send guarda el mensaje o devuelve el error configurado.
func (sender *recordingSender) Send(_ context.Context, message Message) error {
	sender.mutex.Lock()
	defer sender.mutex.Unlock()
	if sender.onSend != nil {
		sender.onSend()
	}
	if sender.failWith != nil {
		return sender.failWith
	}
	sender.sent = append(sender.sent, message)
	return nil
}

// count devuelve cuántos mensajes se han enviado.
func (sender *recordingSender) count() int {
	sender.mutex.Lock()
	defer sender.mutex.Unlock()
	return len(sender.sent)
}

// quietLogger es un registro que descarta todo, para no ensuciar la salida de las pruebas.
func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// testQueue es la cola de las pruebas: todas usan la misma llave maestra sintética, como la
// API y el worker de una misma instalación.
func testQueue(t *testing.T) *Queue {
	t.Helper()
	queue, err := NewQueue(bytes.Repeat([]byte{5}, 32))
	if err != nil {
		t.Fatalf("no se pudo crear la cola de prueba: %v", err)
	}
	return queue
}

// enqueueTest encola un correo de prueba con el rol de la aplicación, como lo hace la API.
func enqueueTest(t *testing.T, database *testdb.Database, message Message) {
	t.Helper()
	queue := testQueue(t)
	err := database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
		return queue.Enqueue(context.Background(), tx, message)
	})
	if err != nil {
		t.Fatalf("no se pudo encolar el correo de prueba: %v", err)
	}
}

// outboxRow es el estado de un correo en la cola.
type outboxRow struct {
	Status   string
	Attempts int
	Error    string
	// Subject, HTML y Text son el asunto y los cuerpos como están guardados: cifrados, o
	// nulos cuando el correo ya salió o quedó como fallido.
	Subject []byte
	HTML    []byte
	Text    []byte
	Sent    bool
	// DueIn es cuánto falta para el siguiente intento (negativo si ya le toca).
	DueIn time.Duration
}

// hasContent dice si el correo conserva su asunto y sus dos cuerpos.
func (row outboxRow) hasContent() bool {
	return row.Subject != nil && row.HTML != nil && row.Text != nil
}

// isEmpty dice si del correo ya no queda ni el asunto ni ninguno de los cuerpos.
func (row outboxRow) isEmpty() bool {
	return row.Subject == nil && row.HTML == nil && row.Text == nil
}

// readOutbox lee el único correo de la cola de la prueba.
func readOutbox(t *testing.T, database *testdb.Database) outboxRow {
	t.Helper()
	const query = `
		SELECT
			status,
			attempts,
			error,
			subject_enc,
			body_html_enc,
			body_text_enc,
			sent_at IS NOT NULL,
			extract(epoch FROM next_attempt_at - now())::float8
		FROM email_outbox`
	var row outboxRow
	var seconds float64
	err := database.Owner.Pool().QueryRow(context.Background(), query).Scan(
		&row.Status,
		&row.Attempts,
		&row.Error,
		&row.Subject,
		&row.HTML,
		&row.Text,
		&row.Sent,
		&seconds,
	)
	if err != nil {
		t.Fatalf("no se pudo leer la cola: %v", err)
	}
	row.DueIn = time.Duration(seconds * float64(time.Second))
	return row
}

// makeDue adelanta el siguiente intento de todos los correos pendientes, como si ya hubiera
// pasado la espera.
func makeDue(t *testing.T, database *testdb.Database) {
	t.Helper()
	const update = `
		UPDATE email_outbox
		SET next_attempt_at = now() - interval '1 second'
		WHERE status = 'pending'`
	if _, err := database.Owner.Pool().Exec(context.Background(), update); err != nil {
		t.Fatalf("no se pudo adelantar la cola: %v", err)
	}
}

// TestWorkerSendsAndClearsBody comprueba la entrega: el correo se descifra y se manda una
// vez, tal como se encoló; queda como enviado, y su asunto y su cuerpo (que trae un enlace de
// un solo uso) se borran de la base.
func TestWorkerSendsAndClearsBody(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	sender := &recordingSender{}
	worker := NewWorker(database.App, testQueue(t), sender, quietLogger())
	message := sampleMessage()
	enqueueTest(t, database, message)

	sent, failed, err := worker.ProcessDue(context.Background())
	if err != nil || sent != 1 || failed != 0 {
		t.Fatalf("se esperaba 1 enviado y 0 fallidos: %d, %d (error: %v)", sent, failed, err)
	}
	if sender.count() != 1 || sender.sent[0] != message {
		t.Errorf("el correo entregado no es el que se encoló: %+v", sender.sent)
	}

	row := readOutbox(t, database)
	if row.Status != "sent" || !row.Sent || row.Attempts != 1 || row.Error != "" {
		t.Errorf("estado de la cola después de enviar: %+v", row)
	}
	if !row.isEmpty() {
		t.Error("al enviarse, el asunto y el cuerpo del correo debían borrarse de la base")
	}

	// Una segunda pasada no vuelve a mandar nada.
	sent, failed, err = worker.ProcessDue(context.Background())
	if err != nil || sent != 0 || failed != 0 || sender.count() != 1 {
		t.Errorf("un correo enviado no se manda otra vez: %d, %d (error: %v)", sent, failed, err)
	}
}

// TestWorkerRetriesAndGivesUp comprueba los reintentos: cada fallo anota el error y programa
// el siguiente intento con más espera; al acabarse, el correo queda como fallido. Mientras siga
// vigente conserva su contenido cifrado, para poder reintentarlo desde el panel (D-048).
func TestWorkerRetriesAndGivesUp(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	sender := &recordingSender{failWith: errors.New("el servidor de correo no responde \x00 \xff")}
	worker := NewWorker(database.App, testQueue(t), sender, quietLogger())
	enqueueTest(t, database, sampleMessage())

	for attempt := 1; attempt <= len(retryDelays); attempt++ {
		sent, failed, err := worker.ProcessDue(context.Background())
		if err != nil || sent != 0 || failed != 1 {
			t.Fatalf("intento %d: se esperaba 1 fallido: %d, %d (error: %v)", attempt, sent, failed, err)
		}
		row := readOutbox(t, database)
		if row.Status != "pending" || row.Attempts != attempt {
			t.Fatalf("intento %d: el correo debía seguir pendiente: %+v", attempt, row)
		}
		if row.Error != "el servidor de correo no responde  ?" {
			t.Errorf("intento %d: el error guardado es %q", attempt, row.Error)
		}
		if !row.hasContent() {
			t.Fatalf("intento %d: mientras no se envíe, el correo se conserva completo", attempt)
		}
		want := retryDelays[attempt-1]
		if row.DueIn < want-30*time.Second || row.DueIn > want+30*time.Second {
			t.Errorf("intento %d: el siguiente intento quedó en %v y debía ser en %v", attempt, row.DueIn, want)
		}

		// Antes de que toque, el worker no lo intenta.
		if sent, failed, err := worker.ProcessDue(context.Background()); err != nil || sent+failed != 0 {
			t.Fatalf("intento %d: el correo no debía tomarse antes de tiempo (error: %v)", attempt, err)
		}
		makeDue(t, database)
	}

	if _, failed, err := worker.ProcessDue(context.Background()); err != nil || failed != 1 {
		t.Fatalf("el último intento debía fallar (error: %v)", err)
	}
	row := readOutbox(t, database)
	if row.Status != "failed" || row.Attempts != len(retryDelays)+1 {
		t.Errorf("agotados los reintentos, el correo debía quedar como fallido: %+v", row)
	}
	if !row.hasContent() {
		t.Error("un correo fallido y todavía vigente conserva su contenido cifrado, para reintentarlo desde el panel")
	}
	makeDue(t, database)
	if sent, failed, err := worker.ProcessDue(context.Background()); err != nil || sent+failed != 0 {
		t.Errorf("un correo fallido no se reintenta solo (error: %v)", err)
	}

	// Si el servidor de correo vuelve antes de agotar los reintentos, el correo sale.
	enqueueTest(t, database, PasswordReset(testRecipient, "https://konto.example.test/restablecer#token=abc", 30*time.Minute))
	if _, failed, err := worker.ProcessDue(context.Background()); err != nil || failed != 1 {
		t.Fatalf("el primer intento del segundo correo debía fallar (error: %v)", err)
	}
	sender.mutex.Lock()
	sender.failWith = nil
	sender.mutex.Unlock()
	makeDue(t, database)
	if sent, _, err := worker.ProcessDue(context.Background()); err != nil || sent != 1 {
		t.Fatalf("al volver el servidor, el correo debía enviarse (error: %v)", err)
	}
	const recovered = `
		SELECT count(*)
		FROM email_outbox
		WHERE kind = 'password_reset'
		  AND status = 'sent'
		  AND attempts = 2
		  AND error = ''`
	var count int
	if err := database.Owner.Pool().QueryRow(context.Background(), recovered).Scan(&count); err != nil || count != 1 {
		t.Errorf("el correo recuperado debía quedar enviado y sin error (error: %v)", err)
	}
}

// TestWorkerFinishesCurrentMailOnShutdown comprueba qué pasa si la señal de terminar llega a
// medio envío: ese correo se termina de mandar y queda anotado como enviado (si no, saldría
// otra vez más tarde), y los que faltaban del lote vuelven a la cola sin perder un intento.
func TestWorkerFinishesCurrentMailOnShutdown(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	// La señal llega mientras se manda el primer correo.
	sender := &recordingSender{onSend: stop}
	worker := NewWorker(database.App, testQueue(t), sender, quietLogger())
	for range 3 {
		enqueueTest(t, database, sampleMessage())
	}

	sent, failed, err := worker.ProcessDue(ctx)
	if err != nil || sent != 1 || failed != 0 {
		t.Fatalf("el correo en curso debía terminarse y los demás no empezarse: %d, %d (error: %v)", sent, failed, err)
	}
	const finished = `
		SELECT count(*)
		FROM email_outbox
		WHERE status = 'sent'
		  AND attempts = 1
		  AND body_text_enc IS NULL`
	const waiting = `
		SELECT count(*)
		FROM email_outbox
		WHERE status = 'pending'
		  AND attempts = 0
		  AND next_attempt_at <= now()
		  AND body_text_enc IS NOT NULL`
	var done, back int
	pool := database.Owner.Pool()
	if err := pool.QueryRow(context.Background(), finished).Scan(&done); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(context.Background(), waiting).Scan(&back); err != nil {
		t.Fatal(err)
	}
	if done != 1 {
		t.Errorf("el correo que se estaba mandando debía quedar como enviado y sin cuerpo (hay %d)", done)
	}
	if back != 2 {
		t.Errorf("los otros dos correos debían volver a la cola, sin intento contado y disponibles (hay %d)", back)
	}

	// El siguiente worker los entrega con normalidad.
	sender.onSend = nil
	sent, failed, err = worker.ProcessDue(context.Background())
	if err != nil || sent != 2 || failed != 0 || sender.count() != 3 {
		t.Errorf("los correos devueltos debían salir en la siguiente pasada: %d, %d (error: %v)", sent, failed, err)
	}
}

// TestClaimLeasesMessages comprueba el apartado: un correo tomado por un worker no lo toma
// otro, y si el primero se cae, vuelve a estar disponible cuando vence el apartado.
func TestClaimLeasesMessages(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	worker := NewWorker(database.App, testQueue(t), &recordingSender{}, quietLogger())
	enqueueTest(t, database, sampleMessage())

	first, err := worker.claim(context.Background())
	if err != nil || len(first) != 1 || first[0].attempts != 1 {
		t.Fatalf("el primer apartado debía traer el correo: %+v (error: %v)", first, err)
	}
	second, err := worker.claim(context.Background())
	if err != nil || len(second) != 0 {
		t.Fatalf("un correo apartado no se toma otra vez: %+v (error: %v)", second, err)
	}
	if row := readOutbox(t, database); row.DueIn < leaseDuration-30*time.Second || row.DueIn > leaseDuration+30*time.Second {
		t.Errorf("el apartado debía durar %v y quedó en %v", leaseDuration, row.DueIn)
	}

	// El worker «se cayó» sin marcar el resultado: al vencer el apartado, se vuelve a tomar.
	makeDue(t, database)
	third, err := worker.claim(context.Background())
	if err != nil || len(third) != 1 || third[0].attempts != 2 {
		t.Errorf("vencido el apartado, el correo debía tomarse de nuevo: %+v (error: %v)", third, err)
	}
}

// TestTwoWorkersDoNotSendTwice comprueba que dos workers que revisan la cola a la vez no
// mandan dos veces el mismo correo.
func TestTwoWorkersDoNotSendTwice(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	sender := &recordingSender{}
	const total = 35
	for index := 0; index < total; index++ {
		message := sampleMessage()
		message.Subject = fmt.Sprintf("Correo %02d", index)
		enqueueTest(t, database, message)
	}

	var group sync.WaitGroup
	for index := 0; index < 2; index++ {
		group.Add(1)
		go func() {
			defer group.Done()
			worker := NewWorker(database.App, testQueue(t), sender, quietLogger())
			for {
				sent, _, err := worker.ProcessDue(context.Background())
				if err != nil {
					t.Errorf("no se pudo procesar la cola: %v", err)
					return
				}
				if sent == 0 {
					return
				}
			}
		}()
	}
	group.Wait()

	seen := map[string]int{}
	for _, message := range sender.sent {
		seen[message.Subject]++
	}
	if len(sender.sent) != total || len(seen) != total {
		t.Errorf("se mandaron %d correos (%d distintos) y debían ser %d, una vez cada uno", len(sender.sent), len(seen), total)
	}
}

// TestEnqueueValidatesRecipientAndSubject comprueba que no se encola un correo sin
// destinatario válido y que el asunto se guarda en una sola línea.
func TestEnqueueValidatesRecipientAndSubject(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)

	queue := testQueue(t)

	invalid := sampleMessage()
	invalid.To = "sin-arroba"
	err := database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
		return queue.Enqueue(context.Background(), tx, invalid)
	})
	if err == nil {
		t.Error("un destinatario inválido no debía encolarse")
	}

	injected := sampleMessage()
	injected.Subject = "Asunto\r\nBcc: intruso@example.test"
	enqueueTest(t, database, injected)
	stored := readSealed(t, database)
	message, err := queue.Open(stored)
	if err != nil {
		t.Fatalf("el correo encolado debía abrir con la cola: %v", err)
	}
	if strings.ContainsAny(message.Subject, "\r\n") || !strings.Contains(message.Subject, "Asunto") {
		t.Errorf("el asunto debía guardarse en una sola línea: %q", message.Subject)
	}

	// Fuera del alcance de plataforma solo encola una petición con sesión, es decir, con el
	// alcance de un usuario que existe: ni una transacción sin alcance ni una con un usuario
	// inventado pueden escribir en la cola.
	const nobody = "11111111-1111-4111-8111-111111111111"
	for name, scope := range map[string]db.Scope{
		"sin alcance":                        {},
		"con el alcance de un usuario ajeno": db.UserScope(nobody, nobody),
	} {
		err = database.App.WithScope(context.Background(), scope, func(tx pgx.Tx) error {
			return queue.Enqueue(context.Background(), tx, sampleMessage())
		})
		if err == nil {
			t.Errorf("%s no debía poder encolarse correo", name)
		}
	}
}

// TestRunStopsWhenContextIsCancelled comprueba que el worker envía lo pendiente al arrancar
// y termina cuando se le pide (SIGINT o SIGTERM).
func TestRunStopsWhenContextIsCancelled(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	sender := &recordingSender{}
	worker := NewWorker(database.App, testQueue(t), sender, quietLogger())
	enqueueTest(t, database, sampleMessage())

	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() { finished <- worker.Run(ctx) }()

	deadline := time.Now().Add(10 * time.Second)
	for sender.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if sender.count() != 1 {
		t.Fatal("el worker debía enviar el correo pendiente al arrancar")
	}

	cancel()
	select {
	case err := <-finished:
		if err != nil {
			t.Errorf("el worker debía terminar sin error: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("el worker no terminó al cancelarse el contexto")
	}
}

// readSealed lee, con el rol dueño, el único correo de la cola de la prueba tal como está guardado.
func readSealed(t *testing.T, database *testdb.Database) Sealed {
	t.Helper()
	const query = `
		SELECT
			id,
			to_email,
			kind,
			subject_enc,
			body_html_enc,
			body_text_enc
		FROM email_outbox`
	var sealed Sealed
	err := database.Owner.Pool().QueryRow(context.Background(), query).Scan(
		&sealed.ID,
		&sealed.To,
		&sealed.Kind,
		&sealed.Subject,
		&sealed.HTML,
		&sealed.Text,
	)
	if err != nil {
		t.Fatalf("no se pudo leer la cola: %v", err)
	}
	return sealed
}

// TestQueueStoresNothingReadable comprueba que en la base no queda texto legible de un correo
// en cola: ni el asunto, ni el cuerpo, ni el enlace de acceso que lleva, ni su token. Revisa
// la fila completa como texto y también como bytes, por si algo se hubiera guardado en claro
// dentro de una columna binaria.
func TestQueueStoresNothingReadable(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	const token = "Zx9_tokenDeUnSoloUso-0123456789abcdefghijkLMN"
	const link = "https://konto.example.test/restablecer#token=" + token
	message := PasswordReset(testRecipient, link, 30*time.Minute)
	enqueueTest(t, database, message)

	// La fila completa, como la vería quien lea la base o un respaldo: las columnas binarias
	// salen en hexadecimal.
	const dump = `
		SELECT e::text
		FROM email_outbox e`
	var row string
	if err := database.Owner.Pool().QueryRow(context.Background(), dump).Scan(&row); err != nil {
		t.Fatal(err)
	}
	stored := readSealed(t, database)
	binary := bytes.Join([][]byte{stored.Subject, stored.HTML, stored.Text}, nil)

	secrets := map[string]string{
		"el token del enlace":     token,
		"el enlace":               link,
		"la ruta del enlace":      "restablecer",
		"el asunto":               message.Subject,
		"el nombre del usuario":   testRecipient.Name,
		"una frase del cuerpo":    "contraseña",
		"el cuerpo en texto":      message.Text,
		"un fragmento del HTML":   "<html",
		"la dirección del enlace": "konto.example.test",
	}
	for name, secret := range secrets {
		if secret == "" {
			t.Fatalf("la prueba no tiene con qué comparar %s", name)
		}
		if strings.Contains(row, secret) {
			t.Errorf("en la fila de la cola se lee %s", name)
		}
		if strings.Contains(row, hex.EncodeToString([]byte(secret))) {
			t.Errorf("en la fila de la cola está %s, en claro dentro de una columna binaria", name)
		}
		if bytes.Contains(binary, []byte(secret)) {
			t.Errorf("las columnas cifradas traen %s en claro", name)
		}
	}
	// Lo que sí se lee es lo que el worker y el panel necesitan: a quién va y de qué tipo es.
	if !strings.Contains(row, testRecipient.Email) || !strings.Contains(row, KindPasswordReset) || !strings.Contains(row, "pending") {
		t.Errorf("el destinatario, el tipo y el estado debían quedar en claro: %s", row)
	}

	// Cifrar dos veces lo mismo no da el mismo resultado: no se puede saber si dos correos
	// dicen lo mismo comparando sus filas.
	queue := testQueue(t)
	first, err := queue.seal(stored.ID, message)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(first.Text, stored.Text) || bytes.Equal(first.Subject, stored.Subject) {
		t.Error("dos cifrados del mismo correo no debían coincidir")
	}

	// Con la cola (la llave maestra) el correo sale idéntico a como se encoló.
	opened, err := queue.Open(stored)
	if err != nil || opened != message {
		t.Errorf("el correo descifrado no es el que se encoló: %+v (error: %v)", opened, err)
	}
}

// TestSealedMessageIsBoundToItsRow comprueba que cada campo cifrado solo abre en su fila y en
// su columna, y solo con la llave maestra con la que se cifró.
func TestSealedMessageIsBoundToItsRow(t *testing.T) {
	t.Parallel()
	queue := testQueue(t)
	message := sampleMessage()
	sealed, err := queue.seal("11111111-1111-4111-8111-111111111111", message)
	if err != nil {
		t.Fatal(err)
	}
	if opened, err := queue.Open(sealed); err != nil || opened != message {
		t.Fatalf("el correo debía abrir con su fila y su llave: %+v (error: %v)", opened, err)
	}

	altered := map[string]func(Sealed) Sealed{
		"copiado a otra fila": func(copy Sealed) Sealed {
			copy.ID = "22222222-2222-4222-8222-222222222222"
			return copy
		},
		"con el cuerpo en el lugar del asunto": func(copy Sealed) Sealed {
			copy.Subject, copy.Text = copy.Text, copy.Subject
			return copy
		},
		"con el HTML en el lugar del texto": func(copy Sealed) Sealed {
			copy.HTML, copy.Text = copy.Text, copy.HTML
			return copy
		},
		"con un byte cambiado": func(copy Sealed) Sealed {
			copy.Text = bytes.Clone(copy.Text)
			copy.Text[len(copy.Text)-1] ^= 1
			return copy
		},
		"sin cuerpo": func(copy Sealed) Sealed {
			copy.HTML = nil
			return copy
		},
	}
	for name, change := range altered {
		if _, err := queue.Open(change(sealed)); err == nil {
			t.Errorf("un correo %s no debía abrir", name)
		}
	}

	other, err := NewQueue(bytes.Repeat([]byte{6}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open(sealed); err == nil {
		t.Error("un correo no debía abrir con otra llave maestra")
	}
	if _, err := NewQueue([]byte("corta")); err == nil {
		t.Error("una llave maestra de otro tamaño debía rechazarse")
	}
}

// TestWorkerKeepsWhatItCannotOpen comprueba qué pasa si el worker arranca con una llave
// maestra que no es la de la API: no manda nada, anota el fallo y conserva el correo con sus
// reintentos, de modo que al corregir la llave el correo sale.
func TestWorkerKeepsWhatItCannotOpen(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	sender := &recordingSender{}
	enqueueTest(t, database, sampleMessage())

	wrongKey, err := NewQueue(bytes.Repeat([]byte{6}, 32))
	if err != nil {
		t.Fatal(err)
	}
	sent, failed, err := NewWorker(database.App, wrongKey, sender, quietLogger()).ProcessDue(context.Background())
	if err != nil || sent != 0 || failed != 1 || sender.count() != 0 {
		t.Fatalf("con otra llave el correo no debía salir: %d, %d (error: %v)", sent, failed, err)
	}
	row := readOutbox(t, database)
	if row.Status != "pending" || !row.hasContent() || !strings.Contains(row.Error, "descifrar") {
		t.Errorf("el correo debía seguir pendiente, completo y con el motivo anotado: %+v", row)
	}

	makeDue(t, database)
	sent, failed, err = NewWorker(database.App, testQueue(t), sender, quietLogger()).ProcessDue(context.Background())
	if err != nil || sent != 1 || failed != 0 || sender.count() != 1 || sender.sent[0] != sampleMessage() {
		t.Errorf("con la llave correcta el correo debía salir: %d, %d (error: %v)", sent, failed, err)
	}
}

// outboxStatus resume el estado de los correos de la cola por destinatario, como
// «estado/con contenido o vacío/error».
func outboxStatus(t *testing.T, database *testdb.Database) map[string]string {
	t.Helper()
	const query = `
		SELECT
			to_email,
			status,
			subject_enc IS NOT NULL,
			error
		FROM email_outbox`
	rows, err := database.Owner.Pool().Query(context.Background(), query)
	if err != nil {
		t.Fatalf("no se pudo leer la cola: %v", err)
	}
	defer rows.Close()
	states := map[string]string{}
	for rows.Next() {
		var to, status, message string
		var content bool
		if err := rows.Scan(&to, &status, &content, &message); err != nil {
			t.Fatalf("no se pudo leer la cola: %v", err)
		}
		kept := "vacío"
		if content {
			kept = "con contenido"
		}
		states[to] = status + "/" + kept + "/" + message
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("no se pudo leer la cola: %v", err)
	}
	return states
}

// TestWorkerExpiresStaleMail comprueba la vigencia de los correos (D-048): al tomar la cola,
// el worker no envía lo que venció, lo da por fallido y borra su contenido; lo vigente sale.
// Pasa cuando el servidor de correo se configura después de un tiempo.
func TestWorkerExpiresStaleMail(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	sender := &recordingSender{}
	worker := NewWorker(database.App, testQueue(t), sender, quietLogger())

	notice := func(to string, kind string) Message {
		return Message{To: to, Subject: "Aviso de prueba", HTML: "<p>Aviso</p>", Text: "Aviso", Kind: kind}
	}
	ages := map[string]string{
		// Su enlace duraba 48 horas.
		"invitacion-vieja@example.test": "49 hours",
		"invitacion-nueva@example.test": "1 hour",
		// Su enlace duraba 30 minutos.
		"restablecer@example.test": "31 minutes",
		// Un aviso sin enlace vale una semana.
		"aviso-reciente@example.test": "6 days",
		"aviso-viejo@example.test":    "8 days",
		// Fallido y vencido: se le borra el contenido, conserva su error.
		"fallido@example.test": "49 hours",
	}
	enqueueTest(t, database, notice("invitacion-vieja@example.test", KindInvitation))
	enqueueTest(t, database, notice("invitacion-nueva@example.test", KindInvitation))
	enqueueTest(t, database, notice("restablecer@example.test", KindPasswordReset))
	enqueueTest(t, database, notice("aviso-reciente@example.test", KindNewDevice))
	enqueueTest(t, database, notice("aviso-viejo@example.test", KindPasswordChanged))
	enqueueTest(t, database, notice("fallido@example.test", KindInvitation))
	for to, age := range ages {
		const update = `
			UPDATE email_outbox
			SET created_at = now() - $2::interval
			WHERE to_email = $1`
		if _, err := database.Owner.Pool().Exec(context.Background(), update, to, age); err != nil {
			t.Fatal(err)
		}
	}
	const markFailed = `
		UPDATE email_outbox
		SET
			status = 'failed',
			attempts = 8,
			error = '550 buzón lleno'
		WHERE to_email = 'fallido@example.test'`
	if _, err := database.Owner.Pool().Exec(context.Background(), markFailed); err != nil {
		t.Fatal(err)
	}

	sent, failed, err := worker.ProcessDue(context.Background())
	if err != nil || sent != 2 || failed != 0 {
		t.Fatalf("debían salir solo los dos vigentes: %d enviados, %d fallidos (error: %v)", sent, failed, err)
	}
	want := map[string]string{
		"invitacion-vieja@example.test": "failed/vacío/Venció sin enviarse.",
		"invitacion-nueva@example.test": "sent/vacío/",
		"restablecer@example.test":      "failed/vacío/Venció sin enviarse.",
		"aviso-reciente@example.test":   "sent/vacío/",
		"aviso-viejo@example.test":      "failed/vacío/Venció sin enviarse.",
		"fallido@example.test":          "failed/vacío/550 buzón lleno",
	}
	got := outboxStatus(t, database)
	for to, state := range want {
		if got[to] != state {
			t.Errorf("%s quedó %q y se esperaba %q", to, got[to], state)
		}
	}
}

// TestValidityByKind comprueba la vigencia de cada tipo de correo y que la expresión SQL dé
// la misma que Validity.
func TestValidityByKind(t *testing.T) {
	t.Parallel()
	cases := map[string]time.Duration{
		KindInvitation:       48 * time.Hour,
		KindPasswordReset:    30 * time.Minute,
		KindNewDevice:        7 * 24 * time.Hour,
		KindAccountLocked:    7 * 24 * time.Hour,
		KindPaymentDue:       48 * time.Hour,
		"tipo-de-otra-etapa": 7 * 24 * time.Hour,
	}
	for kind, want := range cases {
		if got := Validity(kind); got != want {
			t.Errorf("%s: vigencia %v, se esperaba %v", kind, got, want)
		}
	}
	database := testdb.New(t)
	enqueueTest(t, database, sampleMessage())
	query := `
		SELECT extract(epoch FROM ` + ExpiresAtSQL + ` - created_at)::bigint
		FROM email_outbox`
	var seconds int64
	if err := database.Owner.Pool().QueryRow(context.Background(), query).Scan(&seconds); err != nil {
		t.Fatal(err)
	}
	if time.Duration(seconds)*time.Second != Validity(KindInvitation) {
		t.Errorf("la expresión SQL da %d segundos para una invitación", seconds)
	}
}

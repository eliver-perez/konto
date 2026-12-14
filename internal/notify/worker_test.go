package notify

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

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

// enqueueTest encola un correo de prueba con el rol de la aplicación, como lo hace la API.
func enqueueTest(t *testing.T, database *testdb.Database, message Message) {
	t.Helper()
	err := database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
		return Enqueue(context.Background(), tx, message)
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
	HTML     string
	Text     string
	Sent     bool
	// DueIn es cuánto falta para el siguiente intento (negativo si ya le toca).
	DueIn time.Duration
}

// readOutbox lee el único correo de la cola de la prueba.
func readOutbox(t *testing.T, database *testdb.Database) outboxRow {
	t.Helper()
	const query = `
		SELECT
			status,
			attempts,
			error,
			body_html,
			body_text,
			sent_at IS NOT NULL,
			extract(epoch FROM next_attempt_at - now())::float8
		FROM email_outbox`
	var row outboxRow
	var seconds float64
	err := database.Owner.Pool().QueryRow(context.Background(), query).Scan(
		&row.Status,
		&row.Attempts,
		&row.Error,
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

// TestWorkerSendsAndClearsBody comprueba la entrega: el correo se manda una vez, queda como
// enviado y su cuerpo (que trae un enlace de un solo uso) se borra de la base.
func TestWorkerSendsAndClearsBody(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	sender := &recordingSender{}
	worker := NewWorker(database.App, sender, quietLogger())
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
	if row.HTML != "" || row.Text != "" {
		t.Error("al enviarse, el cuerpo del correo debía borrarse de la base")
	}

	// Una segunda pasada no vuelve a mandar nada.
	sent, failed, err = worker.ProcessDue(context.Background())
	if err != nil || sent != 0 || failed != 0 || sender.count() != 1 {
		t.Errorf("un correo enviado no se manda otra vez: %d, %d (error: %v)", sent, failed, err)
	}
}

// TestWorkerRetriesAndGivesUp comprueba los reintentos: cada fallo anota el error y programa
// el siguiente intento con más espera; al acabarse, el correo queda como fallido y sin cuerpo.
func TestWorkerRetriesAndGivesUp(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	sender := &recordingSender{failWith: errors.New("el servidor de correo no responde \x00 \xff")}
	worker := NewWorker(database.App, sender, quietLogger())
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
		if row.HTML == "" || row.Text == "" {
			t.Fatalf("intento %d: mientras no se envíe, el cuerpo se conserva", attempt)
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
	if row.HTML != "" || row.Text != "" {
		t.Error("un correo que ya no va a salir no debe conservar su cuerpo: puede traer un enlace de acceso")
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
	worker := NewWorker(database.App, sender, quietLogger())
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
		  AND body_text = ''`
	const waiting = `
		SELECT count(*)
		FROM email_outbox
		WHERE status = 'pending'
		  AND attempts = 0
		  AND next_attempt_at <= now()
		  AND body_text <> ''`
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
	worker := NewWorker(database.App, &recordingSender{}, quietLogger())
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
			worker := NewWorker(database.App, sender, quietLogger())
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

	invalid := sampleMessage()
	invalid.To = "sin-arroba"
	err := database.App.InPlatform(context.Background(), func(tx pgx.Tx) error {
		return Enqueue(context.Background(), tx, invalid)
	})
	if err == nil {
		t.Error("un destinatario inválido no debía encolarse")
	}

	injected := sampleMessage()
	injected.Subject = "Asunto\r\nBcc: intruso@example.test"
	enqueueTest(t, database, injected)
	const query = `
		SELECT subject
		FROM email_outbox`
	var subject string
	if err := database.Owner.Pool().QueryRow(context.Background(), query).Scan(&subject); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(subject, "\r\n") {
		t.Errorf("el asunto debía guardarse en una sola línea: %q", subject)
	}

	// La cola solo se alcanza con alcance de plataforma: un cliente no la ve ni escribe en ella.
	const anyClient = "11111111-1111-1111-1111-111111111111"
	err = database.App.InClient(context.Background(), anyClient, func(tx pgx.Tx) error {
		return Enqueue(context.Background(), tx, sampleMessage())
	})
	if err == nil {
		t.Error("con alcance de cliente no debía poder encolarse correo")
	}
}

// TestRunStopsWhenContextIsCancelled comprueba que el worker envía lo pendiente al arrancar
// y termina cuando se le pide (SIGINT o SIGTERM).
func TestRunStopsWhenContextIsCancelled(t *testing.T) {
	t.Parallel()
	database := testdb.New(t)
	sender := &recordingSender{}
	worker := NewWorker(database.App, sender, quietLogger())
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

package e2e

import (
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/notify/notifytest"
)

// Titulares de los dos clientes de la prueba del correo.
const (
	mailOwnerAEmail    = "beto@ejemplo.test"
	mailOwnerAPassword = "farol-tibio-cometa-58"
	mailOwnerBEmail    = "celia@ejemplo.test"
	mailOwnerBPassword = "ancla-verde-violin-73"
)

// mailOutbox es la cola de correo como la devuelve el panel.
type mailOutbox struct {
	Delivery string `json:"delivery"`
	Counts   struct {
		Pending int `json:"pending"`
		Sent    int `json:"sent"`
		Failed  int `json:"failed"`
	} `json:"counts"`
	Items []struct {
		ToEmail  string `json:"to_email"`
		Kind     string `json:"kind"`
		Status   string `json:"status"`
		Attempts int    `json:"attempts"`
		Error    string `json:"error"`
	} `json:"items"`
}

// mailSystemStatus es la parte del estado del sistema que revisa la prueba del correo.
type mailSystemStatus struct {
	Version string `json:"version"`
	Env     string `json:"env"`
	Schema  struct {
		Version  int `json:"version"`
		Expected int `json:"expected"`
	} `json:"schema"`
	Mail struct {
		Delivery string `json:"delivery"`
		Server   string `json:"server"`
		Pending  int    `json:"pending"`
	} `json:"mail"`
	Backup struct {
		Found   bool   `json:"found"`
		Problem string `json:"problem"`
	} `json:"backup"`
}

// TestMailWithoutServerAcceptance recorre el primer despliegue sin servidor de correo (pasos
// 3 a 7 y 15 del prompt de la etapa 4): las invitaciones esperan en la cola sin gastar
// intentos, el panel enseña la cola sin descifrar nada y el estado del sistema, «Reenviar
// invitación» muestra el enlace una vez y anula el anterior, y al reiniciar el worker con un
// servidor SMTP (el de prueba, en la propia máquina) el correo pendiente sale.
func TestMailWithoutServerAcceptance(t *testing.T) {
	deployed := newDeployment(t)
	baseURL := deployed.baseURL
	// Sin KONTO_MAIL_DIR ni KONTO_SMTP_*: como el primer despliegue en el VPS.
	konto := deployed.konto.with("KONTO_MAIL_DIR=")

	step(t, "instalación sin servidor de correo: la API y el worker arrancan igual")
	konto.run(t, "migrate")
	created := konto.run(t, "admin", "create-superadmin", "--email", superadminEmail, "--name", superadminName)
	stopAPI := konto.start(t, "api")
	stopWorker := konto.start(t, "worker")
	waitForHealth(t, baseURL)
	root, _ := acceptInvitation(t, baseURL, created, superadminPassword)
	activateTwoFactor(t, root, superadminPassword)

	step(t, "el aviso de dos pasos y las invitaciones de dos titulares quedan pendientes, sin intentos")
	for _, client := range []struct{ name, owner, email string }{
		{"Familia Beto", "Beto Ruiz", mailOwnerAEmail},
		{"Familia Celia", "Celia Mora", mailOwnerBEmail},
	} {
		root.post("/api/v1/admin/clients", map[string]string{
			"name":        client.name,
			"owner_name":  client.owner,
			"owner_email": client.email,
		}).expect(http.StatusCreated)
	}
	// El worker sin servidor no toca la cola: después de un rato siguen igual.
	time.Sleep(3 * time.Second)
	pending := root.get("/api/v1/admin/outbox?status=pending").expect(http.StatusOK)
	if raw := pending.text(); strings.Contains(raw, "subject") || strings.Contains(raw, "body") {
		t.Fatalf("la cola del panel no debe traer asunto ni cuerpo: %s", raw)
	}
	var outbox mailOutbox
	pending.decode(&outbox)
	// Tres: el aviso de que el superadministrador activó los dos pasos y las dos invitaciones.
	if outbox.Delivery != "none" || outbox.Counts.Pending != 3 || len(outbox.Items) != 3 {
		t.Fatalf("debían quedar tres correos pendientes, sin servidor de correo: %+v", outbox)
	}
	invitations := 0
	for _, item := range outbox.Items {
		if item.Status != "pending" || item.Attempts != 0 {
			t.Fatalf("un correo pendiente sin servidor no debe gastar intentos: %+v", item)
		}
		if item.Kind == "invitation" {
			invitations++
		}
	}
	if invitations != 2 {
		t.Fatalf("debían quedar pendientes las dos invitaciones: %+v", outbox.Items)
	}

	step(t, "el estado del sistema dice que no hay servidor de correo y cuántos esperan")
	var status mailSystemStatus
	root.get("/api/v1/admin/system").expect(http.StatusOK).decode(&status)
	if status.Mail.Delivery != "none" || status.Mail.Pending != 3 {
		t.Fatalf("el estado del sistema debía decir que no hay correo y hay 3 pendientes: %+v", status.Mail)
	}
	if status.Schema.Version == 0 || status.Schema.Version != status.Schema.Expected {
		t.Fatalf("la base debe estar en la migración que espera el binario: %+v", status.Schema)
	}
	if status.Backup.Found || status.Backup.Problem == "" {
		t.Fatalf("sin respaldos el estado debe decirlo: %+v", status.Backup)
	}

	step(t, "«Reenviar invitación» muestra el enlace una vez y anula la invitación pendiente")
	ownerA := findUser(t, root, mailOwnerAEmail)
	var resent struct {
		InvitationLink string `json:"invitation_link"`
	}
	root.post("/api/v1/admin/users/"+ownerA+"/resend-invitation", nil).expect(http.StatusOK).decode(&resent)
	if !strings.HasPrefix(resent.InvitationLink, baseURL+"/invitacion#token=") {
		t.Fatalf("sin servidor de correo, reenviar debe devolver el enlace: %q", resent.InvitationLink)
	}
	root.get("/api/v1/admin/outbox?status=failed").expect(http.StatusOK).decode(&outbox)
	if outbox.Counts.Pending != 2 || outbox.Counts.Failed != 1 || outbox.Items[0].ToEmail != mailOwnerAEmail ||
		!strings.Contains(outbox.Items[0].Error, "otro enlace") {
		t.Fatalf("la invitación anterior debía quedar anulada y la otra pendiente: %+v", outbox)
	}
	if !auditActions(t, root)["user.invitation_link_shown"] {
		t.Fatalf("mostrar el enlace debe quedar en la bitácora")
	}
	acceptInvitation(t, baseURL, resent.InvitationLink, mailOwnerAPassword)

	step(t, "con un servidor SMTP y el worker reiniciado, los pendientes salen")
	smtp := notifytest.StartSMTP(t)
	withSMTP := konto.with(
		"KONTO_SMTP_HOST=127.0.0.1",
		"KONTO_SMTP_PORT="+strconv.Itoa(smtp.Port()),
		"KONTO_SMTP_FROM=Konto <avisos@ejemplo.test>",
	)
	stopWorker()
	withSMTP.start(t, "worker")
	deliveries := smtp.WaitFor(2, 30*time.Second)
	recipients := map[string]string{}
	for _, delivery := range deliveries {
		if len(delivery.To) == 1 {
			recipients[delivery.To[0]] = delivery.Data
		}
	}
	if len(deliveries) != 2 || recipients[superadminEmail] == "" || recipients[mailOwnerBEmail] == "" {
		t.Fatalf("debían salir el aviso de dos pasos y la invitación de %s, y nada más: %+v", mailOwnerBEmail, deliveries)
	}
	acceptInvitation(t, baseURL, mailText(t, recipients[mailOwnerBEmail]), mailOwnerBPassword)
	root.get("/api/v1/admin/outbox?status=sent").expect(http.StatusOK).decode(&outbox)
	if outbox.Counts.Pending != 0 || outbox.Counts.Sent != 2 {
		t.Fatalf("los dos correos debían quedar enviados: %+v", outbox)
	}

	step(t, "la API reiniciada con SMTP lo dice en el estado del sistema")
	stopAPI()
	withSMTP.start(t, "api")
	waitForHealth(t, baseURL)
	root.get("/api/v1/admin/system").expect(http.StatusOK).decode(&status)
	if status.Mail.Delivery != "smtp" || status.Mail.Server != "127.0.0.1:"+strconv.Itoa(smtp.Port()) {
		t.Fatalf("el estado del sistema debía mostrar el servidor SMTP: %+v", status.Mail)
	}

	step(t, "konto admin send-test-email manda el correo de prueba directo")
	output := withSMTP.run(t, "admin", "send-test-email", "--to", "prueba@ejemplo.test")
	if !strings.Contains(output, "Correo de prueba enviado a prueba@ejemplo.test") {
		t.Fatalf("send-test-email debía confirmar el envío: %q", output)
	}
	if deliveries = smtp.WaitFor(3, 30*time.Second); len(deliveries) != 3 || deliveries[2].To[0] != "prueba@ejemplo.test" {
		t.Fatalf("el correo de prueba no llegó al servidor SMTP: %+v", deliveries)
	}
}

// findUser busca en el panel el identificador del usuario con ese correo.
func findUser(t *testing.T, admin *browser, email string) string {
	t.Helper()
	var users struct {
		Items []userRow `json:"items"`
	}
	admin.get("/api/v1/admin/users").expect(http.StatusOK).decode(&users)
	for _, user := range users.Items {
		if user.Email == email {
			return user.ID
		}
	}
	t.Fatalf("el panel no lista al usuario %s", email)
	return ""
}

// mailText devuelve la versión de texto de un correo tal como llegó al servidor SMTP: lee
// el mensaje MIME y decodifica la parte text/plain (quoted-printable).
func mailText(t *testing.T, data string) string {
	t.Helper()
	message, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		t.Fatalf("el correo no es un mensaje válido: %v", err)
	}
	mediaType, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(mediaType, "multipart/") {
		t.Fatalf("el correo debía ser multipart: %q (%v)", message.Header.Get("Content-Type"), err)
	}
	parts := multipart.NewReader(message.Body, params["boundary"])
	for {
		part, err := parts.NextPart()
		if err != nil {
			t.Fatalf("el correo no trae versión de texto: %v", err)
		}
		if strings.HasPrefix(part.Header.Get("Content-Type"), "text/plain") {
			body, err := io.ReadAll(part)
			if err != nil {
				t.Fatalf("no se pudo leer la versión de texto del correo: %v", err)
			}
			return string(body)
		}
	}
}

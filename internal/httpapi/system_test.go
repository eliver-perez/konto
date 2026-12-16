package httpapi_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/db"
)

// outboxItemView es un correo de la cola como lo devuelve el panel.
type outboxItemView struct {
	ID        string `json:"id"`
	To        string `json:"to_email"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	Attempts  int    `json:"attempts"`
	Error     string `json:"error"`
	ExpiresAt string `json:"expires_at"`
	Retryable bool   `json:"retryable"`
}

// outboxView es la cola de correo del panel.
type outboxView struct {
	Status   string `json:"status"`
	Delivery string `json:"delivery"`
	Counts   struct {
		Pending int `json:"pending"`
		Sent    int `json:"sent"`
		Failed  int `json:"failed"`
	} `json:"counts"`
	Items []outboxItemView `json:"items"`
}

// outbox pide la cola en un estado y devuelve también el cuerpo crudo de la respuesta.
func (b *browser) outbox(status string) (outboxView, string) {
	b.f.t.Helper()
	answer := b.get("/api/v1/admin/outbox?status=" + status).expect(http.StatusOK)
	var view outboxView
	answer.decode(&view)
	return view, string(answer.body)
}

// itemFor busca en la cola el correo de un destinatario.
func (view outboxView) itemFor(to string) (outboxItemView, bool) {
	for _, item := range view.Items {
		if item.To == to {
			return item, true
		}
	}
	return outboxItemView{}, false
}

// TestAdminOutbox comprueba la cola de correo del panel (paso 6 del prompt de la etapa 4,
// D-051): muestra pendientes, enviados y fallidos sin el asunto ni los cuerpos; «Reintentar»
// solo vale para un fallido vigente, queda en la bitácora y lo devuelve a pendientes.
func TestAdminOutbox(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	admin, _ := f.adminBrowser()
	f.createClient(admin, "Familia Robles", "rosa@example.test")
	f.createClient(admin, "Familia Soto", "saul@example.test")

	pending, raw := admin.outbox("pending")
	rosa, found := pending.itemFor("rosa@example.test")
	if !found || rosa.Kind != "invitation" || rosa.Status != "pending" || rosa.Retryable || pending.Delivery != "smtp" {
		t.Fatalf("la invitación de Rosa debía estar pendiente: %+v", pending)
	}
	if pending.Counts.Pending < 2 {
		t.Errorf("debían contarse los pendientes: %+v", pending.Counts)
	}
	for _, secret := range []string{"subject", "body", "invitación", "invitacion#token", "Definir mi contraseña"} {
		if strings.Contains(raw, secret) {
			t.Errorf("la cola no debía mostrar nada del contenido de los correos (%q): %s", secret, raw)
		}
	}

	// Un fallido vigente (como lo deja el worker al agotar los reintentos) se puede reintentar.
	f.exec(`
		UPDATE email_outbox
		SET
			status = 'failed',
			attempts = 8,
			error = '550 buzón lleno'
		WHERE to_email IN ('rosa@example.test', 'saul@example.test')`)
	f.exec(`
		UPDATE email_outbox
		SET created_at = now() - interval '3 days'
		WHERE to_email = 'saul@example.test'`)
	failed, _ := admin.outbox("failed")
	rosa, _ = failed.itemFor("rosa@example.test")
	saul, _ := failed.itemFor("saul@example.test")
	if !rosa.Retryable || rosa.Error != "550 buzón lleno" || saul.Retryable {
		t.Fatalf("solo la invitación vigente debía poder reintentarse: %+v", failed.Items)
	}

	var retried outboxItemView
	admin.post("/api/v1/admin/outbox/"+rosa.ID+"/retry", nil).expect(http.StatusOK).decode(&retried)
	if retried.Status != "pending" || retried.Attempts != 0 || retried.Error != "" {
		t.Errorf("el correo reintentado debía volver a pendientes, sin intentos ni error: %+v", retried)
	}
	if f.count(`SELECT count(*) FROM audit_log WHERE action = 'mail.retried' AND entity_id = $1`, rosa.ID) != 1 {
		t.Error("el reintento debía quedar en la bitácora")
	}
	admin.post("/api/v1/admin/outbox/"+rosa.ID+"/retry", nil).expectError(http.StatusConflict, "conflict")
	admin.post("/api/v1/admin/outbox/"+saul.ID+"/retry", nil).expectError(http.StatusConflict, "conflict")
	admin.post("/api/v1/admin/outbox/3f0c5e0e-0000-4000-8000-000000000001/retry", nil).expectError(http.StatusNotFound, "not_found")
	admin.post("/api/v1/admin/outbox/no-es-uuid/retry", nil).expectError(http.StatusNotFound, "not_found")
	admin.get("/api/v1/admin/outbox?status=raro").expectError(http.StatusBadRequest, "validation_failed")

	// Los enviados recientes.
	f.exec(`
		UPDATE email_outbox
		SET
			status = 'sent',
			sent_at = now(),
			subject_enc = NULL,
			body_html_enc = NULL,
			body_text_enc = NULL
		WHERE id = $1`, rosa.ID)
	sent, _ := admin.outbox("sent")
	if _, found := sent.itemFor("rosa@example.test"); !found || sent.Counts.Sent != 1 {
		t.Errorf("la invitación enviada debía aparecer en los enviados: %+v", sent)
	}
}

// statusView es el estado del sistema como lo devuelve el panel.
type statusView struct {
	Version string `json:"version"`
	Env     string `json:"env"`
	Schema  struct {
		Version  int    `json:"version"`
		Name     string `json:"name"`
		Expected int    `json:"expected"`
	} `json:"schema"`
	Mail struct {
		Delivery string `json:"delivery"`
		Server   string `json:"server"`
		Pending  int    `json:"pending"`
	} `json:"mail"`
	Tools []struct {
		Name  string `json:"name"`
		Found bool   `json:"found"`
	} `json:"tools"`
	Disk struct {
		Path       string `json:"path"`
		FreeBytes  uint64 `json:"free_bytes"`
		TotalBytes uint64 `json:"total_bytes"`
	} `json:"disk"`
	Backup struct {
		Found     bool   `json:"found"`
		Dump      string `json:"dump"`
		Encrypted bool   `json:"encrypted"`
		Stale     bool   `json:"stale"`
		Problem   string `json:"problem"`
	} `json:"backup"`
}

// TestSystemStatus comprueba el estado del sistema del panel (paso 7 del prompt de la etapa 4,
// D-051): versión, esquema al día, entorno, correo, herramientas, disco y la marca del último
// respaldo correcto, que escribe el script de respaldo.
func TestSystemStatus(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	f := newFixtureWith(t, settings{dataDir: dataDir})
	admin, _ := f.adminBrowser()
	f.createClient(admin, "Familia Robles", "rosa@example.test")

	read := func() statusView {
		var status statusView
		admin.get("/api/v1/admin/system").expect(http.StatusOK).decode(&status)
		return status
	}
	status := read()
	latest, err := db.LatestVersion()
	if err != nil {
		t.Fatal(err)
	}
	if status.Version == "" || status.Env != "test" || status.Schema.Version != latest || status.Schema.Expected != latest || status.Schema.Name == "" {
		t.Errorf("la versión, el entorno y el esquema no son los esperados: %+v", status)
	}
	if status.Mail.Delivery != "smtp" || status.Mail.Server != "smtp.example.test:587" || status.Mail.Pending < 1 {
		t.Errorf("el correo no es el esperado: %+v", status.Mail)
	}
	if len(status.Tools) != 3 || status.Tools[0].Name != "pdftotext" || status.Tools[1].Name != "pdftoppm" || status.Tools[2].Name != "tesseract" {
		t.Errorf("debían reportarse las tres herramientas: %+v", status.Tools)
	}
	if status.Disk.Path != dataDir || status.Disk.TotalBytes == 0 || status.Disk.FreeBytes > status.Disk.TotalBytes {
		t.Errorf("el espacio en disco no es el esperado: %+v", status.Disk)
	}
	if status.Backup.Found || status.Backup.Problem == "" {
		t.Errorf("sin marca de respaldo debía decir que no hay ninguno: %+v", status.Backup)
	}

	// La marca del script de respaldo: reciente, y luego de hace más de un día.
	writeMarker := func(finished time.Time) {
		marker := `{"finished_at":"` + finished.UTC().Format(time.RFC3339) +
			`","dump":"/srv/konto/test/backups/konto_test-20261214.dump.age","dump_bytes":2048,"encryption":"age"}`
		if err := os.WriteFile(filepath.Join(dataDir, "backup-status.json"), []byte(marker), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeMarker(f.clock.Now().Add(-time.Hour))
	status = read()
	if !status.Backup.Found || status.Backup.Stale || status.Backup.Dump != "konto_test-20261214.dump.age" ||
		!status.Backup.Encrypted {
		t.Errorf("con una marca reciente debía reportarse el respaldo: %+v", status.Backup)
	}
	writeMarker(f.clock.Now().Add(-30 * time.Hour))
	if status = read(); !status.Backup.Found || !status.Backup.Stale {
		t.Errorf("un respaldo de hace 30 horas debía marcarse como atrasado: %+v", status.Backup)
	}
}

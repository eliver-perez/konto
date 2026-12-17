package httpapi_test

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/alerts"
	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/notify"
	"github.com/eliver-perez/konto/internal/notify/notifytest"
	"github.com/eliver-perez/konto/internal/spaces"
)

// notificationPrefView es la configuración de un aviso como la devuelve la API.
type notificationPrefView struct {
	SpaceID    string `json:"space_id"`
	SpaceName  string `json:"space_name"`
	Kind       string `json:"kind"`
	Available  bool   `json:"available"`
	Enabled    bool   `json:"enabled"`
	DaysBefore []int  `json:"days_before"`
}

// paymentAlertJob arma la revisión de avisos de pago como en el worker, con el reloj de la
// prueba y la misma cola de correo que los servicios.
func (f *fixture) paymentAlertJob() *alerts.Job {
	f.t.Helper()
	ledgerService := ledger.NewService(spaces.NewService(f.database.App, f.clock.Now), f.clock.Now)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return alerts.NewJob(f.database.App, ledgerService, f.mail, f.publicURL, logger)
}

// runAlerts corre una revisión de avisos y devuelve cuántos encoló. Falla si hubo errores.
func runAlerts(t *testing.T, f *fixture, job *alerts.Job) int {
	t.Helper()
	sent, failed, err := job.RunOnce(f.ctx)
	if err != nil || failed != 0 {
		t.Fatalf("la revisión de avisos falló: %v (%d con error)", err, failed)
	}
	return sent
}

// sentThresholds cuenta los umbrales anotados como avisados a un usuario.
func (f *fixture) sentThresholds(userID string) int {
	f.t.Helper()
	const query = `
		SELECT count(*)
		FROM card_due_alerts_sent
		WHERE user_id = $1`
	return f.count(query, userID)
}

// TestPaymentDueAlerts comprueba los avisos de límite de pago (sección 13.2, D-060): la
// configuración por espacio en «Mis avisos», un aviso por umbral aunque la revisión se repita,
// uno solo cuando dos umbrales quedan atrás a la vez, nada para quien lo desactivó ni para un
// periodo pagado, y el correo con la tarjeta, la fecha, el monto y el enlace.
func TestPaymentDueAlerts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.newCardScenario()
	s.rosa.setMember(s.casa, s.carlaID, "editor")
	charge := func(cardID string, date string, cents int64) {
		s.rosa.capture(s.ledgerScenario, map[string]any{"type": "expense", "account_id": cardID, "amount_cents": cents, "date": date})
	}
	// Platino debe $1,000 del periodo de noviembre (corte el 5 de diciembre, límite el 25). Azul,
	// con el mismo ciclo, ya está pagada.
	charge(s.platinum.ID, "2026-11-20", 100000)
	var blue ledgerAccountView
	s.rosa.post(s.base+"/accounts", map[string]any{
		"kind":             "credit_card",
		"name":             "Azul",
		"opening_date":     "2026-10-01",
		"statement_day":    5,
		"payment_due_rule": "days_after_statement",
		"payment_due_days": 20,
	}).expect(http.StatusCreated).decode(&blue)
	charge(blue.ID, "2026-11-20", 50000)
	s.rosa.post(s.base+"/cards/"+blue.ID+"/credits", map[string]any{"date": "2026-12-10", "amount_cents": 50000}).expect(http.StatusCreated)

	// «Mis avisos»: por omisión, activo con 5 y 1 días; solo para Titulares y Editores.
	var prefs struct {
		Items []notificationPrefView `json:"items"`
	}
	// Cada espacio trae los cuatro tipos de aviso, en orden: pago, topes, recurrentes y resumen.
	s.luis.get("/api/v1/account/notifications").expect(http.StatusOK).decode(&prefs)
	if len(prefs.Items) != 8 || prefs.Items[0].SpaceName != "Casa" || prefs.Items[0].Kind != "payment_due" ||
		!prefs.Items[0].Available || !prefs.Items[0].Enabled ||
		len(prefs.Items[0].DaysBefore) != 2 || prefs.Items[0].DaysBefore[0] != 5 || prefs.Items[4].Available {
		t.Fatalf("los avisos de Luis no son los esperados: %+v", prefs.Items)
	}
	// Luis es Editor en Casa: los avisos de topes y recurrentes son de Titulares, y el resumen
	// semanal es opcional (apagado por omisión).
	for index, want := range []notificationPrefView{
		{Kind: "budget", Available: false, Enabled: false},
		{Kind: "recurring", Available: false, Enabled: false},
		{Kind: "weekly_summary", Available: true, Enabled: false},
	} {
		got := prefs.Items[index+1]
		if got.Kind != want.Kind || got.Available != want.Available || got.Enabled != want.Enabled || len(got.DaysBefore) != 0 {
			t.Errorf("el aviso %s de Luis en Casa no es el esperado: %+v", want.Kind, got)
		}
	}
	var rosaPrefs struct {
		Items []notificationPrefView `json:"items"`
	}
	s.rosa.get("/api/v1/account/notifications").expect(http.StatusOK).decode(&rosaPrefs)
	for _, pref := range rosaPrefs.Items {
		if !pref.Available || !pref.Enabled {
			t.Errorf("para la Titular todos los avisos aplican y están activos: %+v", pref)
		}
	}
	settings := "/api/v1/account/notifications/" + s.casa.ID + "/payment_due"
	var saved notificationPrefView
	s.luis.put(settings, map[string]any{"enabled": true, "days_before": []int{1, 3, 3}}).expect(http.StatusOK).decode(&saved)
	if !saved.Enabled || len(saved.DaysBefore) != 2 || saved.DaysBefore[0] != 3 || saved.DaysBefore[1] != 1 {
		t.Errorf("los días debían quedar sin repetir y de mayor a menor: %+v", saved)
	}
	s.luis.put(settings, map[string]any{"enabled": true, "days_before": []int{3}}).expect(http.StatusOK)
	s.carla.put(settings, map[string]any{"enabled": false, "days_before": []int{5, 1}}).expect(http.StatusOK)
	for _, days := range [][]int{{}, {0}, {16}, {1, 2, 3, 4}} {
		failure := s.luis.put(settings, map[string]any{"enabled": true, "days_before": days}).expectError(http.StatusBadRequest, "validation_failed")
		if failure.Fields["days_before"] == "" {
			t.Errorf("%v debía rechazarse: %+v", days, failure.Fields)
		}
	}
	s.luis.put("/api/v1/account/notifications/"+s.negocio.ID+"/payment_due", map[string]any{"enabled": true, "days_before": []int{5}}).
		expectError(http.StatusForbidden, "forbidden")
	var weekly notificationPrefView
	s.luis.put("/api/v1/account/notifications/"+s.casa.ID+"/weekly_summary", map[string]any{"enabled": true, "days_before": []int{5}}).
		expect(http.StatusOK).decode(&weekly)
	if !weekly.Enabled || len(weekly.DaysBefore) != 0 {
		t.Errorf("el resumen semanal no lleva días de anticipación: %+v", weekly)
	}
	s.luis.put("/api/v1/account/notifications/"+s.casa.ID+"/budget", map[string]any{"enabled": true}).
		expectError(http.StatusForbidden, "forbidden")
	s.luis.put("/api/v1/account/notifications/"+s.casa.ID+"/monthly_report", map[string]any{"enabled": true}).
		expectError(http.StatusNotFound, "not_found")

	// El 14 de diciembre faltan 11 días: no toca ningún aviso.
	job := f.paymentAlertJob()
	if sent := runAlerts(t, f, job); sent != 0 {
		t.Fatalf("con 11 días de anticipación no debía salir ningún aviso: %d", sent)
	}

	// El 24 de diciembre falta un día. Rosa (5 y 1) tiene los dos umbrales atrás: un solo aviso.
	// Luis (3) recibe el suyo. Carla lo desactivó. Azul está pagada. Repetir no manda nada.
	f.clock.Advance(10 * 24 * time.Hour)
	if sent := runAlerts(t, f, job); sent != 2 {
		t.Fatalf("debían salir dos avisos (Rosa y Luis): %d", sent)
	}
	if sent := runAlerts(t, f, job); sent != 0 {
		t.Fatalf("la segunda revisión no debía repetir avisos: %d", sent)
	}
	for email, want := range map[string]int{"rosa@example.test": 1, "luis@example.test": 1, "carla@example.test": 0} {
		if got := f.mailCount(notify.KindPaymentDue, email); got != want {
			t.Errorf("%s debía tener %d avisos de pago y tiene %d", email, want, got)
		}
	}
	if f.sentThresholds(s.rosaID) != 2 || f.sentThresholds(s.luisID) != 1 {
		t.Errorf("los umbrales anotados no son los esperados: Rosa %d, Luis %d", f.sentThresholds(s.rosaID), f.sentThresholds(s.luisID))
	}

	// El correo: tarjeta, fecha, monto estimado (no hay estado de cuenta capturado) y enlace.
	text := notifytest.LastText(f.ctx, t, f.database.Owner.Pool(), f.mail, notify.KindPaymentDue, "rosa@example.test")
	for _, want := range []string{
		"tarjeta «Platino» del espacio «Casa» es mañana, el 25 dic 2026.",
		"$1,000.00 MXN",
		"Pago para no generar intereses (estimado)",
		"Confírmalos con tu estado de cuenta",
		f.publicURL + "/tarjetas/" + s.platinum.ID + "?espacio=" + s.casa.ID,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("el aviso debía decir %q:\n%s", want, text)
		}
	}

	// El día del límite no hay umbral nuevo; pasado el límite, el periodo ya no está pendiente.
	f.clock.Advance(24 * time.Hour)
	if sent := runAlerts(t, f, job); sent != 0 {
		t.Errorf("el día del límite no debía salir otro aviso: %d", sent)
	}
	f.clock.Advance(24 * time.Hour)
	if sent := runAlerts(t, f, job); sent != 0 {
		t.Errorf("pasado el límite no debía salir ningún aviso: %d", sent)
	}
}

// TestNotificationPrefsOfArchivedSpace comprueba que el aviso de un espacio archivado ya no se
// cambia, como pasa con el último espacio recordado (D-085): «Mis avisos» ya no lo muestra y el
// worker no avisa de él. Solo la titular del cliente conserva su rol en un espacio archivado.
func TestNotificationPrefsOfArchivedSpace(t *testing.T) {
	f := newFixture(t)
	s := f.newCardScenario()
	s.rosa.post("/api/v1/client/spaces/"+s.negocio.ID+"/archive", nil).expect(http.StatusOK)
	s.rosa.put("/api/v1/account/notifications/"+s.negocio.ID+"/budget", map[string]any{"enabled": false}).
		expectError(http.StatusConflict, "space_archived")
	var prefs struct {
		Items []notificationPrefView `json:"items"`
	}
	s.rosa.get("/api/v1/account/notifications").expect(http.StatusOK).decode(&prefs)
	for _, pref := range prefs.Items {
		if pref.SpaceName == "Negocio" {
			t.Errorf("«Mis avisos» no debía mostrar el espacio archivado: %+v", pref)
		}
	}
	s.rosa.put("/api/v1/account/notifications/"+s.casa.ID+"/budget", map[string]any{"enabled": false}).expect(http.StatusOK)
}

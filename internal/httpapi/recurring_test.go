package httpapi_test

import (
	"io"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/alerts"
	"github.com/eliver-perez/konto/internal/ledger"
	"github.com/eliver-perez/konto/internal/merchant"
	"github.com/eliver-perez/konto/internal/spaces"
	"github.com/eliver-perez/konto/internal/synth"
)

// recurringView es una serie recurrente como la devuelve la API.
type recurringView struct {
	ID                 string  `json:"id"`
	Name               string  `json:"name"`
	MerchantKey        string  `json:"merchant_key"`
	AccountID          *string `json:"account_id"`
	Currency           string  `json:"currency"`
	Frequency          string  `json:"frequency"`
	TypicalAmountCents int64   `json:"typical_amount_cents"`
	LastAmountCents    *int64  `json:"last_amount_cents"`
	FirstDate          *string `json:"first_date"`
	LastDate           *string `json:"last_date"`
	NextExpectedDate   *string `json:"next_expected_date"`
	ChargeCount        int     `json:"charge_count"`
	Status             string  `json:"status"`
	Source             string  `json:"source"`
	CategoryID         *string `json:"category_id"`
	CategoryName       string  `json:"category_name"`
	MonthlyCents       int64   `json:"monthly_cents"`
	Overdue            bool    `json:"overdue"`
	Lapsed             bool    `json:"lapsed"`
	PriceUp            bool    `json:"price_up"`
}

// recurringDetailView es una serie con sus cargos.
type recurringDetailView struct {
	recurringView
	Charges []struct {
		TransactionID string `json:"transaction_id"`
		Date          string `json:"date"`
		AmountCents   int64  `json:"amount_cents"`
	} `json:"charges"`
}

// detectionView es el resultado de una pasada de la detección.
type detectionView struct {
	Created  int `json:"created"`
	Reopened int `json:"reopened"`
	Updated  int `json:"updated"`
}

// historyScenario es el escenario de movimientos con una historia sintética de 13 meses en dos
// cuentas que abren antes de ella.
type historyScenario struct {
	cardScenario
	oldDebit, oldCard ledgerAccountView
}

// newHistoryScenario arma el escenario de tarjetas, abre una cuenta de nómina y una tarjeta en
// noviembre de 2025 y siembra en ellas, con el rol dueño, la historia sintética de 13 meses que
// termina hoy (14 de diciembre de 2026) con extra compras de relleno por mes.
func (f *fixture) newHistoryScenario(extra int) historyScenario {
	f.t.Helper()
	return f.newLongHistoryScenario(13, extra)
}

// newLongHistoryScenario es newHistoryScenario con una historia de months meses: las cuentas
// abren el día 1 del mes anterior al primero de la historia. La usa la prueba de rendimiento.
func (f *fixture) newLongHistoryScenario(months, extra int) historyScenario {
	f.t.Helper()
	now := f.clock.Now()
	opening := time.Date(now.Year(), now.Month()-time.Month(months), 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	s := historyScenario{cardScenario: f.newCardScenario()}
	s.rosa.post(s.base+"/accounts", map[string]any{
		"kind":                  "debit",
		"name":                  "Nómina vieja",
		"opening_balance_cents": 5000000,
		"opening_date":          opening,
	}).expect(http.StatusCreated).decode(&s.oldDebit)
	s.rosa.post(s.base+"/accounts", map[string]any{
		"kind":             "credit_card",
		"name":             "Clásica",
		"opening_date":     opening,
		"statement_day":    20,
		"payment_due_rule": "fixed_day",
		"payment_due_day":  10,
		"plastics":         []map[string]any{{"person_id": s.rosaPerson}},
	}).expect(http.StatusCreated).decode(&s.oldCard)
	entries := synth.History(synth.HistoryOptions{End: now, Months: months, Extra: extra, Seed: 8})
	tx, err := f.database.Owner.Pool().Begin(f.ctx)
	if err != nil {
		f.t.Fatalf("no se pudo abrir la transacción de la historia: %v", err)
	}
	defer tx.Rollback(f.ctx)
	target := synth.SeedTarget{
		ClientID: f.clientOf(s.casa.ID),
		SpaceID:  s.casa.ID,
		Accounts: map[string]string{"debit": s.oldDebit.ID, "card": s.oldCard.ID},
	}
	if _, err := synth.SeedHistory(f.ctx, tx, target, entries); err != nil {
		f.t.Fatalf("no se pudo sembrar la historia: %v", err)
	}
	if err := tx.Commit(f.ctx); err != nil {
		f.t.Fatalf("no se pudo guardar la historia: %v", err)
	}
	return s
}

// clientOf lee con el rol dueño el cliente de un espacio.
func (f *fixture) clientOf(spaceID string) string {
	f.t.Helper()
	var client string
	if err := f.database.Owner.Pool().QueryRow(f.ctx, `SELECT client_id::text FROM spaces WHERE id = $1`, spaceID).Scan(&client); err != nil {
		f.t.Fatalf("no se pudo leer el cliente del espacio: %v", err)
	}
	return client
}

// recurring devuelve las series del espacio por clave de comercio (las manuales, por nombre).
func (b *browser) recurring(s ledgerScenario) map[string]recurringView {
	b.f.t.Helper()
	var page struct {
		Items []recurringView `json:"items"`
	}
	b.get(s.base + "/recurring").expect(http.StatusOK).decode(&page)
	series := map[string]recurringView{}
	for _, item := range page.Items {
		key := item.MerchantKey
		if key == "" {
			key = item.Name
		}
		series[key] = item
	}
	return series
}

// detect corre la detección del espacio.
func (b *browser) detect(s ledgerScenario) detectionView {
	b.f.t.Helper()
	var result detectionView
	b.post(s.base+"/recurring/detect", nil).expect(http.StatusOK).decode(&result)
	return result
}

// TestRecurringDetection comprueba la detección de la sección 12.2 con un año de datos
// sintéticos: salen las suscripciones mensuales, la anual y los gastos fijos; no salen las
// compras irregulares, la luz que varía ni el día a día. Después, confirmar, ignorar, terminar,
// volver a sugerir la que vuelve a cobrar, el alta manual y quién puede hacer qué.
func TestRecurringDetection(t *testing.T) {
	f := newFixture(t)
	s := f.newHistoryScenario(0)

	// Solo el Titular la corre; cualquiera ve el resultado.
	s.luis.post(s.base+"/recurring/detect", nil).expectError(http.StatusForbidden, "forbidden")
	result := s.rosa.detect(s.ledgerScenario)
	if result.Created != 7 {
		t.Errorf("debían sugerirse 7 series y se sugirieron %d", result.Created)
	}
	series := s.carla.recurring(s.ledgerScenario)
	want := []string{
		merchant.Key(synth.MerchantNetflix),
		merchant.Key(synth.MerchantSpotify),
		merchant.Key(synth.MerchantDisney),
		merchant.Key(synth.MerchantPrime),
		merchant.Key(synth.MerchantRent),
		merchant.Key(synth.MerchantGym),
		merchant.Key(synth.MerchantTelecom),
	}
	got := []string{}
	for key := range series {
		got = append(got, key)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("series detectadas:\n got %v\nwant %v", got, want)
	}

	netflix := series[merchant.Key(synth.MerchantNetflix)]
	if netflix.Status != "suggested" || netflix.Source != "detected" || netflix.Frequency != "monthly" ||
		netflix.TypicalAmountCents != 21900 || netflix.ChargeCount != 13 ||
		textValue(netflix.NextExpectedDate) != "2027-01-12" || netflix.CategoryName != "Suscripciones" ||
		netflix.Overdue || netflix.PriceUp {
		t.Errorf("Netflix no quedó como se esperaba: %+v", netflix)
	}
	prime := series[merchant.Key(synth.MerchantPrime)]
	if prime.Frequency != "yearly" || prime.ChargeCount != 2 || textValue(prime.NextExpectedDate) != "2027-12-05" || prime.MonthlyCents != 7492 {
		t.Errorf("la anual no quedó como se esperaba: %+v", prime)
	}
	disney := series[merchant.Key(synth.MerchantDisney)]
	if textValue(disney.FirstDate) != "2026-10-06" || disney.ChargeCount != 3 {
		t.Errorf("la suscripción nueva debía empezar en octubre: %+v", disney)
	}

	// El detalle lista los cargos, del más reciente al más antiguo.
	var detail recurringDetailView
	s.carla.get(s.base + "/recurring/" + netflix.ID).expect(http.StatusOK).decode(&detail)
	if len(detail.Charges) != 13 || detail.Charges[0].Date != "2026-12-12" {
		t.Errorf("el detalle debía traer los 13 cargos de Netflix: %+v", detail.Charges)
	}

	// Otra pasada no cambia nada.
	if again := s.rosa.detect(s.ledgerScenario); again != (detectionView{}) {
		t.Errorf("una segunda pasada no debía cambiar nada: %+v", again)
	}

	// Confirmar: solo el Titular, y con nombre.
	confirm := s.base + "/recurring/" + netflix.ID + "/confirm"
	subscriptions := s.category(t, "Suscripciones")
	s.luis.post(confirm, map[string]any{"name": "Netflix"}).expectError(http.StatusForbidden, "forbidden")
	failure := s.rosa.post(confirm, map[string]any{"name": " "}).expectError(http.StatusBadRequest, "validation_failed")
	if failure.Fields["name"] == "" {
		t.Errorf("confirmar sin nombre debía fallar en name: %+v", failure.Fields)
	}
	var confirmed recurringView
	s.rosa.post(confirm, map[string]any{"name": "Netflix", "category_id": subscriptions}).expect(http.StatusOK).decode(&confirmed)
	if confirmed.Status != "confirmed" || confirmed.Name != "Netflix" {
		t.Errorf("Netflix debía quedar confirmada: %+v", confirmed)
	}
	s.rosa.post(confirm, map[string]any{"name": "Netflix"}).expectError(http.StatusConflict, "conflict")

	// Ignorar el gimnasio: ya no se vuelve a sugerir.
	gym := series[merchant.Key(synth.MerchantGym)]
	s.rosa.post(s.base+"/recurring/"+gym.ID+"/ignore", nil).expect(http.StatusOK)
	// Terminar Spotify.
	spotify := series[merchant.Key(synth.MerchantSpotify)]
	s.rosa.post(s.base+"/recurring/"+spotify.ID+"/end", nil).expect(http.StatusOK)

	// Alta manual de la colegiatura, con su validación.
	education := s.category(t, "Educación")
	bad := s.rosa.post(s.base+"/recurring", map[string]any{"name": "Colegiatura", "frequency": "daily", "amount_cents": 0}).
		expectError(http.StatusBadRequest, "validation_failed")
	for _, field := range []string{"frequency", "amount_cents", "next_expected_date"} {
		if bad.Fields[field] == "" {
			t.Errorf("el alta manual inválida debía fallar en %s: %+v", field, bad.Fields)
		}
	}
	// La fecha del siguiente cargo va de un año atrás a dos adelante: con una muy vieja, la
	// detección daría miles de vueltas para adelantarla (D-085).
	for _, date := range []string{"2020-01-01", "2030-01-01"} {
		far := s.rosa.post(s.base+"/recurring", map[string]any{
			"name":               "Colegiatura",
			"frequency":          "weekly",
			"amount_cents":       450000,
			"next_expected_date": date,
		}).expectError(http.StatusBadRequest, "validation_failed")
		if far.Fields["next_expected_date"] == "" {
			t.Errorf("la fecha %s debía rechazarse: %+v", date, far.Fields)
		}
	}
	s.luis.post(s.base+"/recurring", map[string]any{"name": "Colegiatura"}).expectError(http.StatusForbidden, "forbidden")
	var tuition recurringView
	s.rosa.post(s.base+"/recurring", map[string]any{
		"name":               "Colegiatura",
		"frequency":          "monthly",
		"amount_cents":       450000,
		"next_expected_date": "2026-12-10",
		"category_id":        education,
	}).expect(http.StatusCreated).decode(&tuition)
	if tuition.Status != "confirmed" || tuition.Source != "manual" || tuition.Currency != "MXN" || tuition.MonthlyCents != 450000 {
		t.Errorf("la colegiatura debía nacer confirmada: %+v", tuition)
	}
	var changed recurringView
	s.rosa.put(s.base+"/recurring/"+tuition.ID, map[string]any{
		"name":               "Colegiatura",
		"frequency":          "monthly",
		"amount_cents":       480000,
		"next_expected_date": "2026-12-10",
		"category_id":        education,
	}).expect(http.StatusOK).decode(&changed)
	if changed.TypicalAmountCents != 480000 {
		t.Errorf("el cambio de la colegiatura no se guardó: %+v", changed)
	}
	s.rosa.post(s.base+"/recurring/"+tuition.ID+"/ignore", nil).expectError(http.StatusConflict, "conflict")

	// Nadie de otro cliente las ve.
	s.saul.get(s.base+"/recurring").expectError(http.StatusNotFound, "not_found")

	// Pasan 37 días (20 de enero): Spotify vuelve a cobrar y queda otra vez sugerida; el
	// gimnasio sigue ignorado; la colegiatura espera el siguiente pago; Netflix no llegó y queda
	// atrasada.
	f.clock.Advance(37 * 24 * time.Hour)
	s.rosa.mustLogin("rosa@example.test", testPassword)
	s.rosa.capture(s.ledgerScenario, map[string]any{
		"type":         "expense",
		"account_id":   s.oldCard.ID,
		"amount_cents": 12900,
		"date":         "2027-01-03",
		"description":  synth.MerchantSpotify,
		"category_id":  subscriptions,
	})
	result = s.rosa.detect(s.ledgerScenario)
	if result.Reopened != 1 || result.Created != 0 {
		t.Errorf("Spotify debía volver a sugerirse y nada más nacer: %+v", result)
	}
	series = s.rosa.recurring(s.ledgerScenario)
	if got := series[merchant.Key(synth.MerchantSpotify)]; got.Status != "suggested" || textValue(got.LastDate) != "2027-01-03" {
		t.Errorf("Spotify debía volver como sugerida con su cargo nuevo: %+v", got)
	}
	if got := series[merchant.Key(synth.MerchantGym)]; got.Status != "ignored" {
		t.Errorf("el gimnasio debía seguir ignorado: %+v", got)
	}
	if got := series["Colegiatura"]; textValue(got.NextExpectedDate) != "2027-02-10" {
		t.Errorf("hoy es 20 de enero: la colegiatura debía esperar el 10 de febrero: %+v", got)
	}
	if got := series[merchant.Key(synth.MerchantNetflix)]; !got.Overdue {
		t.Errorf("Netflix no cobró en enero y debía quedar atrasada: %+v", got)
	}

	// Volver a abrir lo ignorado lo regresa a sugerencia.
	var restored recurringView
	s.rosa.post(s.base+"/recurring/"+gym.ID+"/restore", nil).expect(http.StatusOK).decode(&restored)
	if restored.Status != "suggested" {
		t.Errorf("el gimnasio debía volver a sugerencia: %+v", restored)
	}

	for action, count := range map[string]int{
		"recurring.confirmed": 1,
		"recurring.ignored":   1,
		"recurring.ended":     1,
		"recurring.created":   1,
		"recurring.updated":   1,
		"recurring.restored":  1,
	} {
		if got := f.auditCount(action); got != count {
			t.Errorf("la bitácora debía tener %d de %s y tiene %d", count, action, got)
		}
	}
}

// analysisJob arma el análisis programado del worker sobre la base de la prueba, con su reloj.
func (f *fixture) analysisJob() *alerts.AnalysisJob {
	f.t.Helper()
	ledgerService := ledger.NewService(spaces.NewService(f.database.App, f.clock.Now), f.clock.Now)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return alerts.NewAnalysisJob(f.database.App, ledgerService, f.mail, f.publicURL, logger)
}

// TestDailyDetection comprueba la pasada diaria del worker: corre una vez al día en cada espacio
// en uso, con el alcance de un Titular, y sugiere las mismas series que la pantalla.
func TestDailyDetection(t *testing.T) {
	f := newFixture(t)
	s := f.newHistoryScenario(0)
	job := f.analysisJob()

	result, err := job.RunDaily(f.ctx)
	if err != nil || result.Failed != 0 {
		t.Fatalf("la pasada diaria falló: %v (%+v)", err, result)
	}
	if result.Suggested != 7 || result.Detected < 3 {
		t.Errorf("la pasada debía sugerir 7 series en «Casa» y revisar todos los espacios: %+v", result)
	}
	if got := len(s.rosa.recurring(s.ledgerScenario)); got != 7 {
		t.Errorf("debían quedar 7 series sugeridas: %d", got)
	}
	again, err := job.RunDaily(f.ctx)
	if err != nil || again.Detected != 0 {
		t.Errorf("el mismo día no debía volver a correr: %+v, %v", again, err)
	}
	f.clock.Advance(24 * time.Hour)
	if next, err := job.RunDaily(f.ctx); err != nil || next.Detected != result.Detected || next.Suggested != 0 {
		t.Errorf("al día siguiente debía correr otra vez sin sugerir nada nuevo: %+v, %v", next, err)
	}
}

// textValue devuelve el texto de un puntero, o vacío si es nulo.
func textValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// fixedView es la vista «Gastos fijos» como la devuelve la API.
type fixedView struct {
	Month     string          `json:"month"`
	Currency  string          `json:"currency"`
	Series    []recurringView `json:"series"`
	Suggested []recurringView `json:"suggested"`
	Closed    []recurringView `json:"closed"`
	Plans     []struct {
		PlanID       string `json:"plan_id"`
		Description  string `json:"description"`
		MonthlyCents int64  `json:"monthly_cents"`
	} `json:"plans"`
	SeriesMonthlyCents       int64  `json:"series_monthly_cents"`
	InstallmentsMonthlyCents int64  `json:"installments_monthly_cents"`
	MonthlyTotalCents        int64  `json:"monthly_total_cents"`
	ExpectedIncomeCents      *int64 `json:"expected_income_cents"`
	SharePercent             *int   `json:"share_percent"`
	Unconverted              int    `json:"unconverted"`
}

// TestFixedExpenses comprueba la vista «Gastos fijos» (sección 12.2): los confirmados y los MSI
// vigentes, el total mensual comprometido y su peso frente al ingreso esperado; las sugerencias
// van aparte y no suman.
func TestFixedExpenses(t *testing.T) {
	f := newFixture(t)
	s := f.newHistoryScenario(0)
	s.rosa.detect(s.ledgerScenario)
	series := s.rosa.recurring(s.ledgerScenario)
	netflix := series[merchant.Key(synth.MerchantNetflix)]
	s.rosa.post(s.base+"/recurring/"+netflix.ID+"/confirm", map[string]any{"name": "Netflix"}).expect(http.StatusOK)
	s.rosa.post(s.base+"/recurring", map[string]any{
		"name":               "Colegiatura",
		"frequency":          "monthly",
		"amount_cents":       450000,
		"next_expected_date": "2027-01-10",
	}).expect(http.StatusCreated)
	s.rosa.post(s.base+"/cards/"+s.platinum.ID+"/installment-plans", map[string]any{
		"date":        "2026-12-08",
		"description": "Pantalla",
		"total_cents": 1200000,
		"months":      12,
		"category_id": s.category(t, "Hogar y muebles"),
	}).expect(http.StatusCreated)

	// Sin fuentes de ingreso con importe, no hay peso.
	var view fixedView
	s.carla.get(s.base + "/fixed-expenses").expect(http.StatusOK).decode(&view)
	if view.Month != "2026-12" || view.Currency != "MXN" || len(view.Series) != 2 || len(view.Suggested) != 6 ||
		len(view.Plans) != 1 || view.Plans[0].MonthlyCents != 100000 {
		t.Fatalf("la vista de gastos fijos no quedó como se esperaba: %+v", view)
	}
	if view.SeriesMonthlyCents != 471900 || view.InstallmentsMonthlyCents != 100000 || view.MonthlyTotalCents != 571900 {
		t.Errorf("los totales no cuadran: %+v", view)
	}
	if view.ExpectedIncomeCents != nil || view.SharePercent != nil {
		t.Errorf("sin ingreso esperado no debía haber peso: %+v", view)
	}

	// Con la nómina quincenal de $25,000 se esperan $50,000 en el mes: los fijos son el 11 %.
	s.rosa.post(s.base+"/income-sources", map[string]any{
		"name":                  "Nómina",
		"frequency":             "biweekly",
		"expected_amount_cents": 2500000,
	}).expect(http.StatusCreated)
	s.carla.get(s.base + "/fixed-expenses").expect(http.StatusOK).decode(&view)
	if view.ExpectedIncomeCents == nil || *view.ExpectedIncomeCents != 5000000 || view.SharePercent == nil || *view.SharePercent != 11 {
		t.Errorf("el peso frente al ingreso esperado debía ser 11 %%: %+v", view)
	}
	s.saul.get(s.base+"/fixed-expenses").expectError(http.StatusNotFound, "not_found")
}

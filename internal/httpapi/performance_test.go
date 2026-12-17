package httpapi_test

import (
	"net/http"
	"testing"
	"time"
)

// performanceLimit es lo más que puede tardar una consulta del análisis con el volumen de la
// prueba (paso 17 de la etapa 8: menos de 500 ms en la Mac).
const performanceLimit = 500 * time.Millisecond

// performanceTries es cuántas veces se pide cada consulta: cuenta la más rápida, para medir la
// consulta y no el arranque en frío ni otra prueba que corra al mismo tiempo.
const performanceTries = 3

// TestAnalysisPerformance siembra unos 15,000 movimientos sintéticos en tres años (36 meses con
// 400 compras de relleno cada uno) y mide el tablero con y sin filtros, las fugas, el gasto
// hormiga, los topes, los gastos fijos y la lista de movimientos a través de la API, con la
// sesión y el JSON incluidos. Cada una debe responder en menos de 500 ms (D-084). La detección
// de recurrentes corre en el worker y solo se anota su tiempo.
func TestAnalysisPerformance(t *testing.T) {
	if testing.Short() {
		t.Skip("la prueba de rendimiento siembra 15,000 movimientos; se omite con -short")
	}
	f := newFixture(t)
	start := time.Now()
	s := f.newLongHistoryScenario(36, 400)
	t.Logf("siembra: %v", time.Since(start).Round(time.Millisecond))

	var movements int
	err := f.database.Owner.Pool().QueryRow(f.ctx, `
		SELECT count(*)
		FROM transactions
		WHERE space_id = $1`, s.casa.ID).Scan(&movements)
	if err != nil {
		t.Fatalf("no se pudieron contar los movimientos: %v", err)
	}
	if movements < 14000 || movements > 17000 {
		t.Fatalf("se esperaban unos 15,000 movimientos y hay %d", movements)
	}
	t.Logf("movimientos: %d", movements)

	start = time.Now()
	detection := s.rosa.detect(s.ledgerScenario)
	t.Logf("detección de recurrentes: %v (%+v)", time.Since(start).Round(time.Millisecond), detection)
	s.rosa.post(s.base+"/budgets", map[string]any{
		"category_id":         s.category(t, "Supermercado"),
		"monthly_limit_cents": 500000,
	}).expect(http.StatusCreated)

	queries := []struct{ name, path string }{
		{"tablero del mes", "/dashboard"},
		{"tablero de otro mes", "/dashboard?month=2025-06"},
		{"tablero de un año", "/dashboard?from=2025-12-15&to=2026-12-14"},
		{"tablero de una persona", "/dashboard?person_id=" + s.rosaPerson},
		{"tablero de una cuenta", "/dashboard?account_id=" + s.oldCard.ID},
		{"tablero de negocio", "/dashboard?scope=business"},
		{"fugas", "/leaks"},
		{"gasto hormiga", "/ant-expenses"},
		{"topes", "/budgets"},
		{"gastos fijos", "/fixed-expenses"},
		{"recurrentes", "/recurring"},
		{"movimientos", "/transactions"},
	}
	for _, query := range queries {
		best := time.Duration(1<<63 - 1)
		for range performanceTries {
			start := time.Now()
			s.rosa.get(s.base + query.path).expect(http.StatusOK)
			best = min(best, time.Since(start))
		}
		t.Logf("%-24s %v", query.name, best.Round(time.Millisecond))
		if best > performanceLimit {
			t.Errorf("%s tardó %v (límite %v)", query.name, best.Round(time.Millisecond), performanceLimit)
		}
	}
}

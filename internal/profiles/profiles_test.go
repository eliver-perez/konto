package profiles

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/eliver-perez/konto/internal/extract"
)

// TestStarterRulesCompile comprueba que el borrador de un perfil nuevo se puede probar desde el
// primer momento: compila sin problemas.
func TestStarterRulesCompile(t *testing.T) {
	t.Parallel()
	if found := problemsOf([]byte(starterRules), false); len(found) != 0 {
		t.Fatalf("el borrador inicial debía compilar: %+v", found)
	}
}

// TestPrettyKeepsFieldOrder comprueba que las reglas se devuelven en el orden de los campos de
// statements.Rules (la base las guarda en otro), con sangría y sin escapar los grupos; y que unas
// reglas que no tienen esa forma solo reciben sangría.
func TestPrettyKeepsFieldOrder(t *testing.T) {
	t.Parallel()
	stored := `{"movements": {"line": "(?P<date>\\d+) (?P<description>.+) (?P<amount>\\d+)"}, "detect": ["X"]}`
	got := string(pretty([]byte(stored)))
	if strings.Index(got, `"detect"`) > strings.Index(got, `"movements"`) {
		t.Errorf("detect debía ir antes que movements: %s", got)
	}
	if !strings.Contains(got, "(?P<date>") || !strings.Contains(got, "\n  ") {
		t.Errorf("las reglas debían tener sangría y conservar los grupos: %s", got)
	}
	odd := string(pretty([]byte(`{"otro": 1}`)))
	if odd != "{\n  \"otro\": 1\n}" {
		t.Errorf("unas reglas desconocidas solo debían recibir sangría: %q", odd)
	}
}

// TestRulesObject comprueba lo mínimo que se pide a un borrador: un objeto JSON no muy grande.
func TestRulesObject(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"", "[1]", "{", `"texto"`, "{" + strings.Repeat(" ", 70<<10) + "}"} {
		if _, problem := rulesObject(json.RawMessage(raw)); problem == "" {
			t.Errorf("%.20q debía rechazarse", raw)
		}
	}
	if rules, problem := rulesObject(json.RawMessage(` {"detect": []} `)); problem != "" || string(rules) != `{"detect": []}` {
		t.Errorf("un objeto debía aceptarse tal cual: %q %q", rules, problem)
	}
}

// TestTesterMemory comprueba la memoria del probador: cada texto es de quien lo subió, vence a la
// hora, se olvida a petición y, si hay demasiados, se olvida el más viejo.
func TestTesterMemory(t *testing.T) {
	t.Parallel()
	store := &tester{documents: map[string]testDocument{}, busy: make(chan struct{}, 1)}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	document := testDocument{userID: "ana", document: extract.Document{Method: "text"}, expiresAt: now.Add(testerTTL)}
	store.keep("t1", document, now)
	if _, ok := store.find("t1", "beto", now); ok {
		t.Error("otro usuario no debía ver el texto")
	}
	if _, ok := store.find("t1", "ana", now.Add(30*time.Minute)); !ok {
		t.Error("el texto debía seguir a la media hora")
	}
	if _, ok := store.find("t1", "ana", now.Add(testerTTL)); ok {
		t.Error("el texto debía vencer a la hora")
	}
	store.keep("t2", document, now)
	store.forget("t2", "beto")
	if _, ok := store.find("t2", "ana", now); !ok {
		t.Error("otro usuario no debía poder olvidar el texto")
	}
	store.forget("t2", "ana")
	if _, ok := store.find("t2", "ana", now); ok {
		t.Error("el texto olvidado debía borrarse")
	}
	for index := 0; index <= testerMaxDocuments; index++ {
		item := document
		item.expiresAt = now.Add(testerTTL + time.Duration(index)*time.Second)
		store.keep(string(rune('a'+index)), item, now)
	}
	if len(store.documents) != testerMaxDocuments {
		t.Errorf("debían quedar %d textos, hay %d", testerMaxDocuments, len(store.documents))
	}
	if _, ok := store.documents["a"]; ok {
		t.Error("el más viejo debía olvidarse")
	}
}

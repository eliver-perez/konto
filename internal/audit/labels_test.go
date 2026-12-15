package audit_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/audit"
)

// TestEveryActionHasALabel comprueba que cada acción de la bitácora (las constantes Action* de
// audit.go) tiene su nombre para el usuario en el frontend (web/src/lib/labels.ts), y que los
// filtros de la bitácora de un espacio ofrecen todas sus entidades y acciones. Así una acción
// nueva no aparece en pantalla con su código.
func TestEveryActionHasALabel(t *testing.T) {
	t.Parallel()
	labels, err := os.ReadFile("../../web/src/lib/labels.ts")
	if err != nil {
		t.Fatalf("no se pudo leer labels.ts: %v", err)
	}
	text := string(labels)

	file, err := parser.ParseFile(token.NewFileSet(), "audit.go", nil, 0)
	if err != nil {
		t.Fatalf("no se pudo leer audit.go: %v", err)
	}
	actions := 0
	for _, declaration := range file.Decls {
		group, ok := declaration.(*ast.GenDecl)
		if !ok || group.Tok != token.CONST {
			continue
		}
		for _, spec := range group.Specs {
			value := spec.(*ast.ValueSpec)
			for index, name := range value.Names {
				if !strings.HasPrefix(name.Name, "Action") || index >= len(value.Values) {
					continue
				}
				literal, ok := value.Values[index].(*ast.BasicLit)
				if !ok {
					continue
				}
				action, err := strconv.Unquote(literal.Value)
				if err != nil {
					t.Fatalf("%s no es un texto: %v", name.Name, err)
				}
				actions++
				if !strings.Contains(text, strconv.Quote(action)+": ") {
					t.Errorf("la acción %s (%s) no tiene etiqueta en labels.ts", action, name.Name)
				}
			}
		}
	}
	if actions < 40 {
		t.Fatalf("se esperaban todas las acciones de audit.go y se encontraron %d", actions)
	}

	for _, action := range audit.SpaceActions {
		if !strings.Contains(text, "  "+strconv.Quote(action)+",\n") {
			t.Errorf("la acción %s falta en SPACE_AUDIT_ACTIONS", action)
		}
	}
	for _, entity := range audit.SpaceEntities {
		if !strings.Contains(text, "{ value: "+strconv.Quote(entity)+", label: ") {
			t.Errorf("la entidad %s falta en SPACE_AUDIT_ENTITIES", entity)
		}
	}
}

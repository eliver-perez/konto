package audit_test

import (
	"reflect"
	"testing"

	"github.com/eliver-perez/konto/internal/audit"
)

// TestChanges comprueba que Changes deja solo los campos que cambiaron (sección 14: «cada
// registro guarda antes y después de los campos que cambiaron»), y nada si no cambió ninguno.
func TestChanges(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		before     map[string]any
		after      map[string]any
		wantBefore map[string]any
		wantAfter  map[string]any
	}{
		{
			name:   "nada cambió",
			before: map[string]any{"name": "Casa", "timezone": "America/Monterrey"},
			after:  map[string]any{"name": "Casa", "timezone": "America/Monterrey"},
		},
		{
			name:       "cambió un campo de dos",
			before:     map[string]any{"name": "Casa", "timezone": "America/Monterrey"},
			after:      map[string]any{"name": "Hogar", "timezone": "America/Monterrey"},
			wantBefore: map[string]any{"name": "Casa"},
			wantAfter:  map[string]any{"name": "Hogar"},
		},
		{
			name:       "cambiaron todos",
			before:     map[string]any{"name": "Beto", "color": "blue"},
			after:      map[string]any{"name": "Beto Robles", "color": "teal"},
			wantBefore: map[string]any{"name": "Beto", "color": "blue"},
			wantAfter:  map[string]any{"name": "Beto Robles", "color": "teal"},
		},
		{
			name:       "de vacío a un valor",
			before:     map[string]any{"user_id": nil, "name": "Gil"},
			after:      map[string]any{"user_id": "7d2f6c0e-1b1c-4f6e-9a55-0c2a3c1f9e10", "name": "Gil"},
			wantBefore: map[string]any{"user_id": nil},
			wantAfter:  map[string]any{"user_id": "7d2f6c0e-1b1c-4f6e-9a55-0c2a3c1f9e10"},
		},
		{
			name:       "de un valor a vacío",
			before:     map[string]any{"user_id": "7d2f6c0e-1b1c-4f6e-9a55-0c2a3c1f9e10"},
			after:      map[string]any{"user_id": nil},
			wantBefore: map[string]any{"user_id": "7d2f6c0e-1b1c-4f6e-9a55-0c2a3c1f9e10"},
			wantAfter:  map[string]any{"user_id": nil},
		},
		{
			name:       "un campo que solo está antes",
			before:     map[string]any{"name": "Casa", "note": "vieja"},
			after:      map[string]any{"name": "Casa"},
			wantBefore: map[string]any{"note": "vieja"},
			wantAfter:  map[string]any{"note": nil},
		},
		{
			name:       "un campo que solo está después",
			before:     map[string]any{"name": "Casa"},
			after:      map[string]any{"name": "Casa", "note": "nueva"},
			wantBefore: map[string]any{"note": nil},
			wantAfter:  map[string]any{"note": "nueva"},
		},
		{
			name:       "valores que no son texto",
			before:     map[string]any{"require_2fa": false, "max_extra_users": 2, "tags": []string{"a"}},
			after:      map[string]any{"require_2fa": true, "max_extra_users": 2, "tags": []string{"a"}},
			wantBefore: map[string]any{"require_2fa": false},
			wantAfter:  map[string]any{"require_2fa": true},
		},
		{
			name: "los dos vacíos",
		},
	}
	for _, item := range cases {
		gotBefore, gotAfter := audit.Changes(item.before, item.after)
		if !reflect.DeepEqual(gotBefore, item.wantBefore) || !reflect.DeepEqual(gotAfter, item.wantAfter) {
			t.Errorf("%s: se obtuvo %v → %v y se esperaba %v → %v", item.name, gotBefore, gotAfter, item.wantBefore, item.wantAfter)
		}
	}
}

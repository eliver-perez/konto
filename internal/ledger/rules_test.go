package ledger

import (
	"testing"

	"github.com/eliver-perez/konto/internal/merchant"
)

// TestMatcher comprueba las tres formas de comparar de una regla contra descripciones de banco
// sintéticas, incluido el límite a una cuenta.
func TestMatcher(t *testing.T) {
	cases := []struct {
		name        string
		matchType   string
		pattern     string
		account     string
		description string
		onAccount   string
		want        bool
	}{
		{"contiene, palabras completas", MatchContains, "oxxo", "", "OXXO GASOLINERA 1234", "a", true},
		{"contiene, sin acentos ni mayúsculas", MatchContains, "farmacia guadalajara", "", "Farmacia Guadalajara 0042", "a", true},
		{"contiene, no parte de una palabra", MatchContains, "oxxo", "", "OXXOGAS 1234", "a", false},
		{"empieza con", MatchStartsWith, "netflix", "", "NETFLIX.COM 866-579", "a", true},
		{"empieza con, no en medio", MatchStartsWith, "netflix", "", "PAGO NETFLIX", "a", false},
		{"expresión regular sin mayúsculas", MatchRegex, `uber\s*eats`, "", "UberEats MX", "a", true},
		{"limitada a otra cuenta", MatchContains, "oxxo", "b", "OXXO", "a", false},
		{"limitada a su cuenta", MatchContains, "oxxo", "a", "OXXO", "a", true},
	}
	for _, test := range cases {
		problems := newProblems()
		rule := compileMatcher(test.matchType, test.pattern, test.account, problems)
		if err := problems.err(); err != nil {
			t.Fatalf("%s: la regla debía ser válida: %v", test.name, err)
		}
		got := rule.matches(test.onAccount, test.description, merchant.Key(test.description))
		if got != test.want {
			t.Errorf("%s: se esperaba %v y fue %v", test.name, test.want, got)
		}
	}
}

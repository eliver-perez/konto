package cli

import (
	"testing"

	"github.com/eliver-perez/konto/internal/config"
)

// TestEnvironmentDifferences fija lo que cambia entre pruebas y producción dentro del propio
// binario (D-087): el nombre con el que Konto aparece en las apps autenticadoras, para que
// las cuentas de pruebas no se confundan con la real. Todo lo demás (HSTS, cookies __Host- y
// Secure, origen único, nada de .local/ ni de carpeta de correo) depende solo de que el
// entorno no sea dev y es igual en los dos.
func TestEnvironmentDifferences(t *testing.T) {
	cases := []struct {
		env         string
		issuer      string
		development bool
	}{
		{config.EnvDev, "Konto (dev)", true},
		{config.EnvTest, "Konto (test)", false},
		{config.EnvProd, "Konto", false},
	}
	for _, testCase := range cases {
		loaded := &config.Config{Env: testCase.env}
		if got := totpIssuer(loaded); got != testCase.issuer {
			t.Errorf("%s: el nombre en la app autenticadora es %q y se esperaba %q", testCase.env, got, testCase.issuer)
		}
		if loaded.IsDev() != testCase.development || loaded.SecureCookies() == testCase.development {
			t.Errorf("%s: solo dev arma el servidor sin HTTPS", testCase.env)
		}
	}
}

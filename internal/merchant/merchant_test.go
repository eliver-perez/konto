package merchant_test

import (
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/merchant"
)

// TestKey comprueba la normalización de la sección 12.1 con descripciones sintéticas del
// estilo de las de los bancos mexicanos.
func TestKey(t *testing.T) {
	cases := []struct {
		description string
		want        string
	}{
		// Los ejemplos de la especificación.
		{"NETFLIX.COM 866-579", "NETFLIX COM"},
		{"OXXO GASOLINERA 1234 MTY", "OXXO GASOLINERA MTY"},
		// Mayúsculas, acentos, tildes y espacios.
		{"  Farmacia   Guadalajara  ", "FARMACIA GUADALAJARA"},
		{"Café Ñandú", "CAFE NANDU"},
		{"PANADERÍA LA ESPIGA", "PANADERIA LA ESPIGA"},
		// Prefijos de procesadores de pago.
		{"CLIP*Tacos El Güero", "TACOS EL GUERO"},
		{"MERPAGO *FARMACIA SAN PABLO", "FARMACIA SAN PABLO"},
		{"SR*CINEPOLIS 0021", "CINEPOLIS"},
		{"PAYPAL *SPOTIFY 4029357733", "SPOTIFY"},
		{"MP*ESTACIONAMIENTO CENTRO", "ESTACIONAMIENTO CENTRO"},
		// Un prefijo sin nada después se conserva.
		{"CLIP*", "CLIP"},
		// Referencias, autorizaciones, folios y fechas.
		{"WALMART SUC 2231 AUT 554433", "WALMART SUC"},
		{"COSTCO REF:00012345 FOLIO 9981", "COSTCO"},
		{"UBER EATS 15DIC MX", "UBER EATS MX"},
		{"AMAZON MX 03ENE26 #A12B34C56", "AMAZON MX"},
		{"TELMEX 15/12/2026", "TELMEX"},
		{"CFE SUMINISTRADOR REF123456", "CFE SUMINISTRADOR"},
		// Pocos dígitos dentro de una palabra se conservan; un número suelto no, aunque sea
		// parte del nombre: no se distingue de un número de sucursal. La clave sigue siendo
		// estable, que es lo que importa para las reglas.
		{"7ELEVEN NUEVO LEON", "7ELEVEN NUEVO LEON"},
		{"7-ELEVEN 3321", "ELEVEN"},
		// Sin nada reconocible.
		{"", ""},
		{"123456 / 789", ""},
	}
	for _, test := range cases {
		if got := merchant.Key(test.description); got != test.want {
			t.Errorf("Key(%q) = %q, se esperaba %q", test.description, got, test.want)
		}
	}
}

// TestKeyIsStable comprueba que la clave de una clave es ella misma, y que dos cargos del
// mismo comercio con distinta referencia dan la misma clave.
func TestKeyIsStable(t *testing.T) {
	for _, description := range []string{"NETFLIX.COM 866-579", "CLIP*Tacos El Güero", "WALMART SUC 2231 AUT 554433"} {
		key := merchant.Key(description)
		if again := merchant.Key(key); again != key {
			t.Errorf("la clave de %q cambió al normalizarla otra vez: %q → %q", description, key, again)
		}
	}
	if merchant.Key("SPOTIFY P1A2B3C4D5 STOCKHOLM") != merchant.Key("SPOTIFY P9Z8Y7X6W5 STOCKHOLM") {
		t.Error("dos cargos del mismo comercio con distinta referencia debían dar la misma clave")
	}
}

// TestKeyLength comprueba que una descripción muy larga da una clave de largo acotado.
func TestKeyLength(t *testing.T) {
	key := merchant.Key(strings.Repeat("COMERCIO ", 40))
	if len([]rune(key)) > merchant.MaxLength || strings.HasSuffix(key, " ") {
		t.Errorf("la clave debía quedar en %d caracteres, sin espacio al final: %d", merchant.MaxLength, len([]rune(key)))
	}
}

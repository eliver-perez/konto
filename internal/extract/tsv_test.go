package extract

import "testing"

// TestParseTSV comprueba el armado de renglones con la salida TSV de Tesseract: las palabras de una
// frase van con un espacio, una columna lejana conserva su lugar, la sangría se conserva, las
// manchas se descartan y la confianza es la media de las palabras.
func TestParseTSV(t *testing.T) {
	t.Parallel()
	const output = "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"4\t1\t1\t1\t1\t0\t100\t50\t900\t30\t-1\t\n" +
		"5\t1\t1\t1\t1\t1\t100\t50\t100\t30\t90\t05-NOV\n" +
		"5\t1\t1\t1\t1\t2\t220\t50\t100\t30\t80\tPAGO\n" +
		"5\t1\t1\t1\t1\t3\t330\t50\t50\t30\t70\tLUZ\n" +
		"5\t1\t1\t1\t1\t4\t700\t50\t100\t30\t100\t850.00\n" +
		"5\t1\t1\t1\t1\t5\t820\t50\t10\t30\t20\t:\n" +
		"5\t1\t1\t1\t2\t1\t320\t90\t120\t30\t60\tCONTINUA\n"
	lines := parseTSV(output)
	if len(lines) != 2 {
		t.Fatalf("debían salir dos renglones: %+v", lines)
	}
	// El ancho de un carácter es la mediana del ancho por letra (100/6 pixeles): el importe va en
	// la columna 36 y la continuación en la 13.
	if lines[0].Text != "05-NOV PAGO LUZ                     850.00" {
		t.Errorf("primer renglón inesperado: %q", lines[0].Text)
	}
	if lines[0].Confidence != 0.85 {
		t.Errorf("la confianza debía ser la media sin la mancha (0.85): %v", lines[0].Confidence)
	}
	if lines[1].Text != "             CONTINUA" {
		t.Errorf("la continuación debía conservar su sangría: %q", lines[1].Text)
	}
	if got := textLines("  uno  \n\ndos\f\n"); len(got) != 3 || got[0].Text != "  uno" || got[1].Text != "" || got[2].Text != "dos" {
		t.Errorf("textLines inesperado: %+v", got)
	}
}

// TestTrimStrays comprueba que un signo suelto lejos del texto, al principio o al final del
// renglón, se quita aunque Tesseract le dé buena confianza (la columna de «COMPRA» sigue
// contando desde el signo: (300-100)/20 = 10), y que los signos pegados al texto se quedan.
func TestTrimStrays(t *testing.T) {
	t.Parallel()
	const output = "5\t1\t1\t1\t1\t1\t100\t50\t20\t30\t91\t-\n" +
		"5\t1\t1\t1\t1\t2\t300\t50\t120\t30\t90\tCOMPRA\n" +
		"5\t1\t1\t1\t1\t3\t440\t50\t40\t30\t90\tDE\n" +
		"5\t1\t1\t1\t1\t4\t900\t50\t10\t30\t88\t:\n" +
		"5\t1\t1\t1\t2\t1\t100\t90\t60\t30\t90\t(+)\n" +
		"5\t1\t1\t1\t2\t2\t180\t90\t120\t30\t90\tCARGOS\n"
	lines := parseTSV(output)
	if len(lines) != 2 {
		t.Fatalf("debían salir dos renglones: %+v", lines)
	}
	if lines[0].Text != "          COMPRA DE" {
		t.Errorf("los signos sueltos debían quitarse y quedar la sangría: %q", lines[0].Text)
	}
	if lines[1].Text != "(+) CARGOS" {
		t.Errorf("el (+) pegado al texto debía quedarse: %q", lines[1].Text)
	}
}

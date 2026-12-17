package statements

import "testing"

// TestParseAmount comprueba la lectura de importes, con los errores comunes del OCR.
func TestParseAmount(t *testing.T) {
	t.Parallel()
	valid := map[string]int64{
		"1,245.80": 124580, "$8,450.30": 845030, "-158.00": 15800, "+3,210.00": 321000, "96.50": 9650,
		"1.234,56": 123456, "1.245.80": 124580, "1,245,80": 124580, "$ 750.00": 75000, "0.05": 5,
		"12,500.00-": 1250000,
	}
	for text, want := range valid {
		if got, ok := parseAmount(text); !ok || got != want {
			t.Errorf("parseAmount(%q) = %d, %v; se esperaba %d", text, got, ok, want)
		}
	}
	for _, text := range []string{"", "12", "1,245", "18.4500", "8= 15", "12.5", "abc.de", "1234567890123456.00", "$.00"} {
		if got, ok := parseAmount(text); ok {
			t.Errorf("parseAmount(%q) debía fallar y dio %d", text, got)
		}
	}
}

// TestParseDate comprueba las fechas: meses en español, el cero del OCR en lugar de la O y el año
// deducido de la fecha de corte, también al cambiar de año.
func TestParseDate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		value, layout, reference, want string
		inferred                       bool
	}{
		{"05-NOV-2026", "02-Jan-2006", "", "2026-11-05", false},
		{"06-0CT-2026", "02-Jan-2006", "", "2026-10-06", false},
		{"15-dic-26", "02-Jan-06", "", "2026-12-15", false},
		{"03 ENE", "02 Jan", "2027-01-05", "2027-01-03", true},
		{"28 DIC", "02 Jan", "2027-01-05", "2026-12-28", true},
		{"09 ENE", "02 Jan", "2026-12-20", "2027-01-09", true},
		{"07/10/26", "02/01/06", "", "2026-10-07", false},
		{"5 de AGOSTO", "2 de January", "2026-08-31", "2026-08-05", true},
	}
	for _, item := range cases {
		got, inferred, ok := parseDate(item.value, []string{item.layout}, true, item.reference)
		if !ok || got != item.want || inferred != item.inferred {
			t.Errorf("parseDate(%q, %q) = %q, %v, %v; se esperaba %q, %v", item.value, item.layout, got, inferred, ok, item.want, item.inferred)
		}
	}
	for _, value := range []string{"31-FEB-2026", "10 MESES", "", "05-XYZ-2026"} {
		if got, _, ok := parseDate(value, defaultDateFormats, true, "2026-11-05"); ok {
			t.Errorf("parseDate(%q) debía fallar y dio %q", value, got)
		}
	}
	if _, _, ok := parseDate("29 FEB", []string{"02 Jan"}, true, "2026-03-01"); ok {
		t.Error("el 29 de febrero sin año no existe cerca de 2026")
	}
}

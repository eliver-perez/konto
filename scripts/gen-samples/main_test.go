package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/eliver-perez/konto/internal/profiles"
)

// TestProfileExportMatchesTheGuide comprueba que el perfil que escribe gen-samples es un archivo
// de «Exportar» que «Importar» acepta (formato y versión de formato, clase de cuenta y reglas como
// objeto JSON) y que trae los nombres que pide la guía de instalación (5.4): el perfil «Tarjeta
// Imaginaria» del banco con nombre corto «Imaginaria».
func TestProfileExportMatchesTheGuide(t *testing.T) {
	data, err := profileExport(filepath.Join("..", "..", "testdata", "profiles", sampleStatement+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var exported profiles.Export
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&exported); err != nil {
		t.Fatalf("el archivo no tiene la forma de una exportación: %v", err)
	}
	if exported.Format != profiles.ExportFormat || exported.FormatVersion != profiles.ExportFormatVersion {
		t.Errorf("formato %q versión %d; se esperaba %q versión %d",
			exported.Format, exported.FormatVersion, profiles.ExportFormat, profiles.ExportFormatVersion)
	}
	if exported.Name != "Tarjeta Imaginaria" || exported.Bank != "Imaginaria" || exported.Generic {
		t.Errorf("el perfil debía ser «Tarjeta Imaginaria» del banco «Imaginaria»: %+v", exported)
	}
	if exported.Kind != profiles.KindCreditCard {
		t.Errorf("la clase debía ser %q, es %q", profiles.KindCreditCard, exported.Kind)
	}
	rules := bytes.TrimSpace(exported.Rules)
	if len(rules) == 0 || rules[0] != '{' || !json.Valid(rules) {
		t.Errorf("las reglas debían ser un objeto JSON: %.80s", rules)
	}
}

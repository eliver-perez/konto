package cfdi

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/eliver-perez/konto/internal/synth"
)

// Pruebas de Expand: XML sueltos y ZIP, lo que se omite, lo que se rechaza y los límites de la
// subida.

// TestExpandFilesAndZIP comprueba un XML suelto, un archivo que no es XML ni ZIP y un ZIP con XML,
// el PDF de una factura (se omite), la carpeta de macOS (se ignora), un ZIP dentro (se rechaza) y un
// .xml que no es XML.
func TestExpandFilesAndZIP(t *testing.T) {
	invoice := synth.SampleCFDI("emitida-pue").XML()
	archive := synth.ZIP([]synth.ZIPEntry{
		{Name: "noviembre/recibida.xml", Data: synth.SampleCFDI("recibida-pue").XML()},
		{Name: "noviembre/recibida.pdf", Data: []byte("%PDF-1.7")},
		{Name: "__MACOSX/noviembre/._recibida.xml", Data: []byte("basura")},
		{Name: "noviembre/.DS_Store", Data: []byte("basura")},
		{Name: "otro.zip", Data: synth.ZIP(nil)},
		{Name: "falso.XML", Data: []byte("no soy XML")},
	})
	entries, err := Expand([]File{
		{Name: "factura.xml", Data: invoice},
		{Name: "foto.jpg", Data: []byte("\xFF\xD8\xFF")},
		{Name: "lote.zip", Data: archive},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, entry := range entries {
		state := "xml"
		switch {
		case entry.Skipped:
			state = "omitido"
		case entry.Problem != "":
			state = "error: " + entry.Problem
		}
		got = append(got, entry.Name+" → "+state)
	}
	want := []string{
		"factura.xml → xml",
		"foto.jpg → error: No es un XML ni un ZIP.",
		"lote.zip/noviembre/recibida.xml → xml",
		"lote.zip/noviembre/recibida.pdf → omitido",
		"lote.zip/otro.zip → error: Un ZIP dentro de otro ZIP no se abre: súbelo por separado.",
		"lote.zip/falso.XML → error: El archivo no es un XML.",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("entradas:\n%s\nse esperaba:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !bytes.Equal(entries[0].Data, invoice) {
		t.Error("el XML suelto debía llegar tal cual")
	}
}

// TestExpandLimits comprueba el máximo de XML por subida, un XML demasiado grande y un ZIP dañado.
func TestExpandLimits(t *testing.T) {
	small := []byte(`<?xml version="1.0"?><a/>`)
	files := []File{}
	for index := range MaxXMLFiles {
		files = append(files, File{Name: fmt.Sprintf("%d.xml", index), Data: small})
	}
	if _, err := Expand(files); err != nil {
		t.Errorf("%d XML debían aceptarse: %v", MaxXMLFiles, err)
	}
	zipped := []synth.ZIPEntry{{Name: "uno.xml", Data: small}}
	if _, err := Expand(append(files, File{Name: "uno-mas.zip", Data: synth.ZIP(zipped)})); !errors.Is(err, ErrTooManyFiles) {
		t.Errorf("con un XML más dentro de un ZIP debía pasar del máximo: %v", err)
	}

	huge := append([]byte("<a>"), bytes.Repeat([]byte(" "), MaxXMLBytes)...)
	entries, err := Expand([]File{
		{Name: "grande.xml", Data: huge},
		{Name: "grande.zip", Data: synth.ZIP([]synth.ZIPEntry{{Name: "grande.xml", Data: huge}})},
		{Name: "roto.zip", Data: append([]byte("PK\x03\x04"), "basura"...)},
	})
	if err != nil {
		t.Fatal(err)
	}
	for index, want := range []string{"pasa de 4 MB", "pasa de 4 MB", "dañado"} {
		if !strings.Contains(entries[index].Problem, want) {
			t.Errorf("%s: se esperaba «%s» y llegó %+v", entries[index].Name, want, entries[index].Problem)
		}
	}
}

// TestExpandStopsAtMaxFiles comprueba que el máximo de XML se revisa dentro del ZIP, antes de
// descomprimir el siguiente: un ZIP con 201 XML pequeños seguidos de 100 MB de XML se corta en el
// 201, sin llegar a inflar lo demás (que daría ErrTooLarge).
func TestExpandStopsAtMaxFiles(t *testing.T) {
	entries := []synth.ZIPEntry{}
	for index := range MaxXMLFiles + 1 {
		entries = append(entries, synth.ZIPEntry{Name: fmt.Sprintf("%03d.xml", index), Data: []byte(`<a/>`)})
	}
	zeros := bytes.Repeat([]byte{0}, MaxXMLBytes)
	for index := range maxUnpackedBytes/MaxXMLBytes + 1 {
		entries = append(entries, synth.ZIPEntry{Name: fmt.Sprintf("grande-%d.xml", index), Data: zeros})
	}
	if _, err := Expand([]File{{Name: "muchos.zip", Data: synth.ZIP(entries)}}); !errors.Is(err, ErrTooManyFiles) {
		t.Errorf("debía cortarse en el XML %d: %v", MaxXMLFiles+1, err)
	}
}

// TestExpandRejectsZIPBomb comprueba que un ZIP pequeño que se infla a más de 100 MB se rechaza.
func TestExpandRejectsZIPBomb(t *testing.T) {
	zeros := bytes.Repeat([]byte{0}, MaxXMLBytes)
	entries := []synth.ZIPEntry{}
	for index := range maxUnpackedBytes/MaxXMLBytes + 1 {
		entries = append(entries, synth.ZIPEntry{Name: fmt.Sprintf("%d.xml", index), Data: zeros})
	}
	bomb := synth.ZIP(entries)
	if len(bomb) > 2<<20 {
		t.Fatalf("la bomba de prueba debía pesar poco comprimida y pesa %d bytes", len(bomb))
	}
	if _, err := Expand([]File{{Name: "bomba.zip", Data: bomb}}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("la bomba debía rechazarse: %v", err)
	}
}

// TestLargeBatchFitsTheLimits comprueba el lote grande con el que la guía de instalación prueba la
// subida a través de Nginx (scripts/gen-samples): pesa cerca de 20 MB sin pasar el límite de
// Konto ni el de Nginx (20 MiB, con margen para los encabezados de la petición), trae el máximo de
// XML de una subida y cada uno se lee completo pese a la addenda, con su UUID propio.
func TestLargeBatchFitsTheLimits(t *testing.T) {
	data := synth.LargeBatchZIP()
	if len(data) < 19_000_000 || len(data) > MaxUploadBytes-64*1024 {
		t.Fatalf("el lote grande pesa %d bytes: debe quedar entre 19 MB y el límite de %d menos 64 KiB", len(data), MaxUploadBytes)
	}
	entries, err := Expand([]File{{Name: "lote-grande.zip", Data: data}})
	if err != nil {
		t.Fatalf("el lote grande no pasa los límites: %v", err)
	}
	if len(entries) != MaxXMLFiles {
		t.Fatalf("el lote grande trae %d XML y debía traer %d", len(entries), MaxXMLFiles)
	}
	seen := make(map[string]bool)
	for _, entry := range entries {
		if entry.Problem != "" || entry.Skipped {
			t.Fatalf("%s no se leyó: %q", entry.Name, entry.Problem)
		}
		document, err := Parse(entry.Data)
		if err != nil {
			t.Fatalf("%s: %v", entry.Name, err)
		}
		if document.Kind != "I" || document.ReceiverRFC != synth.RFCRosa || document.TotalCents <= 0 || seen[document.UUID] {
			t.Fatalf("%s se leyó mal: %+v", entry.Name, document)
		}
		seen[document.UUID] = true
	}
}

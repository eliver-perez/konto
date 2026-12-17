package cfdi

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf8"
)

// Límites de una subida de CFDI (paso 6 del prompt de la etapa 7).
const (
	// MaxXMLFiles es cuántos XML se leen en una subida, sueltos o dentro de ZIP.
	MaxXMLFiles = 200
	// MaxUploadBytes es el tamaño máximo de lo que se sube: 20 MB.
	MaxUploadBytes = 20 << 20
	// MaxXMLBytes es el tamaño máximo de un XML. Un CFDI con muchos conceptos pesa unos cientos de
	// kilobytes; 4 MB es de sobra.
	MaxXMLBytes = 4 << 20
	// maxUnpackedBytes es cuánto pueden sumar los XML de una subida ya descomprimidos: un ZIP de
	// 20 MB que se infla a gigabytes (una «bomba») se rechaza antes de leerlo completo.
	maxUnpackedBytes = 100 << 20
	// maxNameLength es el largo máximo del nombre que se guarda de cada archivo.
	maxFileNameLength = 200
)

// File es un archivo subido: un XML o un ZIP con XML.
type File struct {
	Name string
	Data []byte
}

// Entry es un XML por leer o, si Problem o Skipped lo dicen, un archivo que no se lee. Name es el
// nombre del archivo o, dentro de un ZIP, «archivo.zip/carpeta/factura.xml».
type Entry struct {
	Name string
	Data []byte
	// Problem es el motivo para el usuario por el que el archivo no se pudo leer.
	Problem string
	// Skipped dice que el archivo venía dentro de un ZIP y no es XML (por ejemplo, el PDF de la
	// factura): se omite sin contarlo como error.
	Skipped bool
}

// ErrTooManyFiles es el error de Expand cuando la subida trae más de MaxXMLFiles XML.
var ErrTooManyFiles = errors.New("la subida trae demasiados XML")

// ErrTooLarge es el error de Expand cuando los XML descomprimidos pasan del límite.
var ErrTooLarge = errors.New("los XML descomprimidos pasan del límite")

// zipSignature son los primeros bytes de un ZIP (y de uno vacío).
var (
	zipSignature      = []byte("PK\x03\x04")
	emptyZIPSignature = []byte("PK\x05\x06")
)

// Expand convierte lo subido en la lista de XML por leer: los XML sueltos tal cual y, de cada ZIP,
// sus XML. Lo que no es XML ni ZIP queda con su motivo; lo que no es XML dentro de un ZIP se omite.
// El tipo se decide por el contenido, no por el nombre. Devuelve ErrTooManyFiles o ErrTooLarge si
// la subida completa pasa de los límites, en cuanto pasa: no descomprime de más.
func Expand(files []File) ([]Entry, error) {
	var (
		entries []Entry
		count   xmlCounter
	)
	for _, file := range files {
		name := cleanName(file.Name)
		switch {
		case bytes.HasPrefix(file.Data, zipSignature) || bytes.HasPrefix(file.Data, emptyZIPSignature):
			inner, err := expandZIP(name, file.Data, &count)
			if err != nil {
				return nil, err
			}
			entries = append(entries, inner...)
		case len(file.Data) > MaxXMLBytes:
			entries = append(entries, Entry{Name: name, Problem: tooLargeMessage()})
		case IsXML(file.Data):
			if err := count.add(); err != nil {
				return nil, err
			}
			entries = append(entries, Entry{Name: name, Data: file.Data})
		default:
			entries = append(entries, Entry{Name: name, Problem: "No es un XML ni un ZIP."})
		}
	}
	return entries, nil
}

// xmlCounter lleva la cuenta de una subida: los XML que se leen, sueltos o dentro de un ZIP, y los
// bytes descomprimidos.
type xmlCounter struct {
	files    int
	unpacked int64
}

// add cuenta un XML más, antes de leerlo, y devuelve ErrTooManyFiles si pasa del máximo.
func (count *xmlCounter) add() error {
	count.files++
	if count.files > MaxXMLFiles {
		return ErrTooManyFiles
	}
	return nil
}

// expandZIP saca los XML de un ZIP. count lleva la cuenta de toda la subida: cada entrada «.xml»
// cuenta antes de descomprimirse, así que un ZIP con miles de XML se corta en el que pasa del
// máximo.
func expandZIP(zipName string, data []byte, count *xmlCounter) ([]Entry, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return []Entry{{Name: zipName, Problem: "El ZIP está dañado y no se pudo abrir."}}, nil
	}
	var entries []Entry
	for _, file := range reader.File {
		if file.FileInfo().IsDir() || hiddenEntry(file.Name) {
			continue
		}
		name := cleanName(zipName + "/" + file.Name)
		switch {
		case file.Flags&0x1 != 0:
			entries = append(entries, Entry{Name: name, Problem: "El archivo está protegido con contraseña dentro del ZIP."})
			continue
		case strings.EqualFold(path.Ext(file.Name), ".zip"):
			entries = append(entries, Entry{Name: name, Problem: "Un ZIP dentro de otro ZIP no se abre: súbelo por separado."})
			continue
		case !strings.EqualFold(path.Ext(file.Name), ".xml"):
			entries = append(entries, Entry{Name: name, Skipped: true})
			continue
		case file.UncompressedSize64 > MaxXMLBytes:
			entries = append(entries, Entry{Name: name, Problem: tooLargeMessage()})
			continue
		}
		if err := count.add(); err != nil {
			return nil, err
		}
		content, problem, err := readZIPEntry(file, &count.unpacked)
		if err != nil {
			return nil, err
		}
		if problem != "" {
			entries = append(entries, Entry{Name: name, Problem: problem})
			continue
		}
		if !IsXML(content) {
			entries = append(entries, Entry{Name: name, Problem: messageNotXML})
			continue
		}
		entries = append(entries, Entry{Name: name, Data: content})
	}
	return entries, nil
}

// readZIPEntry descomprime un archivo del ZIP sin creerle al tamaño que declara: lee como máximo
// MaxXMLBytes más uno y lo suma a unpacked. Devuelve el contenido o el motivo por el que no se
// pudo leer; el error es solo ErrTooLarge.
func readZIPEntry(file *zip.File, unpacked *int64) ([]byte, string, error) {
	opened, err := file.Open()
	if err != nil {
		return nil, "No se pudo descomprimir el archivo del ZIP.", nil
	}
	defer opened.Close()
	content, err := io.ReadAll(io.LimitReader(opened, MaxXMLBytes+1))
	*unpacked += int64(len(content))
	if *unpacked > maxUnpackedBytes {
		return nil, "", ErrTooLarge
	}
	if err != nil {
		return nil, "No se pudo descomprimir el archivo del ZIP.", nil
	}
	if len(content) > MaxXMLBytes {
		return nil, tooLargeMessage(), nil
	}
	return content, "", nil
}

// hiddenEntry dice si un archivo del ZIP es de los que agrega el sistema operativo (la carpeta
// __MACOSX o un nombre que empieza con punto): se ignora sin reportarlo.
func hiddenEntry(name string) bool {
	return strings.HasPrefix(name, "__MACOSX/") || strings.HasPrefix(path.Base(name), ".")
}

// cleanName deja el nombre de un archivo en una línea, sin caracteres de control y con un largo
// razonable. Es solo para mostrarlo: nunca se usa como ruta.
func cleanName(name string) string {
	if !utf8.ValidString(name) {
		name = strings.ToValidUTF8(name, "?")
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	if name == "" {
		name = "archivo"
	}
	return clip(name, maxFileNameLength)
}

// tooLargeMessage es el motivo de un XML que pasa de MaxXMLBytes.
func tooLargeMessage() string {
	return fmt.Sprintf("El XML pasa de %d MB.", MaxXMLBytes>>20)
}

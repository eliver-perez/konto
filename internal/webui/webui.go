// Package webui sirve el frontend de Konto: los archivos compilados de web/dist, que van
// incrustados en el binario, y la página de «frontend no compilado» cuando no están.
//
// El frontend es una aplicación de una sola página: cualquier ruta que no sea un archivo
// (por ejemplo /movimientos o /admin/clientes) recibe index.html y la aplicación decide qué
// pantalla mostrar. Las rutas /api/ nunca llegan aquí.
package webui

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// placeholderFiles es la página que se muestra cuando el binario no trae el frontend.
//
//go:embed placeholder/index.html placeholder/sin-frontend.css
var placeholderFiles embed.FS

// Cabeceras de caché de los archivos del frontend.
const (
	// cacheForever es para los archivos de /assets/: Vite les pone un nombre que cambia con
	// su contenido, así que el navegador puede guardarlos sin volver a preguntar.
	cacheForever = "public, max-age=31536000, immutable"
	// cacheRevalidate es para index.html y lo demás: el navegador pregunta cada vez si
	// cambió, y si no cambió recibe un 304 sin contenido.
	cacheRevalidate = "no-cache"
)

// contentTypes son los tipos de los archivos que puede traer el frontend. Se fijan aquí, sin
// depender de la configuración del sistema, porque con X-Content-Type-Options: nosniff el
// navegador no ejecuta un script ni aplica una hoja de estilos con el tipo equivocado.
var contentTypes = map[string]string{
	".css":         "text/css; charset=utf-8",
	".gif":         "image/gif",
	".html":        "text/html; charset=utf-8",
	".ico":         "image/x-icon",
	".jpeg":        "image/jpeg",
	".jpg":         "image/jpeg",
	".js":          "text/javascript; charset=utf-8",
	".json":        "application/json; charset=utf-8",
	".map":         "application/json; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".png":         "image/png",
	".svg":         "image/svg+xml",
	".txt":         "text/plain; charset=utf-8",
	".webmanifest": "application/manifest+json; charset=utf-8",
	".webp":        "image/webp",
	".woff":        "font/woff",
	".woff2":       "font/woff2",
}

// file es un archivo del frontend, ya en memoria y listo para servirse.
type file struct {
	content      []byte
	contentType  string
	etag         string
	cacheControl string
}

// Handler sirve el frontend.
type Handler struct {
	// files son los archivos por su ruta, con la diagonal inicial.
	files map[string]*file
	// index es index.html: lo que recibe cualquier ruta que no es un archivo.
	index *file
	// indexStatus es el estado con el que se responde index.html: 200 con el frontend real y
	// 503 con la página de «frontend no compilado».
	indexStatus int
	// compiled dice si se está sirviendo el frontend real.
	compiled bool
}

// New prepara el manejador del frontend a partir de la carpeta compilada (web/dist). Con
// dist en nil sirve la página de «frontend no compilado».
func New(dist fs.FS) (*Handler, error) {
	handler := &Handler{indexStatus: http.StatusOK, compiled: true}
	if dist == nil {
		placeholder, err := fs.Sub(placeholderFiles, "placeholder")
		if err != nil {
			return nil, fmt.Errorf("frontend: no se pudo abrir la página de frontend no compilado: %w", err)
		}
		dist = placeholder
		handler.indexStatus = http.StatusServiceUnavailable
		handler.compiled = false
	}

	handler.files = map[string]*file{}
	err := fs.WalkDir(dist, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		content, err := fs.ReadFile(dist, name)
		if err != nil {
			return err
		}
		handler.files["/"+name] = newFile("/"+name, content)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("frontend: no se pudieron leer los archivos: %w", err)
	}

	handler.index = handler.files["/index.html"]
	if handler.index == nil {
		return nil, errors.New("frontend: falta index.html")
	}
	return handler, nil
}

// newFile prepara un archivo para servirse: su tipo, su huella (ETag) y su regla de caché.
func newFile(name string, content []byte) *file {
	contentType, known := contentTypes[strings.ToLower(path.Ext(name))]
	if !known {
		contentType = "application/octet-stream"
	}
	cacheControl := cacheRevalidate
	if strings.HasPrefix(name, "/assets/") {
		cacheControl = cacheForever
	}
	digest := sha256.Sum256(content)
	return &file{
		content:      content,
		contentType:  contentType,
		etag:         `"` + hex.EncodeToString(digest[:12]) + `"`,
		cacheControl: cacheControl,
	}
}

// Compiled dice si el manejador sirve el frontend real. Falso significa que el binario se
// construyó sin compilarlo y se muestra la página de «frontend no compilado».
func (handler *Handler) Compiled() bool {
	return handler.compiled
}

// ServeHTTP sirve un archivo del frontend o, si la ruta no es un archivo, index.html.
func (handler *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Método no permitido.", http.StatusMethodNotAllowed)
		return
	}
	name := path.Clean("/" + r.URL.Path)
	if found, ok := handler.files[name]; ok && name != "/index.html" {
		handler.serve(w, r, found, http.StatusOK)
		return
	}
	// Una ruta con extensión es un archivo que no existe: responder index.html con estado
	// 200 haría que el navegador intentara usar una página como script o como imagen.
	if name != "/index.html" && path.Ext(name) != "" {
		http.Error(w, "No se encontró el archivo.", http.StatusNotFound)
		return
	}
	handler.serve(w, r, handler.index, handler.indexStatus)
}

// serve escribe un archivo con su tipo, su regla de caché y su huella. Si el navegador ya
// tiene esa versión (If-None-Match) responde 304 sin contenido.
func (handler *Handler) serve(w http.ResponseWriter, r *http.Request, found *file, status int) {
	header := w.Header()
	header.Set("Content-Type", found.contentType)
	header.Set("Cache-Control", found.cacheControl)
	if status != http.StatusOK {
		// La página de «frontend no compilado» no debe quedarse guardada en ningún lado.
		header.Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		if r.Method != http.MethodHead {
			_, _ = w.Write(found.content)
		}
		return
	}
	header.Set("ETag", found.etag)
	// ServeContent resuelve If-None-Match, las peticiones HEAD y las de un rango de bytes.
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(found.content))
}

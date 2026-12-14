// Package web incrusta el frontend compilado (web/dist) en el binario de Konto, para que un
// solo archivo sirva la API y el frontend.
package web

import (
	"embed"
	"io/fs"
)

// files trae todo lo que empieza con «dist» en esta carpeta: la carpeta dist, que genera
// scripts/build.sh, y el archivo dist-LEEME.txt, que está en el repositorio para que el
// patrón siempre encuentre algo y «go build» funcione aunque el frontend no esté compilado.
//
//go:embed all:dist*
var files embed.FS

// Dist devuelve el frontend compilado. El segundo valor es falso si el binario se construyó
// sin compilar antes el frontend (no existe web/dist/index.html): entonces el servidor
// muestra la página de «frontend no compilado».
func Dist() (fs.FS, bool) {
	dist, err := fs.Sub(files, "dist")
	if err != nil {
		return nil, false
	}
	if _, err := fs.Stat(dist, "index.html"); err != nil {
		return nil, false
	}
	return dist, true
}

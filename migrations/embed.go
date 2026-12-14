// Package migrations incrusta en el binario las migraciones SQL numeradas (0001_*.sql).
//
// Las migraciones solo avanzan: una migración ya aplicada en el VPS no se edita, se agrega
// una nueva. Las aplica «konto migrate» (ver internal/db/migrate.go).
package migrations

import "embed"

// Files contiene todos los archivos .sql de esta carpeta.
//
//go:embed *.sql
var Files embed.FS

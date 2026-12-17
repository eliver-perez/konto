// Package version dice qué versión de Konto es este binario.
package version

// Number es la versión de Konto. Se sube al terminar cada etapa (sección 19 de la
// especificación): 0.1.0 al cerrar la etapa 1, 0.2.0 al cerrar la 2, etcétera, y 1.0.0 al cerrar
// la 9, la primera para producción.
const Number = "1.0.0"

// Commit es el commit de git con el que se compiló el binario. Lo pone scripts/build.sh con
// -ldflags; con «go build» o «go run» a secas queda este valor.
var Commit = "sin-compilar-con-build.sh"

// String devuelve la versión completa, por ejemplo «0.2.0 (a1b2c3d)».
func String() string {
	return Number + " (" + Commit + ")"
}

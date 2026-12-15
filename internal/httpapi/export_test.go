package httpapi

import (
	"net/http"
)

// RouteInfo es una ruta de la API como la ven las pruebas del paquete httpapi_test: solo su
// método y su dirección. Lo que exige no se expone a propósito: las pruebas lo comprueban
// llamándola, no leyendo lo que la tabla dice de sí misma.
type RouteInfo struct {
	Method string
	Path   string
}

// Routes devuelve todas las rutas registradas en la API, en el orden de la tabla, para que
// las pruebas puedan recorrerlas sin llevar su propia lista.
func Routes() []RouteInfo {
	table := (&Server{}).routes()
	list := make([]RouteInfo, 0, len(table))
	for _, entry := range table {
		list = append(list, RouteInfo{Method: entry.method, Path: entry.path})
	}
	return list
}

// ProbePath es la dirección de la ruta de sondeo que agrega NewWithProbe.
const ProbePath = "/api/v1/probe/{id}"

// NewWithProbe arma la API como New y le agrega una ruta de sondeo, con los métodos GET y
// POST, tal como la escribiría alguien que olvida todo: no declara su tipo de acceso y su
// manejador responde 204 sin revisar nada. Con ella las pruebas comprueban que la guardia,
// por sí sola, protege una ruta nueva (sesión, token CSRF y revisión de dos pasos).
func NewWithProbe(options Options) (http.Handler, error) {
	server, err := newServer(options)
	if err != nil {
		return nil, err
	}
	careless := func(w http.ResponseWriter, r *http.Request, session sessionState) {
		writeNoContent(w)
	}
	table := append(server.routes(),
		route{method: http.MethodGet, path: ProbePath, handle: careless},
		route{method: http.MethodPost, path: ProbePath, handle: careless},
	)
	return server.handler(table)
}

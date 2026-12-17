// Sección del tablero (Inicio), que se descarga aparte (D-075).
//
// Las gráficas del tablero (SVG propio, D-083) y sus estilos se importan solo desde aquí (o desde
// otra carga perezosa dentro del tablero), nunca desde el marco de la app ni desde lo común: así
// no entran al paquete inicial ni a las demás secciones.

export { HomePage } from "../pages/HomePage";

// Al pedir el inicio de sesión se recuerda a qué pantalla quería ir el usuario, para
// llevarlo ahí cuando entre. La ruta viaja en el estado de la navegación (no en la
// dirección), así que no la puede fijar un enlace externo.

/** Estado de navegación que lleva la ruta de regreso. */
export interface ReturnState {
  from: string;
}

/** Arma el estado de navegación con la ruta a la que hay que volver. */
export function returnState(from: string): ReturnState {
  return { from };
}

/**
 * Lee la ruta de regreso del estado de la navegación. Solo acepta rutas internas de la
 * aplicación; con cualquier otra cosa devuelve el inicio.
 */
export function returnPath(state: unknown): string {
  if (typeof state !== "object" || state === null || !("from" in state)) {
    return "/";
  }
  const from = state.from;
  if (typeof from !== "string" || !from.startsWith("/") || from.startsWith("//")) {
    return "/";
  }
  return from;
}

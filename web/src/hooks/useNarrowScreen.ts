import { useSyncExternalStore } from "react";

/**
 * Consulta de medios de las pantallas angostas: menos de 640 px de ancho (paso 17 del prompt
 * de la etapa 3). Ahí las listas se muestran como tarjetas y no como tabla.
 */
export const NARROW_SCREEN_QUERY = "(max-width: 639.98px)";

/** Devuelve la consulta de medios, o null si el navegador (o jsdom) no la ofrece. */
function narrowQuery(): MediaQueryList | null {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
    return null;
  }
  return window.matchMedia(NARROW_SCREEN_QUERY);
}

/** Avisa a React cada vez que la pantalla cruza el límite de 640 px. */
function subscribe(onChange: () => void): () => void {
  const query = narrowQuery();
  if (query === null) {
    return () => undefined;
  }
  query.addEventListener("change", onChange);
  return () => {
    query.removeEventListener("change", onChange);
  };
}

/** Lee si la pantalla es angosta en este momento. */
function snapshot(): boolean {
  return narrowQuery()?.matches ?? false;
}

/**
 * Dice si la pantalla es angosta (menos de 640 px) y vuelve a dibujar el componente cuando
 * cambia, por ejemplo al girar el celular. Sin soporte de consultas de medios se toma como
 * escritorio.
 */
export function useNarrowScreen(): boolean {
  return useSyncExternalStore(subscribe, snapshot, () => false);
}

// Simula el ancho de la pantalla en las pruebas: jsdom no implementa matchMedia, así que
// por omisión todo se dibuja como en escritorio.

import { vi } from "vitest";

/**
 * Hace que la consulta de pantalla angosta (menos de 640 px) diga `narrow`. Se deshace con
 * vi.unstubAllGlobals(), que la prueba llama al terminar.
 */
export function simulateNarrowScreen(narrow = true): void {
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: narrow && query.includes("max-width"),
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  }));
}

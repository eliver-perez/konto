// Ayudas para dibujar pantallas en las pruebas, con enrutador y sesión.

import { render, type RenderResult } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter, useLocation } from "react-router";
import { vi } from "vitest";

import { App } from "../App";
import type { SessionState } from "../lib/types";
import { SessionContext, type SessionContextValue } from "../session/SessionContext";
import { SessionProvider } from "../session/SessionProvider";
import { sessionOf } from "./fixtures";

/** Muestra la dirección actual del enrutador, para comprobar a dónde llevó una navegación. */
function LocationProbe() {
  const location = useLocation();
  // Va oculto para que no aparezca en las búsquedas por rol o por texto de las pruebas.
  return (
    <span
      data-testid="location"
      hidden
    >
      {location.pathname + location.search + location.hash}
    </span>
  );
}

/** Devuelve la dirección actual que muestra LocationProbe. */
export function currentLocation(container: HTMLElement): string {
  return container.querySelector('[data-testid="location"]')?.textContent ?? "";
}

/**
 * Dibuja la aplicación completa en una dirección, con el proveedor de sesión real. La
 * sesión la contesta la API simulada (fakeApi) en "GET /auth/session".
 */
export function renderApp(path: string): RenderResult {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <SessionProvider>
        <App />
      </SessionProvider>
      <LocationProbe />
    </MemoryRouter>,
  );
}

/** Lo que entrega renderWithSession. */
export interface SessionRender extends RenderResult {
  /** Contexto de sesión simulado: sus funciones son espías de Vitest. */
  context: SessionContextValue;
}

/**
 * Dibuja un componente suelto con una sesión simulada y un enrutador, sin pasar por el
 * proveedor real. Sirve para probar una sección sin recorrer el inicio de sesión.
 */
export function renderWithSession(
  ui: ReactNode,
  session: SessionState = sessionOf(),
  path = "/",
): SessionRender {
  const context: SessionContextValue = {
    session,
    notice: null,
    closed: false,
    apply: vi.fn(),
    refresh: vi.fn(async () => undefined),
    logout: vi.fn(async () => undefined),
    end: vi.fn(),
  };
  const result = render(
    <MemoryRouter initialEntries={[path]}>
      <SessionContext.Provider value={context}>{ui}</SessionContext.Provider>
      <LocationProbe />
    </MemoryRouter>,
  );
  return { ...result, context };
}

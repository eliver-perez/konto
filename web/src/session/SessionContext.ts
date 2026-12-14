import { createContext, useContext } from "react";

import type { SessionState } from "../lib/types";

/** Estado de un navegador sin sesión. */
export const ANONYMOUS: SessionState = {
  authenticated: false,
  pending_two_factor: false,
  must_enable_two_factor: false,
  csrf_token: "",
  user: null,
  client: null,
};

/** Lo que el proveedor de sesión ofrece a las pantallas. */
export interface SessionContextValue {
  /** Estado actual de la sesión. */
  session: SessionState;
  /** Aviso para la pantalla de inicio de sesión, por ejemplo «Tu sesión terminó». */
  notice: string | null;
  /**
   * La sesión se cerró a propósito: el usuario salió, o el servidor la cerró y ya se le
   * explicó por qué. Mientras sea así, el inicio de sesión no recuerda en qué pantalla
   * estaba: quien entre después puede ser otra persona.
   */
  closed: boolean;
  /** Adopta el estado que devolvió el servidor al iniciar sesión o aceptar una invitación. */
  apply: (state: SessionState) => void;
  /** Vuelve a pedir el estado de la sesión al servidor. */
  refresh: () => Promise<void>;
  /** Cierra la sesión en el servidor y en este navegador. */
  logout: () => Promise<void>;
  /** Olvida la sesión en este navegador porque el servidor ya la cerró, y explica por qué. */
  end: (notice: string) => void;
}

/** Contexto de la sesión. Su valor lo pone SessionProvider. */
export const SessionContext = createContext<SessionContextValue | null>(null);

/** Da acceso a la sesión. Solo funciona dentro de SessionProvider. */
export function useSession(): SessionContextValue {
  const value = useContext(SessionContext);
  if (value === null) {
    throw new Error("useSession solo puede usarse dentro de SessionProvider");
  }
  return value;
}

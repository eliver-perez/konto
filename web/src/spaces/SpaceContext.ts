import { createContext, useContext } from "react";

import type { ApiError } from "../lib/api";
import type { Space } from "../lib/types";

/** Lo que el proveedor de espacios ofrece a la navegación y a las pantallas. */
export interface SpaceContextValue {
  /** Espacios en uso donde el usuario tiene rol, por nombre. */
  spaces: ReadonlyArray<Space>;
  /**
   * Espacio abierto: el que se eligió en el selector o, al entrar, el último que se usó.
   * Null si el usuario no tiene rol en ninguno.
   */
  current: Space | null;
  /** Todavía no llega la primera respuesta con los espacios. */
  loading: boolean;
  /** Error si los espacios no se pudieron leer. */
  error: ApiError | null;
  /** Abre otro espacio y lo recuerda para la siguiente visita. */
  select: (id: string) => void;
  /** Vuelve a pedir los espacios, por ejemplo después de crear, renombrar o archivar uno. */
  reload: () => void;
}

/** Contexto de los espacios. Su valor lo pone SpaceProvider. */
export const SpaceContext = createContext<SpaceContextValue | null>(null);

/** Da acceso a los espacios del usuario y al que está abierto. Solo dentro de SpaceProvider. */
export function useSpaces(): SpaceContextValue {
  const value = useContext(SpaceContext);
  if (value === null) {
    throw new Error("useSpaces solo puede usarse dentro de SpaceProvider");
  }
  return value;
}

/**
 * Devuelve el espacio abierto. Es para las pantallas que están detrás de una guardia que ya
 * comprobó que hay uno (SpaceOwnerOnly): fuera de ellas falla.
 */
export function useCurrentSpace(): Space {
  const { current } = useSpaces();
  if (current === null) {
    throw new Error("useCurrentSpace solo puede usarse con un espacio abierto");
  }
  return current;
}

import { type ReactNode, useCallback, useEffect, useMemo, useState } from "react";

import { useLoad } from "../hooks/useLoad";
import { type ApiFailure, onApiFailure } from "../lib/api";
import * as endpoints from "../lib/endpoints";
import { SpaceContext, type SpaceContextValue } from "./SpaceContext";

/**
 * Códigos con los que el servidor dice que un espacio ya no está como el navegador cree: se
 * archivó, el usuario perdió su rol en él (para el servidor, deja de existir) o su rol ya no
 * alcanza para lo que pidió.
 */
const STALE_SPACE_CODES = new Set(["space_archived", "not_found", "forbidden"]);

/** Dice si una petición rechazada indica que la lista de espacios quedó vieja. */
function spacesAreStale(failure: ApiFailure): boolean {
  return failure.path.startsWith("/spaces/") && STALE_SPACE_CODES.has(failure.error.code);
}

/** Propiedades de SpaceProvider. */
interface SpaceProviderProps {
  children: ReactNode;
}

/**
 * Mantiene los espacios del usuario y cuál está abierto, y los comparte con la navegación y
 * las pantallas (sección 15.3: selector de espacio).
 *
 * Al entrar abre el último espacio que el usuario usó, que el servidor recuerda; si no hay,
 * el primero por nombre. Al cambiar de espacio avisa al servidor para recordarlo.
 *
 * Cuando una petición sobre un espacio responde que ya no está disponible, vuelve a pedir
 * la lista: así el selector y las pantallas dejan de ofrecer lo que el usuario ya no puede
 * ver, sin que cada pantalla tenga que acordarse de hacerlo.
 */
export function SpaceProvider({ children }: SpaceProviderProps) {
  const overview = useLoad(endpoints.fetchSpaces);
  // Espacio elegido en el selector durante esta visita. Null mientras no se elija ninguno.
  const [chosen, setChosen] = useState<string | null>(null);
  const { reload } = overview;

  useEffect(() => {
    return onApiFailure((failure) => {
      if (spacesAreStale(failure)) {
        reload();
      }
    });
  }, [reload]);

  const select = useCallback((id: string) => {
    setChosen(id);
    // Es una preferencia: si no se pudo guardar, el espacio queda abierto igual en esta
    // visita. Si el espacio ya no está disponible, el aviso de arriba vuelve a pedir la lista.
    endpoints.selectSpace(id).catch(() => undefined);
  }, []);

  const value = useMemo<SpaceContextValue>(() => {
    const spaces = overview.data?.spaces ?? [];
    const last = overview.data?.last_space_id ?? "";
    const current =
      spaces.find((space) => space.id === chosen) ??
      spaces.find((space) => space.id === last) ??
      spaces[0] ??
      null;
    return {
      spaces,
      current,
      loading: overview.data === null && overview.loading,
      error: overview.error,
      select,
      reload,
    };
  }, [chosen, overview.data, overview.error, overview.loading, reload, select]);

  return <SpaceContext.Provider value={value}>{children}</SpaceContext.Provider>;
}

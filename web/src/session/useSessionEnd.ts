import { useCallback } from "react";

import type { ApiError } from "../lib/api";
import { useSession } from "./SessionContext";

/**
 * Devuelve una función que revisa si un error significa que el servidor cerró la sesión, y
 * en ese caso la olvida también en el navegador.
 *
 * Pasa cuando la cuenta se bloquea por varios intentos fallidos al confirmar la contraseña
 * o el código: el servidor cierra todas las sesiones del usuario y lo avisa en el error
 * (session_closed). La función devuelve true si el error era de ese tipo; la pantalla ya no
 * necesita mostrarlo porque el usuario queda en el inicio de sesión, con el motivo a la vista.
 *
 * Un bloqueo sin ese aviso es distinto: alguien falló la contraseña desde fuera y la sesión
 * del usuario sigue abierta. Ese error se queda en la pantalla, como cualquier otro.
 */
export function useSessionEnd(): (error: ApiError) => boolean {
  const { end } = useSession();
  return useCallback(
    (error: ApiError) => {
      if (error.code !== "account_locked" || !error.sessionClosed) {
        return false;
      }
      end(error.message);
      return true;
    },
    [end],
  );
}

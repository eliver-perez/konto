import { useCallback } from "react";
import { useNavigate } from "react-router";

import { useSubmit } from "../hooks/useSubmit";
import type { ApiError } from "../lib/api";
import { useSession } from "./SessionContext";

/** Lo que entrega useLogout. */
interface Logout {
  /** Cierra la sesión y lleva al inicio de sesión. */
  logout: () => void;
  /** La petición está en curso. */
  busy: boolean;
  /** Error si la sesión no se pudo cerrar (por ejemplo, sin conexión). */
  error: ApiError | null;
}

/**
 * Acción de «Cerrar sesión» para botones y menús. Al terminar deja al usuario en la
 * pantalla de inicio de sesión, sin recordar en qué pantalla estaba: quien entre después
 * puede ser otra persona.
 */
export function useLogout(): Logout {
  const session = useSession();
  const navigate = useNavigate();
  const { run, busy, error } = useSubmit();

  const logout = useCallback(() => {
    void run(async () => {
      await session.logout();
      navigate("/entrar", { replace: true });
    });
  }, [navigate, run, session]);

  return { logout, busy, error };
}

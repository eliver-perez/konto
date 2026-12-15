import { type ReactNode, useCallback, useEffect, useMemo, useState } from "react";

import { SplashScreen } from "../components/SplashScreen";
import { type ApiError, onApiFailure, setCsrfToken, toApiError } from "../lib/api";
import * as endpoints from "../lib/endpoints";
import type { SessionState } from "../lib/types";
import { ANONYMOUS, SessionContext, type SessionContextValue } from "./SessionContext";

/** Aviso que ve quien pierde la sesión mientras usa la aplicación. */
const SESSION_ENDED = "Tu sesión terminó. Inicia sesión de nuevo.";

/**
 * Dice si un error significa que el estado de la sesión que tiene el navegador ya no es el
 * del servidor: la sesión terminó, o ahora hay que activar la verificación en dos pasos (por
 * ejemplo, porque el titular del cliente la acaba de exigir).
 */
function sessionIsStale(error: ApiError): boolean {
  if (error.status === 401 && error.code === "not_authenticated") {
    return true;
  }
  return error.status === 403 && error.code === "two_factor_setup_required";
}

/** Resultado del intento de leer la sesión al abrir la aplicación. */
interface BootResult {
  /** Número del intento al que corresponde. */
  attempt: number;
  error: ApiError | null;
}

/** Propiedades de SessionProvider. */
interface SessionProviderProps {
  children: ReactNode;
}

/**
 * Mantiene el estado de la sesión del navegador y lo comparte con toda la aplicación.
 *
 * Al abrir la página pregunta al servidor si hay sesión; mientras responde se muestra la
 * pantalla de espera. También guarda el token CSRF para las peticiones que modifican datos
 * y vuelve a consultar la sesión cuando alguna petición avisa que ya no es válida o que falta
 * activar la verificación en dos pasos.
 */
export function SessionProvider({ children }: SessionProviderProps) {
  const [session, setSession] = useState<SessionState>(ANONYMOUS);
  const [notice, setNotice] = useState<string | null>(null);
  const [closed, setClosed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [boot, setBoot] = useState<BootResult | null>(null);

  /** Adopta un estado de sesión: el token CSRF cambia con cada sesión. */
  const adopt = useCallback((state: SessionState) => {
    setCsrfToken(state.csrf_token);
    setSession(state);
  }, []);

  useEffect(() => {
    let active = true;
    endpoints.fetchSession().then(
      (state) => {
        if (active) {
          adopt(state);
          setBoot({ attempt, error: null });
        }
      },
      (error: unknown) => {
        if (active) {
          setBoot({ attempt, error: toApiError(error) });
        }
      },
    );
    return () => {
      active = false;
    };
  }, [adopt, attempt]);

  useEffect(() => {
    // Una petición respondió que la sesión ya no existe o que falta activar la verificación
    // en dos pasos: se confirma con el servidor y, si es así, las guardias de las rutas
    // llevan al inicio de sesión o a la activación.
    return onApiFailure((failure) => {
      if (!sessionIsStale(failure.error)) {
        return;
      }
      endpoints.fetchSession().then(
        (state) => {
          adopt(state);
          if (!state.authenticated && !state.pending_two_factor) {
            setNotice(SESSION_ENDED);
          }
        },
        () => {
          // Sin conexión no se puede confirmar. La pantalla que hizo la petición ya muestra
          // su propio error.
        },
      );
    });
  }, [adopt]);

  const value = useMemo<SessionContextValue>(
    () => ({
      session,
      notice,
      closed,
      apply: (state) => {
        adopt(state);
        setNotice(null);
        setClosed(false);
      },
      refresh: async () => {
        adopt(await endpoints.fetchSession());
      },
      logout: async () => {
        await endpoints.logout();
        adopt(ANONYMOUS);
        setNotice(null);
        setClosed(true);
      },
      end: (reason) => {
        adopt(ANONYMOUS);
        setNotice(reason);
        setClosed(true);
      },
    }),
    [adopt, closed, notice, session],
  );

  if (boot === null || boot.attempt !== attempt) {
    return <SplashScreen />;
  }
  if (boot.error !== null) {
    return (
      <SplashScreen
        error={boot.error.message}
        onRetry={() => setAttempt((current) => current + 1)}
      />
    );
  }
  return <SessionContext.Provider value={value}>{children}</SessionContext.Provider>;
}

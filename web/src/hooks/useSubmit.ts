import { useCallback, useRef, useState } from "react";

import { ApiError, toApiError } from "../lib/api";

/** Lo que entrega useSubmit a un formulario o a un botón que llama a la API. */
export interface Submit {
  /** La operación está en curso. */
  busy: boolean;
  /** Error de la última operación, si falló. */
  error: ApiError | null;
  /** Mensaje de cada campo con problema (vacío si no hay). */
  fields: Record<string, string>;
  /**
   * Ejecuta la operación. Devuelve true si terminó bien. Mientras hay una en curso, las
   * llamadas nuevas se ignoran (por ejemplo, un segundo Enter).
   */
  run: (task: () => Promise<void>) => Promise<boolean>;
  /** Marca campos con problema sin ir al servidor: la validación del propio formulario. */
  fail: (fields: Record<string, string>) => void;
  /** Quita el error. */
  clear: () => void;
}

/**
 * Estado común de un formulario que llama a la API: si está en curso, el error y los
 * mensajes por campo.
 *
 * @param intercept función opcional que ve primero cada error; si devuelve true, el error
 *   ya se atendió en otro lado (por ejemplo, la sesión terminó) y el formulario no lo muestra.
 */
export function useSubmit(intercept?: (error: ApiError) => boolean): Submit {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  // La referencia evita envíos dobles aunque el estado todavía no se haya actualizado.
  const running = useRef(false);

  const run = useCallback(
    async (task: () => Promise<void>): Promise<boolean> => {
      if (running.current) {
        return false;
      }
      running.current = true;
      setBusy(true);
      setError(null);
      try {
        await task();
        return true;
      } catch (caught) {
        const failure = toApiError(caught);
        if (intercept === undefined || !intercept(failure)) {
          setError(failure);
        }
        return false;
      } finally {
        running.current = false;
        setBusy(false);
      }
    },
    [intercept],
  );

  const fail = useCallback((fields: Record<string, string>) => {
    setError(
      new ApiError({
        status: 0,
        code: "validation_failed",
        message: "Revisa los datos marcados.",
        fields,
      }),
    );
  }, []);

  const clear = useCallback(() => {
    setError(null);
  }, []);

  return { busy, error, fields: error?.fields ?? {}, run, fail, clear };
}

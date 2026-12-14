import { useCallback, useEffect, useState } from "react";

import { type ApiError, toApiError } from "../lib/api";

/** Resultado de la última carga terminada, con la función y la vuelta que la produjeron. */
interface Settled<T> {
  source: () => Promise<T>;
  version: number;
  data: T | null;
  error: ApiError | null;
}

/** Lo que entrega useLoad a la pantalla. */
export interface LoadState<T> {
  /** Datos de la última carga correcta. Se conservan mientras se vuelve a cargar. */
  data: T | null;
  /** Error de la carga actual, si falló. */
  error: ApiError | null;
  /** Hay una carga en curso. */
  loading: boolean;
  /** Vuelve a pedir los datos. */
  reload: () => void;
  /** Sustituye los datos sin ir al servidor, por ejemplo con lo que devolvió una operación. */
  replace: (data: T) => void;
}

/**
 * Carga datos de la API al montar la pantalla y cada vez que cambia la función de carga.
 *
 * La función debe ser estable (creada con useCallback): su identidad es la que indica qué
 * se está pidiendo. El estado «cargando» se deduce de comparar lo último que terminó con lo
 * que se pide ahora, así el efecto nunca cambia el estado de forma síncrona.
 */
export function useLoad<T>(load: () => Promise<T>): LoadState<T> {
  const [version, setVersion] = useState(0);
  const [settled, setSettled] = useState<Settled<T> | null>(null);

  useEffect(() => {
    // Si la pantalla cambia de datos o se desmonta antes de la respuesta, esta se descarta.
    let active = true;
    load().then(
      (data) => {
        if (active) {
          setSettled({ source: load, version, data, error: null });
        }
      },
      (error: unknown) => {
        if (active) {
          setSettled({ source: load, version, data: null, error: toApiError(error) });
        }
      },
    );
    return () => {
      active = false;
    };
  }, [load, version]);

  const reload = useCallback(() => {
    setVersion((current) => current + 1);
  }, []);

  const replace = useCallback(
    (data: T) => {
      setSettled({ source: load, version, data, error: null });
    },
    [load, version],
  );

  const sameSource = settled !== null && settled.source === load;
  const current = sameSource && settled.version === version ? settled : null;
  return {
    data: sameSource ? settled.data : null,
    error: current?.error ?? null,
    loading: current === null,
    reload,
    replace,
  };
}

import { useCallback, useEffect, useState } from "react";

import { type ApiError, toApiError } from "../lib/api";
import type { Page } from "../lib/types";

/** Función que pide una página de la lista. El cursor vacío pide la primera. */
export type PageFetcher<T> = (cursor: string) => Promise<Page<T>>;

/** Lo cargado hasta ahora de una lista, con la función y la vuelta que lo produjeron. */
interface ListState<T> {
  source: PageFetcher<T>;
  version: number;
  items: T[];
  nextCursor: string;
  error: ApiError | null;
  loadingMore: boolean;
  moreError: ApiError | null;
}

/** Lo que entrega usePagedList a la pantalla. */
export interface PagedList<T> {
  /** Elementos cargados hasta ahora. Se conservan mientras se vuelve a cargar. */
  items: T[];
  /** Se está cargando la primera página. */
  loading: boolean;
  /** Error al cargar la primera página. */
  error: ApiError | null;
  /** Quedan más páginas por pedir. */
  hasMore: boolean;
  /** Se está cargando la página siguiente. */
  loadingMore: boolean;
  /** Error al cargar la página siguiente. */
  moreError: ApiError | null;
  /** Pide la página siguiente y la agrega al final. */
  loadMore: () => void;
  /** Vuelve a cargar la lista desde la primera página. */
  reload: () => void;
  /** Cambia los elementos sin ir al servidor, por ejemplo tras modificar uno. */
  updateItems: (change: (items: T[]) => T[]) => void;
}

/**
 * Carga una lista paginada por cursor: la primera página al montar la pantalla y cada vez
 * que cambia la función (porque cambiaron los filtros), y las siguientes a petición.
 *
 * La función debe ser estable (creada con useCallback). Igual que en useLoad, el estado
 * «cargando» se deduce de comparar lo último que terminó con lo que se pide ahora.
 */
export function usePagedList<T>(fetchPage: PageFetcher<T>): PagedList<T> {
  const [version, setVersion] = useState(0);
  const [state, setState] = useState<ListState<T> | null>(null);

  useEffect(() => {
    let active = true;
    const settle = (page: Page<T>, error: ApiError | null) => {
      if (active) {
        setState({
          source: fetchPage,
          version,
          items: page.items,
          nextCursor: page.next_cursor,
          error,
          loadingMore: false,
          moreError: null,
        });
      }
    };
    fetchPage("").then(
      (page) => settle(page, null),
      (error: unknown) => settle({ items: [], next_cursor: "" }, toApiError(error)),
    );
    return () => {
      active = false;
    };
  }, [fetchPage, version]);

  const sameSource = state !== null && state.source === fetchPage;
  const current = sameSource && state.version === version ? state : null;

  /** Aplica un cambio al estado solo si sigue siendo el de esta lista y esta vuelta. */
  const change = useCallback(
    (update: (list: ListState<T>) => ListState<T>) => {
      setState((previous) => {
        if (previous === null || previous.source !== fetchPage || previous.version !== version) {
          return previous;
        }
        return update(previous);
      });
    },
    [fetchPage, version],
  );

  const loadMore = useCallback(() => {
    if (current === null || current.nextCursor === "" || current.loadingMore) {
      return;
    }
    change((list) => ({ ...list, loadingMore: true, moreError: null }));
    fetchPage(current.nextCursor).then(
      (page) => {
        change((list) => ({
          ...list,
          items: [...list.items, ...page.items],
          nextCursor: page.next_cursor,
          loadingMore: false,
        }));
      },
      (error: unknown) => {
        change((list) => ({ ...list, loadingMore: false, moreError: toApiError(error) }));
      },
    );
  }, [change, current, fetchPage]);

  const reload = useCallback(() => {
    setVersion((value) => value + 1);
  }, []);

  const updateItems = useCallback(
    (update: (items: T[]) => T[]) => {
      change((list) => ({ ...list, items: update(list.items) }));
    },
    [change],
  );

  return {
    items: sameSource ? state.items : [],
    loading: current === null,
    error: current?.error ?? null,
    hasMore: current !== null && current.nextCursor !== "",
    loadingMore: current?.loadingMore ?? false,
    moreError: current?.moreError ?? null,
    loadMore,
    reload,
    updateItems,
  };
}

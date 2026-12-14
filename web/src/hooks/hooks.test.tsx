// Pruebas de los hooks de carga de datos y de envío de formularios.

import { act, renderHook, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ApiError } from "../lib/api";
import type { Page } from "../lib/types";
import { useLoad } from "./useLoad";
import { usePagedList } from "./usePagedList";
import { useSubmit } from "./useSubmit";

/** Promesa que la prueba resuelve o rechaza cuando quiere. */
interface Deferred<T> {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (error: unknown) => void;
}

/** Crea una promesa controlada por la prueba. */
function deferred<T>(): Deferred<T> {
  let resolve: (value: T) => void = () => undefined;
  let reject: (error: unknown) => void = () => undefined;
  const promise = new Promise<T>((onResolve, onReject) => {
    resolve = onResolve;
    reject = onReject;
  });
  return { promise, resolve, reject };
}

/** Error de la API para las pruebas. */
function failure(message: string): ApiError {
  return new ApiError({ status: 500, code: "internal_error", message });
}

describe("useLoad", () => {
  it("carga al montar y entrega los datos", async () => {
    const load = vi.fn(async () => "datos");
    const { result } = renderHook(() => useLoad(load));

    expect(result.current.loading).toBe(true);
    expect(result.current.data).toBeNull();

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.data).toBe("datos");
    expect(result.current.error).toBeNull();
  });

  it("entrega el error y deja reintentar", async () => {
    const load = vi
      .fn<() => Promise<string>>()
      .mockRejectedValueOnce(failure("Falló la carga."))
      .mockResolvedValueOnce("datos");
    const { result } = renderHook(() => useLoad(load));

    await waitFor(() => expect(result.current.error?.message).toBe("Falló la carga."));
    expect(result.current.data).toBeNull();

    act(() => result.current.reload());

    await waitFor(() => expect(result.current.data).toBe("datos"));
    expect(result.current.error).toBeNull();
  });

  it("al recargar conserva los datos anteriores mientras llegan los nuevos", async () => {
    const second = deferred<string>();
    const load = vi
      .fn<() => Promise<string>>()
      .mockResolvedValueOnce("primero")
      .mockReturnValueOnce(second.promise);
    const { result } = renderHook(() => useLoad(load));
    await waitFor(() => expect(result.current.data).toBe("primero"));

    act(() => result.current.reload());

    expect(result.current.loading).toBe(true);
    expect(result.current.data).toBe("primero");

    await act(async () => second.resolve("segundo"));
    expect(result.current.data).toBe("segundo");
    expect(result.current.loading).toBe(false);
  });

  it("descarta la respuesta de una carga que ya no es la actual", async () => {
    const slow = deferred<string>();
    const loadSlow = () => slow.promise;
    const loadFast = async () => "actual";
    const { result, rerender } = renderHook(({ load }) => useLoad(load), {
      initialProps: { load: loadSlow },
    });

    rerender({ load: loadFast });
    await waitFor(() => expect(result.current.data).toBe("actual"));

    await act(async () => slow.resolve("vieja"));
    expect(result.current.data).toBe("actual");
  });

  it("al cambiar de fuente no muestra los datos de la anterior", async () => {
    const pending = deferred<string>();
    const loadFirst = async () => "de la primera";
    const loadSecond = () => pending.promise;
    const { result, rerender } = renderHook(({ load }) => useLoad(load), {
      initialProps: { load: loadFirst },
    });
    await waitFor(() => expect(result.current.data).toBe("de la primera"));

    rerender({ load: loadSecond });

    expect(result.current.loading).toBe(true);
    expect(result.current.data).toBeNull();
  });

  it("permite sustituir los datos sin ir al servidor", async () => {
    const load = vi.fn(async () => "del servidor");
    const { result } = renderHook(() => useLoad(load));
    await waitFor(() => expect(result.current.data).toBe("del servidor"));

    act(() => result.current.replace("local"));

    expect(result.current.data).toBe("local");
    expect(load).toHaveBeenCalledTimes(1);
  });
});

describe("usePagedList", () => {
  /** Arma una página de textos. */
  const page = (items: string[], next: string): Page<string> => ({ items, next_cursor: next });

  it("carga la primera página y agrega las siguientes a petición", async () => {
    const fetchPage = vi.fn(async (cursor: string) =>
      cursor === "" ? page(["a", "b"], "c2") : page(["c"], ""),
    );
    const { result } = renderHook(() => usePagedList(fetchPage));

    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.items).toEqual(["a", "b"]);
    expect(result.current.hasMore).toBe(true);

    act(() => result.current.loadMore());
    await waitFor(() => expect(result.current.items).toEqual(["a", "b", "c"]));

    expect(result.current.hasMore).toBe(false);
    expect(fetchPage).toHaveBeenLastCalledWith("c2");
  });

  it("no pide dos veces la misma página si se pulsa dos veces", async () => {
    const more = deferred<Page<string>>();
    const fetchPage = vi.fn((cursor: string) =>
      cursor === "" ? Promise.resolve(page(["a"], "c2")) : more.promise,
    );
    const { result } = renderHook(() => usePagedList(fetchPage));
    await waitFor(() => expect(result.current.hasMore).toBe(true));

    act(() => result.current.loadMore());
    expect(result.current.loadingMore).toBe(true);
    act(() => result.current.loadMore());

    await act(async () => more.resolve(page(["b"], "")));
    expect(result.current.items).toEqual(["a", "b"]);
    expect(fetchPage).toHaveBeenCalledTimes(2);
  });

  it("si la página siguiente falla, conserva lo cargado y deja reintentar", async () => {
    const fetchPage = vi
      .fn<(cursor: string) => Promise<Page<string>>>()
      .mockResolvedValueOnce(page(["a"], "c2"))
      .mockRejectedValueOnce(failure("Falló la página."))
      .mockResolvedValueOnce(page(["b"], ""));
    const { result } = renderHook(() => usePagedList(fetchPage));
    await waitFor(() => expect(result.current.hasMore).toBe(true));

    act(() => result.current.loadMore());
    await waitFor(() => expect(result.current.moreError?.message).toBe("Falló la página."));
    expect(result.current.items).toEqual(["a"]);
    expect(result.current.hasMore).toBe(true);

    act(() => result.current.loadMore());
    await waitFor(() => expect(result.current.items).toEqual(["a", "b"]));
    expect(result.current.moreError).toBeNull();
  });

  it("al cambiar los filtros empieza de nuevo y descarta la página que venía en camino", async () => {
    const stale = deferred<Page<string>>();
    const first = vi.fn((cursor: string) =>
      cursor === "" ? Promise.resolve(page(["viejo"], "c2")) : stale.promise,
    );
    const second = vi.fn(async () => page(["nuevo"], ""));
    const { result, rerender } = renderHook(({ fetchPage }) => usePagedList(fetchPage), {
      initialProps: { fetchPage: first as (cursor: string) => Promise<Page<string>> },
    });
    await waitFor(() => expect(result.current.hasMore).toBe(true));

    act(() => result.current.loadMore());
    rerender({ fetchPage: second });
    await waitFor(() => expect(result.current.items).toEqual(["nuevo"]));

    await act(async () => stale.resolve(page(["tardío"], "")));
    expect(result.current.items).toEqual(["nuevo"]);
  });

  it("entrega el error de la primera página y deja recargar", async () => {
    const fetchPage = vi
      .fn<(cursor: string) => Promise<Page<string>>>()
      .mockRejectedValueOnce(failure("Falló la lista."))
      .mockResolvedValueOnce(page(["a"], ""));
    const { result } = renderHook(() => usePagedList(fetchPage));

    await waitFor(() => expect(result.current.error?.message).toBe("Falló la lista."));
    expect(result.current.items).toEqual([]);

    act(() => result.current.reload());
    await waitFor(() => expect(result.current.items).toEqual(["a"]));
    expect(result.current.error).toBeNull();
  });

  it("permite cambiar un elemento sin volver a pedir la lista", async () => {
    const fetchPage = vi.fn(async () => page(["a", "b"], ""));
    const { result } = renderHook(() => usePagedList(fetchPage));
    await waitFor(() => expect(result.current.items).toEqual(["a", "b"]));

    act(() => result.current.updateItems((items) => items.map((item) => item.toUpperCase())));

    expect(result.current.items).toEqual(["A", "B"]);
    expect(fetchPage).toHaveBeenCalledTimes(1);
  });
});

describe("useSubmit", () => {
  it("marca la operación en curso y dice si terminó bien", async () => {
    const task = deferred<void>();
    const { result } = renderHook(() => useSubmit());

    let outcome: Promise<boolean> = Promise.resolve(false);
    act(() => {
      outcome = result.current.run(() => task.promise);
    });
    expect(result.current.busy).toBe(true);

    await act(async () => task.resolve());
    expect(await outcome).toBe(true);
    expect(result.current.busy).toBe(false);
    expect(result.current.error).toBeNull();
  });

  it("guarda el error y los mensajes por campo", async () => {
    const error = new ApiError({
      status: 400,
      code: "validation_failed",
      message: "Revisa los datos marcados.",
      fields: { name: "Escribe el nombre." },
    });
    const { result } = renderHook(() => useSubmit());

    let ok = true;
    await act(async () => {
      ok = await result.current.run(() => Promise.reject(error));
    });

    expect(ok).toBe(false);
    expect(result.current.error).toBe(error);
    expect(result.current.fields).toEqual({ name: "Escribe el nombre." });
    expect(result.current.busy).toBe(false);
  });

  it("ignora un segundo envío mientras el primero sigue en curso", async () => {
    const task = deferred<void>();
    const work = vi.fn(() => task.promise);
    const { result } = renderHook(() => useSubmit());

    let second = true;
    await act(async () => {
      void result.current.run(work);
      second = await result.current.run(work);
    });

    expect(second).toBe(false);
    expect(work).toHaveBeenCalledTimes(1);
    await act(async () => task.resolve());
  });

  it("no muestra el error que ya atendió quien lo intercepta", async () => {
    const intercept = vi.fn((error: ApiError) => error.code === "account_locked");
    const { result } = renderHook(() => useSubmit(intercept));
    const locked = new ApiError({ status: 429, code: "account_locked", message: "Bloqueada." });

    await act(async () => {
      await result.current.run(() => Promise.reject(locked));
    });
    expect(intercept).toHaveBeenCalledWith(locked);
    expect(result.current.error).toBeNull();

    await act(async () => {
      await result.current.run(() => Promise.reject(failure("Otro error.")));
    });
    expect(result.current.error?.message).toBe("Otro error.");
  });

  it("marca campos sin ir al servidor y deja limpiar el error", () => {
    const { result } = renderHook(() => useSubmit());

    act(() => result.current.fail({ confirmation: "Las contraseñas no coinciden." }));
    expect(result.current.fields).toEqual({ confirmation: "Las contraseñas no coinciden." });
    expect(result.current.error?.code).toBe("validation_failed");

    act(() => result.current.clear());
    expect(result.current.error).toBeNull();
    expect(result.current.fields).toEqual({});
  });
});

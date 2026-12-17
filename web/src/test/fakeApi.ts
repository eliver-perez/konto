// API simulada para las pruebas: sustituye fetch por una tabla de respuestas y anota cada
// llamada, para comprobar qué mandó el frontend. No usa datos reales.

import { vi } from "vitest";

/** Una llamada que el código probado hizo a la API. */
export interface ApiCall {
  method: string;
  /** Ruta sin el prefijo /api/v1 y sin la consulta. */
  path: string;
  /** Parámetros de la consulta. */
  query: URLSearchParams;
  /** Cuerpo JSON ya interpretado, el FormData de una subida, o undefined si no mandó cuerpo. */
  body: unknown;
  headers: Headers;
}

/** Respuesta simulada. Sin estado es 200; con estado 204 no lleva cuerpo. */
export interface FakeResponse {
  status?: number;
  body?: unknown;
}

/** Respuesta fija, o función que la arma a partir de la llamada. */
export type FakeRoute = FakeResponse | ((call: ApiCall) => FakeResponse);

/** Lo que entrega fakeApi a la prueba. */
export interface FakeApi {
  /** Todas las llamadas, en orden. */
  calls: ApiCall[];
  /** Define o cambia la respuesta de una ruta, por ejemplo "POST /auth/login". */
  on: (route: string, response: FakeRoute) => void;
  /** Llamadas hechas a una ruta. */
  callsTo: (route: string) => ApiCall[];
  /** Última llamada a una ruta. Falla si no hubo ninguna. */
  lastCall: (route: string) => ApiCall;
}

/**
 * Rutas que la aplicación pide por su cuenta en cuanto hay sesión, con la respuesta más
 * simple: un usuario sin espacios. Así cada prueba declara solo lo que le importa; la que
 * prueba los espacios pone su propia respuesta.
 */
const DEFAULT_ROUTES: Record<string, FakeRoute> = {
  "GET /spaces": { body: { spaces: [], last_space_id: "" } },
};

/** Arma una respuesta de error con el formato único de la API. */
export function apiError(
  status: number,
  code: string,
  message: string,
  extra: Record<string, unknown> = {},
): FakeResponse {
  return { status, body: { error: { code, message, ...extra } } };
}

/**
 * Sustituye fetch por una API simulada. Las rutas se escriben como "MÉTODO /ruta", sin el
 * prefijo /api/v1. Una ruta que no está en la tabla responde 404, igual que el servidor,
 * salvo las de DEFAULT_ROUTES.
 */
export function fakeApi(routes: Record<string, FakeRoute> = {}): FakeApi {
  const table = new Map(Object.entries({ ...DEFAULT_ROUTES, ...routes }));
  const calls: ApiCall[] = [];

  const fakeFetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = new URL(String(input), "http://localhost");
    const method = init?.method ?? "GET";
    const call: ApiCall = {
      method,
      path: url.pathname.replace(/^\/api\/v1/, ""),
      query: url.searchParams,
      body:
        typeof init?.body === "string"
          ? (JSON.parse(init.body) as unknown)
          : init?.body instanceof FormData
            ? init.body
            : undefined,
      headers: new Headers(init?.headers),
    };
    calls.push(call);

    const route = table.get(`${method} ${call.path}`);
    const response =
      route === undefined
        ? apiError(404, "not_found", "No se encontró el elemento.")
        : typeof route === "function"
          ? route(call)
          : route;
    const status = response.status ?? 200;
    if (status === 204) {
      return new Response(null, { status });
    }
    return new Response(JSON.stringify(response.body ?? {}), {
      status,
      headers: { "Content-Type": "application/json; charset=utf-8" },
    });
  };
  vi.stubGlobal("fetch", fakeFetch);

  const callsTo = (route: string) =>
    calls.filter((call) => `${call.method} ${call.path}` === route);
  return {
    calls,
    on: (route, response) => {
      table.set(route, response);
    },
    callsTo,
    lastCall: (route) => {
      const last = callsTo(route).at(-1);
      if (last === undefined) {
        throw new Error(`no hubo llamadas a ${route}`);
      }
      return last;
    },
  };
}

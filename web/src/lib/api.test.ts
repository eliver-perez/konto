import { describe, expect, it, vi } from "vitest";

import { apiError, fakeApi } from "../test/fakeApi";
import {
  ApiError,
  type ApiFailure,
  NETWORK_ERROR,
  onApiFailure,
  queryString,
  request,
  setCsrfToken,
  toApiError,
  UNEXPECTED_RESPONSE,
} from "./api";

describe("request", () => {
  it("manda el cuerpo como JSON y el token CSRF al modificar datos", async () => {
    const api = fakeApi({ "POST /admin/clients": { status: 201, body: { id: "c-1" } } });
    setCsrfToken("token-de-prueba");

    const result = await request<{ id: string }>("POST", "/admin/clients", { name: "Ejemplo" });

    expect(result).toEqual({ id: "c-1" });
    const call = api.lastCall("POST /admin/clients");
    expect(call.headers.get("X-CSRF-Token")).toBe("token-de-prueba");
    expect(call.headers.get("Content-Type")).toBe("application/json");
    expect(call.body).toEqual({ name: "Ejemplo" });
  });

  it("no manda el token CSRF en las lecturas", async () => {
    const api = fakeApi({ "GET /account": { body: { two_factor_enabled: false } } });
    setCsrfToken("token-de-prueba");

    await request("GET", "/account");

    const call = api.lastCall("GET /account");
    expect(call.headers.get("X-CSRF-Token")).toBeNull();
    expect(call.headers.get("Content-Type")).toBeNull();
  });

  it("manda las cookies solo al mismo origen", async () => {
    const spy = vi.fn(async () => new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", spy);

    await request("POST", "/auth/logout");

    expect(spy).toHaveBeenCalledWith(
      "/api/v1/auth/logout",
      expect.objectContaining({ credentials: "same-origin", method: "POST" }),
    );
  });

  it("devuelve undefined en las respuestas sin contenido", async () => {
    fakeApi({ "POST /auth/logout": { status: 204 } });
    await expect(request("POST", "/auth/logout")).resolves.toBeUndefined();
  });

  it("convierte los errores de la API en ApiError con su código y su mensaje", async () => {
    fakeApi({
      "POST /auth/login": apiError(429, "account_locked", "Tu cuenta está bloqueada.", {
        retry_after: 900,
      }),
    });

    const failure = await request("POST", "/auth/login", {}).catch((error: unknown) => error);

    expect(failure).toBeInstanceOf(ApiError);
    expect(failure).toMatchObject({
      status: 429,
      code: "account_locked",
      message: "Tu cuenta está bloqueada.",
      retryAfter: 900,
      sessionClosed: false,
    });
  });

  it("distingue el bloqueo que además cerró la sesión", async () => {
    fakeApi({
      "POST /account/password": apiError(429, "account_locked", "Tu cuenta está bloqueada.", {
        retry_after: 900,
        session_closed: true,
      }),
      "POST /account/2fa/disable": apiError(429, "account_locked", "Tu cuenta está bloqueada.", {
        retry_after: 900,
        session_closed: "sí",
      }),
    });

    const closed = toApiError(
      await request("POST", "/account/password", {}).catch((error: unknown) => error),
    );
    const malformed = toApiError(
      await request("POST", "/account/2fa/disable", {}).catch((error: unknown) => error),
    );

    expect(closed.sessionClosed).toBe(true);
    // Solo vale el valor true: cualquier otra cosa no cierra la sesión en el navegador.
    expect(malformed.sessionClosed).toBe(false);
  });

  it("entrega los mensajes por campo de los errores de validación", async () => {
    fakeApi({
      "POST /admin/clients": apiError(400, "validation_failed", "Revisa los datos marcados.", {
        fields: {
          name: "Escribe el nombre del cliente.",
          owner_email: "Escribe un correo válido.",
        },
      }),
    });

    const failure = toApiError(
      await request("POST", "/admin/clients", {}).catch((error: unknown) => error),
    );

    expect(failure.fields).toEqual({
      name: "Escribe el nombre del cliente.",
      owner_email: "Escribe un correo válido.",
    });
  });

  it("conserva la referencia de la petición en las fallas internas", async () => {
    fakeApi({
      "GET /account": apiError(500, "internal_error", "Ocurrió un error inesperado.", {
        request_id: "abc123",
      }),
    });

    const failure = toApiError(await request("GET", "/account").catch((error: unknown) => error));

    expect(failure.requestId).toBe("abc123");
  });

  it("avisa a quien escucha de cada petición que el servidor rechaza", async () => {
    const api = fakeApi({
      "GET /account": apiError(401, "not_authenticated", "Inicia sesión para continuar."),
      "GET /spaces": { body: { spaces: [], last_space_id: "" } },
    });
    const listener = vi.fn();
    const stop = onApiFailure(listener);

    await request("GET", "/spaces");
    expect(listener).not.toHaveBeenCalled();

    await request("GET", "/account").catch(() => undefined);
    expect(listener).toHaveBeenCalledTimes(1);
    const failure = listener.mock.calls[0]?.[0] as ApiFailure;
    expect(failure.method).toBe("GET");
    expect(failure.path).toBe("/account");
    expect(failure.error.code).toBe("not_authenticated");

    stop();
    await request("GET", "/account").catch(() => undefined);
    expect(listener).toHaveBeenCalledTimes(1);
    expect(api.calls).toHaveLength(3);
  });

  it("no avisa de un error cuando no hubo respuesta del servidor", async () => {
    vi.stubGlobal("fetch", () => Promise.reject(new TypeError("Failed to fetch")));
    const listener = vi.fn();
    const stop = onApiFailure(listener);

    await request("GET", "/account").catch(() => undefined);

    expect(listener).not.toHaveBeenCalled();
    stop();
  });

  it("manda las peticiones PUT con su cuerpo y el token CSRF", async () => {
    const api = fakeApi({ "PUT /spaces/e-1/members/u-1": { body: { role: "editor" } } });
    setCsrfToken("csrf-de-prueba");

    await request("PUT", "/spaces/e-1/members/u-1", { role: "editor" });

    const call = api.lastCall("PUT /spaces/e-1/members/u-1");
    expect(call.body).toEqual({ role: "editor" });
    expect(call.headers.get("X-CSRF-Token")).toBe("csrf-de-prueba");
  });

  it("explica en español cuando no hay conexión con el servidor", async () => {
    vi.stubGlobal("fetch", () => Promise.reject(new TypeError("Failed to fetch")));

    const failure = toApiError(await request("GET", "/account").catch((error: unknown) => error));

    expect(failure.code).toBe(NETWORK_ERROR);
    expect(failure.status).toBe(0);
    expect(failure.message).toContain("No se pudo conectar");
  });

  it("no confunde con un error de la API una respuesta que no lo es", async () => {
    vi.stubGlobal(
      "fetch",
      async () =>
        new Response("<html>Bad Gateway</html>", {
          status: 502,
          headers: { "Content-Type": "text/html" },
        }),
    );

    const failure = toApiError(await request("GET", "/account").catch((error: unknown) => error));

    expect(failure.code).toBe(UNEXPECTED_RESPONSE);
    expect(failure.status).toBe(502);
    expect(failure.message).not.toContain("Bad Gateway");
  });
});

describe("toApiError", () => {
  it("deja pasar los ApiError y envuelve lo demás con un mensaje genérico", () => {
    const original = new ApiError({ status: 400, code: "conflict", message: "Ya existe." });
    expect(toApiError(original)).toBe(original);
    expect(toApiError(new Error("detalle interno")).message).not.toContain("detalle interno");
  });
});

describe("queryString", () => {
  it("omite los parámetros vacíos y escapa los valores", () => {
    expect(queryString({ q: "", status: "", cursor: "" })).toBe("");
    expect(queryString({ q: "ana pérez", status: "active", cursor: undefined, limit: 20 })).toBe(
      "?q=ana+p%C3%A9rez&status=active&limit=20",
    );
  });
});

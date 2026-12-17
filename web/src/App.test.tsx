// Pruebas del acceso y de las guardias de las rutas, con la aplicación completa y la API
// simulada.

import { fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeAll, describe, expect, it, vi } from "vitest";

import { preloadSections } from "./lazyPages";
import { apiError, fakeApi } from "./test/fakeApi";
import { NO_SESSION, PENDING_SESSION, sessionOf, SUPERADMIN_SESSION } from "./test/fixtures";
import { currentLocation, renderApp } from "./test/render";

// Las secciones se descargan aparte (D-075): se preparan antes para que ese tiempo no cuente en
// las esperas de cada prueba.
beforeAll(preloadSections);

/** Escribe el correo y la contraseña y envía el formulario de inicio de sesión. */
function submitLogin(email: string, password: string): void {
  fireEvent.change(screen.getByLabelText("Correo"), { target: { value: email } });
  fireEvent.change(screen.getByLabelText("Contraseña"), { target: { value: password } });
  fireEvent.click(screen.getByRole("button", { name: "Entrar" }));
}

describe("inicio de sesión", () => {
  it("sin sesión lleva al inicio de sesión", async () => {
    fakeApi({ "GET /auth/session": { body: NO_SESSION } });
    const { container } = renderApp("/");

    expect(await screen.findByRole("heading", { name: "Inicia sesión" })).toBeTruthy();
    expect(currentLocation(container)).toBe("/entrar");
  });

  it("entra con correo y contraseña y usa el token CSRF de la sesión nueva", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: NO_SESSION },
      "POST /auth/login": { body: sessionOf() },
      "POST /auth/logout": { status: 204 },
    });
    const { container } = renderApp("/entrar");
    await screen.findByRole("heading", { name: "Inicia sesión" });

    submitLogin("  ana@ejemplo.test ", "una contraseña larga");

    expect(await screen.findByRole("heading", { name: "Hola, Ana" })).toBeTruthy();
    expect(currentLocation(container)).toBe("/");
    // El correo se recorta; la contraseña viaja tal cual.
    expect(api.lastCall("POST /auth/login").body).toEqual({
      email: "ana@ejemplo.test",
      password: "una contraseña larga",
    });

    // Cerrar sesión manda el token CSRF que llegó con la sesión.
    fireEvent.click(screen.getAllByRole("button", { name: "Cerrar sesión" })[0] as HTMLElement);
    expect(await screen.findByRole("heading", { name: "Inicia sesión" })).toBeTruthy();
    expect(api.lastCall("POST /auth/logout").headers.get("X-CSRF-Token")).toBe("csrf-sesion");
    expect(currentLocation(container)).toBe("/entrar");
  });

  it("muestra el error del servidor y deja corregir", async () => {
    fakeApi({
      "GET /auth/session": { body: NO_SESSION },
      "POST /auth/login": apiError(
        401,
        "invalid_credentials",
        "El correo o la contraseña no son correctos.",
      ),
    });
    const { container } = renderApp("/entrar");
    await screen.findByRole("heading", { name: "Inicia sesión" });

    submitLogin("ana@ejemplo.test", "incorrecta");

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("El correo o la contraseña no son correctos.");
    expect(currentLocation(container)).toBe("/entrar");
    expect(screen.getByRole("button", { name: "Entrar" }).hasAttribute("disabled")).toBe(false);
  });

  it("marca cada campo con el mensaje de validación del servidor", async () => {
    fakeApi({
      "GET /auth/session": { body: NO_SESSION },
      "POST /auth/login": apiError(400, "validation_failed", "Revisa los datos marcados.", {
        fields: { email: "Este dato es obligatorio.", password: "Este dato es obligatorio." },
      }),
    });
    renderApp("/entrar");
    await screen.findByRole("heading", { name: "Inicia sesión" });

    fireEvent.click(screen.getByRole("button", { name: "Entrar" }));

    await screen.findByRole("alert");
    expect(screen.getByLabelText("Correo").getAttribute("aria-invalid")).toBe("true");
    expect(screen.getByLabelText("Contraseña").getAttribute("aria-invalid")).toBe("true");
  });

  it("vuelve a la pantalla que se había pedido antes de entrar", async () => {
    fakeApi({
      "GET /auth/session": { body: NO_SESSION },
      "POST /auth/login": { body: sessionOf() },
      "GET /account": { status: 200, body: {} },
      "GET /account/sessions": { body: { items: [] } },
      "GET /account/trusted-devices": { body: { items: [] } },
    });
    const { container } = renderApp("/cuenta");
    await screen.findByRole("heading", { name: "Inicia sesión" });

    submitLogin("ana@ejemplo.test", "una contraseña larga");

    expect(await screen.findByRole("heading", { name: "Mi cuenta" })).toBeTruthy();
    expect(currentLocation(container)).toBe("/cuenta");
  });

  it("después de cerrar sesión, quien entre empieza en el inicio y no en la pantalla anterior", async () => {
    fakeApi({
      "GET /auth/session": { body: sessionOf() },
      "POST /auth/logout": { status: 204 },
      "POST /auth/login": { body: sessionOf() },
      "GET /account": { status: 200, body: {} },
      "GET /account/sessions": { body: { items: [] } },
      "GET /account/trusted-devices": { body: { items: [] } },
    });
    const { container } = renderApp("/cuenta");
    await screen.findByRole("heading", { name: "Mi cuenta" });

    fireEvent.click(screen.getAllByRole("button", { name: "Cerrar sesión" })[0] as HTMLElement);
    await screen.findByRole("heading", { name: "Inicia sesión" });
    // Quien entre después puede ser otra persona: no se recuerda la pantalla anterior.
    await waitFor(() => expect(currentLocation(container)).toBe("/entrar"));

    submitLogin("ana@ejemplo.test", "una contraseña larga");

    expect(await screen.findByRole("heading", { name: "Hola, Ana" })).toBeTruthy();
    expect(currentLocation(container)).toBe("/");
  });
});

describe("verificación en dos pasos al entrar", () => {
  it("después de la contraseña pide el código y permite recordar el dispositivo", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: NO_SESSION },
      "POST /auth/login": { body: PENDING_SESSION },
      "POST /auth/login/2fa": { body: sessionOf({ two_factor_enabled: true }) },
    });
    const { container } = renderApp("/entrar");
    await screen.findByRole("heading", { name: "Inicia sesión" });

    submitLogin("ana@ejemplo.test", "una contraseña larga");

    expect(await screen.findByRole("heading", { name: "Verificación en dos pasos" })).toBeTruthy();
    expect(currentLocation(container)).toBe("/entrar/verificacion");

    fireEvent.change(screen.getByLabelText("Código"), { target: { value: " 123456 " } });
    fireEvent.click(screen.getByLabelText("Recordar este dispositivo por 90 días"));
    fireEvent.click(screen.getByRole("button", { name: "Verificar" }));

    expect(await screen.findByRole("heading", { name: "Hola, Ana" })).toBeTruthy();
    const call = api.lastCall("POST /auth/login/2fa");
    expect(call.body).toEqual({ code: "123456", remember: true });
    // La sesión a medias trae su propio token CSRF.
    expect(call.headers.get("X-CSRF-Token")).toBe("csrf-pendiente");
  });

  it("con el código pendiente no deja pasar a la aplicación", async () => {
    fakeApi({ "GET /auth/session": { body: PENDING_SESSION } });
    const { container } = renderApp("/cuenta");

    expect(await screen.findByRole("heading", { name: "Verificación en dos pasos" })).toBeTruthy();
    expect(currentLocation(container)).toBe("/entrar/verificacion");
  });

  it("al salir con «Entrar con otra cuenta» ya no se recuerda la pantalla pedida", async () => {
    fakeApi({
      "GET /auth/session": { body: PENDING_SESSION },
      "POST /auth/logout": { status: 204 },
      "POST /auth/login": { body: sessionOf() },
    });
    const { container } = renderApp("/cuenta");
    await screen.findByRole("heading", { name: "Verificación en dos pasos" });

    fireEvent.click(screen.getByRole("button", { name: "Entrar con otra cuenta" }));
    await screen.findByRole("heading", { name: "Inicia sesión" });
    submitLogin("otra@ejemplo.test", "una contraseña larga");

    expect(await screen.findByRole("heading", { name: "Hola, Ana" })).toBeTruthy();
    expect(currentLocation(container)).toBe("/");
  });

  it("un código incorrecto se marca en el campo", async () => {
    fakeApi({
      "GET /auth/session": { body: PENDING_SESSION },
      "POST /auth/login/2fa": apiError(400, "invalid_code", "El código no es correcto.", {
        fields: { code: "El código no es correcto." },
      }),
    });
    renderApp("/entrar/verificacion");
    await screen.findByRole("heading", { name: "Verificación en dos pasos" });

    fireEvent.change(screen.getByLabelText("Código"), { target: { value: "000000" } });
    fireEvent.click(screen.getByRole("button", { name: "Verificar" }));

    await screen.findByRole("alert");
    expect(screen.getByLabelText("Código").getAttribute("aria-invalid")).toBe("true");
  });

  it("si la cuenta se bloquea, vuelve al inicio de sesión con el motivo", async () => {
    fakeApi({
      "GET /auth/session": { body: PENDING_SESSION },
      "POST /auth/login/2fa": apiError(
        429,
        "account_locked",
        "Tu cuenta está bloqueada por varios intentos fallidos.",
        { retry_after: 900, session_closed: true },
      ),
    });
    const { container } = renderApp("/entrar/verificacion");
    await screen.findByRole("heading", { name: "Verificación en dos pasos" });

    fireEvent.change(screen.getByLabelText("Código"), { target: { value: "000000" } });
    fireEvent.click(screen.getByRole("button", { name: "Verificar" }));

    expect(await screen.findByRole("heading", { name: "Inicia sesión" })).toBeTruthy();
    expect(screen.getByText("Tu cuenta está bloqueada por varios intentos fallidos.")).toBeTruthy();
    expect(currentLocation(container)).toBe("/entrar");
  });

  it("permite cambiar a un código de recuperación", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: PENDING_SESSION },
      "POST /auth/login/2fa": { body: sessionOf({ two_factor_enabled: true }) },
    });
    renderApp("/entrar/verificacion");
    await screen.findByRole("heading", { name: "Verificación en dos pasos" });

    fireEvent.click(screen.getByRole("button", { name: "Usar un código de recuperación" }));
    fireEvent.change(screen.getByLabelText("Código de recuperación"), {
      target: { value: "abcd-efgh-jkmn-pqrs" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Verificar" }));

    await screen.findByRole("heading", { name: "Hola, Ana" });
    expect(api.lastCall("POST /auth/login/2fa").body).toEqual({
      code: "abcd-efgh-jkmn-pqrs",
      remember: false,
    });
  });
});

describe("guardias", () => {
  it("quien ya entró no ve el inicio de sesión", async () => {
    fakeApi({ "GET /auth/session": { body: sessionOf() } });
    const { container } = renderApp("/entrar");

    expect(await screen.findByRole("heading", { name: "Hola, Ana" })).toBeTruthy();
    expect(currentLocation(container)).toBe("/");
  });

  it("quien debe activar la verificación en dos pasos no ve otra cosa hasta hacerlo", async () => {
    fakeApi({
      "GET /auth/session": {
        body: sessionOf({ two_factor_required: true }, { must_enable_two_factor: true }),
      },
    });
    renderApp("/cuenta");

    expect(
      await screen.findByRole("heading", { name: "Activa la verificación en dos pasos" }),
    ).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "Mi cuenta" })).toBeNull();
    expect(screen.queryByRole("navigation")).toBeNull();
  });

  it("el panel no existe para quien no es superadministrador", async () => {
    const api = fakeApi({ "GET /auth/session": { body: sessionOf() } });
    renderApp("/admin/clientes");

    expect(await screen.findByRole("heading", { name: "Página no encontrada" })).toBeTruthy();
    expect(screen.queryByText("Panel de administración")).toBeNull();
    expect(api.callsTo("GET /admin/clients")).toHaveLength(0);
  });

  it("el superadministrador entra al panel y ve los clientes", async () => {
    fakeApi({
      "GET /auth/session": { body: SUPERADMIN_SESSION },
      "GET /admin/clients": { body: { items: [], next_cursor: "" } },
    });
    const { container } = renderApp("/admin");

    expect(await screen.findByRole("heading", { name: "Panel de administración" })).toBeTruthy();
    await waitFor(() => expect(currentLocation(container)).toBe("/admin/clientes"));
    expect(await screen.findByText("No hay clientes que coincidan con la búsqueda.")).toBeTruthy();
  });

  it("el superadministrador sin cliente ve solo el panel", async () => {
    const panelOnly = { ...SUPERADMIN_SESSION, client: null };
    fakeApi({
      "GET /auth/session": { body: panelOnly },
      "GET /admin/clients": { body: { items: [], next_cursor: "" } },
    });
    const { container } = renderApp("/");

    expect(await screen.findByRole("heading", { name: "Panel de administración" })).toBeTruthy();
    await waitFor(() => expect(currentLocation(container)).toBe("/admin/clientes"));
    // La navegación no ofrece Inicio, finanzas ni selector de espacio: solo el panel y su cuenta.
    for (const name of ["Inicio", "Movimientos", "Capturar", "Tarjetas", "Cuentas", "Ingresos"]) {
      expect(screen.queryByRole("link", { name })).toBeNull();
    }
    expect(screen.getAllByRole("link", { name: "Panel" }).length).toBeGreaterThan(0);
    expect(screen.getAllByRole("link", { name: "Mi cuenta" }).length).toBeGreaterThan(0);
    expect(screen.queryByRole("combobox", { name: /espacio/i })).toBeNull();
  });

  it("las rutas de espacio y finanzas llevan al panel al superadministrador sin cliente", async () => {
    for (const path of [
      "/movimientos",
      "/tarjetas/a-oro",
      "/capturar",
      "/espacio/miembros",
      "/cliente",
    ]) {
      fakeApi({
        "GET /auth/session": { body: { ...SUPERADMIN_SESSION, client: null } },
        "GET /admin/clients": { body: { items: [], next_cursor: "" } },
      });
      const { container, unmount } = renderApp(path);

      await waitFor(() => expect(currentLocation(container)).toBe("/admin/clientes"));
      unmount();
    }
  });

  it("el superadministrador sin cliente conserva Mi cuenta", async () => {
    fakeApi({ "GET /auth/session": { body: { ...SUPERADMIN_SESSION, client: null } } });
    const { container } = renderApp("/cuenta");

    expect(await screen.findByRole("heading", { name: "Mi cuenta" })).toBeTruthy();
    expect(currentLocation(container)).toBe("/cuenta");
  });

  it("el superadministrador titular de un cliente sigue viendo todo", async () => {
    fakeApi({
      "GET /auth/session": {
        body: sessionOf({ ...SUPERADMIN_SESSION.user, is_client_owner: true }),
      },
    });
    const { container } = renderApp("/");

    expect(await screen.findByRole("heading", { name: "Hola, Admin" })).toBeTruthy();
    expect(currentLocation(container)).toBe("/");
    expect(screen.getAllByRole("link", { name: "Movimientos" }).length).toBeGreaterThan(0);
    expect(screen.getAllByRole("link", { name: "Panel" }).length).toBeGreaterThan(0);
  });

  it("las pantallas de finanzas piden un espacio abierto", async () => {
    fakeApi({ "GET /auth/session": { body: sessionOf() } });
    renderApp("/movimientos");

    // Sin espacios no hay lista que mostrar: se explica qué hacer.
    expect(await screen.findByText(/no tiene espacios|no tienes acceso/)).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "Movimientos" })).toBeNull();
  });

  it("al cambiar de pantalla la página regresa al inicio", async () => {
    fakeApi({ "GET /auth/session": { body: sessionOf() } });
    renderApp("/");
    await screen.findByRole("heading", { name: "Hola, Ana" });
    const scrollTo = vi.spyOn(window, "scrollTo");

    fireEvent.click(screen.getAllByRole("link", { name: "Movimientos" })[0] as HTMLElement);

    expect(await screen.findByText(/no tiene espacios|no tienes acceso/)).toBeTruthy();
    expect(scrollTo).toHaveBeenCalledWith(0, 0);
    scrollTo.mockRestore();
  });

  it("una dirección desconocida muestra la página de no encontrado", async () => {
    fakeApi({ "GET /auth/session": { body: sessionOf() } });
    renderApp("/no-existe");

    expect(await screen.findByRole("heading", { name: "Página no encontrada" })).toBeTruthy();
  });
});

describe("sesión", () => {
  it("si el servidor no responde al abrir, ofrece reintentar", async () => {
    const api = fakeApi({
      "GET /auth/session": apiError(503, "unavailable", "El servicio no está disponible."),
    });
    renderApp("/");

    expect((await screen.findByRole("alert")).textContent).toContain(
      "El servicio no está disponible.",
    );

    api.on("GET /auth/session", { body: NO_SESSION });
    fireEvent.click(screen.getByRole("button", { name: "Reintentar" }));

    expect(await screen.findByRole("heading", { name: "Inicia sesión" })).toBeTruthy();
  });

  it("cuando la sesión termina en el servidor, vuelve al inicio de sesión y lo explica", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: sessionOf() },
      "GET /account": apiError(401, "not_authenticated", "Inicia sesión para continuar."),
      "GET /account/sessions": { body: { items: [] } },
      "GET /account/trusted-devices": { body: { items: [] } },
    });
    // A partir de la segunda consulta, el servidor dice que ya no hay sesión.
    let sessionChecks = 0;
    api.on("GET /auth/session", () => {
      sessionChecks += 1;
      return { body: sessionChecks === 1 ? sessionOf() : NO_SESSION };
    });
    const { container } = renderApp("/cuenta");

    expect(await screen.findByRole("heading", { name: "Inicia sesión" })).toBeTruthy();
    expect(screen.getByText("Tu sesión terminó. Inicia sesión de nuevo.")).toBeTruthy();
    expect(currentLocation(container)).toBe("/entrar");
  });
});

// Pruebas de las pantallas que se abren con un enlace de correo (invitación y
// restablecimiento) y de «¿Olvidaste tu contraseña?».

import { fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeAll, describe, expect, it } from "vitest";

import { preloadSections } from "../lazyPages";
import { apiError, fakeApi } from "../test/fakeApi";
import { NO_SESSION, sessionOf } from "../test/fixtures";
import { currentLocation, renderApp } from "../test/render";

// Las secciones se descargan aparte (D-075): se preparan antes para que ese tiempo no cuente en
// las esperas de cada prueba.
beforeAll(preloadSections);

const INVITATION = { kind: "invitation", email: "ana@ejemplo.test", name: "Ana Ejemplo" };
const RESET = { kind: "password_reset", email: "ana@ejemplo.test", name: "Ana Ejemplo" };
const PASSWORD = "una contraseña larga";

/** Escribe la contraseña nueva y su confirmación. */
function typePasswords(password: string, confirmation: string): void {
  fireEvent.change(screen.getByLabelText("Contraseña nueva"), { target: { value: password } });
  fireEvent.change(screen.getByLabelText("Repite la contraseña"), {
    target: { value: confirmation },
  });
}

describe("aceptar una invitación", () => {
  it("toma el token del enlace, lo quita de la dirección y deja la sesión iniciada", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: NO_SESSION },
      "POST /auth/link/check": { body: INVITATION },
      "POST /auth/invitation/accept": { body: sessionOf() },
    });
    const { container } = renderApp("/invitacion#token=token-de-prueba");

    expect(await screen.findByRole("heading", { name: "Hola, Ana Ejemplo" })).toBeTruthy();
    expect(api.lastCall("POST /auth/link/check").body).toEqual({
      token: "token-de-prueba",
      kind: "invitation",
    });
    // El token ya no está a la vista ni queda en el historial. El enrutador aplica el cambio
    // de dirección como transición, así que puede llegar un instante después del saludo.
    await waitFor(() => expect(currentLocation(container)).toBe("/invitacion"));

    typePasswords(PASSWORD, PASSWORD);
    fireEvent.click(screen.getByRole("button", { name: "Crear mi cuenta" }));

    expect(await screen.findByRole("heading", { name: "Hola, Ana" })).toBeTruthy();
    expect(api.lastCall("POST /auth/invitation/accept").body).toEqual({
      token: "token-de-prueba",
      password: PASSWORD,
    });
    expect(currentLocation(container)).toBe("/");
  });

  it("revisa la contraseña antes de mandarla", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: NO_SESSION },
      "POST /auth/link/check": { body: INVITATION },
    });
    renderApp("/invitacion#token=token-de-prueba");
    await screen.findByRole("heading", { name: "Hola, Ana Ejemplo" });

    typePasswords("corta", "distinta");
    fireEvent.click(screen.getByRole("button", { name: "Crear mi cuenta" }));

    await screen.findByRole("alert");
    expect(screen.getByLabelText("Contraseña nueva").getAttribute("aria-invalid")).toBe("true");
    expect(screen.getByLabelText("Repite la contraseña").getAttribute("aria-invalid")).toBe("true");
    expect(api.callsTo("POST /auth/invitation/accept")).toHaveLength(0);
  });

  it("muestra la regla del servidor cuando rechaza la contraseña", async () => {
    fakeApi({
      "GET /auth/session": { body: NO_SESSION },
      "POST /auth/link/check": { body: INVITATION },
      "POST /auth/invitation/accept": apiError(
        400,
        "validation_failed",
        "Esa contraseña es de las más usadas y fáciles de adivinar. Elige otra.",
        { fields: { password: "Esa contraseña es de las más usadas y fáciles de adivinar." } },
      ),
    });
    renderApp("/invitacion#token=token-de-prueba");
    await screen.findByRole("heading", { name: "Hola, Ana Ejemplo" });

    typePasswords("contraseña1", "contraseña1");
    fireEvent.click(screen.getByRole("button", { name: "Crear mi cuenta" }));

    expect((await screen.findByRole("alert")).textContent).toContain("de las más usadas");
    expect(screen.getByLabelText("Contraseña nueva").getAttribute("aria-invalid")).toBe("true");
  });

  it("explica qué hacer si el enlace ya no sirve", async () => {
    fakeApi({
      "GET /auth/session": { body: NO_SESSION },
      "POST /auth/link/check": apiError(
        400,
        "invalid_link",
        "El enlace no es válido o ya venció. Pide uno nuevo.",
      ),
    });
    renderApp("/invitacion#token=vencido");

    expect((await screen.findByRole("alert")).textContent).toContain("ya venció");
    expect(screen.getByText(/Pide a quien te invitó/)).toBeTruthy();
    expect(screen.queryByLabelText("Contraseña nueva")).toBeNull();
  });

  it("sin token no pregunta al servidor y pide abrir el enlace del correo", async () => {
    const api = fakeApi({ "GET /auth/session": { body: NO_SESSION } });
    renderApp("/invitacion");

    expect((await screen.findByRole("alert")).textContent).toContain(
      "Abre esta página con el enlace que recibiste por correo",
    );
    expect(api.callsTo("POST /auth/link/check")).toHaveLength(0);
  });
});

describe("restablecer la contraseña", () => {
  it("define la contraseña nueva y manda al inicio de sesión, sin iniciar sesión", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: NO_SESSION },
      "POST /auth/link/check": { body: RESET },
      "POST /auth/password/reset": { status: 204 },
    });
    const { container } = renderApp("/restablecer#token=token-de-prueba");

    expect(await screen.findByRole("heading", { name: "Define tu contraseña nueva" })).toBeTruthy();
    expect(api.lastCall("POST /auth/link/check").body).toEqual({
      token: "token-de-prueba",
      kind: "password_reset",
    });

    typePasswords(PASSWORD, PASSWORD);
    fireEvent.click(screen.getByRole("button", { name: "Guardar contraseña" }));

    expect(await screen.findByRole("heading", { name: "Contraseña actualizada" })).toBeTruthy();
    expect(api.lastCall("POST /auth/password/reset").body).toEqual({
      token: "token-de-prueba",
      password: PASSWORD,
    });

    fireEvent.click(screen.getByRole("link", { name: "Iniciar sesión" }));
    await waitFor(() => expect(currentLocation(container)).toBe("/entrar"));
  });

  it("con un enlace vencido ofrece pedir uno nuevo", async () => {
    fakeApi({
      "GET /auth/session": { body: NO_SESSION },
      "POST /auth/link/check": apiError(400, "invalid_link", "El enlace no es válido o ya venció."),
    });
    renderApp("/restablecer#token=vencido");

    await screen.findByRole("alert");
    expect(screen.getByRole("link", { name: "Pedir un enlace nuevo" }).getAttribute("href")).toBe(
      "/recuperar",
    );
  });
});

describe("¿olvidaste tu contraseña?", () => {
  it("pide el correo y responde igual exista o no la cuenta", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: NO_SESSION },
      "POST /auth/password/forgot": { status: 204 },
    });
    renderApp("/recuperar");
    await screen.findByRole("heading", { name: "Recupera tu contraseña" });

    fireEvent.change(screen.getByLabelText("Correo"), { target: { value: " ana@ejemplo.test " } });
    fireEvent.click(screen.getByRole("button", { name: "Enviar enlace" }));

    expect(await screen.findByRole("heading", { name: "Revisa tu correo" })).toBeTruthy();
    expect(screen.getByRole("status").textContent).toContain("Si el correo está registrado");
    expect(api.lastCall("POST /auth/password/forgot").body).toEqual({ email: "ana@ejemplo.test" });
  });

  it("avisa cuando hay demasiados intentos", async () => {
    fakeApi({
      "GET /auth/session": { body: NO_SESSION },
      "POST /auth/password/forgot": apiError(
        429,
        "too_many_attempts",
        "Demasiados intentos desde tu conexión. Espera unos minutos e inténtalo de nuevo.",
      ),
    });
    renderApp("/recuperar");
    await screen.findByRole("heading", { name: "Recupera tu contraseña" });

    fireEvent.change(screen.getByLabelText("Correo"), { target: { value: "ana@ejemplo.test" } });
    fireEvent.click(screen.getByRole("button", { name: "Enviar enlace" }));

    expect((await screen.findByRole("alert")).textContent).toContain("Demasiados intentos");
  });
});

// Pruebas del espacio abierto con la aplicación completa y la API simulada: el selector, lo
// que cada rol ve en la navegación, las guardias de las pantallas de configuración y la
// reacción a lo que el servidor avisa (espacio que ya no está, dos pasos obligatorios).

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeAll, describe, expect, it } from "vitest";

import { preloadSections } from "../lazyPages";
import { apiError, fakeApi } from "../test/fakeApi";
import { memberOf, overviewOf, sessionOf, spaceOf } from "../test/fixtures";
import { currentLocation, renderApp } from "../test/render";

// Las secciones se descargan aparte (D-075): se preparan antes para que ese tiempo no cuente en
// las esperas de cada prueba.
beforeAll(preloadSections);

/** Sesión de Luis: un usuario adicional del cliente, que no es su titular. */
const LUIS_SESSION = sessionOf({
  id: "u-luis",
  name: "Luis Ejemplo",
  email: "luis@ejemplo.test",
  is_client_owner: false,
});

/** «Casa» y «Negocio» como los ve Luis: Titular de la primera y Lector de la segunda. */
const CASA = spaceOf();
const NEGOCIO = spaceOf({ id: "e-negocio", name: "Negocio", role: "viewer" });

/** Devuelve la lista del selector de espacio (hay una en cada barra de navegación). */
function spaceSelect(): HTMLSelectElement {
  return screen.getAllByRole("combobox", { name: "Espacio" })[0] as HTMLSelectElement;
}

/** Cuenta los enlaces con ese nombre que hay a la vista. */
function linkCount(name: string): number {
  return screen.queryAllByRole("link", { name }).length;
}

describe("selector de espacio", () => {
  it("al cambiar de espacio quita los filtros de la dirección y deja el detalle por su lista", async () => {
    fakeApi({
      "GET /auth/session": { body: LUIS_SESSION },
      "GET /spaces": { body: overviewOf([CASA, NEGOCIO], "e-negocio") },
      "POST /spaces/e-casa/select": { status: 204 },
      "POST /spaces/e-negocio/select": { status: 204 },
    });
    const { container } = renderApp("/movimientos/t-viejo?account_id=a-negocio");
    await screen.findAllByRole("combobox", { name: "Espacio" });

    fireEvent.change(spaceSelect(), { target: { value: "e-casa" } });
    await waitFor(() => expect(currentLocation(container)).toBe("/movimientos"));
  });

  it("abre el último espacio usado y muestra el rol que se tiene en él", async () => {
    fakeApi({
      "GET /auth/session": { body: LUIS_SESSION },
      "GET /spaces": { body: overviewOf([CASA, NEGOCIO], "e-negocio") },
    });
    renderApp("/");

    await screen.findByText("Lector");
    expect(spaceSelect().value).toBe("e-negocio");
    // Un Lector no ve la configuración ni la bitácora del espacio.
    expect(linkCount("Configuración del espacio")).toBe(0);
    expect(linkCount("Bitácora")).toBe(0);
    expect(linkCount("Configuración del cliente")).toBe(0);
  });

  it("sin último espacio usado abre el primero de la lista", async () => {
    fakeApi({
      "GET /auth/session": { body: LUIS_SESSION },
      "GET /spaces": { body: overviewOf([CASA, NEGOCIO]) },
    });
    renderApp("/");

    await screen.findByText("Titular");
    expect(spaceSelect().value).toBe("e-casa");
  });

  it("al cambiar de espacio avisa al servidor y la navegación sigue al rol nuevo", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: LUIS_SESSION },
      "GET /spaces": { body: overviewOf([CASA, NEGOCIO], "e-negocio") },
      "POST /spaces/e-casa/select": { status: 204 },
    });
    renderApp("/");
    await screen.findByText("Lector");

    fireEvent.change(spaceSelect(), { target: { value: "e-casa" } });

    await screen.findByText("Titular");
    expect(spaceSelect().value).toBe("e-casa");
    expect(api.callsTo("POST /spaces/e-casa/select")).toHaveLength(1);
    expect(api.lastCall("POST /spaces/e-casa/select").headers.get("X-CSRF-Token")).toBe(
      "csrf-sesion",
    );
    // En «Casa» es Titular: aparecen su configuración y su bitácora.
    expect(linkCount("Configuración del espacio")).toBeGreaterThan(0);
    expect(linkCount("Bitácora")).toBeGreaterThan(0);
  });

  it("en «Más» están los mismos enlaces de configuración que en la barra lateral", async () => {
    fakeApi({
      "GET /auth/session": { body: sessionOf() },
      "GET /spaces": { body: overviewOf([CASA]) },
    });
    renderApp("/mas");

    // La titular del cliente es Titular de «Casa»: ve las tres pantallas de configuración.
    await screen.findByRole("heading", { name: "Más" });
    const menu = within(screen.getByRole("main"));
    for (const name of ["Configuración del espacio", "Bitácora", "Configuración del cliente"]) {
      expect(await menu.findByRole("link", { name })).toBeTruthy();
    }
  });

  it("con un solo espacio muestra su nombre, sin lista para cambiar", async () => {
    fakeApi({
      "GET /auth/session": { body: LUIS_SESSION },
      "GET /spaces": { body: overviewOf([NEGOCIO]) },
    });
    renderApp("/");

    await screen.findByText("Lector");
    expect(screen.queryByRole("combobox", { name: "Espacio" })).toBeNull();
    expect(screen.getAllByText("Negocio").length).toBeGreaterThan(0);
  });

  it("sin espacios, a un usuario adicional le dice quién puede darle acceso", async () => {
    fakeApi({ "GET /auth/session": { body: LUIS_SESSION } });
    renderApp("/");

    expect(await screen.findByText("Todavía no tienes acceso a ningún espacio")).toBeTruthy();
    expect(screen.queryByRole("combobox", { name: "Espacio" })).toBeNull();
  });

  it("sin espacios, a la titular del cliente le dice dónde crear el primero", async () => {
    fakeApi({ "GET /auth/session": { body: sessionOf() } });
    renderApp("/");

    expect(await screen.findByText("Tu cliente todavía no tiene espacios en uso")).toBeTruthy();
    expect(linkCount("Ir a la configuración del cliente")).toBe(1);
    expect(linkCount("Configuración del cliente")).toBeGreaterThan(0);
  });

  it("si los espacios no se pueden leer, lo dice y deja reintentar", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: LUIS_SESSION },
      "GET /spaces": apiError(503, "unavailable", "El servicio no está disponible."),
    });
    renderApp("/");

    expect((await screen.findByRole("alert")).textContent).toContain(
      "El servicio no está disponible.",
    );

    api.on("GET /spaces", { body: overviewOf([NEGOCIO]) });
    fireEvent.click(screen.getByRole("button", { name: "Reintentar" }));

    expect(await screen.findByText("Lector")).toBeTruthy();
  });
});

describe("guardias de la configuración", () => {
  it("la configuración del espacio no existe para quien no es su Titular", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: LUIS_SESSION },
      "GET /spaces": { body: overviewOf([NEGOCIO]) },
    });
    renderApp("/espacio/miembros");

    expect(await screen.findByRole("heading", { name: "Página no encontrada" })).toBeTruthy();
    expect(api.callsTo("GET /spaces/e-negocio/members")).toHaveLength(0);
  });

  it("la bitácora no existe para quien no es Titular del espacio", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: LUIS_SESSION },
      "GET /spaces": { body: overviewOf([NEGOCIO]) },
    });
    renderApp("/bitacora");

    expect(await screen.findByRole("heading", { name: "Página no encontrada" })).toBeTruthy();
    expect(api.callsTo("GET /spaces/e-negocio/audit")).toHaveLength(0);
  });

  it("el Titular del espacio entra a su configuración, que abre en los miembros", async () => {
    fakeApi({
      "GET /auth/session": { body: LUIS_SESSION },
      "GET /spaces": { body: overviewOf([CASA]) },
      "GET /spaces/e-casa/members": {
        body: { members: [memberOf({ role: "owner" })], candidates: [], can_grant_owner: false },
      },
      "GET /spaces/e-casa/people": { body: { items: [], colors: [] } },
    });
    renderApp("/espacio");

    expect(await screen.findByRole("heading", { name: "Configuración del espacio" })).toBeTruthy();
    expect(await screen.findByRole("heading", { name: "Miembros y roles" })).toBeTruthy();
  });

  it("sin ningún espacio, la configuración del espacio explica por qué no hay nada", async () => {
    fakeApi({ "GET /auth/session": { body: LUIS_SESSION } });
    renderApp("/espacio/personas");

    expect(await screen.findByText("Todavía no tienes acceso a ningún espacio")).toBeTruthy();
  });

  it("la configuración del cliente no existe para quien no es su titular", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: LUIS_SESSION },
      "GET /spaces": { body: overviewOf([CASA]) },
    });
    renderApp("/cliente");

    expect(await screen.findByRole("heading", { name: "Página no encontrada" })).toBeTruthy();
    expect(api.callsTo("GET /client")).toHaveLength(0);
  });
});

describe("avisos del servidor", () => {
  it("si el espacio abierto ya no está disponible, vuelve a pedir la lista", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: LUIS_SESSION },
      "GET /spaces/e-casa/members": apiError(404, "not_found", "No se encontró el elemento."),
      "GET /spaces/e-casa/people": apiError(404, "not_found", "No se encontró el elemento."),
    });
    // La primera vez Luis es Titular de «Casa»; después ya solo le queda «Negocio».
    let lists = 0;
    api.on("GET /spaces", () => {
      lists += 1;
      return { body: lists === 1 ? overviewOf([CASA, NEGOCIO], "e-casa") : overviewOf([NEGOCIO]) };
    });
    renderApp("/espacio/miembros");

    // En «Negocio» es Lector: la configuración del espacio deja de existir para él.
    expect(await screen.findByRole("heading", { name: "Página no encontrada" })).toBeTruthy();
    expect(screen.queryByRole("combobox", { name: "Espacio" })).toBeNull();
    expect(lists).toBeGreaterThan(1);
  });

  it("si el espacio se archivó mientras se usaba, deja de ofrecerse", async () => {
    const api = fakeApi({
      "GET /auth/session": { body: LUIS_SESSION },
      "POST /spaces/e-negocio/select": apiError(
        409,
        "space_archived",
        "El espacio está archivado. El titular del cliente puede restaurarlo.",
      ),
    });
    let lists = 0;
    api.on("GET /spaces", () => {
      lists += 1;
      return { body: lists === 1 ? overviewOf([CASA, NEGOCIO], "e-casa") : overviewOf([CASA]) };
    });
    renderApp("/");
    await screen.findByText("Titular");

    fireEvent.change(spaceSelect(), { target: { value: "e-negocio" } });

    // La lista nueva ya no trae «Negocio»: queda abierto «Casa», sin selector.
    await waitFor(() => expect(screen.queryByRole("combobox", { name: "Espacio" })).toBeNull());
    expect(screen.getByText("Titular")).toBeTruthy();
  });

  it("si el servidor exige activar los dos pasos, lleva a la activación", async () => {
    const api = fakeApi({
      "GET /spaces": apiError(
        403,
        "two_factor_setup_required",
        "Activa la verificación en dos pasos para continuar.",
      ),
    });
    // El titular acaba de exigir los dos pasos: la sesión que tenía el navegador no lo sabía.
    let checks = 0;
    api.on("GET /auth/session", () => {
      checks += 1;
      return {
        body:
          checks === 1
            ? LUIS_SESSION
            : sessionOf(
                { id: "u-luis", is_client_owner: false, two_factor_required: true },
                { must_enable_two_factor: true },
              ),
      };
    });
    renderApp("/");

    expect(
      await screen.findByRole("heading", { name: "Activa la verificación en dos pasos" }),
    ).toBeTruthy();
    expect(screen.queryByRole("navigation")).toBeNull();
  });
});

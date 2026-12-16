// Pruebas del panel de administración: clientes, detalle de un cliente, usuarios y bitácora.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { describe, expect, it, vi } from "vitest";

import { formatInstantDay, startOfLocalDay } from "../../lib/dates";
import { apiError, fakeApi } from "../../test/fakeApi";
import { adminUserOf, clientOf, SUPERADMIN_SESSION } from "../../test/fixtures";
import { renderWithSession } from "../../test/render";
import { AuditPage } from "./AuditPage";
import { ClientDetailPage } from "./ClientDetailPage";
import { ClientsPage } from "./ClientsPage";
import { UsersPage } from "./UsersPage";

/** Dibuja una pantalla del panel con la sesión de un superadministrador. */
function renderAdmin(ui: React.ReactNode, path = "/admin") {
  return renderWithSession(ui, SUPERADMIN_SESSION, path);
}

describe("clientes", () => {
  it("lista los clientes con su titular y su estado", async () => {
    fakeApi({
      "GET /admin/clients": {
        body: {
          items: [
            clientOf(),
            clientOf({
              id: "c-otro",
              name: "Negocio Ejemplo",
              status: "suspended",
              owner_name: "Beto Ejemplo",
              owner_email: "beto@ejemplo.test",
              owner_status: "invited",
              user_count: 3,
            }),
          ],
          next_cursor: "",
        },
      },
    });
    renderAdmin(<ClientsPage />);

    const link = await screen.findByRole("link", { name: "Familia Ejemplo" });
    expect(link.getAttribute("href")).toBe("/admin/clientes/c-ejemplo");
    expect(screen.getByText("beto@ejemplo.test")).toBeTruthy();
    expect(screen.getByText("Invitación pendiente")).toBeTruthy();
    expect(screen.getByText("Suspendido")).toBeTruthy();
    // La fecha de alta se muestra en la zona del navegador.
    expect(screen.getAllByText(formatInstantDay("2026-12-01T18:00:00Z"))).toHaveLength(2);
  });

  it("busca y filtra por estado con los parámetros de la API", async () => {
    const api = fakeApi({ "GET /admin/clients": { body: { items: [], next_cursor: "" } } });
    renderAdmin(<ClientsPage />);
    await screen.findByText("No hay clientes que coincidan con la búsqueda.");

    fireEvent.change(screen.getByLabelText("Buscar"), { target: { value: "  ejemplo  " } });
    fireEvent.click(screen.getByRole("button", { name: "Buscar" }));
    await waitFor(() => expect(api.lastCall("GET /admin/clients").query.get("q")).toBe("ejemplo"));

    fireEvent.change(screen.getByLabelText("Estado"), { target: { value: "suspended" } });
    await waitFor(() =>
      expect(api.lastCall("GET /admin/clients").query.get("status")).toBe("suspended"),
    );
    // El filtro anterior se conserva.
    expect(api.lastCall("GET /admin/clients").query.get("q")).toBe("ejemplo");
  });

  it("carga la página siguiente con el cursor que dio el servidor", async () => {
    const api = fakeApi({
      "GET /admin/clients": (call) =>
        call.query.get("cursor") === "pagina-2"
          ? { body: { items: [clientOf({ id: "c-2", name: "Segundo" })], next_cursor: "" } }
          : {
              body: { items: [clientOf({ id: "c-1", name: "Primero" })], next_cursor: "pagina-2" },
            },
    });
    renderAdmin(<ClientsPage />);

    await screen.findByRole("link", { name: "Primero" });
    fireEvent.click(screen.getByRole("button", { name: "Cargar más" }));

    expect(await screen.findByRole("link", { name: "Segundo" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Primero" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Cargar más" })).toBeNull();
    expect(api.callsTo("GET /admin/clients")).toHaveLength(2);
  });

  it("da de alta un cliente con su titular y avisa de la invitación", async () => {
    const api = fakeApi({
      "GET /admin/clients": { body: { items: [], next_cursor: "" } },
      "POST /admin/clients": {
        status: 201,
        body: clientOf({ name: "Familia Nueva", owner_email: "nueva@ejemplo.test" }),
      },
    });
    renderAdmin(<ClientsPage />);
    await screen.findByText("No hay clientes que coincidan con la búsqueda.");

    fireEvent.click(screen.getByRole("button", { name: "Nuevo cliente" }));
    const dialog = within(screen.getByRole("dialog", { name: "Nuevo cliente" }));
    fireEvent.change(dialog.getByLabelText("Nombre del cliente"), {
      target: { value: " Familia Nueva " },
    });
    fireEvent.change(dialog.getByLabelText("Nombre del titular"), {
      target: { value: "Nora Nueva" },
    });
    fireEvent.change(dialog.getByLabelText("Correo del titular"), {
      target: { value: "nueva@ejemplo.test" },
    });
    fireEvent.change(dialog.getByLabelText("Usuarios adicionales permitidos"), {
      target: { value: "4" },
    });
    fireEvent.change(dialog.getByLabelText("Zona horaria"), {
      target: { value: "America/Tijuana" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Crear cliente" }));

    expect(
      await screen.findByText(/Se creó el cliente «Familia Nueva» y se envió la invitación/),
    ).toBeTruthy();
    expect(api.lastCall("POST /admin/clients").body).toEqual({
      name: "Familia Nueva",
      owner_name: "Nora Nueva",
      owner_email: "nueva@ejemplo.test",
      max_extra_users: 4,
      timezone: "America/Tijuana",
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    // La lista se vuelve a pedir para mostrar al cliente nuevo.
    await waitFor(() => expect(api.callsTo("GET /admin/clients").length).toBeGreaterThanOrEqual(2));
  });

  it("marca en cada campo los problemas que reporta el servidor", async () => {
    fakeApi({
      "GET /admin/clients": { body: { items: [], next_cursor: "" } },
      "POST /admin/clients": apiError(400, "validation_failed", "Revisa los datos marcados.", {
        fields: {
          name: "Ya existe un cliente con ese nombre.",
          owner_email: "Escribe un correo válido.",
        },
      }),
    });
    renderAdmin(<ClientsPage />);
    await screen.findByText("No hay clientes que coincidan con la búsqueda.");

    fireEvent.click(screen.getByRole("button", { name: "Nuevo cliente" }));
    const dialog = within(screen.getByRole("dialog"));
    fireEvent.click(dialog.getByRole("button", { name: "Crear cliente" }));

    expect(await dialog.findByText("Ya existe un cliente con ese nombre.")).toBeTruthy();
    expect(dialog.getByLabelText("Nombre del cliente").getAttribute("aria-invalid")).toBe("true");
    expect(dialog.getByLabelText("Correo del titular").getAttribute("aria-invalid")).toBe("true");
    expect(dialog.getByLabelText("Nombre del titular").hasAttribute("aria-invalid")).toBe(false);
    // El diálogo sigue abierto para corregir.
    expect(screen.getByRole("dialog")).toBeTruthy();
  });

  it("no manda un límite de usuarios que no es un número válido", async () => {
    const api = fakeApi({ "GET /admin/clients": { body: { items: [], next_cursor: "" } } });
    renderAdmin(<ClientsPage />);
    await screen.findByText("No hay clientes que coincidan con la búsqueda.");

    fireEvent.click(screen.getByRole("button", { name: "Nuevo cliente" }));
    const dialog = within(screen.getByRole("dialog"));
    fireEvent.change(dialog.getByLabelText("Usuarios adicionales permitidos"), {
      target: { value: "51" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Crear cliente" }));

    expect(await dialog.findByText("Escribe un número de 0 a 50.")).toBeTruthy();
    expect(api.callsTo("POST /admin/clients")).toHaveLength(0);
  });
});

describe("detalle de un cliente", () => {
  /** Dibuja el detalle del cliente de ejemplo en su ruta. */
  function renderDetail() {
    return renderAdmin(
      <Routes>
        <Route
          path="/admin/clientes/:id"
          element={<ClientDetailPage />}
        />
      </Routes>,
      "/admin/clientes/c-ejemplo",
    );
  }

  it("muestra los datos del cliente y sus usuarios con su último acceso", async () => {
    fakeApi({
      "GET /admin/clients/c-ejemplo": {
        body: { client: clientOf(), users: [adminUserOf({ last_login_at: null })] },
      },
    });
    renderDetail();

    expect(await screen.findByRole("heading", { name: "Familia Ejemplo" })).toBeTruthy();
    expect(screen.getByText("America/Monterrey")).toBeTruthy();
    const table = within(screen.getByRole("region", { name: "Usuarios" }));
    expect(table.getByText("ana@ejemplo.test")).toBeTruthy();
    expect(table.getByText("Nunca")).toBeTruthy();
    expect(table.getByText("Titular")).toBeTruthy();
    // Dentro del cliente no hace falta repetir su nombre en cada fila.
    expect(table.queryByRole("columnheader", { name: "Cliente" })).toBeNull();
  });

  it("suspende al cliente después de confirmar", async () => {
    const api = fakeApi({
      "GET /admin/clients/c-ejemplo": { body: { client: clientOf(), users: [] } },
      "POST /admin/clients/c-ejemplo/suspend": { body: clientOf({ status: "suspended" }) },
    });
    renderDetail();

    fireEvent.click(await screen.findByRole("button", { name: "Suspender" }));
    const dialog = within(screen.getByRole("dialog", { name: "Suspender a Familia Ejemplo" }));
    expect(dialog.getByText(/no podrán entrar/)).toBeTruthy();
    // Nada se manda hasta confirmar.
    expect(api.callsTo("POST /admin/clients/c-ejemplo/suspend")).toHaveLength(0);

    api.on("GET /admin/clients/c-ejemplo", {
      body: { client: clientOf({ status: "suspended" }), users: [] },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Suspender" }));

    expect(await screen.findByText("El cliente quedó suspendido.")).toBeTruthy();
    expect(api.callsTo("POST /admin/clients/c-ejemplo/suspend")).toHaveLength(1);
    expect(await screen.findByRole("button", { name: "Reactivar" })).toBeTruthy();
  });

  it("al editar manda solo los campos que cambiaron", async () => {
    const api = fakeApi({
      "GET /admin/clients/c-ejemplo": { body: { client: clientOf(), users: [] } },
      "PATCH /admin/clients/c-ejemplo": { body: clientOf({ max_extra_users: 5 }) },
    });
    renderDetail();

    fireEvent.click(await screen.findByRole("button", { name: "Editar" }));
    const dialog = within(screen.getByRole("dialog", { name: "Editar cliente" }));
    fireEvent.change(dialog.getByLabelText("Usuarios adicionales permitidos"), {
      target: { value: "5" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar cambios" }));

    expect(await screen.findByText("Los cambios quedaron guardados.")).toBeTruthy();
    expect(api.lastCall("PATCH /admin/clients/c-ejemplo").body).toEqual({ max_extra_users: 5 });
  });

  it("si el cliente no existe, lo dice y deja volver a la lista", async () => {
    fakeApi({
      "GET /admin/clients/c-ejemplo": apiError(404, "not_found", "No se encontró el elemento."),
    });
    renderDetail();

    expect((await screen.findByRole("alert")).textContent).toContain("No se encontró el elemento.");
    expect(screen.getByRole("link", { name: /Todos los clientes/ }).getAttribute("href")).toBe(
      "/admin/clientes",
    );
  });
});

describe("usuarios", () => {
  it("ofrece a cada usuario solo las operaciones que le aplican", async () => {
    fakeApi({
      "GET /admin/users": {
        body: {
          items: [
            adminUserOf({
              id: "u-invitado",
              name: "Inés Invitada",
              email: "ines@ejemplo.test",
              status: "invited",
              is_client_owner: false,
              active_sessions: 0,
              last_login_at: null,
              invitation_expires_at: "2026-12-16T18:00:00Z",
            }),
          ],
          next_cursor: "",
        },
      },
    });
    renderAdmin(<UsersPage />);

    fireEvent.click(await screen.findByRole("button", { name: "Administrar" }));
    const dialog = within(screen.getByRole("dialog", { name: "Inés Invitada" }));
    const offered = dialog
      .getAllByRole("button")
      .map((button) => button.textContent)
      .filter((text) => text !== "" && text !== "Cerrar");
    expect(offered).toEqual(["Reenviar invitación", "Desactivar"]);
    expect(dialog.getByText(/Vence el/)).toBeTruthy();
  });

  it("a quien le revocó el acceso su titular lo marca y deja desactivarlo o reactivarlo", async () => {
    fakeApi({
      "GET /admin/users": {
        body: {
          items: [
            adminUserOf({
              id: "u-luis",
              name: "Luis Revocado",
              email: "luis@ejemplo.test",
              status: "disabled",
              revoked_by_owner: true,
              is_client_owner: false,
              active_sessions: 0,
            }),
          ],
          next_cursor: "",
        },
      },
    });
    renderAdmin(<UsersPage />);

    expect(await screen.findByText("Revocado por su titular")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Administrar" }));
    const dialog = within(screen.getByRole("dialog", { name: "Luis Revocado" }));
    const offered = dialog
      .getAllByRole("button")
      .map((button) => button.textContent)
      .filter((text) => text !== "" && text !== "Cerrar");
    expect(offered).toEqual(["Desactivar", "Reactivar"]);
  });

  it("explica la operación, la ejecuta al confirmar y actualiza la fila", async () => {
    const locked = adminUserOf({ locked: true, locked_until: "2026-12-09T20:20:00Z" });
    const api = fakeApi({
      "GET /admin/users": { body: { items: [locked], next_cursor: "" } },
      "POST /admin/users/u-ana/unlock": {
        body: adminUserOf({ locked: false, locked_until: null }),
      },
    });
    renderAdmin(<UsersPage />);

    const table = within(await screen.findByRole("region", { name: "Usuarios" }));
    expect(table.getByText("Bloqueado")).toBeTruthy();
    fireEvent.click(table.getByRole("button", { name: "Administrar" }));

    fireEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", { name: "Desbloquear" }),
    );
    const confirm = within(screen.getByRole("dialog", { name: "Desbloquear: Ana Ejemplo" }));
    expect(confirm.getByText(/bloqueada por intentos fallidos/)).toBeTruthy();
    expect(api.callsTo("POST /admin/users/u-ana/unlock")).toHaveLength(0);

    fireEvent.click(confirm.getByRole("button", { name: "Desbloquear" }));

    expect(await screen.findByText("La cuenta quedó desbloqueada.")).toBeTruthy();
    expect(api.callsTo("POST /admin/users/u-ana/unlock")).toHaveLength(1);
    // La fila de la tabla ya no muestra el bloqueo, sin volver a pedir la lista.
    expect(table.queryByText("Bloqueado")).toBeNull();
    expect(api.callsTo("GET /admin/users")).toHaveLength(1);
  });

  it("sin servidor de correo, al reenviar la invitación muestra el enlace para copiarlo", async () => {
    const invited = adminUserOf({
      id: "u-ines",
      name: "Inés Invitada",
      status: "invited",
      active_sessions: 0,
      last_login_at: null,
      invitation_expires_at: "2026-12-16T18:00:00Z",
    });
    const link = "https://konto-test.example.test/invitacion#token=AbC_123";
    fakeApi({
      "GET /admin/users": { body: { items: [invited], next_cursor: "" } },
      "POST /admin/users/u-ines/resend-invitation": {
        body: { ...invited, invitation_link: link },
      },
    });
    const writeText = vi.fn(() => Promise.resolve());
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    renderAdmin(<UsersPage />);

    fireEvent.click(await screen.findByRole("button", { name: "Administrar" }));
    fireEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", { name: "Reenviar invitación" }),
    );
    const confirm = within(screen.getByRole("dialog"));
    expect(confirm.getByText(/se mostrará aquí una sola vez/)).toBeTruthy();
    fireEvent.click(confirm.getByRole("button", { name: "Reenviar invitación" }));

    const dialog = within(await screen.findByRole("dialog", { name: "Inés Invitada" }));
    expect(await dialog.findByText("No hay servidor de correo: copia el enlace")).toBeTruthy();
    expect(dialog.getByLabelText("Enlace de invitación").textContent).toBe(link);
    expect(dialog.queryByText("Se envió una invitación nueva.")).toBeNull();
    fireEvent.click(dialog.getByRole("button", { name: "Copiar enlace" }));
    expect(await dialog.findByText("Enlace copiado.")).toBeTruthy();
    expect(writeText).toHaveBeenCalledWith(link);
  });

  it("muestra el motivo cuando el servidor rechaza la operación", async () => {
    fakeApi({
      "GET /admin/users": {
        body: { items: [adminUserOf({ two_factor_enabled: true })], next_cursor: "" },
      },
      "POST /admin/users/u-ana/reset-2fa": apiError(
        409,
        "own_account",
        "No puedes hacer esta operación sobre tu propia cuenta.",
      ),
    });
    renderAdmin(<UsersPage />);

    fireEvent.click(await screen.findByRole("button", { name: "Administrar" }));
    fireEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", { name: "Restablecer dos pasos" }),
    );
    const confirm = within(screen.getByRole("dialog"));
    fireEvent.click(confirm.getByRole("button", { name: "Restablecer dos pasos" }));

    expect((await confirm.findByRole("alert")).textContent).toContain("tu propia cuenta");

    // «Regresar» vuelve a la lista de operaciones sin el error.
    fireEvent.click(confirm.getByRole("button", { name: "Regresar" }));
    expect(within(screen.getByRole("dialog")).queryByRole("alert")).toBeNull();
  });

  it("busca en toda la plataforma y filtra por estado", async () => {
    const api = fakeApi({ "GET /admin/users": { body: { items: [], next_cursor: "" } } });
    renderAdmin(<UsersPage />);
    await screen.findByText("No hay usuarios que coincidan con la búsqueda.");

    fireEvent.change(screen.getByLabelText("Estado"), { target: { value: "disabled" } });
    fireEvent.change(screen.getByLabelText("Buscar"), { target: { value: "ana" } });
    fireEvent.click(screen.getByRole("button", { name: "Buscar" }));

    await waitFor(() => {
      const query = api.lastCall("GET /admin/users").query;
      expect(query.get("q")).toBe("ana");
      expect(query.get("status")).toBe("disabled");
    });
  });
});

describe("bitácora de plataforma", () => {
  const ITEMS = [
    {
      id: "a-2",
      created_at: "2026-12-09T20:05:00Z",
      action: "client.updated",
      entity: "client",
      entity_id: "c-ejemplo",
      actor_id: "u-admin",
      actor_name: "Admin Ejemplo",
      actor_email: "admin@ejemplo.test",
      target: "Familia Ejemplo",
      client_name: "Familia Ejemplo",
      ip: "203.0.113.5",
      before: { max_extra_users: 2 },
      after: { max_extra_users: 5 },
    },
    {
      id: "a-1",
      created_at: "2026-12-09T19:00:00Z",
      action: "auth.login_failed",
      entity: "user",
      entity_id: "",
      actor_id: "",
      actor_name: "",
      actor_email: "",
      target: "",
      client_name: "",
      ip: "203.0.113.9",
      before: null,
      after: { email: "nadie@ejemplo.test", reason: "unknown_email" },
    },
  ];

  it("describe cada acción en español, con quién, sobre qué y el antes y el después", async () => {
    fakeApi({ "GET /admin/audit": { body: { items: ITEMS, next_cursor: "" } } });
    renderAdmin(<AuditPage />);

    expect(await screen.findByText("Cliente modificado")).toBeTruthy();
    expect(screen.getByText("client.updated")).toBeTruthy();
    expect(screen.getByText("admin@ejemplo.test")).toBeTruthy();
    expect(screen.getByText("Intento fallido de inicio de sesión")).toBeTruthy();

    const rows = screen.getAllByRole("row");
    expect(rows[1]?.textContent).toContain("Usuarios adicionales: 2 → 5");
    expect(rows[2]?.textContent).toContain("Correo: nadie@ejemplo.test");
    // Las claves del servidor se muestran con su texto en español.
    expect(rows[2]?.textContent).toContain("Motivo: correo no registrado");
  });

  it("manda los filtros de fecha como instantes de la zona del navegador", async () => {
    const api = fakeApi({ "GET /admin/audit": { body: { items: [], next_cursor: "" } } });
    renderAdmin(<AuditPage />);
    await screen.findByText("No hay registros que coincidan con los filtros.");

    fireEvent.change(screen.getByLabelText("Tipo"), { target: { value: "auth" } });
    fireEvent.change(screen.getByLabelText("Desde"), { target: { value: "2026-12-01" } });
    fireEvent.change(screen.getByLabelText("Hasta"), { target: { value: "2026-12-09" } });

    await waitFor(() => {
      const query = api.lastCall("GET /admin/audit").query;
      expect(query.get("category")).toBe("auth");
      expect(query.get("from")).toBe(startOfLocalDay("2026-12-01"));
      // El día final entra completo: el límite es el inicio del día siguiente.
      expect(query.get("to")).toBe(startOfLocalDay("2026-12-10"));
    });
    expect(screen.queryByText(/posterior a la final/)).toBeNull();
  });

  it("avisa cuando el rango de fechas está al revés", async () => {
    fakeApi({ "GET /admin/audit": { body: { items: [], next_cursor: "" } } });
    renderAdmin(<AuditPage />);
    await screen.findByText("No hay registros que coincidan con los filtros.");

    fireEvent.change(screen.getByLabelText("Desde"), { target: { value: "2026-12-09" } });
    fireEvent.change(screen.getByLabelText("Hasta"), { target: { value: "2026-12-01" } });

    expect(await screen.findByText(/posterior a la final/)).toBeTruthy();
  });
});

// Pruebas de la configuración del cliente: usuarios (invitar con límite, reenviar, cancelar,
// revocar, restaurar), espacios (crear, renombrar, archivar, restaurar) y exigir los dos pasos.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { ClientSpace } from "../../lib/types";
import { apiError, fakeApi } from "../../test/fakeApi";
import { clientUserOf, ownClientOf, sessionOf, spaceOf } from "../../test/fixtures";
import { renderWithSession } from "../../test/render";
import { ClientSettingsPage } from "./ClientSettingsPage";
import { ClientSpacesCard } from "./ClientSpacesCard";
import { ClientUsersCard } from "./ClientUsersCard";
import { RequireTwoFactorCard } from "./RequireTwoFactorCard";

/** Arma un espacio de la configuración del cliente. */
function clientSpaceOf(changes: Partial<ClientSpace> = {}): ClientSpace {
  return { ...spaceOf(), members: 1, ...changes };
}

/** Devuelve la fila de la tabla que contiene un texto. */
function rowOf(text: string): HTMLElement {
  const row = screen.getByText(text).closest("tr");
  if (row === null) {
    throw new Error(`no hay una fila con «${text}»`);
  }
  return row;
}

describe("usuarios del cliente", () => {
  it("muestra a cada usuario con su estado y cuántos adicionales caben", () => {
    fakeApi();
    const client = ownClientOf({
      extra_users: 2,
      users: [
        clientUserOf({ id: "u-ana", name: "Ana Ejemplo", is_client_owner: true }),
        clientUserOf(),
        clientUserOf({
          id: "u-carla",
          name: "Carla Ejemplo",
          email: "carla@ejemplo.test",
          status: "invited",
          invitation_expires_at: "2026-12-11T18:00:00Z",
        }),
        clientUserOf({
          id: "u-raul",
          name: "Raúl Ejemplo",
          email: "raul@ejemplo.test",
          status: "disabled",
          revoked_by_owner: true,
        }),
        clientUserOf({
          id: "u-sofia",
          name: "Sofía Ejemplo",
          email: "sofia@ejemplo.test",
          status: "disabled",
          revoked_by_owner: false,
        }),
      ],
    });
    renderWithSession(
      <ClientUsersCard
        client={client}
        onChanged={() => undefined}
      />,
    );

    // En el límite, «Invitar usuario» queda desactivado con la cuenta a la vista.
    expect(screen.getByText("2 de 2 usuarios")).toBeTruthy();
    const invite = screen.getByRole("button", { name: "Invitar usuario" });
    expect((invite as HTMLButtonElement).disabled).toBe(true);
    expect(invite.getAttribute("aria-describedby")).toBe(
      screen.getByText("2 de 2 usuarios").getAttribute("id"),
    );
    expect(screen.getByText(/Llegaste al límite: para invitar a alguien más/)).toBeTruthy();
    // La titular no tiene acciones: no se puede revocar a sí misma.
    expect(within(rowOf("Ana Ejemplo")).queryAllByRole("button")).toHaveLength(0);
    expect(within(rowOf("Ana Ejemplo")).getByText("Titular")).toBeTruthy();
    expect(
      within(rowOf("Luis Ejemplo")).getByRole("button", { name: "Revocar acceso" }),
    ).toBeTruthy();
    // A la invitada se le puede reenviar o cancelar la invitación; revocar es para quien ya entró.
    const invited = within(rowOf("Carla Ejemplo"));
    expect(invited.getByText("Invitado")).toBeTruthy();
    expect(invited.getByText(/Su invitación vence el \d{2} dic 2026\./)).toBeTruthy();
    expect(invited.getAllByRole("button").map((button) => button.textContent)).toEqual([
      "Reenviar invitación",
      "Cancelar invitación",
    ]);
    // A quien tiene el acceso revocado solo se le puede restaurar.
    const revoked = within(rowOf("Raúl Ejemplo"));
    expect(revoked.getByText("Acceso revocado")).toBeTruthy();
    expect(revoked.getAllByRole("button")).toHaveLength(1);
    expect(revoked.getByRole("button", { name: "Restaurar acceso" })).toBeTruthy();
    // A quien desactivó el administrador de Konto la titular no puede devolverle el acceso.
    const disabled = within(rowOf("Sofía Ejemplo"));
    expect(disabled.getByText("Desactivado por Konto")).toBeTruthy();
    expect(disabled.getByText(/solo él puede reactivarlo/)).toBeTruthy();
    expect(disabled.queryAllByRole("button")).toHaveLength(0);
  });

  it("avisa cuando la invitación de un usuario ya venció", () => {
    fakeApi();
    const client = ownClientOf({
      users: [clientUserOf({ status: "invited", invitation_expires_at: null })],
    });
    renderWithSession(
      <ClientUsersCard
        client={client}
        onChanged={() => undefined}
      />,
    );

    expect(screen.getByText("Su invitación venció: reenvíala.")).toBeTruthy();
  });

  it("invita a un usuario con su nombre y su correo, sin espacios de más", async () => {
    const api = fakeApi({
      "POST /client/users": {
        status: 201,
        body: clientUserOf({ id: "u-carla", email: "carla@ejemplo.test", status: "invited" }),
      },
    });
    const onChanged = vi.fn();
    renderWithSession(
      <ClientUsersCard
        client={ownClientOf()}
        onChanged={onChanged}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Invitar usuario" }));
    const dialog = within(screen.getByRole("dialog", { name: "Invitar usuario" }));
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: " Carla Ejemplo " } });
    fireEvent.change(dialog.getByLabelText("Correo"), {
      target: { value: " carla@ejemplo.test " },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Enviar invitación" }));

    expect(await screen.findByText("Se envió la invitación a carla@ejemplo.test.")).toBeTruthy();
    expect(api.lastCall("POST /client/users").body).toEqual({
      name: "Carla Ejemplo",
      email: "carla@ejemplo.test",
    });
    expect(onChanged).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("revisa el formulario de invitación antes de llamar al servidor", async () => {
    const api = fakeApi();
    renderWithSession(
      <ClientUsersCard
        client={ownClientOf()}
        onChanged={() => undefined}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Invitar usuario" }));
    const dialog = within(screen.getByRole("dialog", { name: "Invitar usuario" }));
    fireEvent.click(dialog.getByRole("button", { name: "Enviar invitación" }));

    await dialog.findByRole("alert");
    expect(dialog.getByLabelText("Nombre").getAttribute("aria-invalid")).toBe("true");
    expect(dialog.getByLabelText("Correo").getAttribute("aria-invalid")).toBe("true");
    expect(api.calls).toHaveLength(0);
  });

  it("con lugar libre, el botón está activo y dice cuántos usuarios hay", () => {
    fakeApi();
    renderWithSession(
      <ClientUsersCard
        client={ownClientOf({ extra_users: 1 })}
        onChanged={() => undefined}
      />,
    );

    expect(screen.getByText("1 de 2 usuarios")).toBeTruthy();
    const invite = screen.getByRole("button", { name: "Invitar usuario" }) as HTMLButtonElement;
    expect(invite.disabled).toBe(false);
    expect(screen.queryByText(/Llegaste al límite/)).toBeNull();
  });

  it("si el servidor rechaza la invitación (límite o tope del día), su explicación queda en el diálogo", async () => {
    const limit =
      "Tu cliente ya envió hoy las 10 invitaciones que se permiten al día (los reenvíos cuentan). Podrás enviar más a partir del 16 dic 2026, 00:00 (hora de America/Monterrey).";
    fakeApi({ "POST /client/users": apiError(429, "daily_limit", limit) });
    const onChanged = vi.fn();
    renderWithSession(
      <ClientUsersCard
        client={ownClientOf({ extra_users: 1 })}
        onChanged={onChanged}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Invitar usuario" }));
    const dialog = within(screen.getByRole("dialog", { name: "Invitar usuario" }));
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: "Tercero" } });
    fireEvent.change(dialog.getByLabelText("Correo"), {
      target: { value: "tercero@ejemplo.test" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Enviar invitación" }));

    expect((await dialog.findByRole("alert")).textContent).toContain(limit);
    expect(onChanged).not.toHaveBeenCalled();
  });

  it("cancelar una invitación se confirma, explica qué libera y vuelve a leer el cliente", async () => {
    const api = fakeApi({
      "POST /client/users/u-carla/cancel-invitation": { status: 204 },
    });
    const onChanged = vi.fn();
    const client = ownClientOf({
      users: [
        clientUserOf({
          id: "u-carla",
          name: "Carla Ejemplo",
          status: "invited",
          invitation_expires_at: "2026-12-11T18:00:00Z",
        }),
      ],
    });
    renderWithSession(
      <ClientUsersCard
        client={client}
        onChanged={onChanged}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Cancelar invitación" }));
    const dialog = within(
      screen.getByRole("dialog", { name: "Cancelar invitación: Carla Ejemplo" }),
    );
    expect(dialog.getByText(/su correo se podrá invitar de nuevo/)).toBeTruthy();
    // El botón que cierra sin hacer nada no se llama «Cancelar», para no confundirse.
    expect(dialog.getByRole("button", { name: "Conservarla" })).toBeTruthy();
    expect(api.calls).toHaveLength(0);
    fireEvent.click(dialog.getByRole("button", { name: "Cancelar invitación" }));

    expect(await screen.findByText("La invitación quedó cancelada.")).toBeTruthy();
    expect(api.callsTo("POST /client/users/u-carla/cancel-invitation")).toHaveLength(1);
    expect(onChanged).toHaveBeenCalledTimes(1);
  });

  it("revocar el acceso se confirma y explica que las sesiones se cierran", async () => {
    const api = fakeApi({
      "POST /client/users/u-luis/revoke": { body: clientUserOf({ status: "disabled" }) },
    });
    const onChanged = vi.fn();
    renderWithSession(
      <ClientUsersCard
        client={ownClientOf()}
        onChanged={onChanged}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Revocar acceso" }));
    const dialog = within(screen.getByRole("dialog", { name: "Revocar acceso: Luis Ejemplo" }));
    expect(dialog.getByText(/se cerrarán sus sesiones en este momento/)).toBeTruthy();
    expect(api.calls).toHaveLength(0);
    fireEvent.click(dialog.getByRole("button", { name: "Revocar acceso" }));

    expect(
      await screen.findByText("El acceso quedó revocado y sus sesiones se cerraron."),
    ).toBeTruthy();
    expect(api.callsTo("POST /client/users/u-luis/revoke")).toHaveLength(1);
    expect(onChanged).toHaveBeenCalledTimes(1);
  });

  it("si restaurar el acceso no cabe en el límite, el motivo queda en el diálogo", async () => {
    fakeApi({
      "POST /client/users/u-luis/restore": apiError(
        409,
        "conflict",
        "Tu cliente ya tiene a su único usuario adicional.",
      ),
    });
    const client = ownClientOf({
      users: [clientUserOf({ status: "disabled", revoked_by_owner: true })],
    });
    renderWithSession(
      <ClientUsersCard
        client={client}
        onChanged={() => undefined}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Restaurar acceso" }));
    const dialog = within(screen.getByRole("dialog", { name: "Restaurar acceso: Luis Ejemplo" }));
    fireEvent.click(dialog.getByRole("button", { name: "Restaurar acceso" }));

    expect((await dialog.findByRole("alert")).textContent).toContain(
      "Tu cliente ya tiene a su único usuario adicional.",
    );
  });
});

describe("espacios del cliente", () => {
  it("lista los espacios, archivados incluidos, contando a la titular entre los miembros", async () => {
    fakeApi({
      "GET /client/spaces": {
        body: {
          items: [
            clientSpaceOf({ members: 2 }),
            clientSpaceOf({
              id: "e-viejo",
              name: "Departamento",
              members: 0,
              archived_at: "2026-12-05T18:00:00Z",
            }),
          ],
        },
      },
    });
    renderWithSession(<ClientSpacesCard defaultTimezone="America/Monterrey" />);

    const active = within((await screen.findByText("Casa")).closest("tr") as HTMLElement);
    expect(active.getByText("3")).toBeTruthy();
    expect(active.getByText("Monterrey (centro)")).toBeTruthy();
    expect(active.getByRole("button", { name: "Renombrar" })).toBeTruthy();
    expect(active.getByRole("button", { name: "Archivar" })).toBeTruthy();
    const archived = within(rowOf("Departamento"));
    expect(archived.getByText("Archivado")).toBeTruthy();
    expect(archived.getAllByRole("button")).toHaveLength(1);
    expect(archived.getByRole("button", { name: "Restaurar" })).toBeTruthy();
  });

  it("crea un espacio con la zona horaria del cliente y avisa al selector", async () => {
    const api = fakeApi({
      "GET /client/spaces": { body: { items: [] } },
      "POST /client/spaces": { status: 201, body: spaceOf({ id: "e-nuevo", name: "Negocio" }) },
    });
    const { spaces } = renderWithSession(<ClientSpacesCard defaultTimezone="America/Tijuana" />);
    expect(
      await screen.findByText("Tu cliente todavía no tiene espacios. Crea el primero."),
    ).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Crear espacio" }));
    const dialog = within(screen.getByRole("dialog", { name: "Crear espacio" }));
    fireEvent.change(dialog.getByLabelText("Nombre del espacio"), {
      target: { value: " Negocio " },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Crear espacio" }));

    expect(await screen.findByText("Se creó el espacio «Negocio».")).toBeTruthy();
    expect(api.lastCall("POST /client/spaces").body).toEqual({
      name: "Negocio",
      timezone: "America/Tijuana",
    });
    expect(api.callsTo("GET /client/spaces")).toHaveLength(2);
    expect(spaces.reload).toHaveBeenCalledTimes(1);
  });

  it("un nombre repetido se marca en el campo con el mensaje del servidor", async () => {
    fakeApi({
      "GET /client/spaces": { body: { items: [clientSpaceOf()] } },
      "POST /client/spaces": apiError(400, "validation_failed", "Revisa los datos marcados.", {
        fields: { name: "Ya tienes un espacio con ese nombre." },
      }),
    });
    renderWithSession(<ClientSpacesCard defaultTimezone="America/Monterrey" />);
    await screen.findByText("Casa");

    fireEvent.click(screen.getByRole("button", { name: "Crear espacio" }));
    const dialog = within(screen.getByRole("dialog", { name: "Crear espacio" }));
    fireEvent.change(dialog.getByLabelText("Nombre del espacio"), { target: { value: "Casa" } });
    fireEvent.click(dialog.getByRole("button", { name: "Crear espacio" }));

    expect(await dialog.findByText("Ya tienes un espacio con ese nombre.")).toBeTruthy();
    expect(dialog.getByLabelText("Nombre del espacio").getAttribute("aria-invalid")).toBe("true");
  });

  it("renombra un espacio y no llama al servidor si el nombre no cambió", async () => {
    const api = fakeApi({
      "GET /client/spaces": { body: { items: [clientSpaceOf()] } },
      "PATCH /client/spaces/e-casa": { body: spaceOf({ name: "Hogar" }) },
    });
    renderWithSession(<ClientSpacesCard defaultTimezone="America/Monterrey" />);
    await screen.findByText("Casa");

    fireEvent.click(screen.getByRole("button", { name: "Renombrar" }));
    let dialog = within(screen.getByRole("dialog", { name: "Renombrar espacio" }));
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(api.callsTo("PATCH /client/spaces/e-casa")).toHaveLength(0);

    fireEvent.click(screen.getByRole("button", { name: "Renombrar" }));
    dialog = within(screen.getByRole("dialog", { name: "Renombrar espacio" }));
    fireEvent.change(dialog.getByLabelText("Nombre del espacio"), { target: { value: "Hogar" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));

    expect(await screen.findByText("El espacio ahora se llama «Hogar».")).toBeTruthy();
    expect(api.lastCall("PATCH /client/spaces/e-casa").body).toEqual({ name: "Hogar" });
  });

  it("archivar se confirma y restaurar también", async () => {
    const api = fakeApi({
      "GET /client/spaces": {
        body: {
          items: [
            clientSpaceOf(),
            clientSpaceOf({
              id: "e-viejo",
              name: "Departamento",
              archived_at: "2026-12-05T18:00:00Z",
            }),
          ],
        },
      },
      "POST /client/spaces/e-casa/archive": {
        body: spaceOf({ archived_at: "2026-12-09T18:00:00Z" }),
      },
      "POST /client/spaces/e-viejo/restore": {
        body: spaceOf({ id: "e-viejo", name: "Departamento" }),
      },
    });
    const { spaces } = renderWithSession(<ClientSpacesCard defaultTimezone="America/Monterrey" />);
    await screen.findByText("Casa");

    fireEvent.click(screen.getByRole("button", { name: "Archivar" }));
    let dialog = within(screen.getByRole("dialog", { name: "Archivar «Casa»" }));
    expect(dialog.getByText(/No se borra nada/)).toBeTruthy();
    fireEvent.click(dialog.getByRole("button", { name: "Archivar" }));
    expect(await screen.findByText("El espacio «Casa» quedó archivado.")).toBeTruthy();
    expect(api.callsTo("POST /client/spaces/e-casa/archive")).toHaveLength(1);

    fireEvent.click(screen.getByRole("button", { name: "Restaurar" }));
    dialog = within(screen.getByRole("dialog", { name: "Restaurar «Departamento»" }));
    fireEvent.click(dialog.getByRole("button", { name: "Restaurar" }));
    expect(await screen.findByText("El espacio «Departamento» quedó restaurado.")).toBeTruthy();
    expect(api.callsTo("POST /client/spaces/e-viejo/restore")).toHaveLength(1);
    expect(spaces.reload).toHaveBeenCalledTimes(2);
  });
});

describe("exigir la verificación en dos pasos", () => {
  it("sin los dos pasos propios, la titular no puede exigirlos y se le dice dónde activarlos", () => {
    const api = fakeApi();
    renderWithSession(
      <RequireTwoFactorCard
        client={ownClientOf()}
        onChanged={() => undefined}
      />,
      sessionOf({ two_factor_enabled: false }),
    );

    expect(screen.getByText("Opcional")).toBeTruthy();
    const button = screen.getByRole("button", { name: "Exigirla a todos" }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    const reason = screen.getByText(/primero actívala tú en/);
    expect(button.getAttribute("aria-describedby")).toBe(reason.getAttribute("id"));
    expect(screen.getByRole("link", { name: "Mi cuenta" }).getAttribute("href")).toBe("/cuenta");
    fireEvent.click(button);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(api.calls).toHaveLength(0);
  });

  it("con sus dos pasos, la titular la exige a todos y se vuelve a leer la sesión", async () => {
    const api = fakeApi({ "PATCH /client": { body: ownClientOf({ require_2fa: true }) } });
    const onChanged = vi.fn();
    const client = ownClientOf({
      users: [
        clientUserOf({ id: "u-ana", is_client_owner: true, two_factor_enabled: true }),
        clientUserOf(),
        // Quien tiene el acceso revocado no entra: no cuenta entre los que faltan.
        clientUserOf({ id: "u-raul", status: "disabled" }),
      ],
    });
    const { context } = renderWithSession(
      <RequireTwoFactorCard
        client={client}
        onChanged={onChanged}
      />,
      sessionOf({ two_factor_enabled: true }),
    );
    expect(screen.queryByText(/primero actívala tú en/)).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Exigirla a todos" }));
    const dialog = within(
      screen.getByRole("dialog", { name: "Exigir la verificación en dos pasos" }),
    );
    expect(dialog.getByText(/Usuarios que todavía no la tienen activa: 1\./)).toBeTruthy();
    expect(dialog.getByText("Mientras la exijas, tampoco podrás desactivar la tuya.")).toBeTruthy();
    expect(api.calls).toHaveLength(0);
    fireEvent.click(dialog.getByRole("button", { name: "Exigirla a todos" }));

    await waitFor(() => expect(context.refresh).toHaveBeenCalledTimes(1));
    expect(api.lastCall("PATCH /client").body).toEqual({ require_2fa: true });
    expect(onChanged).toHaveBeenCalledWith(ownClientOf({ require_2fa: true }));
    expect(
      screen.getByText(
        "Ahora todos los usuarios de tu cliente deben tener la verificación en dos pasos.",
      ),
    ).toBeTruthy();
  });

  it("si todos ya la tienen, se lo dice antes de confirmar", () => {
    fakeApi();
    const client = ownClientOf({
      users: [
        clientUserOf({ id: "u-ana", is_client_owner: true, two_factor_enabled: true }),
        clientUserOf({ two_factor_enabled: true }),
      ],
    });
    renderWithSession(
      <RequireTwoFactorCard
        client={client}
        onChanged={() => undefined}
      />,
      sessionOf({ two_factor_enabled: true }),
    );

    fireEvent.click(screen.getByRole("button", { name: "Exigirla a todos" }));
    const dialog = within(
      screen.getByRole("dialog", { name: "Exigir la verificación en dos pasos" }),
    );
    expect(dialog.getByText(/ya la tienen activa: para ellos no cambia nada/)).toBeTruthy();
  });

  it("deja de exigirla con una confirmación", async () => {
    const api = fakeApi({ "PATCH /client": { body: ownClientOf({ require_2fa: false }) } });
    renderWithSession(
      <RequireTwoFactorCard
        client={ownClientOf({ require_2fa: true })}
        onChanged={() => undefined}
      />,
    );
    expect(screen.getByText("Obligatoria para todos")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Dejar de exigirla" }));
    const dialog = within(
      screen.getByRole("dialog", { name: "Dejar de exigir la verificación en dos pasos" }),
    );
    fireEvent.click(dialog.getByRole("button", { name: "Dejar de exigirla" }));

    await waitFor(() => expect(api.lastCall("PATCH /client").body).toEqual({ require_2fa: false }));
  });
});

describe("página de configuración del cliente", () => {
  it("carga el cliente y sus espacios y vuelve a leer el cliente cuando cambia un usuario", async () => {
    const api = fakeApi({
      "GET /client": { body: ownClientOf() },
      "GET /client/spaces": { body: { items: [clientSpaceOf()] } },
      "POST /client/users/u-luis/revoke": { body: clientUserOf({ status: "disabled" }) },
    });
    renderWithSession(<ClientSettingsPage />);

    expect(await screen.findByRole("heading", { name: "Usuarios" })).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Espacios" })).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Verificación en dos pasos" })).toBeTruthy();
    expect(screen.getByText("Familia Ejemplo")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Revocar acceso" }));
    const dialog = within(screen.getByRole("dialog", { name: "Revocar acceso: Luis Ejemplo" }));
    fireEvent.click(dialog.getByRole("button", { name: "Revocar acceso" }));

    await waitFor(() => expect(api.callsTo("GET /client")).toHaveLength(2));
  });

  it("si el cliente no se puede leer, lo dice y deja reintentar", async () => {
    const api = fakeApi({
      "GET /client": apiError(403, "forbidden", "Solo el titular del cliente puede hacer esto."),
    });
    renderWithSession(<ClientSettingsPage />);

    expect((await screen.findByRole("alert")).textContent).toContain(
      "Solo el titular del cliente puede hacer esto.",
    );
    expect(screen.queryByRole("heading", { name: "Usuarios" })).toBeNull();

    api.on("GET /client", { body: ownClientOf() });
    api.on("GET /client/spaces", { body: { items: [] } });
    fireEvent.click(screen.getByRole("button", { name: "Reintentar" }));

    expect(await screen.findByRole("heading", { name: "Usuarios" })).toBeTruthy();
  });
});

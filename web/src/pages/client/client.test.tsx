// Pruebas de la configuración del cliente: usuarios (invitar con límite, reenviar, revocar,
// restaurar), espacios (crear, renombrar, archivar, restaurar) y exigir los dos pasos.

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

    expect(screen.getByText(/Usuarios adicionales: 2 de 2 \(límite alcanzado\)/)).toBeTruthy();
    // La titular no tiene acciones: no se puede revocar a sí misma.
    expect(within(rowOf("Ana Ejemplo")).queryAllByRole("button")).toHaveLength(0);
    expect(within(rowOf("Ana Ejemplo")).getByText("Titular")).toBeTruthy();
    expect(
      within(rowOf("Luis Ejemplo")).getByRole("button", { name: "Revocar acceso" }),
    ).toBeTruthy();
    // A la invitada se le puede reenviar la invitación o revocar el acceso.
    const invited = within(rowOf("Carla Ejemplo"));
    expect(invited.getByText("Invitado")).toBeTruthy();
    expect(invited.getByText(/Su invitación vence el \d{2} dic 2026\./)).toBeTruthy();
    expect(invited.getByRole("button", { name: "Reenviar invitación" })).toBeTruthy();
    expect(invited.getByRole("button", { name: "Revocar acceso" })).toBeTruthy();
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

  it("cuando el cliente ya llegó a su límite, muestra la explicación del servidor", async () => {
    const limit =
      "Tu cliente ya tiene sus 2 usuarios adicionales. Para invitar a alguien más, revoca el acceso de otro usuario o pide al administrador de Konto que aumente el límite.";
    fakeApi({ "POST /client/users": apiError(409, "conflict", limit) });
    const onChanged = vi.fn();
    renderWithSession(
      <ClientUsersCard
        client={ownClientOf({ extra_users: 2 })}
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
  it("avisa a la titular que también la obliga a ella y vuelve a leer la sesión", async () => {
    const api = fakeApi({ "PATCH /client": { body: ownClientOf({ require_2fa: true }) } });
    const onChanged = vi.fn();
    const { context } = renderWithSession(
      <RequireTwoFactorCard
        client={ownClientOf()}
        onChanged={onChanged}
      />,
    );
    expect(screen.getByText("Opcional")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Exigirla a todos" }));
    const dialog = within(
      screen.getByRole("dialog", { name: "Exigir la verificación en dos pasos" }),
    );
    expect(dialog.getByText("También te obliga a ti.")).toBeTruthy();
    expect(dialog.getByText(/Usuarios que todavía no la tienen activa: 2\./)).toBeTruthy();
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

  it("si la titular ya tiene los dos pasos, no le advierte nada sobre ella", () => {
    fakeApi();
    const client = ownClientOf({
      users: [
        clientUserOf({ id: "u-ana", is_client_owner: true, two_factor_enabled: true }),
        clientUserOf({ two_factor_enabled: true }),
        // Quien tiene el acceso revocado no entra: no cuenta entre los que faltan.
        clientUserOf({ id: "u-raul", status: "disabled" }),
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
    expect(dialog.queryByText("También te obliga a ti.")).toBeNull();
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

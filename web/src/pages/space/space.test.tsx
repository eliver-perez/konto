// Pruebas de la configuración del espacio (miembros y roles, personas, zona horaria) y de
// su bitácora, con la API simulada.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import type { AuditItem, MemberList, PeopleList } from "../../lib/types";
import { apiError, fakeApi } from "../../test/fakeApi";
import { memberOf, personOf, sessionOf, spaceOf } from "../../test/fixtures";
import { renderWithSession } from "../../test/render";
import { MembersPage } from "./MembersPage";
import { PeoplePage } from "./PeoplePage";
import { SpaceAuditPage } from "./SpaceAuditPage";
import { SpaceGeneralPage } from "./SpaceGeneralPage";

/** Claves de color que entrega el servidor (internal/spaces/people.go). */
const COLORS = ["blue", "green", "orange", "purple"];

/** La titular del cliente como miembro: siempre es Titular del espacio. */
const ANA = memberOf({
  user_id: "u-ana",
  name: "Ana Ejemplo",
  email: "ana@ejemplo.test",
  role: "owner",
  is_client_owner: true,
  person_id: "p-ana",
  person_name: "Ana Ejemplo",
});

/** Un usuario del cliente que todavía no tiene rol en el espacio. */
const CARLA = {
  user_id: "u-carla",
  name: "Carla Ejemplo",
  email: "carla@ejemplo.test",
  status: "active",
} as const;

/** Arma la respuesta de GET /spaces/{id}/members. */
function memberListOf(changes: Partial<MemberList> = {}): MemberList {
  return { members: [ANA, memberOf()], candidates: [CARLA], can_grant_owner: true, ...changes };
}

/** Arma la respuesta de GET /spaces/{id}/people. */
function peopleOf(changes: Partial<PeopleList> = {}): PeopleList {
  return {
    items: [
      personOf({
        id: "p-ana",
        name: "Ana Ejemplo",
        color: "blue",
        user_id: "u-ana",
        user_name: "Ana Ejemplo",
      }),
      personOf(),
    ],
    colors: COLORS,
    ...changes,
  };
}

/** Dibuja una pantalla del espacio «Casa», con la titular de ejemplo como su Titular. */
function renderInSpace(ui: React.ReactNode, space = spaceOf()) {
  return renderWithSession(ui, sessionOf(), "/", { current: space });
}

/** Devuelve la fila de la tabla que contiene un texto. */
function rowOf(text: string): HTMLElement {
  const row = screen.getAllByText(text)[0]?.closest("tr");
  if (!row) {
    throw new Error(`no hay una fila con «${text}»`);
  }
  return row;
}

/** Devuelve los textos de las opciones de una lista desplegable. */
function optionsOf(select: HTMLElement): string[] {
  return Array.from((select as HTMLSelectElement).options, (option) => option.text);
}

describe("miembros y roles", () => {
  it("muestra a los miembros con su rol y su persona; la titular del cliente no se cambia", async () => {
    fakeApi({
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "GET /spaces/e-casa/people": { body: peopleOf() },
    });
    renderInSpace(<MembersPage />);

    const owner = within(
      (await screen.findByText("ana@ejemplo.test")).closest("tr") as HTMLElement,
    );
    expect(owner.getByText("Titular")).toBeTruthy();
    expect(owner.getByText("Titular del cliente")).toBeTruthy();
    expect(owner.queryAllByRole("button")).toHaveLength(0);
    const editor = within(rowOf("luis@ejemplo.test"));
    expect(editor.getByText("Editor")).toBeTruthy();
    expect(editor.getByRole("button", { name: "Cambiar rol" })).toBeTruthy();
    expect(editor.getByRole("button", { name: "Quitar" })).toBeTruthy();
  });

  it("agrega a un usuario del cliente con el rol elegido; por omisión, Lector", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "GET /spaces/e-casa/people": { body: peopleOf({ items: [] }) },
      "PUT /spaces/e-casa/members/u-carla": {
        body: memberOf({ user_id: "u-carla", name: "Carla Ejemplo", role: "viewer" }),
      },
    });
    renderInSpace(<MembersPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Agregar miembro" }));

    const dialog = within(screen.getByRole("dialog", { name: "Agregar miembro" }));
    expect(optionsOf(dialog.getByLabelText("Usuario"))).toEqual([
      "Carla Ejemplo · carla@ejemplo.test",
    ]);
    // La titular del cliente puede dar el rol Titular.
    expect(optionsOf(dialog.getByLabelText("Rol"))).toEqual(["Titular", "Editor", "Lector"]);
    expect((dialog.getByLabelText("Rol") as HTMLSelectElement).value).toBe("viewer");
    // Sin personas sin usuario no hay nada que ligar: no se ofrece el campo.
    expect(dialog.queryByLabelText("Persona")).toBeNull();
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));

    expect(await screen.findByText("Carla Ejemplo ahora es Lector de este espacio.")).toBeTruthy();
    expect(api.lastCall("PUT /spaces/e-casa/members/u-carla").body).toEqual({ role: "viewer" });
    // La lista se vuelve a leer para mostrar al miembro nuevo con su persona.
    expect(api.callsTo("GET /spaces/e-casa/members")).toHaveLength(2);
  });

  it("al agregar se puede ligar a una persona que ya existía sin usuario", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "GET /spaces/e-casa/people": {
        body: peopleOf({
          items: [
            personOf({ id: "p-carla", name: "Carla" }),
            personOf({ id: "p-vieja", name: "Abuela", archived_at: "2026-12-01T18:00:00Z" }),
            personOf({
              id: "p-ana",
              name: "Ana Ejemplo",
              user_id: "u-ana",
              user_name: "Ana Ejemplo",
            }),
          ],
        }),
      },
      "PUT /spaces/e-casa/members/u-carla": {
        body: memberOf({ user_id: "u-carla", name: "Carla Ejemplo", role: "editor" }),
      },
    });
    renderInSpace(<MembersPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Agregar miembro" }));

    const dialog = within(screen.getByRole("dialog", { name: "Agregar miembro" }));
    // Solo se ofrecen las personas en uso que no tienen usuario.
    expect(optionsOf(await dialog.findByLabelText("Persona"))).toEqual([
      "Crear una persona con su nombre",
      "Carla",
    ]);
    fireEvent.change(dialog.getByLabelText("Rol"), { target: { value: "editor" } });
    fireEvent.change(dialog.getByLabelText("Persona"), { target: { value: "p-carla" } });
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));

    await screen.findByText("Carla Ejemplo ahora es Editor de este espacio.");
    expect(api.lastCall("PUT /spaces/e-casa/members/u-carla").body).toEqual({
      role: "editor",
      person_id: "p-carla",
    });
  });

  it("quien es Titular solo por rol no ofrece el rol Titular ni cambia a otro Titular", async () => {
    fakeApi({
      "GET /spaces/e-casa/members": {
        body: memberListOf({
          members: [
            ANA,
            memberOf({
              user_id: "u-carla",
              name: "Carla Ejemplo",
              email: "carla@ejemplo.test",
              role: "owner",
            }),
            memberOf(),
          ],
          candidates: [
            { ...CARLA, user_id: "u-raul", name: "Raúl Ejemplo", email: "raul@ejemplo.test" },
          ],
          can_grant_owner: false,
        }),
      },
      "GET /spaces/e-casa/people": { body: peopleOf() },
    });
    renderInSpace(<MembersPage />);

    await screen.findByText("ana@ejemplo.test");
    expect(within(rowOf("carla@ejemplo.test")).queryAllByRole("button")).toHaveLength(0);
    expect(within(rowOf("luis@ejemplo.test")).getAllByRole("button")).toHaveLength(2);
    expect(
      screen.getByText("El rol Titular solo lo da y lo quita el titular del cliente."),
    ).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Agregar miembro" }));
    const dialog = within(screen.getByRole("dialog", { name: "Agregar miembro" }));
    expect(optionsOf(dialog.getByLabelText("Rol"))).toEqual(["Editor", "Lector"]);
  });

  it("no ofrece agregar a quien tiene el acceso revocado", async () => {
    fakeApi({
      "GET /spaces/e-casa/members": {
        body: memberListOf({ candidates: [{ ...CARLA, status: "disabled" }] }),
      },
      "GET /spaces/e-casa/people": { body: peopleOf() },
    });
    renderInSpace(<MembersPage />);

    await screen.findByText("ana@ejemplo.test");
    expect(screen.queryByRole("button", { name: "Agregar miembro" })).toBeNull();
    expect(screen.getByText(/ya tienen rol en este espacio/)).toBeTruthy();
  });

  it("cambia el rol de un miembro y no llama al servidor si quedó igual", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "GET /spaces/e-casa/people": { body: peopleOf() },
      "PUT /spaces/e-casa/members/u-luis": { body: memberOf({ role: "viewer" }) },
    });
    renderInSpace(<MembersPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Cambiar rol" }));

    let dialog = within(screen.getByRole("dialog", { name: "Cambiar el rol de Luis Ejemplo" }));
    expect((dialog.getByLabelText("Rol") as HTMLSelectElement).value).toBe("editor");
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(api.callsTo("PUT /spaces/e-casa/members/u-luis")).toHaveLength(0);

    fireEvent.click(screen.getByRole("button", { name: "Cambiar rol" }));
    dialog = within(screen.getByRole("dialog", { name: "Cambiar el rol de Luis Ejemplo" }));
    fireEvent.change(dialog.getByLabelText("Rol"), { target: { value: "viewer" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));

    expect(await screen.findByText("Luis Ejemplo ahora es Lector de este espacio.")).toBeTruthy();
    expect(api.lastCall("PUT /spaces/e-casa/members/u-luis").body).toEqual({ role: "viewer" });
  });

  it("quitar a un miembro se confirma y dice qué se conserva", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "GET /spaces/e-casa/people": { body: peopleOf() },
      "DELETE /spaces/e-casa/members/u-luis": { status: 204 },
    });
    renderInSpace(<MembersPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Quitar" }));

    const dialog = within(
      screen.getByRole("dialog", { name: "Quitar a Luis Ejemplo del espacio" }),
    );
    expect(dialog.getByText(/Su persona y lo que haya capturado se conservan/)).toBeTruthy();
    expect(api.callsTo("DELETE /spaces/e-casa/members/u-luis")).toHaveLength(0);
    fireEvent.click(dialog.getByRole("button", { name: "Quitar" }));

    expect(await screen.findByText("Luis Ejemplo ya no tiene acceso a este espacio.")).toBeTruthy();
    expect(api.callsTo("DELETE /spaces/e-casa/members/u-luis")).toHaveLength(1);
  });

  it("si el servidor rechaza el cambio, el motivo queda en el diálogo", async () => {
    fakeApi({
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "GET /spaces/e-casa/people": { body: peopleOf() },
      "DELETE /spaces/e-casa/members/u-luis": apiError(
        409,
        "space_archived",
        "El espacio está archivado. El titular del cliente puede restaurarlo.",
      ),
    });
    renderInSpace(<MembersPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Quitar" }));

    const dialog = within(
      screen.getByRole("dialog", { name: "Quitar a Luis Ejemplo del espacio" }),
    );
    fireEvent.click(dialog.getByRole("button", { name: "Quitar" }));

    expect((await dialog.findByRole("alert")).textContent).toContain("El espacio está archivado.");
  });
});

describe("personas", () => {
  it("lista a las personas con su color, su usuario y las archivadas al final", async () => {
    fakeApi({
      "GET /spaces/e-casa/people": {
        body: peopleOf({
          items: [
            personOf({
              id: "p-ana",
              name: "Ana Ejemplo",
              color: "blue",
              user_id: "u-ana",
              user_name: "Ana Ejemplo",
            }),
            personOf(),
            personOf({
              id: "p-vieja",
              name: "Abuela",
              color: "purple",
              archived_at: "2026-12-01T18:00:00Z",
            }),
          ],
        }),
      },
      "GET /spaces/e-casa/members": { body: memberListOf() },
    });
    const { container } = renderInSpace(<PeoplePage />);

    const sofia = within((await screen.findByText("Sofía")).closest("tr") as HTMLElement);
    expect(sofia.getByRole("button", { name: "Editar" })).toBeTruthy();
    expect(sofia.getByRole("button", { name: "Archivar" })).toBeTruthy();
    expect(container.querySelectorAll(".person-color--green")).toHaveLength(1);
    expect(container.querySelectorAll(".person-color--blue")).toHaveLength(1);
    const archived = within(rowOf("Abuela"));
    expect(archived.getByText("Archivada")).toBeTruthy();
    expect(archived.getAllByRole("button")).toHaveLength(1);
    expect(archived.getByRole("button", { name: "Restaurar" })).toBeTruthy();
  });

  it("agrega una persona sin usuario; sin elegir color lo decide el servidor", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/people": { body: peopleOf() },
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "POST /spaces/e-casa/people": {
        status: 201,
        body: personOf({ id: "p-mateo", name: "Mateo" }),
      },
    });
    renderInSpace(<PeoplePage />);
    fireEvent.click(await screen.findByRole("button", { name: "Agregar persona" }));

    const dialog = within(screen.getByRole("dialog", { name: "Agregar persona" }));
    expect((dialog.getByLabelText("Automático") as HTMLInputElement).checked).toBe(true);
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: " Mateo " } });
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));

    expect(await screen.findByText("Se agregó a Mateo.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/people").body).toEqual({ name: "Mateo" });
  });

  it("agrega una persona con el color elegido por su nombre", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/people": { body: peopleOf() },
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "POST /spaces/e-casa/people": {
        status: 201,
        body: personOf({ id: "p-mateo", name: "Mateo" }),
      },
    });
    renderInSpace(<PeoplePage />);
    fireEvent.click(await screen.findByRole("button", { name: "Agregar persona" }));

    const dialog = within(screen.getByRole("dialog", { name: "Agregar persona" }));
    // Cada color se ofrece con su nombre escrito, no solo con el punto.
    expect(within(dialog.getByRole("group", { name: "Color" })).getAllByRole("radio")).toHaveLength(
      COLORS.length + 1,
    );
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: "Mateo" } });
    fireEvent.click(dialog.getByLabelText("Naranja"));
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));

    await screen.findByText("Se agregó a Mateo.");
    expect(api.lastCall("POST /spaces/e-casa/people").body).toEqual({
      name: "Mateo",
      color: "orange",
    });
  });

  it("al editar manda solo lo que cambió y no llama al servidor si nada cambió", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/people": { body: peopleOf() },
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "PATCH /spaces/e-casa/people/p-sofia": { body: personOf({ color: "purple" }) },
    });
    renderInSpace(<PeoplePage />);
    fireEvent.click(
      within((await screen.findByText("Sofía")).closest("tr") as HTMLElement).getByRole("button", {
        name: "Editar",
      }),
    );

    let dialog = within(screen.getByRole("dialog", { name: "Editar persona" }));
    // Al editar ya tiene color: no se ofrece «Automático».
    expect(dialog.queryByLabelText("Automático")).toBeNull();
    expect((dialog.getByLabelText("Verde") as HTMLInputElement).checked).toBe(true);
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(api.callsTo("PATCH /spaces/e-casa/people/p-sofia")).toHaveLength(0);

    fireEvent.click(within(rowOf("Sofía")).getByRole("button", { name: "Editar" }));
    dialog = within(screen.getByRole("dialog", { name: "Editar persona" }));
    fireEvent.click(dialog.getByLabelText("Morado"));
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));

    expect(await screen.findByText("Los cambios de Sofía quedaron guardados.")).toBeTruthy();
    expect(api.lastCall("PATCH /spaces/e-casa/people/p-sofia").body).toEqual({ color: "purple" });
  });

  it("liga y desliga el usuario de una persona", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/people": {
        body: peopleOf({
          items: [
            personOf({ id: "p-luis", name: "Luis", user_id: "u-luis", user_name: "Luis Ejemplo" }),
            personOf(),
          ],
        }),
      },
      // Carla es miembro pero todavía no tiene persona: se le puede ligar una.
      "GET /spaces/e-casa/members": {
        body: memberListOf({
          members: [
            ANA,
            memberOf(),
            memberOf({ user_id: "u-carla", name: "Carla Ejemplo", person_id: "", person_name: "" }),
          ],
        }),
      },
      "PATCH /spaces/e-casa/people/p-luis": { body: personOf({ id: "p-luis", name: "Luis" }) },
      "PATCH /spaces/e-casa/people/p-sofia": {
        body: personOf({ user_id: "u-carla", user_name: "Carla Ejemplo" }),
      },
    });
    renderInSpace(<PeoplePage />);
    await screen.findByText("Sofía");

    // Luis ya tiene usuario: se le puede quitar.
    fireEvent.click(within(rowOf("Luis")).getByRole("button", { name: "Editar" }));
    let dialog = within(screen.getByRole("dialog", { name: "Editar persona" }));
    expect(optionsOf(dialog.getByLabelText("Usuario ligado"))).toEqual([
      "Sin usuario",
      "Luis Ejemplo",
      "Carla Ejemplo",
    ]);
    fireEvent.change(dialog.getByLabelText("Usuario ligado"), { target: { value: "" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));
    await waitFor(() =>
      expect(api.lastCall("PATCH /spaces/e-casa/people/p-luis").body).toEqual({ user_id: "" }),
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    // A Sofía solo se le ofrece quien todavía no tiene persona.
    fireEvent.click(within(rowOf("Sofía")).getByRole("button", { name: "Editar" }));
    dialog = within(screen.getByRole("dialog", { name: "Editar persona" }));
    expect(optionsOf(dialog.getByLabelText("Usuario ligado"))).toEqual([
      "Sin usuario",
      "Carla Ejemplo",
    ]);
    fireEvent.change(dialog.getByLabelText("Usuario ligado"), { target: { value: "u-carla" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));
    await waitFor(() =>
      expect(api.lastCall("PATCH /spaces/e-casa/people/p-sofia").body).toEqual({
        user_id: "u-carla",
      }),
    );
  });

  it("archiva a una persona con confirmación y la restaura", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/people": {
        body: peopleOf({
          items: [
            personOf(),
            personOf({ id: "p-vieja", name: "Abuela", archived_at: "2026-12-01T18:00:00Z" }),
          ],
        }),
      },
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "POST /spaces/e-casa/people/p-sofia/archive": {
        body: personOf({ archived_at: "2026-12-09T18:00:00Z" }),
      },
      "POST /spaces/e-casa/people/p-vieja/restore": {
        body: personOf({ id: "p-vieja", name: "Abuela" }),
      },
    });
    renderInSpace(<PeoplePage />);
    await screen.findByText("Sofía");

    fireEvent.click(screen.getByRole("button", { name: "Archivar" }));
    let dialog = within(screen.getByRole("dialog", { name: "Archivar a Sofía" }));
    expect(dialog.getByText(/Lo que ya tiene a su nombre se conserva/)).toBeTruthy();
    fireEvent.click(dialog.getByRole("button", { name: "Archivar" }));
    expect(await screen.findByText("Sofía quedó archivada.")).toBeTruthy();
    expect(api.callsTo("POST /spaces/e-casa/people/p-sofia/archive")).toHaveLength(1);

    fireEvent.click(screen.getByRole("button", { name: "Restaurar" }));
    dialog = within(screen.getByRole("dialog", { name: "Restaurar a Abuela" }));
    fireEvent.click(dialog.getByRole("button", { name: "Restaurar" }));
    expect(await screen.findByText("Abuela quedó restaurada.")).toBeTruthy();
    expect(api.callsTo("POST /spaces/e-casa/people/p-vieja/restore")).toHaveLength(1);
  });

  it("un nombre repetido se marca en el campo con el mensaje del servidor", async () => {
    fakeApi({
      "GET /spaces/e-casa/people": { body: peopleOf() },
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "POST /spaces/e-casa/people": apiError(
        400,
        "validation_failed",
        "Revisa los datos marcados.",
        {
          fields: { name: "Ya hay una persona con ese nombre en este espacio." },
        },
      ),
    });
    renderInSpace(<PeoplePage />);
    fireEvent.click(await screen.findByRole("button", { name: "Agregar persona" }));

    const dialog = within(screen.getByRole("dialog", { name: "Agregar persona" }));
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: "Sofía" } });
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));

    expect(
      await dialog.findByText("Ya hay una persona con ese nombre en este espacio."),
    ).toBeTruthy();
    expect(dialog.getByLabelText("Nombre").getAttribute("aria-invalid")).toBe("true");
  });
});

describe("datos generales del espacio", () => {
  it("cambia la zona horaria y avisa al selector para que la lea de nuevo", async () => {
    const api = fakeApi({
      "PATCH /spaces/e-casa": { body: spaceOf({ timezone: "America/Tijuana" }) },
    });
    const { spaces } = renderInSpace(<SpaceGeneralPage />);

    expect(screen.getByText("MXN")).toBeTruthy();
    const save = screen.getByRole("button", { name: "Guardar" });
    // Sin cambios no hay nada que guardar.
    expect(save.hasAttribute("disabled")).toBe(true);
    fireEvent.change(screen.getByLabelText("Zona horaria del espacio"), {
      target: { value: "America/Tijuana" },
    });
    fireEvent.click(save);

    expect(await screen.findByText("La zona horaria quedó guardada.")).toBeTruthy();
    expect(api.lastCall("PATCH /spaces/e-casa").body).toEqual({ timezone: "America/Tijuana" });
    expect(spaces.reload).toHaveBeenCalledTimes(1);
  });

  it("conserva una zona horaria que no está en la lista de México", () => {
    fakeApi();
    renderInSpace(<SpaceGeneralPage />, spaceOf({ timezone: "Europe/Madrid" }));

    const select = screen.getByLabelText("Zona horaria del espacio") as HTMLSelectElement;
    expect(select.value).toBe("Europe/Madrid");
    expect(optionsOf(select)[0]).toBe("Europe/Madrid");
  });

  it("cambia el umbral de gasto hormiga", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/analysis-settings": {
        body: { ant_expense_threshold_cents: 20_000, currency: "MXN" },
      },
      "PUT /spaces/e-casa/analysis-settings": {
        body: { ant_expense_threshold_cents: 15_000, currency: "MXN" },
      },
    });
    renderInSpace(<SpaceGeneralPage />);

    const field = (await screen.findByLabelText(
      "Umbral de gasto hormiga (MXN)",
    )) as HTMLInputElement;
    expect(field.value).toBe("200.00");
    const card = within(
      screen.getByRole("heading", { name: "Gasto hormiga" }).closest("section") as HTMLElement,
    );
    const save = card.getByRole("button", { name: "Guardar" });
    expect(save.hasAttribute("disabled")).toBe(true);
    fireEvent.change(field, { target: { value: "doscientos" } });
    fireEvent.click(save);
    expect(await card.findByText("Escribe un importe, como 200.00.")).toBeTruthy();
    expect(api.callsTo("PUT /spaces/e-casa/analysis-settings")).toHaveLength(0);

    fireEvent.change(field, { target: { value: "150" } });
    fireEvent.click(save);
    expect(await card.findByText("El umbral de gasto hormiga quedó guardado.")).toBeTruthy();
    expect(api.lastCall("PUT /spaces/e-casa/analysis-settings").body).toEqual({
      ant_expense_threshold_cents: 15_000,
    });
    expect(save.hasAttribute("disabled")).toBe(true);
  });
});

/** Arma un registro de la bitácora del espacio. */
function auditItemOf(changes: Partial<AuditItem> = {}): AuditItem {
  return {
    id: "a-1",
    created_at: "2026-12-10T03:30:00Z",
    action: "member.role_changed",
    entity: "member",
    entity_id: "u-luis",
    actor_id: "u-ana",
    actor_name: "Ana Ejemplo",
    actor_email: "ana@ejemplo.test",
    target: "Luis Ejemplo",
    client_name: "",
    ip: "203.0.113.7",
    before: { role: "viewer" },
    after: { role: "editor" },
    ...changes,
  };
}

describe("bitácora del espacio", () => {
  it("muestra quién hizo cada cambio, con el antes y el después y la fecha en la zona del espacio", async () => {
    fakeApi({
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "GET /spaces/e-casa/audit": {
        body: {
          items: [
            auditItemOf(),
            auditItemOf({
              id: "a-2",
              action: "person.updated",
              entity: "person",
              entity_id: "p-sofia",
              target: "Sofía",
              before: { color: "green", user_id: null },
              after: { color: "purple", user_id: "u-carla" },
            }),
            auditItemOf({
              id: "a-3",
              action: "space.updated",
              entity: "space",
              entity_id: "e-casa",
              target: "Casa",
              before: { timezone: "America/Monterrey" },
              after: { timezone: "America/Cancun" },
            }),
          ],
          next_cursor: "",
        },
      },
    });
    renderInSpace(<SpaceAuditPage />);

    // Los textos de las acciones también están en el filtro: se buscan dentro de la tabla.
    const table = within(await screen.findByRole("table"));
    const first = within(table.getByText("Rol cambiado").closest("tr") as HTMLElement);
    // 03:30 UTC del día 10 son las 21:30 del día 9 en Monterrey, la zona del espacio.
    expect(first.getByText("09 dic 2026, 21:30")).toBeTruthy();
    expect(first.getByText("Ana Ejemplo")).toBeTruthy();
    expect(first.getByText("Luis Ejemplo")).toBeTruthy();
    expect(first.getByText("Lector → Editor")).toBeTruthy();
    expect(first.getByText("203.0.113.7")).toBeTruthy();
    const second = within(table.getByText("Persona modificada").closest("tr") as HTMLElement);
    expect(second.getByText("Verde → Morado")).toBeTruthy();
    // El identificador del usuario ligado se muestra con su nombre.
    expect(await second.findByText("— → Carla Ejemplo")).toBeTruthy();
    // La zona horaria se muestra con el mismo nombre que en los formularios.
    const third = within(table.getByText("Espacio modificado").closest("tr") as HTMLElement);
    expect(third.getByText("Monterrey (centro) → Cancún (sureste)")).toBeTruthy();
    expect(screen.getByText(/fechas en la zona horaria del espacio: Monterrey/)).toBeTruthy();
  });

  it("filtra por fecha con los días de la zona del espacio, no del navegador", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "GET /spaces/e-casa/audit": { body: { items: [], next_cursor: "" } },
    });
    renderInSpace(<SpaceAuditPage />, spaceOf({ timezone: "America/Tijuana" }));
    await screen.findByText("No hay registros que coincidan con los filtros.");

    fireEvent.change(screen.getByLabelText("Desde"), { target: { value: "2026-12-01" } });
    fireEvent.change(screen.getByLabelText("Hasta"), { target: { value: "2026-12-09" } });

    await waitFor(() => {
      const query = api.lastCall("GET /spaces/e-casa/audit").query;
      // Tijuana va ocho horas detrás de UTC en diciembre; «hasta» incluye el día 9 completo.
      expect(query.get("from")).toBe("2026-12-01T08:00:00.000Z");
      expect(query.get("to")).toBe("2026-12-10T08:00:00.000Z");
    });
  });

  it("filtra por usuario, tipo de entidad y acción", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "GET /spaces/e-casa/audit": { body: { items: [], next_cursor: "" } },
    });
    renderInSpace(<SpaceAuditPage />);
    await screen.findByText("No hay registros que coincidan con los filtros.");
    // Sin filtros no se manda ninguno.
    expect(api.lastCall("GET /spaces/e-casa/audit").query.toString()).toBe("");

    // El filtro de usuario ofrece a todos los del cliente, tengan rol en el espacio o no.
    await waitFor(() =>
      expect(optionsOf(screen.getByLabelText("Usuario"))).toEqual([
        "Todos",
        "Ana Ejemplo",
        "Carla Ejemplo",
        "Luis Ejemplo",
      ]),
    );
    fireEvent.change(screen.getByLabelText("Usuario"), { target: { value: "u-luis" } });
    fireEvent.change(screen.getByLabelText("Tipo"), { target: { value: "person" } });
    // Con un tipo elegido solo se ofrecen sus acciones.
    expect(optionsOf(screen.getByLabelText("Acción"))).toEqual([
      "Todas",
      "Persona creada",
      "Persona modificada",
      "Persona archivada",
      "Persona restaurada",
    ]);
    fireEvent.change(screen.getByLabelText("Acción"), { target: { value: "person.archived" } });

    await waitFor(() => {
      const query = api.lastCall("GET /spaces/e-casa/audit").query;
      expect(query.get("user_id")).toBe("u-luis");
      expect(query.get("entity")).toBe("person");
      expect(query.get("action")).toBe("person.archived");
    });

    // Al cambiar de tipo, la acción elegida ya no aplica y se quita.
    fireEvent.change(screen.getByLabelText("Tipo"), { target: { value: "member" } });
    await waitFor(() => {
      const query = api.lastCall("GET /spaces/e-casa/audit").query;
      expect(query.get("entity")).toBe("member");
      expect(query.get("action")).toBeNull();
    });
    expect((screen.getByLabelText("Acción") as HTMLSelectElement).value).toBe("");
  });

  it("pide la página siguiente con el cursor y agrega sus registros", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/members": { body: memberListOf() },
    });
    api.on("GET /spaces/e-casa/audit", (call) =>
      call.query.get("cursor") === "siguiente"
        ? {
            body: { items: [auditItemOf({ id: "a-2", action: "space.created" })], next_cursor: "" },
          }
        : { body: { items: [auditItemOf()], next_cursor: "siguiente" } },
    );
    renderInSpace(<SpaceAuditPage />);
    const table = within(await screen.findByRole("table"));
    expect(table.getAllByRole("row")).toHaveLength(2);

    fireEvent.click(screen.getByRole("button", { name: "Cargar más" }));

    expect(await table.findByText("Espacio creado")).toBeTruthy();
    expect(table.getByText("Rol cambiado")).toBeTruthy();
    expect(api.lastCall("GET /spaces/e-casa/audit").query.get("cursor")).toBe("siguiente");
    expect(screen.queryByRole("button", { name: "Cargar más" })).toBeNull();
  });

  it("avisa cuando la fecha inicial es posterior a la final", async () => {
    fakeApi({
      "GET /spaces/e-casa/members": { body: memberListOf() },
      "GET /spaces/e-casa/audit": { body: { items: [], next_cursor: "" } },
    });
    renderInSpace(<SpaceAuditPage />);

    fireEvent.change(screen.getByLabelText("Desde"), { target: { value: "2026-12-09" } });
    fireEvent.change(screen.getByLabelText("Hasta"), { target: { value: "2026-12-01" } });

    expect(await screen.findByText(/La fecha inicial es posterior a la final/)).toBeTruthy();
  });

  it("muestra la bitácora aunque no se puedan leer los usuarios del filtro", async () => {
    fakeApi({
      "GET /spaces/e-casa/members": apiError(500, "internal_error", "Ocurrió un error inesperado."),
      "GET /spaces/e-casa/audit": { body: { items: [auditItemOf()], next_cursor: "" } },
    });
    renderInSpace(<SpaceAuditPage />);

    const table = within(await screen.findByRole("table"));
    expect(table.getByText("Rol cambiado")).toBeTruthy();
    expect(optionsOf(screen.getByLabelText("Usuario"))).toEqual(["Todos"]);
  });
});

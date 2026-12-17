// Pruebas de la bandeja «Por identificar»: la lista con lo que falta a cada movimiento, la
// edición rápida con la oferta de regla aprendida, la identificación por lote, el filtro por
// cuenta, las tarjetas del celular y lo que ve quien solo consulta. API simulada y datos
// sintéticos.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { Transaction } from "../../lib/ledgerTypes";
import { fakeApi, type FakeRoute } from "../../test/fakeApi";
import { personOf, sessionOf, spaceOf } from "../../test/fixtures";
import {
  accountOf,
  cardOf,
  catalogOf,
  categoriesOf,
  categoryOf,
  incomeSourceOf,
  transactionOf,
} from "../../test/ledgerFixtures";
import { simulateNarrowScreen } from "../../test/narrowScreen";
import { currentLocation, renderWithSession } from "../../test/render";
import { ToIdentifyPage } from "./ToIdentifyPage";

/** Un cargo del estado de cuenta sin categoría, con la persona del plástico. */
const RESTAURANTE = transactionOf({
  id: "t-rest",
  account_id: "a-oro",
  account_name: "Oro",
  account_kind: "credit_card",
  date: "2026-11-02",
  description: "RESTAURANTE EL FOGON",
  merchant_key: "RESTAURANTE EL FOGON",
  amount_cents: 118_000,
  category_id: null,
  category_name: "",
  source: "statement",
  status: "to_identify",
});

/** Un cargo del estado de cuenta sin categoría ni persona, que capturó otra persona. */
const CAFETERIA = transactionOf({
  id: "t-cafe",
  account_id: "a-oro",
  account_name: "Oro",
  account_kind: "credit_card",
  date: "2026-10-20",
  description: "CAFETERIA LA TAZA",
  merchant_key: "CAFETERIA LA TAZA",
  amount_cents: 35_000,
  category_id: null,
  category_name: "",
  person_id: null,
  person_name: "",
  source: "statement",
  status: "to_identify",
  created_by: "u-luis",
  can_edit: false,
});

/** Un ingreso de captura rápida con «Sin categoría», que tampoco cuenta como identificado. */
const DEPOSITO = transactionOf({
  id: "t-dep",
  date: "2026-12-01",
  description: "DEPOSITO",
  merchant_key: "DEPOSITO",
  direction: "in",
  type: "income",
  amount_cents: 50_000,
  category_id: "c-sin-categoria",
  category_name: "Sin categoría",
  source: "quick",
  status: "to_identify",
});

/** Respuestas de las listas que pide la bandeja. */
function inboxRoutes(items: Transaction[] = [RESTAURANTE, CAFETERIA, DEPOSITO]) {
  const routes: Record<string, FakeRoute> = {
    "GET /spaces/e-casa/accounts": { body: { items: [accountOf(), cardOf()] } },
    "GET /spaces/e-casa/categories": {
      body: {
        items: [
          ...categoriesOf(),
          categoryOf({
            id: "c-sin-categoria",
            name: "Sin categoría",
            kind: "income",
            is_system: true,
            system_key: "uncategorized",
          }),
        ],
      },
    },
    "GET /spaces/e-casa/people": {
      body: {
        items: [
          personOf({ id: "p-ana", name: "Ana Ejemplo", user_id: "u-ana" }),
          personOf({ id: "p-luis", name: "Luis Ejemplo", user_id: "u-luis" }),
        ],
        colors: ["blue"],
      },
    },
    "GET /spaces/e-casa/income-sources": { body: { items: [incomeSourceOf()] } },
    "GET /catalog": { body: catalogOf() },
    "GET /spaces/e-casa/transactions": { body: { items, next_cursor: "" } },
  };
  return routes;
}

/** Dibuja la bandeja del espacio «Casa» con el rol dado. */
function renderInbox(role: "owner" | "editor" | "viewer" = "owner", path = "/por-identificar") {
  return renderWithSession(<ToIdentifyPage />, sessionOf(), path, {
    current: spaceOf({ role }),
  });
}

/** Devuelve la fila de la tabla que contiene un texto. */
function rowOf(text: string): HTMLElement {
  const row = screen.getAllByText(text)[0]?.closest("tr");
  if (!row) {
    throw new Error(`no hay una fila con «${text}»`);
  }
  return row;
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("bandeja «Por identificar»", () => {
  it("pide solo lo pendiente y dice qué le falta a cada movimiento", async () => {
    const api = fakeApi(inboxRoutes());
    renderInbox();

    await screen.findByText("RESTAURANTE EL FOGON");
    expect(api.lastCall("GET /spaces/e-casa/transactions").query.get("status")).toBe("to_identify");
    const restaurante = within(rowOf("RESTAURANTE EL FOGON"));
    expect(restaurante.getByText("Falta categoría")).toBeTruthy();
    expect(restaurante.getByText("Estado de cuenta")).toBeTruthy();
    expect(restaurante.getByText("-$1,180.00")).toBeTruthy();
    expect(within(rowOf("CAFETERIA LA TAZA")).getByText("Falta categoría y persona")).toBeTruthy();
    // «Sin categoría» no cuenta como identificada.
    const deposito = within(rowOf("DEPOSITO"));
    expect(deposito.getByText("Falta categoría")).toBeTruthy();
    expect(deposito.getByText("Captura rápida")).toBeTruthy();
    // Lo que capturó otro Editor no se puede tocar desde aquí.
    expect(
      within(rowOf("CAFETERIA LA TAZA")).getByText("Lo identifica quien lo capturó o el Titular"),
    ).toBeTruthy();
  });

  it("la edición rápida confirma el movimiento y ofrece la regla del comercio", async () => {
    const api = fakeApi({
      ...inboxRoutes(),
      "POST /spaces/e-casa/transactions/t-rest/identify": {
        body: {
          ...RESTAURANTE,
          category_id: "c-restaurantes",
          category_name: "Restaurantes",
          status: "confirmed",
        },
      },
      "POST /spaces/e-casa/rules/learn": { body: {} },
    });
    renderInbox();
    await screen.findByText("RESTAURANTE EL FOGON");
    fireEvent.click(
      within(rowOf("RESTAURANTE EL FOGON")).getByRole("button", { name: "Identificar" }),
    );

    const dialog = within(await screen.findByRole("dialog", { name: "Identificar el movimiento" }));
    // Un gasto solo ofrece categorías de gasto.
    expect(dialog.queryByRole("option", { name: "Sueldo" })).toBeNull();
    fireEvent.change(dialog.getByLabelText("Categoría"), { target: { value: "c-restaurantes" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));

    await screen.findByText("El movimiento quedó identificado y salió de la bandeja.");
    expect(api.lastCall("POST /spaces/e-casa/transactions/t-rest/identify").body).toEqual({
      category_id: "c-restaurantes",
      person_id: "p-ana",
    });
    expect(screen.queryByText("RESTAURANTE EL FOGON")).toBeNull();

    expect(
      screen.getByText("¿Aplicar a futuros movimientos de RESTAURANTE EL FOGON?"),
    ).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Sí, crear la regla" }));
    expect(
      await screen.findByText(
        "Listo: los próximos movimientos de RESTAURANTE EL FOGON irán a «Restaurantes».",
      ),
    ).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/rules/learn").body).toEqual({
      transaction_id: "t-rest",
    });
  });

  it("si todavía falta algo, el movimiento se queda con lo que le falta", async () => {
    const cafe = { ...CAFETERIA, can_edit: true };
    fakeApi({
      ...inboxRoutes([cafe]),
      "POST /spaces/e-casa/transactions/t-cafe/identify": {
        body: { ...cafe, person_id: "p-luis", person_name: "Luis Ejemplo" },
      },
    });
    renderInbox("editor");
    await screen.findByText("CAFETERIA LA TAZA");
    fireEvent.click(screen.getByRole("button", { name: "Identificar" }));

    const dialog = within(await screen.findByRole("dialog", { name: "Identificar el movimiento" }));
    fireEvent.change(dialog.getByLabelText("Persona"), { target: { value: "p-luis" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));

    await screen.findByText("Se guardó. Falta categoría para confirmarlo.");
    const row = within(rowOf("CAFETERIA LA TAZA"));
    expect(row.getByText("Luis Ejemplo")).toBeTruthy();
    // El Editor no recibe la oferta de regla.
    expect(screen.queryByText(/Aplicar a futuros movimientos/)).toBeNull();
  });

  it("identifica por lote los elegidos y vuelve a leer la bandeja", async () => {
    const api = fakeApi({
      ...inboxRoutes(),
      "POST /spaces/e-casa/transactions/identify": { body: { updated: 1, skipped: 1 } },
    });
    renderInbox();
    await screen.findByText("RESTAURANTE EL FOGON");
    // Solo se eligen los que quien usa la aplicación puede cambiar.
    fireEvent.click(screen.getByRole("button", { name: "Elegir los 2 que puedo identificar" }));

    const batch = within(
      screen.getByRole("heading", { name: "2 movimientos elegidos" }).closest("section")!,
    );
    fireEvent.change(batch.getByLabelText("Categoría"), { target: { value: "c-comida" } });
    fireEvent.click(batch.getByRole("button", { name: "Aplicar a los elegidos" }));

    await screen.findByText(
      "Se actualizó 1 movimiento. 1 no se tocó: la categoría no es de su clase o no te toca cambiarlos.",
    );
    expect(api.lastCall("POST /spaces/e-casa/transactions/identify").body).toEqual({
      transaction_ids: ["t-rest", "t-dep"],
      category_id: "c-comida",
    });
    await waitFor(() => expect(api.callsTo("GET /spaces/e-casa/transactions")).toHaveLength(2));
    expect(screen.queryByRole("heading", { name: /movimientos elegidos/ })).toBeNull();
  });

  it("filtra por cuenta desde la dirección, como llega desde una importación", async () => {
    const api = fakeApi(inboxRoutes([RESTAURANTE]));
    const { container } = renderInbox("owner", "/por-identificar?cuenta=a-oro");

    await screen.findByText("RESTAURANTE EL FOGON");
    expect(api.lastCall("GET /spaces/e-casa/transactions").query.get("account_id")).toBe("a-oro");
    fireEvent.change(await screen.findByLabelText("Cuenta"), { target: { value: "" } });
    await waitFor(() => expect(currentLocation(container)).toBe("/por-identificar"));
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/transactions").query.get("account_id")).toBeNull(),
    );
  });

  it("en el celular son tarjetas y quien solo consulta no tiene acciones", async () => {
    simulateNarrowScreen();
    fakeApi(inboxRoutes());
    renderInbox("viewer");

    await screen.findByText("RESTAURANTE EL FOGON");
    expect(screen.queryByRole("table")).toBeNull();
    expect(screen.queryByRole("button", { name: "Identificar" })).toBeNull();
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(screen.queryByRole("button", { name: /que puedo identificar/ })).toBeNull();
  });

  it("sin pendientes lo dice", async () => {
    fakeApi(inboxRoutes([]));
    renderInbox();
    expect(
      await screen.findByText(
        "No hay movimientos por identificar. Todo tiene categoría y persona.",
      ),
    ).toBeTruthy();
  });
});

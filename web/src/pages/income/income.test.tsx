// Pruebas de la pantalla de ingresos (esperado contra recibido y fuentes), con la API simulada y
// datos sintéticos.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { monthOf, shiftMonth, todayInZone } from "../../lib/dates";
import type { IncomeMonth } from "../../lib/ledgerTypes";
import { fakeApi, type FakeRoute } from "../../test/fakeApi";
import { personOf, sessionOf, spaceOf } from "../../test/fixtures";
import {
  accountOf,
  cardOf,
  cashOf,
  catalogOf,
  categoriesOf,
  incomeSourceOf,
} from "../../test/ledgerFixtures";
import { renderWithSession } from "../../test/render";
import { IncomePage } from "./IncomePage";

/** Mes en curso en la zona del espacio de ejemplo. */
const CURRENT = monthOf(todayInZone("America/Monterrey"));

/** Arma la respuesta de GET /income: el sueldo con un pago de dos y una renta archivada. */
function incomeMonthOf(changes: Partial<IncomeMonth> = {}): IncomeMonth {
  return {
    month: CURRENT,
    currency: "MXN",
    sources: [
      {
        ...incomeSourceOf(),
        expected_cents: 3_000_000,
        received_cents: 1_500_000,
        received_count: 1,
      },
      {
        ...incomeSourceOf({
          id: "s-renta",
          name: "Renta",
          frequency: "monthly",
          expected_day: 1,
          archived_at: "2026-12-01T18:00:00Z",
        }),
        expected_cents: null,
        received_cents: 800_000,
        received_count: 1,
      },
    ],
    unassigned_cents: 50_000,
    unassigned_count: 2,
    expected_cents: 3_000_000,
    received_cents: 2_350_000,
    unconverted: 0,
    ...changes,
  };
}

/** Respuestas de las listas que piden los formularios. */
function optionRoutes(): Record<string, FakeRoute> {
  return {
    "GET /spaces/e-casa/accounts": { body: { items: [accountOf(), cashOf(), cardOf()] } },
    "GET /spaces/e-casa/categories": { body: { items: categoriesOf() } },
    "GET /spaces/e-casa/people": {
      body: { items: [personOf({ id: "p-ana", name: "Ana Ejemplo" })], colors: ["blue"] },
    },
    "GET /spaces/e-casa/income-sources": {
      body: {
        items: [
          incomeSourceOf(),
          incomeSourceOf({ id: "s-renta", name: "Renta", archived_at: "2026-12-01T18:00:00Z" }),
        ],
      },
    },
    "GET /catalog": { body: catalogOf() },
  };
}

/** Devuelve la fila de la tabla que contiene un texto. */
function rowOf(text: string): HTMLElement {
  const row = screen.getAllByText(text)[0]?.closest("tr");
  if (!row) {
    throw new Error(`no hay una fila con «${text}»`);
  }
  return row;
}

/** Dibuja una pantalla en el espacio «Casa» con el rol dado. */
function renderInSpace(ui: React.ReactNode, role: "owner" | "editor" | "viewer" = "owner") {
  return renderWithSession(ui, sessionOf(), "/ingresos", { current: spaceOf({ role }) });
}

describe("ingresos", () => {
  it("muestra esperado contra recibido de cada fuente y lo que entró sin fuente", async () => {
    fakeApi({ ...optionRoutes(), "GET /spaces/e-casa/income": { body: incomeMonthOf() } });
    renderInSpace(<IncomePage />);

    // La frecuencia y el día esperado van bajo el nombre de la fuente.
    expect(await screen.findByText("Quincenal · Días 15 y 30")).toBeTruthy();
    const sueldo = within(rowOf("Sueldo"));
    expect(sueldo.getByText("$30,000.00")).toBeTruthy();
    expect(sueldo.getByText("$15,000.00")).toBeTruthy();
    expect(sueldo.getByText("Parcial")).toBeTruthy();
    expect(within(rowOf("Renta")).getByText("Archivada")).toBeTruthy();
    expect(screen.getByText("Sin fuente")).toBeTruthy();
    expect(screen.getByText("2 ingresos")).toBeTruthy();
    // La fuente archivada se puede restaurar.
    const archived = within(
      screen.getByRole("heading", { name: "Fuentes archivadas" }).closest("section") as HTMLElement,
    );
    expect(archived.getByRole("button", { name: "Restaurar" })).toBeTruthy();
  });

  it("cambia de mes con las flechas", async () => {
    const api = fakeApi({
      ...optionRoutes(),
      "GET /spaces/e-casa/income": { body: incomeMonthOf() },
    });
    renderInSpace(<IncomePage />);
    await screen.findAllByText("Sueldo");
    expect(api.lastCall("GET /spaces/e-casa/income").query.get("month")).toBe(CURRENT);

    fireEvent.click(screen.getByRole("button", { name: "Mes anterior" }));
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/income").query.get("month")).toBe(
        shiftMonth(CURRENT, -1),
      ),
    );
  });

  it("el Titular agrega una fuente quincenal con su día", async () => {
    const api = fakeApi({
      ...optionRoutes(),
      "GET /spaces/e-casa/income": { body: incomeMonthOf() },
      "POST /spaces/e-casa/income-sources": {
        status: 201,
        body: incomeSourceOf({ id: "s-honorarios", name: "Honorarios" }),
      },
    });
    renderInSpace(<IncomePage />);
    fireEvent.click(await screen.findByRole("button", { name: "Agregar fuente" }));

    const dialog = within(screen.getByRole("dialog", { name: "Agregar fuente de ingreso" }));
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: "Honorarios" } });
    fireEvent.change(dialog.getByLabelText("Frecuencia"), { target: { value: "biweekly" } });
    fireEvent.change(dialog.getByLabelText("Importe esperado"), { target: { value: "8000" } });
    fireEvent.change(dialog.getByLabelText("Primer día de la quincena"), {
      target: { value: "5" },
    });
    fireEvent.change(dialog.getByLabelText("Cuenta donde se deposita"), {
      target: { value: "a-nomina" },
    });
    // Una tarjeta de crédito no se ofrece como cuenta de depósito.
    expect(
      Array.from(
        (dialog.getByLabelText("Cuenta donde se deposita") as HTMLSelectElement).options,
      ).map((option) => option.value),
    ).not.toContain("a-oro");
    fireEvent.click(dialog.getByLabelText("Es un ingreso del negocio"));
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));

    expect(await screen.findByText("Honorarios quedó guardada.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/income-sources").body).toEqual({
      name: "Honorarios",
      expected_amount_cents: 800_000,
      frequency: "biweekly",
      expected_day: 5,
      is_business: true,
      category_id: "",
      account_id: "a-nomina",
    });
  });

  it("quien no es Titular no administra fuentes, pero el Editor sí captura", async () => {
    fakeApi({ ...optionRoutes(), "GET /spaces/e-casa/income": { body: incomeMonthOf() } });
    renderInSpace(<IncomePage />, "editor");

    await screen.findAllByText("Sueldo");
    expect(screen.queryByRole("button", { name: "Agregar fuente" })).toBeNull();
    expect(within(rowOf("Sueldo")).queryByRole("button", { name: "Editar" })).toBeNull();
    expect(screen.getByRole("link", { name: "Capturar ingreso" }).getAttribute("href")).toBe(
      "/capturar?modo=ingreso",
    );
  });
});

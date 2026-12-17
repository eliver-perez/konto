// Pruebas de «Gastos fijos» (etapa 8): totales, sugerencias por confirmar, gastos fijos, MSI,
// alta manual y quién puede hacer qué, con la API simulada y datos sintéticos.

import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { fixedOf, seriesOf } from "../../test/analysisFixtures";
import { fakeApi, type FakeRoute } from "../../test/fakeApi";
import { personOf, sessionOf, spaceOf } from "../../test/fixtures";
import { accountOf, cardOf, catalogOf, categoriesOf } from "../../test/ledgerFixtures";
import { renderWithSession } from "../../test/render";
import { FixedExpensesPage } from "./FixedExpensesPage";

/** Respuestas de la vista y de las listas que piden los formularios. */
function routes(): Record<string, FakeRoute> {
  return {
    "GET /spaces/e-casa/fixed-expenses": { body: fixedOf() },
    "GET /spaces/e-casa/accounts": { body: { items: [accountOf(), cardOf()] } },
    "GET /spaces/e-casa/categories": { body: { items: categoriesOf() } },
    "GET /spaces/e-casa/people": {
      body: { items: [personOf({ id: "p-ana", name: "Ana Ejemplo" })], colors: ["blue"] },
    },
    "GET /spaces/e-casa/income-sources": { body: { items: [] } },
    "GET /catalog": { body: catalogOf() },
  };
}

/** Dibuja la pantalla en el espacio «Casa» con el rol dado. */
function renderPage(role: "owner" | "editor" | "viewer" = "owner") {
  return renderWithSession(<FixedExpensesPage />, sessionOf(), "/gastos-fijos", {
    current: spaceOf({ role }),
  });
}

/** Devuelve la tarjeta de la página con ese título. */
function cardNamed(title: string) {
  return within(screen.getByRole("heading", { name: title }).closest("section") as HTMLElement);
}

describe("gastos fijos", () => {
  it("muestra lo comprometido, las sugerencias, los gastos fijos y los MSI", async () => {
    fakeApi(routes());
    renderPage();

    expect(await screen.findByText("26 % del ingreso esperado")).toBeTruthy();
    expect(screen.getByText("$13,000.00")).toBeTruthy();
    const suggested = cardNamed("Cargos recurrentes por confirmar");
    expect(suggested.getByText("Netflix Com")).toBeTruthy();
    expect(suggested.getByRole("button", { name: "Confirmar" })).toBeTruthy();
    const fixed = cardNamed("Gastos fijos confirmados");
    expect(fixed.getByText("Renta")).toBeTruthy();
    expect(fixed.getByText("No llegó el cargo")).toBeTruthy();
    expect(cardNamed("Meses sin intereses").getByText("12 mensualidades")).toBeTruthy();
    expect(cardNamed("Terminados e ignorados").getByText("Smart Fit")).toBeTruthy();
  });

  it("el Titular confirma una sugerencia con nombre y categoría", async () => {
    const api = fakeApi({
      ...routes(),
      "POST /spaces/e-casa/recurring/r-netflix/confirm": {
        body: seriesOf({ name: "Netflix", status: "confirmed" }),
      },
    });
    renderPage();
    await screen.findByText("Netflix Com");
    fireEvent.click(
      cardNamed("Cargos recurrentes por confirmar").getByRole("button", { name: "Confirmar" }),
    );
    const dialog = within(
      await screen.findByRole("dialog", { name: "Confirmar gasto recurrente" }),
    );
    expect((dialog.getByLabelText("Nombre") as HTMLInputElement).value).toBe("Netflix Com");
    expect(dialog.queryByLabelText("Frecuencia")).toBeNull();
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: "Netflix" } });
    fireEvent.change(dialog.getByLabelText("Categoría"), { target: { value: "c-transporte" } });
    fireEvent.click(dialog.getByRole("button", { name: "Confirmar" }));

    expect(await screen.findByText("Netflix quedó en tus gastos fijos.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/recurring/r-netflix/confirm").body).toEqual({
      name: "Netflix",
      category_id: "c-transporte",
    });
  });

  it("el Titular agrega un gasto fijo a mano", async () => {
    const api = fakeApi({
      ...routes(),
      "POST /spaces/e-casa/recurring": {
        status: 201,
        body: seriesOf({
          id: "r-cole",
          name: "Colegiatura",
          source: "manual",
          status: "confirmed",
        }),
      },
    });
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Agregar gasto fijo" }));
    const dialog = within(await screen.findByRole("dialog", { name: "Agregar gasto fijo" }));
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: "Colegiatura" } });
    fireEvent.change(dialog.getByLabelText("Importe de cada pago"), {
      target: { value: "4500" },
    });
    fireEvent.change(dialog.getByLabelText("Siguiente pago"), { target: { value: "2027-01-10" } });
    fireEvent.change(dialog.getByLabelText("Cuenta con la que se paga"), {
      target: { value: "a-nomina" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));

    expect(await screen.findByText("Colegiatura quedó guardado.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/recurring").body).toEqual({
      name: "Colegiatura",
      category_id: "",
      frequency: "monthly",
      amount_cents: 450_000,
      next_expected_date: "2027-01-10",
      account_id: "a-nomina",
    });
  });

  it("ignorar y buscar ahora avisan con su resultado", async () => {
    const api = fakeApi({
      ...routes(),
      "POST /spaces/e-casa/recurring/r-netflix/ignore": {
        body: seriesOf({ status: "ignored" }),
      },
      "POST /spaces/e-casa/recurring/detect": {
        body: { created: 2, reopened: 0, updated: 1, date: "2026-12-14" },
      },
    });
    renderPage();
    await screen.findByText("Netflix Com");
    fireEvent.click(
      cardNamed("Cargos recurrentes por confirmar").getByRole("button", { name: "Ignorar" }),
    );
    expect(await screen.findByText("Netflix Com quedó ignorado: ya no se sugerirá.")).toBeTruthy();
    expect(api.callsTo("POST /spaces/e-casa/recurring/r-netflix/ignore")).toHaveLength(1);

    fireEvent.click(screen.getByRole("button", { name: "Buscar recurrentes ahora" }));
    expect(
      await screen.findByText("Se encontraron 2 cargos recurrentes nuevos por confirmar."),
    ).toBeTruthy();
  });

  it("quien no es Titular solo ve", async () => {
    fakeApi(routes());
    renderPage("editor");

    await screen.findByText("Netflix Com");
    expect(screen.queryByRole("button", { name: "Agregar gasto fijo" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Confirmar" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Terminar" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Volver a abrir" })).toBeNull();
  });
});

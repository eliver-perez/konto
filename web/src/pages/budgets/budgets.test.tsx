// Pruebas de «Topes» (etapa 8): avance de cada tope, topes apagados, alta, cambio y apagado por
// el Titular, y que los demás miembros solo los vean, con la API simulada y datos sintéticos.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { budgetOf, budgetsOf } from "../../test/analysisFixtures";
import { fakeApi, type FakeRoute } from "../../test/fakeApi";
import { personOf, sessionOf, spaceOf } from "../../test/fixtures";
import { accountOf, cardOf, catalogOf, categoriesOf } from "../../test/ledgerFixtures";
import { renderWithSession } from "../../test/render";
import { BudgetsPage } from "./BudgetsPage";

/** Respuestas de la vista y de las listas que pide el formulario. */
function routes(): Record<string, FakeRoute> {
  return {
    "GET /spaces/e-casa/budgets": { body: budgetsOf() },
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
  return renderWithSession(<BudgetsPage />, sessionOf(), "/topes", {
    current: spaceOf({ role }),
  });
}

/** Devuelve la tarjeta de la página con ese título. */
function cardNamed(title: string) {
  return within(screen.getByRole("heading", { name: title }).closest("section") as HTMLElement);
}

/** Devuelve los textos de las opciones de una lista desplegable. */
function optionsOf(select: HTMLElement): string[] {
  return Array.from((select as HTMLSelectElement).options, (option) => option.text);
}

describe("topes", () => {
  it("muestra el avance de cada tope y los apagados, sin botones para quien solo ve", async () => {
    fakeApi(routes());
    renderPage("viewer");

    await screen.findByText("Cerca del tope");
    const progress = cardNamed("Avance del mes");
    expect(progress.getByText("Quedan $900.00 · 82 % · primer aviso al 80 %")).toBeTruthy();
    expect(progress.getByText("Pasó el tope")).toBeTruthy();
    expect(progress.getByText("Se pasó por $500.00 · 125 % · primer aviso al 80 %")).toBeTruthy();
    expect(progress.getByRole("progressbar", { name: "Transporte: 125 % del tope" })).toBeTruthy();
    expect(cardNamed("Topes apagados").getByText("Viejos")).toBeTruthy();
    expect(screen.getByText("$7,000.00")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Poner tope" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Cambiar" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Apagar" })).toBeNull();
  });

  it("el Titular pone un tope a una categoría que no tiene", async () => {
    const api = fakeApi({
      ...routes(),
      "POST /spaces/e-casa/budgets": {
        status: 201,
        body: budgetOf({ id: "b-super", category_id: "c-super", category_name: "Súper" }),
      },
    });
    renderPage();
    await screen.findByText("Cerca del tope");
    const open = screen.getByRole("button", { name: "Poner tope" });
    await waitFor(() => expect(open.hasAttribute("disabled")).toBe(false));
    fireEvent.click(open);
    const dialog = within(await screen.findByRole("dialog", { name: "Poner tope" }));
    const category = dialog.getByLabelText("Categoría");
    expect(optionsOf(category)).toContain("Comida › Súper");
    expect(optionsOf(category)).not.toContain("Comida");
    expect(optionsOf(category)).not.toContain("Transporte");
    expect((dialog.getByLabelText("Primer aviso al (%)") as HTMLInputElement).value).toBe("80");

    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));
    expect(await dialog.findByText("Elige la categoría.")).toBeTruthy();
    expect(dialog.getByText("Escribe el tope del mes, como 3000.00.")).toBeTruthy();
    expect(api.callsTo("POST /spaces/e-casa/budgets")).toHaveLength(0);

    fireEvent.change(category, { target: { value: "c-super" } });
    fireEvent.change(dialog.getByLabelText("Tope del mes (MXN)"), { target: { value: "1500" } });
    fireEvent.change(dialog.getByLabelText("Primer aviso al (%)"), { target: { value: "90" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));

    expect(await screen.findByText("El tope de Súper quedó guardado.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/budgets").body).toEqual({
      category_id: "c-super",
      monthly_limit_cents: 150_000,
      alert_at_percent: 90,
    });
  });

  it("el Titular cambia un tope, lo apaga y vuelve a prender otro", async () => {
    const api = fakeApi({
      ...routes(),
      "PUT /spaces/e-casa/budgets/b-comida": {
        body: budgetOf({ monthly_limit_cents: 600_000 }),
      },
      "POST /spaces/e-casa/budgets/b-comida/deactivate": { body: budgetOf({ active: false }) },
      "POST /spaces/e-casa/budgets/b-viejos/activate": {
        body: budgetOf({ id: "b-viejos", category_name: "Viejos" }),
      },
    });
    renderPage();
    await screen.findByText("Cerca del tope");
    const progress = cardNamed("Avance del mes");

    fireEvent.click(progress.getAllByRole("button", { name: "Cambiar" })[0] as HTMLElement);
    const dialog = within(await screen.findByRole("dialog", { name: "Tope de Comida fuera" }));
    expect(dialog.queryByLabelText("Categoría")).toBeNull();
    const limit = dialog.getByLabelText("Tope del mes (MXN)") as HTMLInputElement;
    expect(limit.value).toBe("5000.00");
    fireEvent.change(limit, { target: { value: "6000" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));
    expect(await screen.findByText("El tope de Comida fuera quedó guardado.")).toBeTruthy();
    expect(api.lastCall("PUT /spaces/e-casa/budgets/b-comida").body).toEqual({
      monthly_limit_cents: 600_000,
      alert_at_percent: 80,
    });

    fireEvent.click(progress.getAllByRole("button", { name: "Apagar" })[0] as HTMLElement);
    expect(await screen.findByText("El tope de Comida fuera quedó apagado.")).toBeTruthy();
    fireEvent.click(cardNamed("Topes apagados").getByRole("button", { name: "Volver a prender" }));
    expect(await screen.findByText("El tope de Viejos volvió a prenderse.")).toBeTruthy();
    expect(api.callsTo("POST /spaces/e-casa/budgets/b-viejos/activate")).toHaveLength(1);
  });
});

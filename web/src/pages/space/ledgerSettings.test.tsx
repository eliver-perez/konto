// Pruebas de la configuración de finanzas del espacio: categorías, reglas de categorización y
// tipos de cambio, con la API simulada y datos sintéticos.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { fakeApi } from "../../test/fakeApi";
import { personOf, sessionOf, spaceOf } from "../../test/fixtures";
import {
  accountOf,
  catalogOf,
  categoriesOf,
  categoryOf,
  ruleOf,
  transactionOf,
} from "../../test/ledgerFixtures";
import { renderWithSession } from "../../test/render";
import { CategoriesPage } from "./CategoriesPage";
import { ExchangeRatesPage } from "./ExchangeRatesPage";
import { RulesPage } from "./RulesPage";

/** Dibuja una pantalla de la configuración del espacio «Casa» con su Titular. */
function renderInSpace(ui: React.ReactNode) {
  return renderWithSession(ui, sessionOf(), "/espacio", { current: spaceOf() });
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

/** Respuestas de las listas que piden los formularios de finanzas. */
function optionRoutes() {
  return {
    "GET /spaces/e-casa/accounts": { body: { items: [accountOf()] } },
    "GET /spaces/e-casa/categories": { body: { items: categoriesOf() } },
    "GET /spaces/e-casa/people": {
      body: { items: [personOf({ id: "p-ana", name: "Ana Ejemplo" })], colors: ["blue"] },
    },
    "GET /spaces/e-casa/income-sources": { body: { items: [] } },
    "GET /catalog": { body: catalogOf() },
  };
}

describe("categorías", () => {
  it("muestra gastos e ingresos como árbol; las de sistema no se archivan", async () => {
    fakeApi({ "GET /spaces/e-casa/categories": { body: { items: categoriesOf() } } });
    renderInSpace(<CategoriesPage />);

    const expenses = within(await screen.findByRole("region", { name: "Gastos" }));
    const names = expenses
      .getAllByRole("row")
      .slice(1)
      .map((row) => row.querySelector("td")?.textContent);
    // Cada principal va seguida de sus subcategorías; la archivada sigue a la vista.
    expect(names).toEqual([
      "Comida",
      "Súper",
      "Restaurantes",
      "Transporte",
      "Gastos viejosArchivada",
      "Sin registrarSistema",
    ]);
    const system = within(rowOf("Sin registrar"));
    expect(system.getByRole("button", { name: "Editar" })).toBeTruthy();
    expect(system.queryByRole("button", { name: "Archivar" })).toBeNull();
    expect(within(rowOf("Gastos viejos")).getByRole("button", { name: "Restaurar" })).toBeTruthy();
    // Solo una principal admite subcategorías.
    expect(within(rowOf("Comida")).getByRole("button", { name: "Subcategoría" })).toBeTruthy();
    expect(within(rowOf("Súper")).queryByRole("button", { name: "Subcategoría" })).toBeNull();
    expect(
      within(screen.getByRole("region", { name: "Ingresos" })).getByText("Sueldo"),
    ).toBeTruthy();
  });

  it("agrega una subcategoría dentro de su madre", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/categories": { body: { items: categoriesOf() } },
      "POST /spaces/e-casa/categories": {
        status: 201,
        body: categoryOf({ id: "c-cafe", parent_id: "c-comida", name: "Café" }),
      },
    });
    renderInSpace(<CategoriesPage />);
    await screen.findByRole("region", { name: "Gastos" });
    fireEvent.click(within(rowOf("Comida")).getByRole("button", { name: "Subcategoría" }));

    const dialog = within(screen.getByRole("dialog", { name: "Agregar categoría" }));
    // La madre solo puede ser una principal del mismo tipo, en uso y que no sea de sistema.
    expect(optionsOf(dialog.getByLabelText("Dentro de"))).toEqual([
      "Ninguna (categoría principal)",
      "Comida",
      "Transporte",
    ]);
    expect((dialog.getByLabelText("Dentro de") as HTMLSelectElement).value).toBe("c-comida");
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: "Café" } });
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));

    expect(await screen.findByText("Café quedó guardada.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/categories").body).toEqual({
      kind: "expense",
      name: "Café",
      parent_id: "c-comida",
      color: "",
      icon: "",
    });
  });

  it("al editar conserva el ícono que ya tenía", async () => {
    const items = categoriesOf().map((category) =>
      category.id === "c-transporte" ? { ...category, icon: "car" } : category,
    );
    const api = fakeApi({
      "GET /spaces/e-casa/categories": { body: { items } },
      "PUT /spaces/e-casa/categories/c-transporte": {
        body: categoryOf({ id: "c-transporte", name: "Movilidad", icon: "car" }),
      },
    });
    renderInSpace(<CategoriesPage />);
    await screen.findByRole("region", { name: "Gastos" });
    fireEvent.click(within(rowOf("Transporte")).getByRole("button", { name: "Editar" }));

    const dialog = within(screen.getByRole("dialog", { name: "Editar Transporte" }));
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: "Movilidad" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));

    await screen.findByText("Movilidad quedó guardada.");
    expect(api.lastCall("PUT /spaces/e-casa/categories/c-transporte").body).toEqual({
      name: "Movilidad",
      parent_id: "",
      color: "blue",
      icon: "car",
      sort_order: 20,
    });
  });
});

describe("reglas", () => {
  it("lista las reglas en orden con lo que proponen y sus usos", async () => {
    fakeApi({
      ...optionRoutes(),
      "GET /spaces/e-casa/rules": {
        body: {
          items: [
            ruleOf(),
            ruleOf({
              id: "r-uber",
              pattern: "UBER",
              category_id: "c-transporte",
              category_name: "Transporte",
              person_id: "p-ana",
              person_name: "Ana Ejemplo",
              is_business: true,
              hits: 1,
              created_from: "learned",
            }),
          ],
        },
      },
    });
    renderInSpace(<RulesPage />);
    await screen.findByText("UBER");

    const first = within(rowOf("OXXO"));
    expect(first.getByText("Súper")).toBeTruthy();
    expect(first.getByText("3 usos")).toBeTruthy();
    expect(first.getByRole("button", { name: "Subir la regla OXXO" })).toHaveProperty(
      "disabled",
      true,
    );
    const second = within(rowOf("UBER"));
    expect(second.getByText("Aprendida")).toBeTruthy();
    expect(second.getByText("Ana Ejemplo · Negocio")).toBeTruthy();
    expect(second.getByText("1 uso")).toBeTruthy();
    expect(second.getByRole("button", { name: "Bajar la regla UBER" })).toHaveProperty(
      "disabled",
      true,
    );
  });

  it("subir una regla muestra el orden nuevo que devuelve el servidor", async () => {
    const oxxo = ruleOf();
    const uber = ruleOf({ id: "r-uber", pattern: "UBER", priority: 20 });
    const api = fakeApi({
      ...optionRoutes(),
      "GET /spaces/e-casa/rules": { body: { items: [oxxo, uber] } },
      "POST /spaces/e-casa/rules/r-uber/move": { body: { items: [uber, oxxo] } },
    });
    renderInSpace(<RulesPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Subir la regla UBER" }));

    // Ahora UBER va primero: ya no se puede subir, y OXXO sí.
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Subir la regla UBER" })).toHaveProperty(
        "disabled",
        true,
      ),
    );
    expect(screen.getByRole("button", { name: "Subir la regla OXXO" })).toHaveProperty(
      "disabled",
      false,
    );
    const rows = within(screen.getByRole("table")).getAllByRole("row").slice(1);
    expect(rows[0]?.textContent).toContain("UBER");
    expect(api.lastCall("POST /spaces/e-casa/rules/r-uber/move").body).toEqual({
      direction: "up",
    });
  });

  it("prueba una regla antes de guardarla y la da de alta", async () => {
    const api = fakeApi({
      ...optionRoutes(),
      "GET /spaces/e-casa/rules": { body: { items: [] } },
      "POST /spaces/e-casa/rules/test": {
        body: { scanned: 40, items: [transactionOf({ description: "UBER TRIP 8841" })] },
      },
      "POST /spaces/e-casa/rules": {
        status: 201,
        body: ruleOf({ id: "r-uber", pattern: "UBER" }),
      },
    });
    renderInSpace(<RulesPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Agregar regla" }));

    const dialog = within(screen.getByRole("dialog", { name: "Agregar regla" }));
    // Se ofrecen las categorías de gasto y de ingreso, sin las archivadas.
    const categories = optionsOf(dialog.getByLabelText("Categoría que propone"));
    expect(categories).toContain("Comida › Súper");
    expect(categories).toContain("Sueldo (ingreso)");
    expect(categories).not.toContain("Gastos viejos");
    fireEvent.change(dialog.getByLabelText("Texto"), { target: { value: " UBER " } });
    fireEvent.change(dialog.getByLabelText("Categoría que propone"), {
      target: { value: "c-transporte" },
    });
    fireEvent.change(dialog.getByLabelText("Negocio o personal"), {
      target: { value: "business" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Probar" }));

    expect(await dialog.findByText("Coinciden 1 de los 40 movimientos recientes.")).toBeTruthy();
    expect(dialog.getByText("UBER TRIP 8841", { exact: false })).toBeTruthy();
    const expected = {
      match_type: "contains",
      pattern: "UBER",
      account_id: "",
      category_id: "c-transporte",
      person_id: "",
      is_business: true,
    };
    expect(api.lastCall("POST /spaces/e-casa/rules/test").body).toEqual(expected);
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));

    expect(await screen.findByText("La regla quedó guardada.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/rules").body).toEqual(expected);
  });

  it("borrar una regla pide confirmación", async () => {
    const api = fakeApi({
      ...optionRoutes(),
      "GET /spaces/e-casa/rules": { body: { items: [ruleOf()] } },
      "DELETE /spaces/e-casa/rules/r-oxxo": { status: 204 },
    });
    renderInSpace(<RulesPage />);
    await screen.findByText("OXXO");
    fireEvent.click(within(rowOf("OXXO")).getByRole("button", { name: "Borrar" }));
    fireEvent.click(
      within(screen.getByRole("dialog", { name: "Borrar regla" })).getByRole("button", {
        name: "Borrar",
      }),
    );

    expect(await screen.findByText("La regla «OXXO» quedó borrada.")).toBeTruthy();
    expect(api.callsTo("DELETE /spaces/e-casa/rules/r-oxxo")).toHaveLength(1);
  });
});

describe("tipos de cambio", () => {
  it("lista los tipos de cambio y registra uno de una moneda que no es la base", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/exchange-rates": {
        body: {
          items: [
            {
              id: "x-1",
              currency: "USD",
              rate_date: "2026-12-10",
              rate: "17.250000",
              updated_at: "2026-12-10T18:00:00Z",
            },
          ],
        },
      },
      "GET /catalog": { body: catalogOf() },
      "POST /spaces/e-casa/exchange-rates": {
        status: 201,
        body: {
          id: "x-2",
          currency: "USD",
          rate_date: "2026-12-14",
          rate: "17.500000",
          updated_at: "2026-12-14T18:00:00Z",
        },
      },
    });
    renderInSpace(<ExchangeRatesPage />);

    expect(await screen.findByText("1 USD = 17.25 MXN")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Registrar tipo de cambio" }));
    const dialog = within(screen.getByRole("dialog", { name: "Registrar tipo de cambio" }));
    // La moneda base del espacio no lleva tipo de cambio.
    expect(optionsOf(dialog.getByLabelText("Moneda"))).toEqual(["USD · Dólar estadounidense"]);
    fireEvent.change(dialog.getByLabelText("Fecha"), { target: { value: "2026-12-14" } });
    fireEvent.change(dialog.getByLabelText("Tipo de cambio"), { target: { value: "17,5" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));

    expect(await screen.findByText("El tipo de cambio de USD quedó guardado.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/exchange-rates").body).toEqual({
      currency: "USD",
      rate_date: "2026-12-14",
      rate: "17.5",
    });
  });
});

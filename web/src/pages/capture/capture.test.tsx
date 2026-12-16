// Pruebas de la captura rápida de gastos e ingresos, con la API simulada y datos sintéticos.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { todayInZone } from "../../lib/dates";
import { fakeApi, type FakeRoute } from "../../test/fakeApi";
import { personOf, sessionOf, spaceOf } from "../../test/fixtures";
import {
  accountOf,
  cardOf,
  cashOf,
  catalogOf,
  categoriesOf,
  categoryOf,
  incomeSourceOf,
  transactionOf,
} from "../../test/ledgerFixtures";
import { renderWithSession } from "../../test/render";
import { QuickCapturePage } from "./QuickCapturePage";

/** Respuestas de las listas que pide la captura rápida. */
function captureRoutes(): Record<string, FakeRoute> {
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
          incomeSourceOf({ id: "s-renta", name: "Renta", account_id: "a-efectivo" }),
        ],
      },
    },
    "GET /spaces/e-casa/income-sources/suggested": {
      body: { source_id: "s-sueldo", reason: "expected" },
    },
    "GET /catalog": { body: catalogOf() },
    "GET /spaces/e-casa/categories/quick": {
      body: {
        items: [
          categoryOf({ id: "c-super", name: "Súper" }),
          categoryOf({ id: "c-transporte", name: "Transporte" }),
          categoryOf({ id: "c-restaurantes", name: "Restaurantes" }),
        ],
      },
    },
  };
}

/** Dibuja la captura rápida en el espacio «Casa». */
function renderCapture(path = "/capturar", role: "owner" | "editor" | "viewer" = "editor") {
  return renderWithSession(<QuickCapturePage />, sessionOf(), path, {
    current: spaceOf({ role }),
  });
}

describe("captura rápida", () => {
  it("un gasto: importe, una de las categorías como botón y el efectivo por omisión", async () => {
    const api = fakeApi({
      ...captureRoutes(),
      "POST /spaces/e-casa/transactions": {
        status: 201,
        body: transactionOf({
          id: "t-nuevo",
          account_id: "a-efectivo",
          category_name: "Transporte",
          amount_cents: 4_500,
          source: "quick",
        }),
      },
    });
    renderCapture();

    const categories = within(await screen.findByRole("group", { name: "Categoría" }));
    expect(categories.getAllByRole("button").map((button) => button.textContent)).toEqual([
      "Súper",
      "Transporte",
      "Restaurantes",
    ]);
    expect((screen.getByLabelText("Cuenta") as HTMLSelectElement).value).toBe("a-efectivo");
    fireEvent.change(screen.getByLabelText("Importe"), { target: { value: "45" } });
    const transporte = categories.getByRole("button", { name: "Transporte" });
    fireEvent.click(transporte);
    expect(transporte.getAttribute("aria-pressed")).toBe("true");
    fireEvent.click(screen.getByRole("button", { name: "Guardar gasto" }));

    expect(await screen.findByText(/Gasto de \$45\.00 guardado en Transporte/)).toBeTruthy();
    expect(screen.getByRole("link", { name: "Ver el movimiento" }).getAttribute("href")).toBe(
      "/movimientos/t-nuevo",
    );
    expect(api.lastCall("POST /spaces/e-casa/transactions").body).toEqual({
      type: "expense",
      account_id: "a-efectivo",
      amount_cents: 4_500,
      category_id: "c-transporte",
      description: "",
      source: "quick",
    });
    // Queda listo para el siguiente: sin importe ni categoría, con la misma cuenta.
    expect((screen.getByLabelText("Importe") as HTMLInputElement).value).toBe("");
    expect(transporte.getAttribute("aria-pressed")).toBe("false");
  });

  it("sin importe no se manda nada", async () => {
    const api = fakeApi(captureRoutes());
    renderCapture();
    fireEvent.click(await screen.findByRole("button", { name: "Guardar gasto" }));

    expect(await screen.findByText("Escribe un importe mayor que cero, como 245.50.")).toBeTruthy();
    expect(api.callsTo("POST /spaces/e-casa/transactions")).toHaveLength(0);
  });

  it("un ingreso: la fuente pone su cuenta y la fecha es hoy", async () => {
    const api = fakeApi({
      ...captureRoutes(),
      "POST /spaces/e-casa/transactions": {
        status: 201,
        body: transactionOf({ type: "income", direction: "in", amount_cents: 1_500_000 }),
      },
    });
    renderCapture("/capturar?modo=ingreso");

    const income = await screen.findByRole("button", { name: "Ingreso" });
    expect(income.getAttribute("aria-pressed")).toBe("true");
    expect((screen.getByLabelText("Fuente") as HTMLSelectElement).value).toBe("s-sueldo");
    expect((screen.getByLabelText("Cuenta") as HTMLSelectElement).value).toBe("a-nomina");
    // Un ingreso no se deposita en una tarjeta.
    expect(
      Array.from((screen.getByLabelText("Cuenta") as HTMLSelectElement).options).map(
        (option) => option.value,
      ),
    ).not.toContain("a-oro");
    fireEvent.change(screen.getByLabelText("Importe"), { target: { value: "15,000" } });
    fireEvent.click(screen.getByRole("button", { name: "Guardar ingreso" }));

    expect(await screen.findByText(/Ingreso de \$15,000\.00 guardado/)).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/transactions").body).toEqual({
      type: "income",
      account_id: "a-nomina",
      amount_cents: 1_500_000,
      income_source_id: "s-sueldo",
      date: todayInZone("America/Monterrey"),
      source: "quick",
    });
  });

  it("sin fuente propuesta arranca sin fuente y con el efectivo", async () => {
    fakeApi({
      ...captureRoutes(),
      "GET /spaces/e-casa/income-sources/suggested": { body: { source_id: null, reason: "none" } },
    });
    renderCapture("/capturar?modo=ingreso");

    expect(((await screen.findByLabelText("Fuente")) as HTMLSelectElement).value).toBe("");
    expect((screen.getByLabelText("Cuenta") as HTMLSelectElement).value).toBe("a-efectivo");
  });

  it("al guardar un ingreso vuelve a pedir la propuesta y arranca con la siguiente", async () => {
    let asked = 0;
    const api = fakeApi({
      ...captureRoutes(),
      "GET /spaces/e-casa/income-sources/suggested": () => {
        asked += 1;
        return {
          body:
            asked === 1
              ? { source_id: "s-sueldo", reason: "expected" }
              : { source_id: "s-renta", reason: "expected" },
        };
      },
      "POST /spaces/e-casa/transactions": {
        status: 201,
        body: transactionOf({ type: "income", direction: "in", amount_cents: 1_500_000 }),
      },
    });
    renderCapture("/capturar?modo=ingreso");

    const source = (await screen.findByLabelText("Fuente")) as HTMLSelectElement;
    expect(source.value).toBe("s-sueldo");
    fireEvent.change(screen.getByLabelText("Importe"), { target: { value: "15000" } });
    fireEvent.click(screen.getByRole("button", { name: "Guardar ingreso" }));

    expect(await screen.findByText(/Ingreso de \$15,000\.00 guardado/)).toBeTruthy();
    await waitFor(() => {
      expect((screen.getByLabelText("Fuente") as HTMLSelectElement).value).toBe("s-renta");
    });
    expect((screen.getByLabelText("Cuenta") as HTMLSelectElement).value).toBe("a-efectivo");
    expect(api.callsTo("GET /spaces/e-casa/income-sources/suggested")).toHaveLength(2);
  });

  it("quien solo puede ver no captura ni pide las categorías", async () => {
    const api = fakeApi(captureRoutes());
    renderCapture("/capturar", "viewer");

    expect(await screen.findByText("Tu rol en este espacio es Lector")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Guardar gasto" })).toBeNull();
    expect(api.callsTo("GET /spaces/e-casa/categories/quick")).toHaveLength(0);
    expect(api.callsTo("GET /spaces/e-casa/income-sources/suggested")).toHaveLength(0);
  });
});

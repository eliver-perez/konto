// Pruebas del tablero principal de Inicio (sección 12.5): cifras con comparación, gráficas con su
// tabla, filtros globales y accesos rápidos, con la API simulada y datos sintéticos.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { monthOf, shiftMonth, todayInZone } from "../../lib/dates";
import type { Dashboard } from "../../lib/ledgerTypes";
import type { SpaceRole } from "../../lib/types";
import { fixedOf } from "../../test/analysisFixtures";
import { apiError, fakeApi, type FakeRoute } from "../../test/fakeApi";
import { personOf, sessionOf, spaceOf } from "../../test/fixtures";
import { accountOf } from "../../test/ledgerFixtures";
import { renderWithSession } from "../../test/render";
import { HomePage } from "../HomePage";
import { axisTicks, compactMoney, niceStep, shortMonth } from "./chartScale";

/** Mes en curso en la zona del espacio de ejemplo. */
const CURRENT = monthOf(todayInZone("America/Monterrey"));

/** Los seis meses que terminan en el actual. */
const MONTHS = [-5, -4, -3, -2, -1, 0].map((offset) => shiftMonth(CURRENT, offset));

/** Tablero de ejemplo del mes en curso. */
function boardOf(changes: Partial<Dashboard> = {}): Dashboard {
  return {
    month: CURRENT,
    from: `${CURRENT}-01`,
    to: `${CURRENT}-28`,
    currency: "MXN",
    person_id: "",
    account_id: "",
    scope: "",
    income_cents: 1_500_000,
    expense_cents: 420_000,
    difference_cents: 1_080_000,
    unrecorded_cents: 5_000,
    previous: {
      from: `${shiftMonth(CURRENT, -1)}-01`,
      to: `${shiftMonth(CURRENT, -1)}-28`,
      income_cents: 1_500_000,
      expense_cents: 350_000,
      difference_cents: 1_150_000,
    },
    by_category: [
      {
        category_id: "c-comida",
        name: "Comida",
        color: "orange",
        icon: "",
        amount_cents: 300_000,
        count: 12,
      },
      {
        category_id: "c-transporte",
        name: "Transporte",
        color: "blue",
        icon: "",
        amount_cents: 120_000,
        count: 1,
      },
    ],
    trend: {
      months: MONTHS,
      total_cents: [300_000, 310_000, 280_000, 400_000, 350_000, 420_000],
      series: [
        {
          category_id: "c-comida",
          name: "Comida",
          color: "orange",
          amounts_cents: [200_000, 210_000, 180_000, 250_000, 240_000, 300_000],
        },
        {
          category_id: "c-transporte",
          name: "Transporte",
          color: "blue",
          amounts_cents: [100_000, 100_000, 100_000, 150_000, 110_000, 120_000],
        },
      ],
    },
    by_person: [
      { id: "", name: "Sin persona", color: "slate", amount_cents: 300_000, count: 10 },
      { id: "p-sofia", name: "Sofía", color: "green", amount_cents: 120_000, count: 3 },
    ],
    by_account: [{ id: "a-nomina", name: "Nómina", color: "", amount_cents: 420_000, count: 13 }],
    business: {
      business_expense_cents: 105_000,
      personal_expense_cents: 315_000,
      business_income_cents: 0,
      personal_income_cents: 1_500_000,
    },
    invoiced: {
      issued_count: 2,
      issued_total_cents: 800_000,
      pending_count: 1,
      pending_balance_cents: 250_000,
    },
    unconverted: 1,
    ...changes,
  };
}

/** Respuestas que pide Inicio con un espacio abierto. */
function homeRoutes(board: FakeRoute = { body: boardOf() }): Record<string, FakeRoute> {
  return {
    "GET /spaces/e-casa/dashboard": board,
    "GET /spaces/e-casa/people": { body: { items: [personOf()], colors: ["green"] } },
    "GET /spaces/e-casa/accounts": { body: { items: [accountOf()] } },
    "GET /spaces/e-casa/fixed-expenses": { body: fixedOf() },
    "GET /spaces/e-casa/cards": { body: { items: [] } },
  };
}

/** Abre Inicio en el espacio Casa con el rol dado. */
function renderHome(role: SpaceRole = "owner") {
  return renderWithSession(<HomePage />, sessionOf(), "/", { current: spaceOf({ role }) });
}

/** La tarjeta con un título. */
function cardNamed(title: string): HTMLElement {
  const card = screen.getByRole("heading", { name: title }).closest("section");
  if (card === null) {
    throw new Error(`No hay tarjeta «${title}»`);
  }
  return card;
}

/** El renglón de una cifra del resumen, por su nombre. */
function tile(label: string): HTMLElement {
  const tileElement = within(cardNamed(`Resumen de ${monthName(CURRENT)}`))
    .getByText(label)
    .closest(".stat-tile");
  if (!(tileElement instanceof HTMLElement)) {
    throw new Error(`No hay cifra «${label}»`);
  }
  return tileElement;
}

/** Nombre del mes como lo escribe la pantalla: «diciembre 2026». */
function monthName(month: string): string {
  const names = [
    "enero",
    "febrero",
    "marzo",
    "abril",
    "mayo",
    "junio",
    "julio",
    "agosto",
    "septiembre",
    "octubre",
    "noviembre",
    "diciembre",
  ];
  return `${names[Number(month.slice(5, 7)) - 1]} ${month.slice(0, 4)}`;
}

describe("tablero principal", () => {
  it("muestra el resumen comparado con el mes anterior y lo que no se sumó", async () => {
    fakeApi(homeRoutes());
    renderHome();

    await screen.findByRole("heading", { name: `Resumen de ${monthName(CURRENT)}` });
    const previous = monthName(shiftMonth(CURRENT, -1));
    expect(tile("Ingresos").textContent).toContain(`Igual que en ${previous}`);
    // Gastar más es malo: va en rojo y lo dice con palabras.
    const expenses = tile("Gastos");
    expect(expenses.textContent).toContain(`20 % más que en ${previous} ($3,500.00)`);
    expect(expenses.querySelector(".change--bad")).not.toBeNull();
    expect(tile("Diferencia").textContent).toContain(`${previous}: $11,500.00`);
    expect(tile("Sin registrar").textContent).toContain("$50.00");
    expect(
      screen.getByText("Un movimiento en otra moneda no se sumó", { exact: false }),
    ).toBeTruthy();
  });

  it("dibuja el gasto por categoría, persona y cuenta, con su parte del total", async () => {
    fakeApi(homeRoutes());
    renderHome();

    const categories = within(await screen.findByRole("list", { name: "Gasto por categoría" }));
    const items = categories.getAllByRole("listitem");
    expect(items.map((item) => item.textContent)).toEqual([
      "Comida$3,000.00 · 71%",
      "Transporte$1,200.00 · 29%",
    ]);
    expect(items[1]?.getAttribute("title")).toBe(
      "Transporte: $1,200.00 · 29% del gasto · 1 movimiento",
    );
    const people = within(screen.getByRole("list", { name: "Gasto por persona" }));
    expect(people.getAllByRole("listitem").map((item) => item.textContent)).toEqual([
      "Sin persona$3,000.00 · 71%",
      "Sofía$1,200.00 · 29%",
    ]);
    const accounts = within(screen.getByRole("list", { name: "Gasto por cuenta" }));
    expect(accounts.getByText("Nómina")).toBeTruthy();
    // Las cuentas no tienen color: no se dibuja el punto.
    expect(accounts.getByRole("listitem").querySelector(".person-color")).toBeNull();
  });

  it("muestra la evolución de 6 meses con sus cifras también en tabla", async () => {
    fakeApi(homeRoutes());
    renderHome();

    await screen.findByRole("heading", { name: "Evolución de 6 meses" });
    const trend = within(cardNamed("Evolución de 6 meses"));
    expect(trend.getByRole("group", { name: /^Todo el gasto de cada mes/ })).toBeTruthy();
    expect(trend.getByRole("group", { name: /^Gasto de cada mes en Comida/ })).toBeTruthy();
    expect(trend.getByRole("group", { name: /^Gasto de cada mes en Transporte/ })).toBeTruthy();

    const table = trend.getByRole("table");
    const rows = within(table).getAllByRole("row");
    expect(rows).toHaveLength(4);
    expect(rows[1]?.textContent).toBe(
      "Todo el gasto$3,000.00$3,100.00$2,800.00$4,000.00$3,500.00$4,200.00",
    );
    expect(rows[3]?.textContent).toContain("Transporte$1,000.00");
  });

  it("con el teclado la gráfica dice el importe de cada mes", async () => {
    fakeApi(homeRoutes());
    renderHome();

    const chart = await screen.findByRole("group", { name: /^Gasto de cada mes en Comida/ });
    fireEvent.focus(chart);
    expect(within(chart).getByText("$3,000.00")).toBeTruthy();
    expect(within(chart).getByText(monthName(CURRENT))).toBeTruthy();
    fireEvent.keyDown(chart, { key: "ArrowLeft" });
    expect(within(chart).getByText("$2,400.00")).toBeTruthy();
    fireEvent.keyDown(chart, { key: "Home" });
    expect(within(chart).getByText(monthName(MONTHS[0] ?? ""))).toBeTruthy();
    fireEvent.blur(chart);
    expect(chart.querySelector(".line-chart__tip")?.hasAttribute("hidden")).toBe(true);
  });

  it("muestra negocio contra personal, facturas, compromisos fijos y accesos rápidos", async () => {
    fakeApi(homeRoutes());
    renderHome();

    await screen.findByRole("heading", { name: "Negocio y personal" });
    const business = within(cardNamed("Negocio y personal"));
    expect(business.getByText("Gastos de negocio").closest(".stat-tile")?.textContent).toContain(
      "25 % del gasto",
    );
    const invoices = within(cardNamed("Facturas emitidas"));
    expect(invoices.getByText("$8,000.00")).toBeTruthy();
    expect(invoices.getByText("2 facturas")).toBeTruthy();
    expect(invoices.getByText("1 factura con saldo, de cualquier fecha")).toBeTruthy();
    expect(invoices.getByRole("link", { name: "Ver CFDI" }).getAttribute("href")).toBe("/cfdi");

    const fixed = within(cardNamed("Compromisos fijos del mes"));
    expect(await fixed.findByText("$13,000.00")).toBeTruthy();
    expect(fixed.getByText("26 % del ingreso esperado")).toBeTruthy();

    const quick = within(screen.getByRole("navigation", { name: "Accesos rápidos" }));
    expect(quick.getByRole("link", { name: "Capturar gasto" }).getAttribute("href")).toBe(
      "/capturar",
    );
    expect(quick.getByRole("link", { name: "Subir estado de cuenta" }).getAttribute("href")).toBe(
      "/importaciones",
    );
    expect(quick.getByRole("link", { name: "Por identificar" }).getAttribute("href")).toBe(
      "/por-identificar",
    );
  });

  it("quien consulta no ve accesos rápidos; sin datos lo dice y oculta las facturas", async () => {
    fakeApi(
      homeRoutes({
        body: boardOf({
          by_category: [],
          by_person: [],
          by_account: [],
          trend: { months: MONTHS, total_cents: [0, 0, 0, 0, 0, 0], series: [] },
          business: {
            business_expense_cents: 0,
            personal_expense_cents: 0,
            business_income_cents: 0,
            personal_income_cents: 0,
          },
          invoiced: {
            issued_count: 0,
            issued_total_cents: 0,
            pending_count: 0,
            pending_balance_cents: 0,
          },
          unrecorded_cents: 0,
          unconverted: 0,
        }),
      }),
    );
    renderHome("viewer");

    await screen.findByRole("heading", { name: "Negocio y personal" });
    expect(screen.getAllByText("No hay gastos en este periodo.")).toHaveLength(3);
    expect(screen.getByText("Nada de este periodo está marcado como de negocio.")).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "Facturas emitidas" })).toBeNull();
    expect(screen.queryByText("Sin registrar")).toBeNull();
    expect(screen.queryByRole("link", { name: "Capturar gasto" })).toBeNull();
    expect(screen.queryByRole("navigation", { name: "Accesos rápidos" })).toBeNull();
    // No se puede avanzar más allá del mes en curso.
    expect(screen.getByRole("button", { name: "Mes siguiente" })).toHaveProperty("disabled", true);
  });

  it("los filtros piden el tablero de nuevo con la persona, la cuenta y el ámbito", async () => {
    const api = fakeApi(homeRoutes());
    renderHome();
    await screen.findByRole("list", { name: "Gasto por categoría" });
    expect(api.lastCall("GET /spaces/e-casa/dashboard").query.get("month")).toBe(CURRENT);

    fireEvent.change(await screen.findByLabelText("Persona"), { target: { value: "p-sofia" } });
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/dashboard").query.get("person_id")).toBe("p-sofia"),
    );
    fireEvent.change(screen.getByLabelText("Cuenta"), { target: { value: "a-nomina" } });
    fireEvent.change(screen.getByLabelText("Negocio o personal"), {
      target: { value: "business" },
    });
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/dashboard").query.get("scope")).toBe("business"),
    );
    const query = api.lastCall("GET /spaces/e-casa/dashboard").query;
    expect(query.get("account_id")).toBe("a-nomina");
    expect(query.get("person_id")).toBe("p-sofia");

    fireEvent.click(screen.getByRole("button", { name: "Mes anterior" }));
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/dashboard").query.get("month")).toBe(
        shiftMonth(CURRENT, -1),
      ),
    );
  });

  it("entre fechas pide el rango y no lo manda mientras esté incompleto o al revés", async () => {
    const api = fakeApi(homeRoutes());
    renderHome();
    await screen.findByRole("list", { name: "Gasto por categoría" });

    fireEvent.click(screen.getByRole("button", { name: "Elegir fechas" }));
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/dashboard").query.get("from")).toBe(`${CURRENT}-01`),
    );
    expect(api.lastCall("GET /spaces/e-casa/dashboard").query.get("month")).toBeNull();

    const calls = api.callsTo("GET /spaces/e-casa/dashboard").length;
    fireEvent.change(screen.getByLabelText("Hasta"), { target: { value: "2020-01-01" } });
    expect(await screen.findByText("La fecha final va después de la de inicio.")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Desde"), { target: { value: "" } });
    expect(await screen.findByText("Escribe las dos fechas para ver ese periodo.")).toBeTruthy();
    expect(api.callsTo("GET /spaces/e-casa/dashboard")).toHaveLength(calls);
    // Mientras tanto se sigue viendo lo anterior.
    expect(screen.getByRole("list", { name: "Gasto por categoría" })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Ver por mes" }));
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/dashboard").query.get("month")).toBe(CURRENT),
    );
  });

  it("si el servidor rechaza el filtro, dice por qué y conserva lo que se veía", async () => {
    const api = fakeApi(homeRoutes());
    renderHome();
    await screen.findByRole("list", { name: "Gasto por categoría" });

    api.on(
      "GET /spaces/e-casa/dashboard",
      apiError(400, "validation_failed", "Revisa los datos.", {
        fields: { from: "Las fechas están fuera de rango." },
      }),
    );
    fireEvent.click(screen.getByRole("button", { name: "Elegir fechas" }));
    expect(await screen.findByText("Las fechas están fuera de rango.")).toBeTruthy();
    expect(screen.getByRole("list", { name: "Gasto por categoría" })).toBeTruthy();
  });
});

describe("escalas de las gráficas", () => {
  it("elige pasos redondos y marcas que empiezan en cero", () => {
    expect(niceStep(0.3)).toBe(0.5);
    expect(niceStep(140_000)).toBe(200_000);
    expect(niceStep(0)).toBe(1);
    expect(axisTicks(0, 420_000)).toEqual([0, 250_000, 500_000]);
    expect(axisTicks(0, 300_000)).toEqual([0, 100_000, 200_000, 300_000]);
    expect(axisTicks(-50_000, 300_000)).toEqual([-100_000, 0, 100_000, 200_000, 300_000]);
    expect(axisTicks(0, 0)).toEqual([0, 10_000]);
  });

  it("escribe las cifras del eje cortas y los meses abreviados", () => {
    expect(compactMoney(0)).toBe("$0");
    // Intl separa la cifra y la unidad con un espacio que no se parte.
    expect(compactMoney(1_200_000)).toBe("$12\u00a0k");
    expect(compactMoney(-50_000)).toBe("-$500");
    expect(shortMonth("2026-09")).toBe("sep");
  });
});

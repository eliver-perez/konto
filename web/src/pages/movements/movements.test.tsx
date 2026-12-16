// Pruebas de la lista, la captura completa, las transferencias y el detalle de movimientos, con
// la API simulada y datos sintéticos.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import { todayInZone } from "../../lib/dates";
import type { TransactionDetail } from "../../lib/ledgerTypes";
import { fakeApi, type FakeRoute } from "../../test/fakeApi";
import { personOf, sessionOf, spaceOf } from "../../test/fixtures";
import {
  accountOf,
  cardOf,
  cashOf,
  catalogOf,
  categoriesOf,
  incomeSourceOf,
  transactionOf,
} from "../../test/ledgerFixtures";
import { simulateNarrowScreen } from "../../test/narrowScreen";
import { renderWithSession } from "../../test/render";
import { MovementDetailPage } from "./MovementDetailPage";
import { MovementsPage } from "./MovementsPage";

/** Un ingreso de ejemplo, por identificar, de otra persona. */
const SUELDO = transactionOf({
  id: "t-sueldo",
  description: "NOMINA QUINCENA",
  merchant_key: "NOMINA QUINCENA",
  direction: "in",
  type: "income",
  amount_cents: 1_500_000,
  category_id: "c-sueldo",
  category_name: "Sueldo",
  person_id: "p-luis",
  person_name: "Luis Ejemplo",
  status: "to_identify",
});

/** Respuestas de las listas que piden la lista y los formularios. */
function ledgerRoutes(): Record<string, FakeRoute> {
  return {
    "GET /spaces/e-casa/accounts": { body: { items: [accountOf(), cashOf(), cardOf()] } },
    "GET /spaces/e-casa/categories": { body: { items: categoriesOf() } },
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
    "GET /spaces/e-casa/transactions": {
      body: { items: [transactionOf(), SUELDO], next_cursor: "" },
    },
  };
}

/** Dibuja una pantalla de movimientos del espacio «Casa» con el rol dado. */
function renderMovements(
  ui: React.ReactNode,
  path = "/movimientos",
  role: "owner" | "editor" | "viewer" = "owner",
) {
  return renderWithSession(ui, sessionOf(), path, { current: spaceOf({ role }) });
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

describe("lista de movimientos", () => {
  it("en escritorio es una tabla con importes con signo y la marca «Por identificar»", async () => {
    fakeApi(ledgerRoutes());
    renderMovements(<MovementsPage />);

    await screen.findByText("OXXO SUC 123");
    const gasto = within(rowOf("OXXO SUC 123"));
    expect(gasto.getByRole("link", { name: "OXXO SUC 123" }).getAttribute("href")).toBe(
      "/movimientos/t-super",
    );
    expect(gasto.getByText("-$150.50")).toBeTruthy();
    const ingreso = within(rowOf("NOMINA QUINCENA"));
    expect(ingreso.getByText("$15,000.00")).toBeTruthy();
    expect(ingreso.getByText("Por identificar")).toBeTruthy();
    // Los filtros están en línea.
    expect(await screen.findByLabelText("Cuenta")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Filtros" })).toBeNull();
  });

  it("los filtros y la búsqueda se mandan al servidor; la cuenta puede venir en la dirección", async () => {
    const api = fakeApi(ledgerRoutes());
    renderMovements(<MovementsPage />, "/movimientos?account_id=a-nomina");

    await screen.findByText("OXXO SUC 123");
    expect(
      api.calls
        .find((call) => call.path === "/spaces/e-casa/transactions")
        ?.query.get("account_id"),
    ).toBe("a-nomina");
    fireEvent.change(await screen.findByLabelText("Estado"), {
      target: { value: "to_identify" },
    });
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/transactions").query.get("status")).toBe(
        "to_identify",
      ),
    );
    fireEvent.change(screen.getByLabelText("Buscar"), { target: { value: " 150.50 " } });
    fireEvent.click(screen.getByRole("button", { name: "Buscar" }));
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/transactions").query.get("q")).toBe("150.50"),
    );
    const last = api.lastCall("GET /spaces/e-casa/transactions").query;
    expect(last.get("account_id")).toBe("a-nomina");
    expect(last.get("status")).toBe("to_identify");
  });

  it("en el celular son tarjetas que abren el detalle; la persona propia no se repite", async () => {
    simulateNarrowScreen();
    fakeApi(ledgerRoutes());
    renderMovements(<MovementsPage />);

    await screen.findByText("OXXO SUC 123");
    expect(screen.queryByRole("table")).toBeNull();
    const links = screen.getAllByRole("link");
    const gasto = links.find((link) => link.getAttribute("href") === "/movimientos/t-super");
    expect(gasto?.textContent).toContain("-$150.50");
    expect(gasto?.textContent).toContain("Súper");
    expect(gasto?.textContent).toContain("Nómina");
    expect(gasto?.textContent).not.toContain("Ana Ejemplo");
    const ingreso = links.find((link) => link.getAttribute("href") === "/movimientos/t-sueldo");
    expect(ingreso?.textContent).toContain("Luis Ejemplo");
    expect(within(ingreso as HTMLElement).getByText("Por identificar")).toBeTruthy();
  });

  it("en el celular los filtros van en un panel y su resumen queda sobre la lista", async () => {
    simulateNarrowScreen();
    const api = fakeApi(ledgerRoutes());
    renderMovements(<MovementsPage />);
    await screen.findByText("OXXO SUC 123");
    // En el celular los campos no están en la página.
    expect(screen.queryByLabelText("Estado")).toBeNull();

    fireEvent.click(await screen.findByRole("button", { name: "Filtros" }));
    const panel = within(screen.getByRole("dialog", { name: "Filtros" }));
    fireEvent.change(panel.getByLabelText("Estado"), { target: { value: "to_identify" } });
    fireEvent.change(panel.getByLabelText("Cuenta"), { target: { value: "a-nomina" } });
    // Nada se pide hasta confirmar.
    expect(api.callsTo("GET /spaces/e-casa/transactions")).toHaveLength(1);
    fireEvent.click(panel.getByRole("button", { name: "Ver movimientos" }));

    const summary = within(await screen.findByRole("group", { name: "Filtros activos" }));
    expect(summary.getByRole("button", { name: "Quitar el filtro Nómina" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Filtros (2)" })).toBeTruthy();
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/transactions").query.get("status")).toBe(
        "to_identify",
      ),
    );

    fireEvent.click(summary.getByRole("button", { name: "Quitar el filtro Por identificar" }));
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/transactions").query.get("status")).toBeNull(),
    );
    expect(api.lastCall("GET /spaces/e-casa/transactions").query.get("account_id")).toBe(
      "a-nomina",
    );
  });

  it("quien solo puede ver no captura", async () => {
    fakeApi(ledgerRoutes());
    renderMovements(<MovementsPage />, "/movimientos", "viewer");

    await screen.findByText("OXXO SUC 123");
    expect(screen.queryByRole("button", { name: "Capturar" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Transferencia" })).toBeNull();
  });
});

describe("captura completa", () => {
  it("un gasto arranca en el efectivo, con la fecha de hoy, y deja que las reglas propongan", async () => {
    const api = fakeApi({
      ...ledgerRoutes(),
      "POST /spaces/e-casa/transactions": { status: 201, body: transactionOf() },
    });
    renderMovements(<MovementsPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Capturar" }));

    const dialog = within(screen.getByRole("dialog", { name: "Capturar movimiento" }));
    expect((dialog.getByLabelText("Cuenta") as HTMLSelectElement).value).toBe("a-efectivo");
    fireEvent.change(dialog.getByLabelText("Importe"), { target: { value: "150.50" } });
    fireEvent.change(dialog.getByLabelText("Descripción"), { target: { value: " OXXO " } });
    fireEvent.click(dialog.getByRole("button", { name: "Capturar" }));

    expect(await screen.findByText("El movimiento quedó guardado.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/transactions").body).toEqual({
      type: "expense",
      account_id: "a-efectivo",
      date: todayInZone("America/Monterrey"),
      description: "OXXO",
      notes: "",
      amount_cents: 15_050,
      currency: "",
      category_id: "",
      person_id: "",
      plastic_id: "",
      income_source_id: "",
      source: "manual",
    });
  });

  it("una compra en dólares guarda los dos importes y muestra el tipo de cambio", async () => {
    const api = fakeApi({
      ...ledgerRoutes(),
      "POST /spaces/e-casa/transactions": { status: 201, body: transactionOf() },
    });
    renderMovements(<MovementsPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Capturar" }));

    const dialog = within(screen.getByRole("dialog", { name: "Capturar movimiento" }));
    fireEvent.change(dialog.getByLabelText("Cuenta"), { target: { value: "a-oro" } });
    // En una tarjeta se puede indicar el plástico.
    expect(dialog.getByLabelText("Plástico")).toBeTruthy();
    fireEvent.change(dialog.getByLabelText("Moneda de la operación"), {
      target: { value: "USD" },
    });
    fireEvent.change(dialog.getByLabelText("Importe cobrado en MXN"), {
      target: { value: "172.50" },
    });
    fireEvent.change(dialog.getByLabelText("Importe en USD"), { target: { value: "10" } });
    expect(dialog.getByText("Tipo de cambio: 1 USD = 17.2500 MXN.")).toBeTruthy();
    fireEvent.click(dialog.getByRole("button", { name: "Capturar" }));

    await screen.findByText("El movimiento quedó guardado.");
    expect(api.lastCall("POST /spaces/e-casa/transactions").body).toMatchObject({
      account_id: "a-oro",
      amount_cents: 17_250,
      currency: "USD",
      original_amount_cents: 1_000,
    });
  });

  it("un ingreso con fuente toma su cuenta y su categoría", async () => {
    const api = fakeApi({
      ...ledgerRoutes(),
      "POST /spaces/e-casa/transactions": { status: 201, body: SUELDO },
    });
    renderMovements(<MovementsPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Capturar" }));

    const dialog = within(screen.getByRole("dialog", { name: "Capturar movimiento" }));
    fireEvent.change(dialog.getByLabelText("Tipo"), { target: { value: "income" } });
    fireEvent.change(dialog.getByLabelText("Fuente de ingreso"), {
      target: { value: "s-sueldo" },
    });
    expect((dialog.getByLabelText("Cuenta") as HTMLSelectElement).value).toBe("a-nomina");
    expect((dialog.getByLabelText("Categoría") as HTMLSelectElement).value).toBe("c-sueldo");
    fireEvent.change(dialog.getByLabelText("Importe"), { target: { value: "15000" } });
    fireEvent.click(dialog.getByRole("button", { name: "Capturar" }));

    await screen.findByText("El movimiento quedó guardado.");
    expect(api.lastCall("POST /spaces/e-casa/transactions").body).toMatchObject({
      type: "income",
      account_id: "a-nomina",
      category_id: "c-sueldo",
      income_source_id: "s-sueldo",
      amount_cents: 1_500_000,
    });
  });

  it("un importe ilegible se marca sin ir al servidor", async () => {
    const api = fakeApi(ledgerRoutes());
    renderMovements(<MovementsPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Capturar" }));

    const dialog = within(screen.getByRole("dialog", { name: "Capturar movimiento" }));
    fireEvent.change(dialog.getByLabelText("Importe"), { target: { value: "doce" } });
    fireEvent.click(dialog.getByRole("button", { name: "Capturar" }));

    expect(await dialog.findByText("Escribe un importe mayor que cero, como 245.50.")).toBeTruthy();
    expect(api.callsTo("POST /spaces/e-casa/transactions")).toHaveLength(0);
  });

  it("un pago de tarjeta se captura como transferencia", async () => {
    const api = fakeApi({
      ...ledgerRoutes(),
      "POST /spaces/e-casa/transfers": { status: 201, body: {} },
    });
    renderMovements(<MovementsPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Transferencia" }));

    const dialog = within(screen.getByRole("dialog", { name: "Capturar transferencia" }));
    fireEvent.change(dialog.getByLabelText("Sale de"), { target: { value: "a-nomina" } });
    fireEvent.change(dialog.getByLabelText("Entra a"), { target: { value: "a-oro" } });
    expect(dialog.getByText("pago de tarjeta")).toBeTruthy();
    fireEvent.change(dialog.getByLabelText("Importe"), { target: { value: "1,200" } });
    fireEvent.click(dialog.getByRole("button", { name: "Capturar" }));

    expect(await screen.findByText("La transferencia quedó guardada.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/transfers").body).toEqual({
      from_account_id: "a-nomina",
      to_account_id: "a-oro",
      date: todayInZone("America/Monterrey"),
      amount_cents: 120_000,
      description: "",
      notes: "",
    });
  });
});

/** Detalle de ejemplo: el gasto del súper con su alta en la historia. */
function detailOf(changes: Partial<TransactionDetail> = {}): TransactionDetail {
  return {
    ...transactionOf(),
    history: [
      {
        id: "h-1",
        created_at: "2026-12-12T18:00:00Z",
        action: "transaction.created",
        actor_name: "Ana Ejemplo",
        before: null,
        after: null,
      },
      {
        id: "h-2",
        created_at: "2026-12-13T18:00:00Z",
        action: "transaction.updated",
        actor_name: "Ana Ejemplo",
        before: {
          category_id: "c-comida",
          amount_cents: 10_000,
          original_currency: "USD",
          original_amount_cents: 4_500,
        },
        after: {
          category_id: "c-super",
          amount_cents: 15_050,
          original_currency: "USD",
          original_amount_cents: 5_000,
        },
      },
    ],
    ...changes,
  };
}

/** Dibuja el detalle de un movimiento en su ruta. */
function renderDetail(id: string, role: "owner" | "editor" | "viewer" = "owner") {
  return renderMovements(
    <Routes>
      <Route
        path="/movimientos/:id"
        element={<MovementDetailPage />}
      />
    </Routes>,
    `/movimientos/${id}`,
    role,
  );
}

describe("detalle de un movimiento", () => {
  it("muestra sus datos y su historia con nombres en lugar de identificadores", async () => {
    fakeApi({
      ...ledgerRoutes(),
      "GET /spaces/e-casa/transactions/t-super": { body: detailOf() },
    });
    renderDetail("t-super");

    expect(await screen.findByRole("heading", { name: "OXXO SUC 123" })).toBeTruthy();
    expect(screen.getByText("-$150.50")).toBeTruthy();
    expect(screen.getByRole("link", { name: "Nómina" }).getAttribute("href")).toBe(
      "/cuentas/a-nomina",
    );
    expect(screen.getByText("Movimiento modificado")).toBeTruthy();
    // Los identificadores de la historia se leen con su nombre.
    expect(await screen.findByText("Comida", { exact: false })).toBeTruthy();
    expect(screen.getByText("$100.00", { exact: false })).toBeTruthy();
    // El importe original se escribe en su moneda, no en la de la cuenta.
    expect(screen.getByText("US$45.00 → US$50.00", { exact: false })).toBeTruthy();
  });

  it("al corregir la categoría, el Titular puede aplicarla a los futuros", async () => {
    const api = fakeApi({
      ...ledgerRoutes(),
      "GET /spaces/e-casa/transactions/t-super": { body: detailOf() },
      "PUT /spaces/e-casa/transactions/t-super": {
        body: transactionOf({ category_id: "c-restaurantes", category_name: "Restaurantes" }),
      },
      "POST /spaces/e-casa/rules/learn": { body: {} },
    });
    renderDetail("t-super");
    fireEvent.click(await screen.findByRole("button", { name: "Editar" }));

    const dialog = within(await screen.findByRole("dialog", { name: "Editar movimiento" }));
    fireEvent.change(dialog.getByLabelText("Categoría"), { target: { value: "c-restaurantes" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));

    await screen.findByText("El movimiento quedó guardado.");
    // La edición manda todos los datos, con lo que ya tenía.
    expect(api.lastCall("PUT /spaces/e-casa/transactions/t-super").body).toEqual({
      type: "expense",
      account_id: "a-nomina",
      date: "2026-12-12",
      description: "OXXO SUC 123",
      notes: "",
      amount_cents: 15_050,
      currency: "",
      category_id: "c-restaurantes",
      person_id: "p-ana",
      plastic_id: "",
      income_source_id: "",
      is_business: false,
    });
    fireEvent.click(screen.getByRole("button", { name: "Sí, crear la regla" }));

    expect(
      await screen.findByText("Listo: los próximos movimientos de OXXO irán a «Restaurantes»."),
    ).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/rules/learn").body).toEqual({
      transaction_id: "t-super",
    });
  });

  it("quien no puede cambiarlo solo lo ve", async () => {
    fakeApi({
      ...ledgerRoutes(),
      "GET /spaces/e-casa/transactions/t-super": { body: detailOf({ can_edit: false }) },
    });
    renderDetail("t-super", "editor");

    await screen.findByRole("heading", { name: "OXXO SUC 123" });
    expect(screen.queryByRole("button", { name: "Editar" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Borrar" })).toBeNull();
  });

  it("una pata de transferencia se borra con su pareja y se puede restaurar", async () => {
    const leg = detailOf({
      id: "t-pago",
      description: "",
      type: "card_payment",
      transfer_id: "tr-1",
      transfer_kind: "card_payment",
      counterpart_account_id: "a-oro",
      counterpart_account_name: "Oro",
      category_id: null,
      category_name: "",
      history: [],
    });
    let deleted = false;
    const api = fakeApi({
      ...ledgerRoutes(),
      "GET /spaces/e-casa/transactions/t-pago": () => ({
        body: { ...leg, deleted_at: deleted ? "2026-12-14T18:00:00Z" : null },
      }),
      "DELETE /spaces/e-casa/transactions/t-pago": () => {
        deleted = true;
        return { body: leg };
      },
      "POST /spaces/e-casa/transactions/t-pago/restore": () => {
        deleted = false;
        return { body: leg };
      },
    });
    renderDetail("t-pago");

    expect(await screen.findByRole("heading", { name: "Pago de tarjeta a Oro" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Editar" })).toBeNull();
    expect(screen.getByRole("button", { name: "Editar transferencia" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Borrar" }));
    const confirm = within(screen.getByRole("dialog", { name: "Borrar transferencia" }));
    expect(confirm.getByText("Se borran las dos partes", { exact: false })).toBeTruthy();
    fireEvent.click(confirm.getByRole("button", { name: "Borrar" }));

    expect(await screen.findByText("La transferencia quedó borrada.")).toBeTruthy();
    expect(await screen.findByText("Este movimiento está borrado", { exact: false })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Restaurar" }));
    expect(await screen.findByText("La transferencia quedó restaurada.")).toBeTruthy();
    expect(api.callsTo("POST /spaces/e-casa/transactions/t-pago/restore")).toHaveLength(1);
  });

  it("una compra a MSI se edita pero no se borra suelta, y su mensualidad tampoco", async () => {
    fakeApi({
      ...ledgerRoutes(),
      "GET /spaces/e-casa/transactions/t-tv": {
        body: detailOf({
          id: "t-tv",
          account_id: "a-oro",
          account_name: "Oro",
          description: "Pantalla",
          installment_plan_id: "plan-tv",
        }),
      },
      "GET /spaces/e-casa/transactions/t-tv-1": {
        body: detailOf({
          id: "t-tv-1",
          type: "installment",
          account_id: "a-oro",
          account_name: "Oro",
          description: "Pantalla",
          installment_plan_id: "plan-tv",
          installment_number: 1,
        }),
      },
    });
    const { unmount } = renderDetail("t-tv");

    expect(await screen.findByText("Compra a meses sin intereses")).toBeTruthy();
    const links = screen.getAllByRole("link", { name: "Oro" });
    expect(links.map((link) => link.getAttribute("href"))).toContain("/tarjetas/a-oro");
    expect(await screen.findByRole("button", { name: "Editar" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Borrar" })).toBeNull();
    unmount();

    renderDetail("t-tv-1");
    expect(await screen.findByText("Mensualidad 1 de un plan de MSI")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Editar" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Borrar" })).toBeNull();
  });
});

// Pruebas del reparto de un movimiento entre facturas (etapa 8): los cálculos del formulario y el
// diálogo desde el detalle del movimiento, con la API simulada y datos sintéticos.

import { fireEvent, screen, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { CfdiAllocation, CfdiAllocationInvoice, CfdiDocument } from "../../lib/cfdiTypes";
import type { TransactionDetail } from "../../lib/ledgerTypes";
import { fakeApi } from "../../test/fakeApi";
import { personOf, sessionOf, spaceOf } from "../../test/fixtures";
import { accountOf, catalogOf, categoriesOf, transactionOf } from "../../test/ledgerFixtures";
import { renderWithSession } from "../../test/render";
import { proposeRow, readRows, rowOf, rowsTaken, takenFor } from "./cfdiAllocation";
import { MovementDetailPage } from "./MovementDetailPage";

/** Una factura emitida en pesos con su total y su saldo. */
function invoiceOf(
  id: string,
  folio: string,
  date: string,
  available: number,
  changes: Partial<CfdiAllocationInvoice> = {},
): CfdiAllocationInvoice {
  const document = {
    id,
    uuid: `CFD10000-7000-4000-8000-00000000000${folio.slice(-1)}`,
    kind: "I",
    series: "A",
    folio,
    issue_date: date,
    currency: "MXN",
    total_cents: available,
    balance_cents: available,
    direction: "issued",
    status: "pending",
  } as CfdiDocument;
  return {
    document,
    label: `A-${folio}`,
    counterpart: "CLIENTE INVENTADO",
    selected: false,
    available_cents: available,
    applied_cents: 0,
    transaction_cents: 0,
    rate: "1.0000000000",
    ...changes,
  };
}

/** El depósito que paga las tres facturas. */
const DEPOSIT: TransactionDetail = {
  ...transactionOf({
    id: "t-deposito",
    description: "DEPOSITO CLIENTE",
    direction: "in",
    type: "income",
    amount_cents: 1_972_000,
    category_id: null,
    category_name: "",
  }),
  history: [],
  cfdi: null,
};

/** El reparto sin ligas del depósito: las tres facturas ofrecidas. */
function emptyAllocation(): CfdiAllocation {
  return {
    transaction: {
      id: "t-deposito",
      date: DEPOSIT.date,
      description: DEPOSIT.description,
      direction: "in",
      type: "income",
      amount_cents: 1_972_000,
      account_name: "Nómina",
      account_currency: "MXN",
      free_cents: 1_972_000,
      days_apart: 0,
    },
    complement_links: [],
    complement_cents: 0,
    room_cents: 1_972_000,
    invoices: [
      invoiceOf("d-203", "203", "2026-12-05", 232_000),
      invoiceOf("d-202", "202", "2026-12-03", 1_160_000),
      invoiceOf("d-201", "201", "2026-12-01", 580_000),
    ],
    assigned_cents: 0,
    unassigned_cents: 1_972_000,
  };
}

/** Dibuja el detalle del depósito en la dirección dada. */
function renderDeposit(
  path = "/movimientos/t-deposito",
  role: "owner" | "editor" | "viewer" = "editor",
) {
  return renderWithSession(
    <Routes>
      <Route
        path="/movimientos/:id"
        element={<MovementDetailPage />}
      />
    </Routes>,
    sessionOf(),
    path,
    { current: spaceOf({ role }) },
  );
}

/** Respuestas de las opciones del espacio y del depósito. */
function depositRoutes() {
  return {
    "GET /spaces/e-casa/accounts": { body: { items: [accountOf()] } },
    "GET /spaces/e-casa/categories": { body: { items: categoriesOf() } },
    "GET /spaces/e-casa/people": {
      body: { items: [personOf({ id: "p-ana", name: "Ana Ejemplo" })], colors: ["blue"] },
    },
    "GET /spaces/e-casa/income-sources": { body: { items: [] } },
    "GET /catalog": { body: catalogOf() },
    "GET /spaces/e-casa/transactions/t-deposito": { body: DEPOSIT },
  };
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("cálculos del reparto", () => {
  it("propone lo que cabe en el saldo de la factura y en lo que le queda al movimiento", () => {
    const invoice = invoiceOf("d-202", "202", "2026-12-03", 1_160_000);
    expect(proposeRow(invoice, 2_000_000, "MXN").applied).toBe("11600.00");
    expect(proposeRow(invoice, 500_000, "MXN").applied).toBe("5000.00");
    expect(proposeRow(invoice, 0, "MXN").applied).toBe("");
  });

  it("en otra moneda convierte con la equivalencia y sin ella deja los importes vacíos", () => {
    // Una factura de 348,000.00 MXN desde una cuenta en dólares: 17.7331 pesos por dólar.
    const pesos = invoiceOf("d-220", "220", "2026-12-11", 34_800_000, { rate: "17.7331000000" });
    const row = proposeRow(pesos, 1_962_432, "USD");
    expect(row.applied).toBe("348000.00");
    expect(row.taken).toBe("19624.32");
    expect(takenFor(34_800_000, "17.7331")).toBe(1_962_432);
    expect(proposeRow({ ...pesos, rate: null }, 1_962_432, "USD").applied).toBe("");
  });

  it("lee las filas y marca las que no tienen importe con el nombre de campo del servidor", () => {
    const rows = [
      rowOf(invoiceOf("d-201", "201", "2026-12-01", 580_000), 580_000, 580_000),
      { ...rowOf(invoiceOf("d-202", "202", "2026-12-03", 1_160_000), 0, 0), applied: "abc" },
    ];
    const { links, errors } = readRows(rows, "MXN");
    expect(links).toEqual([
      { document_id: "d-201", applied_cents: 580_000, transaction_cents: 580_000 },
    ]);
    expect(errors).toEqual({ "links.1.applied_cents": "Escribe un importe mayor que cero." });
    expect(rowsTaken(rows, "MXN")).toBe(580_000);
  });
});

describe("repartir un movimiento entre facturas", () => {
  it("agrega tres facturas, corrige una y guarda el reparto", async () => {
    const api = fakeApi({
      ...depositRoutes(),
      "GET /spaces/e-casa/transactions/t-deposito/cfdi-allocation": { body: emptyAllocation() },
      "PUT /spaces/e-casa/transactions/t-deposito/cfdi-links": { body: emptyAllocation() },
    });
    renderDeposit();

    fireEvent.click(await screen.findByRole("button", { name: "Repartir entre facturas" }));
    const dialog = within(await screen.findByRole("dialog", { name: "Repartir entre facturas" }));
    expect(await dialog.findByText("Agrega las facturas que paga este movimiento.")).toBeTruthy();
    const offered = within(dialog.getByRole("list", { name: "Facturas para agregar" }));
    for (const name of ["A-201", "A-202", "A-203"]) {
      const item = offered.getByText(`Factura ${name}`).closest("li");
      fireEvent.click(within(item as HTMLElement).getByRole("button", { name: "Agregar" }));
    }
    const fields = dialog.getAllByLabelText("Aplicar (MXN)") as HTMLInputElement[];
    expect(fields.map((field) => field.value)).toEqual(["5800.00", "11600.00", "2320.00"]);
    fireEvent.change(fields[2] as HTMLInputElement, { target: { value: "1000" } });
    expect(dialog.getByText(/Sin factura/).textContent).toContain("$1,320.00");

    fireEvent.click(dialog.getByRole("button", { name: "Guardar reparto" }));
    expect(await screen.findByText("El reparto entre facturas quedó guardado.")).toBeTruthy();
    expect(api.lastCall("PUT /spaces/e-casa/transactions/t-deposito/cfdi-links").body).toEqual({
      links: [
        { document_id: "d-201", applied_cents: 580_000, transaction_cents: 580_000 },
        { document_id: "d-202", applied_cents: 1_160_000, transaction_cents: 1_160_000 },
        { document_id: "d-203", applied_cents: 100_000, transaction_cents: 100_000 },
      ],
    });
  });

  it("desde una factura abre con ella propuesta y muestra los errores del servidor", async () => {
    const proposal = emptyAllocation();
    proposal.invoices = [
      invoiceOf("d-203", "203", "2026-12-05", 232_000, {
        selected: true,
        applied_cents: 232_000,
        transaction_cents: 232_000,
      }),
      ...proposal.invoices.filter((invoice) => invoice.document.id !== "d-203"),
    ];
    const api = fakeApi({
      ...depositRoutes(),
      "GET /spaces/e-casa/transactions/t-deposito/cfdi-allocation": (call) => ({
        body: call.query.has("documents") ? proposal : emptyAllocation(),
      }),
      "PUT /spaces/e-casa/transactions/t-deposito/cfdi-links": {
        status: 400,
        body: {
          error: {
            code: "validation_failed",
            message: "Revisa los datos marcados.",
            fields: { "links.0.applied_cents": "A la factura solo le faltan 2,320.00 MXN." },
          },
        },
      },
    });
    renderDeposit("/movimientos/t-deposito?repartir=d-203");

    const dialog = within(await screen.findByRole("dialog", { name: "Repartir entre facturas" }));
    const field = (await dialog.findByLabelText("Aplicar (MXN)")) as HTMLInputElement;
    expect(field.value).toBe("2320.00");
    expect(
      api
        .lastCall("GET /spaces/e-casa/transactions/t-deposito/cfdi-allocation")
        .query.get("documents"),
    ).toBe("d-203");
    fireEvent.change(field, { target: { value: "3000" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar reparto" }));
    expect(await dialog.findByText("A la factura solo le faltan 2,320.00 MXN.")).toBeTruthy();
  });

  it("quien solo consulta ve las facturas sin poder repartir", async () => {
    fakeApi({
      ...depositRoutes(),
      "GET /spaces/e-casa/transactions/t-deposito": {
        body: {
          ...DEPOSIT,
          cfdi: { links: [], assigned_cents: 0, unassigned_cents: 1_972_000 },
        },
      },
    });
    renderDeposit("/movimientos/t-deposito", "viewer");

    expect(await screen.findByRole("heading", { name: "Facturas" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Repartir entre facturas" })).toBeNull();
  });
});

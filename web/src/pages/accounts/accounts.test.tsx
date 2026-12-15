// Pruebas de las cuentas y tarjetas del espacio: lista con saldos, alta, verificación de
// saldo con ajuste y la vista en tarjetas del celular, con la API simulada y datos sintéticos.

import { fireEvent, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { todayInZone } from "../../lib/dates";
import type { BalanceCheck } from "../../lib/ledgerTypes";
import { fakeApi } from "../../test/fakeApi";
import { personOf, sessionOf, spaceOf } from "../../test/fixtures";
import { accountOf, cardOf, cashOf, catalogOf } from "../../test/ledgerFixtures";
import { simulateNarrowScreen } from "../../test/narrowScreen";
import { renderWithSession } from "../../test/render";
import { AccountsPage } from "./AccountsPage";

/** Respuestas de las listas que pide la pantalla: dos cuentas, una tarjeta y el catálogo. */
function ledgerRoutes() {
  return {
    "GET /spaces/e-casa/accounts": { body: { items: [accountOf(), cashOf(), cardOf()] } },
    "GET /spaces/e-casa/categories": { body: { items: [] } },
    "GET /spaces/e-casa/people": {
      body: {
        items: [personOf({ id: "p-ana", name: "Ana Ejemplo", user_id: "u-ana" })],
        colors: ["blue"],
      },
    },
    "GET /spaces/e-casa/income-sources": { body: { items: [] } },
    "GET /catalog": { body: catalogOf() },
  };
}

/** Dibuja la pantalla en el espacio «Casa» con el rol dado. */
function renderAccounts(ui: React.ReactNode, role: "owner" | "editor" | "viewer" = "owner") {
  return renderWithSession(ui, sessionOf(), "/cuentas", { current: spaceOf({ role }) });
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

describe("cuentas", () => {
  it("lista las cuentas de débito y el efectivo con su saldo y el total; sin tarjetas", async () => {
    fakeApi(ledgerRoutes());
    renderAccounts(<AccountsPage />);

    expect(await screen.findByText("Nómina")).toBeTruthy();
    expect(screen.getByText("Saldo total:", { exact: false }).textContent).toContain("$9,000.00");
    const nomina = within(rowOf("Nómina"));
    expect(nomina.getByText("$8,500.00")).toBeTruthy();
    expect(nomina.getByRole("button", { name: "Verificar saldo" })).toBeTruthy();
    expect(nomina.getByRole("button", { name: "Editar" })).toBeTruthy();
    expect(nomina.getByRole("button", { name: "Archivar" })).toBeTruthy();
    expect(within(rowOf("Efectivo")).getByText("$500.00")).toBeTruthy();
    // La tarjeta de crédito tiene su propia pantalla.
    expect(screen.queryByText("Oro")).toBeNull();
  });

  it("quien solo puede ver no tiene acciones ni puede agregar cuentas", async () => {
    fakeApi(ledgerRoutes());
    renderAccounts(<AccountsPage />, "viewer");

    expect(await screen.findByText("Nómina")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Agregar cuenta" })).toBeNull();
    expect(within(rowOf("Nómina")).queryAllByRole("button")).toHaveLength(0);
  });

  it("da de alta una cuenta de débito con su saldo inicial", async () => {
    const api = fakeApi({
      ...ledgerRoutes(),
      "POST /spaces/e-casa/accounts": {
        status: 201,
        body: accountOf({ id: "a-ahorro", name: "Ahorro" }),
      },
    });
    renderAccounts(<AccountsPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Agregar cuenta" }));

    const dialog = within(screen.getByRole("dialog", { name: "Agregar cuenta" }));
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: "Ahorro" } });
    fireEvent.change(dialog.getByLabelText("Banco"), { target: { value: "b-norte" } });
    fireEvent.change(dialog.getByLabelText("Últimos 4 dígitos"), { target: { value: "9876" } });
    fireEvent.change(dialog.getByLabelText("Saldo inicial"), { target: { value: "2,500.50" } });
    fireEvent.change(dialog.getByLabelText("Desde"), { target: { value: "2026-12-01" } });
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));

    expect(await screen.findByText("Ahorro quedó guardada.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/accounts").body).toMatchObject({
      kind: "debit",
      name: "Ahorro",
      bank_id: "b-norte",
      last4: "9876",
      currency: "MXN",
      opening_balance_cents: 250_050,
      opening_date: "2026-12-01",
      plastics: [],
    });
  });

  it("verificar el efectivo con una diferencia avisa y registra el ajuste", async () => {
    const check: BalanceCheck = {
      id: "v-1",
      account_id: "a-efectivo",
      check_date: "2026-12-14",
      real_balance_cents: 45_000,
      computed_balance_cents: 50_000,
      difference_cents: -5_000,
      adjustment_transaction_id: "t-ajuste",
      created_by_name: "Ana Ejemplo",
      created_at: "2026-12-14T18:00:00Z",
    };
    const api = fakeApi({
      ...ledgerRoutes(),
      "GET /spaces/e-casa/accounts/a-efectivo/balance": {
        body: { account_id: "a-efectivo", date: "2026-12-14", balance_cents: 50_000 },
      },
      "POST /spaces/e-casa/accounts/a-efectivo/balance-checks": { status: 201, body: check },
    });
    renderAccounts(<AccountsPage />, "editor");
    await screen.findAllByText("Efectivo");
    fireEvent.click(within(rowOf("Efectivo")).getByRole("button", { name: "Verificar saldo" }));

    const dialog = within(screen.getByRole("dialog", { name: "Verificar saldo de Efectivo" }));
    expect(await dialog.findByText("$500.00")).toBeTruthy();
    fireEvent.change(dialog.getByLabelText("Saldo real"), { target: { value: "450" } });
    expect(dialog.getByText("Salió dinero que no se capturó.", { exact: false })).toBeTruthy();
    expect(dialog.getByText("-$50.00")).toBeTruthy();
    fireEvent.click(dialog.getByRole("button", { name: "Registrar y ajustar" }));

    expect(await screen.findByText("Saldo de Efectivo verificado y ajustado.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/accounts/a-efectivo/balance-checks").body).toEqual({
      check_date: todayInZone("America/Monterrey"),
      real_balance_cents: 45_000,
      adjust: true,
    });
  });

  it("en el celular cada cuenta es una tarjeta con su saldo, sin tabla", async () => {
    simulateNarrowScreen();
    fakeApi(ledgerRoutes());
    renderAccounts(<AccountsPage />);

    await screen.findByText("Nómina");
    expect(screen.queryByRole("table")).toBeNull();
    const items = screen.getAllByRole("listitem");
    expect(items).toHaveLength(2);
    const nomina = within(items[0] as HTMLElement);
    expect(nomina.getByText("$8,500.00")).toBeTruthy();
    expect(nomina.getByRole("button", { name: "Verificar saldo" })).toBeTruthy();
  });
});

describe("tarjetas", () => {
  it("lista solo las tarjetas con su deuda total", async () => {
    fakeApi(ledgerRoutes());
    renderAccounts(<AccountsPage cards />);

    expect(await screen.findByText("Oro")).toBeTruthy();
    expect(screen.getByText("Deuda total:", { exact: false }).textContent).toContain("$1,200.00");
    expect(screen.queryByText("Nómina")).toBeNull();
  });

  it("al dar de alta una tarjeta se puede indicar el plástico titular", async () => {
    const api = fakeApi({
      ...ledgerRoutes(),
      "POST /spaces/e-casa/accounts": { status: 201, body: cardOf({ id: "a-azul", name: "Azul" }) },
    });
    renderAccounts(<AccountsPage cards />);
    fireEvent.click(await screen.findByRole("button", { name: "Agregar tarjeta" }));

    const dialog = within(screen.getByRole("dialog", { name: "Agregar tarjeta" }));
    // Las tarjetas no eligen clase ni dueño: el dueño de cada plástico es su persona.
    expect(dialog.queryByLabelText("Clase")).toBeNull();
    expect(dialog.queryByLabelText("De quién es")).toBeNull();
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: "Azul" } });
    fireEvent.change(dialog.getByLabelText("Desde"), { target: { value: "2026-12-01" } });
    fireEvent.change(dialog.getByLabelText("Día de corte"), { target: { value: "5" } });
    fireEvent.change(dialog.getByLabelText("Titular del plástico"), { target: { value: "p-ana" } });
    fireEvent.change(dialog.getByLabelText("Últimos 4 del plástico titular"), {
      target: { value: "2222" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));

    expect(await screen.findByText("Azul quedó guardada.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/accounts").body).toMatchObject({
      kind: "credit_card",
      name: "Azul",
      statement_day: 5,
      payment_due_rule: "days_after_statement",
      payment_due_days: 20,
      plastics: [{ person_id: "p-ana", last4: "2222", label: "", is_additional: false }],
    });
  });
});

// Pruebas de las tarjetas: la lista con el estado del pago y los compromisos de MSI, la
// pantalla de una tarjeta con sus pagos, datos del estado de cuenta y planes de MSI, y el
// enlace del aviso de pago que abre otro espacio. API simulada y datos sintéticos.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { Commitments } from "../../lib/ledgerTypes";
import { SpaceRequired } from "../../routes/SpaceRequired";
import { fakeApi } from "../../test/fakeApi";
import { personOf, sessionOf, spaceOf } from "../../test/fixtures";
import {
  accountOf,
  cardDetailOf,
  cardOf,
  cardSummaryOf,
  cashOf,
  catalogOf,
  categoriesOf,
  planOf,
} from "../../test/ledgerFixtures";
import { currentLocation, renderWithSession } from "../../test/render";
import { CardPayments } from "../home/CardPayments";
import { CardDetailPage } from "./CardDetailPage";
import { CardsPage } from "./CardsPage";

/** Compromisos con el plan de la pantalla: $1,000 al mes hasta diciembre de 2027. */
function commitmentsOf(): Commitments {
  return {
    plans: [planOf()],
    cards: [
      {
        account_id: "a-oro",
        account_name: "Oro",
        currency: "MXN",
        monthly_cents: 100_000,
        plans_count: 1,
        ends_on: "2027-12-05",
      },
    ],
    months: [
      { month: "2027-01", amounts: [{ currency: "MXN", cents: 100_000 }] },
      { month: "2027-02", amounts: [{ currency: "MXN", cents: 100_000 }] },
    ],
  };
}

/** Respuestas de las listas que piden las pantallas de tarjetas. */
function cardRoutes() {
  return {
    "GET /spaces/e-casa/accounts": { body: { items: [accountOf(), cashOf(), cardOf()] } },
    "GET /spaces/e-casa/categories": { body: { items: categoriesOf() } },
    "GET /spaces/e-casa/people": {
      body: {
        items: [personOf({ id: "p-ana", name: "Ana Ejemplo", user_id: "u-ana" })],
        colors: ["blue"],
      },
    },
    "GET /spaces/e-casa/income-sources": { body: { items: [] } },
    "GET /catalog": { body: catalogOf() },
    "GET /spaces/e-casa/cards": { body: { items: [cardSummaryOf()] } },
    "GET /spaces/e-casa/cards/a-oro": { body: cardDetailOf() },
    "GET /spaces/e-casa/installment-commitments": { body: commitmentsOf() },
  };
}

/** Dibuja una pantalla de tarjetas en el espacio «Casa» con el rol dado. */
function renderCards(
  ui: React.ReactNode,
  path = "/tarjetas",
  role: "owner" | "editor" | "viewer" = "owner",
) {
  return renderWithSession(ui, sessionOf(), path, { current: spaceOf({ role }) });
}

/** Dibuja la pantalla de «Oro» en su ruta. */
function renderDetail(role: "owner" | "editor" | "viewer" = "owner") {
  return renderCards(
    <Routes>
      <Route
        path="/tarjetas/:id"
        element={<CardDetailPage />}
      />
    </Routes>,
    "/tarjetas/a-oro",
    role,
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("lista de tarjetas", () => {
  it("muestra el estado del último corte, la deuda total y los compromisos de MSI", async () => {
    fakeApi(cardRoutes());
    renderCards(<CardsPage />);

    const link = await screen.findByRole("link", { name: "Oro" });
    expect(link.getAttribute("href")).toBe("/tarjetas/a-oro");
    expect(screen.getByText("Deuda total:", { exact: false }).textContent).toContain("$1,200.00");
    const row = within(link.closest("tr") as HTMLElement);
    expect(row.getByText("Pendiente")).toBeTruthy();
    // Falta lo que no se ha pagado de la meta: 2,500 − 1,000.
    expect(row.getByText("$1,500.00")).toBeTruthy();
    expect(row.getByText("Límite 25 dic 2026 · Faltan 11 días")).toBeTruthy();
    expect(row.getByText("05 ene 2027")).toBeTruthy();
    expect(row.getByText("Corta en 22 días")).toBeTruthy();
    expect(row.getByText("$48,800.00")).toBeTruthy();
    // Compromisos de MSI: total al mes, por tarjeta y mes a mes.
    expect(await screen.findByText("Total al mes:", { exact: false })).toBeTruthy();
    expect(screen.getByText("diciembre 2027")).toBeTruthy();
    expect(screen.getByText("enero 2027")).toBeTruthy();
  });

  it("al dar de alta una tarjeta se puede indicar el plástico titular", async () => {
    const api = fakeApi({
      ...cardRoutes(),
      "POST /spaces/e-casa/accounts": { status: 201, body: cardOf({ id: "a-azul", name: "Azul" }) },
    });
    renderCards(<CardsPage />);
    await screen.findByRole("link", { name: "Oro" });
    fireEvent.click(screen.getByRole("button", { name: "Agregar tarjeta" }));

    const dialog = within(await screen.findByRole("dialog", { name: "Agregar tarjeta" }));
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

  it("sin compras a meses lo dice, y el Lector no ve los botones del Titular", async () => {
    fakeApi({
      ...cardRoutes(),
      "GET /spaces/e-casa/installment-commitments": {
        body: { plans: [], cards: [], months: [] },
      },
    });
    renderCards(<CardsPage />, "/tarjetas", "viewer");

    expect(await screen.findByText("No hay compras a meses sin intereses vigentes.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Agregar tarjeta" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Editar" })).toBeNull();
  });
});

describe("pantalla de una tarjeta", () => {
  it("muestra el pago del último corte, el historial y los planes de MSI", async () => {
    fakeApi(cardRoutes());
    renderDetail();

    expect(await screen.findByRole("heading", { name: "Oro" })).toBeTruthy();
    expect(screen.getByText("Crédito disponible")).toBeTruthy();
    expect(screen.getByText("$48,800.00")).toBeTruthy();
    expect(screen.getByText("Pago del corte del 05 dic 2026")).toBeTruthy();
    expect(screen.getByText("Límite de pago: 25 dic 2026 · Faltan 11 días")).toBeTruthy();
    // El historial trae el periodo en curso, que todavía no tiene meta.
    const history = within(screen.getByRole("region", { name: "Historial de periodos" }));
    expect(history.getByText("En curso")).toBeTruthy();
    expect(history.getByText("Aún no corta")).toBeTruthy();
    expect(history.getByText("Pendiente")).toBeTruthy();
    const plans = within(screen.getByRole("region", { name: "Compras a meses sin intereses" }));
    expect(plans.getByRole("link", { name: "Pantalla" }).getAttribute("href")).toBe(
      "/movimientos/t-tv",
    );
    expect(plans.getByText("0 de 12")).toBeTruthy();
    // El total de la compra y lo que falta por cargar, porque todavía no se carga nada.
    expect(plans.getAllByText("$12,000.00")).toHaveLength(2);
  });

  it("registra un pago desde una cuenta como transferencia, por lo que falta", async () => {
    const api = fakeApi({
      ...cardRoutes(),
      "POST /spaces/e-casa/transfers": { status: 201, body: {} },
    });
    renderDetail();
    fireEvent.click(await screen.findByRole("button", { name: "Registrar pago" }));

    const dialog = within(await screen.findByRole("dialog", { name: "Pagar Oro" }));
    expect((dialog.getByLabelText("Importe (MXN)") as HTMLInputElement).value).toBe("1500.00");
    fireEvent.click(dialog.getByRole("button", { name: "Registrar pago" }));

    expect(await screen.findByText("Pago a Oro registrado.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/transfers").body).toMatchObject({
      from_account_id: "a-nomina",
      to_account_id: "a-oro",
      amount_cents: 150_000,
    });
  });

  it("registra un abono sin cuenta de origen si se pagó desde fuera de Konto", async () => {
    const api = fakeApi({
      ...cardRoutes(),
      "POST /spaces/e-casa/cards/a-oro/credits": { status: 201, body: {} },
    });
    renderDetail();
    fireEvent.click(await screen.findByRole("button", { name: "Registrar pago" }));

    const dialog = within(await screen.findByRole("dialog", { name: "Pagar Oro" }));
    fireEvent.change(dialog.getByLabelText("Desde"), { target: { value: "outside" } });
    fireEvent.change(dialog.getByLabelText("Importe (MXN)"), { target: { value: "800" } });
    fireEvent.click(dialog.getByRole("button", { name: "Registrar pago" }));

    expect(await screen.findByText("Pago a Oro registrado.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/cards/a-oro/credits").body).toMatchObject({
      amount_cents: 80_000,
    });
    expect(api.callsTo("POST /spaces/e-casa/transfers")).toHaveLength(0);
  });

  it("captura los datos del estado de cuenta; lo vacío queda sin capturar y un pago confirmado no se borra", async () => {
    const api = fakeApi({
      ...cardRoutes(),
      "PUT /spaces/e-casa/cards/a-oro/periods/per-nov": {
        body: cardDetailOf().periods[1],
      },
    });
    renderDetail();
    fireEvent.click(await screen.findByRole("button", { name: "Datos del estado de cuenta" }));

    const dialog = within(
      await screen.findByRole("dialog", { name: "Estado de cuenta del corte del 05 dic 2026" }),
    );
    expect(
      (dialog.getByLabelText("Pago para no generar intereses") as HTMLInputElement).value,
    ).toBe("2500.00");
    fireEvent.change(dialog.getByLabelText("Pago mínimo"), { target: { value: "" } });
    fireEvent.change(dialog.getByLabelText("Intereses cobrados"), { target: { value: "abc" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));
    expect(
      await dialog.findByText("Escribe un importe como 1500.00, o déjalo vacío."),
    ).toBeTruthy();
    expect(
      dialog.getByText("Ya está confirmado: escribe el monto correcto; no vuelve a estimarse."),
    ).toBeTruthy();

    fireEvent.change(dialog.getByLabelText("Pago mínimo"), { target: { value: "300" } });
    fireEvent.change(dialog.getByLabelText("Intereses cobrados"), { target: { value: "0" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));
    expect(await screen.findByText("Datos del corte del 05 dic 2026 guardados.")).toBeTruthy();
    expect(api.lastCall("PUT /spaces/e-casa/cards/a-oro/periods/per-nov").body).toEqual({
      statement_balance_cents: 300_000,
      no_interest_payment_cents: 250_000,
      minimum_payment_cents: 30_000,
      interest_charged_cents: 0,
      fees_charged_cents: null,
      notes: "",
    });
  });

  it("da de alta una compra a MSI y muestra las mensualidades al escribir", async () => {
    const api = fakeApi({
      ...cardRoutes(),
      "POST /spaces/e-casa/cards/a-oro/installment-plans": {
        status: 201,
        body: planOf({ description: "Refrigerador", months: 3 }),
      },
    });
    renderDetail();
    fireEvent.click(await screen.findByRole("button", { name: "Compra a MSI" }));

    const dialog = within(
      await screen.findByRole("dialog", { name: "Compra a meses sin intereses en Oro" }),
    );
    fireEvent.change(dialog.getByLabelText("Descripción"), { target: { value: "Refrigerador" } });
    fireEvent.change(dialog.getByLabelText("Total (MXN)"), { target: { value: "1000" } });
    fireEvent.change(dialog.getByLabelText("Meses"), { target: { value: "3" } });
    // La última mensualidad absorbe los centavos que sobran, igual que en el servidor.
    expect(dialog.getByText("2 mensualidades de $333.33 y la última de $333.34.")).toBeTruthy();
    fireEvent.change(dialog.getByLabelText("Primera mensualidad"), { target: { value: "1" } });
    fireEvent.click(dialog.getByRole("button", { name: "Dar de alta" }));

    expect(await screen.findByText("Refrigerador quedó a 3 meses.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/cards/a-oro/installment-plans").body).toMatchObject({
      description: "Refrigerador",
      total_cents: 100_000,
      months: 3,
      first_statement_offset: 1,
      category_id: "",
      person_id: "",
      plastic_id: "",
    });
  });

  it("cancela un plan con confirmación y borra otro capturado por error", async () => {
    const api = fakeApi({
      ...cardRoutes(),
      "POST /spaces/e-casa/installment-plans/plan-tv/cancel": {
        body: planOf({ status: "cancelled" }),
      },
      "DELETE /spaces/e-casa/installment-plans/plan-tv": { status: 204 },
    });
    renderDetail();
    const plans = within(
      await screen.findByRole("region", { name: "Compras a meses sin intereses" }),
    );

    fireEvent.click(plans.getByRole("button", { name: "Cancelar" }));
    const cancel = within(await screen.findByRole("dialog", { name: "Cancelar el plan" }));
    expect(cancel.getByText("12 mensualidades por cargar", { exact: false })).toBeTruthy();
    fireEvent.click(cancel.getByRole("button", { name: "Cancelar el plan" }));
    expect(
      await screen.findByText("El plan quedó cancelado: ya no se cargarán más mensualidades."),
    ).toBeTruthy();
    expect(api.callsTo("POST /spaces/e-casa/installment-plans/plan-tv/cancel")).toHaveLength(1);

    fireEvent.click(plans.getByRole("button", { name: "Borrar" }));
    const remove = within(await screen.findByRole("dialog", { name: "Borrar el plan" }));
    fireEvent.click(remove.getByRole("button", { name: "Borrar" }));
    expect(
      await screen.findByText("El plan quedó borrado, con su compra y sus mensualidades."),
    ).toBeTruthy();
    expect(api.callsTo("DELETE /spaces/e-casa/installment-plans/plan-tv")).toHaveLength(1);
  });

  it("el Lector ve la tarjeta sin botones para capturar", async () => {
    fakeApi({
      ...cardRoutes(),
      "GET /spaces/e-casa/cards/a-oro": {
        body: cardDetailOf({ plans: [planOf({ can_edit: false })] }),
      },
    });
    renderDetail("viewer");

    expect(await screen.findByText("Pago del corte del 05 dic 2026")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Registrar pago" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Compra a MSI" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Estado de cuenta" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Borrar" })).toBeNull();
  });

  it("si el último corte no tiene estado de cuenta, marca los pagos como estimados y pide confirmarlos", async () => {
    const detail = cardDetailOf();
    const estimated = {
      ...detail.payment_period!,
      no_interest_payment_cents: 300_000,
      no_interest_payment_source: "estimated" as const,
      minimum_payment_cents: 62_500,
      minimum_payment_source: "estimated" as const,
      statement_balance_cents: null,
      target_cents: 300_000,
      target_estimated: true,
    };
    fakeApi({
      ...cardRoutes(),
      "GET /spaces/e-casa/cards/a-oro": {
        body: { ...detail, payment_period: estimated, periods: [estimated] },
      },
    });
    renderDetail();

    expect(await screen.findByText("Montos estimados")).toBeTruthy();
    expect(
      screen.getByText(/Konto estimó el pago para no generar intereses y el pago mínimo/),
    ).toBeTruthy();
    // Los dos pagos del corte y la meta del historial llevan la etiqueta.
    expect(screen.getAllByText("Estimado").length).toBeGreaterThanOrEqual(3);
    expect(screen.getByText("Saldo al corte según Konto")).toBeTruthy();

    // El formulario no copia la estimación: la ofrece como ayuda.
    fireEvent.click(screen.getByRole("button", { name: "Datos del estado de cuenta" }));
    const dialog = within(await screen.findByRole("dialog"));
    expect((dialog.getByLabelText("Pago mínimo") as HTMLInputElement).value).toBe("");
    expect(dialog.getByText(/Konto lo estima en \$625\.00/)).toBeTruthy();
  });

  it("muestra el pago leído del estado de cuenta sin la etiqueta de estimado", async () => {
    const detail = cardDetailOf();
    const imported = {
      ...detail.payment_period!,
      no_interest_payment_source: "statement" as const,
      minimum_payment_source: "statement" as const,
      source: "statement",
    };
    fakeApi({
      ...cardRoutes(),
      "GET /spaces/e-casa/cards/a-oro": {
        body: { ...detail, payment_period: imported, periods: [imported] },
      },
    });
    renderDetail();

    expect(await screen.findByText("Pago para no generar intereses")).toBeTruthy();
    expect(screen.queryByText("Estimado")).toBeNull();
    expect(screen.queryByText("Montos estimados")).toBeNull();
  });
});

describe("pagos de tarjeta en el tablero", () => {
  it("lista lo que falta pagar y marca como estimado lo que calculó Konto", async () => {
    const summary = cardSummaryOf();
    const estimated = {
      ...summary.payment_period!,
      no_interest_payment_source: "estimated" as const,
      target_estimated: true,
    };
    fakeApi({
      "GET /spaces/e-casa/cards": {
        body: {
          items: [
            { ...summary, payment_period: estimated },
            {
              ...summary,
              id: "a-azul",
              name: "Azul",
              payment_period: { ...estimated, status: "paid" },
            },
          ],
        },
      },
    });
    renderCards(<CardPayments space={spaceOf()} />, "/");

    expect(await screen.findByText("Pagos de tarjeta")).toBeTruthy();
    expect(screen.getByRole("link", { name: "Oro" })).toBeTruthy();
    expect(screen.getByText("Estimado")).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Azul" })).toBeNull();
  });

  it("no se muestra si no hay pagos pendientes", async () => {
    const api = fakeApi({ "GET /spaces/e-casa/cards": { body: { items: [] } } });
    renderCards(<CardPayments space={spaceOf()} />, "/");

    await waitFor(() => expect(api.callsTo("GET /spaces/e-casa/cards")).toHaveLength(1));
    expect(screen.queryByText("Pagos de tarjeta")).toBeNull();
  });
});

describe("enlace del aviso de pago", () => {
  it("abre el espacio que trae la dirección y quita el parámetro", async () => {
    const negocio = spaceOf({ id: "e-negocio", name: "Negocio" });
    const { spaces, container } = renderWithSession(
      <Routes>
        <Route element={<SpaceRequired />}>
          <Route
            path="/tarjetas/:id"
            element={<p>Pantalla de la tarjeta</p>}
          />
        </Route>
      </Routes>,
      sessionOf(),
      "/tarjetas/a-oro?espacio=e-negocio",
      { current: spaceOf(), spaces: [spaceOf(), negocio] },
    );

    expect(await screen.findByText("Pantalla de la tarjeta")).toBeTruthy();
    expect(spaces.select).toHaveBeenCalledWith("e-negocio");
    await waitFor(() => expect(currentLocation(container)).toBe("/tarjetas/a-oro"));
  });

  it("no cambia de espacio si el usuario no tiene el de la dirección", async () => {
    const { spaces } = renderWithSession(
      <Routes>
        <Route element={<SpaceRequired />}>
          <Route
            path="/tarjetas/:id"
            element={<p>Pantalla de la tarjeta</p>}
          />
        </Route>
      </Routes>,
      sessionOf(),
      "/tarjetas/a-oro?espacio=e-ajeno",
      { current: spaceOf() },
    );

    expect(await screen.findByText("Pantalla de la tarjeta")).toBeTruthy();
    expect(spaces.select).not.toHaveBeenCalled();
  });
});

// Pruebas de «Fugas del mes» (etapa 8): indicadores, gasto hormiga, categorías arriba de lo
// normal, recurrentes nuevos, el selector de mes y los mensajes sin datos, con la API simulada y
// datos sintéticos.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { monthOf, shiftMonth, todayInZone } from "../../lib/dates";
import { leaksOf } from "../../test/analysisFixtures";
import { fakeApi } from "../../test/fakeApi";
import { sessionOf, spaceOf } from "../../test/fixtures";
import { renderWithSession } from "../../test/render";
import { LeaksPage } from "./LeaksPage";

/** Dibuja la pantalla en el espacio «Casa» con el rol dado. */
function renderPage(role: "owner" | "editor" | "viewer" = "viewer") {
  return renderWithSession(<LeaksPage />, sessionOf(), "/fugas", {
    current: spaceOf({ role }),
  });
}

/** Devuelve la tarjeta de la página con ese título. */
function cardNamed(title: string) {
  return within(screen.getByRole("heading", { name: title }).closest("section") as HTMLElement);
}

describe("fugas del mes", () => {
  it("muestra cada fuga con su explicación", async () => {
    fakeApi({ "GET /spaces/e-casa/leaks": { body: leaksOf() } });
    renderPage();

    expect(await screen.findByText("1 ajuste al verificar saldos")).toBeTruthy();
    expect(screen.getByText("$1,500.00")).toBeTruthy();
    expect(screen.getByText("2 cargos")).toBeTruthy();
    expect(screen.getByText("18 compras de menos de $200.00")).toBeTruthy();
    expect(screen.getByText("1 confirmado · 1 por confirmar")).toBeTruthy();
    expect(screen.getByText("$640.00 en salidas, de cualquier mes")).toBeTruthy();
    expect(screen.getByRole("link", { name: "Identificar movimientos" })).toBeTruthy();

    const ant = cardNamed("Gasto hormiga");
    expect(
      ant.getByText("25 % más que el promedio de los tres meses anteriores ($1,000.00)."),
    ).toBeTruthy();
    expect(ant.getByText("Oxxo")).toBeTruthy();
    expect(ant.getByText("Starbucks")).toBeTruthy();
    expect(ant.getByText("Comida fuera")).toBeTruthy();

    const categories = cardNamed("Categorías arriba de lo normal");
    expect(
      categories.getByText("50 % arriba de su promedio de tres meses ($6,000.00)"),
    ).toBeTruthy();
    expect(categories.getByText("Pasó su tope de $1,000.00")).toBeTruthy();
    expect(categories.getByText("Pasó su tope")).toBeTruthy();

    const recurring = cardNamed("Recurrentes nuevos");
    expect(recurring.getByText("Disney Plus")).toBeTruthy();
    expect(recurring.getByText("Por confirmar")).toBeTruthy();
    expect(recurring.getByRole("link", { name: "Ver gastos fijos" })).toBeTruthy();
  });

  it("cambia de mes con las flechas", async () => {
    const current = monthOf(todayInZone(spaceOf().timezone));
    const api = fakeApi({ "GET /spaces/e-casa/leaks": { body: leaksOf() } });
    renderPage();
    await screen.findByText("1 ajuste al verificar saldos");
    expect(api.lastCall("GET /spaces/e-casa/leaks").query.get("month")).toBe(current);
    expect(screen.getByRole("button", { name: "Mes siguiente" }).hasAttribute("disabled")).toBe(
      true,
    );

    fireEvent.click(screen.getByRole("button", { name: "Mes anterior" }));
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/leaks").query.get("month")).toBe(
        shiftMonth(current, -1),
      ),
    );
  });

  it("dice cuando no hay fugas que mostrar", async () => {
    const empty = leaksOf();
    fakeApi({
      "GET /spaces/e-casa/leaks": {
        body: leaksOf({
          unrecorded_cents: 0,
          unrecorded_count: 0,
          ant: { ...empty.ant, count: 0, total_cents: 0, change_percent: null, merchants: [] },
          recurring: { ...empty.recurring, new: [] },
          categories: [],
          to_identify: { count: 0, out_cents: 0, in_cents: 0 },
          unconverted: 2,
        }),
      },
    });
    renderPage();

    expect(await screen.findByText("Sin ajustes al verificar saldos")).toBeTruthy();
    expect(screen.getByText("No hubo compras de menos de $200.00 en el mes.")).toBeTruthy();
    expect(
      screen.getByText("En los tres meses anteriores no hubo compras chicas para comparar."),
    ).toBeTruthy();
    expect(
      screen.getByText("Ninguna categoría va arriba de su promedio ni de su tope."),
    ).toBeTruthy();
    expect(
      screen.getByText("No empezó ningún cargo recurrente en los últimos tres meses."),
    ).toBeTruthy();
    expect(
      screen.getByText("2 movimientos en otra moneda no se sumaron: falta su tipo de cambio."),
    ).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Identificar movimientos" })).toBeNull();
  });
});

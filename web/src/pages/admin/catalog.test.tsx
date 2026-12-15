// Pruebas del catálogo de bancos y monedas del panel, con la API simulada y datos sintéticos.

import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { fakeApi } from "../../test/fakeApi";
import { SUPERADMIN_SESSION } from "../../test/fixtures";
import { bankOf, catalogOf, currencyOf } from "../../test/ledgerFixtures";
import { renderWithSession } from "../../test/render";
import { CatalogPage } from "./CatalogPage";

/** Catálogo del panel: también trae lo inactivo. */
function panelCatalog() {
  return catalogOf({
    banks: [
      bankOf(),
      bankOf({ id: "b-viejo", name: "Banco Viejo de Ejemplo", short_name: "Viejo", active: false }),
    ],
  });
}

/** Devuelve la fila de la tabla que contiene un texto. */
function rowOf(text: string): HTMLElement {
  const row = screen.getAllByText(text)[0]?.closest("tr");
  if (!row) {
    throw new Error(`no hay una fila con «${text}»`);
  }
  return row;
}

describe("catálogo del panel", () => {
  it("muestra bancos y monedas con su estado", async () => {
    fakeApi({ "GET /admin/catalog": { body: panelCatalog() } });
    renderWithSession(<CatalogPage />, SUPERADMIN_SESSION, "/admin/catalogo");

    expect(await screen.findByText("Banco Norte")).toBeTruthy();
    expect(within(rowOf("Banco Norte")).getByText("Activo")).toBeTruthy();
    expect(within(rowOf("Viejo")).getByText("Inactivo")).toBeTruthy();
    expect(within(rowOf("USD")).getByText("Dólar estadounidense")).toBeTruthy();
  });

  it("agrega un banco y, al editar, solo manda lo que cambió", async () => {
    const api = fakeApi({
      "GET /admin/catalog": { body: panelCatalog() },
      "POST /admin/catalog/banks": {
        status: 201,
        body: bankOf({ id: "b-sur", name: "Banco del Sur de Ejemplo", short_name: "Banco Sur" }),
      },
      "PATCH /admin/catalog/banks/b-viejo": {
        body: bankOf({ id: "b-viejo", short_name: "Viejo", active: true }),
      },
    });
    renderWithSession(<CatalogPage />, SUPERADMIN_SESSION, "/admin/catalogo");
    fireEvent.click(await screen.findByRole("button", { name: "Agregar banco" }));

    let dialog = within(screen.getByRole("dialog", { name: "Agregar banco" }));
    fireEvent.change(dialog.getByLabelText("Nombre"), {
      target: { value: "Banco del Sur de Ejemplo" },
    });
    fireEvent.change(dialog.getByLabelText("Nombre corto"), { target: { value: "Banco Sur" } });
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));

    expect(await screen.findByText("Banco Sur quedó guardado en el catálogo.")).toBeTruthy();
    expect(api.lastCall("POST /admin/catalog/banks").body).toEqual({
      name: "Banco del Sur de Ejemplo",
      short_name: "Banco Sur",
      active: true,
    });

    fireEvent.click(within(rowOf("Viejo")).getByRole("button", { name: "Editar" }));
    dialog = within(screen.getByRole("dialog", { name: "Editar banco" }));
    fireEvent.click(dialog.getByLabelText("Se ofrece al dar de alta cuentas"));
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));

    expect(await screen.findByText("Viejo quedó guardado en el catálogo.")).toBeTruthy();
    expect(api.lastCall("PATCH /admin/catalog/banks/b-viejo").body).toEqual({ active: true });
  });

  it("agrega una moneda con su código", async () => {
    const api = fakeApi({
      "GET /admin/catalog": { body: panelCatalog() },
      "POST /admin/catalog/currencies": {
        status: 201,
        body: currencyOf({ code: "EUR", name: "Euro", symbol: "€" }),
      },
    });
    renderWithSession(<CatalogPage />, SUPERADMIN_SESSION, "/admin/catalogo");
    fireEvent.click(await screen.findByRole("button", { name: "Agregar moneda" }));

    const dialog = within(screen.getByRole("dialog", { name: "Agregar moneda" }));
    fireEvent.change(dialog.getByLabelText("Código"), { target: { value: "eur" } });
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: "Euro" } });
    fireEvent.change(dialog.getByLabelText("Símbolo"), { target: { value: "€" } });
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));

    expect(await screen.findByText("EUR quedó guardada en el catálogo.")).toBeTruthy();
    expect(api.lastCall("POST /admin/catalog/currencies").body).toMatchObject({
      code: "EUR",
      name: "Euro",
      symbol: "€",
    });
  });
});

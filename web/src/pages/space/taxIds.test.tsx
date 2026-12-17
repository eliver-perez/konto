// Pruebas de la pestaña «RFC» de la configuración del espacio: la lista, el alta (con el aviso de
// cuántos CFDI quedaron clasificados y el error del servidor en su campo) y la baja confirmada. API
// simulada y RFC inventados.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import { apiError, fakeApi } from "../../test/fakeApi";
import { sessionOf, spaceOf } from "../../test/fixtures";
import { renderWithSession } from "../../test/render";
import { TaxIdsPage } from "./TaxIdsPage";

/** Un RFC del espacio. */
const ROSA = {
  id: "r-rosa",
  rfc: "ROPR800101ZZ9",
  name: "Rosa Prueba",
  created_at: "2026-12-14T18:00:00Z",
};

/** Dibuja la pestaña de RFC del espacio «Casa» para su Titular. */
function renderTaxIds() {
  return renderWithSession(
    <Routes>
      <Route
        path="/espacio/rfc"
        element={<TaxIdsPage />}
      />
    </Routes>,
    sessionOf(),
    "/espacio/rfc",
    { current: spaceOf() },
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("RFC del espacio", () => {
  it("agrega un RFC en mayúsculas y avisa cuántos CFDI clasificó", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/tax-ids": { body: { items: [] } },
      "POST /spaces/e-casa/tax-ids": (call) =>
        (call.body as { rfc: string }).rfc === "XAXX010101000"
          ? apiError(400, "validation_failed", "Revisa los datos marcados.", {
              fields: { rfc: "Ese es un RFC genérico del SAT: escribe el RFC del espacio." },
            })
          : { status: 201, body: { ...ROSA, classified: 2 } },
    });
    renderTaxIds();

    expect(await screen.findByText("Todavía no hay RFC en este espacio.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Agregar RFC" }));
    const dialog = within(await screen.findByRole("dialog", { name: "Agregar RFC" }));
    fireEvent.change(dialog.getByLabelText("RFC"), { target: { value: "xaxx010101000" } });
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));
    expect(await dialog.findByText(/RFC genérico del SAT/)).toBeTruthy();

    fireEvent.change(dialog.getByLabelText("RFC"), { target: { value: "ropr800101zz9" } });
    fireEvent.change(dialog.getByLabelText("Nombre (opcional)"), {
      target: { value: "Rosa Prueba" },
    });
    api.on("GET /spaces/e-casa/tax-ids", { body: { items: [ROSA] } });
    fireEvent.click(dialog.getByRole("button", { name: "Agregar" }));

    expect(
      await screen.findByText(
        "El RFC ROPR800101ZZ9 quedó agregado y clasificó 2 CFDI que no tenían sentido.",
      ),
    ).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/tax-ids").body).toEqual({
      rfc: "ROPR800101ZZ9",
      name: "Rosa Prueba",
    });
    expect(await screen.findByText("Rosa Prueba")).toBeTruthy();
  });

  it("quita un RFC después de confirmar", async () => {
    const api = fakeApi({
      "GET /spaces/e-casa/tax-ids": { body: { items: [ROSA] } },
      "DELETE /spaces/e-casa/tax-ids/r-rosa": { status: 204 },
    });
    renderTaxIds();

    fireEvent.click(await screen.findByRole("button", { name: "Quitar" }));
    const dialog = within(
      await screen.findByRole("dialog", { name: "¿Quitar el RFC ROPR800101ZZ9?" }),
    );
    api.on("GET /spaces/e-casa/tax-ids", { body: { items: [] } });
    fireEvent.click(dialog.getByRole("button", { name: "Quitar" }));

    expect(await screen.findByText("El RFC ROPR800101ZZ9 quedó quitado.")).toBeTruthy();
    await waitFor(() =>
      expect(api.callsTo("DELETE /spaces/e-casa/tax-ids/r-rosa")).toHaveLength(1),
    );
    expect(await screen.findByText("Todavía no hay RFC en este espacio.")).toBeTruthy();
  });
});

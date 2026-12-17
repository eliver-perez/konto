// Pruebas de la importación de estados de cuenta: la lista con la subida del PDF y la vista
// previa con totales, avisos, conciliación, correcciones por línea y por lote, confirmación y
// descarte. API simulada y datos sintéticos.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { ImportLine, StatementImport } from "../../lib/importTypes";
import { fakeApi } from "../../test/fakeApi";
import { personOf, sessionOf, spaceOf } from "../../test/fixtures";
import { accountOf, cardOf, catalogOf, categoriesOf } from "../../test/ledgerFixtures";
import { currentLocation, renderWithSession } from "../../test/render";
import { ImportPreviewPage } from "./ImportPreviewPage";
import { ImportsPage } from "./ImportsPage";

/** Arma una importación en revisión de la tarjeta «Oro», leída con el perfil genérico. */
function importOf(changes: Partial<StatementImport> = {}): StatementImport {
  return {
    id: "i-nov",
    account_id: "a-oro",
    account_name: "Oro",
    account_kind: "credit_card",
    profile_id: "f-generico",
    profile_name: "Genérico",
    profile_version: 1,
    generic: true,
    file_name: "Estado Noviembre.pdf",
    status: "review",
    extraction_method: "text",
    page_count: 2,
    summary: {
      period_start: "2026-10-06",
      statement_date: "2026-11-05",
      due_date: "2026-11-25",
      statement_balance_cents: 125_000,
      minimum_payment_cents: 20_000,
      no_interest_payment_cents: 125_000,
      total_charges_cents: 135_000,
      total_credits_cents: 50_000,
    },
    warnings: [{ code: "generic", message: "Lectura genérica: revisa todos los movimientos." }],
    totals: { charges_cents: 135_000, credits_cents: 50_000, checked: true, balanced: true },
    card_period_id: null,
    error: "",
    line_count: 3,
    queued_at: "2026-12-14T18:00:00Z",
    finished_at: "2026-12-14T18:00:05Z",
    confirmed_at: null,
    created_by: "u-ana",
    created_at: "2026-12-14T18:00:00Z",
    ...changes,
  };
}

/** Arma una línea por importar, sin categoría ni parecido. */
function lineOf(changes: Partial<ImportLine> = {}): ImportLine {
  return {
    id: "l-cafe",
    line_no: 1,
    page: 1,
    text_line: 20,
    date: "2026-10-10",
    description: "CAFETERIA LA TAZA",
    amount_cents: 35_000,
    direction: "out",
    kind: "movement",
    original_currency: null,
    original_amount_cents: null,
    plastic_last4: "4821",
    installment_number: null,
    installment_months: null,
    confidence: 1,
    category_id: null,
    category_name: null,
    person_id: "p-ana",
    person_name: "Ana Ejemplo",
    decision: "import",
    match: null,
    transaction_id: null,
    ...changes,
  };
}

/** Las tres líneas de la vista previa: una por importar, una unida a su captura y el pago. */
function linesOf(): ImportLine[] {
  return [
    lineOf(),
    lineOf({
      id: "l-gas",
      line_no: 2,
      date: "2026-10-12",
      description: "GASOLINERA RUTA NORTE",
      amount_cents: 100_000,
      confidence: 0.6,
      category_id: "c-transporte",
      category_name: "Transporte",
      decision: "merge",
      match: {
        transaction_id: "t-gas",
        reason: "captured",
        date: "2026-10-13",
        description: "Gasolina",
        amount_cents: 100_000,
        type: "expense",
        category_name: "Transporte",
      },
    }),
    lineOf({
      id: "l-pago",
      line_no: 3,
      date: "2026-10-09",
      description: "SU PAGO GRACIAS",
      amount_cents: 50_000,
      direction: "in",
      kind: "payment",
      person_id: null,
      person_name: null,
    }),
  ];
}

/** Respuestas de las listas del espacio y de la importación. */
function importRoutes(item: StatementImport = importOf()) {
  return {
    "GET /spaces/e-casa/accounts": { body: { items: [accountOf(), cardOf()] } },
    "GET /spaces/e-casa/categories": { body: { items: categoriesOf() } },
    "GET /spaces/e-casa/people": {
      body: {
        items: [
          personOf({ id: "p-ana", name: "Ana Ejemplo", user_id: "u-ana" }),
          personOf({ id: "p-beto", name: "Beto Ejemplo", user_id: "" }),
        ],
        colors: ["blue"],
      },
    },
    "GET /spaces/e-casa/income-sources": { body: { items: [] } },
    "GET /catalog": { body: catalogOf() },
    "GET /spaces/e-casa/imports": { body: { items: [item] } },
    "GET /spaces/e-casa/imports/i-nov": { body: item },
    "GET /spaces/e-casa/imports/i-nov/lines": { body: { items: linesOf() } },
    "GET /spaces/e-casa/import-profiles": {
      body: {
        items: [
          {
            id: "f-generico",
            name: "Genérico",
            bank_id: null,
            bank_name: "",
            kind: null,
            generic: true,
            version: 1,
          },
        ],
      },
    },
  };
}

/** Dibuja las pantallas de importaciones en el espacio «Casa» con el rol dado. */
function renderImports(path: string, role: "owner" | "editor" | "viewer" = "owner") {
  return renderWithSession(
    <Routes>
      <Route
        path="/importaciones"
        element={<ImportsPage />}
      />
      <Route
        path="/importaciones/:id"
        element={<ImportPreviewPage />}
      />
    </Routes>,
    sessionOf(),
    path,
    { current: spaceOf({ role }) },
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("lista de importaciones", () => {
  it("abre la subida con la tarjeta elegida y manda el PDF", async () => {
    const api = fakeApi({
      ...importRoutes(),
      "POST /spaces/e-casa/imports": {
        status: 201,
        body: importOf({ id: "i-nueva", status: "queued", line_count: 0 }),
      },
      "GET /spaces/e-casa/imports/i-nueva": {
        body: importOf({ id: "i-nueva", status: "queued", line_count: 0 }),
      },
    });
    const { container } = renderImports("/importaciones?cuenta=a-oro");

    expect(await screen.findByRole("link", { name: "Estado Noviembre.pdf" })).toBeTruthy();
    const dialog = within(await screen.findByRole("dialog", { name: "Subir estado de cuenta" }));
    expect((dialog.getByLabelText("Cuenta") as HTMLSelectElement).value).toBe("a-oro");
    fireEvent.click(dialog.getByRole("button", { name: "Subir" }));
    expect(await dialog.findByText("Elige el PDF del estado de cuenta.")).toBeTruthy();

    const pdf = new File(["%PDF-1.4 sintético"], "estado.pdf", { type: "application/pdf" });
    fireEvent.change(dialog.getByLabelText("Archivo PDF"), { target: { files: [pdf] } });
    fireEvent.click(dialog.getByRole("button", { name: "Subir" }));

    await waitFor(() => expect(currentLocation(container)).toBe("/importaciones/i-nueva"));
    const sent = api.lastCall("POST /spaces/e-casa/imports").body as FormData;
    expect(sent.get("account_id")).toBe("a-oro");
    expect((sent.get("file") as File).name).toBe("estado.pdf");
    expect(sent.get("profile_id")).toBeNull();
    expect(await screen.findByText(/Konto está leyendo el estado de cuenta/)).toBeTruthy();
  });

  it("quien solo consulta no sube estados de cuenta", async () => {
    fakeApi(importRoutes());
    renderImports("/importaciones", "viewer");

    expect(await screen.findByRole("link", { name: "Estado Noviembre.pdf" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Subir estado de cuenta" })).toBeNull();
  });
});

describe("vista previa", () => {
  it("muestra la lectura, la conciliación y confirma", async () => {
    const api = fakeApi({
      ...importRoutes(),
      "POST /spaces/e-casa/imports/i-nov/confirm": {
        body: importOf({ status: "confirmed", card_period_id: "pe-nov" }),
      },
    });
    renderImports("/importaciones/i-nov");

    expect(
      await screen.findByText("Los movimientos cuadran con los totales del estado de cuenta."),
    ).toBeTruthy();
    expect(screen.getByText("Lectura genérica: revisa todos los movimientos.")).toBeTruthy();
    const list = within(await screen.findByRole("region", { name: "Líneas del estado de cuenta" }));
    expect(list.getByText("CAFETERIA LA TAZA")).toBeTruthy();
    expect(list.getByText(/Gasolina · \$1,000.00 · Transporte \(Capturado a mano\)/)).toBeTruthy();
    expect(list.getByText("Revisar: lectura dudosa")).toBeTruthy();
    expect(list.getByText("Pago a la tarjeta")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Confirmar importación" }));
    const dialog = within(
      await screen.findByRole("dialog", { name: "¿Confirmar la importación?" }),
    );
    expect(
      dialog.getByText(
        /Se crean 2 movimientos con origen «Estado de cuenta»; 1 quedan por identificar/,
      ),
    ).toBeTruthy();
    expect(dialog.getByText("Se unen 1 líneas a movimientos que ya estaban.")).toBeTruthy();
    fireEvent.click(dialog.getByRole("button", { name: "Confirmar importación" }));

    expect(
      await screen.findByText("Importación confirmada: los movimientos ya están en la cuenta."),
    ).toBeTruthy();
    expect(api.callsTo("POST /spaces/e-casa/imports/i-nov/confirm")).toHaveLength(1);
    expect(screen.queryByRole("button", { name: "Confirmar importación" })).toBeNull();
  });

  it("corrige una línea y aplica acciones por lote", async () => {
    const api = fakeApi({
      ...importRoutes(),
      "PUT /spaces/e-casa/imports/i-nov/lines/l-cafe": {
        body: lineOf({ category_id: "c-restaurantes", category_name: "Restaurantes" }),
      },
      "POST /spaces/e-casa/imports/i-nov/lines/batch": { body: { updated: 2, skipped: 0 } },
    });
    renderImports("/importaciones/i-nov");

    const list = within(await screen.findByRole("region", { name: "Líneas del estado de cuenta" }));
    const [first] = list.getAllByRole("button", { name: "Corregir" });
    fireEvent.click(first as HTMLElement);
    const dialog = within(await screen.findByRole("dialog", { name: "Línea 1" }));
    fireEvent.change(dialog.getByLabelText("Categoría"), { target: { value: "c-restaurantes" } });
    fireEvent.click(dialog.getByRole("button", { name: "Guardar" }));

    expect(await list.findByText("Restaurantes")).toBeTruthy();
    expect(api.lastCall("PUT /spaces/e-casa/imports/i-nov/lines/l-cafe").body).toEqual({
      date: "2026-10-10",
      description: "CAFETERIA LA TAZA",
      amount_cents: 35_000,
      direction: "out",
      kind: "movement",
      category_id: "c-restaurantes",
      person_id: "p-ana",
      decision: "import",
    });

    fireEvent.click(list.getByLabelText("Elegir la línea 1"));
    fireEvent.click(list.getByLabelText("Elegir la línea 3"));
    const heading = await screen.findByRole("heading", { name: "2 líneas elegidas" });
    const batch = within(heading.closest("section") as HTMLElement);
    fireEvent.change(batch.getByLabelText("Persona"), { target: { value: "p-beto" } });
    fireEvent.click(batch.getByRole("button", { name: "Aplicar a las elegidas" }));

    expect(await screen.findByText("Se cambiaron 2 líneas.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/imports/i-nov/lines/batch").body).toEqual({
      line_ids: ["l-cafe", "l-pago"],
      person_id: "p-beto",
    });
  });

  it("quien solo consulta ve la vista previa sin acciones", async () => {
    fakeApi(importRoutes());
    renderImports("/importaciones/i-nov", "viewer");

    expect(await screen.findByText("CAFETERIA LA TAZA")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Confirmar importación" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Corregir" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Descartar" })).toBeNull();
  });

  it("una importación fallida muestra el motivo y se descarta", async () => {
    const failed = importOf({
      status: "failed",
      error: "El PDF está protegido con contraseña: quítasela y vuelve a subirlo.",
      line_count: 0,
    });
    const api = fakeApi({
      ...importRoutes(failed),
      "GET /spaces/e-casa/imports/i-nov/lines": { body: { items: [] } },
      "POST /spaces/e-casa/imports/i-nov/discard": { body: { ...failed, status: "discarded" } },
    });
    const { container } = renderImports("/importaciones/i-nov");

    expect(await screen.findByText(/protegido con contraseña/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Descartar" }));
    const dialog = within(
      await screen.findByRole("dialog", { name: "¿Descartar la importación?" }),
    );
    fireEvent.click(dialog.getByRole("button", { name: "Descartar" }));

    await waitFor(() => expect(currentLocation(container)).toMatch(/^\/importaciones\?aviso=/));
    expect(api.callsTo("POST /spaces/e-casa/imports/i-nov/discard")).toHaveLength(1);
    expect(await screen.findByText("La importación quedó descartada.")).toBeTruthy();
  });
});

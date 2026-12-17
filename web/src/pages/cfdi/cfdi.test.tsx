// Pruebas de la sección de CFDI: la lista con filtros y totales del mes, la subida con resultado por
// archivo, el detalle con la pregunta de sentido, la liga con un movimiento, el alta del movimiento,
// las facturas PPD y sus complementos, y el enlace desde el detalle del movimiento. API simulada y
// datos sintéticos (RFC y UUID inventados).

import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import type {
  CfdiDetail,
  CfdiDocument,
  CfdiMonthTotals,
  CfdiTransaction,
} from "../../lib/cfdiTypes";
import { apiError, fakeApi } from "../../test/fakeApi";
import { personOf, sessionOf, spaceOf } from "../../test/fixtures";
import { accountOf, catalogOf, categoriesOf, transactionOf } from "../../test/ledgerFixtures";
import { simulateNarrowScreen } from "../../test/narrowScreen";
import { currentLocation, renderWithSession } from "../../test/render";
import { MovementDetails } from "../movements/MovementDetails";
import { CfdiDetailPage } from "./CfdiDetailPage";
import { CfdiPage } from "./CfdiPage";

/** Arma una factura emitida PUE de noviembre, pendiente. */
function documentOf(changes: Partial<CfdiDocument> = {}): CfdiDocument {
  return {
    id: "d-pue",
    uuid: "CFD10000-7000-4000-8000-000000000001",
    version: "4.0",
    kind: "I",
    series: "A",
    folio: "101",
    issuer_rfc: "ROPR800101ZZ9",
    issuer_name: "ROSA PRUEBA",
    receiver_rfc: "CLI900101ZZ8",
    receiver_name: "CLIENTE INVENTADO",
    issue_date: "2026-11-05",
    currency: "MXN",
    exchange_rate: "1.000000",
    subtotal_cents: 1_000_000,
    discount_cents: 0,
    taxes_cents: 160_000,
    withheld_cents: 0,
    total_cents: 1_160_000,
    total_base_cents: 1_160_000,
    payment_method: "PUE",
    payment_form: "03",
    payment_date: null,
    payment_currency: null,
    payment_amount_cents: null,
    file_name: "emitida-pue.xml",
    direction: "issued",
    status: "pending",
    paid_cents: 0,
    settled: false,
    transaction: null,
    proposal: null,
    created_at: "2026-12-14T18:00:00Z",
    ...changes,
  };
}

/** El depósito de la factura emitida, dos días después y con el mismo importe. */
const DEPOSIT: CfdiTransaction = {
  id: "t-deposito",
  date: "2026-11-07",
  description: "DEPOSITO CLIENTE",
  direction: "in",
  type: "income",
  amount_cents: 1_160_000,
  account_name: "Nómina",
  account_currency: "MXN",
  days_apart: 2,
};

/** Arma el detalle de un CFDI con un depósito que coincide. */
function detailOf(changes: Partial<CfdiDetail> = {}): CfdiDetail {
  return {
    ...documentOf(),
    payments: [],
    candidates: [DEPOSIT],
    expected_type: "income",
    ...changes,
  };
}

/** Totales de noviembre como los calcula el servidor con los XML de muestra. */
function totalsOf(): CfdiMonthTotals {
  const empty = {
    count: 0,
    pending: 0,
    subtotal_cents: 0,
    discount_cents: 0,
    taxes_cents: 0,
    withheld_cents: 0,
    total_cents: 0,
  };
  return {
    month: "2026-11",
    issued: {
      ...empty,
      count: 2,
      pending: 2,
      subtotal_cents: 3_000_000,
      taxes_cents: 480_000,
      withheld_cents: 413_333,
      total_cents: 3_066_667,
    },
    received: { ...empty, count: 3, pending: 3, taxes_cents: 43_600, total_cents: 316_100 },
    unknown: 1,
  };
}

/** Respuestas de la lista y de las opciones del espacio. */
function cfdiRoutes() {
  return {
    "GET /spaces/e-casa/cfdi": {
      body: {
        items: [
          documentOf({
            proposal: DEPOSIT,
          }),
          documentOf({
            id: "d-recibida",
            uuid: "CFD10000-7000-4000-8000-000000000004",
            series: "F",
            folio: "5521",
            issuer_rfc: "PAN850101ZZ7",
            issuer_name: "PAPELERIA INVENTADA",
            receiver_rfc: "ROPR800101ZZ9",
            receiver_name: "ROSA PRUEBA",
            issue_date: "2026-11-08",
            total_cents: 145_000,
            direction: "received",
            status: "linked",
          }),
          documentOf({
            id: "d-ajena",
            series: "X",
            folio: "1",
            issuer_rfc: "XYZ010101ZZ5",
            issuer_name: "",
            direction: null,
          }),
        ],
        next_cursor: "",
        totals: totalsOf(),
      },
    },
    "GET /spaces/e-casa/accounts": { body: { items: [accountOf()] } },
    "GET /spaces/e-casa/categories": { body: { items: categoriesOf() } },
    "GET /spaces/e-casa/people": {
      body: { items: [personOf({ id: "p-ana", name: "Ana Ejemplo" })], colors: ["blue"] },
    },
    "GET /spaces/e-casa/income-sources": { body: { items: [] } },
    "GET /catalog": { body: catalogOf() },
  };
}

/** Dibuja la sección de CFDI en el espacio «Casa» con el rol dado. */
function renderCfdi(path: string, role: "owner" | "editor" | "viewer" = "owner") {
  return renderWithSession(
    <Routes>
      <Route
        path="/cfdi"
        element={<CfdiPage />}
      />
      <Route
        path="/cfdi/:id"
        element={<CfdiDetailPage />}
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

describe("lista de CFDI", () => {
  it("muestra los CFDI del mes con sus totales y filtra por sentido en la dirección", async () => {
    const api = fakeApi(cfdiRoutes());
    const { container } = renderCfdi("/cfdi?mes=2026-11");

    expect(await screen.findByRole("link", { name: "Factura A-101" })).toBeTruthy();
    expect(api.lastCall("GET /spaces/e-casa/cfdi").query.get("month")).toBe("2026-11");
    const heading = await screen.findByRole("heading", { name: /^Totales de/ });
    const totals = within(heading.closest("section") as HTMLElement);
    expect(totals.getByText("$30,666.67")).toBeTruthy();
    expect(totals.getByText("$3,161.00")).toBeTruthy();
    expect(totals.getByText(/no tiene sentido/)).toBeTruthy();
    expect(screen.getByText("Hay un movimiento que coincide")).toBeTruthy();
    expect(screen.getAllByText("Sin sentido").length).toBeGreaterThan(0);
    // La otra parte de una emitida es el receptor; de una recibida, el emisor.
    expect(screen.getByText("CLIENTE INVENTADO")).toBeTruthy();
    expect(screen.getByText("PAPELERIA INVENTADA")).toBeTruthy();

    fireEvent.change(screen.getByLabelText("Sentido"), { target: { value: "issued" } });
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/cfdi").query.get("direction")).toBe("issued"),
    );
    expect(currentLocation(container)).toBe("/cfdi?mes=2026-11&sentido=emitido");

    fireEvent.click(screen.getByRole("button", { name: "Ver todos los meses" }));
    await waitFor(() =>
      expect(api.lastCall("GET /spaces/e-casa/cfdi").query.has("month")).toBe(false),
    );
    expect(screen.queryByRole("heading", { name: /^Totales de/ })).toBeNull();
  });

  it("quien solo consulta no ve la subida", async () => {
    fakeApi(cfdiRoutes());
    renderCfdi("/cfdi?mes=2026-11", "viewer");

    await screen.findByRole("link", { name: "Factura A-101" });
    expect(screen.queryByRole("button", { name: "Subir CFDI" })).toBeNull();
  });

  it("en el celular son tarjetas que abren el detalle", async () => {
    simulateNarrowScreen();
    fakeApi(cfdiRoutes());
    renderCfdi("/cfdi?mes=2026-11");

    expect(await screen.findByText("CLIENTE INVENTADO")).toBeTruthy();
    expect(screen.queryByRole("table")).toBeNull();
    const card = screen.getByRole("link", { name: /CLIENTE INVENTADO/ });
    expect(card.getAttribute("href")).toBe("/cfdi/d-pue");
  });

  it("sube varios archivos y muestra el resultado de cada uno", async () => {
    const api = fakeApi({
      ...cfdiRoutes(),
      "POST /spaces/e-casa/cfdi": {
        body: {
          results: [
            {
              file_name: "lote.zip/noviembre/emitida-pue.xml",
              status: "new",
              message: "",
              document: documentOf(),
            },
            {
              file_name: "lote.zip/copias/emitida-pue.xml",
              status: "duplicate",
              message: "",
              document: documentOf(),
            },
            {
              file_name: "lote.zip/noviembre/ajena.xml",
              status: "new",
              message: "",
              document: documentOf({ id: "d-ajena", series: "X", folio: "1", direction: null }),
            },
            { file_name: "lote.zip/factura.pdf", status: "skipped", message: "", document: null },
            {
              file_name: "no-es-cfdi.xml",
              status: "error",
              message: "El XML no es un CFDI: falta el comprobante.",
              document: null,
            },
          ],
          new: 2,
          duplicates: 1,
          errors: 1,
          skipped: 1,
          unknown: 1,
        },
      },
    });
    renderCfdi("/cfdi?mes=2026-11");

    fireEvent.click(await screen.findByRole("button", { name: "Subir CFDI" }));
    const dialog = within(await screen.findByRole("dialog", { name: "Subir CFDI" }));
    fireEvent.click(dialog.getByRole("button", { name: "Subir" }));
    expect(await dialog.findByText("Elige uno o varios XML, o un ZIP.")).toBeTruthy();

    const zip = new File(["PK"], "lote.zip", { type: "application/zip" });
    const xml = new File(["<x/>"], "no-es-cfdi.xml", { type: "application/xml" });
    fireEvent.change(dialog.getByLabelText("XML o ZIP"), { target: { files: [zip, xml] } });
    fireEvent.click(dialog.getByRole("button", { name: "Subir" }));

    const results = within(await screen.findByRole("dialog", { name: "Resultado de la subida" }));
    expect(results.getByText("2 nuevos · 1 repetido · 1 con error · 1 omitido")).toBeTruthy();
    expect(results.getByText("Repetido")).toBeTruthy();
    expect(results.getByText("El XML no es un CFDI: falta el comprobante.")).toBeTruthy();
    expect(results.getByText(/no coincide con los RFC del espacio/)).toBeTruthy();
    const form = api.lastCall("POST /spaces/e-casa/cfdi").body as FormData;
    expect(form.getAll("files").map((file) => (file as File).name)).toEqual([
      "lote.zip",
      "no-es-cfdi.xml",
    ]);

    const before = api.callsTo("GET /spaces/e-casa/cfdi").length;
    fireEvent.click(results.getByRole("button", { name: "Listo" }));
    await waitFor(() =>
      expect(api.callsTo("GET /spaces/e-casa/cfdi").length).toBeGreaterThan(before),
    );
    expect(await screen.findByText(/Algunos CFDI no tienen sentido/)).toBeTruthy();
  });
});

describe("detalle de un CFDI", () => {
  it("liga la factura con el depósito propuesto", async () => {
    const api = fakeApi({
      ...cfdiRoutes(),
      "GET /spaces/e-casa/cfdi/d-pue": { body: detailOf() },
      "POST /spaces/e-casa/cfdi/d-pue/link": {
        body: detailOf({
          status: "linked",
          transaction: DEPOSIT,
          candidates: [],
        }),
      },
    });
    renderCfdi("/cfdi/d-pue", "editor");

    expect(await screen.findByRole("heading", { name: "Factura A-101" })).toBeTruthy();
    expect(screen.getByText("CFD10000-7000-4000-8000-000000000001")).toBeTruthy();
    expect(screen.getByRole("link", { name: "Descargar XML" }).getAttribute("href")).toBe(
      "/api/v1/spaces/e-casa/cfdi/d-pue/xml",
    );
    expect(screen.getByText(/2 días de diferencia/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Ligar" }));

    expect(await screen.findByText("El CFDI quedó ligado al movimiento.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/cfdi/d-pue/link").body).toEqual({
      transaction_id: "t-deposito",
    });
    expect(screen.getByRole("heading", { name: "Movimiento ligado" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "DEPOSITO CLIENTE" }).getAttribute("href")).toBe(
      "/movimientos/t-deposito",
    );
  });

  it("pregunta el sentido de un CFDI que no coincide con los RFC del espacio", async () => {
    const api = fakeApi({
      ...cfdiRoutes(),
      "GET /spaces/e-casa/cfdi/d-ajena": {
        body: detailOf({ id: "d-ajena", direction: null, expected_type: "", candidates: [] }),
      },
      "PUT /spaces/e-casa/cfdi/d-ajena/direction": {
        body: detailOf({ id: "d-ajena", direction: "received", expected_type: "expense" }),
      },
    });
    renderCfdi("/cfdi/d-ajena", "editor");

    expect(
      await screen.findByRole("heading", { name: "¿Lo emitiste o lo recibiste?" }),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Crear/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Lo recibí" }));

    expect(await screen.findByText("Quedó como recibido.")).toBeTruthy();
    expect(api.lastCall("PUT /spaces/e-casa/cfdi/d-ajena/direction").body).toEqual({
      direction: "received",
    });
    expect(screen.queryByRole("heading", { name: "¿Lo emitiste o lo recibiste?" })).toBeNull();
    expect(screen.getByRole("button", { name: "Crear un gasto" })).toBeTruthy();
  });

  it("crea el ingreso de la factura en la cuenta elegida, de negocio por omisión", async () => {
    const api = fakeApi({
      ...cfdiRoutes(),
      "GET /spaces/e-casa/cfdi/d-pue": { body: detailOf({ candidates: [] }) },
      "POST /spaces/e-casa/cfdi/d-pue/transaction": (call) =>
        (call.body as { account_id: string }).account_id === ""
          ? apiError(400, "validation_failed", "Revisa los datos marcados.", {
              fields: { account_id: "Elige la cuenta." },
            })
          : {
              status: 201,
              body: detailOf({
                status: "linked",
                candidates: [],
                transaction: { ...DEPOSIT, id: "t-nuevo" },
              }),
            },
    });
    renderCfdi("/cfdi/d-pue");

    expect(await screen.findByText(/No hay movimientos con el mismo importe/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Crear un ingreso" }));
    const dialog = within(await screen.findByRole("dialog", { name: "Crear un ingreso" }));
    expect((dialog.getByLabelText("Fecha") as HTMLInputElement).value).toBe("2026-11-05");
    fireEvent.click(dialog.getByRole("button", { name: "Crear y ligar" }));
    expect(await dialog.findByText("Elige la cuenta del movimiento.")).toBeTruthy();

    fireEvent.change(dialog.getByLabelText("Cuenta"), { target: { value: "a-nomina" } });
    fireEvent.click(dialog.getByRole("button", { name: "Crear y ligar" }));
    expect(await screen.findByText("El movimiento quedó creado y ligado al CFDI.")).toBeTruthy();
    expect(api.lastCall("POST /spaces/e-casa/cfdi/d-pue/transaction").body).toEqual({
      account_id: "a-nomina",
      date: "2026-11-05",
      description: "",
      category_id: "",
      person_id: "",
      is_business: true,
    });
  });

  it("una PPD saldada muestra sus pagos y el complemento enlaza su factura", async () => {
    fakeApi({
      ...cfdiRoutes(),
      "GET /spaces/e-casa/cfdi/d-ppd": {
        body: detailOf({
          id: "d-ppd",
          folio: "102",
          payment_method: "PPD",
          status: "linked",
          settled: true,
          paid_cents: 1_906_667,
          total_cents: 1_906_667,
          candidates: [],
          payments: [
            {
              payment_document_id: "d-pago",
              payment_uuid: "CFD10000-7000-4000-8000-000000000003",
              payment_status: "pending",
              payment_date: "2026-12-02",
              related_uuid: "CFD10000-7000-4000-8000-000000000002",
              related_document_id: "d-ppd",
              related_label: "A-102",
              currency: "MXN",
              installment: 1,
              previous_balance_cents: 1_906_667,
              paid_cents: 1_906_667,
              balance_cents: 0,
            },
          ],
        }),
      },
    });
    renderCfdi("/cfdi/d-ppd");

    expect(await screen.findByText(/Factura saldada por sus complementos/)).toBeTruthy();
    expect(screen.getByText(/· saldada/)).toBeTruthy();
    expect(screen.getByRole("link", { name: "Pago del 02 dic 2026" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Crear/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Ignorar" })).toBeNull();
  });

  it("una PPD con su complemento ignorado vuelve a pendiente y lo marca", async () => {
    fakeApi({
      ...cfdiRoutes(),
      "GET /spaces/e-casa/cfdi/d-ppd": {
        body: detailOf({
          id: "d-ppd",
          folio: "102",
          payment_method: "PPD",
          status: "pending",
          settled: false,
          paid_cents: 0,
          total_cents: 1_906_667,
          candidates: [],
          payments: [
            {
              payment_document_id: "d-pago",
              payment_uuid: "CFD10000-7000-4000-8000-000000000003",
              payment_status: "ignored",
              payment_date: "2026-12-02",
              related_uuid: "CFD10000-7000-4000-8000-000000000002",
              related_document_id: "d-ppd",
              related_label: "A-102",
              currency: "MXN",
              installment: 1,
              previous_balance_cents: 1_906_667,
              paid_cents: 1_906_667,
              balance_cents: 0,
            },
          ],
        }),
      },
    });
    renderCfdi("/cfdi/d-ppd");

    expect(await screen.findByText(/Complemento ignorado: no cuenta/)).toBeTruthy();
    expect(screen.getByText(/queda pendiente hasta que lleguen sus complementos/)).toBeTruthy();
  });

  it("quien solo consulta ve la liga sin botones", async () => {
    fakeApi({
      ...cfdiRoutes(),
      "GET /spaces/e-casa/cfdi/d-pue": { body: detailOf() },
    });
    renderCfdi("/cfdi/d-pue", "viewer");

    expect(await screen.findByText("DEPOSITO CLIENTE")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Ligar" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Ignorar" })).toBeNull();
  });
});

describe("detalle del movimiento", () => {
  it("enlaza el CFDI ligado", () => {
    render(
      <MemoryRouter>
        <MovementDetails
          transaction={transactionOf()}
          account={undefined}
          baseCurrency="MXN"
          timeZone="America/Monterrey"
          cfdi={{
            id: "d-pue",
            uuid: "CFD10000-7000-4000-8000-000000000001",
            kind: "I",
            direction: "issued",
            counterpart: "CLIENTE INVENTADO",
            label: "A-101",
          }}
        />
      </MemoryRouter>,
    );
    expect(screen.getByRole("link", { name: "Factura A-101" }).getAttribute("href")).toBe(
      "/cfdi/d-pue",
    );
    expect(screen.getByText(/CLIENTE INVENTADO/)).toBeTruthy();
  });
});

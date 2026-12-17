// Pruebas de los perfiles de lectura del panel: la lista con alta e importación, y el detalle con
// el probador (texto numerado, copiar, resultado en vivo), el borrador, la publicación, las
// versiones y la exportación. API simulada y datos sintéticos.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import type {
  ProfileDetail,
  StatementProfile,
  TestResult,
  TestText,
} from "../../../lib/profileTypes";
import { fakeApi, type FakeRoute } from "../../../test/fakeApi";
import { SUPERADMIN_SESSION } from "../../../test/fixtures";
import { bankOf, catalogOf } from "../../../test/ledgerFixtures";
import { currentLocation, renderWithSession } from "../../../test/render";
import { ProfilePage } from "./ProfilePage";
import { ProfilesPage } from "./ProfilesPage";

/** Reglas de ejemplo de un perfil de un banco inventado. */
const RULES = {
  detect: ["BANCO NORTE"],
  movements: {
    line: "^(?P<date>\\d{2}/\\d{2}/\\d{4})\\s+(?P<description>.+?)\\s+(?P<amount>[\\d,]+\\.\\d{2})$",
  },
};

/** Arma un perfil de la lista. Por omisión, uno del Banco Norte sin publicar y con borrador. */
function profileOf(changes: Partial<StatementProfile> = {}): StatementProfile {
  return {
    id: "f-norte",
    name: "Tarjeta Norte",
    bank_id: "b-norte",
    bank_name: "Banco Norte",
    kind: "credit_card",
    generic: false,
    active: true,
    notes: "",
    published_version: 0,
    has_draft: true,
    updated_at: "2026-12-14T18:00:00Z",
    ...changes,
  };
}

/** Arma el detalle de un perfil con su borrador. */
function detailOf(changes: Partial<ProfileDetail> = {}): ProfileDetail {
  return {
    ...profileOf(),
    draft_rules: RULES,
    draft_problems: [],
    published_rules: null,
    versions: [],
    ...changes,
  };
}

/** Texto extraído de un PDF de prueba sintético. */
const TEXT: TestText = {
  token: "tok-1",
  file_name: "norte.pdf",
  method: "text",
  page_count: 1,
  pages: [
    {
      number: 1,
      method: "text",
      lines: [
        { text: "BANCO NORTE", confidence: 1 },
        { text: "Fecha de corte: 05/11/2026", confidence: 1 },
        { text: "10/10/2026  CAFETERIA LA TAZA  350.00", confidence: 1 },
        { text: "RENGLON RARO", confidence: 1 },
      ],
    },
  ],
  expires_at: "2026-12-14T19:00:00Z",
};

/** Resultado en vivo: formato reconocido, un movimiento, la fecha de corte y un renglón sin leer. */
const RESULT: TestResult = {
  problems: [],
  result: {
    summary: { statement_date: "2026-11-05", found: { statement_date: { page: 1, line: 2 } } },
    lines: [
      {
        page: 1,
        text_line: 3,
        date: "2026-10-10",
        description: "CAFETERIA LA TAZA",
        amount_cents: 35_000,
        direction: "out",
        kind: "movement",
        confidence: 1,
      },
    ],
    unread: [{ page: 1, line: 4, text: "RENGLON RARO" }],
    totals: { charges_cents: 35_000, credits_cents: 0, checked: true, balanced: true },
    warnings: [],
    detected: true,
  },
};

/** Respuestas de la API del panel para la lista y el detalle. */
function panelRoutes(detail: ProfileDetail = detailOf()): Record<string, FakeRoute> {
  return {
    "GET /admin/catalog": { body: catalogOf({ banks: [bankOf()] }) },
    "GET /admin/profiles": {
      body: {
        items: [
          profileOf({
            id: "f-generico",
            name: "Genérico",
            bank_id: null,
            bank_name: "",
            kind: null,
            generic: true,
            published_version: 1,
            has_draft: false,
          }),
          profileOf(),
        ],
      },
    },
    "GET /admin/profiles/f-norte": { body: detail },
    "POST /admin/profile-tester/text": { body: TEXT },
    "POST /admin/profile-tester/read": { body: RESULT },
    "DELETE /admin/profile-tester/text/tok-1": { status: 204 },
  };
}

/** Dibuja las pantallas de perfiles del panel. */
function renderProfiles(path: string) {
  return renderWithSession(
    <Routes>
      <Route
        path="/admin/perfiles"
        element={<ProfilesPage />}
      />
      <Route
        path="/admin/perfiles/:id"
        element={<ProfilePage />}
      />
    </Routes>,
    SUPERADMIN_SESSION,
    path,
  );
}

/** Devuelve la fila de la tabla que contiene un texto. */
function rowOf(text: string): HTMLElement {
  const row = screen.getAllByText(text)[0]?.closest("tr");
  if (!row) {
    throw new Error(`no hay una fila con «${text}»`);
  }
  return row;
}

/** Sube el PDF de prueba en el detalle y espera su texto. */
async function uploadTestPDF() {
  const input = await screen.findByLabelText("PDF de prueba");
  fireEvent.change(input, {
    target: { files: [new File(["%PDF-1.4"], "norte.pdf", { type: "application/pdf" })] },
  });
  fireEvent.click(screen.getByRole("button", { name: "Leer el PDF" }));
  await screen.findByRole("region", { name: "Texto extraído" });
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("lista de perfiles", () => {
  it("muestra el genérico y los de cada banco con su versión y su borrador", async () => {
    fakeApi(panelRoutes());
    renderProfiles("/admin/perfiles");

    await screen.findByText("Tarjeta Norte");
    const generic = within(rowOf("Genérico"));
    expect(generic.getByText("Versión 1")).toBeTruthy();
    expect(generic.getByText("Cualquier banco")).toBeTruthy();
    const north = within(rowOf("Tarjeta Norte"));
    expect(north.getByText("Sin publicar")).toBeTruthy();
    expect(north.getByText("Con borrador")).toBeTruthy();
    expect(north.getByText("Banco Norte · Tarjeta de crédito")).toBeTruthy();
  });

  it("crea un perfil y abre su detalle", async () => {
    const api = fakeApi({
      ...panelRoutes(),
      "POST /admin/profiles": { status: 201, body: detailOf() },
    });
    const { container } = renderProfiles("/admin/perfiles");
    fireEvent.click(await screen.findByRole("button", { name: "Nuevo perfil" }));

    const dialog = within(screen.getByRole("dialog", { name: "Nuevo perfil de lectura" }));
    fireEvent.change(dialog.getByLabelText("Nombre"), { target: { value: "Tarjeta Norte" } });
    fireEvent.change(dialog.getByLabelText("Banco"), { target: { value: "b-norte" } });
    fireEvent.change(dialog.getByLabelText("Lee estados de cuenta de"), {
      target: { value: "credit_card" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Crear perfil" }));

    await waitFor(() => expect(currentLocation(container)).toBe("/admin/perfiles/f-norte"));
    expect(api.lastCall("POST /admin/profiles").body).toEqual({
      name: "Tarjeta Norte",
      bank_id: "b-norte",
      kind: "credit_card",
    });
    expect(
      await screen.findByText("Perfil creado. Sube un PDF de prueba y ajusta las reglas."),
    ).toBeTruthy();
  });

  it("importa el archivo JSON de un perfil", async () => {
    const file = {
      format: "konto-statement-profile",
      format_version: 1,
      name: "Tarjeta Norte",
      bank: "Banco Norte",
      kind: "credit_card",
      notes: "",
      version: 1,
      rules: RULES,
    };
    const api = fakeApi({
      ...panelRoutes(),
      "POST /admin/profiles/import": { body: { profile: detailOf(), created: false } },
    });
    const { container } = renderProfiles("/admin/perfiles");
    fireEvent.change(await screen.findByLabelText("Archivo JSON del perfil"), {
      target: {
        files: [new File([JSON.stringify(file)], "perfil.json", { type: "application/json" })],
      },
    });
    fireEvent.click(screen.getByRole("button", { name: "Importar" }));

    await waitFor(() => expect(currentLocation(container)).toBe("/admin/perfiles/f-norte"));
    expect(api.lastCall("POST /admin/profiles/import").body).toEqual(file);
    expect(
      await screen.findByText("Las reglas del archivo quedaron como borrador de este perfil."),
    ).toBeTruthy();
  });
});

describe("detalle y probador de un perfil", () => {
  it("muestra el texto numerado, lo copia y lee en vivo con las reglas del editor", async () => {
    const writeText = vi.fn(() => Promise.resolve());
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    const api = fakeApi(panelRoutes());
    renderProfiles("/admin/perfiles/f-norte");
    await uploadTestPDF();

    // El PDF va en un formulario y no se guarda.
    expect(api.lastCall("POST /admin/profile-tester/text").body).toBeInstanceOf(FormData);
    const text = screen.getByRole("region", { name: "Texto extraído" });
    expect(within(text).getByText("CAFETERIA", { exact: false })).toBeTruthy();

    // El resultado en vivo con las reglas del borrador.
    expect(await screen.findByText("Formato reconocido")).toBeTruthy();
    expect(screen.getByText("Los totales cuadran")).toBeTruthy();
    expect(api.lastCall("POST /admin/profile-tester/read").body).toEqual({
      token: "tok-1",
      rules: RULES,
      generic: false,
      account_kind: "credit_card",
    });
    expect(within(rowOf("CAFETERIA LA TAZA")).getByText("1:3")).toBeTruthy();
    expect(screen.getByText("(renglón 1:2)")).toBeTruthy();
    // Los renglones leídos y sin leer quedan marcados en el texto.
    expect(within(text).getByText("(movimiento leído)")).toBeTruthy();
    expect(within(text).getByText("(no reconocido)")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Copiar el texto" }));
    await screen.findByText("El texto quedó en el portapapeles.");
    expect(writeText).toHaveBeenCalledWith(
      [
        "--- Página 1 (text) ---",
        "  1  BANCO NORTE",
        "  2  Fecha de corte: 05/11/2026",
        "  3  10/10/2026  CAFETERIA LA TAZA  350.00",
        "  4  RENGLON RARO",
      ].join("\n"),
    );

    // Un JSON roto se señala sin ir al servidor.
    const reads = api.callsTo("POST /admin/profile-tester/read").length;
    fireEvent.change(screen.getByLabelText("Reglas (JSON)"), { target: { value: "{ roto" } });
    expect(await screen.findByText("Las reglas tienen problemas")).toBeTruthy();
    expect(api.callsTo("POST /admin/profile-tester/read")).toHaveLength(reads);
    expect(screen.getByRole("button", { name: "Guardar borrador" })).toHaveProperty(
      "disabled",
      true,
    );
  });

  it("guarda el borrador y lo publica con sus notas", async () => {
    const changed = { ...RULES, detect: ["BANCO NORTE", "TARJETA"] };
    const published = detailOf({
      published_version: 1,
      has_draft: false,
      draft_rules: null,
      published_rules: changed,
      versions: [
        {
          version: 1,
          notes: "Primera",
          published_at: "2026-12-14T18:30:00Z",
          published_by_name: "Raíz Admin",
        },
      ],
    });
    const api = fakeApi({
      ...panelRoutes(),
      "PUT /admin/profiles/f-norte/draft": { body: detailOf({ draft_rules: changed }) },
      "POST /admin/profiles/f-norte/publish": { body: published },
    });
    renderProfiles("/admin/perfiles/f-norte");
    const editor = await screen.findByLabelText("Reglas (JSON)");
    expect(screen.getByText("Borrador guardado, sin publicar.")).toBeTruthy();
    fireEvent.change(editor, { target: { value: JSON.stringify(changed, null, 2) } });
    expect(screen.getByText("Cambios sin guardar.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Guardar borrador" }));

    await screen.findByText("El borrador quedó guardado.");
    expect(api.lastCall("PUT /admin/profiles/f-norte/draft").body).toEqual({ rules: changed });

    fireEvent.click(screen.getByRole("button", { name: "Publicar" }));
    const dialog = within(screen.getByRole("dialog", { name: "Publicar la versión 1" }));
    fireEvent.change(dialog.getByLabelText("Notas de la versión"), {
      target: { value: "Primera" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Publicar" }));

    await screen.findByText("Se publicó la versión 1: las importaciones nuevas ya la usan.");
    expect(api.lastCall("POST /admin/profiles/f-norte/publish").body).toEqual({ notes: "Primera" });
    // Ya guardado, no se manda otra vez el borrador.
    expect(api.callsTo("PUT /admin/profiles/f-norte/draft")).toHaveLength(1);
    expect(within(rowOf("Versión 1 (vigente)")).getByText("Primera")).toBeTruthy();
    expect(screen.getByText("Igual a la versión publicada.")).toBeTruthy();
  });

  it("lleva una versión al editor y exporta la publicada", async () => {
    const createObjectURL = vi.fn(() => "blob:perfil");
    vi.stubGlobal("URL", Object.assign(URL, { createObjectURL, revokeObjectURL: vi.fn() }));
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => undefined);
    const detail = detailOf({
      published_version: 2,
      has_draft: false,
      draft_rules: null,
      published_rules: RULES,
      versions: [
        { version: 2, notes: "", published_at: "2026-12-14T18:30:00Z", published_by_name: "" },
        { version: 1, notes: "Vieja", published_at: "2026-12-01T18:30:00Z", published_by_name: "" },
      ],
    });
    const old = { detect: ["VIEJO"], movements: RULES.movements };
    fakeApi({
      ...panelRoutes(detail),
      "GET /admin/profiles/f-norte/versions/1": {
        body: { version: 1, notes: "Vieja", published_at: "", published_by_name: "", rules: old },
      },
      "GET /admin/profiles/f-norte/export": {
        body: { format: "konto-statement-profile", format_version: 1, version: 2, rules: RULES },
      },
    });
    renderProfiles("/admin/perfiles/f-norte");

    await screen.findByText("Vieja");
    fireEvent.click(within(rowOf("Vieja")).getByRole("button", { name: "Llevar al editor" }));
    await screen.findByText(/Las reglas de la versión 1 están en el editor/);
    expect(screen.getByLabelText("Reglas (JSON)")).toHaveProperty(
      "value",
      JSON.stringify(old, null, 2),
    );

    fireEvent.click(screen.getByRole("button", { name: "Exportar la publicada" }));
    await waitFor(() => expect(click).toHaveBeenCalled());
    expect(createObjectURL).toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Exportar el borrador" })).toHaveProperty(
      "disabled",
      true,
    );
  });

  it("al leer otro PDF, el servidor olvida el texto anterior", async () => {
    const api = fakeApi(panelRoutes());
    renderProfiles("/admin/perfiles/f-norte");
    await uploadTestPDF();
    api.on("POST /admin/profile-tester/text", { body: { ...TEXT, token: "tok-2" } });
    fireEvent.click(screen.getByRole("button", { name: "Leer otro PDF" }));

    await waitFor(() =>
      expect(api.callsTo("DELETE /admin/profile-tester/text/tok-1")).toHaveLength(1),
    );
  });
});

// Pruebas de la cola de correo y del estado del sistema del panel, con la API simulada.

import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import type { Outbox, OutboxItem, SystemStatus } from "../../lib/types";
import { fakeApi } from "../../test/fakeApi";
import { SUPERADMIN_SESSION } from "../../test/fixtures";
import { renderWithSession } from "../../test/render";
import { OutboxPage } from "./OutboxPage";
import { SystemPage } from "./SystemPage";

/** Arma un correo de la cola. Por omisión, una invitación pendiente. */
function outboxItemOf(changes: Partial<OutboxItem> = {}): OutboxItem {
  return {
    id: "m-rosa",
    to_email: "rosa@ejemplo.test",
    kind: "invitation",
    status: "pending",
    attempts: 0,
    error: "",
    created_at: "2026-12-15T18:00:00Z",
    updated_at: "2026-12-15T18:00:00Z",
    next_attempt_at: "2026-12-15T18:00:00Z",
    sent_at: null,
    expires_at: "2026-12-17T18:00:00Z",
    retryable: false,
    ...changes,
  };
}

/** Arma la respuesta de la cola. */
function outboxOf(changes: Partial<Outbox> = {}): Outbox {
  return {
    status: "pending",
    delivery: "smtp",
    counts: { pending: 1, sent: 0, failed: 1 },
    items: [outboxItemOf()],
    limit: 100,
    ...changes,
  };
}

/** Arma el estado del sistema. */
function systemStatusOf(changes: Partial<SystemStatus> = {}): SystemStatus {
  return {
    version: "0.4.0 (abc1234)",
    env: "test",
    schema: { version: 6, name: "cuentas_y_movimientos", applied_at: null, expected: 6 },
    mail: {
      delivery: "smtp",
      server: "smtp.ejemplo.test:587",
      pending: 2,
      failed: 0,
      oldest_pending: null,
    },
    tools: [
      {
        name: "pdftotext",
        path: "/usr/bin/pdftotext",
        found: true,
        version: "pdftotext version 24.02.0",
        problem: "",
      },
      {
        name: "pdftoppm",
        path: "/usr/bin/pdftoppm",
        found: true,
        version: "pdftoppm version 24.02.0",
        problem: "",
      },
      {
        name: "tesseract",
        path: "",
        found: false,
        version: "",
        problem: "No se encontró en el PATH.",
      },
    ],
    imports: { queued: 0, processing: 0, failed_recently: 0, items: [] },
    disk: {
      path: "/srv/konto/test/data",
      free_bytes: 20 * 1024 ** 3,
      total_bytes: 40 * 1024 ** 3,
      problem: "",
    },
    backup: {
      found: true,
      finished_at: "2026-12-15T09:30:00Z",
      dump: "konto_test-20261215.dump.age",
      dump_bytes: 2048,
      stale: false,
      encrypted: true,
      problem: "",
    },
    checked_at: "2026-12-15T18:00:00Z",
    ...changes,
  };
}

describe("cola de correo", () => {
  it("muestra los pendientes sin contenido y avisa cuando no hay servidor de correo", async () => {
    fakeApi({ "GET /admin/outbox": { body: outboxOf({ delivery: "none" }) } });
    renderWithSession(<OutboxPage />, SUPERADMIN_SESSION, "/admin/correo");

    expect(await screen.findByText("No hay servidor de correo configurado")).toBeTruthy();
    const table = within(screen.getByRole("region", { name: "Correos pendientes" }));
    expect(table.getByText("rosa@ejemplo.test")).toBeTruthy();
    expect(table.getByText("Invitación")).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Pendientes (1)" }).getAttribute("aria-pressed"),
    ).toBe("true");
    expect(table.queryByRole("button", { name: "Reintentar" })).toBeNull();
  });

  it("en los fallidos reintenta los vigentes y recarga la lista", async () => {
    const vigente = outboxItemOf({
      status: "failed",
      attempts: 8,
      error: "550 buzón lleno",
      retryable: true,
    });
    const vencido = outboxItemOf({
      id: "m-saul",
      to_email: "saul@ejemplo.test",
      status: "failed",
      error: "Venció sin enviarse.",
      retryable: false,
    });
    const api = fakeApi({
      "GET /admin/outbox": (call) => ({
        body:
          call.query.get("status") === "failed"
            ? outboxOf({ status: "failed", items: [vigente, vencido] })
            : outboxOf(),
      }),
      "POST /admin/outbox/m-rosa/retry": { body: outboxItemOf() },
    });
    renderWithSession(<OutboxPage />, SUPERADMIN_SESSION, "/admin/correo");

    fireEvent.click(await screen.findByRole("button", { name: "Fallidos (1)" }));
    const table = within(await screen.findByRole("region", { name: "Correos fallidos" }));
    expect(table.getByText("550 buzón lleno")).toBeTruthy();
    expect(table.getByText("Ya no se puede reintentar")).toBeTruthy();
    expect(api.lastCall("GET /admin/outbox").query.get("status")).toBe("failed");

    fireEvent.click(table.getByRole("button", { name: "Reintentar" }));
    expect(
      await screen.findByText("El correo para rosa@ejemplo.test volvió a la cola de pendientes."),
    ).toBeTruthy();
    expect(api.callsTo("POST /admin/outbox/m-rosa/retry")).toHaveLength(1);
    expect(api.callsTo("GET /admin/outbox").length).toBeGreaterThanOrEqual(3);
  });
});

describe("estado del sistema", () => {
  it("muestra versión, migración, correo, herramientas, disco y respaldo", async () => {
    fakeApi({ "GET /admin/system": { body: systemStatusOf() } });
    renderWithSession(<SystemPage />, SUPERADMIN_SESSION, "/admin/sistema");

    expect(await screen.findByText("0.4.0 (abc1234)")).toBeTruthy();
    expect(screen.getByText("Pruebas")).toBeTruthy();
    expect(screen.getByText(/6 · cuentas_y_movimientos/)).toBeTruthy();
    expect(screen.getByText("Por SMTP (smtp.ejemplo.test:587)")).toBeTruthy();
    const tools = within(screen.getByRole("region", { name: "Herramientas para leer PDF" }));
    expect(tools.getByText("pdftotext version 24.02.0")).toBeTruthy();
    expect(tools.getByText("No encontrada")).toBeTruthy();
    expect(tools.getByText("No se encontró en el PATH.")).toBeTruthy();
    expect(screen.getByText("20.0 GB de 40.0 GB")).toBeTruthy();
    expect(screen.getByText(/konto_test-20261215\.dump\.age · 2\.0 KB/)).toBeTruthy();
    expect(screen.getByText("Cifrado con age")).toBeTruthy();
    expect(screen.queryByText(/más de 26 horas/)).toBeNull();
    expect(screen.queryByText(/no está cifrado/)).toBeNull();
  });

  it("muestra la cola de importaciones sin datos del estado de cuenta", async () => {
    fakeApi({
      "GET /admin/system": {
        body: systemStatusOf({
          imports: {
            queued: 1,
            processing: 0,
            failed_recently: 1,
            items: [
              {
                id: "i-robles",
                client_name: "Familia Robles",
                status: "queued",
                attempts: 0,
                queued_at: "2026-12-15T17:00:00Z",
                started_at: null,
                finished_at: null,
                error: "",
              },
              {
                id: "i-lopez",
                client_name: "Familia López",
                status: "failed",
                attempts: 1,
                queued_at: "2026-12-15T16:00:00Z",
                started_at: "2026-12-15T16:00:05Z",
                finished_at: "2026-12-15T16:00:09Z",
                error: "El PDF está protegido con contraseña: quítasela y vuelve a subirlo.",
              },
            ],
          },
        }),
      },
    });
    renderWithSession(<SystemPage />, SUPERADMIN_SESSION, "/admin/sistema");

    const queue = within(await screen.findByRole("region", { name: "Cola de importaciones" }));
    expect(queue.getByText("Familia Robles")).toBeTruthy();
    expect(queue.getByText("En cola")).toBeTruthy();
    expect(queue.getByText("Fallida")).toBeTruthy();
    expect(queue.getByText(/protegido con contraseña/)).toBeTruthy();
    expect(screen.getByText(/faltan herramientas para leer PDF/)).toBeTruthy();
  });

  it("avisa sin servidor de correo, con poco disco y sin respaldo", async () => {
    fakeApi({
      "GET /admin/system": {
        body: systemStatusOf({
          mail: { delivery: "none", server: "", pending: 3, failed: 0, oldest_pending: null },
          disk: {
            path: "/srv/konto/test/data",
            free_bytes: 1024 ** 3,
            total_bytes: 40 * 1024 ** 3,
            problem: "",
          },
          backup: {
            found: false,
            finished_at: null,
            dump: "",
            dump_bytes: 0,
            stale: false,
            encrypted: false,
            problem: "Todavía no hay ningún respaldo correcto registrado.",
          },
        }),
      },
    });
    renderWithSession(<SystemPage />, SUPERADMIN_SESSION, "/admin/sistema");

    expect(await screen.findByText("Sin servidor de correo")).toBeTruthy();
    expect(screen.getByText("No hay servidor de correo configurado")).toBeTruthy();
    expect(screen.getByText("Queda menos del 10 % libre en la carpeta de datos.")).toBeTruthy();
    expect(screen.getByText("Todavía no hay ningún respaldo correcto registrado.")).toBeTruthy();
  });

  it("avisa cuando el último respaldo está atrasado", async () => {
    fakeApi({
      "GET /admin/system": {
        body: systemStatusOf({ backup: { ...systemStatusOf().backup, stale: true } }),
      },
    });
    renderWithSession(<SystemPage />, SUPERADMIN_SESSION, "/admin/sistema");

    expect(await screen.findByText(/más de 26 horas/)).toBeTruthy();
  });

  it("avisa cuando el último respaldo es de antes del cifrado", async () => {
    fakeApi({
      "GET /admin/system": {
        body: systemStatusOf({
          backup: {
            ...systemStatusOf().backup,
            dump: "konto_test-20261201.dump",
            encrypted: false,
          },
        }),
      },
    });
    renderWithSession(<SystemPage />, SUPERADMIN_SESSION, "/admin/sistema");

    expect(await screen.findByText(/El último respaldo no está cifrado/)).toBeTruthy();
    expect(screen.getByText("Sin cifrar")).toBeTruthy();
  });
});

// Pruebas de Mi cuenta: contraseña, verificación en dos pasos, sesiones, dispositivos y avisos.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { apiError, fakeApi } from "../../test/fakeApi";
import { sessionOf } from "../../test/fixtures";
import { renderWithSession } from "../../test/render";
import type { NotificationPref } from "../../lib/types";
import { AccountPage } from "./AccountPage";
import { NotificationPrefRow, parseDays } from "./NotificationPrefRow";
import { NotificationsSection } from "./NotificationsSection";
import { PasswordSection } from "./PasswordSection";
import { SessionsSection } from "./SessionsSection";
import { TrustedDevicesSection } from "./TrustedDevicesSection";
import { TwoFactorSection } from "./TwoFactorSection";

const PASSWORD = "una contraseña larga";

/** Llena el formulario de cambio de contraseña. */
function typePasswordChange(current: string, next: string, confirmation: string): void {
  fireEvent.change(screen.getByLabelText("Contraseña actual"), { target: { value: current } });
  fireEvent.change(screen.getByLabelText("Contraseña nueva"), { target: { value: next } });
  fireEvent.change(screen.getByLabelText("Repite la contraseña nueva"), {
    target: { value: confirmation },
  });
}

describe("cambio de contraseña", () => {
  it("al cambiarla, la sesión termina y se pide entrar con la nueva", async () => {
    const api = fakeApi({ "POST /account/password": { status: 204 } });
    const { context } = renderWithSession(<PasswordSection />);

    typePasswordChange("la anterior", PASSWORD, PASSWORD);
    fireEvent.click(screen.getByRole("button", { name: "Cambiar contraseña" }));

    await waitFor(() =>
      expect(context.end).toHaveBeenCalledWith(
        "Tu contraseña se cambió. Inicia sesión con tu contraseña nueva.",
      ),
    );
    expect(api.lastCall("POST /account/password").body).toEqual({
      current_password: "la anterior",
      new_password: PASSWORD,
    });
  });

  it("revisa el formulario antes de llamar al servidor", async () => {
    const api = fakeApi();
    renderWithSession(<PasswordSection />);

    typePasswordChange("", "corta", "otra");
    fireEvent.click(screen.getByRole("button", { name: "Cambiar contraseña" }));

    await screen.findByRole("alert");
    for (const label of ["Contraseña actual", "Contraseña nueva", "Repite la contraseña nueva"]) {
      expect(screen.getByLabelText(label).getAttribute("aria-invalid")).toBe("true");
    }
    expect(api.calls).toHaveLength(0);
  });

  it("marca la contraseña actual cuando el servidor dice que no es correcta", async () => {
    fakeApi({
      "POST /account/password": apiError(
        400,
        "wrong_password",
        "La contraseña actual no es correcta.",
        { fields: { current_password: "La contraseña actual no es correcta." } },
      ),
    });
    const { context } = renderWithSession(<PasswordSection />);

    typePasswordChange("equivocada", PASSWORD, PASSWORD);
    fireEvent.click(screen.getByRole("button", { name: "Cambiar contraseña" }));

    await screen.findByRole("alert");
    expect(screen.getByLabelText("Contraseña actual").getAttribute("aria-invalid")).toBe("true");
    expect(screen.getByLabelText("Contraseña nueva").hasAttribute("aria-invalid")).toBe(false);
    expect(context.end).not.toHaveBeenCalled();
  });
});

describe("verificación en dos pasos en Mi cuenta", () => {
  it("desactivada: explica para qué sirve y ofrece activarla", async () => {
    fakeApi({
      "GET /account": {
        body: {
          two_factor_enabled: false,
          two_factor_required: false,
          recovery_codes_remaining: 0,
          password_changed_at: null,
        },
      },
    });
    renderWithSession(<TwoFactorSection onChanged={() => undefined} />);

    expect(await screen.findByText("Desactivada")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Activar" }));
    expect(
      screen.getByRole("dialog", { name: "Activar la verificación en dos pasos" }),
    ).toBeTruthy();
  });

  it("activada y obligatoria: no ofrece desactivarla", async () => {
    fakeApi({
      "GET /account": {
        body: {
          two_factor_enabled: true,
          two_factor_required: true,
          recovery_codes_remaining: 10,
          password_changed_at: null,
        },
      },
    });
    renderWithSession(<TwoFactorSection onChanged={() => undefined} />);

    expect(await screen.findByText("Activada")).toBeTruthy();
    expect(screen.getByText("Códigos de recuperación disponibles: 10")).toBeTruthy();
    expect(screen.getByText(/no se puede desactivar/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Desactivar" })).toBeNull();
    expect(screen.getByRole("button", { name: "Generar códigos nuevos" })).toBeTruthy();
  });

  it("avisa cuando quedan pocos códigos de recuperación", async () => {
    fakeApi({
      "GET /account": {
        body: {
          two_factor_enabled: true,
          two_factor_required: false,
          recovery_codes_remaining: 2,
          password_changed_at: null,
        },
      },
    });
    renderWithSession(<TwoFactorSection onChanged={() => undefined} />);

    expect(await screen.findByText(/Te quedan pocos códigos/)).toBeTruthy();
  });

  it("desactivarla pide la contraseña y un código, y avisa a la página", async () => {
    const api = fakeApi({
      "GET /account": {
        body: {
          two_factor_enabled: true,
          two_factor_required: false,
          recovery_codes_remaining: 10,
          password_changed_at: null,
        },
      },
      "POST /account/2fa/disable": { status: 204 },
    });
    const onChanged = vi.fn();
    const { context } = renderWithSession(<TwoFactorSection onChanged={onChanged} />);

    fireEvent.click(await screen.findByRole("button", { name: "Desactivar" }));
    const dialog = within(screen.getByRole("dialog"));
    fireEvent.change(dialog.getByLabelText("Tu contraseña"), { target: { value: PASSWORD } });
    fireEvent.change(dialog.getByLabelText("Código de verificación"), {
      target: { value: "123456" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Desactivar" }));

    expect(await screen.findByText("La verificación en dos pasos quedó desactivada.")).toBeTruthy();
    expect(api.lastCall("POST /account/2fa/disable").body).toEqual({
      password: PASSWORD,
      code: "123456",
    });
    expect(onChanged).toHaveBeenCalledTimes(1);
    // La sesión se vuelve a leer: de ella depende lo que el usuario puede ver.
    expect(context.refresh).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("genera códigos nuevos y los muestra una sola vez", async () => {
    const api = fakeApi({
      "GET /account": {
        body: {
          two_factor_enabled: true,
          two_factor_required: false,
          recovery_codes_remaining: 1,
          password_changed_at: null,
        },
      },
      "POST /account/2fa/recovery-codes": {
        body: { recovery_codes: ["aaaa-bbbb-cccc-dddd", "eeee-ffff-gggg-hhhh"] },
      },
    });
    renderWithSession(<TwoFactorSection onChanged={() => undefined} />);

    fireEvent.click(await screen.findByRole("button", { name: "Generar códigos nuevos" }));
    const dialog = within(screen.getByRole("dialog"));
    fireEvent.change(dialog.getByLabelText("Tu contraseña"), { target: { value: PASSWORD } });
    fireEvent.change(dialog.getByLabelText("Código de verificación"), {
      target: { value: "654321" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Generar códigos" }));

    const list = await screen.findByRole("list", { name: "Códigos de recuperación" });
    expect(list.textContent).toContain("aaaa-bbbb-cccc-dddd");
    expect(api.lastCall("POST /account/2fa/recovery-codes").body).toEqual({
      password: PASSWORD,
      code: "654321",
    });

    fireEvent.click(screen.getByRole("button", { name: "Ya guardé mis códigos" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    // Al cerrar se vuelve a leer la cuenta, con el número nuevo de códigos.
    await waitFor(() => expect(api.callsTo("GET /account").length).toBeGreaterThanOrEqual(2));
  });
});

describe("cambiar de app autenticadora", () => {
  /** Cuenta con la verificación en dos pasos activa y obligatoria. */
  const ACCOUNT = {
    body: {
      two_factor_enabled: true,
      two_factor_required: true,
      recovery_codes_remaining: 10,
      password_changed_at: null,
    },
  };

  /** Lo que el servidor entrega para registrar la cuenta en la app nueva. */
  const SETUP = {
    body: { secret: "JBSWY3DPEHPK3PXP", uri: "otpauth://totp/Konto:ana", qr_png: "aGVsbG8=" },
  };

  it("pide la contraseña y un código vigente, muestra el QR nuevo y lo confirma", async () => {
    const api = fakeApi({
      "GET /account": ACCOUNT,
      "POST /account/2fa/setup": SETUP,
      "POST /account/2fa/enable": { body: { recovery_codes: ["nuev-ocod-igo1-aaaa"] } },
    });
    const onChanged = vi.fn();
    const { context } = renderWithSession(<TwoFactorSection onChanged={onChanged} />);

    // Se ofrece también a quien no puede desactivarla: es el único camino para cambiar de app.
    expect(await screen.findByText(/no se puede desactivar/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Cambiar de app autenticadora" }));

    let dialog = within(screen.getByRole("dialog", { name: "Cambiar de app autenticadora" }));
    expect(
      dialog.getByText(/Tu app actual sigue funcionando hasta que confirmes la nueva/),
    ).toBeTruthy();
    fireEvent.change(dialog.getByLabelText("Tu contraseña"), { target: { value: PASSWORD } });
    fireEvent.change(dialog.getByLabelText("Código de verificación"), {
      target: { value: " 123456 " },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Continuar" }));

    // Segundo paso: el QR y la clave de la app nueva.
    const qr = await screen.findByAltText(
      "Código QR para registrar tu cuenta en la app autenticadora",
    );
    expect(qr.getAttribute("src")).toBe("data:image/png;base64,aGVsbG8=");
    expect(api.lastCall("POST /account/2fa/setup").body).toEqual({
      password: PASSWORD,
      code: "123456",
    });
    // Todavía no cambia nada: falta confirmar con la app nueva.
    expect(api.callsTo("POST /account/2fa/enable")).toHaveLength(0);
    dialog = within(screen.getByRole("dialog", { name: "Cambiar de app autenticadora" }));
    expect(dialog.getByText("JBSW Y3DP EHPK 3PXP")).toBeTruthy();
    fireEvent.change(dialog.getByLabelText("Código de 6 dígitos que muestra la app"), {
      target: { value: "654321" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Confirmar el cambio" }));

    // Tercer paso: los códigos de recuperación nuevos.
    const list = await screen.findByRole("list", { name: "Códigos de recuperación" });
    expect(list.textContent).toContain("nuev-ocod-igo1-aaaa");
    expect(api.lastCall("POST /account/2fa/enable").body).toEqual({ code: "654321" });

    fireEvent.click(screen.getByRole("button", { name: "Ya guardé mis códigos" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    // Al terminar se vuelve a leer la cuenta y se avisa a la página: los dispositivos
    // recordados se olvidaron.
    expect(onChanged).toHaveBeenCalledTimes(1);
    expect(context.refresh).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(api.callsTo("GET /account").length).toBeGreaterThanOrEqual(2));
  });

  it("un código vigente incorrecto se marca en el campo y no avanza", async () => {
    fakeApi({
      "GET /account": ACCOUNT,
      "POST /account/2fa/setup": apiError(400, "invalid_code", "El código no es correcto.", {
        fields: { code: "El código no es correcto." },
      }),
    });
    renderWithSession(<TwoFactorSection onChanged={() => undefined} />);
    fireEvent.click(await screen.findByRole("button", { name: "Cambiar de app autenticadora" }));

    const dialog = within(screen.getByRole("dialog", { name: "Cambiar de app autenticadora" }));
    fireEvent.change(dialog.getByLabelText("Tu contraseña"), { target: { value: PASSWORD } });
    fireEvent.change(dialog.getByLabelText("Código de verificación"), {
      target: { value: "000000" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Continuar" }));

    await dialog.findByRole("alert");
    expect(dialog.getByLabelText("Código de verificación").getAttribute("aria-invalid")).toBe(
      "true",
    );
    expect(screen.queryByAltText(/Código QR/)).toBeNull();
  });

  it("cancelar a la mitad no confirma nada: la app anterior sigue valiendo", async () => {
    const api = fakeApi({
      "GET /account": ACCOUNT,
      "POST /account/2fa/setup": SETUP,
    });
    renderWithSession(<TwoFactorSection onChanged={() => undefined} />);
    fireEvent.click(await screen.findByRole("button", { name: "Cambiar de app autenticadora" }));

    let dialog = within(screen.getByRole("dialog", { name: "Cambiar de app autenticadora" }));
    fireEvent.change(dialog.getByLabelText("Tu contraseña"), { target: { value: PASSWORD } });
    fireEvent.change(dialog.getByLabelText("Código de verificación"), {
      target: { value: "123456" },
    });
    fireEvent.click(dialog.getByRole("button", { name: "Continuar" }));
    await screen.findByAltText(/Código QR/);

    dialog = within(screen.getByRole("dialog", { name: "Cambiar de app autenticadora" }));
    fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));

    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(api.callsTo("POST /account/2fa/enable")).toHaveLength(0);
  });

  it("no se ofrece a quien todavía no tiene la verificación en dos pasos", async () => {
    fakeApi({
      "GET /account": {
        body: {
          two_factor_enabled: false,
          two_factor_required: false,
          recovery_codes_remaining: 0,
          password_changed_at: null,
        },
      },
    });
    renderWithSession(<TwoFactorSection onChanged={() => undefined} />);

    await screen.findByText("Desactivada");
    expect(screen.queryByRole("button", { name: "Cambiar de app autenticadora" })).toBeNull();
  });
});

describe("sesiones abiertas", () => {
  const SESSIONS = {
    items: [
      {
        id: "s-actual",
        device: "Chrome en macOS",
        ip: "203.0.113.5",
        created_at: "2026-12-09T20:05:00Z",
        last_seen_at: "2026-12-09T21:00:00Z",
        current: true,
      },
      {
        id: "s-otra",
        device: "Safari en iPhone",
        ip: "203.0.113.9",
        created_at: "2026-12-08T15:00:00Z",
        last_seen_at: "2026-12-08T16:00:00Z",
        current: false,
      },
    ],
  };

  it("muestra las sesiones y solo deja cerrar las de otros dispositivos", async () => {
    const api = fakeApi({
      "GET /account/sessions": { body: SESSIONS },
      "DELETE /account/sessions/s-otra": { status: 204 },
    });
    renderWithSession(<SessionsSection />);

    expect(await screen.findByText("Chrome en macOS")).toBeTruthy();
    expect(screen.getByText("Esta sesión")).toBeTruthy();
    const closeButtons = screen.getAllByRole("button", { name: "Cerrar" });
    expect(closeButtons).toHaveLength(1);

    fireEvent.click(closeButtons[0] as HTMLElement);

    expect(await screen.findByText("La sesión se cerró.")).toBeTruthy();
    expect(api.callsTo("DELETE /account/sessions/s-otra")).toHaveLength(1);
    // La lista se vuelve a pedir para dejar de mostrar la sesión cerrada.
    await waitFor(() =>
      expect(api.callsTo("GET /account/sessions").length).toBeGreaterThanOrEqual(2),
    );
  });

  it("cierra las demás sesiones de una vez", async () => {
    const api = fakeApi({
      "GET /account/sessions": { body: SESSIONS },
      "POST /account/sessions/revoke-others": { body: { closed: 1 } },
    });
    renderWithSession(<SessionsSection />);

    fireEvent.click(await screen.findByRole("button", { name: "Cerrar las demás sesiones" }));

    expect(await screen.findByText("Se cerró 1 sesión.")).toBeTruthy();
    expect(api.callsTo("POST /account/sessions/revoke-others")).toHaveLength(1);
  });

  it("con una sola sesión no ofrece cerrar las demás", async () => {
    fakeApi({ "GET /account/sessions": { body: { items: [SESSIONS.items[0]] } } });
    renderWithSession(<SessionsSection />);

    await screen.findByText("Chrome en macOS");
    expect(screen.queryByRole("button", { name: "Cerrar las demás sesiones" })).toBeNull();
  });

  it("si no se pueden cargar, ofrece reintentar", async () => {
    const api = fakeApi({
      "GET /account/sessions": apiError(500, "internal_error", "Ocurrió un error inesperado."),
    });
    renderWithSession(<SessionsSection />);

    expect((await screen.findByRole("alert")).textContent).toContain("error inesperado");
    api.on("GET /account/sessions", { body: SESSIONS });
    fireEvent.click(screen.getByRole("button", { name: "Reintentar" }));

    expect(await screen.findByText("Safari en iPhone")).toBeTruthy();
  });
});

describe("dispositivos recordados", () => {
  it("permite olvidar un dispositivo", async () => {
    const api = fakeApi({
      "GET /account/trusted-devices": {
        body: {
          items: [
            {
              id: "d-1",
              label: "Chrome en macOS",
              created_at: "2026-12-01T18:00:00Z",
              last_used_at: "2026-12-09T20:05:00Z",
              expires_at: "2027-03-01T18:00:00Z",
              current: true,
            },
          ],
        },
      },
      "DELETE /account/trusted-devices/d-1": { status: 204 },
    });
    renderWithSession(<TrustedDevicesSection />);

    expect(await screen.findByText("Este dispositivo")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Olvidar" }));

    expect(await screen.findByText(/El dispositivo se olvidó/)).toBeTruthy();
    expect(api.callsTo("DELETE /account/trusted-devices/d-1")).toHaveLength(1);
  });

  it("explica cómo recordar un dispositivo cuando no hay ninguno", async () => {
    fakeApi({ "GET /account/trusted-devices": { body: { items: [] } } });
    renderWithSession(<TrustedDevicesSection />);

    expect(await screen.findByText(/No hay dispositivos recordados/)).toBeTruthy();
  });
});

describe("Mi cuenta", () => {
  it("reúne los datos, la seguridad y la apariencia", async () => {
    fakeApi({
      "GET /account": {
        body: {
          two_factor_enabled: false,
          two_factor_required: false,
          recovery_codes_remaining: 0,
          password_changed_at: null,
        },
      },
      "GET /account/sessions": { body: { items: [] } },
      "GET /account/trusted-devices": { body: { items: [] } },
      "GET /account/notifications": { body: { items: [] } },
    });
    renderWithSession(<AccountPage />, sessionOf());

    expect(screen.getByRole("heading", { name: "Mi cuenta" })).toBeTruthy();
    for (const title of [
      "Datos",
      "Contraseña",
      "Verificación en dos pasos",
      "Sesiones abiertas",
      "Dispositivos recordados",
      "Apariencia",
    ]) {
      expect(screen.getByRole("heading", { name: title })).toBeTruthy();
    }
    expect(screen.getByText("ana@ejemplo.test")).toBeTruthy();
    expect(screen.getByText("Familia Ejemplo")).toBeTruthy();
    expect(await screen.findByText("Desactivada")).toBeTruthy();
    expect(document.title).toBe("Mi cuenta · Konto");
  });
});

/** Arma la configuración del aviso de pago en un espacio. Por omisión, «Casa» como Titular. */
function prefOf(changes: Partial<NotificationPref> = {}): NotificationPref {
  return {
    space_id: "e-casa",
    space_name: "Casa",
    role: "owner",
    kind: "payment_due",
    available: true,
    enabled: true,
    days_before: [5, 1],
    ...changes,
  };
}

describe("mis avisos", () => {
  it("lee los días escritos con comas o espacios y rechaza lo que no es número", () => {
    expect(parseDays("5, 1")).toEqual([5, 1]);
    expect(parseDays(" 10 3 ")).toEqual([10, 3]);
    expect(parseDays("")).toEqual([]);
    expect(parseDays("5, uno")).toBeNull();
    expect(parseDays("2.5")).toBeNull();
  });

  it("muestra cada espacio y al Lector le explica por qué no recibe el aviso", async () => {
    fakeApi({
      "GET /account/notifications": {
        body: {
          items: [
            prefOf(),
            prefOf({
              space_id: "e-negocio",
              space_name: "Negocio",
              role: "viewer",
              available: false,
            }),
          ],
        },
      },
    });
    renderWithSession(<NotificationsSection />);

    expect(await screen.findByLabelText("Días antes del límite (Casa)")).toBeTruthy();
    expect((screen.getByLabelText("Días antes del límite (Casa)") as HTMLInputElement).value).toBe(
      "5, 1",
    );
    expect(screen.getByText("solo los recibe quien captura", { exact: false })).toBeTruthy();
    expect(screen.queryByLabelText("Días antes del límite (Negocio)")).toBeNull();
  });

  it("guarda los días y si el aviso está activo, y muestra el error del servidor", async () => {
    const api = fakeApi({
      "PUT /account/notifications/e-casa/payment_due": {
        body: prefOf({ enabled: false, days_before: [7, 2] }),
      },
    });
    const onSaved = vi.fn();
    renderWithSession(
      <NotificationPrefRow
        pref={prefOf()}
        onSaved={onSaved}
      />,
    );

    const days = screen.getByLabelText("Días antes del límite (Casa)");
    fireEvent.change(days, { target: { value: "dos" } });
    fireEvent.click(screen.getByRole("button", { name: "Guardar" }));
    expect(await screen.findByText("Escribe uno o más días, como 5, 1.")).toBeTruthy();
    expect(api.callsTo("PUT /account/notifications/e-casa/payment_due")).toHaveLength(0);

    fireEvent.change(days, { target: { value: "2, 7" } });
    fireEvent.click(screen.getByRole("checkbox"));
    fireEvent.click(screen.getByRole("button", { name: "Guardar" }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    expect(api.lastCall("PUT /account/notifications/e-casa/payment_due").body).toEqual({
      enabled: false,
      days_before: [2, 7],
    });
    // El servidor los deja de mayor a menor.
    expect((days as HTMLInputElement).value).toBe("7, 2");

    api.on(
      "PUT /account/notifications/e-casa/payment_due",
      apiError(400, "validation_failed", "Revisa los datos marcados.", {
        fields: { days_before: "Los días de anticipación van de 1 a 15." },
      }),
    );
    fireEvent.change(days, { target: { value: "20" } });
    fireEvent.click(screen.getByRole("button", { name: "Guardar" }));
    expect(await screen.findByText("Los días de anticipación van de 1 a 15.")).toBeTruthy();
  });

  it("avisa qué quedó guardado", async () => {
    fakeApi({
      "GET /account/notifications": { body: { items: [prefOf()] } },
      "PUT /account/notifications/e-casa/payment_due": { body: prefOf({ days_before: [1] }) },
    });
    renderWithSession(<NotificationsSection />);

    fireEvent.change(await screen.findByLabelText("Días antes del límite (Casa)"), {
      target: { value: "1" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Guardar" }));
    expect(await screen.findByText("Avisos de pago de Casa: 1 día antes.")).toBeTruthy();
  });

  it("muestra a cada rol sus avisos y guarda las casillas al marcarlas", async () => {
    const api = fakeApi({
      "GET /account/notifications": {
        body: {
          items: [
            prefOf(),
            prefOf({ kind: "budget", days_before: [] }),
            prefOf({ kind: "recurring", days_before: [] }),
            prefOf({ kind: "weekly_summary", days_before: [] }),
            prefOf({ space_id: "e-negocio", space_name: "Negocio", role: "editor" }),
            prefOf({
              space_id: "e-negocio",
              space_name: "Negocio",
              role: "editor",
              kind: "budget",
              available: false,
              enabled: false,
              days_before: [],
            }),
            prefOf({
              space_id: "e-negocio",
              space_name: "Negocio",
              role: "editor",
              kind: "recurring",
              available: false,
              enabled: false,
              days_before: [],
            }),
            prefOf({
              space_id: "e-negocio",
              space_name: "Negocio",
              role: "editor",
              kind: "weekly_summary",
              enabled: false,
              days_before: [],
            }),
          ],
        },
      },
      "PUT /account/notifications/e-casa/weekly_summary": {
        body: prefOf({ kind: "weekly_summary", enabled: false, days_before: [] }),
      },
    });
    renderWithSession(<NotificationsSection />);

    const casa = within(
      (await screen.findByRole("heading", { name: "Casa · Titular" })).closest(
        "section",
      ) as HTMLElement,
    );
    const negocio = within(
      screen.getByRole("heading", { name: "Negocio · Editor" }).closest("section") as HTMLElement,
    );
    expect(casa.getAllByRole("checkbox")).toHaveLength(4);
    expect(negocio.getAllByRole("checkbox")).toHaveLength(2);
    expect(negocio.queryByText("Avisarme cuando un tope", { exact: false })).toBeNull();
    const weekly = negocio.getByRole("checkbox", {
      name: "Mandarme el resumen semanal los lunes por la mañana",
    }) as HTMLInputElement;
    expect(weekly.checked).toBe(false);

    fireEvent.click(
      casa.getByRole("checkbox", { name: "Mandarme el resumen semanal los lunes por la mañana" }),
    );
    expect(await screen.findByText("Resumen semanal de Casa: desactivado.")).toBeTruthy();
    expect(api.lastCall("PUT /account/notifications/e-casa/weekly_summary").body).toEqual({
      enabled: false,
      days_before: [],
    });

    // Si el servidor rechaza el cambio, la casilla vuelve a como estaba.
    api.on(
      "PUT /account/notifications/e-casa/budget",
      apiError(403, "forbidden", "No tienes permiso para hacer esto."),
    );
    const budget = casa.getByRole("checkbox", {
      name: "Avisarme cuando un tope llegue a su primer aviso y al 100 %",
    }) as HTMLInputElement;
    fireEvent.click(budget);
    expect(await casa.findByText("No tienes permiso para hacer esto.")).toBeTruthy();
    expect(budget.checked).toBe(true);
  });
});

import { fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { apiError, fakeApi } from "../test/fakeApi";
import { renderWithSession } from "../test/render";
import { RecoveryCodesList } from "./RecoveryCodesList";
import { TwoFactorSetup } from "./TwoFactorSetup";

/** Respuesta sintética del inicio de la activación. El PNG es de un solo píxel. */
const SETUP = {
  secret: "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP",
  uri: "otpauth://totp/Konto:ana@ejemplo.test?secret=JBSWY3DPEHPK3PXP",
  qr_png:
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=",
};

const CODES = ["aaaa-bbbb-cccc-dddd", "eeee-ffff-gggg-hhhh"];

describe("TwoFactorSetup", () => {
  it("recorre los tres pasos: contraseña, código de la app y códigos de recuperación", async () => {
    const api = fakeApi({
      "POST /account/2fa/setup": { body: SETUP },
      "POST /account/2fa/enable": { body: { recovery_codes: CODES } },
    });
    const onDone = vi.fn();
    renderWithSession(<TwoFactorSetup onDone={onDone} />);

    // Paso 1: confirmar la contraseña.
    fireEvent.change(screen.getByLabelText("Tu contraseña"), {
      target: { value: "una contraseña larga" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Continuar" }));

    // Paso 2: el código QR (como imagen incrustada) y la clave para escribirla a mano.
    const qr = await screen.findByRole("img", { name: /Código QR/ });
    expect(qr.getAttribute("src")).toBe(`data:image/png;base64,${SETUP.qr_png}`);
    expect(screen.getByText("JBSW Y3DP EHPK 3PXP JBSW Y3DP EHPK 3PXP")).toBeTruthy();
    expect(api.lastCall("POST /account/2fa/setup").body).toEqual({
      password: "una contraseña larga",
    });

    fireEvent.change(screen.getByLabelText(/Código de 6 dígitos/), {
      target: { value: " 123456 " },
    });
    fireEvent.click(screen.getByRole("button", { name: "Activar" }));

    // Paso 3: los códigos de recuperación, que solo se muestran esta vez.
    const list = await screen.findByRole("list", { name: "Códigos de recuperación" });
    expect(list.textContent).toBe(CODES.join(""));
    expect(api.lastCall("POST /account/2fa/enable").body).toEqual({ code: "123456" });
    expect(onDone).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Ya guardé mis códigos" }));
    expect(onDone).toHaveBeenCalledTimes(1);
  });

  it("una contraseña incorrecta se marca en su campo y no avanza", async () => {
    fakeApi({
      "POST /account/2fa/setup": apiError(
        400,
        "wrong_password",
        "La contraseña actual no es correcta.",
        { fields: { password: "La contraseña actual no es correcta." } },
      ),
    });
    renderWithSession(<TwoFactorSetup onDone={() => undefined} />);

    fireEvent.change(screen.getByLabelText("Tu contraseña"), { target: { value: "otra" } });
    fireEvent.click(screen.getByRole("button", { name: "Continuar" }));

    await screen.findByRole("alert");
    expect(screen.getByLabelText("Tu contraseña").getAttribute("aria-invalid")).toBe("true");
    expect(screen.queryByRole("img")).toBeNull();
  });

  it("si la cuenta se bloquea, la sesión se da por terminada con el motivo", async () => {
    fakeApi({
      "POST /account/2fa/setup": apiError(429, "account_locked", "Tu cuenta está bloqueada.", {
        retry_after: 900,
        session_closed: true,
      }),
    });
    const { context } = renderWithSession(<TwoFactorSetup onDone={() => undefined} />);

    fireEvent.change(screen.getByLabelText("Tu contraseña"), { target: { value: "otra" } });
    fireEvent.click(screen.getByRole("button", { name: "Continuar" }));

    await vi.waitFor(() => expect(context.end).toHaveBeenCalledWith("Tu cuenta está bloqueada."));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("si alguien bloqueó la cuenta desde fuera, avisa y conserva la sesión", async () => {
    fakeApi({
      "POST /account/2fa/setup": apiError(429, "account_locked", "Tu cuenta está bloqueada.", {
        retry_after: 900,
      }),
    });
    const { context } = renderWithSession(<TwoFactorSetup onDone={() => undefined} />);

    fireEvent.change(screen.getByLabelText("Tu contraseña"), {
      target: { value: "mi-contraseña" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Continuar" }));

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Tu cuenta está bloqueada.");
    expect(context.end).not.toHaveBeenCalled();
  });

  it("ofrece cancelar solo cuando quien lo usa lo permite", () => {
    fakeApi();
    const onCancel = vi.fn();
    const { unmount } = renderWithSession(
      <TwoFactorSetup
        onDone={() => undefined}
        onCancel={onCancel}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Cancelar" }));
    expect(onCancel).toHaveBeenCalledTimes(1);
    unmount();

    renderWithSession(<TwoFactorSetup onDone={() => undefined} />);
    expect(screen.queryByRole("button", { name: "Cancelar" })).toBeNull();
  });
});

describe("RecoveryCodesList", () => {
  afterEach(() => {
    Reflect.deleteProperty(navigator, "clipboard");
  });

  it("copia los códigos al portapapeles, uno por renglón", async () => {
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    renderWithSession(<RecoveryCodesList codes={CODES} />);

    fireEvent.click(screen.getByRole("button", { name: "Copiar códigos" }));

    expect(await screen.findByText("Códigos copiados.")).toBeTruthy();
    expect(writeText).toHaveBeenCalledWith(CODES.join("\n"));
  });

  it("si el navegador no deja copiar, pide copiarlos a mano", async () => {
    renderWithSession(<RecoveryCodesList codes={CODES} />);

    fireEvent.click(screen.getByRole("button", { name: "Copiar códigos" }));

    expect(await screen.findByText(/No se pudieron copiar/)).toBeTruthy();
  });
});

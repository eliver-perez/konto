// Pruebas de las utilidades pequeñas: clases CSS, token de enlaces, contraseñas, etiquetas,
// zonas horarias y ruta de regreso.

import { describe, expect, it } from "vitest";

import { returnPath, returnState } from "../routes/returnPath";
import { classNames } from "./classNames";
import { auditActionLabel, auditFieldLabel, auditValueLabel } from "./labels";
import { readLinkToken } from "./linkToken";
import { checkNewPassword, MIN_PASSWORD_LENGTH } from "./passwords";
import { DEFAULT_TIMEZONE, timezoneOptions } from "./timezones";

describe("classNames", () => {
  it("junta las clases que aplican y descarta las demás", () => {
    expect(classNames("field", false, null, undefined, "", "field--invalid")).toBe(
      "field field--invalid",
    );
    expect(classNames()).toBe("");
  });
});

describe("readLinkToken", () => {
  it("lee el token del fragmento del enlace", () => {
    expect(readLinkToken("#token=abc-DEF_123")).toBe("abc-DEF_123");
    expect(readLinkToken("token=abc")).toBe("abc");
  });

  it("sin token devuelve una cadena vacía", () => {
    expect(readLinkToken("")).toBe("");
    expect(readLinkToken("#otra=cosa")).toBe("");
  });
});

describe("checkNewPassword", () => {
  const good = "a".repeat(MIN_PASSWORD_LENGTH);

  it("acepta una contraseña del largo mínimo escrita igual dos veces", () => {
    expect(checkNewPassword(good, good)).toEqual({});
  });

  it("marca la contraseña corta en el campo indicado", () => {
    const problems = checkNewPassword("corta", "corta", "new_password");
    expect(Object.keys(problems)).toEqual(["new_password"]);
  });

  it("marca la confirmación cuando no coincide", () => {
    expect(Object.keys(checkNewPassword(good, `${good}x`))).toEqual(["confirmation"]);
  });

  it("cuenta caracteres, no unidades de codificación", () => {
    // Nueve emojis son nueve caracteres aunque ocupen dieciocho unidades UTF-16.
    const emojis = "😀".repeat(MIN_PASSWORD_LENGTH - 1);
    expect(Object.keys(checkNewPassword(emojis, emojis))).toEqual(["password"]);
  });

  it("no recorta espacios: en una contraseña cuentan", () => {
    const spaced = ` ${"b".repeat(MIN_PASSWORD_LENGTH - 2)} `;
    expect(checkNewPassword(spaced, spaced)).toEqual({});
  });
});

describe("etiquetas de la bitácora", () => {
  it("describe en español las acciones conocidas", () => {
    expect(auditActionLabel("auth.login")).toBe("Inicio de sesión");
    expect(auditActionLabel("client.suspended")).toBe("Cliente suspendido");
  });

  it("deja el código tal cual si no conoce la acción o el campo", () => {
    expect(auditActionLabel("algo.nuevo")).toBe("algo.nuevo");
    expect(auditFieldLabel("campo_nuevo")).toBe("campo_nuevo");
    expect(auditFieldLabel("max_extra_users")).toBe("Usuarios adicionales");
  });

  it("traduce los valores que el servidor guarda como claves, según el campo", () => {
    expect(auditValueLabel("method", "trusted_device")).toBe("dispositivo recordado");
    expect(auditValueLabel("via", "console")).toBe("consola del servidor");
    expect(auditValueLabel("reason", "client_suspended")).toBe("cliente suspendido");
    expect(auditValueLabel("status", "disabled")).toBe("desactivado");
    // El mismo texto en otro campo no se toca: un nombre puede ser «password».
    expect(auditValueLabel("name", "password")).toBe("password");
    expect(auditValueLabel("method", "algo_nuevo")).toBe("algo_nuevo");
  });
});

describe("timezoneOptions", () => {
  it("ofrece las zonas de México, con la de omisión entre ellas", () => {
    const values = timezoneOptions(DEFAULT_TIMEZONE).map((zone) => zone.value);
    expect(values).toContain(DEFAULT_TIMEZONE);
    expect(values).toContain("America/Tijuana");
  });

  it("conserva la zona actual del cliente aunque no esté en la lista", () => {
    const options = timezoneOptions("Europe/Madrid");
    expect(options[0]).toEqual({ value: "Europe/Madrid", label: "Europe/Madrid" });
    expect(options.length).toBe(timezoneOptions(DEFAULT_TIMEZONE).length + 1);
  });
});

describe("returnPath", () => {
  it("devuelve la ruta interna que se guardó", () => {
    expect(returnPath(returnState("/cuenta"))).toBe("/cuenta");
    expect(returnPath(returnState("/admin/usuarios?q=ana"))).toBe("/admin/usuarios?q=ana");
  });

  it("solo acepta rutas internas de la aplicación", () => {
    expect(returnPath(null)).toBe("/");
    expect(returnPath(undefined)).toBe("/");
    expect(returnPath("texto")).toBe("/");
    expect(returnPath({ from: 42 })).toBe("/");
    expect(returnPath({ from: "https://ejemplo.test/" })).toBe("/");
    expect(returnPath({ from: "//ejemplo.test/" })).toBe("/");
  });
});

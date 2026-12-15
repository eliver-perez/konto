// Pruebas de las utilidades pequeñas: clases CSS, token de enlaces, contraseñas, etiquetas,
// zonas horarias, ruta de regreso, importes escritos por el usuario y meses.

import { describe, expect, it } from "vitest";

import { returnPath, returnState } from "../routes/returnPath";
import { transactionOf } from "../test/ledgerFixtures";
import { classNames } from "./classNames";
import { formatMonth, monthOf, monthRange, shiftMonth, todayInZone } from "./dates";
import { centsToInput, formatRate, parseAmount } from "./format";
import { auditActionLabel, auditFieldLabel, auditValueLabel } from "./labels";
import { readLinkToken } from "./linkToken";
import {
  activeFilters,
  filterParams,
  movementsListPath,
  movementTitle,
  readFilter,
  signedAmount,
} from "./movements";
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

  it("nombra los campos de una transferencia y la clase de cuentas y transferencias", () => {
    expect(auditFieldLabel("to_account_id")).toBe("Entra a");
    expect(auditFieldLabel("kind")).toBe("Clase");
    expect(auditValueLabel("kind", "card_payment")).toBe("pago de tarjeta");
    expect(auditValueLabel("kind", "credit_card")).toBe("tarjeta de crédito");
    expect(auditValueLabel("kind", "income")).toBe("ingreso");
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

describe("importes escritos por el usuario", () => {
  it("lee importes con comas, signo de pesos y hasta dos decimales", () => {
    expect(parseAmount("1,234.5")).toBe(123450);
    expect(parseAmount(" $245 ")).toBe(24500);
    expect(parseAmount("0.07")).toBe(7);
    expect(parseAmount("12.345")).toBeNull();
    expect(parseAmount("doce")).toBeNull();
    expect(parseAmount("")).toBeNull();
    expect(parseAmount("-50")).toBeNull();
    expect(parseAmount("-50.25", true)).toBe(-5025);
  });

  it("distingue la coma de miles de la coma decimal y rechaza las dudosas", () => {
    expect(parseAmount("12,345.50")).toBe(1234550);
    expect(parseAmount("1,234")).toBe(123400);
    expect(parseAmount("245,50")).toBe(24550);
    expect(parseAmount("245,5")).toBe(24550);
    expect(parseAmount("12,34,56")).toBeNull();
    expect(parseAmount("1,2345")).toBeNull();
  });

  it("escribe centavos para un campo", () => {
    expect(centsToInput(24550)).toBe("245.50");
    expect(centsToInput(-5)).toBe("-0.05");
    expect(centsToInput(null)).toBe("");
  });

  it("escribe el tipo de cambio sin los ceros que sobran", () => {
    expect(formatRate("17.250000")).toBe("17.25");
    expect(formatRate("20.000000")).toBe("20.00");
    expect(formatRate("0.054321")).toBe("0.054321");
    expect(formatRate("algo")).toBe("algo");
  });
});

describe("días y meses del espacio", () => {
  it("calcula hoy en la zona del espacio", () => {
    // 05:30 UTC del 15 de diciembre todavía es 14 de diciembre en Monterrey.
    const now = new Date("2026-12-15T05:30:00Z");
    expect(todayInZone("America/Monterrey", now)).toBe("2026-12-14");
    expect(todayInZone("UTC", now)).toBe("2026-12-15");
  });

  it("formatea y recorre meses", () => {
    expect(formatMonth("2026-12")).toBe("diciembre 2026");
    expect(shiftMonth("2026-12", 1)).toBe("2027-01");
    expect(shiftMonth("2026-01", -1)).toBe("2025-12");
    expect(monthOf("2026-12-14")).toBe("2026-12");
    expect(monthRange("2027-02")).toEqual({ from: "2027-02-01", to: "2027-02-28" });
  });
});

describe("movimientos", () => {
  it("el detalle regresa a la lista con los filtros con que se abrió", () => {
    expect(movementsListPath({ listSearch: "type=expense" })).toBe("/movimientos?type=expense");
    expect(movementsListPath({ listSearch: "" })).toBe("/movimientos");
    expect(movementsListPath(null)).toBe("/movimientos");
    expect(movementsListPath("otra cosa")).toBe("/movimientos");
  });

  it("los filtros van y vienen de la dirección, sin los vacíos", () => {
    const filter = readFilter(new URLSearchParams("account_id=a-nomina&status=to_identify&x=1"));
    expect(filter.account_id).toBe("a-nomina");
    expect(filter.status).toBe("to_identify");
    expect(filter.q).toBe("");
    expect(filterParams(filter).toString()).toBe("account_id=a-nomina&status=to_identify");
  });

  it("describe los filtros activos con nombres, sin la búsqueda", () => {
    const filter = readFilter(
      new URLSearchParams("q=oxxo&from=2026-12-01&account_id=a-nomina&is_business=true"),
    );
    const names = new Map([["a-nomina", "Nómina"]]);
    expect(activeFilters(filter, names).map((item) => item.label)).toEqual([
      "Desde 01 dic 2026",
      "Nómina",
      "Negocio",
    ]);
  });

  it("el título de un movimiento sin descripción dice lo que es", () => {
    expect(movementTitle(transactionOf())).toBe("OXXO SUC 123");
    expect(movementTitle(transactionOf({ description: "", type: "adjustment" }))).toBe(
      "Ajuste de saldo",
    );
    const leg = transactionOf({
      description: "",
      type: "transfer",
      direction: "in",
      transfer_id: "tr-1",
      transfer_kind: "cash_withdrawal",
      counterpart_account_name: "Nómina",
    });
    expect(movementTitle(leg)).toBe("Retiro de efectivo de Nómina");
  });

  it("el importe lleva signo según entre o salga", () => {
    expect(signedAmount(transactionOf())).toBe(-15_050);
    expect(signedAmount(transactionOf({ direction: "in" }))).toBe(15_050);
  });
});

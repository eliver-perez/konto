import { describe, expect, it } from "vitest";

import { formatCount, formatMoney } from "./format";

describe("formatMoney", () => {
  it("escribe los importes al estilo es-MX a partir de centavos", () => {
    expect(formatMoney(123456)).toBe("$1,234.56");
    expect(formatMoney(0)).toBe("$0.00");
    expect(formatMoney(5)).toBe("$0.05");
    expect(formatMoney(99)).toBe("$0.99");
    expect(formatMoney(100)).toBe("$1.00");
    expect(formatMoney(99999)).toBe("$999.99");
    expect(formatMoney(100000)).toBe("$1,000.00");
    expect(formatMoney(100000000)).toBe("$1,000,000.00");
    expect(formatMoney(123456789012)).toBe("$1,234,567,890.12");
  });

  it("pone el signo antes del símbolo en los importes negativos", () => {
    expect(formatMoney(-123456)).toBe("-$1,234.56");
    expect(formatMoney(-1)).toBe("-$0.01");
    expect(formatMoney(-0)).toBe("$0.00");
  });

  it("muestra la moneda solo cuando no es la del espacio", () => {
    expect(formatMoney(4500, "MXN")).toBe("$45.00");
    expect(formatMoney(4500, "USD")).toBe("US$45.00");
    expect(formatMoney(-4500, "USD")).toBe("-US$45.00");
    expect(formatMoney(4500, "USD", "USD")).toBe("$45.00");
    expect(formatMoney(4500, "MXN", "USD")).toBe("MX$45.00");
    expect(formatMoney(4500, "EUR")).toBe("€45.00");
  });

  it("usa el código de la moneda cuando no tiene un símbolo conocido", () => {
    expect(formatMoney(4500, "JPY")).toBe("JPY 45.00");
  });

  it("no inventa un importe con valores que no son números", () => {
    expect(formatMoney(Number.NaN)).toBe("—");
    expect(formatMoney(Number.POSITIVE_INFINITY)).toBe("—");
  });
});

describe("formatCount", () => {
  it("separa los miles", () => {
    expect(formatCount(0)).toBe("0");
    expect(formatCount(999)).toBe("999");
    expect(formatCount(12345)).toBe("12,345");
    expect(formatCount(-1234567)).toBe("-1,234,567");
  });
});

import { describe, expect, it } from "vitest";

import { formatDate, formatDateTime, formatInstantDay, startOfLocalDay } from "./dates";

describe("formatDate", () => {
  it("escribe los días del calendario al estilo es-MX", () => {
    expect(formatDate("2026-12-09")).toBe("09 dic 2026");
    expect(formatDate("2026-01-31")).toBe("31 ene 2026");
    expect(formatDate("2027-09-01")).toBe("01 sep 2027");
  });

  it("no convierte el día a otra zona horaria", () => {
    // Un día es el que dice el banco: no tiene hora y no debe recorrerse.
    expect(formatDate("2026-01-01")).toBe("01 ene 2026");
    expect(formatDate("2026-12-31")).toBe("31 dic 2026");
  });

  it("muestra una raya cuando no hay un día válido", () => {
    expect(formatDate("")).toBe("—");
    expect(formatDate(null)).toBe("—");
    expect(formatDate(undefined)).toBe("—");
    expect(formatDate("2026-13-01")).toBe("—");
    expect(formatDate("09/12/2026")).toBe("—");
  });
});

describe("formatDateTime", () => {
  it("muestra el instante en la zona horaria indicada", () => {
    expect(formatDateTime("2026-12-09T20:05:00Z", "America/Monterrey")).toBe("09 dic 2026, 14:05");
    expect(formatDateTime("2026-12-09T20:05:00Z", "UTC")).toBe("09 dic 2026, 20:05");
  });

  it("cambia de día cuando la zona lo pide", () => {
    expect(formatDateTime("2026-12-10T03:30:00Z", "America/Monterrey")).toBe("09 dic 2026, 21:30");
    expect(formatInstantDay("2026-12-10T03:30:00Z", "America/Monterrey")).toBe("09 dic 2026");
  });

  it("escribe la medianoche como 00:00", () => {
    expect(formatDateTime("2026-12-10T06:00:00Z", "America/Monterrey")).toBe("10 dic 2026, 00:00");
  });

  it("acepta los instantes con muchos decimales y con desfase que manda el servidor", () => {
    expect(formatDateTime("2026-12-09T20:05:00.123456789Z", "UTC")).toBe("09 dic 2026, 20:05");
    expect(formatDateTime("2026-12-09T14:05:00.123456-06:00", "UTC")).toBe("09 dic 2026, 20:05");
  });

  it("muestra una raya cuando no hay un instante válido", () => {
    expect(formatDateTime(null)).toBe("—");
    expect(formatDateTime("")).toBe("—");
    expect(formatDateTime("no es una fecha")).toBe("—");
    expect(formatInstantDay(undefined)).toBe("—");
  });

  it("usa la zona del navegador si no conoce la que se pide", () => {
    expect(formatDateTime("2026-12-09T20:05:00Z", "Marte/Olimpo")).toBe(
      formatDateTime("2026-12-09T20:05:00Z"),
    );
  });
});

describe("startOfLocalDay", () => {
  it("devuelve el instante en que empieza el día en la zona del navegador", () => {
    const start = new Date(startOfLocalDay("2026-12-09"));
    expect(start.getFullYear()).toBe(2026);
    expect(start.getMonth()).toBe(11);
    expect(start.getDate()).toBe(9);
    expect(start.getHours()).toBe(0);
    expect(start.getMinutes()).toBe(0);
  });

  it("con un día de más da el límite final de un rango, también al cambiar de mes y de año", () => {
    const end = new Date(startOfLocalDay("2026-12-31", 1));
    expect(end.getFullYear()).toBe(2027);
    expect(end.getMonth()).toBe(0);
    expect(end.getDate()).toBe(1);
    expect(end.getHours()).toBe(0);
  });

  it("entrega el instante en formato RFC 3339", () => {
    expect(startOfLocalDay("2026-12-09")).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/);
  });

  it("sin un día válido no filtra", () => {
    expect(startOfLocalDay("")).toBe("");
    expect(startOfLocalDay("ayer")).toBe("");
    expect(startOfLocalDay("2026-02-40")).toBe("");
  });
});

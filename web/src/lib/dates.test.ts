import { describe, expect, it } from "vitest";

import {
  formatDate,
  formatDateTime,
  formatInstantDay,
  startOfDayInZone,
  startOfLocalDay,
} from "./dates";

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

describe("startOfDayInZone", () => {
  it("devuelve el instante en que empieza el día en la zona del espacio", () => {
    // Monterrey va seis horas detrás de UTC todo el año.
    expect(startOfDayInZone("2026-12-09", "America/Monterrey")).toBe("2026-12-09T06:00:00.000Z");
    expect(startOfDayInZone("2026-07-01", "America/Monterrey")).toBe("2026-07-01T06:00:00.000Z");
    expect(startOfDayInZone("2026-12-09", "UTC")).toBe("2026-12-09T00:00:00.000Z");
  });

  it("no depende de la zona del navegador: el mismo día empieza distinto en cada zona", () => {
    expect(startOfDayInZone("2026-12-09", "America/Cancun")).toBe("2026-12-09T05:00:00.000Z");
    expect(startOfDayInZone("2026-12-09", "America/Tijuana")).toBe("2026-12-09T08:00:00.000Z");
  });

  it("sigue el horario de verano de las zonas que lo tienen", () => {
    // Tijuana cambia de horario con Estados Unidos: en julio va siete horas detrás de UTC.
    expect(startOfDayInZone("2026-07-01", "America/Tijuana")).toBe("2026-07-01T07:00:00.000Z");
    // El día del cambio (8 de marzo de 2026) empieza con el horario de invierno y el
    // siguiente ya con el de verano.
    expect(startOfDayInZone("2026-03-08", "America/Tijuana")).toBe("2026-03-08T08:00:00.000Z");
    expect(startOfDayInZone("2026-03-08", "America/Tijuana", 1)).toBe("2026-03-09T07:00:00.000Z");
  });

  it("con un día de más da el límite final de un rango, también al cambiar de año", () => {
    expect(startOfDayInZone("2026-12-31", "America/Monterrey", 1)).toBe("2027-01-01T06:00:00.000Z");
  });

  it("el día que muestra formatDateTime es el mismo que se pidió", () => {
    const start = startOfDayInZone("2026-12-09", "America/Hermosillo");
    expect(formatDateTime(start, "America/Hermosillo")).toBe("09 dic 2026, 00:00");
  });

  it("sin un día válido no filtra", () => {
    expect(startOfDayInZone("", "America/Monterrey")).toBe("");
    expect(startOfDayInZone("ayer", "America/Monterrey")).toBe("");
  });

  it("usa la zona del navegador si no conoce la que se pide", () => {
    expect(startOfDayInZone("2026-12-09", "Marte/Olimpo")).toBe(startOfLocalDay("2026-12-09"));
  });
});

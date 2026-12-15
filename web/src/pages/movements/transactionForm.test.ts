// Pruebas de la lectura del formulario de captura completa: qué se manda en el alta y en la
// edición, y los importes que se rechazan sin ir al servidor.

import { describe, expect, it } from "vitest";

import { accountOf, cardOf, transactionOf } from "../../test/ledgerFixtures";
import { impliedRate, initialForm, readForm } from "./transactionForm";

const DEFAULTS = { accountId: "a-nomina", date: "2026-12-14" };

describe("formulario de movimiento", () => {
  it("en el alta deja vacío lo que proponen las reglas y marca el origen", () => {
    const form = { ...initialForm(undefined, DEFAULTS), amount: "245.5" };
    const reading = readForm(form, accountOf(), false);
    expect(reading.problems).toBeNull();
    expect(reading.input).toMatchObject({
      type: "expense",
      account_id: "a-nomina",
      date: "2026-12-14",
      amount_cents: 24_550,
      category_id: "",
      person_id: "",
      source: "manual",
    });
    expect(reading.input).not.toHaveProperty("is_business");
  });

  it("en la edición manda todo lo que tenía, sin origen", () => {
    const transaction = transactionOf({
      original_currency: "USD",
      original_amount_cents: 1_000,
      account_id: "a-oro",
      plastic_id: "pl-ana",
      is_business: true,
    });
    const form = initialForm(transaction, DEFAULTS);
    const reading = readForm(form, cardOf(), true);
    expect(reading.input).toEqual({
      type: "expense",
      account_id: "a-oro",
      date: "2026-12-12",
      description: "OXXO SUC 123",
      notes: "",
      amount_cents: 15_050,
      currency: "USD",
      original_amount_cents: 1_000,
      category_id: "c-super",
      person_id: "p-ana",
      plastic_id: "pl-ana",
      income_source_id: "",
      is_business: true,
    });
  });

  it("el plástico solo va en tarjetas y la fuente solo en ingresos", () => {
    const form = {
      ...initialForm(undefined, DEFAULTS),
      amount: "10",
      plasticId: "pl-ana",
      incomeSourceId: "s-sueldo",
    };
    const reading = readForm(form, accountOf(), false);
    expect(reading.input?.plastic_id).toBe("");
    expect(reading.input?.income_source_id).toBe("");
  });

  it("rechaza importes ilegibles o en cero, y el original si la moneda es otra", () => {
    const form = { ...initialForm(undefined, DEFAULTS), amount: "0", currency: "USD" };
    const reading = readForm(form, accountOf(), false);
    expect(reading.problems).toEqual({
      amount_cents: "Escribe un importe mayor que cero, como 245.50.",
      original_amount_cents: "Escribe el importe en USD.",
    });
  });

  it("la moneda de la cuenta no cuenta como otra moneda", () => {
    const form = { ...initialForm(undefined, DEFAULTS), amount: "10", currency: "MXN" };
    const reading = readForm(form, accountOf(), false);
    expect(reading.input?.currency).toBe("");
    expect(reading.input).not.toHaveProperty("original_amount_cents");
  });

  it("calcula el tipo de cambio de los dos importes", () => {
    const form = { ...initialForm(undefined, DEFAULTS), amount: "172.50", originalAmount: "10" };
    expect(impliedRate(form)).toBe("17.2500");
    expect(impliedRate({ ...form, originalAmount: "" })).toBeNull();
  });
});

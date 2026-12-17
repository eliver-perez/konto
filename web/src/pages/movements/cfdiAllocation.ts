// Cálculos del reparto de un movimiento entre facturas (paso 3 del prompt de la etapa 8, D-079):
// las filas del formulario, la parte que Konto propone al agregar una factura, la lectura de lo
// escrito y los totales. El servidor revisa otra vez los topes al guardar.

import type {
  CfdiAllocation,
  CfdiAllocationInvoice,
  CfdiAllocationLink,
} from "../../lib/cfdiTypes";
import { centsToInput, parseAmount } from "../../lib/format";

/** Una factura elegida en el formulario del reparto, con sus importes como texto. */
export interface AllocationRow {
  documentId: string;
  label: string;
  counterpart: string;
  issueDate: string;
  /** Moneda de la factura. */
  currency: string;
  /** Lo más que se le puede aplicar desde este movimiento, en su moneda. */
  availableCents: number;
  /** Unidades de la factura por una de la cuenta; null si Konto no la sabe. */
  rate: string | null;
  /** Lo aplicado a la factura (en su moneda) y lo que toma del movimiento (en la de la cuenta). */
  applied: string;
  taken: string;
}

/** Arma la fila de una factura con los importes dados (en centavos). */
export function rowOf(
  invoice: CfdiAllocationInvoice,
  applied: number,
  taken: number,
): AllocationRow {
  return {
    documentId: invoice.document.id,
    label: invoice.label,
    counterpart: invoice.counterpart,
    issueDate: invoice.document.issue_date,
    currency: invoice.document.currency,
    availableCents: invoice.available_cents,
    rate: invoice.rate,
    applied: applied > 0 ? centsToInput(applied) : "",
    taken: taken > 0 ? centsToInput(taken) : "",
  };
}

/** Las filas de las facturas elegidas de un reparto, con sus importes (guardados o propuestos). */
export function rowsFrom(allocation: CfdiAllocation): AllocationRow[] {
  return allocation.invoices
    .filter((invoice) => invoice.selected)
    .map((invoice) => rowOf(invoice, invoice.applied_cents, invoice.transaction_cents));
}

/** Dice si la factura de una fila está en la moneda de la cuenta: entonces basta un importe. */
export function sameCurrency(row: AllocationRow, accountCurrency: string): boolean {
  return row.currency === accountCurrency;
}

/** Lo que se toma del movimiento para aplicar applied a la factura, con su equivalencia. */
export function takenFor(applied: number, rate: string | null): number | null {
  const value = rate === null ? NaN : Number(rate);
  if (!Number.isFinite(value) || value <= 0) {
    return null;
  }
  return Math.round(applied / value);
}

/** Lo que toma del movimiento una fila, en centavos de la cuenta (null si no se lee). */
function takenOf(row: AllocationRow, accountCurrency: string): number | null {
  return parseAmount(sameCurrency(row, accountCurrency) ? row.applied : row.taken);
}

/**
 * La parte que Konto propone al agregar una factura al reparto: lo más que cabe en su saldo y en lo
 * que le queda al movimiento, como lo propone el servidor. Sin equivalencia, vacía.
 */
export function proposeRow(
  invoice: CfdiAllocationInvoice,
  remaining: number,
  accountCurrency: string,
): AllocationRow {
  const available = invoice.available_cents;
  if (remaining <= 0 || available <= 0) {
    return rowOf(invoice, 0, 0);
  }
  if (invoice.document.currency === accountCurrency) {
    const cents = Math.min(available, remaining);
    return rowOf(invoice, cents, cents);
  }
  const rate = invoice.rate === null ? NaN : Number(invoice.rate);
  if (!Number.isFinite(rate) || rate <= 0) {
    return rowOf(invoice, 0, 0);
  }
  const fits = Math.round(remaining * rate);
  if (fits >= available) {
    return rowOf(
      invoice,
      available,
      Math.min(remaining, Math.max(Math.round(available / rate), 1)),
    );
  }
  return rowOf(invoice, fits, remaining);
}

/** Lo repartido entre las filas, en centavos de la cuenta; lo que no se lee cuenta cero. */
export function rowsTaken(rows: ReadonlyArray<AllocationRow>, accountCurrency: string): number {
  return rows.reduce((sum, row) => sum + (takenOf(row, accountCurrency) ?? 0), 0);
}

/**
 * Lee las filas para guardarlas: cada una con sus dos importes en centavos. Los problemas van por
 * campo con el mismo nombre que usa el servidor (links.N.applied_cents).
 */
export function readRows(
  rows: ReadonlyArray<AllocationRow>,
  accountCurrency: string,
): { links: CfdiAllocationLink[]; errors: Record<string, string> } {
  const links: CfdiAllocationLink[] = [];
  const errors: Record<string, string> = {};
  rows.forEach((row, index) => {
    const applied = parseAmount(row.applied);
    const taken = takenOf(row, accountCurrency);
    if (applied === null || applied <= 0) {
      errors[`links.${index}.applied_cents`] = "Escribe un importe mayor que cero.";
    }
    if (!sameCurrency(row, accountCurrency) && (taken === null || taken <= 0)) {
      errors[`links.${index}.transaction_cents`] = "Escribe un importe mayor que cero.";
    }
    if (applied !== null && taken !== null) {
      links.push({ document_id: row.documentId, applied_cents: applied, transaction_cents: taken });
    }
  });
  return { links, errors };
}

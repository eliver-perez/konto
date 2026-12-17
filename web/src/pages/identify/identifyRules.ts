// Reglas de la bandeja «Por identificar» que el frontend necesita para armar los formularios.
// Son las mismas que aplica el servidor (internal/ledger/identify.go); quien decide es él.

import type { CategoryKind, Transaction } from "../../lib/ledgerTypes";

/**
 * Dice si el movimiento lleva categoría: los gastos, los ingresos y las devoluciones. Los pagos
 * de tarjeta solo necesitan la persona.
 */
export function takesCategory(transaction: Transaction): boolean {
  return (
    transaction.type === "expense" || transaction.type === "income" || transaction.type === "refund"
  );
}

/** Clase de categoría del movimiento: de ingreso un ingreso, de gasto lo demás. */
export function categoryKindOf(transaction: Transaction): CategoryKind {
  return transaction.type === "income" ? "income" : "expense";
}

/** Lo que le falta a un movimiento para quedar confirmado, para mostrarlo en la lista. */
export function missingText(transaction: Transaction, uncategorizedId: string): string {
  const noCategory =
    takesCategory(transaction) &&
    (transaction.category_id === null || transaction.category_id === uncategorizedId);
  const noPerson = transaction.person_id === null;
  if (noCategory && noPerson) {
    return "Falta categoría y persona";
  }
  if (noCategory) {
    return "Falta categoría";
  }
  if (noPerson) {
    return "Falta persona";
  }
  return "";
}

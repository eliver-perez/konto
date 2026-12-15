// Opciones de las listas desplegables de finanzas. Solo ofrecen lo que está en uso, más lo
// que el registro ya tiene (keep), para que editar algo no pierda una cuenta o una categoría
// que se archivó después; el servidor acepta esos valores «conservados» (D-038).

import type { SelectOption } from "../components/SelectField";
import { ACCOUNT_KIND_LABELS } from "./ledgerLabels";
import type { Account, Category, CategoryKind, IncomeSource } from "./ledgerTypes";
import type { Person } from "./types";

/** Dice si un elemento se ofrece: está en uso o es el que el registro ya tiene. */
function offered(item: { id: string; archived_at: string | null }, keep: string): boolean {
  return item.archived_at === null || item.id === keep;
}

/** Nombre de una cuenta para las listas: «Oro · Tarjeta de crédito · 1234». */
export function accountLabel(account: Account): string {
  const parts = [account.name];
  if (account.bank_name !== "" && account.bank_name !== account.name) {
    parts.push(account.bank_name);
  }
  if (account.last4 !== null && account.last4 !== "") {
    parts.push(`•••• ${account.last4}`);
  }
  return parts.join(" · ");
}

/** Opciones de cuenta, en el orden del servidor (por nombre). */
export function accountOptions(
  accounts: ReadonlyArray<Account>,
  keep = "",
  filter: (account: Account) => boolean = () => true,
): SelectOption<string>[] {
  return accounts
    .filter((account) => offered(account, keep) && filter(account))
    .map((account) => ({
      value: account.id,
      label: `${accountLabel(account)} (${ACCOUNT_KIND_LABELS[account.kind].toLowerCase()})`,
    }));
}

/**
 * Categorías de un tipo ordenadas como árbol: cada categoría principal seguida de sus
 * subcategorías, cada grupo en su orden de configuración.
 */
export function categoryTree(categories: ReadonlyArray<Category>, kind: CategoryKind): Category[] {
  const ofKind = categories.filter((category) => category.kind === kind);
  const byOrder = (left: Category, right: Category) =>
    left.sort_order - right.sort_order || left.name.localeCompare(right.name, "es");
  const tree: Category[] = [];
  for (const parent of ofKind.filter((category) => category.parent_id === null).sort(byOrder)) {
    tree.push(parent);
    tree.push(...ofKind.filter((category) => category.parent_id === parent.id).sort(byOrder));
  }
  return tree;
}

/** Nombre de una categoría con su madre: «Comida › Restaurantes». */
export function categoryPath(categories: ReadonlyArray<Category>, category: Category): string {
  if (category.parent_id === null) {
    return category.name;
  }
  const parent = categories.find((item) => item.id === category.parent_id);
  return parent === undefined ? category.name : `${parent.name} › ${category.name}`;
}

/** Opciones de categoría de un tipo, como árbol y con el nombre de la madre. */
export function categoryOptions(
  categories: ReadonlyArray<Category>,
  kind: CategoryKind,
  keep = "",
): SelectOption<string>[] {
  return categoryTree(categories, kind)
    .filter((category) => offered(category, keep))
    .map((category) => ({ value: category.id, label: categoryPath(categories, category) }));
}

/**
 * Opciones de categoría de los dos tipos: primero las de gasto y luego las de ingreso, marcadas
 * así. Las usan las reglas, que pueden proponer de ambas, y el filtro de la lista.
 */
export function anyCategoryOptions(
  categories: ReadonlyArray<Category>,
  keep = "",
): SelectOption<string>[] {
  return [
    ...categoryOptions(categories, "expense", keep),
    ...categoryOptions(categories, "income", keep).map((option) => ({
      value: option.value,
      label: `${option.label} (ingreso)`,
    })),
  ];
}

/** Opciones de persona. */
export function personOptions(people: ReadonlyArray<Person>, keep = ""): SelectOption<string>[] {
  return people
    .filter((person) => offered(person, keep))
    .map((person) => ({ value: person.id, label: person.name }));
}

/** Opciones de fuente de ingreso. */
export function sourceOptions(
  sources: ReadonlyArray<IncomeSource>,
  keep = "",
): SelectOption<string>[] {
  return sources
    .filter((source) => offered(source, keep))
    .map((source) => ({ value: source.id, label: source.name }));
}

/**
 * Nombres de cuentas, categorías, personas y fuentes por su identificador, para escribir la
 * historia de un movimiento (AuditChanges).
 */
export function ledgerNames(lists: {
  accounts: ReadonlyArray<Account>;
  categories: ReadonlyArray<Category>;
  people: ReadonlyArray<Person>;
  sources: ReadonlyArray<IncomeSource>;
}): Map<string, string> {
  const names = new Map<string, string>();
  for (const account of lists.accounts) {
    names.set(account.id, account.name);
    for (const plastic of account.plastics ?? []) {
      names.set(
        plastic.id,
        `${plastic.person_name}${plastic.last4 ? ` •••• ${plastic.last4}` : ""}`,
      );
    }
  }
  for (const category of lists.categories) {
    names.set(category.id, categoryPath(lists.categories, category));
  }
  for (const person of lists.people) {
    names.set(person.id, person.name);
  }
  for (const source of lists.sources) {
    names.set(source.id, source.name);
  }
  return names;
}

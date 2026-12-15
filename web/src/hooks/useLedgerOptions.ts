import { useCallback } from "react";

import { listPeople } from "../lib/endpoints";
import {
  fetchCatalog,
  listAccounts,
  listCategories,
  listIncomeSources,
} from "../lib/ledgerEndpoints";
import type { Account, Bank, Category, Currency, IncomeSource } from "../lib/ledgerTypes";
import type { Person } from "../lib/types";
import { type LoadState, useLoad } from "./useLoad";

/** Listas del espacio que ofrecen los formularios de finanzas. */
export interface LedgerOptions {
  accounts: Account[];
  categories: Category[];
  people: Person[];
  sources: IncomeSource[];
  /** Monedas del catálogo, también las inactivas (un movimiento puede conservar una). */
  currencies: Currency[];
  /** Bancos del catálogo, también los inactivos (una cuenta puede conservar uno). */
  banks: Bank[];
}

/** Pide al mismo tiempo las listas que usan los formularios de un espacio. */
async function loadOptions(spaceId: string): Promise<LedgerOptions> {
  const [accounts, categories, people, sources, catalog] = await Promise.all([
    listAccounts(spaceId),
    listCategories(spaceId),
    listPeople(spaceId),
    listIncomeSources(spaceId),
    fetchCatalog(),
  ]);
  return {
    accounts: accounts.items,
    categories: categories.items,
    people: people.items,
    sources: sources.items,
    currencies: catalog.currencies,
    banks: catalog.banks,
  };
}

/**
 * Carga las cuentas, categorías, personas, fuentes de ingreso, monedas y bancos de un espacio, para
 * las listas de los formularios de movimientos y de configuración. Todas las ve cualquier
 * miembro del espacio.
 */
export function useLedgerOptions(spaceId: string): LoadState<LedgerOptions> {
  const load = useCallback(() => loadOptions(spaceId), [spaceId]);
  return useLoad(load);
}

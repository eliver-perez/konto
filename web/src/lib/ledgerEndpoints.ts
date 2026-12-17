// Una función por cada operación de finanzas de la API (etapa 3): catálogo, cuentas y
// tarjetas, categorías, movimientos, transferencias, tipos de cambio, reglas, ingresos,
// saldos y tablero. Como en endpoints.ts, las pantallas llaman a estas funciones y nunca
// arman las rutas a mano. El contrato está en internal/httpapi/routes.go.

import { queryString, request } from "./api";
import type {
  Account,
  AccountFields,
  AccountInput,
  Balance,
  BalanceCheck,
  BalanceCheckInput,
  Bank,
  BankInput,
  CardCreditInput,
  CardDetail,
  CardPeriod,
  CardPeriodInput,
  CardSummary,
  Catalog,
  Category,
  CategoryFields,
  CategoryKind,
  Commitments,
  Currency,
  CurrencyInput,
  Dashboard,
  DashboardQuery,
  ExchangeRate,
  IdentifyBatch,
  IdentifyInput,
  IdentifyResult,
  IncomeMonth,
  IncomeSource,
  IncomeSourceInput,
  IncomeSuggestion,
  InstallmentPlan,
  InstallmentPlanInput,
  Plastic,
  PlasticFields,
  PlasticInput,
  Rule,
  RuleInput,
  RuleTest,
  Transaction,
  TransactionDetail,
  TransactionFilter,
  TransactionInput,
  Transfer,
  TransferInput,
} from "./ledgerTypes";
import type { ItemList, Page } from "./types";

/** Escribe un identificador dentro de una ruta. */
function segment(id: string): string {
  return encodeURIComponent(id);
}

/** Prefijo de las rutas de un espacio. */
function spacePath(spaceId: string): string {
  return `/spaces/${segment(spaceId)}`;
}

// --- Catálogo ----------------------------------------------------------------------------

/** Catálogo de bancos y monedas para los formularios, también los inactivos. */
export function fetchCatalog(): Promise<Catalog> {
  return request("GET", "/catalog");
}

/** Catálogo completo para el panel. */
export function fetchPanelCatalog(): Promise<Catalog> {
  return request("GET", "/admin/catalog");
}

/** Agrega un banco al catálogo. */
export function createBank(input: BankInput): Promise<Bank> {
  return request("POST", "/admin/catalog/banks", input);
}

/** Cambia un banco del catálogo: solo los campos que se mandan. */
export function updateBank(id: string, changes: Partial<BankInput>): Promise<Bank> {
  return request("PATCH", `/admin/catalog/banks/${segment(id)}`, changes);
}

/** Agrega una moneda al catálogo. */
export function createCurrency(input: CurrencyInput): Promise<Currency> {
  return request("POST", "/admin/catalog/currencies", input);
}

/** Cambia una moneda del catálogo: solo los campos que se mandan. El código no cambia. */
export function updateCurrency(
  code: string,
  changes: Partial<Omit<CurrencyInput, "code">>,
): Promise<Currency> {
  return request("PATCH", `/admin/catalog/currencies/${segment(code)}`, changes);
}

// --- Cuentas y tarjetas ------------------------------------------------------------------

/** Cuentas del espacio con sus plásticos y su saldo a hoy, también las archivadas. */
export function listAccounts(spaceId: string): Promise<ItemList<Account>> {
  return request("GET", `${spacePath(spaceId)}/accounts`);
}

/** Una cuenta con sus plásticos y su saldo a hoy. */
export function fetchAccount(spaceId: string, accountId: string): Promise<Account> {
  return request("GET", `${spacePath(spaceId)}/accounts/${segment(accountId)}`);
}

/** Da de alta una cuenta y, si es tarjeta, sus plásticos. */
export function createAccount(spaceId: string, input: AccountInput): Promise<Account> {
  return request("POST", `${spacePath(spaceId)}/accounts`, input);
}

/** Cambia una cuenta. Se mandan todos sus datos; la clase y la moneda no cambian. */
export function updateAccount(
  spaceId: string,
  accountId: string,
  fields: AccountFields,
): Promise<Account> {
  return request("PUT", `${spacePath(spaceId)}/accounts/${segment(accountId)}`, fields);
}

/** Archiva o restaura una cuenta. */
export function setAccountArchived(
  spaceId: string,
  accountId: string,
  archived: boolean,
): Promise<Account> {
  const action = archived ? "archive" : "restore";
  return request("POST", `${spacePath(spaceId)}/accounts/${segment(accountId)}/${action}`);
}

/** Agrega un plástico a una tarjeta. */
export function createPlastic(
  spaceId: string,
  accountId: string,
  input: PlasticInput,
): Promise<Plastic> {
  return request("POST", `${spacePath(spaceId)}/accounts/${segment(accountId)}/plastics`, input);
}

/** Cambia un plástico. Se mandan todos sus datos. */
export function updatePlastic(
  spaceId: string,
  accountId: string,
  plasticId: string,
  fields: PlasticFields,
): Promise<Plastic> {
  return request(
    "PUT",
    `${spacePath(spaceId)}/accounts/${segment(accountId)}/plastics/${segment(plasticId)}`,
    fields,
  );
}

/** Archiva o restaura un plástico. */
export function setPlasticArchived(
  spaceId: string,
  accountId: string,
  plasticId: string,
  archived: boolean,
): Promise<Plastic> {
  const action = archived ? "archive" : "restore";
  return request(
    "POST",
    `${spacePath(spaceId)}/accounts/${segment(accountId)}/plastics/${segment(plasticId)}/${action}`,
  );
}

/** Saldo calculado de una cuenta al final de un día (sin día, hoy). */
export function fetchBalance(spaceId: string, accountId: string, date = ""): Promise<Balance> {
  return request(
    "GET",
    `${spacePath(spaceId)}/accounts/${segment(accountId)}/balance${queryString({ date })}`,
  );
}

/** Verificaciones de saldo de una cuenta, las más recientes primero. */
export function listBalanceChecks(
  spaceId: string,
  accountId: string,
): Promise<ItemList<BalanceCheck>> {
  return request("GET", `${spacePath(spaceId)}/accounts/${segment(accountId)}/balance-checks`);
}

/** Registra una verificación de saldo y, si se pide, el ajuste por la diferencia. */
export function checkBalance(
  spaceId: string,
  accountId: string,
  input: BalanceCheckInput,
): Promise<BalanceCheck> {
  return request(
    "POST",
    `${spacePath(spaceId)}/accounts/${segment(accountId)}/balance-checks`,
    input,
  );
}

// --- Categorías y reglas -----------------------------------------------------------------

/** Categorías del espacio, de gasto y de ingreso, también las archivadas. */
export function listCategories(spaceId: string): Promise<ItemList<Category>> {
  return request("GET", `${spacePath(spaceId)}/categories`);
}

/** Las 8 categorías de gasto que la captura rápida ofrece a quien llama. */
export function listQuickCategories(spaceId: string): Promise<ItemList<Category>> {
  return request("GET", `${spacePath(spaceId)}/categories/quick`);
}

/** Da de alta una categoría o subcategoría. */
export function createCategory(
  spaceId: string,
  kind: CategoryKind,
  fields: CategoryFields,
): Promise<Category> {
  return request("POST", `${spacePath(spaceId)}/categories`, { kind, ...fields });
}

/** Cambia una categoría. Se mandan todos sus datos; el tipo no cambia. */
export function updateCategory(
  spaceId: string,
  categoryId: string,
  fields: CategoryFields,
): Promise<Category> {
  return request("PUT", `${spacePath(spaceId)}/categories/${segment(categoryId)}`, fields);
}

/** Archiva o restaura una categoría. */
export function setCategoryArchived(
  spaceId: string,
  categoryId: string,
  archived: boolean,
): Promise<Category> {
  const action = archived ? "archive" : "restore";
  return request("POST", `${spacePath(spaceId)}/categories/${segment(categoryId)}/${action}`);
}

/** Reglas de categorización en el orden en que se prueban. */
export function listRules(spaceId: string): Promise<ItemList<Rule>> {
  return request("GET", `${spacePath(spaceId)}/rules`);
}

/** Da de alta una regla. */
export function createRule(spaceId: string, input: RuleInput): Promise<Rule> {
  return request("POST", `${spacePath(spaceId)}/rules`, input);
}

/** Cambia una regla. Se mandan todos sus datos. */
export function updateRule(spaceId: string, ruleId: string, input: RuleInput): Promise<Rule> {
  return request("PUT", `${spacePath(spaceId)}/rules/${segment(ruleId)}`, input);
}

/** Borra una regla. */
export function deleteRule(spaceId: string, ruleId: string): Promise<void> {
  return request("DELETE", `${spacePath(spaceId)}/rules/${segment(ruleId)}`);
}

/** Sube o baja una regla un lugar. Devuelve la lista en el orden nuevo. */
export function moveRule(
  spaceId: string,
  ruleId: string,
  direction: "up" | "down",
): Promise<ItemList<Rule>> {
  return request("POST", `${spacePath(spaceId)}/rules/${segment(ruleId)}/move`, { direction });
}

/** Prueba una regla, guardada o no, contra los movimientos recientes. No cambia nada. */
export function testRule(spaceId: string, input: RuleInput): Promise<RuleTest> {
  return request("POST", `${spacePath(spaceId)}/rules/test`, input);
}

/** Crea o actualiza la regla aprendida del comercio de un movimiento («¿aplicar a futuros?»). */
export function learnRule(spaceId: string, transactionId: string): Promise<Rule> {
  return request("POST", `${spacePath(spaceId)}/rules/learn`, { transaction_id: transactionId });
}

// --- Movimientos y transferencias --------------------------------------------------------

/** Una página de movimientos con los filtros dados. */
export function listTransactions(
  spaceId: string,
  filter: Partial<TransactionFilter>,
  cursor: string,
): Promise<Page<Transaction>> {
  return request("GET", `${spacePath(spaceId)}/transactions${queryString({ ...filter, cursor })}`);
}

/** Un movimiento con su historia. */
export function fetchTransaction(
  spaceId: string,
  transactionId: string,
): Promise<TransactionDetail> {
  return request("GET", `${spacePath(spaceId)}/transactions/${segment(transactionId)}`);
}

/** Completa la categoría y la persona de un movimiento «Por identificar». */
export function identifyTransaction(
  spaceId: string,
  transactionId: string,
  input: IdentifyInput,
): Promise<Transaction> {
  return request(
    "POST",
    `${spacePath(spaceId)}/transactions/${segment(transactionId)}/identify`,
    input,
  );
}

/** Identifica varios movimientos a la vez con la misma categoría o persona. */
export function identifyTransactions(
  spaceId: string,
  batch: IdentifyBatch,
): Promise<IdentifyResult> {
  return request("POST", `${spacePath(spaceId)}/transactions/identify`, batch);
}

/** Captura un gasto, un ingreso o una devolución. */
export function createTransaction(spaceId: string, input: TransactionInput): Promise<Transaction> {
  return request("POST", `${spacePath(spaceId)}/transactions`, input);
}

/** Cambia un movimiento. Se mandan todos sus datos. */
export function updateTransaction(
  spaceId: string,
  transactionId: string,
  input: TransactionInput,
): Promise<Transaction> {
  return request("PUT", `${spacePath(spaceId)}/transactions/${segment(transactionId)}`, input);
}

/** Borra un movimiento (borrado lógico); si es pata de transferencia, se van las dos. */
export function deleteTransaction(spaceId: string, transactionId: string): Promise<Transaction> {
  return request("DELETE", `${spacePath(spaceId)}/transactions/${segment(transactionId)}`);
}

/** Restaura un movimiento borrado. */
export function restoreTransaction(spaceId: string, transactionId: string): Promise<Transaction> {
  return request("POST", `${spacePath(spaceId)}/transactions/${segment(transactionId)}/restore`);
}

/** Captura una transferencia, un pago de tarjeta o un retiro de efectivo. */
export function createTransfer(spaceId: string, input: TransferInput): Promise<Transfer> {
  return request("POST", `${spacePath(spaceId)}/transfers`, input);
}

/** Una transferencia con sus dos patas. */
export function fetchTransfer(spaceId: string, transferId: string): Promise<Transfer> {
  return request("GET", `${spacePath(spaceId)}/transfers/${segment(transferId)}`);
}

/** Cambia una transferencia. Se mandan todos sus datos. */
export function updateTransfer(
  spaceId: string,
  transferId: string,
  input: TransferInput,
): Promise<Transfer> {
  return request("PUT", `${spacePath(spaceId)}/transfers/${segment(transferId)}`, input);
}

// --- Tipos de cambio ---------------------------------------------------------------------

/** Tipos de cambio manuales del espacio. */
export function listExchangeRates(spaceId: string): Promise<ItemList<ExchangeRate>> {
  return request("GET", `${spacePath(spaceId)}/exchange-rates`);
}

/** Registra el tipo de cambio de una moneda en un día, o reemplaza el que había. */
export function setExchangeRate(
  spaceId: string,
  currency: string,
  rateDate: string,
  rate: string,
): Promise<ExchangeRate> {
  return request("POST", `${spacePath(spaceId)}/exchange-rates`, {
    currency,
    rate_date: rateDate,
    rate,
  });
}

/** Borra un tipo de cambio. */
export function deleteExchangeRate(spaceId: string, rateId: string): Promise<void> {
  return request("DELETE", `${spacePath(spaceId)}/exchange-rates/${segment(rateId)}`);
}

// --- Ingresos ----------------------------------------------------------------------------

/** Fuentes de ingreso del espacio, también las archivadas. */
export function listIncomeSources(spaceId: string): Promise<ItemList<IncomeSource>> {
  return request("GET", `${spacePath(spaceId)}/income-sources`);
}

/**
 * Fuente que la captura rápida de ingreso propone a quien llama: la de día esperado más cercano
 * sin ingreso en el mes, o la última que usó, o ninguna (D-046).
 */
export function fetchSuggestedIncomeSource(spaceId: string): Promise<IncomeSuggestion> {
  return request("GET", `${spacePath(spaceId)}/income-sources/suggested`);
}

/** Da de alta una fuente de ingreso. */
export function createIncomeSource(
  spaceId: string,
  input: IncomeSourceInput,
): Promise<IncomeSource> {
  return request("POST", `${spacePath(spaceId)}/income-sources`, input);
}

/** Cambia una fuente de ingreso. Se mandan todos sus datos. */
export function updateIncomeSource(
  spaceId: string,
  sourceId: string,
  input: IncomeSourceInput,
): Promise<IncomeSource> {
  return request("PUT", `${spacePath(spaceId)}/income-sources/${segment(sourceId)}`, input);
}

/** Archiva o restaura una fuente de ingreso. */
export function setIncomeSourceArchived(
  spaceId: string,
  sourceId: string,
  archived: boolean,
): Promise<IncomeSource> {
  const action = archived ? "archive" : "restore";
  return request("POST", `${spacePath(spaceId)}/income-sources/${segment(sourceId)}/${action}`);
}

/** Ingreso esperado contra recibido de un mes (AAAA-MM; sin mes, el actual). */
export function fetchIncomeMonth(spaceId: string, month = ""): Promise<IncomeMonth> {
  return request("GET", `${spacePath(spaceId)}/income${queryString({ month })}`);
}

// --- Tablero -----------------------------------------------------------------------------

/**
 * Tablero principal con sus filtros: un mes (AAAA-MM) o un rango de fechas, y opcionalmente una
 * persona, una cuenta y negocio o personal. Sin periodo, el mes actual.
 */
export function fetchDashboard(spaceId: string, query: DashboardQuery = {}): Promise<Dashboard> {
  return request("GET", `${spacePath(spaceId)}/dashboard${queryString({ ...query })}`);
}

// --- Tarjetas y meses sin intereses ------------------------------------------------------

/** Tarjetas del espacio con su resumen (estado del último periodo cortado). */
export function listCards(spaceId: string): Promise<ItemList<CardSummary>> {
  return request("GET", `${spacePath(spaceId)}/cards`);
}

/** Pantalla de una tarjeta: resumen, periodos y planes de MSI. */
export function fetchCard(spaceId: string, accountId: string): Promise<CardDetail> {
  return request("GET", `${spacePath(spaceId)}/cards/${segment(accountId)}`);
}

/** Captura o corrige los datos del estado de cuenta de un periodo ya cortado. */
export function updateCardPeriod(
  spaceId: string,
  accountId: string,
  periodId: string,
  input: CardPeriodInput,
): Promise<CardPeriod> {
  return request(
    "PUT",
    `${spacePath(spaceId)}/cards/${segment(accountId)}/periods/${segment(periodId)}`,
    input,
  );
}

/** Registra un abono a la tarjeta sin cuenta de origen. */
export function createCardCredit(
  spaceId: string,
  accountId: string,
  input: CardCreditInput,
): Promise<Transaction> {
  return request("POST", `${spacePath(spaceId)}/cards/${segment(accountId)}/credits`, input);
}

/** Da de alta una compra a meses sin intereses en una tarjeta. */
export function createInstallmentPlan(
  spaceId: string,
  accountId: string,
  input: InstallmentPlanInput,
): Promise<InstallmentPlan> {
  return request(
    "POST",
    `${spacePath(spaceId)}/cards/${segment(accountId)}/installment-plans`,
    input,
  );
}

/** Cancela un plan de MSI: las mensualidades por cargar se borran y la compra se queda. */
export function cancelInstallmentPlan(spaceId: string, planId: string): Promise<InstallmentPlan> {
  return request("POST", `${spacePath(spaceId)}/installment-plans/${segment(planId)}/cancel`);
}

/** Borra un plan de MSI capturado por error, con su compra y sus mensualidades. */
export function deleteInstallmentPlan(spaceId: string, planId: string): Promise<void> {
  return request("DELETE", `${spacePath(spaceId)}/installment-plans/${segment(planId)}`);
}

/** Compromisos de MSI del espacio: planes vigentes, por tarjeta y mes a mes. */
export function fetchCommitments(spaceId: string): Promise<Commitments> {
  return request("GET", `${spacePath(spaceId)}/installment-commitments`);
}

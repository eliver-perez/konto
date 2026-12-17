// Pantallas que se descargan por sección, con React.lazy (D-075).
//
// El paquete inicial lleva solo el acceso (entrar, dos pasos, invitación, restablecer), el marco de
// la app y lo común. Cada sección (src/sections) es un archivo aparte que el navegador baja la
// primera vez que se abre una de sus pantallas; las pantallas de una misma sección comparten el
// archivo. Mientras baja se ve el indicador de LazySection y, si falla, su mensaje con
// «Reintentar».

import { lazy, type ComponentType, type LazyExoticComponent } from "react";

/** Una pantalla que se descarga con su sección. */
type LazyPage = LazyExoticComponent<ComponentType>;

/**
 * Prepara la carga perezosa de una pantalla exportada con nombre desde un módulo de sección.
 * React.lazy pide una exportación por omisión; aquí se toma la que diga pick.
 */
function page<Section>(
  load: () => Promise<Section>,
  pick: (section: Section) => ComponentType,
): LazyPage {
  return lazy(async () => ({ default: pick(await load()) }));
}

/** Cargadores de cada sección. Vite parte el código en estos puntos. */
const sections = {
  dashboard: () => import("./sections/dashboard"),
  admin: () => import("./sections/admin"),
  movements: () => import("./sections/movements"),
  accounts: () => import("./sections/accounts"),
  cards: () => import("./sections/cards"),
  imports: () => import("./sections/imports"),
  settings: () => import("./sections/settings"),
  myAccount: () => import("./sections/myAccount"),
  capture: () => import("./sections/capture"),
  income: () => import("./sections/income"),
  cfdi: () => import("./sections/cfdi"),
  fixed: () => import("./sections/fixed"),
  analysis: () => import("./sections/analysis"),
};

/**
 * Descarga todas las secciones de una vez. Lo usan las pruebas, para que el tiempo de preparar
 * cada sección no cuente en sus esperas.
 */
export async function preloadSections(): Promise<void> {
  await Promise.all(Object.values(sections).map((load) => load()));
}

// Tablero.
export const HomePage = page(sections.dashboard, (section) => section.HomePage);

// Panel /admin.
export const AdminLayout = page(sections.admin, (section) => section.AdminLayout);
export const AuditPage = page(sections.admin, (section) => section.AuditPage);
export const CatalogPage = page(sections.admin, (section) => section.CatalogPage);
export const ClientDetailPage = page(sections.admin, (section) => section.ClientDetailPage);
export const ClientsPage = page(sections.admin, (section) => section.ClientsPage);
export const OutboxPage = page(sections.admin, (section) => section.OutboxPage);
export const ProfilePage = page(sections.admin, (section) => section.ProfilePage);
export const ProfilesPage = page(sections.admin, (section) => section.ProfilesPage);
export const SystemPage = page(sections.admin, (section) => section.SystemPage);
export const UsersPage = page(sections.admin, (section) => section.UsersPage);

// Movimientos.
export const MovementDetailPage = page(sections.movements, (section) => section.MovementDetailPage);
export const MovementsPage = page(sections.movements, (section) => section.MovementsPage);

// Cuentas.
export const AccountDetailPage = page(sections.accounts, (section) => section.AccountDetailPage);
export const AccountsPage = page(sections.accounts, (section) => section.AccountsPage);

// Tarjetas.
export const CardDetailPage = page(sections.cards, (section) => section.CardDetailPage);
export const CardsPage = page(sections.cards, (section) => section.CardsPage);

// Importación y «Por identificar».
export const ImportPreviewPage = page(sections.imports, (section) => section.ImportPreviewPage);
export const ImportsPage = page(sections.imports, (section) => section.ImportsPage);
export const ToIdentifyPage = page(sections.imports, (section) => section.ToIdentifyPage);

// Configuración del espacio y del cliente.
export const CategoriesPage = page(sections.settings, (section) => section.CategoriesPage);
export const ClientSettingsPage = page(sections.settings, (section) => section.ClientSettingsPage);
export const ExchangeRatesPage = page(sections.settings, (section) => section.ExchangeRatesPage);
export const MembersPage = page(sections.settings, (section) => section.MembersPage);
export const PeoplePage = page(sections.settings, (section) => section.PeoplePage);
export const RulesPage = page(sections.settings, (section) => section.RulesPage);
export const SpaceAuditPage = page(sections.settings, (section) => section.SpaceAuditPage);
export const SpaceGeneralPage = page(sections.settings, (section) => section.SpaceGeneralPage);
export const TaxIdsPage = page(sections.settings, (section) => section.TaxIdsPage);
export const SpaceSettingsLayout = page(
  sections.settings,
  (section) => section.SpaceSettingsLayout,
);

// Mi cuenta, captura rápida e ingresos.
export const AccountPage = page(sections.myAccount, (section) => section.AccountPage);
export const QuickCapturePage = page(sections.capture, (section) => section.QuickCapturePage);
export const IncomePage = page(sections.income, (section) => section.IncomePage);

// Gastos fijos.
export const FixedExpensesPage = page(sections.fixed, (section) => section.FixedExpensesPage);

// Fugas del mes y topes.
export const BudgetsPage = page(sections.analysis, (section) => section.BudgetsPage);
export const LeaksPage = page(sections.analysis, (section) => section.LeaksPage);

// CFDI.
export const CfdiDetailPage = page(sections.cfdi, (section) => section.CfdiDetailPage);
export const CfdiPage = page(sections.cfdi, (section) => section.CfdiPage);

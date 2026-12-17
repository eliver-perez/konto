// Navegación de la aplicación (sección 15.2). Las secciones principales son las mismas en la
// navegación inferior del celular y en la barra lateral del escritorio; las de configuración
// dependen de quién es el usuario y de su rol en el espacio abierto.

import {
  CardIcon,
  DropIcon,
  FileIcon,
  GaugeIcon,
  HomeIcon,
  type IconComponent,
  InboxIcon,
  IncomeIcon,
  ListIcon,
  LogIcon,
  PlusIcon,
  RepeatIcon,
  ShieldIcon,
  SlidersIcon,
  UploadIcon,
  UserIcon,
  UsersIcon,
  WalletIcon,
} from "./components/icons";
import type { SessionClient, SessionUser, Space } from "./lib/types";

/** Una sección de la navegación. */
export interface NavSection {
  /** Ruta de la sección. */
  to: string;
  /** Nombre que se muestra. */
  label: string;
  /** Icono de la sección. */
  icon: IconComponent;
  /** La ruta debe coincidir completa para marcarse como activa (solo Inicio). */
  exact?: boolean;
  /** Es el botón central de la navegación inferior. */
  central?: boolean;
}

/** Secciones principales, en el orden en que se muestran. */
export const MAIN_SECTIONS: ReadonlyArray<NavSection> = [
  { to: "/", label: "Inicio", icon: HomeIcon, exact: true },
  { to: "/movimientos", label: "Movimientos", icon: ListIcon },
  { to: "/capturar", label: "Capturar", icon: PlusIcon, central: true },
  { to: "/tarjetas", label: "Tarjetas", icon: CardIcon },
];

/**
 * Secciones de finanzas que no caben en la navegación inferior (sección 15.3): en el celular
 * van en «Más» y en el escritorio, en la barra lateral debajo de las principales. Solo con un
 * espacio abierto.
 */
export const FINANCE_SECTIONS: ReadonlyArray<NavSection> = [
  { to: "/cuentas", label: "Cuentas", icon: WalletIcon },
  { to: "/ingresos", label: "Ingresos", icon: IncomeIcon },
  { to: "/gastos-fijos", label: "Gastos fijos", icon: RepeatIcon },
  { to: "/fugas", label: "Fugas del mes", icon: DropIcon },
  { to: "/topes", label: "Topes", icon: GaugeIcon },
  { to: "/importaciones", label: "Importaciones", icon: UploadIcon },
  { to: "/por-identificar", label: "Por identificar", icon: InboxIcon },
  { to: "/cfdi", label: "CFDI", icon: FileIcon },
];

/** Configuración y bitácora del espacio abierto: solo para su Titular (sección 6.2). */
const SPACE_OWNER_SECTIONS: ReadonlyArray<NavSection> = [
  { to: "/espacio", label: "Configuración del espacio", icon: SlidersIcon },
  { to: "/bitacora", label: "Bitácora", icon: LogIcon },
];

/** Configuración del cliente: solo para el titular del cliente. */
const CLIENT_OWNER_SECTION: NavSection = {
  to: "/cliente",
  label: "Configuración del cliente",
  icon: UsersIcon,
};

/**
 * Devuelve las secciones de configuración que le corresponden a un usuario: las del espacio
 * abierto si es su Titular, y la del cliente si es su titular. Solo decide qué enlaces se
 * muestran; quien autoriza es el servidor.
 */
export function settingsSections(user: SessionUser | null, space: Space | null): NavSection[] {
  const sections: NavSection[] = [];
  if (space?.role === "owner") {
    sections.push(...SPACE_OWNER_SECTIONS);
  }
  if (user?.is_client_owner === true) {
    sections.push(CLIENT_OWNER_SECTION);
  }
  return sections;
}

/**
 * Dice si el usuario solo tiene el panel: un superadministrador sin cliente no tiene espacios
 * ni finanzas, así que la navegación le ofrece solo el panel y Mi cuenta, y las rutas de
 * espacio y finanzas lo llevan al panel. Un superadministrador que pertenece a un cliente
 * (por ejemplo, porque es su titular) ve todo.
 */
export function isPanelOnly(user: SessionUser | null, client: SessionClient | null): boolean {
  return user?.is_superadmin === true && client === null;
}

/** Secciones de la navegación de quien solo tiene el panel, en el orden en que se muestran. */
export const PANEL_SECTIONS: ReadonlyArray<NavSection> = [
  { to: "/admin", label: "Panel", icon: ShieldIcon },
  { to: "/cuenta", label: "Mi cuenta", icon: UserIcon },
];

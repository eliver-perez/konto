// Navegación de la aplicación (sección 15.2). Las secciones principales son las mismas en la
// navegación inferior del celular y en la barra lateral del escritorio; las de configuración
// dependen de quién es el usuario y de su rol en el espacio abierto.

import {
  CardIcon,
  HomeIcon,
  type IconComponent,
  ListIcon,
  LogIcon,
  PlusIcon,
  SlidersIcon,
  UsersIcon,
} from "./components/icons";
import type { SessionUser, Space } from "./lib/types";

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

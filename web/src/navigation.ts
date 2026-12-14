// Secciones principales de la aplicación (sección 15.2): son las mismas en la navegación
// inferior del celular y en la barra lateral del escritorio.

import { CardIcon, HomeIcon, type IconComponent, ListIcon, PlusIcon } from "./components/icons";

/** Una sección de la navegación principal. */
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

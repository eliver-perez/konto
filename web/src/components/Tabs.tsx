import { NavLink } from "react-router";

import { classNames } from "../lib/classNames";

/** Una pestaña: una de las pantallas de una sección. */
export interface Tab {
  /** Ruta de la pantalla. */
  to: string;
  /** Nombre que se muestra. */
  label: string;
}

/** Propiedades de Tabs. */
interface TabsProps {
  /** Nombre del grupo de pestañas para los lectores de pantalla. */
  label: string;
  /** Pestañas, en el orden en que se muestran. */
  tabs: ReadonlyArray<Tab>;
}

/**
 * Pestañas de una sección que tiene varias pantallas (el panel, la configuración del
 * espacio). Cada pestaña es un enlace: la pantalla elegida tiene su propia dirección.
 */
export function Tabs({ label, tabs }: TabsProps) {
  return (
    <nav
      className="tabs"
      aria-label={label}
    >
      {tabs.map((tab) => (
        <NavLink
          key={tab.to}
          to={tab.to}
          className={({ isActive }) => classNames("tabs__link", isActive && "tabs__link--active")}
        >
          {tab.label}
        </NavLink>
      ))}
    </nav>
  );
}

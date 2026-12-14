import { NavLink } from "react-router";

import { classNames } from "../lib/classNames";
import type { IconComponent } from "./icons";

/** Propiedades de SidebarLink. */
interface SidebarLinkProps {
  /** Ruta a la que lleva. */
  to: string;
  /** Nombre que se muestra. */
  label: string;
  /** Icono a la izquierda del nombre. */
  icon: IconComponent;
  /** La ruta debe coincidir completa para marcarse como activa. */
  exact?: boolean;
}

/**
 * Enlace de la navegación lateral y de los menús. Se marca como activo cuando la pantalla
 * a la vista pertenece a su sección.
 */
export function SidebarLink({ to, label, icon: Icon, exact = false }: SidebarLinkProps) {
  return (
    <NavLink
      to={to}
      end={exact}
      className={({ isActive }) => classNames("nav-link", isActive && "nav-link--active")}
    >
      <Icon size={20} />
      <span>{label}</span>
    </NavLink>
  );
}

import { NavLink, Outlet } from "react-router";

import { PageHeader } from "../../components/PageHeader";
import { classNames } from "../../lib/classNames";

/** Secciones del panel, en el orden de las pestañas. */
const TABS: ReadonlyArray<{ to: string; label: string }> = [
  { to: "/admin/clientes", label: "Clientes" },
  { to: "/admin/usuarios", label: "Usuarios" },
  { to: "/admin/bitacora", label: "Bitácora" },
];

/**
 * Marco del panel de superadministrador (sección 16): el encabezado, las pestañas de sus
 * secciones y, debajo, la sección elegida. El panel nunca muestra datos financieros de los
 * clientes.
 */
export function AdminLayout() {
  return (
    <div className="page">
      <PageHeader
        title="Panel de administración"
        lead="Clientes, usuarios y bitácora de la plataforma. Aquí no se muestran datos financieros."
      />
      <nav
        className="tabs"
        aria-label="Secciones del panel"
      >
        {TABS.map((tab) => (
          <NavLink
            key={tab.to}
            to={tab.to}
            className={({ isActive }) => classNames("tabs__link", isActive && "tabs__link--active")}
          >
            {tab.label}
          </NavLink>
        ))}
      </nav>
      <Outlet />
    </div>
  );
}

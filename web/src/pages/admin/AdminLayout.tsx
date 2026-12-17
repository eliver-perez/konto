import { Outlet } from "react-router";

import { PageHeader } from "../../components/PageHeader";
import { type Tab, Tabs } from "../../components/Tabs";

/** Secciones del panel, en el orden de las pestañas. */
const TABS: ReadonlyArray<Tab> = [
  { to: "/admin/clientes", label: "Clientes" },
  { to: "/admin/usuarios", label: "Usuarios" },
  { to: "/admin/catalogo", label: "Catálogo" },
  { to: "/admin/perfiles", label: "Perfiles" },
  { to: "/admin/correo", label: "Correo" },
  { to: "/admin/sistema", label: "Sistema" },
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
        lead="Clientes, usuarios, catálogo, perfiles de lectura, correo, estado del sistema y bitácora de la plataforma. Aquí no se muestran datos financieros."
      />
      <Tabs
        label="Secciones del panel"
        tabs={TABS}
      />
      <Outlet />
    </div>
  );
}

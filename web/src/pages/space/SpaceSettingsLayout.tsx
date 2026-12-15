import { Outlet } from "react-router";

import { PageHeader } from "../../components/PageHeader";
import { type Tab, Tabs } from "../../components/Tabs";
import { useCurrentSpace } from "../../spaces/SpaceContext";

/** Secciones de la configuración del espacio, en el orden de las pestañas. */
const TABS: ReadonlyArray<Tab> = [
  { to: "/espacio/miembros", label: "Miembros y roles" },
  { to: "/espacio/personas", label: "Personas" },
  { to: "/espacio/general", label: "General" },
];

/**
 * Marco de la configuración del espacio abierto (sección 15.3), para su Titular: el
 * encabezado con el nombre del espacio, las pestañas y, debajo, la sección elegida. Las
 * siguientes etapas le agregan categorías, reglas y lo demás que la sección lista.
 */
export function SpaceSettingsLayout() {
  const space = useCurrentSpace();
  return (
    <div className="page">
      <PageHeader
        title="Configuración del espacio"
        lead={space.name}
      />
      <Tabs
        label="Secciones de la configuración del espacio"
        tabs={TABS}
      />
      <Outlet />
    </div>
  );
}

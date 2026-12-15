import { Outlet } from "react-router";

import { ErrorState } from "../components/ErrorState";
import { Loading } from "../components/Loading";
import { NoSpace } from "../components/NoSpace";
import { NotFoundPage } from "../pages/NotFoundPage";
import { useSpaces } from "../spaces/SpaceContext";

/**
 * Guardia de las pantallas que solo ve el Titular del espacio abierto: su configuración y
 * su bitácora (sección 6.2). A quien tiene otro rol se le responde como si la ruta no
 * existiera; quien no tiene ningún espacio ve el aviso que le dice qué hacer.
 *
 * La pantalla lleva como llave el espacio: al cambiar de espacio en el selector empieza de
 * nuevo, sin diálogos ni filtros del anterior.
 *
 * Como las demás guardias, solo decide qué mostrar: el servidor comprueba el rol en cada
 * petición.
 */
export function SpaceOwnerOnly() {
  const { current, loading, error, reload } = useSpaces();
  if (loading) {
    return <Loading label="Cargando tus espacios…" />;
  }
  if (current === null) {
    return error !== null ? (
      <ErrorState
        message={error.message}
        onRetry={reload}
      />
    ) : (
      <NoSpace />
    );
  }
  if (current.role !== "owner") {
    return <NotFoundPage />;
  }
  return <Outlet key={current.id} />;
}

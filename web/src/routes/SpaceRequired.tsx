import { Outlet } from "react-router";

import { ErrorState } from "../components/ErrorState";
import { Loading } from "../components/Loading";
import { NoSpace } from "../components/NoSpace";
import { useSpaces } from "../spaces/SpaceContext";

/**
 * Guardia de las pantallas de finanzas (movimientos, captura, cuentas, tarjetas, ingresos):
 * necesitan un espacio abierto, con cualquier rol. Quien no tiene ningún espacio ve el aviso
 * que le dice qué hacer. Lo que cada rol puede cambiar lo decide cada pantalla, y en última
 * instancia el servidor.
 *
 * La pantalla lleva como llave el espacio: al cambiar de espacio en el selector empieza de
 * nuevo, sin diálogos del anterior. Los filtros de la dirección los quita el propio selector.
 */
export function SpaceRequired() {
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
  return <Outlet key={current.id} />;
}

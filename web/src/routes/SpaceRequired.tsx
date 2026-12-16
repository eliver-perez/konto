import { useEffect } from "react";
import { Outlet, useSearchParams } from "react-router";

import { ErrorState } from "../components/ErrorState";
import { Loading } from "../components/Loading";
import { NoSpace } from "../components/NoSpace";
import { useSpaces } from "../spaces/SpaceContext";

/** Parámetro de la dirección con el espacio que debe abrirse (lo traen los enlaces de los avisos). */
export const SPACE_PARAM = "espacio";

/**
 * Guardia de las pantallas de finanzas (movimientos, captura, cuentas, tarjetas, ingresos):
 * necesitan un espacio abierto, con cualquier rol. Quien no tiene ningún espacio ve el aviso
 * que le dice qué hacer. Lo que cada rol puede cambiar lo decide cada pantalla, y en última
 * instancia el servidor.
 *
 * Si la dirección trae `?espacio=`, como el enlace del aviso de pago, abre ese espacio (si el
 * usuario lo tiene) antes de mostrar la pantalla y quita el parámetro de la dirección.
 *
 * La pantalla lleva como llave el espacio: al cambiar de espacio en el selector empieza de
 * nuevo, sin diálogos del anterior. Los filtros de la dirección los quita el propio selector.
 */
export function SpaceRequired() {
  const { spaces, current, loading, error, reload, select } = useSpaces();
  const [params, setParams] = useSearchParams();
  const wanted = params.get(SPACE_PARAM);

  useEffect(() => {
    if (wanted === null || loading) {
      return;
    }
    if (current?.id !== wanted && spaces.some((space) => space.id === wanted)) {
      select(wanted);
    }
    setParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        next.delete(SPACE_PARAM);
        return next;
      },
      { replace: true },
    );
  }, [wanted, loading, current, spaces, select, setParams]);

  if (loading || wanted !== null) {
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

import { Navigate, Outlet } from "react-router";

import { isPanelOnly } from "../navigation";
import { useSession } from "../session/SessionContext";

/**
 * Guardia de todo lo que necesita un cliente: Inicio, las pantallas de finanzas y la
 * configuración del espacio y del cliente. Un superadministrador sin cliente no tiene nada de
 * eso, así que lo manda al panel (`/admin`) en lugar de mostrarle pantallas vacías.
 *
 * Como las demás guardias, solo decide qué mostrar: el servidor no le da datos de ningún
 * espacio a quien no pertenece a un cliente.
 */
export function ClientRequired() {
  const { session } = useSession();
  if (isPanelOnly(session.user, session.client)) {
    return (
      <Navigate
        to="/admin"
        replace
      />
    );
  }
  return <Outlet />;
}

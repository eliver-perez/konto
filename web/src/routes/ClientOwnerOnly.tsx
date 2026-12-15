import { Outlet } from "react-router";

import { NotFoundPage } from "../pages/NotFoundPage";
import { useSession } from "../session/SessionContext";

/**
 * Guardia de la configuración del cliente: solo la ve el titular del cliente. A los demás
 * se les responde como si la ruta no existiera, sin pedir nada al servidor.
 *
 * Como las demás guardias, solo decide qué mostrar: el servidor comprueba en cada petición
 * que quien llama sea el titular.
 */
export function ClientOwnerOnly() {
  const { session } = useSession();
  if (session.user?.is_client_owner !== true) {
    return <NotFoundPage />;
  }
  return <Outlet />;
}

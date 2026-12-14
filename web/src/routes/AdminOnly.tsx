import { Outlet } from "react-router";

import { NotFoundPage } from "../pages/NotFoundPage";
import { useSession } from "../session/SessionContext";

/**
 * Guardia del panel de administración: solo lo ven los superadministradores. A los demás
 * se les responde como si la ruta no existiera.
 *
 * La verificación en dos pasos, que el panel exige (sección 16), ya la obliga la guardia
 * SignedIn antes de llegar aquí; y el servidor niega el panel a quien no la tenga activa.
 */
export function AdminOnly() {
  const { session } = useSession();
  if (session.user?.is_superadmin !== true) {
    return <NotFoundPage />;
  }
  return <Outlet />;
}

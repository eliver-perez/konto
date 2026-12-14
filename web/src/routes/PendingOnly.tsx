import { Navigate, Outlet, useLocation } from "react-router";

import { useSession } from "../session/SessionContext";
import { returnPath } from "./returnPath";

/**
 * Guardia de la pantalla del código de dos pasos: solo se ve entre la contraseña correcta
 * y el código. Quien ya entró sigue a su pantalla; quien no ha puesto su contraseña vuelve
 * al inicio de sesión. Si salió con «Entrar con otra cuenta», ya no se recuerda la pantalla
 * que había pedido.
 */
export function PendingOnly() {
  const { session, closed } = useSession();
  const location = useLocation();
  if (session.authenticated) {
    return (
      <Navigate
        to={returnPath(location.state)}
        replace
      />
    );
  }
  if (!session.pending_two_factor) {
    return (
      <Navigate
        to="/entrar"
        replace
        state={closed ? null : location.state}
      />
    );
  }
  return <Outlet />;
}

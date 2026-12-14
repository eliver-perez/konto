import { Navigate, Outlet, useLocation } from "react-router";

import { useSession } from "../session/SessionContext";
import { returnPath } from "./returnPath";

/**
 * Guardia de las pantallas para quien no ha iniciado sesión (inicio de sesión y recuperar
 * contraseña). Quien ya entró va a la pantalla que había pedido o al inicio; quien ya
 * escribió su contraseña y debe el código de dos pasos va a esa pantalla.
 */
export function GuestOnly() {
  const { session } = useSession();
  const location = useLocation();
  if (session.authenticated) {
    return (
      <Navigate
        to={returnPath(location.state)}
        replace
      />
    );
  }
  if (session.pending_two_factor) {
    return (
      <Navigate
        to="/entrar/verificacion"
        replace
        state={location.state}
      />
    );
  }
  return <Outlet />;
}

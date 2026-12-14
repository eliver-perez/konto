import { Navigate, Outlet, useLocation } from "react-router";

import { SetupTwoFactorPage } from "../pages/SetupTwoFactorPage";
import { useSession } from "../session/SessionContext";
import { returnState } from "./returnPath";

/**
 * Guardia de la aplicación: exige una sesión completa.
 *
 * Sin sesión manda al inicio de sesión y recuerda la pantalla pedida, salvo que la sesión se
 * haya cerrado a propósito: entonces quien entre después empieza en el inicio. Con el código
 * de dos pasos pendiente manda a esa pantalla. Y quien está obligado a activar la
 * verificación en dos pasos ve esa activación en lugar de cualquier pantalla, hasta que la
 * termine.
 *
 * Es una comodidad para el usuario, no la seguridad: el servidor aplica las mismas reglas
 * en cada petición.
 */
export function SignedIn() {
  const { session, closed } = useSession();
  const location = useLocation();
  const wanted = closed ? null : returnState(location.pathname + location.search);
  if (session.pending_two_factor) {
    return (
      <Navigate
        to="/entrar/verificacion"
        replace
        state={wanted}
      />
    );
  }
  if (!session.authenticated) {
    return (
      <Navigate
        to="/entrar"
        replace
        state={wanted}
      />
    );
  }
  if (session.must_enable_two_factor) {
    return <SetupTwoFactorPage />;
  }
  return <Outlet />;
}

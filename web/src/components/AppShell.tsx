import { Outlet } from "react-router";

import { useScrollToTop } from "../hooks/useScrollToTop";
import { useSession } from "../session/SessionContext";
import { useLogout } from "../session/useLogout";
import { SpaceProvider } from "../spaces/SpaceProvider";
import { BottomNav } from "./BottomNav";
import { FormError } from "./FormError";
import { LazySection } from "./LazySection";
import { Sidebar } from "./Sidebar";
import { TopBar } from "./TopBar";

/**
 * Estructura de la aplicación para quien ya inició sesión: la navegación (barra lateral en
 * escritorio; barra superior y navegación inferior en celular) y, en medio, la pantalla de
 * la ruta actual, que se descarga por sección (LazySection).
 *
 * También pone a disposición de la navegación y de las pantallas los espacios del usuario
 * (SpaceProvider). Lleva como llave al usuario para que, si entra otra persona en el mismo
 * navegador, no herede el espacio que tenía abierto la anterior.
 */
export function AppShell() {
  const { session } = useSession();
  const { logout, error } = useLogout();
  useScrollToTop();
  return (
    <SpaceProvider key={session.user?.id ?? ""}>
      <div className="shell">
        <a
          className="skip-link"
          href="#contenido"
        >
          Saltar al contenido
        </a>
        <Sidebar onLogout={logout} />
        <TopBar />
        <main
          className="shell__main"
          id="contenido"
          tabIndex={-1}
        >
          <div className="shell__content stack">
            <FormError error={error} />
            <LazySection>
              <Outlet />
            </LazySection>
          </div>
        </main>
        <BottomNav />
      </div>
    </SpaceProvider>
  );
}

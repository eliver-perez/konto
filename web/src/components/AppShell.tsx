import { Outlet } from "react-router";

import { useScrollToTop } from "../hooks/useScrollToTop";
import { useLogout } from "../session/useLogout";
import { BottomNav } from "./BottomNav";
import { FormError } from "./FormError";
import { Sidebar } from "./Sidebar";
import { TopBar } from "./TopBar";

/**
 * Estructura de la aplicación para quien ya inició sesión: la navegación (barra lateral en
 * escritorio; barra superior y navegación inferior en celular) y, en medio, la pantalla de
 * la ruta actual.
 */
export function AppShell() {
  const { logout, error } = useLogout();
  useScrollToTop();
  return (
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
          <Outlet />
        </div>
      </main>
      <BottomNav />
    </div>
  );
}

import { Link } from "react-router";

import { isPanelOnly } from "../navigation";
import { useSession } from "../session/SessionContext";
import { UserIcon } from "./icons";
import { Logo } from "./Logo";
import { SpaceSelector } from "./SpaceSelector";

/**
 * Barra superior del celular: el logotipo, el selector de espacio y el acceso a Mi cuenta.
 * En escritorio no se muestra, porque ahí está la barra lateral. Un superadministrador sin
 * cliente no tiene espacios: el logotipo lo lleva al panel y no hay selector.
 */
export function TopBar() {
  const { session } = useSession();
  const panelOnly = isPanelOnly(session.user, session.client);
  return (
    <header className="shell__topbar">
      <Link
        to={panelOnly ? "/admin" : "/"}
        aria-label={panelOnly ? "Konto, ir al panel" : "Konto, ir al inicio"}
      >
        <Logo />
      </Link>
      {!panelOnly && <SpaceSelector compact />}
      <Link
        to="/cuenta"
        className="icon-button"
        aria-label="Mi cuenta"
      >
        <UserIcon />
      </Link>
    </header>
  );
}

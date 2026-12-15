import { Link } from "react-router";

import { UserIcon } from "./icons";
import { Logo } from "./Logo";
import { SpaceSelector } from "./SpaceSelector";

/**
 * Barra superior del celular: el logotipo, el selector de espacio y el acceso a Mi cuenta.
 * En escritorio no se muestra, porque ahí está la barra lateral.
 */
export function TopBar() {
  return (
    <header className="shell__topbar">
      <Link
        to="/"
        aria-label="Konto, ir al inicio"
      >
        <Logo />
      </Link>
      <SpaceSelector compact />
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

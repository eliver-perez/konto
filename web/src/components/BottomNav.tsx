import { NavLink } from "react-router";

import { classNames } from "../lib/classNames";
import { isPanelOnly, MAIN_SECTIONS, type NavSection, PANEL_SECTIONS } from "../navigation";
import { useSession } from "../session/SessionContext";
import { MoreIcon } from "./icons";

/** Último elemento de la navegación inferior: lo que no cabe en la barra. */
const MORE_SECTION: NavSection = { to: "/mas", label: "Más", icon: MoreIcon };

/** Propiedades de BottomNavLink. */
interface BottomNavLinkProps {
  section: NavSection;
}

/** Un elemento de la navegación inferior: el icono con el nombre debajo. */
function BottomNavLink({ section }: BottomNavLinkProps) {
  const Icon = section.icon;
  return (
    <NavLink
      to={section.to}
      end={section.exact}
      className={({ isActive }) =>
        classNames("bottom-nav__link", isActive && "bottom-nav__link--active")
      }
    >
      {section.central ? (
        <span className="bottom-nav__capture">
          <Icon />
        </span>
      ) : (
        <Icon size={22} />
      )}
      <span>{section.label}</span>
    </NavLink>
  );
}

/**
 * Navegación inferior del celular (sección 15.2): Inicio, Movimientos, Capturar como botón
 * central, Tarjetas y Más. En escritorio no se muestra. Un superadministrador sin cliente ve
 * solo Panel, Mi cuenta y Más.
 */
export function BottomNav() {
  const { session } = useSession();
  const sections = isPanelOnly(session.user, session.client) ? PANEL_SECTIONS : MAIN_SECTIONS;
  return (
    <nav
      className="bottom-nav"
      aria-label="Secciones"
    >
      <ul className="bottom-nav__list">
        {[...sections, MORE_SECTION].map((section) => (
          <li key={section.to}>
            <BottomNavLink section={section} />
          </li>
        ))}
      </ul>
    </nav>
  );
}

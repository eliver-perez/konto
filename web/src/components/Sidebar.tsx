import { Link } from "react-router";

import { FINANCE_SECTIONS, isPanelOnly, MAIN_SECTIONS, settingsSections } from "../navigation";
import { useSession } from "../session/SessionContext";
import { useSpaces } from "../spaces/SpaceContext";
import { LogoutIcon, ShieldIcon, UserIcon } from "./icons";
import { Logo } from "./Logo";
import { SidebarLink } from "./SidebarLink";
import { SpaceSelector } from "./SpaceSelector";

/** Propiedades de Sidebar. */
interface SidebarProps {
  /** Acción de «Cerrar sesión». */
  onLogout: () => void;
}

/**
 * Barra lateral del escritorio: el logotipo, el selector de espacio, las secciones
 * principales, la configuración que le toca al usuario, el panel de administración (solo
 * superadministradores) y, abajo, la cuenta del usuario. Un superadministrador sin cliente ve
 * solo el panel y su cuenta: no tiene espacios ni finanzas.
 */
export function Sidebar({ onLogout }: SidebarProps) {
  const { session } = useSession();
  const { current } = useSpaces();
  const user = session.user;
  const settings = settingsSections(user, current);
  const panelOnly = isPanelOnly(user, session.client);
  return (
    <aside className="shell__sidebar">
      <Link
        to={panelOnly ? "/admin" : "/"}
        aria-label={panelOnly ? "Konto, ir al panel" : "Konto, ir al inicio"}
      >
        <Logo />
      </Link>
      {!panelOnly && <SpaceSelector />}
      {!panelOnly && (
        <nav aria-label="Secciones">
          <ul className="nav-list">
            {MAIN_SECTIONS.map((section) => (
              <li key={section.to}>
                <SidebarLink
                  to={section.to}
                  label={section.label}
                  icon={section.icon}
                  exact={section.exact}
                />
              </li>
            ))}
            {current !== null &&
              FINANCE_SECTIONS.map((section) => (
                <li key={section.to}>
                  <SidebarLink
                    to={section.to}
                    label={section.label}
                    icon={section.icon}
                  />
                </li>
              ))}
          </ul>
        </nav>
      )}
      {settings.length > 0 && (
        <nav aria-label="Configuración">
          <p className="nav-heading">Configuración</p>
          <ul className="nav-list">
            {settings.map((section) => (
              <li key={section.to}>
                <SidebarLink
                  to={section.to}
                  label={section.label}
                  icon={section.icon}
                />
              </li>
            ))}
          </ul>
        </nav>
      )}
      {user?.is_superadmin && (
        <nav aria-label="Administración">
          <p className="nav-heading">Administración</p>
          <ul className="nav-list">
            <li>
              <SidebarLink
                to="/admin"
                label="Panel"
                icon={ShieldIcon}
              />
            </li>
          </ul>
        </nav>
      )}
      <div className="sidebar__footer">
        {user && (
          <div className="sidebar__user">
            <p className="sidebar__user-name">{user.name}</p>
            <p className="muted">{user.email}</p>
          </div>
        )}
        <ul className="nav-list">
          <li>
            <SidebarLink
              to="/cuenta"
              label="Mi cuenta"
              icon={UserIcon}
            />
          </li>
          <li>
            <button
              type="button"
              className="nav-link"
              onClick={onLogout}
            >
              <LogoutIcon size={20} />
              <span>Cerrar sesión</span>
            </button>
          </li>
        </ul>
      </div>
    </aside>
  );
}

import { FormError } from "../components/FormError";
import { LogoutIcon, ShieldIcon, UserIcon } from "../components/icons";
import { PageHeader } from "../components/PageHeader";
import { SidebarLink } from "../components/SidebarLink";
import { FINANCE_SECTIONS, settingsSections } from "../navigation";
import { useSession } from "../session/SessionContext";
import { useLogout } from "../session/useLogout";
import { useSpaces } from "../spaces/SpaceContext";

/**
 * «Más»: en el celular reúne lo que no cabe en la navegación inferior: las cuentas y los
 * ingresos del espacio abierto, Mi cuenta, la
 * configuración que le toca al usuario (la del espacio y su bitácora si es su Titular; la
 * del cliente si es su titular), el panel de administración (solo superadministradores) y
 * cerrar sesión.
 */
export function MorePage() {
  const { session } = useSession();
  const { current } = useSpaces();
  const { logout, busy, error } = useLogout();
  const user = session.user;

  return (
    <div className="page">
      <PageHeader
        title="Más"
        lead={user ? `${user.name} · ${user.email}` : undefined}
      />
      <FormError error={error} />
      <ul className="menu-list">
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
        <li>
          <SidebarLink
            to="/cuenta"
            label="Mi cuenta"
            icon={UserIcon}
          />
        </li>
        {settingsSections(user, current).map((section) => (
          <li key={section.to}>
            <SidebarLink
              to={section.to}
              label={section.label}
              icon={section.icon}
            />
          </li>
        ))}
        {user?.is_superadmin && (
          <li>
            <SidebarLink
              to="/admin"
              label="Panel de administración"
              icon={ShieldIcon}
            />
          </li>
        )}
        <li>
          <button
            type="button"
            className="nav-link"
            disabled={busy}
            onClick={logout}
          >
            <LogoutIcon size={20} />
            <span>Cerrar sesión</span>
          </button>
        </li>
      </ul>
    </div>
  );
}

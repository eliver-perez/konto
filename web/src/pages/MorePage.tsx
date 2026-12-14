import { FormError } from "../components/FormError";
import { LogoutIcon, ShieldIcon, UserIcon } from "../components/icons";
import { PageHeader } from "../components/PageHeader";
import { SidebarLink } from "../components/SidebarLink";
import { useSession } from "../session/SessionContext";
import { useLogout } from "../session/useLogout";

/**
 * «Más»: en el celular reúne lo que no cabe en la navegación inferior. En esta etapa son
 * Mi cuenta, el panel de administración (solo superadministradores) y cerrar sesión.
 */
export function MorePage() {
  const { session } = useSession();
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
        <li>
          <SidebarLink
            to="/cuenta"
            label="Mi cuenta"
            icon={UserIcon}
          />
        </li>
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

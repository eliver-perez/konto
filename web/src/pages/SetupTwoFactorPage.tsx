import { useState } from "react";

import { AuthLayout } from "../components/AuthLayout";
import { FormError } from "../components/FormError";
import { TwoFactorSetup } from "../components/TwoFactorSetup";
import { type ApiError, toApiError } from "../lib/api";
import { useSession } from "../session/SessionContext";
import { useLogout } from "../session/useLogout";

/**
 * Pantalla que obliga a activar la verificación en dos pasos antes de usar la aplicación.
 * La ven los superadministradores y los usuarios de clientes que la exigen, mientras no la
 * tengan activa. La muestra la guardia SignedIn en lugar de la pantalla pedida.
 */
export function SetupTwoFactorPage() {
  const { refresh } = useSession();
  const { logout, busy, error } = useLogout();
  const [refreshError, setRefreshError] = useState<ApiError | null>(null);

  /**
   * El usuario ya guardó sus códigos: se vuelve a leer la sesión, que ahora dice que la
   * verificación está activa, y la guardia deja pasar a la aplicación.
   */
  const handleDone = () => {
    refresh().catch((caught: unknown) => {
      setRefreshError(toApiError(caught));
    });
  };

  return (
    <AuthLayout
      title="Activa la verificación en dos pasos"
      lead="Tu cuenta la necesita para entrar. Solo toma un par de minutos."
      wide
      links={
        <button
          type="button"
          className="link-button"
          disabled={busy}
          onClick={logout}
        >
          Cerrar sesión
        </button>
      }
    >
      <FormError error={refreshError ?? error} />
      <TwoFactorSetup onDone={handleDone} />
    </AuthLayout>
  );
}

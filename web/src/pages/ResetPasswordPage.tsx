import { useState } from "react";

import { AuthLayout } from "../components/AuthLayout";
import { ButtonLink } from "../components/ButtonLink";
import { LinkGate } from "../components/LinkGate";
import { NewPasswordForm } from "../components/NewPasswordForm";
import { Notice } from "../components/Notice";
import { useLinkToken } from "../hooks/useLinkToken";
import { useSubmit } from "../hooks/useSubmit";
import * as endpoints from "../lib/endpoints";
import { useSession } from "../session/SessionContext";

/**
 * Restablecer la contraseña con el enlace del correo. Al terminar no inicia sesión: el
 * servidor cierra todas las sesiones de la cuenta y el usuario entra con la contraseña nueva.
 */
export function ResetPasswordPage() {
  const token = useLinkToken();
  const { refresh } = useSession();
  const [done, setDone] = useState(false);
  const submit = useSubmit();

  /** Define la contraseña nueva. */
  const handlePassword = (password: string) => {
    void submit.run(async () => {
      await endpoints.resetPassword(token, password);
      setDone(true);
      // Si este navegador tenía una sesión de la misma cuenta, el servidor ya la cerró: se
      // vuelve a leer para no mostrar una sesión que ya no existe. Si la lectura falla no
      // pasa nada; se corrige sola en la siguiente petición.
      await refresh().catch(() => undefined);
    });
  };

  if (done) {
    return (
      <AuthLayout title="Contraseña actualizada">
        <Notice tone="success">
          Tu contraseña se cambió y se cerraron las sesiones que tenías abiertas.
        </Notice>
        <ButtonLink
          to="/entrar"
          block
        >
          Iniciar sesión
        </ButtonLink>
      </AuthLayout>
    );
  }

  return (
    <LinkGate
      token={token}
      kind="password_reset"
      title="Restablecer contraseña"
    >
      {(link) => (
        <AuthLayout
          title="Define tu contraseña nueva"
          lead={`Cuenta: ${link.email}`}
        >
          <NewPasswordForm
            email={link.email}
            submit={submit}
            submitLabel="Guardar contraseña"
            onPassword={handlePassword}
          />
        </AuthLayout>
      )}
    </LinkGate>
  );
}

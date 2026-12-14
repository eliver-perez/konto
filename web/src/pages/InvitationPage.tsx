import { useNavigate } from "react-router";

import { AuthLayout } from "../components/AuthLayout";
import { LinkGate } from "../components/LinkGate";
import { NewPasswordForm } from "../components/NewPasswordForm";
import { useLinkToken } from "../hooks/useLinkToken";
import { useSubmit } from "../hooks/useSubmit";
import * as endpoints from "../lib/endpoints";
import { useSession } from "../session/SessionContext";

/**
 * Aceptar una invitación: la persona abre el enlace de su correo, define su contraseña y
 * queda con la sesión iniciada.
 */
export function InvitationPage() {
  const token = useLinkToken();
  const { apply } = useSession();
  const navigate = useNavigate();
  const submit = useSubmit();

  /** Acepta la invitación con la contraseña elegida y entra a la aplicación. */
  const handlePassword = (password: string) => {
    void submit.run(async () => {
      apply(await endpoints.acceptInvitation(token, password));
      navigate("/", { replace: true });
    });
  };

  return (
    <LinkGate
      token={token}
      kind="invitation"
      title="Invitación a Konto"
    >
      {(link) => (
        <AuthLayout
          title={`Hola, ${link.name}`}
          lead={`Para terminar de crear tu cuenta (${link.email}), define tu contraseña.`}
        >
          <NewPasswordForm
            email={link.email}
            submit={submit}
            submitLabel="Crear mi cuenta"
            onPassword={handlePassword}
          />
        </AuthLayout>
      )}
    </LinkGate>
  );
}

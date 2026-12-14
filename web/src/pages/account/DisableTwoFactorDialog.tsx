import { Dialog } from "../../components/Dialog";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import { useSessionEnd } from "../../session/useSessionEnd";
import { PasswordAndCodeForm } from "./PasswordAndCodeForm";

/** Propiedades de DisableTwoFactorDialog. */
interface DisableTwoFactorDialogProps {
  /** Se llama al cancelar. */
  onClose: () => void;
  /** Se llama cuando la verificación quedó desactivada. */
  onDisabled: () => void;
}

/** Diálogo de Mi cuenta para desactivar la verificación en dos pasos. */
export function DisableTwoFactorDialog({ onClose, onDisabled }: DisableTwoFactorDialogProps) {
  const submit = useSubmit(useSessionEnd());

  /** Desactiva la verificación con la contraseña y el código escritos. */
  const handleSubmit = (password: string, code: string) => {
    void submit.run(async () => {
      await endpoints.disableTwoFactor(password, code);
      onDisabled();
    });
  };

  return (
    <Dialog
      title="Desactivar la verificación en dos pasos"
      onClose={onClose}
      busy={submit.busy}
    >
      <PasswordAndCodeForm
        submit={submit}
        submitLabel="Desactivar"
        danger
        codeHint="El código de tu app autenticadora o uno de recuperación."
        onSubmit={handleSubmit}
        onCancel={onClose}
      >
        Tu cuenta quedará protegida solo con tu contraseña y se olvidarán tus dispositivos
        recordados.
      </PasswordAndCodeForm>
    </Dialog>
  );
}

import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { RecoveryCodesList } from "../../components/RecoveryCodesList";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import { useSessionEnd } from "../../session/useSessionEnd";
import { PasswordAndCodeForm } from "./PasswordAndCodeForm";

/** Propiedades de RecoveryCodesDialog. */
interface RecoveryCodesDialogProps {
  /**
   * Se llama al cerrar el diálogo, se hayan generado códigos o no: quien lo abre vuelve a
   * leer el estado de la cuenta.
   */
  onClose: () => void;
}

/**
 * Diálogo de Mi cuenta para generar códigos de recuperación nuevos. Los anteriores dejan
 * de valer y los nuevos se muestran una sola vez.
 */
export function RecoveryCodesDialog({ onClose }: RecoveryCodesDialogProps) {
  const [codes, setCodes] = useState<string[] | null>(null);
  const submit = useSubmit(useSessionEnd());

  /** Genera los códigos con la contraseña y el código escritos. */
  const handleSubmit = (password: string, code: string) => {
    void submit.run(async () => {
      const result = await endpoints.regenerateRecoveryCodes(password, code);
      setCodes(result.recovery_codes);
    });
  };

  return (
    <Dialog
      title="Códigos de recuperación"
      onClose={onClose}
      busy={submit.busy}
    >
      {codes === null ? (
        <PasswordAndCodeForm
          submit={submit}
          submitLabel="Generar códigos"
          codeHint="El código de 6 dígitos de tu app autenticadora."
          onSubmit={handleSubmit}
          onCancel={onClose}
        >
          Se generarán 10 códigos nuevos y los anteriores dejarán de servir.
        </PasswordAndCodeForm>
      ) : (
        <>
          <DialogBody>
            <RecoveryCodesList codes={codes} />
          </DialogBody>
          <DialogFooter>
            <Button onClick={onClose}>Ya guardé mis códigos</Button>
          </DialogFooter>
        </>
      )}
    </Dialog>
  );
}

import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { RecoveryCodesList } from "../../components/RecoveryCodesList";
import { TwoFactorSetupScan } from "../../components/TwoFactorSetupScan";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import type { TwoFactorSetupData } from "../../lib/types";
import { useSessionEnd } from "../../session/useSessionEnd";
import { PasswordAndCodeForm } from "./PasswordAndCodeForm";

/** Título del diálogo, igual en sus tres pasos. */
const TITLE = "Cambiar de app autenticadora";

/** Propiedades de ChangeAuthenticatorDialog. */
interface ChangeAuthenticatorDialogProps {
  /**
   * Se llama al cerrar el diálogo, se haya cambiado la app o no: quien lo abre vuelve a
   * leer el estado de la cuenta.
   */
  onClose: () => void;
}

/**
 * Diálogo de Mi cuenta para cambiar de app autenticadora (o de teléfono) sin desactivar la
 * verificación en dos pasos, en tres pasos:
 *
 *  1. Confirmar la contraseña y un código vigente, de la app actual o de recuperación. Sin
 *     el código, quien tuviera una sesión ajena y la contraseña podría quedarse con el
 *     segundo paso (D-026).
 *  2. Registrar la cuenta en la app nueva y confirmar con el código que muestra.
 *  3. Guardar los códigos de recuperación nuevos.
 *
 * Mientras no se confirme el paso 2, la app anterior sigue valiendo: cancelar a la mitad no
 * deja sin acceso.
 *
 * Cada paso lleva una llave distinta para que el diálogo se abra de nuevo y el foco empiece
 * en el primer campo del paso.
 */
export function ChangeAuthenticatorDialog({ onClose }: ChangeAuthenticatorDialogProps) {
  const [setup, setSetup] = useState<TwoFactorSetupData | null>(null);
  const [codes, setCodes] = useState<string[] | null>(null);
  const submit = useSubmit(useSessionEnd());

  /** Paso 1: confirma la contraseña y el código vigente, y pide el secreto nuevo. */
  const handleConfirm = (password: string, code: string) => {
    void submit.run(async () => {
      setSetup(await endpoints.beginTwoFactorSetup(password, code));
    });
  };

  /** Paso 2: confirma el código de la app nueva y recibe los códigos de recuperación. */
  const handleNewCode = (code: string) => {
    void submit.run(async () => {
      const result = await endpoints.enableTwoFactor(code);
      setCodes(result.recovery_codes);
    });
  };

  if (codes !== null) {
    return (
      <Dialog
        key="codes"
        title={TITLE}
        onClose={onClose}
      >
        <DialogBody>
          <p>
            Listo: desde ahora tus códigos salen de la app nueva. La anterior ya no sirve y tus
            códigos de recuperación anteriores tampoco.
          </p>
          <RecoveryCodesList codes={codes} />
        </DialogBody>
        <DialogFooter>
          <Button onClick={onClose}>Ya guardé mis códigos</Button>
        </DialogFooter>
      </Dialog>
    );
  }
  if (setup !== null) {
    return (
      <Dialog
        key="scan"
        title={TITLE}
        onClose={onClose}
        busy={submit.busy}
      >
        <DialogBody>
          <TwoFactorSetupScan
            setup={setup}
            submit={submit}
            onCode={handleNewCode}
            onCancel={onClose}
            submitLabel="Confirmar el cambio"
          />
        </DialogBody>
      </Dialog>
    );
  }
  return (
    <Dialog
      key="confirm"
      title={TITLE}
      onClose={onClose}
      busy={submit.busy}
    >
      <PasswordAndCodeForm
        submit={submit}
        submitLabel="Continuar"
        codeHint="El código de tu app actual o uno de recuperación."
        onSubmit={handleConfirm}
        onCancel={onClose}
      >
        <div className="stack stack--tight">
          <p>
            Úsalo si cambias de teléfono o de app. Tu app actual sigue funcionando hasta que
            confirmes la nueva.
          </p>
          <p className="muted small">
            Al confirmar se generan códigos de recuperación nuevos, se olvidan tus dispositivos
            recordados y se cierran tus otras sesiones.
          </p>
        </div>
      </PasswordAndCodeForm>
    </Dialog>
  );
}

import { Dialog, DialogBody } from "../../components/Dialog";
import { TwoFactorSetup } from "../../components/TwoFactorSetup";

/** Propiedades de EnableTwoFactorDialog. */
interface EnableTwoFactorDialogProps {
  /**
   * Se llama al cerrar el diálogo, se haya activado o no la verificación: quien lo abre
   * vuelve a leer el estado de la cuenta.
   */
  onClose: () => void;
}

/** Diálogo de Mi cuenta para activar la verificación en dos pasos. */
export function EnableTwoFactorDialog({ onClose }: EnableTwoFactorDialogProps) {
  return (
    <Dialog
      title="Activar la verificación en dos pasos"
      onClose={onClose}
    >
      <DialogBody>
        <TwoFactorSetup
          onDone={onClose}
          onCancel={onClose}
        />
      </DialogBody>
    </Dialog>
  );
}

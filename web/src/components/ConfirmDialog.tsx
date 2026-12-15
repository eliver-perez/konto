import type { ReactNode } from "react";

import { Button } from "./Button";
import { Dialog, DialogBody, DialogFooter } from "./Dialog";
import { Notice } from "./Notice";

/** Propiedades de ConfirmDialog. */
interface ConfirmDialogProps {
  /** Pregunta o nombre de la acción. */
  title: string;
  /** Texto del botón que confirma. */
  confirmLabel: string;
  /**
   * Texto del botón que cierra sin hacer nada. Por omisión «Cancelar»; se cambia cuando la
   * propia acción se llama «cancelar algo», para que los dos botones no se confundan.
   */
  dismissLabel?: string;
  /** La acción quita o cierra algo: el botón de confirmar va en rojo. */
  danger?: boolean;
  /** La acción está en curso. */
  busy?: boolean;
  /** Mensaje de error si la acción falló. */
  error?: string | null;
  onConfirm: () => void;
  onCancel: () => void;
  /** Explicación de lo que va a pasar. */
  children: ReactNode;
}

/**
 * Diálogo que pide confirmar una acción antes de hacerla. Se usa en las acciones que
 * afectan a otras personas o que no se deshacen con un clic: suspender, desactivar, cerrar
 * sesiones.
 */
export function ConfirmDialog({
  title,
  confirmLabel,
  dismissLabel = "Cancelar",
  danger = false,
  busy = false,
  error,
  onConfirm,
  onCancel,
  children,
}: ConfirmDialogProps) {
  return (
    <Dialog
      title={title}
      onClose={onCancel}
      busy={busy}
    >
      <DialogBody>
        {error && <Notice tone="error">{error}</Notice>}
        <div>{children}</div>
      </DialogBody>
      <DialogFooter>
        <Button
          variant="secondary"
          disabled={busy}
          onClick={onCancel}
        >
          {dismissLabel}
        </Button>
        <Button
          variant={danger ? "danger" : "primary"}
          busy={busy}
          onClick={onConfirm}
        >
          {confirmLabel}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}

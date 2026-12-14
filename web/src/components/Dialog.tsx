import { type ReactNode, type SyntheticEvent, useId, useLayoutEffect, useRef } from "react";

import { CloseIcon } from "./icons";

/** Propiedades de Dialog. */
interface DialogProps {
  /** Título del diálogo. */
  title: string;
  /** Se llama cuando el usuario lo cierra (botón de cerrar o tecla Escape). */
  onClose: () => void;
  /** Hay una operación en curso: mientras tanto no se puede cerrar. */
  busy?: boolean;
  /** Contenido: normalmente un DialogBody y un DialogFooter. */
  children: ReactNode;
}

/**
 * Diálogo modal. Usa el elemento <dialog> del navegador, que ya atrapa el foco, cierra con
 * Escape y deja inerte el resto de la página.
 *
 * Está abierto mientras el componente esté montado: quien lo usa lo dibuja solo cuando
 * hace falta, y así cada apertura empieza con el formulario limpio.
 */
export function Dialog({ title, onClose, busy = false, children }: DialogProps) {
  const element = useRef<HTMLDialogElement>(null);
  const titleId = useId();

  // Efecto de diseño y no normal: su limpieza corre antes de que React quite el elemento de
  // la página, y así el navegador puede devolver el foco al botón que abrió el diálogo.
  useLayoutEffect(() => {
    const dialog = element.current;
    if (dialog === null) {
      return;
    }
    if (!dialog.open) {
      dialog.showModal();
    }
    // El navegador enfoca el primer control, que es el botón de cerrar. En un formulario es
    // mejor empezar en el primer campo.
    const firstField = dialog.querySelector<HTMLElement>(
      ".dialog__body input, .dialog__body select",
    );
    firstField?.focus();
    return () => {
      if (dialog.open) {
        dialog.close();
      }
    };
  }, []);

  /** Tecla Escape: el diálogo se cierra desde el estado de React, no por su cuenta. */
  const handleCancel = (event: SyntheticEvent) => {
    event.preventDefault();
    if (!busy) {
      onClose();
    }
  };

  return (
    <dialog
      ref={element}
      className="dialog"
      aria-labelledby={titleId}
      onCancel={handleCancel}
    >
      <div className="dialog__header">
        <h2 id={titleId}>{title}</h2>
        <button
          type="button"
          className="icon-button"
          aria-label="Cerrar"
          disabled={busy}
          onClick={onClose}
        >
          <CloseIcon />
        </button>
      </div>
      {children}
    </dialog>
  );
}

/** Propiedades de las secciones de un diálogo. */
interface DialogSectionProps {
  children: ReactNode;
}

/** Cuerpo de un diálogo: el texto o los campos. */
export function DialogBody({ children }: DialogSectionProps) {
  return <div className="dialog__body">{children}</div>;
}

/** Pie de un diálogo: los botones, alineados a la derecha. */
export function DialogFooter({ children }: DialogSectionProps) {
  return <div className="dialog__footer">{children}</div>;
}

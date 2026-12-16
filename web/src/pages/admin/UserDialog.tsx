import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { FormError } from "../../components/FormError";
import { Notice } from "../../components/Notice";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import type { AdminUser } from "../../lib/types";
import { InvitationLinkNotice } from "./InvitationLinkNotice";
import { availableUserActions, type UserActionSpec } from "./userActions";
import { UserSummary } from "./UserSummary";

/** Propiedades de UserDialog. */
interface UserDialogProps {
  /** Usuario a administrar. */
  user: AdminUser;
  /** Se llama al cerrar el diálogo. */
  onClose: () => void;
  /** Se llama con el usuario como quedó después de una operación. */
  onChanged: (user: AdminUser) => void;
}

/**
 * Diálogo para administrar a un usuario desde el panel: muestra su situación y las
 * operaciones que le aplican. Cada operación se explica y se confirma antes de hacerse. Si al
 * reenviar una invitación el servidor devuelve el enlace (no hay servidor de correo), se
 * muestra para copiarlo; al cerrar el diálogo ya no se puede volver a ver.
 */
export function UserDialog({ user, onClose, onChanged }: UserDialogProps) {
  // El diálogo guarda su propia copia para mostrar al usuario como quedó tras una operación.
  const [current, setCurrent] = useState(user);
  const [pending, setPending] = useState<UserActionSpec | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const [link, setLink] = useState<string | null>(null);
  const submit = useSubmit();

  /** Ejecuta la operación que se está confirmando. */
  const handleConfirm = (spec: UserActionSpec) => {
    void submit.run(async () => {
      const { invitation_link: shownLink, ...updated } = await endpoints.runUserAction(
        current.id,
        spec.action,
      );
      setCurrent(updated);
      setPending(null);
      setLink(shownLink ?? null);
      setMessage(shownLink === undefined ? spec.done : null);
      onChanged(updated);
    });
  };

  /** Deja de confirmar y vuelve a la lista de operaciones. */
  const handleBack = () => {
    setPending(null);
    submit.clear();
  };

  // Las dos vistas llevan llaves distintas para que el diálogo se abra de nuevo al cambiar
  // de una a otra y el foco empiece otra vez al principio.
  if (pending !== null) {
    return (
      <Dialog
        key="confirm"
        title={`${pending.label}: ${current.name}`}
        onClose={handleBack}
        busy={submit.busy}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <p>{pending.explanation}</p>
        </DialogBody>
        <DialogFooter>
          <Button
            variant="secondary"
            disabled={submit.busy}
            onClick={handleBack}
          >
            Regresar
          </Button>
          <Button
            variant={pending.danger ? "danger" : "primary"}
            busy={submit.busy}
            onClick={() => handleConfirm(pending)}
          >
            {pending.label}
          </Button>
        </DialogFooter>
      </Dialog>
    );
  }

  return (
    <Dialog
      key="summary"
      title={current.name}
      onClose={onClose}
    >
      <DialogBody>
        {message !== null && <Notice tone="success">{message}</Notice>}
        {link !== null && (
          <InvitationLinkNotice
            link={link}
            name={current.name}
          />
        )}
        <UserSummary user={current} />
        <div className="cluster">
          {availableUserActions(current).map((spec) => (
            <Button
              key={spec.action}
              variant={spec.danger ? "danger" : "secondary"}
              small
              onClick={() => {
                setMessage(null);
                setLink(null);
                setPending(spec);
              }}
            >
              {spec.label}
            </Button>
          ))}
        </div>
      </DialogBody>
      <DialogFooter>
        <Button
          variant="secondary"
          onClick={onClose}
        >
          Cerrar
        </Button>
      </DialogFooter>
    </Dialog>
  );
}

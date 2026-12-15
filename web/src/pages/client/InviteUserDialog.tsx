import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import type { ClientUser } from "../../lib/types";

/** Propiedades de InviteUserDialog. */
interface InviteUserDialogProps {
  /** Se llama al cancelar. */
  onClose: () => void;
  /** Se llama con el usuario recién invitado. */
  onInvited: (user: ClientUser) => void;
}

/**
 * Diálogo para invitar a un usuario adicional al cliente (sección 6.3). El usuario recibe
 * por correo un enlace para definir su contraseña. Si el cliente ya llegó a su límite de
 * usuarios, el servidor lo rechaza y aquí se muestra su explicación.
 */
export function InviteUserDialog({ onClose, onInvited }: InviteUserDialogProps) {
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const submit = useSubmit();

  /** Revisa lo evidente y manda la invitación. */
  const handleSubmit = () => {
    const problems: Record<string, string> = {};
    if (name.trim() === "") {
      problems.name = "Escribe el nombre del usuario.";
    }
    if (email.trim() === "") {
      problems.email = "Escribe su correo.";
    }
    if (Object.keys(problems).length > 0) {
      submit.fail(problems);
      return;
    }
    void submit.run(async () => {
      onInvited(await endpoints.inviteClientUser(name.trim(), email.trim()));
    });
  };

  return (
    <Dialog
      title="Invitar usuario"
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <p>
            Recibirá un correo con un enlace para definir su contraseña. Después podrás darle un rol
            en cada espacio.
          </p>
          <FormError error={submit.error} />
          <Field
            label="Nombre"
            value={name}
            onValueChange={setName}
            maxLength={100}
            autoComplete="off"
            error={submit.fields.name}
          />
          <Field
            label="Correo"
            type="email"
            value={email}
            onValueChange={setEmail}
            maxLength={254}
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            error={submit.fields.email}
          />
        </DialogBody>
        <DialogFooter>
          <Button
            variant="secondary"
            disabled={submit.busy}
            onClick={onClose}
          >
            Cancelar
          </Button>
          <Button
            type="submit"
            busy={submit.busy}
          >
            Enviar invitación
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}

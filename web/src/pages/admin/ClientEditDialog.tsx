import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import type { Client, ClientUpdate } from "../../lib/types";
import { ClientLimitFields, EXTRA_USERS_PROBLEM, parseExtraUsers } from "./ClientLimitFields";

/** Propiedades de ClientEditDialog. */
interface ClientEditDialogProps {
  /** Cliente a editar. */
  client: Client;
  /** Se llama al cancelar. */
  onClose: () => void;
  /** Se llama cuando los cambios quedaron guardados. */
  onSaved: () => void;
}

/**
 * Diálogo para cambiar el nombre, el límite de usuarios adicionales o la zona horaria de un
 * cliente. Solo se mandan al servidor los campos que cambiaron, y la bitácora registra el
 * antes y el después de cada uno.
 */
export function ClientEditDialog({ client, onClose, onSaved }: ClientEditDialogProps) {
  const [name, setName] = useState(client.name);
  const [extraUsers, setExtraUsers] = useState(String(client.max_extra_users));
  const [timezone, setTimezone] = useState(client.timezone);
  const submit = useSubmit();

  /** Junta los campos que cambiaron y los guarda. Sin cambios, solo cierra. */
  const handleSubmit = () => {
    const limit = parseExtraUsers(extraUsers);
    if (limit === null) {
      submit.fail({ max_extra_users: EXTRA_USERS_PROBLEM });
      return;
    }
    const changes: ClientUpdate = {};
    if (name.trim() !== client.name) {
      changes.name = name.trim();
    }
    if (limit !== client.max_extra_users) {
      changes.max_extra_users = limit;
    }
    if (timezone !== client.timezone) {
      changes.timezone = timezone;
    }
    if (Object.keys(changes).length === 0) {
      onClose();
      return;
    }
    void submit.run(async () => {
      await endpoints.updateClient(client.id, changes);
      onSaved();
    });
  };

  return (
    <Dialog
      title="Editar cliente"
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <Field
            label="Nombre del cliente"
            value={name}
            onValueChange={setName}
            maxLength={100}
            autoComplete="off"
            error={submit.fields.name}
          />
          <ClientLimitFields
            extraUsers={extraUsers}
            onExtraUsersChange={setExtraUsers}
            timezone={timezone}
            onTimezoneChange={setTimezone}
            errors={submit.fields}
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
            Guardar cambios
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}

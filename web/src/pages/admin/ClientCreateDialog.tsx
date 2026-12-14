import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import { DEFAULT_TIMEZONE } from "../../lib/timezones";
import type { Client } from "../../lib/types";
import { ClientLimitFields, EXTRA_USERS_PROBLEM, parseExtraUsers } from "./ClientLimitFields";

/** Usuarios adicionales de un cliente nuevo. Coincide con el valor por omisión del servidor. */
const DEFAULT_EXTRA_USERS = "2";

/** Propiedades de ClientCreateDialog. */
interface ClientCreateDialogProps {
  /** Se llama al cancelar. */
  onClose: () => void;
  /** Se llama con el cliente recién creado. */
  onCreated: (client: Client) => void;
}

/**
 * Diálogo para dar de alta un cliente con su titular (sección 16). El titular recibe por
 * correo la invitación para definir su contraseña.
 */
export function ClientCreateDialog({ onClose, onCreated }: ClientCreateDialogProps) {
  const [name, setName] = useState("");
  const [ownerName, setOwnerName] = useState("");
  const [ownerEmail, setOwnerEmail] = useState("");
  const [extraUsers, setExtraUsers] = useState(DEFAULT_EXTRA_USERS);
  const [timezone, setTimezone] = useState(DEFAULT_TIMEZONE);
  const submit = useSubmit();

  /** Revisa el límite de usuarios y crea el cliente. Lo demás lo valida el servidor. */
  const handleSubmit = () => {
    const limit = parseExtraUsers(extraUsers);
    if (limit === null) {
      submit.fail({ max_extra_users: EXTRA_USERS_PROBLEM });
      return;
    }
    void submit.run(async () => {
      const client = await endpoints.createClient({
        name: name.trim(),
        owner_name: ownerName.trim(),
        owner_email: ownerEmail.trim(),
        max_extra_users: limit,
        timezone,
      });
      onCreated(client);
    });
  };

  return (
    <Dialog
      title="Nuevo cliente"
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
            hint="La familia, persona o negocio que usará Konto."
            error={submit.fields.name}
          />
          <Field
            label="Nombre del titular"
            value={ownerName}
            onValueChange={setOwnerName}
            maxLength={100}
            autoComplete="off"
            error={submit.fields.owner_name}
          />
          <Field
            label="Correo del titular"
            type="email"
            value={ownerEmail}
            onValueChange={setOwnerEmail}
            inputMode="email"
            autoCapitalize="none"
            autoComplete="off"
            spellCheck={false}
            hint="Ahí le llegará la invitación para definir su contraseña."
            error={submit.fields.owner_email}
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
            Crear cliente
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}

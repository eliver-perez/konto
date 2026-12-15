import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField } from "../../components/SelectField";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import { timezoneOptions } from "../../lib/timezones";
import type { Space } from "../../lib/types";

/** Propiedades de SpaceCreateDialog. */
interface SpaceCreateDialogProps {
  /** Zona horaria del cliente: la que se propone para el espacio nuevo. */
  defaultTimezone: string;
  /** Se llama al cancelar. */
  onClose: () => void;
  /** Se llama con el espacio recién creado. */
  onCreated: (space: Space) => void;
}

/**
 * Diálogo para crear un espacio en el cliente. Un espacio reúne las cuentas y los
 * movimientos de una casa o de un negocio; su zona horaria decide en qué día cae cada cosa.
 */
export function SpaceCreateDialog({ defaultTimezone, onClose, onCreated }: SpaceCreateDialogProps) {
  const [name, setName] = useState("");
  const [timezone, setTimezone] = useState(defaultTimezone);
  const submit = useSubmit();

  /** Revisa lo evidente y crea el espacio. */
  const handleSubmit = () => {
    if (name.trim() === "") {
      submit.fail({ name: "Escribe el nombre del espacio." });
      return;
    }
    void submit.run(async () => {
      onCreated(await endpoints.createSpace({ name: name.trim(), timezone }));
    });
  };

  return (
    <Dialog
      title="Crear espacio"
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
            label="Nombre del espacio"
            value={name}
            onValueChange={setName}
            maxLength={100}
            autoComplete="off"
            hint="Por ejemplo: Casa o Negocio."
            error={submit.fields.name}
          />
          <SelectField
            label="Zona horaria"
            value={timezone}
            options={timezoneOptions(timezone)}
            onValueChange={setTimezone}
            hint="Con ella se decide a qué día pertenece cada movimiento."
            error={submit.fields.timezone}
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
            Crear espacio
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}

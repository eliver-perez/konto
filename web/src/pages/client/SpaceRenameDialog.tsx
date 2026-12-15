import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import type { Space } from "../../lib/types";

/** Propiedades de SpaceRenameDialog. */
interface SpaceRenameDialogProps {
  /** Espacio a renombrar. */
  space: Space;
  /** Se llama al cancelar, o al guardar sin haber cambiado nada. */
  onClose: () => void;
  /** Se llama cuando el nombre nuevo quedó guardado. */
  onRenamed: (space: Space) => void;
}

/** Diálogo para cambiar el nombre de un espacio. El cambio queda en la bitácora del espacio. */
export function SpaceRenameDialog({ space, onClose, onRenamed }: SpaceRenameDialogProps) {
  const [name, setName] = useState(space.name);
  const submit = useSubmit();

  /** Guarda el nombre nuevo. Si no cambió, solo cierra. */
  const handleSubmit = () => {
    const next = name.trim();
    if (next === "") {
      submit.fail({ name: "Escribe el nombre del espacio." });
      return;
    }
    if (next === space.name) {
      onClose();
      return;
    }
    void submit.run(async () => {
      onRenamed(await endpoints.renameSpace(space.id, next));
    });
  };

  return (
    <Dialog
      title="Renombrar espacio"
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
            error={submit.fields.name}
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
            Guardar
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}

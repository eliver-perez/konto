import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import { addTaxId } from "../../lib/cfdiEndpoints";
import type { AddedTaxId } from "../../lib/cfdiTypes";

/** Propiedades de TaxIdDialog. */
interface TaxIdDialogProps {
  spaceId: string;
  onClose: () => void;
  onSaved: (taxId: AddedTaxId) => void;
}

/**
 * Agregar un RFC al espacio (paso 4 del prompt de la etapa 7): el RFC, con el formato del SAT, y un
 * nombre opcional para reconocerlo. El servidor lo pasa a mayúsculas y rechaza los genéricos y los
 * repetidos.
 */
export function TaxIdDialog({ spaceId, onClose, onSaved }: TaxIdDialogProps) {
  const [rfc, setRfc] = useState("");
  const [name, setName] = useState("");
  const submit = useSubmit();

  /** Revisa que haya RFC y lo manda. */
  const handleSubmit = () => {
    if (rfc.trim() === "") {
      submit.fail({ rfc: "Escribe el RFC." });
      return;
    }
    void submit.run(async () => {
      onSaved(await addTaxId(spaceId, { rfc, name }));
    });
  };

  return (
    <Dialog
      title="Agregar RFC"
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
            label="RFC"
            value={rfc}
            onValueChange={(value) => setRfc(value.toUpperCase())}
            autoComplete="off"
            maxLength={16}
            code
            hint="12 caracteres si es persona moral, 13 si es persona física."
            error={submit.fields.rfc}
          />
          <Field
            label="Nombre (opcional)"
            value={name}
            onValueChange={setName}
            maxLength={300}
            hint="La razón social o el nombre, para reconocerlo en la lista."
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
            Agregar
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}

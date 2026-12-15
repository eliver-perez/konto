import { useState } from "react";

import { Button } from "../../components/Button";
import { Checkbox } from "../../components/Checkbox";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField } from "../../components/SelectField";
import { useSubmit } from "../../hooks/useSubmit";
import { createPlastic, updatePlastic } from "../../lib/ledgerEndpoints";
import { personOptions } from "../../lib/ledgerOptions";
import type { Account, Plastic } from "../../lib/ledgerTypes";
import type { Person } from "../../lib/types";

/** Propiedades de PlasticDialog. */
interface PlasticDialogProps {
  spaceId: string;
  /** Tarjeta del plástico. */
  card: Account;
  /** Plástico a editar. Sin él, el diálogo agrega uno. */
  plastic?: Plastic;
  people: ReadonlyArray<Person>;
  onClose: () => void;
  onSaved: (plastic: Plastic) => void;
}

/**
 * Diálogo para agregar o editar un plástico de una tarjeta: de quién es (sus compras se le
 * atribuyen al capturar), sus últimos 4 dígitos y un nombre opcional. Si la tarjeta no tiene
 * plástico titular, el primero que se agrega puede serlo; los demás son adicionales.
 */
export function PlasticDialog({
  spaceId,
  card,
  plastic,
  people,
  onClose,
  onSaved,
}: PlasticDialogProps) {
  const hasHolder = (card.plastics ?? []).some(
    (item) => !item.is_additional && item.archived_at === null,
  );
  const [person, setPerson] = useState(plastic?.person_id ?? "");
  const [last4, setLast4] = useState(plastic?.last4 ?? "");
  const [label, setLabel] = useState(plastic?.label ?? "");
  const [additional, setAdditional] = useState(plastic?.is_additional ?? hasHolder);
  const submit = useSubmit();

  /** Manda el alta o la edición completa. */
  const handleSubmit = () => {
    if (person === "") {
      submit.fail({ person_id: "Elige de quién es el plástico." });
      return;
    }
    const fields = { person_id: person, last4: last4.trim(), label: label.trim() };
    void submit.run(async () => {
      onSaved(
        plastic === undefined
          ? await createPlastic(spaceId, card.id, { ...fields, is_additional: additional })
          : await updatePlastic(spaceId, card.id, plastic.id, fields),
      );
    });
  };

  return (
    <Dialog
      title={plastic === undefined ? "Agregar plástico" : "Editar plástico"}
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <SelectField
            label="De quién es"
            value={person}
            options={[
              { value: "", label: "Elige una persona" },
              ...personOptions(people, plastic?.person_id),
            ]}
            onValueChange={setPerson}
            error={submit.fields.person_id}
          />
          <Field
            label="Últimos 4 dígitos"
            value={last4}
            onValueChange={setLast4}
            inputMode="numeric"
            maxLength={4}
            autoComplete="off"
            error={submit.fields.last4}
          />
          <Field
            label="Nombre del plástico"
            value={label}
            onValueChange={setLabel}
            maxLength={50}
            autoComplete="off"
            hint="Opcional, por ejemplo «Digital»."
            error={submit.fields.label}
          />
          {plastic === undefined && (
            <Checkbox
              checked={additional}
              onCheckedChange={setAdditional}
              disabled={hasHolder}
            >
              Es adicional
            </Checkbox>
          )}
          {submit.fields.is_additional && (
            <p className="field__error">{submit.fields.is_additional}</p>
          )}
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
            {plastic === undefined ? "Agregar" : "Guardar"}
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}

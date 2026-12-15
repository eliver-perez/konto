import { useState } from "react";

import { Button } from "../../components/Button";
import { Checkbox } from "../../components/Checkbox";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import { createBank, updateBank } from "../../lib/ledgerEndpoints";
import type { Bank, BankInput } from "../../lib/ledgerTypes";

/** Propiedades de BankDialog. */
interface BankDialogProps {
  /** Banco a editar. Sin él, el diálogo agrega uno. */
  bank?: Bank;
  /** Se llama al cancelar, o al guardar sin cambios. */
  onClose: () => void;
  /** Se llama con el banco como quedó. */
  onSaved: (bank: Bank) => void;
}

/**
 * Diálogo del panel para agregar o editar un banco del catálogo: nombre, nombre corto (el que
 * se ve en las listas), orden y si se ofrece al dar de alta cuentas. En la edición solo se
 * mandan los campos que cambiaron.
 */
export function BankDialog({ bank, onClose, onSaved }: BankDialogProps) {
  const [name, setName] = useState(bank?.name ?? "");
  const [shortName, setShortName] = useState(bank?.short_name ?? "");
  const [sortOrder, setSortOrder] = useState(bank === undefined ? "" : String(bank.sort_order));
  const [active, setActive] = useState(bank?.active ?? true);
  const submit = useSubmit();

  /** Revisa lo evidente y manda el alta o los cambios. */
  const handleSubmit = () => {
    const order = sortOrder.trim() === "" ? undefined : Number(sortOrder);
    if (order !== undefined && !Number.isInteger(order)) {
      submit.fail({ sort_order: "Escribe un número entero." });
      return;
    }
    const input: BankInput = { name: name.trim(), short_name: shortName.trim(), active };
    if (order !== undefined) {
      input.sort_order = order;
    }
    if (bank === undefined) {
      void submit.run(async () => onSaved(await createBank(input)));
      return;
    }
    const changes: Partial<BankInput> = {};
    if (input.name !== bank.name) changes.name = input.name;
    if (input.short_name !== bank.short_name) changes.short_name = input.short_name;
    if (active !== bank.active) changes.active = active;
    if (order !== undefined && order !== bank.sort_order) changes.sort_order = order;
    if (Object.keys(changes).length === 0) {
      onClose();
      return;
    }
    void submit.run(async () => onSaved(await updateBank(bank.id, changes)));
  };

  return (
    <Dialog
      title={bank === undefined ? "Agregar banco" : "Editar banco"}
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
            label="Nombre"
            value={name}
            onValueChange={setName}
            maxLength={100}
            autoComplete="off"
            error={submit.fields.name}
          />
          <Field
            label="Nombre corto"
            value={shortName}
            onValueChange={setShortName}
            maxLength={30}
            autoComplete="off"
            hint="El que se ve en las listas, como «BBVA»."
            error={submit.fields.short_name}
          />
          <Field
            label="Orden"
            value={sortOrder}
            onValueChange={setSortOrder}
            inputMode="numeric"
            hint={bank === undefined ? "Vacío lo pone al final." : undefined}
            error={submit.fields.sort_order}
          />
          <Checkbox
            checked={active}
            onCheckedChange={setActive}
          >
            Se ofrece al dar de alta cuentas
          </Checkbox>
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
            {bank === undefined ? "Agregar" : "Guardar"}
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}

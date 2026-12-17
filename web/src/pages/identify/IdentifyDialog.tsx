import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField } from "../../components/SelectField";
import { useSubmit } from "../../hooks/useSubmit";
import { formatDate } from "../../lib/dates";
import { identifyTransaction } from "../../lib/ledgerEndpoints";
import { categoryOptions, personOptions } from "../../lib/ledgerOptions";
import type { Category, IdentifyInput, Transaction } from "../../lib/ledgerTypes";
import { movementTitle } from "../../lib/movements";
import type { Person } from "../../lib/types";
import { categoryKindOf, takesCategory } from "./identifyRules";

/** Propiedades de IdentifyDialog. */
interface IdentifyDialogProps {
  spaceId: string;
  transaction: Transaction;
  categories: ReadonlyArray<Category>;
  people: ReadonlyArray<Person>;
  onClose: () => void;
  /** Se llama con el movimiento como quedó. */
  onSaved: (saved: Transaction) => void;
}

/**
 * Edición rápida de un movimiento «Por identificar» (sección 15.3): solo su categoría y su
 * persona. Con las dos, el servidor lo deja confirmado. La categoría se elige de la clase del
 * movimiento (de ingreso para un ingreso, de gasto para lo demás).
 */
export function IdentifyDialog({
  spaceId,
  transaction,
  categories,
  people,
  onClose,
  onSaved,
}: IdentifyDialogProps) {
  const [categoryId, setCategoryId] = useState(transaction.category_id ?? "");
  const [personId, setPersonId] = useState(transaction.person_id ?? "");
  const submit = useSubmit();
  const withCategory = takesCategory(transaction);

  /** Manda lo elegido; lo que se deja vacío se queda como está. */
  const handleSubmit = () => {
    const input: IdentifyInput = {};
    if (withCategory && categoryId !== "") {
      input.category_id = categoryId;
    }
    if (personId !== "") {
      input.person_id = personId;
    }
    void submit.run(async () => {
      onSaved(await identifyTransaction(spaceId, transaction.id, input));
    });
  };

  return (
    <Dialog
      title="Identificar el movimiento"
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <p>
            {formatDate(transaction.date)} · {movementTitle(transaction)} ·{" "}
            {transaction.account_name}
          </p>
          {withCategory && (
            <SelectField
              label="Categoría"
              value={categoryId}
              options={[
                { value: "", label: "Elige una categoría" },
                ...categoryOptions(
                  categories,
                  categoryKindOf(transaction),
                  transaction.category_id ?? "",
                ),
              ]}
              onValueChange={setCategoryId}
              error={submit.fields.category_id}
            />
          )}
          <SelectField
            label="Persona"
            value={personId}
            options={[
              { value: "", label: "Elige una persona" },
              ...personOptions(people, transaction.person_id ?? ""),
            ]}
            onValueChange={setPersonId}
            error={submit.fields.person_id}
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

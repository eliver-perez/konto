import { useState } from "react";

import { Button } from "../../components/Button";
import { Checkbox } from "../../components/Checkbox";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { Money } from "../../components/Money";
import { SelectField } from "../../components/SelectField";
import type { LedgerOptions } from "../../hooks/useLedgerOptions";
import { useSubmit } from "../../hooks/useSubmit";
import { createCfdiTransaction } from "../../lib/cfdiEndpoints";
import { CFDI_TRANSACTION_LABELS, cfdiAmount, cfdiDate } from "../../lib/cfdiLabels";
import type { CfdiDetail, CfdiTransactionType } from "../../lib/cfdiTypes";
import { accountOptions, categoryOptions, personOptions } from "../../lib/ledgerOptions";

/** Propiedades de CfdiTransactionDialog. */
interface CfdiTransactionDialogProps {
  spaceId: string;
  document: CfdiDetail;
  /** Tipo de movimiento que le toca al CFDI (no vacío: el CFDI tiene sentido). */
  type: CfdiTransactionType;
  options: LedgerOptions;
  onClose: () => void;
  onSaved: (detail: CfdiDetail) => void;
}

/**
 * Crear el movimiento de un CFDI (paso 8 del prompt): el tipo, el importe y la moneda salen del
 * CFDI; aquí se elige la cuenta y, si se quiere, la fecha, la descripción, la categoría, la persona
 * y si es de negocio (marcado por omisión). En una cuenta en pesos, un CFDI en otra moneda entra con
 * su tipo de cambio. Al guardar, el CFDI queda ligado al movimiento nuevo.
 */
export function CfdiTransactionDialog({
  spaceId,
  document,
  type,
  options,
  onClose,
  onSaved,
}: CfdiTransactionDialogProps) {
  const amount = cfdiAmount(document);
  const [accountId, setAccountId] = useState("");
  const [date, setDate] = useState(cfdiDate(document));
  const [description, setDescription] = useState("");
  const [categoryId, setCategoryId] = useState("");
  const [personId, setPersonId] = useState("");
  const [isBusiness, setIsBusiness] = useState(true);
  const submit = useSubmit();
  const categoryKind = type === "income" ? "income" : "expense";

  /** Manda el movimiento; lo vacío lo propone el servidor. */
  const handleSubmit = () => {
    if (accountId === "") {
      submit.fail({ account_id: "Elige la cuenta del movimiento." });
      return;
    }
    void submit.run(async () => {
      onSaved(
        await createCfdiTransaction(spaceId, document.id, {
          account_id: accountId,
          date,
          description,
          category_id: categoryId,
          person_id: personId,
          is_business: isBusiness,
        }),
      );
    });
  };

  return (
    <Dialog
      title={`Crear ${CFDI_TRANSACTION_LABELS[type]}`}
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
            Importe del CFDI:{" "}
            <Money
              cents={amount.cents}
              currency={amount.currency}
            />
          </p>
          <SelectField
            label="Cuenta"
            value={accountId}
            options={[
              { value: "", label: "Elige una cuenta" },
              ...accountOptions(options.accounts),
            ]}
            onValueChange={setAccountId}
            hint={
              amount.currency === "MXN"
                ? undefined
                : `En una cuenta en pesos entra con el tipo de cambio del CFDI; también puedes elegir una cuenta en ${amount.currency}.`
            }
            error={submit.fields.account_id}
          />
          <Field
            label="Fecha"
            type="date"
            value={date}
            onValueChange={setDate}
            error={submit.fields.date}
          />
          <Field
            label="Descripción"
            value={description}
            onValueChange={setDescription}
            hint="Vacía, Konto pone el tipo, el folio y la otra parte."
            error={submit.fields.description}
          />
          <SelectField
            label="Categoría"
            value={categoryId}
            options={[
              { value: "", label: "La que propongan las reglas" },
              ...categoryOptions(options.categories, categoryKind),
            ]}
            onValueChange={setCategoryId}
            error={submit.fields.category_id}
          />
          <SelectField
            label="Persona"
            value={personId}
            options={[{ value: "", label: "Quien captura" }, ...personOptions(options.people)]}
            onValueChange={setPersonId}
            error={submit.fields.person_id}
          />
          <Checkbox
            checked={isBusiness}
            onCheckedChange={setIsBusiness}
          >
            Es de negocio
          </Checkbox>
          {submit.fields.amount_cents !== undefined && (
            <p className="field__error">{submit.fields.amount_cents}</p>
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
            Crear y ligar
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}

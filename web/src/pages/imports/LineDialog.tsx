import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { Notice } from "../../components/Notice";
import { SelectField, type SelectOption } from "../../components/SelectField";
import { useSubmit } from "../../hooks/useSubmit";
import { formatDate } from "../../lib/dates";
import { centsToInput, formatMoney, parseAmount } from "../../lib/format";
import { updateImportLine } from "../../lib/importEndpoints";
import { DECISION_LABELS, LINE_KIND_LABELS, MATCH_REASON_LABELS } from "../../lib/importLabels";
import type {
  ImportAccountKind,
  ImportLine,
  LineDecision,
  LineDirection,
  LineKind,
} from "../../lib/importTypes";
import { categoryOptions, personOptions } from "../../lib/ledgerOptions";
import type { Category } from "../../lib/ledgerTypes";
import type { Person } from "../../lib/types";

/** Propiedades de LineDialog. */
interface LineDialogProps {
  spaceId: string;
  importId: string;
  accountKind: ImportAccountKind;
  line: ImportLine;
  categories: ReadonlyArray<Category>;
  people: ReadonlyArray<Person>;
  onClose: () => void;
  onSaved: (line: ImportLine) => void;
}

/**
 * Clase de categoría de una línea al importarse, como la decide el servidor: un pago no lleva;
 * lo que entra a una cuenta de débito es ingreso; lo demás, gasto.
 */
export function lineCategoryKind(
  accountKind: ImportAccountKind,
  kind: LineKind,
  direction: LineDirection,
): "expense" | "income" | null {
  if (kind === "payment") {
    return null;
  }
  return direction === "in" && accountKind !== "credit_card" ? "income" : "expense";
}

/** Texto del movimiento parecido: «13 oct 2026 · GASOLINA · $850.00 (Capturado a mano)». */
export function matchText(line: ImportLine): string {
  if (line.match === null) {
    return "";
  }
  const { match } = line;
  const category = match.category_name === null ? "" : ` · ${match.category_name}`;
  return `${formatDate(match.date)} · ${match.description || "Sin descripción"} · ${formatMoney(match.amount_cents)}${category} (${MATCH_REASON_LABELS[match.reason]})`;
}

/**
 * Corrección de una línea en la vista previa (sección 10.7): fecha, descripción, importe, cargo o
 * abono, clase, categoría, persona y decisión. Se ofrece unir solo si hay un movimiento parecido,
 * y una línea que ya entró con otra importación solo se omite.
 */
export function LineDialog({
  spaceId,
  importId,
  accountKind,
  line,
  categories,
  people,
  onClose,
  onSaved,
}: LineDialogProps) {
  const [date, setDate] = useState(line.date);
  const [description, setDescription] = useState(line.description);
  const [amount, setAmount] = useState(centsToInput(line.amount_cents));
  const [direction, setDirection] = useState<LineDirection>(line.direction);
  const [kind, setKind] = useState<LineKind>(line.kind);
  const [categoryId, setCategoryId] = useState(line.category_id ?? "");
  const [personId, setPersonId] = useState(line.person_id ?? "");
  const [decision, setDecision] = useState<LineDecision>(line.decision);
  const submit = useSubmit();

  const categoryKind = lineCategoryKind(accountKind, kind, direction);
  const kindChoices: SelectOption<LineKind>[] = [
    { value: "movement", label: LINE_KIND_LABELS.movement },
  ];
  if (accountKind === "credit_card" && direction === "in") {
    kindChoices.push({ value: "payment", label: LINE_KIND_LABELS.payment });
  }
  if (line.installment_months !== null && direction === "out") {
    kindChoices.push({
      value: "installment",
      label: `${LINE_KIND_LABELS.installment} ${line.installment_number} de ${line.installment_months}`,
    });
  }
  const duplicate = line.match?.reason === "duplicate";
  const decisionChoices: SelectOption<LineDecision>[] = duplicate
    ? [{ value: "skip", label: DECISION_LABELS.skip }]
    : [
        { value: "import", label: "Importar como movimiento nuevo" },
        { value: "skip", label: DECISION_LABELS.skip },
        ...(line.match === null
          ? []
          : [{ value: "merge" as const, label: "Unir al movimiento que ya existe" }]),
      ];

  /** Cambia cargo o abono; una clase que ya no aplica vuelve a movimiento. */
  const changeDirection = (value: LineDirection) => {
    setDirection(value);
    if ((kind === "payment" && value !== "in") || (kind === "installment" && value !== "out")) {
      setKind("movement");
    }
  };

  /** Revisa el importe y guarda la línea. */
  const handleSubmit = () => {
    const cents = parseAmount(amount);
    if (cents === null || cents <= 0) {
      submit.fail({ amount_cents: "Escribe un importe mayor que cero, como 1500.00." });
      return;
    }
    void submit.run(async () => {
      onSaved(
        await updateImportLine(spaceId, importId, line.id, {
          date,
          description: description.trim(),
          amount_cents: cents,
          direction,
          kind,
          category_id: categoryKind === null || categoryId === "" ? null : categoryId,
          person_id: personId === "" ? null : personId,
          decision,
        }),
      );
    });
  };

  return (
    <Dialog
      title={`Línea ${line.line_no}`}
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          {line.match !== null && <Notice title="Se parece a">{matchText(line)}</Notice>}
          <SelectField
            label="Decisión"
            value={decision}
            options={decisionChoices}
            onValueChange={setDecision}
            error={submit.fields.decision}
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
            maxLength={500}
            autoComplete="off"
            error={submit.fields.description}
          />
          <Field
            label="Importe"
            value={amount}
            onValueChange={setAmount}
            inputMode="decimal"
            autoComplete="off"
            error={submit.fields.amount_cents}
          />
          <SelectField
            label="Sentido"
            value={direction}
            options={[
              { value: "out", label: accountKind === "credit_card" ? "Cargo" : "Retiro" },
              { value: "in", label: accountKind === "credit_card" ? "Abono" : "Depósito" },
            ]}
            onValueChange={changeDirection}
            error={submit.fields.direction}
          />
          <SelectField
            label="Clase"
            value={kind}
            options={kindChoices}
            onValueChange={setKind}
            error={submit.fields.kind}
          />
          {categoryKind !== null && (
            <SelectField
              label="Categoría"
              value={categoryId}
              options={[
                { value: "", label: "Sin categoría (por identificar)" },
                ...categoryOptions(categories, categoryKind, line.category_id ?? ""),
              ]}
              onValueChange={setCategoryId}
              error={submit.fields.category_id}
            />
          )}
          <SelectField
            label="Persona"
            value={personId}
            options={[
              { value: "", label: "Sin persona (por identificar)" },
              ...personOptions(people, line.person_id ?? ""),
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

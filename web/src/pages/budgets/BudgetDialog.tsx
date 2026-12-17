import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField } from "../../components/SelectField";
import type { LedgerOptions } from "../../hooks/useLedgerOptions";
import { useSubmit } from "../../hooks/useSubmit";
import { createBudget, updateBudget } from "../../lib/analysisEndpoints";
import type { Budget, BudgetInput } from "../../lib/analysisTypes";
import { centsToInput, parseAmount } from "../../lib/format";
import { categoryOptions } from "../../lib/ledgerOptions";

/** Qué hace el diálogo: poner un tope nuevo o cambiar uno. */
export type BudgetDialogMode = { kind: "create" } | { kind: "edit"; budget: Budget };

/** Propiedades de BudgetDialog. */
interface BudgetDialogProps {
  spaceId: string;
  mode: BudgetDialogMode;
  options: LedgerOptions;
  /** Categorías que ya tienen tope: no se ofrecen en el alta. */
  taken: ReadonlySet<string>;
  /** Moneda base del espacio, la del tope. */
  currency: string;
  onClose: () => void;
  onSaved: (budget: Budget) => void;
}

/**
 * Diálogo de un tope (sección 13.1): la categoría de gasto (incluye sus subcategorías), el tope
 * del mes en la moneda base y el porcentaje del primer aviso (80 % si no se cambia; el segundo
 * es al 100 %). La categoría se elige solo en el alta.
 */
export function BudgetDialog({
  spaceId,
  mode,
  options,
  taken,
  currency,
  onClose,
  onSaved,
}: BudgetDialogProps) {
  const budget = mode.kind === "edit" ? mode.budget : undefined;
  const [categoryId, setCategoryId] = useState("");
  const [limit, setLimit] = useState(centsToInput(budget?.monthly_limit_cents));
  const [percent, setPercent] = useState(String(budget?.alert_at_percent ?? 80));
  const submit = useSubmit();
  const categories = categoryOptions(options.categories, "expense").filter(
    (option) => !taken.has(option.value),
  );

  /** Revisa el importe y el porcentaje y manda el alta o el cambio. */
  const handleSubmit = () => {
    const cents = parseAmount(limit);
    const problems: Record<string, string> = {};
    if (cents === null || cents <= 0) {
      problems.monthly_limit_cents = "Escribe el tope del mes, como 3000.00.";
    }
    if (!/^\d{1,2}$/.test(percent.trim())) {
      problems.alert_at_percent = "Escribe un porcentaje del 1 al 99, como 80.";
    }
    if (mode.kind === "create" && categoryId === "") {
      problems.category_id = "Elige la categoría.";
    }
    if (cents === null || Object.keys(problems).length > 0) {
      submit.fail(problems);
      return;
    }
    const input: BudgetInput = {
      monthly_limit_cents: cents,
      alert_at_percent: Number(percent.trim()),
    };
    void submit.run(async () => {
      if (mode.kind === "edit") {
        onSaved(await updateBudget(spaceId, mode.budget.id, input));
      } else {
        onSaved(await createBudget(spaceId, { ...input, category_id: categoryId }));
      }
    });
  };

  return (
    <Dialog
      title={budget === undefined ? "Poner tope" : `Tope de ${budget.category_name}`}
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          {mode.kind === "create" && (
            <SelectField
              label="Categoría"
              value={categoryId}
              options={[{ value: "", label: "Elige una categoría" }, ...categories]}
              onValueChange={setCategoryId}
              hint="El tope incluye sus subcategorías."
              error={submit.fields.category_id}
            />
          )}
          <Field
            label={`Tope del mes (${currency})`}
            value={limit}
            onValueChange={setLimit}
            inputMode="decimal"
            autoComplete="off"
            error={submit.fields.monthly_limit_cents}
          />
          <Field
            label="Primer aviso al (%)"
            value={percent}
            onValueChange={setPercent}
            inputMode="numeric"
            autoComplete="off"
            hint="Te avisamos por correo al llegar a este porcentaje y al 100 %, una vez al mes."
            error={submit.fields.alert_at_percent}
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
            disabled={submit.busy}
          >
            Guardar
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}

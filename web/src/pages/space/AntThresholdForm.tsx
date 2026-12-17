import { useState } from "react";

import { Button } from "../../components/Button";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { Notice } from "../../components/Notice";
import { useSubmit } from "../../hooks/useSubmit";
import { updateAnalysisSettings } from "../../lib/analysisEndpoints";
import type { AnalysisSettings } from "../../lib/analysisTypes";
import { centsToInput, parseAmount } from "../../lib/format";

/** Propiedades de AntThresholdForm. */
interface AntThresholdFormProps {
  spaceId: string;
  /** Moneda base del espacio, la del umbral. */
  currency: string;
  /** Umbral guardado, en centavos: con él empieza el campo. */
  savedCents: number;
  /** Recibe los ajustes como quedaron guardados. */
  onSaved: (settings: AnalysisSettings) => void;
}

/**
 * Formulario del umbral de gasto hormiga: un importe en la moneda base, de $1 a $10,000 (el
 * servidor revisa el rango). El botón se activa solo si el importe cambió.
 */
export function AntThresholdForm({
  spaceId,
  currency,
  savedCents,
  onSaved,
}: AntThresholdFormProps) {
  const [threshold, setThreshold] = useState(centsToInput(savedCents));
  const [saved, setSaved] = useState(false);
  const submit = useSubmit();

  /** Revisa el importe y guarda el umbral. */
  const handleSubmit = () => {
    setSaved(false);
    const cents = parseAmount(threshold);
    if (cents === null || cents <= 0) {
      submit.fail({ ant_expense_threshold_cents: "Escribe un importe, como 200.00." });
      return;
    }
    void submit.run(async () => {
      onSaved(await updateAnalysisSettings(spaceId, cents));
      setSaved(true);
    });
  };

  return (
    <Form onSubmit={handleSubmit}>
      {saved && <Notice tone="success">El umbral de gasto hormiga quedó guardado.</Notice>}
      <FormError error={submit.error} />
      <Field
        label={`Umbral de gasto hormiga (${currency})`}
        value={threshold}
        onValueChange={setThreshold}
        inputMode="decimal"
        autoComplete="off"
        hint="Los gastos de menos de este importe cuentan como compras chicas en «Fugas del mes». Va de $1 a $10,000."
        error={submit.fields.ant_expense_threshold_cents}
      />
      <div>
        <Button
          type="submit"
          busy={submit.busy}
          disabled={parseAmount(threshold) === savedCents}
        >
          Guardar
        </Button>
      </div>
    </Form>
  );
}

import { Field } from "../../components/Field";
import { SelectField } from "../../components/SelectField";

/** Datos del ciclo de una tarjeta como los escribe el usuario. */
export interface CardCycle {
  /** Límite de crédito, como texto de importe. Vacío si no se indica. */
  limit: string;
  statementDay: string;
  rule: string;
  dueDays: string;
  dueDay: string;
}

/** Propiedades de CardCycleFields. */
interface CardCycleFieldsProps {
  value: CardCycle;
  onChange: (value: CardCycle) => void;
  /** Mensajes de error del servidor por campo. */
  errors: Record<string, string>;
}

/**
 * Campos de una tarjeta de crédito: límite, día de corte y cómo se calcula el límite de pago
 * (unos días después del corte o un día fijo del mes, según el banco).
 */
export function CardCycleFields({ value, onChange, errors }: CardCycleFieldsProps) {
  /** Cambia un campo del ciclo. */
  const set = (field: keyof CardCycle) => (text: string) => onChange({ ...value, [field]: text });
  return (
    <>
      <Field
        label="Límite de crédito"
        value={value.limit}
        onValueChange={set("limit")}
        inputMode="decimal"
        autoComplete="off"
        hint="Opcional."
        error={errors.credit_limit_cents}
      />
      <Field
        label="Día de corte"
        value={value.statementDay}
        onValueChange={set("statementDay")}
        inputMode="numeric"
        maxLength={2}
        error={errors.statement_day}
      />
      <SelectField
        label="Límite de pago"
        value={value.rule}
        options={[
          { value: "days_after_statement", label: "Días después del corte" },
          { value: "fixed_day", label: "Un día fijo del mes" },
        ]}
        onValueChange={set("rule")}
        error={errors.payment_due_rule}
      />
      {value.rule === "days_after_statement" ? (
        <Field
          label="Días para pagar después del corte"
          value={value.dueDays}
          onValueChange={set("dueDays")}
          inputMode="numeric"
          maxLength={2}
          error={errors.payment_due_days}
        />
      ) : (
        <Field
          label="Día del límite de pago"
          value={value.dueDay}
          onValueChange={set("dueDay")}
          inputMode="numeric"
          maxLength={2}
          error={errors.payment_due_day}
        />
      )}
    </>
  );
}

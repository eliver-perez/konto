import { useId } from "react";

import { describedBy, FieldShell } from "./FieldShell";

/** Una opción de la lista. */
export interface SelectOption<Value extends string> {
  value: Value;
  label: string;
}

/** Propiedades de SelectField. */
interface SelectFieldProps<Value extends string> {
  /** Texto de la etiqueta. */
  label: string;
  /** Valor elegido. */
  value: Value;
  /** Opciones de la lista. */
  options: ReadonlyArray<SelectOption<Value>>;
  /** Se llama con el valor nuevo cuando el usuario elige otra opción. */
  onValueChange: (value: Value) => void;
  /** Ayuda breve debajo del campo. */
  hint?: string;
  /** Mensaje de error del campo. */
  error?: string;
  disabled?: boolean;
}

/** Lista desplegable con su etiqueta, ayuda y mensaje de error. */
export function SelectField<Value extends string>({
  label,
  value,
  options,
  onValueChange,
  hint,
  error,
  disabled,
}: SelectFieldProps<Value>) {
  const id = useId();
  return (
    <FieldShell
      id={id}
      label={label}
      hint={hint}
      error={error}
    >
      <select
        id={id}
        className="field__input"
        value={value}
        // El valor siempre es uno de los de options: son las únicas opciones que se dibujan.
        onChange={(event) => onValueChange(event.target.value as Value)}
        disabled={disabled}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy(id, hint, error)}
      >
        {options.map((option) => (
          <option
            key={option.value}
            value={option.value}
          >
            {option.label}
          </option>
        ))}
      </select>
    </FieldShell>
  );
}

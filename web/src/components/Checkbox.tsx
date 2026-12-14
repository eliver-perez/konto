import { type ReactNode, useId } from "react";

/** Propiedades de Checkbox. */
interface CheckboxProps {
  /** Está marcada. */
  checked: boolean;
  /** Se llama con el valor nuevo al marcarla o desmarcarla. */
  onCheckedChange: (checked: boolean) => void;
  disabled?: boolean;
  /** Texto de la casilla. */
  children: ReactNode;
}

/** Casilla de verificación con su texto. Todo el renglón sirve para marcarla. */
export function Checkbox({ checked, onCheckedChange, disabled, children }: CheckboxProps) {
  // El identificador permite al navegador reconocer el campo dentro del formulario.
  const id = useId();
  return (
    <label className="checkbox">
      <input
        id={id}
        type="checkbox"
        className="checkbox__input"
        checked={checked}
        onChange={(event) => onCheckedChange(event.target.checked)}
        disabled={disabled}
      />
      <span>{children}</span>
    </label>
  );
}

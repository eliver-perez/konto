import { type InputHTMLAttributes, useId } from "react";

import { classNames } from "../lib/classNames";
import { describedBy, FieldShell } from "./FieldShell";

/** Propiedades de Field. Acepta además las de un <input> normal. */
interface FieldProps extends Omit<InputHTMLAttributes<HTMLInputElement>, "id" | "onChange"> {
  /** Texto de la etiqueta. */
  label: string;
  /** Valor actual. */
  value: string;
  /** Se llama con el texto nuevo cada vez que el usuario escribe. */
  onValueChange: (value: string) => void;
  /** Ayuda breve debajo del campo. */
  hint?: string;
  /** Mensaje de error del campo. */
  error?: string;
  /** Estilo para códigos: letra de ancho fijo y más grande. */
  code?: boolean;
}

/**
 * Campo de texto con su etiqueta, ayuda y mensaje de error. La etiqueta siempre está a la
 * vista (sección 15.2: etiquetas en formularios).
 */
export function Field({
  label,
  value,
  onValueChange,
  hint,
  error,
  code = false,
  type = "text",
  ...rest
}: FieldProps) {
  const id = useId();
  return (
    <FieldShell
      id={id}
      label={label}
      hint={hint}
      error={error}
    >
      <input
        {...rest}
        id={id}
        type={type}
        className={classNames("field__input", code && "field__input--code")}
        value={value}
        onChange={(event) => onValueChange(event.target.value)}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy(id, hint, error)}
      />
    </FieldShell>
  );
}

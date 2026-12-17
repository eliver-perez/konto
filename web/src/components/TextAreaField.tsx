import { type TextareaHTMLAttributes, useId } from "react";

import { classNames } from "../lib/classNames";
import { describedBy, FieldShell } from "./FieldShell";

/** Propiedades de TextAreaField. */
interface TextAreaFieldProps extends Omit<
  TextareaHTMLAttributes<HTMLTextAreaElement>,
  "id" | "onChange" | "value"
> {
  /** Texto de la etiqueta. */
  label: string;
  /** Valor actual. */
  value: string;
  /** Se llama con el texto nuevo cada vez que el usuario escribe. */
  onValueChange: (value: string) => void;
  hint?: string;
  error?: string;
  /** Letra de ancho fijo, para código como las reglas de un perfil. */
  code?: boolean;
}

/**
 * Campo de texto de varios renglones con la misma etiqueta, ayuda y error que los demás campos.
 * Con code usa letra de ancho fijo y no corrige la ortografía.
 */
export function TextAreaField({
  label,
  value,
  onValueChange,
  hint,
  error,
  code = false,
  rows = 6,
  ...rest
}: TextAreaFieldProps) {
  const id = useId();
  return (
    <FieldShell
      id={id}
      label={label}
      hint={hint}
      error={error}
    >
      <textarea
        {...rest}
        id={id}
        rows={rows}
        className={classNames("field__input", "field__input--area", code && "field__input--mono")}
        value={value}
        spellCheck={code ? false : undefined}
        autoCapitalize={code ? "off" : undefined}
        autoCorrect={code ? "off" : undefined}
        onChange={(event) => onValueChange(event.target.value)}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy(id, hint, error)}
      />
    </FieldShell>
  );
}

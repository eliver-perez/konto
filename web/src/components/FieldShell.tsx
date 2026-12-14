import type { ReactNode } from "react";

import { classNames } from "../lib/classNames";

/** Propiedades de FieldShell. */
interface FieldShellProps {
  /** Identificador del control, para ligarlo con su etiqueta. */
  id: string;
  /** Texto de la etiqueta. */
  label: string;
  /** Ayuda breve debajo del control. */
  hint?: string;
  /** Mensaje de error del campo. */
  error?: string;
  /** El control: un <input>, un <select> o lo que corresponda. */
  children: ReactNode;
}

/** Identificador del texto de ayuda de un campo. */
function hintId(id: string): string {
  return `${id}-hint`;
}

/** Identificador del mensaje de error de un campo. */
function errorId(id: string): string {
  return `${id}-error`;
}

/**
 * Calcula el aria-describedby de un control: los identificadores de su ayuda y de su error,
 * para que los lectores de pantalla los lean junto con la etiqueta.
 */
export function describedBy(id: string, hint?: string, error?: string): string | undefined {
  const ids = [hint ? hintId(id) : "", error ? errorId(id) : ""].filter((value) => value !== "");
  return ids.length === 0 ? undefined : ids.join(" ");
}

/**
 * Estructura común de todos los campos de formulario: etiqueta arriba, el control, la ayuda
 * y el mensaje de error. Field, PasswordField y SelectField la usan para verse iguales.
 */
export function FieldShell({ id, label, hint, error, children }: FieldShellProps) {
  return (
    <div className={classNames("field", error && "field--invalid")}>
      <label
        className="field__label"
        htmlFor={id}
      >
        {label}
      </label>
      <div className="field__control">{children}</div>
      {hint && (
        <p
          className="field__hint"
          id={hintId(id)}
        >
          {hint}
        </p>
      )}
      {error && (
        <p
          className="field__error"
          id={errorId(id)}
        >
          {error}
        </p>
      )}
    </div>
  );
}

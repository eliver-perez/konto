import { useId, useState } from "react";

import { describedBy, FieldShell } from "./FieldShell";
import { EyeIcon, EyeOffIcon } from "./icons";

/** Propiedades de PasswordField. */
interface PasswordFieldProps {
  /** Texto de la etiqueta. */
  label: string;
  /** Valor actual. */
  value: string;
  /** Se llama con el texto nuevo cada vez que el usuario escribe. */
  onValueChange: (value: string) => void;
  /**
   * Le dice al navegador y a los gestores de contraseñas qué es el campo: la contraseña
   * actual o una nueva.
   */
  autoComplete: "current-password" | "new-password";
  /** Ayuda breve debajo del campo. */
  hint?: string;
  /** Mensaje de error del campo. */
  error?: string;
  disabled?: boolean;
}

/**
 * Campo de contraseña con un botón para verla mientras se escribe. Las contraseñas no se
 * recortan ni se transforman: los espacios cuentan.
 */
export function PasswordField({
  label,
  value,
  onValueChange,
  autoComplete,
  hint,
  error,
  disabled,
}: PasswordFieldProps) {
  const id = useId();
  const [visible, setVisible] = useState(false);
  return (
    <FieldShell
      id={id}
      label={label}
      hint={hint}
      error={error}
    >
      <input
        id={id}
        type={visible ? "text" : "password"}
        className="field__input field__input--with-toggle"
        value={value}
        onChange={(event) => onValueChange(event.target.value)}
        autoComplete={autoComplete}
        autoCapitalize="none"
        autoCorrect="off"
        spellCheck={false}
        disabled={disabled}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy(id, hint, error)}
      />
      <button
        type="button"
        className="icon-button field__toggle"
        aria-label={visible ? "Ocultar la contraseña" : "Mostrar la contraseña"}
        aria-pressed={visible}
        disabled={disabled}
        onClick={() => setVisible((current) => !current)}
      >
        {visible ? <EyeOffIcon /> : <EyeIcon />}
      </button>
    </FieldShell>
  );
}

import { useState } from "react";

import type { Submit } from "../hooks/useSubmit";
import { checkNewPassword, PASSWORD_HINT } from "../lib/passwords";
import { Button } from "./Button";
import { Form } from "./Form";
import { FormError } from "./FormError";
import { PasswordField } from "./PasswordField";

/** Propiedades de NewPasswordForm. */
interface NewPasswordFormProps {
  /** Correo de la cuenta. Va en un campo oculto para los gestores de contraseñas. */
  email: string;
  /** Estado de la operación en curso. */
  submit: Submit;
  /** Texto del botón que envía. */
  submitLabel: string;
  /** Se llama con la contraseña nueva cuando pasa la revisión del formulario. */
  onPassword: (password: string) => void;
}

/**
 * Formulario para definir una contraseña: se escribe dos veces para evitar errores de
 * dedo. Lo usan la aceptación de una invitación y el restablecimiento de la contraseña.
 */
export function NewPasswordForm({ email, submit, submitLabel, onPassword }: NewPasswordFormProps) {
  const [password, setPassword] = useState("");
  const [confirmation, setConfirmation] = useState("");

  /** Revisa la contraseña en el formulario y, si está bien, la entrega. */
  const handleSubmit = () => {
    const problems = checkNewPassword(password, confirmation);
    if (Object.keys(problems).length > 0) {
      submit.fail(problems);
      return;
    }
    onPassword(password);
  };

  return (
    <Form onSubmit={handleSubmit}>
      <FormError error={submit.error} />
      {/* Con el correo en el formulario, el gestor de contraseñas guarda la cuenta completa. */}
      <input
        type="email"
        name="username"
        className="visually-hidden"
        value={email}
        autoComplete="username"
        readOnly
        tabIndex={-1}
        aria-hidden="true"
      />
      <PasswordField
        label="Contraseña nueva"
        value={password}
        onValueChange={setPassword}
        autoComplete="new-password"
        hint={PASSWORD_HINT}
        error={submit.fields.password}
      />
      <PasswordField
        label="Repite la contraseña"
        value={confirmation}
        onValueChange={setConfirmation}
        autoComplete="new-password"
        error={submit.fields.confirmation}
      />
      <Button
        type="submit"
        block
        busy={submit.busy}
      >
        {submitLabel}
      </Button>
    </Form>
  );
}

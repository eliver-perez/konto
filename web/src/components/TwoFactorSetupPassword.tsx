import { useState } from "react";

import type { Submit } from "../hooks/useSubmit";
import { Button } from "./Button";
import { Form } from "./Form";
import { FormError } from "./FormError";
import { PasswordField } from "./PasswordField";

/** Propiedades de TwoFactorSetupPassword. */
interface TwoFactorSetupPasswordProps {
  /** Estado de la operación en curso. */
  submit: Submit;
  /** Se llama con la contraseña escrita. */
  onPassword: (password: string) => void;
  onCancel?: () => void;
}

/**
 * Primer paso de la activación de dos pasos: confirmar la contraseña, para que nadie más
 * pueda activarla desde una sesión que quedó abierta.
 */
export function TwoFactorSetupPassword({
  submit,
  onPassword,
  onCancel,
}: TwoFactorSetupPasswordProps) {
  const [password, setPassword] = useState("");
  return (
    <Form onSubmit={() => onPassword(password)}>
      <p>
        Necesitas una app autenticadora en tu teléfono, como Google Authenticator, Microsoft
        Authenticator o 1Password. Para empezar, confirma tu contraseña.
      </p>
      <FormError error={submit.error} />
      <PasswordField
        label="Tu contraseña"
        value={password}
        onValueChange={setPassword}
        autoComplete="current-password"
        error={submit.fields.password}
      />
      <div className="cluster cluster--end">
        {onCancel && (
          <Button
            variant="secondary"
            disabled={submit.busy}
            onClick={onCancel}
          >
            Cancelar
          </Button>
        )}
        <Button
          type="submit"
          busy={submit.busy}
        >
          Continuar
        </Button>
      </div>
    </Form>
  );
}

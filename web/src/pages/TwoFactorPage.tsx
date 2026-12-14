import { useState } from "react";

import { AuthLayout } from "../components/AuthLayout";
import { Button } from "../components/Button";
import { Checkbox } from "../components/Checkbox";
import { Field } from "../components/Field";
import { Form } from "../components/Form";
import { FormError } from "../components/FormError";
import { useSubmit } from "../hooks/useSubmit";
import * as endpoints from "../lib/endpoints";
import { useSession } from "../session/SessionContext";
import { useLogout } from "../session/useLogout";
import { useSessionEnd } from "../session/useSessionEnd";

/**
 * Segundo paso del inicio de sesión: el código de la app autenticadora o, si no se tiene
 * el teléfono, un código de recuperación. Aquí se puede pedir que el dispositivo se
 * recuerde para no escribir el código en 90 días.
 */
export function TwoFactorPage() {
  const { apply } = useSession();
  const [code, setCode] = useState("");
  const [remember, setRemember] = useState(false);
  const [recovery, setRecovery] = useState(false);
  const submit = useSubmit(useSessionEnd());
  const other = useLogout();

  /** Manda el código. Al adoptar la sesión, la guardia cambia de pantalla. */
  const handleSubmit = () => {
    void submit.run(async () => {
      apply(await endpoints.verifyTwoFactor(code.trim(), remember));
    });
  };

  /** Cambia entre el código de la app y un código de recuperación. */
  const toggleRecovery = () => {
    setRecovery((current) => !current);
    setCode("");
    submit.clear();
  };

  return (
    <AuthLayout
      title="Verificación en dos pasos"
      lead={
        recovery
          ? "Escribe uno de tus códigos de recuperación. Cada código sirve una sola vez."
          : "Escribe el código de 6 dígitos que muestra tu app autenticadora."
      }
      links={
        <>
          <button
            type="button"
            className="link-button"
            onClick={toggleRecovery}
          >
            {recovery ? "Usar el código de la app" : "Usar un código de recuperación"}
          </button>
          <button
            type="button"
            className="link-button"
            disabled={other.busy}
            onClick={other.logout}
          >
            Entrar con otra cuenta
          </button>
        </>
      }
    >
      <Form onSubmit={handleSubmit}>
        <FormError error={submit.error ?? other.error} />
        <Field
          key={recovery ? "recovery" : "app"}
          label={recovery ? "Código de recuperación" : "Código"}
          value={code}
          onValueChange={setCode}
          code
          inputMode={recovery ? "text" : "numeric"}
          autoComplete="one-time-code"
          autoCapitalize="none"
          spellCheck={false}
          maxLength={recovery ? 32 : 12}
          autoFocus
          error={submit.fields.code}
        />
        <Checkbox
          checked={remember}
          onCheckedChange={setRemember}
        >
          Recordar este dispositivo por 90 días
        </Checkbox>
        <Button
          type="submit"
          block
          busy={submit.busy}
        >
          Verificar
        </Button>
      </Form>
    </AuthLayout>
  );
}

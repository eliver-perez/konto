import { useState } from "react";

import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { PasswordField } from "../../components/PasswordField";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import { checkNewPassword, PASSWORD_HINT } from "../../lib/passwords";
import { useSession } from "../../session/SessionContext";
import { useSessionEnd } from "../../session/useSessionEnd";

/**
 * Cambio de contraseña. Al cambiarla, el servidor cierra todas las sesiones del usuario
 * (también esta) y olvida los dispositivos recordados: el usuario vuelve a entrar con la
 * contraseña nueva y su código de dos pasos.
 */
export function PasswordSection() {
  const { session, end } = useSession();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const submit = useSubmit(useSessionEnd());

  /** Revisa el formulario y cambia la contraseña. */
  const handleSubmit = () => {
    const problems = checkNewPassword(next, confirmation, "new_password");
    if (current === "") {
      problems.current_password = "Escribe tu contraseña actual.";
    }
    if (Object.keys(problems).length > 0) {
      submit.fail(problems);
      return;
    }
    void submit.run(async () => {
      await endpoints.changePassword(current, next);
      end("Tu contraseña se cambió. Inicia sesión con tu contraseña nueva.");
    });
  };

  return (
    <Card title="Contraseña">
      <p className="muted">
        Al cambiarla se cierran todas tus sesiones, incluida esta, y se olvidan tus dispositivos
        recordados. Tendrás que volver a entrar.
      </p>
      <Form onSubmit={handleSubmit}>
        <FormError error={submit.error} />
        {/* Con el correo en el formulario, el gestor de contraseñas actualiza la cuenta correcta. */}
        <input
          type="email"
          name="username"
          className="visually-hidden"
          value={session.user?.email ?? ""}
          autoComplete="username"
          readOnly
          tabIndex={-1}
          aria-hidden="true"
        />
        <PasswordField
          label="Contraseña actual"
          value={current}
          onValueChange={setCurrent}
          autoComplete="current-password"
          error={submit.fields.current_password}
        />
        <PasswordField
          label="Contraseña nueva"
          value={next}
          onValueChange={setNext}
          autoComplete="new-password"
          hint={PASSWORD_HINT}
          error={submit.fields.new_password}
        />
        <PasswordField
          label="Repite la contraseña nueva"
          value={confirmation}
          onValueChange={setConfirmation}
          autoComplete="new-password"
          error={submit.fields.confirmation}
        />
        <div>
          <Button
            type="submit"
            busy={submit.busy}
          >
            Cambiar contraseña
          </Button>
        </div>
      </Form>
    </Card>
  );
}

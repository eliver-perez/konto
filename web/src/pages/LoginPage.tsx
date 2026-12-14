import { useState } from "react";
import { Link } from "react-router";

import { AuthLayout } from "../components/AuthLayout";
import { Button } from "../components/Button";
import { Field } from "../components/Field";
import { Form } from "../components/Form";
import { FormError } from "../components/FormError";
import { Notice } from "../components/Notice";
import { PasswordField } from "../components/PasswordField";
import { useSubmit } from "../hooks/useSubmit";
import * as endpoints from "../lib/endpoints";
import { useSession } from "../session/SessionContext";

/**
 * Inicio de sesión: correo y contraseña. Si la cuenta tiene verificación en dos pasos y el
 * navegador no está recordado, el servidor deja la sesión a medias y la guardia de la ruta
 * lleva a la pantalla del código.
 */
export function LoginPage() {
  const { apply, notice } = useSession();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const submit = useSubmit();

  /** Manda el correo y la contraseña. Al adoptar la sesión, la guardia cambia de pantalla. */
  const handleSubmit = () => {
    void submit.run(async () => {
      apply(await endpoints.login(email.trim(), password));
    });
  };

  return (
    <AuthLayout
      title="Inicia sesión"
      links={<Link to="/recuperar">¿Olvidaste tu contraseña?</Link>}
    >
      <Form onSubmit={handleSubmit}>
        {notice !== null && submit.error === null && <Notice tone="warning">{notice}</Notice>}
        <FormError error={submit.error} />
        <Field
          label="Correo"
          type="email"
          value={email}
          onValueChange={setEmail}
          autoComplete="username"
          inputMode="email"
          autoCapitalize="none"
          spellCheck={false}
          error={submit.fields.email}
        />
        <PasswordField
          label="Contraseña"
          value={password}
          onValueChange={setPassword}
          autoComplete="current-password"
          error={submit.fields.password}
        />
        <Button
          type="submit"
          block
          busy={submit.busy}
        >
          Entrar
        </Button>
      </Form>
    </AuthLayout>
  );
}

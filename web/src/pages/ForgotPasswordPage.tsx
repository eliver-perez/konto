import { useState } from "react";
import { Link } from "react-router";

import { AuthLayout } from "../components/AuthLayout";
import { Button } from "../components/Button";
import { Field } from "../components/Field";
import { Form } from "../components/Form";
import { FormError } from "../components/FormError";
import { Notice } from "../components/Notice";
import { useSubmit } from "../hooks/useSubmit";
import * as endpoints from "../lib/endpoints";

/**
 * «¿Olvidaste tu contraseña?»: pide el correo y manda el enlace para definir una nueva. La
 * respuesta es la misma exista o no la cuenta, para que no se pueda averiguar qué correos
 * están registrados.
 */
export function ForgotPasswordPage() {
  const [email, setEmail] = useState("");
  const [sent, setSent] = useState(false);
  const submit = useSubmit();

  /** Pide el correo de restablecimiento. */
  const handleSubmit = () => {
    void submit.run(async () => {
      await endpoints.requestPasswordReset(email.trim());
      setSent(true);
    });
  };

  const links = <Link to="/entrar">Volver al inicio de sesión</Link>;

  if (sent) {
    return (
      <AuthLayout
        title="Revisa tu correo"
        links={links}
      >
        <Notice tone="success">
          Si el correo está registrado, te enviamos un enlace para definir una contraseña nueva. El
          enlace vence en poco tiempo y solo sirve una vez.
        </Notice>
      </AuthLayout>
    );
  }

  return (
    <AuthLayout
      title="Recupera tu contraseña"
      lead="Escribe el correo con el que entras a Konto y te enviaremos un enlace para definir una contraseña nueva."
      links={links}
    >
      <Form onSubmit={handleSubmit}>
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
        <Button
          type="submit"
          block
          busy={submit.busy}
        >
          Enviar enlace
        </Button>
      </Form>
    </AuthLayout>
  );
}

import { type ReactNode, useState } from "react";

import { Button } from "../../components/Button";
import { DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { PasswordField } from "../../components/PasswordField";
import type { Submit } from "../../hooks/useSubmit";

/** Propiedades de PasswordAndCodeForm. */
interface PasswordAndCodeFormProps {
  /** Estado de la operación en curso. */
  submit: Submit;
  /** Texto del botón que confirma. */
  submitLabel: string;
  /** La operación quita protección a la cuenta: el botón va en rojo. */
  danger?: boolean;
  /** Ayuda del campo del código: qué códigos se aceptan. */
  codeHint: string;
  /** Se llama con la contraseña y el código escritos. */
  onSubmit: (password: string, code: string) => void;
  onCancel: () => void;
  /** Explicación de lo que va a pasar. */
  children: ReactNode;
}

/**
 * Formulario, para usar dentro de un diálogo, de las operaciones delicadas de la
 * verificación en dos pasos. Piden la contraseña y un código: con una sesión que quedó
 * abierta no basta para hacerlas.
 */
export function PasswordAndCodeForm({
  submit,
  submitLabel,
  danger = false,
  codeHint,
  onSubmit,
  onCancel,
  children,
}: PasswordAndCodeFormProps) {
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  return (
    <Form
      className="dialog__form"
      onSubmit={() => onSubmit(password, code.trim())}
    >
      <DialogBody>
        <div>{children}</div>
        <FormError error={submit.error} />
        <PasswordField
          label="Tu contraseña"
          value={password}
          onValueChange={setPassword}
          autoComplete="current-password"
          error={submit.fields.password}
        />
        <Field
          label="Código de verificación"
          value={code}
          onValueChange={setCode}
          code
          autoComplete="one-time-code"
          autoCapitalize="none"
          spellCheck={false}
          maxLength={32}
          hint={codeHint}
          error={submit.fields.code}
        />
      </DialogBody>
      <DialogFooter>
        <Button
          variant="secondary"
          disabled={submit.busy}
          onClick={onCancel}
        >
          Cancelar
        </Button>
        <Button
          type="submit"
          variant={danger ? "danger" : "primary"}
          busy={submit.busy}
        >
          {submitLabel}
        </Button>
      </DialogFooter>
    </Form>
  );
}

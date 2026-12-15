import { useState } from "react";

import type { Submit } from "../hooks/useSubmit";
import type { TwoFactorSetupData } from "../lib/types";
import { Button } from "./Button";
import { Field } from "./Field";
import { Form } from "./Form";
import { FormError } from "./FormError";

/** Propiedades de TwoFactorSetupScan. */
interface TwoFactorSetupScanProps {
  /** Secreto y código QR que entregó el servidor. */
  setup: TwoFactorSetupData;
  /** Estado de la operación en curso. */
  submit: Submit;
  /** Se llama con el código que muestra la app autenticadora. */
  onCode: (code: string) => void;
  onCancel?: () => void;
  /** Texto del botón que confirma. Por omisión, «Activar». */
  submitLabel?: string;
}

/** Separa la clave en grupos de cuatro caracteres para leerla y escribirla más fácil. */
function groupSecret(secret: string): string {
  return secret.replace(/(.{4})(?=.)/g, "$1 ");
}

/**
 * Segundo paso de la activación de dos pasos: registrar la cuenta en la app autenticadora,
 * con el código QR o escribiendo la clave, y confirmar con el código que muestra la app.
 * También es el segundo paso de cambiar de app autenticadora.
 */
export function TwoFactorSetupScan({
  setup,
  submit,
  onCode,
  onCancel,
  submitLabel = "Activar",
}: TwoFactorSetupScanProps) {
  const [code, setCode] = useState("");
  return (
    <Form onSubmit={() => onCode(code.trim())}>
      <p>Escanea este código con tu app autenticadora.</p>
      <div className="qr">
        <img
          className="qr__image"
          src={`data:image/png;base64,${setup.qr_png}`}
          alt="Código QR para registrar tu cuenta en la app autenticadora"
          width={192}
          height={192}
        />
      </div>
      <div className="stack stack--tight">
        <p className="small muted">Si no puedes escanearlo, escribe esta clave en la app:</p>
        <p className="secret">{groupSecret(setup.secret)}</p>
      </div>
      <FormError error={submit.error} />
      <Field
        label="Código de 6 dígitos que muestra la app"
        value={code}
        onValueChange={setCode}
        code
        inputMode="numeric"
        autoComplete="one-time-code"
        maxLength={12}
        autoFocus
        error={submit.fields.code}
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
          {submitLabel}
        </Button>
      </div>
    </Form>
  );
}

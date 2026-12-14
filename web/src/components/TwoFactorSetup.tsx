import { useState } from "react";

import { useSubmit } from "../hooks/useSubmit";
import * as endpoints from "../lib/endpoints";
import type { TwoFactorSetupData } from "../lib/types";
import { useSessionEnd } from "../session/useSessionEnd";
import { Button } from "./Button";
import { RecoveryCodesList } from "./RecoveryCodesList";
import { TwoFactorSetupPassword } from "./TwoFactorSetupPassword";
import { TwoFactorSetupScan } from "./TwoFactorSetupScan";

/** Propiedades de TwoFactorSetup. */
interface TwoFactorSetupProps {
  /** Se llama cuando el usuario terminó y ya vio sus códigos de recuperación. */
  onDone: () => void;
  /** Se llama si el usuario cancela antes de activar. Sin ella no hay botón de cancelar. */
  onCancel?: () => void;
}

/**
 * Activación de la verificación en dos pasos, en tres pasos: confirmar la contraseña,
 * registrar la cuenta en la app autenticadora (código QR o clave) y guardar los códigos de
 * recuperación.
 *
 * Se usa en Mi cuenta y en la pantalla que obliga a activarla antes de entrar.
 */
export function TwoFactorSetup({ onDone, onCancel }: TwoFactorSetupProps) {
  const [setup, setSetup] = useState<TwoFactorSetupData | null>(null);
  const [codes, setCodes] = useState<string[] | null>(null);
  const submit = useSubmit(useSessionEnd());

  /** Paso 1: confirma la contraseña y pide el secreto y el código QR. */
  const handlePassword = (password: string) => {
    void submit.run(async () => {
      setSetup(await endpoints.beginTwoFactorSetup(password));
    });
  };

  /** Paso 2: confirma el código de la app y recibe los códigos de recuperación. */
  const handleCode = (code: string) => {
    void submit.run(async () => {
      const result = await endpoints.enableTwoFactor(code);
      setCodes(result.recovery_codes);
    });
  };

  if (codes !== null) {
    return (
      <div className="stack">
        <RecoveryCodesList codes={codes} />
        <Button onClick={onDone}>Ya guardé mis códigos</Button>
      </div>
    );
  }
  if (setup !== null) {
    return (
      <TwoFactorSetupScan
        setup={setup}
        submit={submit}
        onCode={handleCode}
        onCancel={onCancel}
      />
    );
  }
  return (
    <TwoFactorSetupPassword
      submit={submit}
      onPassword={handlePassword}
      onCancel={onCancel}
    />
  );
}

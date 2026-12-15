import { useState } from "react";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { useLoad } from "../../hooks/useLoad";
import * as endpoints from "../../lib/endpoints";
import { useSession } from "../../session/SessionContext";
import { ChangeAuthenticatorDialog } from "./ChangeAuthenticatorDialog";
import { DisableTwoFactorDialog } from "./DisableTwoFactorDialog";
import { EnableTwoFactorDialog } from "./EnableTwoFactorDialog";
import { RecoveryCodesDialog } from "./RecoveryCodesDialog";

/** Con cuántos códigos de recuperación o menos se sugiere generar nuevos. */
const FEW_RECOVERY_CODES = 3;

/** Diálogo abierto en la sección. */
type OpenDialog = "enable" | "disable" | "codes" | "change" | null;

/** Propiedades de TwoFactorSection. */
interface TwoFactorSectionProps {
  /** Se llama cuando la verificación se activa o se desactiva. */
  onChanged: () => void;
}

/**
 * Verificación en dos pasos en Mi cuenta: activarla, cambiar de app autenticadora sin
 * desactivarla, generar códigos de recuperación nuevos y desactivarla (si la cuenta no está
 * obligada a tenerla).
 */
export function TwoFactorSection({ onChanged }: TwoFactorSectionProps) {
  const { refresh } = useSession();
  const account = useLoad(endpoints.fetchAccount);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);

  /**
   * Cierra el diálogo y vuelve a leer el estado: el de la cuenta, para esta sección, y el
   * de la sesión, porque de él depende lo que el usuario puede ver. Si la sesión no se
   * puede leer no pasa nada: se corrige sola en la siguiente petición.
   */
  const handleFinished = (text: string | null) => {
    setDialog(null);
    setMessage(text);
    account.reload();
    onChanged();
    refresh().catch(() => undefined);
  };

  const summary = account.data;
  return (
    <Card title="Verificación en dos pasos">
      {message !== null && <Notice tone="success">{message}</Notice>}
      {summary === null && account.loading && <Loading />}
      {account.error !== null && (
        <ErrorState
          message={account.error.message}
          onRetry={account.reload}
        />
      )}
      {summary !== null && !summary.two_factor_enabled && (
        <>
          <div className="cluster">
            <Badge tone="warning">Desactivada</Badge>
          </div>
          <p>
            Además de tu contraseña, Konto te pedirá un código de tu teléfono al entrar. Así, aunque
            alguien conozca tu contraseña, no podrá entrar a tu cuenta.
          </p>
          <div>
            <Button onClick={() => setDialog("enable")}>Activar</Button>
          </div>
        </>
      )}
      {summary !== null && summary.two_factor_enabled && (
        <>
          <div className="cluster">
            <Badge tone="positive">Activada</Badge>
            <span>Códigos de recuperación disponibles: {summary.recovery_codes_remaining}</span>
          </div>
          {summary.recovery_codes_remaining <= FEW_RECOVERY_CODES && (
            <Notice tone="warning">
              Te quedan pocos códigos de recuperación. Genera códigos nuevos para no quedarte sin
              acceso si pierdes tu teléfono.
            </Notice>
          )}
          {summary.two_factor_required && (
            <p className="muted">Tu cuenta debe tenerla activa: no se puede desactivar.</p>
          )}
          <div className="cluster">
            <Button
              variant="secondary"
              onClick={() => setDialog("change")}
            >
              Cambiar de app autenticadora
            </Button>
            <Button
              variant="secondary"
              onClick={() => setDialog("codes")}
            >
              Generar códigos nuevos
            </Button>
            {!summary.two_factor_required && (
              <Button
                variant="danger"
                onClick={() => setDialog("disable")}
              >
                Desactivar
              </Button>
            )}
          </div>
        </>
      )}
      {dialog === "enable" && <EnableTwoFactorDialog onClose={() => handleFinished(null)} />}
      {dialog === "disable" && (
        <DisableTwoFactorDialog
          onClose={() => setDialog(null)}
          onDisabled={() => handleFinished("La verificación en dos pasos quedó desactivada.")}
        />
      )}
      {dialog === "codes" && <RecoveryCodesDialog onClose={() => handleFinished(null)} />}
      {dialog === "change" && <ChangeAuthenticatorDialog onClose={() => handleFinished(null)} />}
    </Card>
  );
}

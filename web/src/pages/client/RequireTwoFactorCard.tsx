import { useId, useState } from "react";
import { Link } from "react-router";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { Notice } from "../../components/Notice";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import type { OwnClient } from "../../lib/types";
import { useSession } from "../../session/SessionContext";

/** Propiedades de RequireTwoFactorCard. */
interface RequireTwoFactorCardProps {
  /** El cliente con sus usuarios. */
  client: OwnClient;
  /** Se llama con el cliente como quedó después de cambiar la exigencia. */
  onChanged: (client: OwnClient) => void;
}

/**
 * Opción del titular para exigir la verificación en dos pasos a todos los usuarios de su
 * cliente (sección 5.4). Con la exigencia activa, quien no la tenga no entra a ningún
 * espacio hasta activarla.
 *
 * Solo la puede activar un titular que ya tiene los dos pasos (D-036): si no los tiene, el
 * botón queda desactivado con la explicación y un enlace a Mi cuenta. El servidor aplica la
 * misma regla. Al terminar se vuelve a leer la sesión, porque la exigencia cambia lo que la
 * del titular dice de él (ya no puede desactivar sus dos pasos).
 */
export function RequireTwoFactorCard({ client, onChanged }: RequireTwoFactorCardProps) {
  const reasonId = useId();
  const { session, refresh } = useSession();
  const [confirming, setConfirming] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();

  const required = client.require_2fa;
  const ownerHasIt = session.user?.two_factor_enabled === true;
  // Quitarla siempre se puede; activarla, solo con los dos pasos propios.
  const blocked = !required && !ownerHasIt;
  // Usuarios que hoy podrían entrar sin el segundo paso: a ellos les cambia algo.
  const without = client.users.filter(
    (user) => user.status !== "disabled" && !user.two_factor_enabled,
  ).length;

  /** Activa o quita la exigencia y vuelve a leer la sesión, que depende de ella. */
  const handleConfirm = () => {
    void submit.run(async () => {
      const updated = await endpoints.setRequireTwoFactor(!required);
      setConfirming(false);
      setMessage(
        updated.require_2fa
          ? "Ahora todos los usuarios de tu cliente deben tener la verificación en dos pasos."
          : "La verificación en dos pasos volvió a ser opcional para los usuarios de tu cliente.",
      );
      onChanged(updated);
      // Si la sesión no se puede leer no pasa nada: se corrige sola en la siguiente petición.
      refresh().catch(() => undefined);
    });
  };

  return (
    <Card title="Verificación en dos pasos">
      {message !== null && <Notice tone="success">{message}</Notice>}
      <div className="cluster">
        {required ? (
          <Badge tone="positive">Obligatoria para todos</Badge>
        ) : (
          <Badge tone="warning">Opcional</Badge>
        )}
      </div>
      <p>
        {required
          ? "Todos los usuarios de tu cliente deben entrar con su contraseña y un código de su teléfono. Quien no la tenga activa no puede abrir ningún espacio hasta activarla."
          : "Cada usuario decide si la activa. Si la exiges, nadie de tu cliente podrá abrir un espacio sin tenerla activa."}
      </p>
      {blocked && (
        <p id={reasonId}>
          Para exigirla a tu equipo, primero actívala tú en <Link to="/cuenta">Mi cuenta</Link>.
        </p>
      )}
      <div>
        <Button
          variant={required ? "secondary" : "primary"}
          disabled={blocked}
          aria-describedby={blocked ? reasonId : undefined}
          onClick={() => {
            submit.clear();
            setConfirming(true);
          }}
        >
          {required ? "Dejar de exigirla" : "Exigirla a todos"}
        </Button>
      </div>
      {confirming && (
        <ConfirmDialog
          title={
            required
              ? "Dejar de exigir la verificación en dos pasos"
              : "Exigir la verificación en dos pasos"
          }
          confirmLabel={required ? "Dejar de exigirla" : "Exigirla a todos"}
          busy={submit.busy}
          error={submit.error?.message}
          onConfirm={handleConfirm}
          onCancel={() => setConfirming(false)}
        >
          {required ? (
            <p>
              Los usuarios que ya la tienen activa la conservan; solo deja de ser obligatoria para
              entrar.
            </p>
          ) : (
            <div className="stack stack--tight">
              <p>
                {without === 0
                  ? "Todos los usuarios de tu cliente ya la tienen activa: para ellos no cambia nada."
                  : `Usuarios que todavía no la tienen activa: ${without}. La próxima vez que usen Konto tendrán que activarla antes de abrir cualquier espacio.`}
              </p>
              <p>Mientras la exijas, tampoco podrás desactivar la tuya.</p>
            </div>
          )}
        </ConfirmDialog>
      )}
    </Card>
  );
}

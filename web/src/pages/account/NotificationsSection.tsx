import { useState } from "react";

import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { useLoad } from "../../hooks/useLoad";
import * as endpoints from "../../lib/endpoints";
import { NotificationPrefRow } from "./NotificationPrefRow";

/** Escribe los días de anticipación como «5 y 1 días» o «1 día». */
function daysText(days: ReadonlyArray<number>): string {
  const unit = days.length === 1 && days[0] === 1 ? "día" : "días";
  return `${days.join(" y ")} ${unit}`;
}

/**
 * Mis avisos (sección 13.2): en cada espacio, si el usuario quiere el correo de aviso de pago
 * de tarjeta y con cuántos días de anticipación. Si nunca lo cambió, el aviso está activo con
 * 5 y 1 días. El aviso solo sale si al periodo le falta pago para no generar intereses.
 */
export function NotificationsSection() {
  const prefs = useLoad(endpoints.fetchNotificationPrefs);
  const [message, setMessage] = useState<string | null>(null);

  const items = prefs.data?.items ?? null;
  return (
    <Card title="Mis avisos">
      <p className="muted">
        Te escribimos antes del límite de pago de cada tarjeta si todavía falta dinero para no
        generar intereses. Un aviso por cada día que elijas.
      </p>
      {message !== null && <Notice tone="success">{message}</Notice>}
      {items === null && prefs.loading && <Loading />}
      {prefs.error !== null && (
        <ErrorState
          message={prefs.error.message}
          onRetry={prefs.reload}
        />
      )}
      {items !== null && items.length === 0 && (
        <p className="muted">Todavía no tienes espacios: los avisos se configuran por espacio.</p>
      )}
      {items?.map((pref) => (
        <NotificationPrefRow
          key={`${pref.space_id}-${pref.kind}`}
          pref={pref}
          onSaved={(saved) =>
            setMessage(
              saved.enabled
                ? `Avisos de ${saved.space_name}: ${daysText(saved.days_before)} antes.`
                : `Avisos de ${saved.space_name} desactivados.`,
            )
          }
        />
      ))}
    </Card>
  );
}

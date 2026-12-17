import { useState } from "react";

import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { useLoad } from "../../hooks/useLoad";
import * as endpoints from "../../lib/endpoints";
import type { NotificationPref } from "../../lib/types";
import { SpaceNotices } from "./SpaceNotices";

/** Escribe los días de anticipación como «5 y 1 días» o «1 día». */
function daysText(days: ReadonlyArray<number>): string {
  const unit = days.length === 1 && days[0] === 1 ? "día" : "días";
  return `${days.join(" y ")} ${unit}`;
}

/** Agrupa los avisos por espacio, en el orden en que llegan (por nombre de espacio). */
function bySpace(items: ReadonlyArray<NotificationPref>): NotificationPref[][] {
  const groups = new Map<string, NotificationPref[]>();
  for (const item of items) {
    const group = groups.get(item.space_id) ?? [];
    group.push(item);
    groups.set(item.space_id, group);
  }
  return [...groups.values()];
}

/** Mensaje de lo que quedó guardado: los días del aviso de pago o si el aviso quedó activo. */
function savedText(saved: NotificationPref, label: string): string {
  if (!saved.enabled) {
    return `${label} de ${saved.space_name}: desactivado.`;
  }
  if (saved.kind === "payment_due") {
    return `${label} de ${saved.space_name}: ${daysText(saved.days_before)} antes.`;
  }
  return `${label} de ${saved.space_name}: activado.`;
}

/**
 * Mis avisos (sección 13.2): en cada espacio, los correos que el usuario quiere recibir. El de
 * pago de tarjeta (con sus días de anticipación; por omisión 5 y 1) y el resumen semanal son
 * para Titulares y Editores; los de topes y cargos recurrentes, para Titulares. Todos están
 * activos por omisión, salvo el resumen semanal de los Editores, que es opcional.
 */
export function NotificationsSection() {
  const prefs = useLoad(endpoints.fetchNotificationPrefs);
  const [message, setMessage] = useState<string | null>(null);

  const items = prefs.data?.items ?? null;
  return (
    <Card title="Mis avisos">
      <p className="muted">
        Te escribimos antes del límite de pago de cada tarjeta si todavía falta dinero para no
        generar intereses (un aviso por cada día que elijas), cuando un tope llega a su aviso,
        cuando cambian tus cargos recurrentes y, los lunes, con el resumen de la semana.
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
      {items !== null &&
        bySpace(items).map((prefs) => (
          <SpaceNotices
            key={prefs[0]?.space_id}
            prefs={prefs}
            onSaved={(saved, label) => setMessage(savedText(saved, label))}
          />
        ))}
    </Card>
  );
}

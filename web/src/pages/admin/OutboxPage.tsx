import { useCallback, useState } from "react";
import { useSearchParams } from "react-router";

import { ErrorState } from "../../components/ErrorState";
import { FormError } from "../../components/FormError";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import { formatCount } from "../../lib/format";
import { OUTBOX_STATUS_LABELS } from "../../lib/labels";
import type { OutboxItem, OutboxStatus } from "../../lib/types";
import { MailDeliveryNotice } from "./MailDeliveryNotice";
import { OutboxTable } from "./OutboxTable";

/** Estados de la cola, en el orden de los botones. */
const STATUSES: ReadonlyArray<OutboxStatus> = ["pending", "failed", "sent"];

/** Lee el estado elegido de la dirección (`?estado=`); por omisión, los pendientes. */
function statusFrom(value: string | null): OutboxStatus {
  return STATUSES.find((status) => status === value) ?? "pending";
}

/**
 * Cola de correo del panel (sección 16, paso 6 del prompt de la etapa 4): pendientes, fallidos
 * y enviados recientes, con destinatario, tipo, intentos, fechas y error. Nunca muestra el
 * asunto ni el cuerpo. Avisa cuando no hay servidor de correo, y en los fallidos vigentes deja
 * «Reintentar».
 */
export function OutboxPage() {
  const [params, setParams] = useSearchParams();
  const status = statusFrom(params.get("estado"));
  const loadOutbox = useCallback(() => endpoints.fetchOutbox(status), [status]);
  const outbox = useLoad(loadOutbox);
  const [retrying, setRetrying] = useState<string | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();

  /** Cambia el estado que se ve, guardándolo en la dirección. */
  const choose = (next: OutboxStatus) => {
    setMessage(null);
    submit.clear();
    setParams(next === "pending" ? {} : { estado: next });
  };

  /** Vuelve a poner un correo en la cola y recarga la lista. */
  const handleRetry = (item: OutboxItem) => {
    setMessage(null);
    setRetrying(item.id);
    void submit
      .run(async () => {
        await endpoints.retryMail(item.id);
        setMessage(`El correo para ${item.to_email} volvió a la cola de pendientes.`);
        outbox.reload();
      })
      .finally(() => setRetrying(null));
  };

  if (outbox.data === null) {
    return outbox.error !== null ? (
      <ErrorState
        message={outbox.error.message}
        onRetry={outbox.reload}
      />
    ) : (
      <Loading />
    );
  }
  const data = outbox.data;
  return (
    <div className="stack">
      <MailDeliveryNotice delivery={data.delivery} />
      <div
        className="segmented segmented--compact"
        role="group"
        aria-label="Qué correos ver"
      >
        {STATUSES.map((value) => (
          <button
            key={value}
            type="button"
            className="segmented__button"
            aria-pressed={status === value}
            onClick={() => choose(value)}
          >
            {OUTBOX_STATUS_LABELS[value]} ({formatCount(data.counts[value])})
          </button>
        ))}
      </div>
      {message !== null && <Notice tone="success">{message}</Notice>}
      <FormError error={submit.error} />
      <OutboxTable
        status={status}
        items={data.status === status ? data.items : []}
        retrying={retrying}
        onRetry={handleRetry}
      />
      {data.counts[status] > data.items.length && (
        <p className="small">
          Se muestran {formatCount(data.items.length)} de {formatCount(data.counts[status])}.
        </p>
      )}
    </div>
  );
}

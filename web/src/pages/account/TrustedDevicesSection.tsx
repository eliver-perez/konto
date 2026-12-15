import { useState } from "react";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { FormError } from "../../components/FormError";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { DataList } from "../../components/DataList";
import type { Column } from "../../components/Table";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { formatDateTime, formatInstantDay } from "../../lib/dates";
import * as endpoints from "../../lib/endpoints";
import type { TrustedDevice } from "../../lib/types";

/**
 * Dispositivos recordados: los navegadores donde el usuario marcó «Recordar este
 * dispositivo» y no se le pide el código de dos pasos durante 90 días. Puede olvidar
 * cualquiera; la próxima vez que entre desde él se le pedirá el código.
 */
export function TrustedDevicesSection() {
  const devices = useLoad(endpoints.fetchTrustedDevices);
  const submit = useSubmit();
  const [message, setMessage] = useState<string | null>(null);

  /** Olvida un dispositivo recordado. */
  const handleForget = (device: TrustedDevice) => {
    setMessage(null);
    void submit.run(async () => {
      await endpoints.deleteTrustedDevice(device.id);
      setMessage("El dispositivo se olvidó: la próxima vez se le pedirá el código.");
      devices.reload();
    });
  };

  const columns: Column<TrustedDevice>[] = [
    {
      key: "device",
      header: "Dispositivo",
      render: (device) => (
        <div className="stack stack--tight">
          <span className="table__primary">{device.label}</span>
          {device.current && (
            <span>
              <Badge tone="positive">Este dispositivo</Badge>
            </span>
          )}
        </div>
      ),
    },
    {
      key: "created",
      header: "Recordado el",
      render: (device) => formatInstantDay(device.created_at),
    },
    {
      key: "used",
      header: "Último uso",
      render: (device) => formatDateTime(device.last_used_at),
    },
    {
      key: "expires",
      header: "Vence",
      render: (device) => formatInstantDay(device.expires_at),
    },
    {
      key: "actions",
      card: "actions",
      header: "Acciones",
      align: "right",
      render: (device) => (
        <Button
          variant="secondary"
          small
          disabled={submit.busy}
          onClick={() => handleForget(device)}
        >
          Olvidar
        </Button>
      ),
    },
  ];

  const items = devices.data?.items ?? null;
  return (
    <Card title="Dispositivos recordados">
      {message !== null && <Notice tone="success">{message}</Notice>}
      <FormError error={submit.error} />
      {items === null && devices.loading && <Loading />}
      {devices.error !== null && (
        <ErrorState
          message={devices.error.message}
          onRetry={devices.reload}
        />
      )}
      {items !== null && (
        <DataList
          caption="Dispositivos recordados"
          columns={columns}
          rows={items}
          rowKey={(device) => device.id}
          empty="No hay dispositivos recordados. Al entrar con tu código de dos pasos puedes marcar «Recordar este dispositivo»."
        />
      )}
    </Card>
  );
}

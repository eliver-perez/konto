import { useCallback, useState } from "react";

import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import { useLedgerOptions } from "../../hooks/useLedgerOptions";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import {
  changeRecurringStatus,
  detectRecurring,
  fetchFixedExpenses,
  type RecurringAction,
} from "../../lib/analysisEndpoints";
import { RECURRING_STATUS_LABELS, seriesName } from "../../lib/analysisLabels";
import type { RecurringSeries } from "../../lib/analysisTypes";
import { formatMonth } from "../../lib/dates";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { FixedTotals } from "./FixedTotals";
import { PlansTable } from "./PlansTable";
import { RecurringDialog, type RecurringDialogMode } from "./RecurringDialog";
import { SeriesTable } from "./SeriesTable";

/** Mensaje de cada cambio de estado, con el nombre de la serie. */
const ACTION_MESSAGES: Record<RecurringAction, (name: string) => string> = {
  ignore: (name) => `${name} quedó ignorado: ya no se sugerirá.`,
  end: (name) => `${name} quedó terminado.`,
  restore: (name) => `${name} volvió a abrirse.`,
};

/** Texto del resultado de «Buscar ahora». */
function detectionMessage(found: number): string {
  if (found === 0) {
    return "No se encontraron cargos recurrentes nuevos.";
  }
  return found === 1
    ? "Se encontró un cargo recurrente nuevo por confirmar."
    : `Se encontraron ${found} cargos recurrentes nuevos por confirmar.`;
}

/**
 * «Gastos fijos» (sección 12.2, paso 11 del prompt de la etapa 8): lo que el espacio tiene
 * comprometido cada mes (gastos fijos confirmados y MSI vigentes) y su peso frente al ingreso
 * esperado; las suscripciones y cargos que Konto detectó y falta confirmar; y los terminados e
 * ignorados. El Titular confirma, ignora, cambia, termina, vuelve a abrir y da de alta gastos
 * fijos; los demás miembros solo los ven.
 */
export function FixedExpensesPage() {
  const space = useCurrentSpace();
  const load = useCallback(() => fetchFixedExpenses(space.id), [space.id]);
  const view = useLoad(load);
  const options = useLedgerOptions(space.id);
  const [dialog, setDialog] = useState<RecurringDialogMode | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();
  const isOwner = space.role === "owner";

  /** Cierra el diálogo, avisa y vuelve a leer la vista. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    view.reload();
  };

  /** Ignora, termina o vuelve a abrir una serie. */
  const change = (series: RecurringSeries, action: RecurringAction) => {
    setMessage(null);
    void submit.run(async () => {
      const updated = await changeRecurringStatus(space.id, series.id, action);
      handleDone(ACTION_MESSAGES[action](seriesName(updated)));
    });
  };

  /** Corre la detección en ese momento. */
  const detect = () => {
    setMessage(null);
    void submit.run(async () => {
      const result = await detectRecurring(space.id);
      handleDone(detectionMessage(result.created + result.reopened));
    });
  };

  if (view.data === null) {
    return (
      <div className="page">
        <PageHeader
          title="Gastos fijos"
          lead={space.name}
        />
        {view.error !== null ? (
          <ErrorState
            message={view.error.message}
            onRetry={view.reload}
          />
        ) : (
          <Loading />
        )}
      </div>
    );
  }
  const data = view.data;

  return (
    <div className="page">
      <PageHeader
        title="Gastos fijos"
        lead={`${space.name} · ${formatMonth(data.month)}`}
        actions={
          isOwner && (
            <>
              <Button onClick={() => setDialog({ kind: "create" })}>Agregar gasto fijo</Button>
              <Button
                variant="secondary"
                disabled={submit.busy}
                onClick={detect}
              >
                Buscar recurrentes ahora
              </Button>
            </>
          )
        }
      />
      {message !== null && <Notice tone="success">{message}</Notice>}
      {submit.error !== null && dialog === null && (
        <Notice tone="error">{submit.error.message}</Notice>
      )}
      <Card title="Lo comprometido cada mes">
        <FixedTotals view={data} />
      </Card>
      {data.suggested.length > 0 && (
        <Card title="Cargos recurrentes por confirmar">
          <p className="muted">
            Konto encontró estos cargos que se repiten. Confírmalos para sumarlos a tus gastos
            fijos, o ignóralos si no lo son.
          </p>
          <SeriesTable
            caption="Cargos recurrentes por confirmar"
            series={data.suggested}
            baseCurrency={data.currency}
            empty="No hay cargos por confirmar."
            actions={
              isOwner
                ? (series) => (
                    <>
                      <Button
                        small
                        disabled={options.data === null}
                        onClick={() => setDialog({ kind: "confirm", series })}
                      >
                        Confirmar
                      </Button>
                      <Button
                        variant="secondary"
                        small
                        onClick={() => change(series, "ignore")}
                      >
                        Ignorar
                      </Button>
                    </>
                  )
                : undefined
            }
          />
        </Card>
      )}
      <Card title="Gastos fijos confirmados">
        <SeriesTable
          caption="Gastos fijos confirmados"
          series={data.series}
          baseCurrency={data.currency}
          empty={
            isOwner
              ? "Todavía no hay gastos fijos. Confirma un cargo recurrente o agrega uno, como la renta."
              : "Todavía no hay gastos fijos."
          }
          actions={
            isOwner
              ? (series) => (
                  <>
                    <Button
                      variant="secondary"
                      small
                      disabled={options.data === null}
                      onClick={() => setDialog({ kind: "edit", series })}
                    >
                      Cambiar
                    </Button>
                    <Button
                      variant="secondary"
                      small
                      onClick={() => change(series, "end")}
                    >
                      Terminar
                    </Button>
                  </>
                )
              : undefined
          }
        />
      </Card>
      <Card title="Meses sin intereses">
        <PlansTable
          plans={data.plans}
          baseCurrency={data.currency}
        />
      </Card>
      {data.closed.length > 0 && (
        <Card title="Terminados e ignorados">
          <ul className="stack stack--tight">
            {data.closed.map((series) => (
              <li
                key={series.id}
                className="cluster cluster--between"
              >
                <span>
                  {seriesName(series)}
                  <span className="muted"> · {RECURRING_STATUS_LABELS[series.status]}</span>
                </span>
                {isOwner && (
                  <Button
                    variant="secondary"
                    small
                    onClick={() => change(series, "restore")}
                  >
                    Volver a abrir
                  </Button>
                )}
              </li>
            ))}
          </ul>
        </Card>
      )}
      {dialog !== null && options.data !== null && (
        <RecurringDialog
          spaceId={space.id}
          mode={dialog}
          options={options.data}
          onClose={() => setDialog(null)}
          onSaved={(series) =>
            handleDone(
              dialog.kind === "confirm"
                ? `${seriesName(series)} quedó en tus gastos fijos.`
                : `${seriesName(series)} quedó guardado.`,
            )
          }
        />
      )}
    </div>
  );
}

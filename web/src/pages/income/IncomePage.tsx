import { useCallback, useState } from "react";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { ButtonLink } from "../../components/ButtonLink";
import { Card } from "../../components/Card";
import { DataList } from "../../components/DataList";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Money } from "../../components/Money";
import { MonthNav } from "../../components/MonthNav";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import { StatTile } from "../../components/StatTile";
import type { Column } from "../../components/Table";
import { useLedgerOptions } from "../../hooks/useLedgerOptions";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { monthOf, shiftMonth, todayInZone } from "../../lib/dates";
import { NO_VALUE } from "../../lib/format";
import { fetchIncomeMonth, setIncomeSourceArchived } from "../../lib/ledgerEndpoints";
import { expectedDayLabel, FREQUENCY_LABELS } from "../../lib/ledgerLabels";
import type { IncomeSource, IncomeSourceMonth } from "../../lib/ledgerTypes";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { IncomeSourceDialog } from "./IncomeSourceDialog";

/** Diálogo abierto en la pantalla. */
type OpenDialog = { kind: "create" } | { kind: "edit"; source: IncomeSource } | null;

/** Estado de una fuente en el mes, con texto: completo, parcial, pendiente o sin esperado. */
function SourceStatus({ line }: { line: IncomeSourceMonth }) {
  if (line.archived_at !== null) {
    return <Badge tone="warning">Archivada</Badge>;
  }
  if (line.expected_cents === null) {
    return line.received_count > 0 ? <Badge>Recibido</Badge> : <span>{NO_VALUE}</span>;
  }
  if (line.received_cents >= line.expected_cents) {
    return <Badge tone="positive">Completo</Badge>;
  }
  return line.received_cents > 0 ? <Badge tone="warning">Parcial</Badge> : <Badge>Pendiente</Badge>;
}

/**
 * Ingresos del espacio (paso 13 del prompt): ingreso esperado contra recibido de cada fuente
 * en un mes, en la moneda base (D-042), y lo que entró sin fuente. El Titular da de alta,
 * edita, archiva y restaura las fuentes; quien captura registra un ingreso desde aquí.
 */
export function IncomePage() {
  const space = useCurrentSpace();
  const current = monthOf(todayInZone(space.timezone));
  const [month, setMonth] = useState(current);
  const load = useCallback(() => fetchIncomeMonth(space.id, month), [space.id, month]);
  const summary = useLoad(load);
  const options = useLedgerOptions(space.id);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();
  const isOwner = space.role === "owner";

  /** Cierra el diálogo, avisa y vuelve a leer el mes y las fuentes. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    summary.reload();
    options.reload();
  };

  /** Archiva o restaura una fuente. */
  const toggle = (source: IncomeSource) => {
    const archive = source.archived_at === null;
    setMessage(null);
    void submit.run(async () => {
      await setIncomeSourceArchived(space.id, source.id, archive);
      handleDone(archive ? `${source.name} quedó archivada.` : `${source.name} quedó restaurada.`);
    });
  };

  const archived = (options.data?.sources ?? []).filter((source) => source.archived_at !== null);

  const columns: ReadonlyArray<Column<IncomeSourceMonth>> = [
    {
      key: "name",
      header: "Fuente",
      card: "title",
      render: (line) => (
        <span className="stack stack--tight">
          <span className="table__primary">{line.name}</span>
          <span className="table__secondary">
            {[FREQUENCY_LABELS[line.frequency], expectedDayLabel(line.frequency, line.expected_day)]
              .filter((part) => part !== "")
              .join(" · ")}
          </span>
        </span>
      ),
    },
    {
      key: "expected",
      header: "Esperado",
      align: "right",
      render: (line) =>
        line.expected_cents === null ? (
          NO_VALUE
        ) : (
          <Money
            cents={line.expected_cents}
            currency={space.base_currency}
            baseCurrency={space.base_currency}
          />
        ),
    },
    {
      key: "received",
      header: "Recibido",
      align: "right",
      card: "aside",
      render: (line) => (
        <Money
          cents={line.received_cents}
          currency={space.base_currency}
          baseCurrency={space.base_currency}
        />
      ),
    },
    {
      key: "status",
      header: "Estado",
      render: (line) => <SourceStatus line={line} />,
    },
    {
      key: "actions",
      header: "Acciones",
      align: "right",
      card: isOwner ? "actions" : "hidden",
      render: (line) =>
        isOwner && line.archived_at === null ? (
          <span className="cluster cluster--tight cluster--end">
            <Button
              variant="secondary"
              small
              onClick={() => setDialog({ kind: "edit", source: line })}
            >
              Editar
            </Button>
            <Button
              variant="secondary"
              small
              onClick={() => toggle(line)}
            >
              Archivar
            </Button>
          </span>
        ) : null,
    },
  ];

  return (
    <div className="page">
      <PageHeader
        title="Ingresos"
        lead={space.name}
        actions={
          <>
            {space.role !== "viewer" && (
              <ButtonLink to="/capturar?modo=ingreso">Capturar ingreso</ButtonLink>
            )}
            {isOwner && (
              <Button
                variant="secondary"
                onClick={() => setDialog({ kind: "create" })}
              >
                Agregar fuente
              </Button>
            )}
          </>
        }
      />
      {message !== null && <Notice tone="success">{message}</Notice>}
      {options.error !== null && (
        <ErrorState
          message={options.error.message}
          onRetry={options.reload}
        />
      )}
      {submit.error !== null && dialog === null && (
        <Notice tone="error">{submit.error.message}</Notice>
      )}
      <Card
        title="Esperado contra recibido"
        actions={
          <MonthNav
            month={month}
            latest={shiftMonth(current, 12)}
            onChange={setMonth}
          />
        }
      >
        {summary.data === null ? (
          summary.error !== null ? (
            <ErrorState
              message={summary.error.message}
              onRetry={summary.reload}
            />
          ) : (
            <Loading />
          )
        ) : (
          <div className="stack">
            <dl className="stat-row">
              <StatTile label="Esperado">
                <Money
                  cents={summary.data.expected_cents}
                  currency={summary.data.currency}
                  baseCurrency={summary.data.currency}
                />
              </StatTile>
              <StatTile label="Recibido">
                <Money
                  cents={summary.data.received_cents}
                  currency={summary.data.currency}
                  baseCurrency={summary.data.currency}
                />
              </StatTile>
              {summary.data.unassigned_count > 0 && (
                <StatTile
                  label="Sin fuente"
                  hint={
                    summary.data.unassigned_count === 1
                      ? "1 ingreso"
                      : `${summary.data.unassigned_count} ingresos`
                  }
                >
                  <Money
                    cents={summary.data.unassigned_cents}
                    currency={summary.data.currency}
                    baseCurrency={summary.data.currency}
                  />
                </StatTile>
              )}
            </dl>
            {summary.data.unconverted > 0 && (
              <Notice tone="warning">
                {summary.data.unconverted === 1
                  ? "Un ingreso en otra moneda no se sumó: falta su tipo de cambio."
                  : `${summary.data.unconverted} ingresos en otra moneda no se sumaron: falta su tipo de cambio.`}
              </Notice>
            )}
            <DataList
              caption="Fuentes de ingreso del mes"
              columns={columns}
              rows={summary.data.sources}
              rowKey={(line) => line.id}
              empty={
                isOwner
                  ? "Todavía no hay fuentes de ingreso. Agrega la primera, como tu sueldo."
                  : "Todavía no hay fuentes de ingreso."
              }
            />
          </div>
        )}
      </Card>
      {isOwner && archived.length > 0 && (
        <Card title="Fuentes archivadas">
          <ul className="stack stack--tight">
            {archived.map((source) => (
              <li
                key={source.id}
                className="cluster cluster--between"
              >
                <span>{source.name}</span>
                <Button
                  variant="secondary"
                  small
                  onClick={() => toggle(source)}
                >
                  Restaurar
                </Button>
              </li>
            ))}
          </ul>
        </Card>
      )}
      {dialog !== null && options.data !== null && (
        <IncomeSourceDialog
          spaceId={space.id}
          source={dialog.kind === "edit" ? dialog.source : undefined}
          options={options.data}
          onClose={() => setDialog(null)}
          onSaved={(source) => handleDone(`${source.name} quedó guardada.`)}
        />
      )}
    </div>
  );
}

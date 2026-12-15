import { useCallback, useState } from "react";

import { Button } from "../../components/Button";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { DataList } from "../../components/DataList";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import type { Column } from "../../components/Table";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { formatDate } from "../../lib/dates";
import { formatRate } from "../../lib/format";
import { deleteExchangeRate, fetchCatalog, listExchangeRates } from "../../lib/ledgerEndpoints";
import type { ExchangeRate } from "../../lib/ledgerTypes";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { ExchangeRateDialog } from "./ExchangeRateDialog";

/** Diálogo abierto en la pantalla. */
type OpenDialog = { kind: "create" } | { kind: "delete"; rate: ExchangeRate } | null;

/** Lee al mismo tiempo los tipos de cambio del espacio y el catálogo de monedas. */
async function loadRates(spaceId: string) {
  const [rates, catalog] = await Promise.all([listExchangeRates(spaceId), fetchCatalog()]);
  return { rates: rates.items, currencies: catalog.currencies };
}

/**
 * Tipos de cambio manuales del espacio (D-042), para su Titular. Con ellos Konto pasa a la
 * moneda base los saldos y movimientos de cuentas en otra moneda: usa el del día o, si no hay,
 * el anterior más cercano. Los importes que no se pueden convertir se avisan en el tablero.
 */
export function ExchangeRatesPage() {
  const space = useCurrentSpace();
  const load = useCallback(() => loadRates(space.id), [space.id]);
  const data = useLoad(load);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();

  /** Cierra el diálogo, avisa del resultado y vuelve a leer la lista. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    data.reload();
  };

  /** Borra el tipo de cambio confirmado. */
  const remove = (rate: ExchangeRate) => {
    void submit.run(async () => {
      await deleteExchangeRate(space.id, rate.id);
      handleDone(
        `El tipo de cambio de ${rate.currency} del ${formatDate(rate.rate_date)} quedó borrado.`,
      );
    });
  };

  if (data.data === null) {
    return data.error !== null ? (
      <ErrorState
        message={data.error.message}
        onRetry={data.reload}
      />
    ) : (
      <Loading />
    );
  }
  const currencies = data.data.currencies.filter(
    (currency) => currency.active && currency.code !== space.base_currency,
  );

  const columns: ReadonlyArray<Column<ExchangeRate>> = [
    {
      key: "currency",
      header: "Moneda",
      card: "title",
      render: (rate) => <span className="table__primary">{rate.currency}</span>,
    },
    {
      key: "date",
      header: "Fecha",
      render: (rate) => formatDate(rate.rate_date),
    },
    {
      key: "rate",
      header: "Tipo de cambio",
      align: "right",
      card: "aside",
      render: (rate) => (
        <span className="amount">
          1 {rate.currency} = {formatRate(rate.rate)} {space.base_currency}
        </span>
      ),
    },
    {
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (rate) => (
        <Button
          variant="secondary"
          small
          onClick={() => setDialog({ kind: "delete", rate })}
        >
          Borrar
        </Button>
      ),
    },
  ];

  return (
    <div className="stack">
      <div className="cluster cluster--between">
        <h2>Tipos de cambio</h2>
        <Button
          small
          disabled={currencies.length === 0}
          onClick={() => setDialog({ kind: "create" })}
        >
          Registrar tipo de cambio
        </Button>
      </div>
      <p className="muted">
        Sirven para sumar en {space.base_currency} lo que está en otra moneda. Konto usa el del día
        o, si no hay, el anterior más cercano.
      </p>
      {message !== null && <Notice tone="success">{message}</Notice>}
      {submit.error !== null && dialog === null && (
        <Notice tone="error">{submit.error.message}</Notice>
      )}
      <DataList
        caption="Tipos de cambio"
        columns={columns}
        rows={data.data.rates}
        rowKey={(rate) => rate.id}
        empty="Todavía no hay tipos de cambio registrados."
      />
      {dialog?.kind === "create" && (
        <ExchangeRateDialog
          spaceId={space.id}
          baseCurrency={space.base_currency}
          timeZone={space.timezone}
          currencies={currencies}
          onClose={() => setDialog(null)}
          onSaved={(rate) => handleDone(`El tipo de cambio de ${rate.currency} quedó guardado.`)}
        />
      )}
      {dialog?.kind === "delete" && (
        <ConfirmDialog
          title="Borrar tipo de cambio"
          confirmLabel="Borrar"
          danger
          busy={submit.busy}
          error={submit.error?.message}
          onConfirm={() => remove(dialog.rate)}
          onCancel={() => setDialog(null)}
        >
          Se borra el tipo de cambio de {dialog.rate.currency} del{" "}
          {formatDate(dialog.rate.rate_date)}. Los movimientos que ya guardaron el suyo no cambian.
        </ConfirmDialog>
      )}
    </div>
  );
}

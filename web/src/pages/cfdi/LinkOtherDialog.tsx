import { useCallback, useMemo, useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { SearchForm } from "../../components/SearchForm";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { linkCfdi } from "../../lib/cfdiEndpoints";
import { CFDI_TRANSACTION_LABELS, cfdiDate } from "../../lib/cfdiLabels";
import type { CfdiDetail, CfdiTransactionType } from "../../lib/cfdiTypes";
import { formatDate } from "../../lib/dates";
import { listTransactions } from "../../lib/ledgerEndpoints";
import type { Transaction } from "../../lib/ledgerTypes";

/** Días alrededor de la fecha del CFDI en que se buscan movimientos. */
const SEARCH_DAYS = 45;

/** Corre una fecha AAAA-MM-DD unos días, sin depender de la zona del navegador. */
function shiftDay(day: string, days: number): string {
  const date = new Date(`${day}T00:00:00Z`);
  date.setUTCDate(date.getUTCDate() + days);
  return date.toISOString().slice(0, 10);
}

/** Propiedades de LinkOtherDialog. */
interface LinkOtherDialogProps {
  spaceId: string;
  document: CfdiDetail;
  type: CfdiTransactionType;
  baseCurrency: string;
  onClose: () => void;
  onLinked: (detail: CfdiDetail) => void;
}

/**
 * Ligar un CFDI con un movimiento que no salió en la propuesta, por ejemplo un depósito con
 * comisión o de otra fecha: busca entre los del tipo que le toca, a 45 días de la fecha del CFDI,
 * por texto o importe. El servidor revisa que el movimiento sirva.
 */
export function LinkOtherDialog({
  spaceId,
  document,
  type,
  baseCurrency,
  onClose,
  onLinked,
}: LinkOtherDialogProps) {
  const [text, setText] = useState("");
  const submit = useSubmit();
  const day = cfdiDate(document);
  const filter = useMemo(
    () => ({
      type,
      from: shiftDay(day, -SEARCH_DAYS),
      to: shiftDay(day, SEARCH_DAYS),
      q: text,
    }),
    [type, day, text],
  );
  const load = useCallback(() => listTransactions(spaceId, filter, ""), [spaceId, filter]);
  const results = useLoad(load);

  /** Liga el movimiento elegido. */
  const link = (item: Transaction) => {
    void submit.run(async () => {
      onLinked(await linkCfdi(spaceId, document.id, item.id));
    });
  };

  return (
    <Dialog
      title="Ligar con otro movimiento"
      onClose={onClose}
      busy={submit.busy}
    >
      <DialogBody>
        <p className="muted">
          Movimientos que son {CFDI_TRANSACTION_LABELS[type]}, del {formatDate(filter.from)} al{" "}
          {formatDate(filter.to)}.
        </p>
        <SearchForm
          label="Buscar"
          placeholder="Descripción o importe"
          initialText={text}
          onSearch={setText}
        />
        {submit.error !== null && <Notice tone="error">{submit.error.message}</Notice>}
        {results.error !== null ? (
          <ErrorState
            message={results.error.message}
            onRetry={results.reload}
          />
        ) : results.data === null ? (
          <Loading />
        ) : results.data.items.length === 0 ? (
          <p className="muted">No hay movimientos que coincidan.</p>
        ) : (
          <ul
            className="upload-results"
            aria-label="Movimientos"
          >
            {results.data.items.map((item) => (
              <li
                key={item.id}
                className="upload-results__item"
              >
                <div className="cluster cluster--between">
                  <span>
                    {formatDate(item.date)} · {item.description || item.category_name}
                  </span>
                  <Money
                    cents={item.amount_cents}
                    currency={item.account_currency}
                    baseCurrency={baseCurrency}
                  />
                </div>
                <div className="cluster cluster--between">
                  <span className="muted">{item.account_name}</span>
                  <Button
                    small
                    variant="secondary"
                    disabled={submit.busy}
                    onClick={() => link(item)}
                  >
                    Ligar
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </DialogBody>
      <DialogFooter>
        <Button
          variant="secondary"
          disabled={submit.busy}
          onClick={onClose}
        >
          Cerrar
        </Button>
      </DialogFooter>
    </Dialog>
  );
}

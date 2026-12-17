import { useCallback, useMemo, useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { ErrorState } from "../../components/ErrorState";
import { Field } from "../../components/Field";
import { Loading } from "../../components/Loading";
import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { SearchForm } from "../../components/SearchForm";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { linkCfdi } from "../../lib/cfdiEndpoints";
import { CFDI_TRANSACTION_LABELS, cfdiDate } from "../../lib/cfdiLabels";
import type {
  CfdiDetail,
  CfdiLinkInput,
  CfdiPaymentGroup,
  CfdiTransactionType,
} from "../../lib/cfdiTypes";
import { formatDate } from "../../lib/dates";
import { centsToInput, parseAmount } from "../../lib/format";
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
  /** En un complemento: el pago que se liga. */
  payment?: CfdiPaymentGroup;
  onClose: () => void;
  onLinked: (detail: CfdiDetail) => void;
}

/**
 * Ligar un CFDI con un movimiento que no salió en la propuesta, por ejemplo un depósito con
 * comisión, de otra fecha o que paga varias facturas: busca entre los del tipo que le toca, a 45
 * días de la fecha del CFDI (o del pago), por texto o importe. En una factura se puede decir cuánto
 * se le aplica; vacío, Konto aplica lo que cabe en su saldo y en lo libre del movimiento. El
 * servidor revisa que el movimiento sirva.
 */
export function LinkOtherDialog({
  spaceId,
  document,
  type,
  baseCurrency,
  payment,
  onClose,
  onLinked,
}: LinkOtherDialogProps) {
  const [text, setText] = useState("");
  const [applied, setApplied] = useState(
    payment === undefined ? centsToInput(document.balance_cents) : "",
  );
  const submit = useSubmit();
  const day = payment?.date ?? cfdiDate(document);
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

  /** Liga el movimiento elegido: un pago del complemento o una parte de la factura. */
  const link = (item: Transaction) => {
    const input: CfdiLinkInput = { transaction_id: item.id };
    if (payment !== undefined) {
      input.payment_number = payment.number;
    } else if (applied.trim() !== "") {
      const cents = parseAmount(applied);
      if (cents === null || cents <= 0) {
        submit.fail({
          applied_cents: "Escribe un importe mayor que cero, con hasta dos decimales.",
        });
        return;
      }
      input.applied_cents = cents;
    }
    void submit.run(async () => {
      onLinked(await linkCfdi(spaceId, document.id, input));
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
        {payment === undefined && (
          <Field
            label={`Aplicar a la factura (${document.currency})`}
            inputMode="decimal"
            value={applied}
            onValueChange={setApplied}
            hint="Lo que paga este movimiento de la factura. Vacío: lo que quepa."
            error={submit.fields.applied_cents ?? submit.fields.transaction_cents}
          />
        )}
        <SearchForm
          label="Buscar"
          placeholder="Descripción o importe"
          initialText={text}
          onSearch={setText}
        />
        {submit.error !== null &&
          submit.fields.applied_cents === undefined &&
          submit.fields.transaction_cents === undefined && (
            <Notice tone="error">
              {submit.fields.transaction_id ?? submit.fields.payment_number ?? submit.error.message}
            </Notice>
          )}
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

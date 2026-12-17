import { useCallback, useMemo, useState } from "react";
import { useSearchParams } from "react-router";

import { Button } from "../../components/Button";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { LoadMore } from "../../components/LoadMore";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import { SelectField } from "../../components/SelectField";
import { useLedgerOptions } from "../../hooks/useLedgerOptions";
import { usePagedList } from "../../hooks/usePagedList";
import { useSubmit } from "../../hooks/useSubmit";
import { formatCount } from "../../lib/format";
import { identifyTransactions, listTransactions } from "../../lib/ledgerEndpoints";
import { accountOptions } from "../../lib/ledgerOptions";
import type { IdentifyBatch, IdentifyResult, Transaction } from "../../lib/ledgerTypes";
import { EMPTY_FILTER } from "../../lib/movements";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { LearnRuleNotice } from "../movements/LearnRuleNotice";
import { IdentifyBatchBar } from "./IdentifyBatchBar";
import { IdentifyDialog } from "./IdentifyDialog";
import { missingText } from "./identifyRules";
import { ToIdentifyList } from "./ToIdentifyList";

/** Texto del resultado de una identificación por lote. */
function batchText(result: IdentifyResult): string {
  const updated =
    result.updated === 1
      ? "Se actualizó 1 movimiento."
      : `Se actualizaron ${formatCount(result.updated)} movimientos.`;
  if (result.skipped === 0) {
    return updated;
  }
  const skipped =
    result.skipped === 1 ? "1 no se tocó" : `${formatCount(result.skipped)} no se tocaron`;
  return `${updated} ${skipped}: la categoría no es de su clase o no te toca cambiarlos.`;
}

/**
 * Bandeja «Por identificar» (secciones 10.7 y 15.3): reúne para todo el espacio los movimientos
 * a los que les falta categoría o persona, sobre todo los que entraron con un estado de cuenta.
 * Se identifican uno por uno (edición rápida) o por lote; con las dos cosas el movimiento queda
 * confirmado y sale de la bandeja. Cuando el Titular corrige la categoría de un comercio, Konto
 * ofrece crear la regla para los siguientes. `?cuenta=` filtra por cuenta, como llega desde una
 * importación.
 */
export function ToIdentifyPage() {
  const space = useCurrentSpace();
  const [params, setParams] = useSearchParams();
  const accountId = params.get("cuenta") ?? "";
  const options = useLedgerOptions(space.id);
  const submit = useSubmit();
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  const [editing, setEditing] = useState<Transaction | null>(null);
  const [learnFor, setLearnFor] = useState<Transaction | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const canWork = space.role !== "viewer";

  const fetchPage = useCallback(
    (cursor: string) =>
      listTransactions(
        space.id,
        { ...EMPTY_FILTER, status: "to_identify", account_id: accountId },
        cursor,
      ),
    [space.id, accountId],
  );
  const list = usePagedList(fetchPage);
  const categories = useMemo(() => options.data?.categories ?? [], [options.data]);
  const uncategorizedId =
    categories.find((category) => category.system_key === "uncategorized")?.id ?? "";
  const editableIds = list.items.filter((item) => item.can_edit).map((item) => item.id);

  /** Cambia el filtro de cuenta en la dirección; la lista se vuelve a pedir. */
  const changeAccount = (next: string) => {
    setSelected(new Set());
    setParams(next === "" ? {} : { cuenta: next }, { replace: true });
  };

  /** Marca o desmarca un movimiento para el lote. */
  const toggle = (transactionId: string, checked: boolean) => {
    setSelected((current) => {
      const next = new Set(current);
      if (checked) {
        next.add(transactionId);
      } else {
        next.delete(transactionId);
      }
      return next;
    });
  };

  /**
   * Después de la edición rápida: el movimiento confirmado sale de la bandeja y el que sigue
   * incompleto se actualiza. Si el Titular le cambió la categoría a un comercio, se ofrece la
   * regla aprendida.
   */
  const handleSaved = (before: Transaction, saved: Transaction) => {
    setEditing(null);
    const category = categories.find((item) => item.id === saved.category_id);
    const offer =
      space.role === "owner" &&
      saved.merchant_key !== "" &&
      saved.category_id !== before.category_id &&
      category !== undefined &&
      !category.is_system;
    setLearnFor(offer ? saved : null);
    if (saved.status === "confirmed") {
      list.updateItems((items) => items.filter((item) => item.id !== saved.id));
      toggle(saved.id, false);
      setMessage("El movimiento quedó identificado y salió de la bandeja.");
    } else {
      list.updateItems((items) => items.map((item) => (item.id === saved.id ? saved : item)));
      setMessage(`Se guardó. ${missingText(saved, uncategorizedId)} para confirmarlo.`);
    }
  };

  /** Aplica la categoría o la persona a los elegidos y vuelve a leer la bandeja. */
  const applyBatch = (batch: IdentifyBatch) => {
    void submit.run(async () => {
      const result = await identifyTransactions(space.id, batch);
      setSelected(new Set());
      setLearnFor(null);
      setMessage(batchText(result));
      list.reload();
    });
  };

  return (
    <div className="page">
      <PageHeader
        title="Por identificar"
        lead="Movimientos a los que les falta categoría o persona"
      />
      {message !== null && <Notice tone="success">{message}</Notice>}
      {submit.error !== null && <Notice tone="error">{submit.error.message}</Notice>}
      {options.error !== null && (
        <ErrorState
          message={options.error.message}
          onRetry={options.reload}
        />
      )}
      {learnFor !== null && (
        <LearnRuleNotice
          spaceId={space.id}
          transaction={learnFor}
          onLearned={() => {
            setLearnFor(null);
            setMessage(
              `Listo: los próximos movimientos de ${learnFor.merchant_key} irán a «${learnFor.category_name}».`,
            );
          }}
          onDismiss={() => setLearnFor(null)}
        />
      )}
      {options.data !== null && (
        <div className="filters">
          <SelectField
            label="Cuenta"
            value={accountId}
            options={[
              { value: "", label: "Todas las cuentas" },
              ...accountOptions(options.data.accounts, accountId),
            ]}
            onValueChange={changeAccount}
          />
        </div>
      )}
      {canWork && selected.size > 0 && options.data !== null && (
        <IdentifyBatchBar
          transactionIds={[...selected]}
          categories={options.data.categories}
          people={options.data.people}
          busy={submit.busy}
          onApply={applyBatch}
          onClear={() => setSelected(new Set())}
        />
      )}
      {canWork && editableIds.length > 1 && selected.size < editableIds.length && (
        <div className="cluster">
          <Button
            variant="secondary"
            small
            onClick={() => setSelected(new Set(editableIds))}
          >
            Elegir los {formatCount(editableIds.length)} que puedo identificar
          </Button>
        </div>
      )}
      {list.error !== null ? (
        <ErrorState
          message={list.error.message}
          onRetry={list.reload}
        />
      ) : list.loading && list.items.length === 0 ? (
        <Loading />
      ) : (
        <ToIdentifyList
          items={list.items}
          baseCurrency={space.base_currency}
          uncategorizedId={uncategorizedId}
          selected={selected}
          onToggle={canWork ? toggle : undefined}
          onIdentify={canWork && options.data !== null ? setEditing : undefined}
        />
      )}
      <LoadMore
        hasMore={list.hasMore}
        loadingMore={list.loadingMore}
        error={list.moreError?.message ?? null}
        onLoadMore={list.loadMore}
      />
      {editing !== null && options.data !== null && (
        <IdentifyDialog
          spaceId={space.id}
          transaction={editing}
          categories={options.data.categories}
          people={options.data.people}
          onClose={() => setEditing(null)}
          onSaved={(saved) => handleSaved(editing, saved)}
        />
      )}
    </div>
  );
}

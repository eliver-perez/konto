import { useCallback, useMemo, useState } from "react";
import { Link, useLocation, useParams, useSearchParams } from "react-router";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import { useLedgerOptions } from "../../hooks/useLedgerOptions";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { formatDate } from "../../lib/dates";
import {
  deleteTransaction,
  fetchTransaction,
  fetchTransfer,
  restoreTransaction,
} from "../../lib/ledgerEndpoints";
import { transactionTypeLabel } from "../../lib/ledgerLabels";
import { ledgerNames } from "../../lib/ledgerOptions";
import type { Transaction, Transfer } from "../../lib/ledgerTypes";
import {
  isPlainMovement,
  movementsListPath,
  movementTitle,
  signedAmount,
} from "../../lib/movements";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { CfdiAllocationDialog } from "./CfdiAllocationDialog";
import { LearnRuleNotice } from "./LearnRuleNotice";
import { MovementCfdiCard } from "./MovementCfdiCard";
import { PlanNotice } from "./PlanNotice";
import { MovementDetails } from "./MovementDetails";
import { MovementHistory } from "./MovementHistory";
import { TransactionDialog } from "./TransactionDialog";
import { TransferDialog } from "./TransferDialog";

/**
 * Diálogo abierto en la pantalla. El reparto entre facturas puede abrir con una factura agregada,
 * cuando se llega desde su detalle (?repartir=id).
 */
type OpenDialog =
  | { kind: "edit" }
  | { kind: "transfer"; transfer: Transfer }
  | { kind: "delete" }
  | { kind: "allocate"; include?: string }
  | null;

/**
 * Detalle de un movimiento (sección 15.3): importe, datos e historia tomada de la bitácora. Quien
 * puede cambiarlo (el Titular, o el Editor si lo capturó él) lo edita, lo borra y lo restaura;
 * las patas de una transferencia se editan y se borran juntas. Si el Titular corrige la
 * categoría de un movimiento con comercio reconocido, Konto ofrece aplicarla a los futuros. Muestra
 * sus facturas y, a quien captura, el reparto del movimiento entre varias (etapa 8).
 */
export function MovementDetailPage() {
  const { id = "" } = useParams();
  const space = useCurrentSpace();
  const location = useLocation();
  const load = useCallback(() => fetchTransaction(space.id, id), [space.id, id]);
  const detail = useLoad(load);
  const options = useLedgerOptions(space.id);
  const [searchParams, setSearchParams] = useSearchParams();
  const [dialog, setDialog] = useState<OpenDialog>(() => {
    const include = searchParams.get("repartir");
    return include === null ? null : { kind: "allocate", include };
  });
  const [message, setMessage] = useState<string | null>(null);
  const [learnFor, setLearnFor] = useState<Transaction | null>(null);
  const submit = useSubmit();
  const names = useMemo(
    () => (options.data === null ? new Map<string, string>() : ledgerNames(options.data)),
    [options.data],
  );

  /** Cierra el reparto y quita ?repartir= de la dirección, para no abrirlo otra vez al recargar. */
  const closeAllocation = () => {
    setDialog(null);
    if (searchParams.has("repartir")) {
      setSearchParams({}, { replace: true });
    }
  };

  /** Cierra el diálogo, avisa y vuelve a leer el movimiento con su historia. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    detail.reload();
  };

  if (detail.data === null) {
    return detail.error !== null ? (
      <ErrorState
        message={detail.error.message}
        onRetry={detail.reload}
      />
    ) : (
      <Loading />
    );
  }
  const current = detail.data;
  const deleted = current.deleted_at !== null;
  const isTransfer = current.transfer_id !== null;
  // La compra a MSI y sus mensualidades se borran desde el plan, en la pantalla de la tarjeta.
  const inPlan = current.installment_plan_id !== null;
  const account = options.data?.accounts.find((item) => item.id === current.account_id);

  /**
   * Después de editar: si el Titular cambió la categoría de un movimiento con comercio
   * reconocido a una que no es de sistema, ofrece aplicarla a los futuros.
   */
  const handleEdited = (saved: Transaction) => {
    const category = options.data?.categories.find((item) => item.id === saved.category_id);
    const offer =
      space.role === "owner" &&
      saved.merchant_key !== "" &&
      saved.category_id !== current.category_id &&
      category !== undefined &&
      !category.is_system;
    setLearnFor(offer ? saved : null);
    handleDone("El movimiento quedó guardado.");
  };

  /** Lee la transferencia completa y abre su edición. */
  const editTransfer = () => {
    if (current.transfer_id === null) {
      return;
    }
    const transferId = current.transfer_id;
    void submit.run(async () => {
      setDialog({ kind: "transfer", transfer: await fetchTransfer(space.id, transferId) });
    });
  };

  /** Borra el movimiento confirmado (con su otra pata, si es transferencia). */
  const remove = () => {
    void submit.run(async () => {
      await deleteTransaction(space.id, current.id);
      setLearnFor(null);
      handleDone(isTransfer ? "La transferencia quedó borrada." : "El movimiento quedó borrado.");
    });
  };

  /** Restaura el movimiento borrado. */
  const restore = () => {
    setMessage(null);
    void submit.run(async () => {
      await restoreTransaction(space.id, current.id);
      handleDone(
        isTransfer ? "La transferencia quedó restaurada." : "El movimiento quedó restaurado.",
      );
    });
  };

  const editButton = (
    <Button
      disabled={options.data === null}
      onClick={() => setDialog({ kind: "edit" })}
    >
      Editar
    </Button>
  );

  /**
   * Botones del encabezado según el movimiento: restaurar si está borrado; editar y borrar si
   * no. La compra a MSI solo se edita (sin cambiar importe ni fecha) y su mensualidad, nada.
   */
  const pageActions = () => {
    if (!current.can_edit) {
      return undefined;
    }
    if (inPlan) {
      return isPlainMovement(current) && !deleted ? editButton : undefined;
    }
    if (deleted) {
      return (
        <Button
          busy={submit.busy}
          onClick={restore}
        >
          Restaurar
        </Button>
      );
    }
    return (
      <>
        {isPlainMovement(current) && editButton}
        {isTransfer && (
          <Button
            busy={submit.busy && dialog === null}
            disabled={options.data === null}
            onClick={editTransfer}
          >
            Editar transferencia
          </Button>
        )}
        <Button
          variant="danger"
          onClick={() => setDialog({ kind: "delete" })}
        >
          Borrar
        </Button>
      </>
    );
  };

  return (
    <div className="page">
      <p>
        <Link to={movementsListPath(location.state)}>← Movimientos</Link>
      </p>
      <PageHeader
        title={movementTitle(current)}
        lead={`${transactionTypeLabel(current.type)} · ${formatDate(current.date)}`}
        actions={pageActions()}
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
      {deleted && (
        <Notice tone="warning">
          Este movimiento está borrado: no cuenta en saldos ni reportes.
        </Notice>
      )}
      {inPlan && (
        <PlanNotice
          transaction={current}
          cardName={account?.name ?? "la tarjeta"}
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
      <Card>
        <div className="stack">
          <div className="cluster cluster--tight">
            <p className="amount-large">
              <Money
                cents={signedAmount(current)}
                currency={current.account_currency}
                baseCurrency={space.base_currency}
                colored
              />
            </p>
            {current.status === "to_identify" && <Badge tone="warning">Por identificar</Badge>}
          </div>
          <MovementDetails
            transaction={current}
            account={account}
            baseCurrency={space.base_currency}
            timeZone={space.timezone}
          />
        </div>
      </Card>
      {(isPlainMovement(current) || (current.cfdi ?? null) !== null) && (
        <MovementCfdiCard
          cfdi={current.cfdi ?? null}
          currency={current.account_currency}
          amountCents={current.amount_cents}
          canAllocate={space.role !== "viewer" && isPlainMovement(current) && !deleted}
          onAllocate={() => setDialog({ kind: "allocate" })}
        />
      )}
      <Card title="Historia">
        <MovementHistory
          history={current.history}
          timeZone={space.timezone}
          names={names}
          currency={current.account_currency}
          baseCurrency={space.base_currency}
        />
      </Card>
      {dialog?.kind === "edit" && options.data !== null && (
        <TransactionDialog
          space={space}
          options={options.data}
          transaction={current}
          onClose={() => setDialog(null)}
          onSaved={handleEdited}
        />
      )}
      {dialog?.kind === "transfer" && options.data !== null && (
        <TransferDialog
          space={space}
          options={options.data}
          transfer={dialog.transfer}
          onClose={() => setDialog(null)}
          onSaved={() => handleDone("La transferencia quedó guardada.")}
        />
      )}
      {dialog?.kind === "allocate" && isPlainMovement(current) && !deleted && (
        <CfdiAllocationDialog
          spaceId={space.id}
          transaction={current}
          includeDocument={dialog.include}
          onClose={closeAllocation}
          onSaved={() => {
            closeAllocation();
            setMessage("El reparto entre facturas quedó guardado.");
            detail.reload();
          }}
        />
      )}
      {dialog?.kind === "delete" && (
        <ConfirmDialog
          title={isTransfer ? "Borrar transferencia" : "Borrar movimiento"}
          confirmLabel="Borrar"
          danger
          busy={submit.busy}
          error={submit.error?.message}
          onConfirm={remove}
          onCancel={() => setDialog(null)}
        >
          {isTransfer
            ? "Se borran las dos partes de la transferencia. Puedes restaurarla después."
            : "Deja de contar en saldos y reportes. Puedes restaurarlo después."}
        </ConfirmDialog>
      )}
    </div>
  );
}

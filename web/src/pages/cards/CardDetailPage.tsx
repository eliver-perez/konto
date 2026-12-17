import { useCallback, useState } from "react";
import { useParams } from "react-router";

import { ButtonLink } from "../../components/ButtonLink";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import { useLedgerOptions } from "../../hooks/useLedgerOptions";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { formatDate } from "../../lib/dates";
import { cancelInstallmentPlan, deleteInstallmentPlan, fetchCard } from "../../lib/ledgerEndpoints";
import { accountLabel } from "../../lib/ledgerOptions";
import type { CardPeriod, InstallmentPlan } from "../../lib/ledgerTypes";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { CardOverview } from "./CardOverview";
import { CardPaymentDialog } from "./CardPaymentDialog";
import { InstallmentPlanDialog } from "./InstallmentPlanDialog";
import { PaymentPeriodCard } from "./PaymentPeriodCard";
import { PeriodDialog } from "./PeriodDialog";
import { PeriodHistory } from "./PeriodHistory";
import { PlansCard } from "./PlansCard";

/** Diálogo abierto en la pantalla. */
type OpenDialog =
  | { kind: "pay" }
  | { kind: "period"; period: CardPeriod }
  | { kind: "plan" }
  | { kind: "cancel-plan"; plan: InstallmentPlan }
  | { kind: "delete-plan"; plan: InstallmentPlan }
  | null;

/**
 * Pantalla de una tarjeta (sección 9.2): deuda, crédito disponible y periodo en curso; el pago
 * del último corte con su estado; el historial de periodos y las compras a meses sin intereses.
 * Quien captura registra pagos, datos del estado de cuenta y compras a MSI. Los datos de la
 * tarjeta y sus plásticos se editan en su detalle de cuenta.
 */
export function CardDetailPage() {
  const { id = "" } = useParams();
  const space = useCurrentSpace();
  const loadCard = useCallback(() => fetchCard(space.id, id), [space.id, id]);
  const card = useLoad(loadCard);
  // Los diálogos de pago y de MSI ofrecen las cuentas, categorías y personas del espacio.
  const options = useLedgerOptions(space.id);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();
  const canCapture = space.role !== "viewer";

  /** Cierra el diálogo, avisa del resultado y vuelve a leer la tarjeta. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    card.reload();
    options.reload();
  };

  /** Cancela o borra un plan de MSI, según el diálogo de confirmación abierto. */
  const changePlan = (plan: InstallmentPlan, remove: boolean) => {
    void submit.run(async () => {
      if (remove) {
        await deleteInstallmentPlan(space.id, plan.id);
        handleDone("El plan quedó borrado, con su compra y sus mensualidades.");
      } else {
        await cancelInstallmentPlan(space.id, plan.id);
        handleDone("El plan quedó cancelado: ya no se cargarán más mensualidades.");
      }
    });
  };

  if (card.data === null) {
    return card.error !== null ? (
      <ErrorState
        message={card.error.message}
        onRetry={card.reload}
      />
    ) : (
      <Loading />
    );
  }
  const current = card.data;
  const detail = accountLabel(current).slice(current.name.length).replace(/^ · /, "");
  const lead = [
    detail === "" ? "Tarjeta de crédito" : detail,
    current.archived_at === null ? "" : "archivada",
  ]
    .filter((part) => part !== "")
    .join(" · ");

  return (
    <div className="page">
      <PageHeader
        title={current.name}
        lead={lead}
        actions={
          <span className="cluster cluster--tight">
            <ButtonLink
              to={`/movimientos?account_id=${current.id}`}
              variant="secondary"
            >
              Movimientos
            </ButtonLink>
            <ButtonLink
              to={`/cuentas/${current.id}`}
              variant="secondary"
            >
              Datos y plásticos
            </ButtonLink>
            {canCapture && current.archived_at === null && (
              <ButtonLink
                to={`/importaciones?cuenta=${current.id}`}
                variant="secondary"
              >
                Importar estado de cuenta
              </ButtonLink>
            )}
          </span>
        }
      />
      {message !== null && <Notice tone="success">{message}</Notice>}
      {submit.error !== null && dialog === null && (
        <Notice tone="error">{submit.error.message}</Notice>
      )}
      <CardOverview
        card={current}
        baseCurrency={space.base_currency}
      />
      <PaymentPeriodCard
        card={current}
        baseCurrency={space.base_currency}
        canCapture={canCapture}
        onPay={() => setDialog({ kind: "pay" })}
        onEditPeriod={(period) => setDialog({ kind: "period", period })}
      />
      <PlansCard
        card={current}
        baseCurrency={space.base_currency}
        canCapture={canCapture}
        onCreate={() => setDialog({ kind: "plan" })}
        onCancel={(plan) => setDialog({ kind: "cancel-plan", plan })}
        onDelete={(plan) => setDialog({ kind: "delete-plan", plan })}
      />
      <PeriodHistory
        card={current}
        baseCurrency={space.base_currency}
        canCapture={canCapture}
        onEditPeriod={(period) => setDialog({ kind: "period", period })}
      />
      {dialog?.kind === "pay" && options.data !== null && (
        <CardPaymentDialog
          space={space}
          card={current}
          accounts={options.data.accounts}
          onClose={() => setDialog(null)}
          onSaved={handleDone}
        />
      )}
      {dialog?.kind === "period" && (
        <PeriodDialog
          spaceId={space.id}
          accountId={current.id}
          period={dialog.period}
          currency={current.currency}
          baseCurrency={space.base_currency}
          onClose={() => setDialog(null)}
          onSaved={(period) =>
            handleDone(`Datos del corte del ${formatDate(period.statement_date)} guardados.`)
          }
        />
      )}
      {dialog?.kind === "plan" && options.data !== null && (
        <InstallmentPlanDialog
          space={space}
          card={current}
          options={options.data}
          onClose={() => setDialog(null)}
          onSaved={(plan) =>
            handleDone(
              `${plan.description === "" ? "La compra" : plan.description} quedó a ${plan.months} meses.`,
            )
          }
        />
      )}
      {dialog?.kind === "cancel-plan" && (
        <ConfirmDialog
          title="Cancelar el plan"
          confirmLabel="Cancelar el plan"
          dismissLabel="Volver"
          busy={submit.busy}
          error={submit.error?.message}
          onConfirm={() => changePlan(dialog.plan, false)}
          onCancel={() => setDialog(null)}
        >
          Úsalo si liquidaste la compra antes de tiempo o la devolviste. Las{" "}
          {dialog.plan.remaining_count} mensualidades por cargar se quitan; la compra y las
          mensualidades ya cargadas se quedan.
        </ConfirmDialog>
      )}
      {dialog?.kind === "delete-plan" && (
        <ConfirmDialog
          title="Borrar el plan"
          confirmLabel="Borrar"
          danger
          busy={submit.busy}
          error={submit.error?.message}
          onConfirm={() => changePlan(dialog.plan, true)}
          onCancel={() => setDialog(null)}
        >
          Úsalo si el plan se capturó por error: se borran la compra y todas sus mensualidades, y no
          se puede restaurar.
        </ConfirmDialog>
      )}
    </div>
  );
}

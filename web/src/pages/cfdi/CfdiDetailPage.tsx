import { useCallback, useState } from "react";
import { Link, useParams } from "react-router";

import { Badge } from "../../components/Badge";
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
import {
  fetchCfdi,
  ignoreCfdi,
  linkCfdi,
  restoreCfdi,
  setCfdiDirection,
  unlinkCfdi,
} from "../../lib/cfdiEndpoints";
import {
  CFDI_STATUS_TONES,
  cfdiAmount,
  cfdiCounterpart,
  cfdiStatusLabel,
  cfdiTitle,
} from "../../lib/cfdiLabels";
import type {
  CfdiDetail,
  CfdiDirection,
  CfdiLinkView,
  CfdiPaymentGroup,
  CfdiUnlinkInput,
} from "../../lib/cfdiTypes";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { CfdiDirectionCard } from "./CfdiDirectionCard";
import { CfdiFacts } from "./CfdiFacts";
import { CfdiInvoiceCard } from "./CfdiInvoiceCard";
import { CfdiPaymentGroupsCard } from "./CfdiPaymentGroupsCard";
import { CfdiPaymentsCard } from "./CfdiPaymentsCard";
import { CfdiTransactionDialog } from "./CfdiTransactionDialog";
import { LinkOtherDialog } from "./LinkOtherDialog";

/** Diálogo abierto en la pantalla; en un complemento, con el pago al que se refiere. */
type OpenDialog =
  | { kind: "create"; payment?: CfdiPaymentGroup }
  | { kind: "search"; payment?: CfdiPaymentGroup }
  | { kind: "unlink"; input: CfdiUnlinkInput; explanation: string }
  | { kind: "direction" }
  | null;

/**
 * Detalle de un CFDI (sección 11, etapas 7 y 8): sus datos y el XML, la pregunta de sentido si no la
 * tiene, sus avisos, sus movimientos (en una factura, los ligados y los que podrían serlo; en un
 * complemento, el de cada pago) y sus pagos. Desde aquí se liga, se crea el movimiento, se suelta,
 * se ignora y se corrige el sentido. Cualquier miembro lo ve; las acciones son de quien captura.
 */
export function CfdiDetailPage() {
  const { id = "" } = useParams();
  const space = useCurrentSpace();
  const load = useCallback(() => fetchCfdi(space.id, id), [space.id, id]);
  const data = useLoad(load);
  const options = useLedgerOptions(space.id);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const [notices, setNotices] = useState<string[]>([]);
  const submit = useSubmit();
  const canCapture = space.role !== "viewer";

  /** Recibe el detalle como quedó después de una acción, con sus avisos si los trae. */
  const handleSaved = (detail: CfdiDetail, text: string) => {
    data.replace(detail);
    setDialog(null);
    setMessage(text);
    setNotices(detail.notices ?? []);
  };

  /** Corre una acción sobre el CFDI y muestra el detalle como quedó. */
  const act = (task: () => Promise<CfdiDetail>, text: string) => {
    void submit.run(async () => {
      handleSaved(await task(), text);
    });
  };

  /** Pregunta antes de soltar una liga manual de la factura. */
  const askUnlinkInvoice = (link: CfdiLinkView) => {
    setDialog({
      kind: "unlink",
      input: { link_id: link.id },
      explanation:
        "El movimiento no cambia; lo que aplicaba vuelve al saldo de la factura y queda libre en el movimiento.",
    });
  };

  /** Pregunta antes de soltar el movimiento de un pago del complemento. */
  const askUnlinkPayment = (payment: CfdiPaymentGroup) => {
    setDialog({
      kind: "unlink",
      input: { payment_number: payment.number },
      explanation:
        "El movimiento no cambia y las facturas siguen pagadas por el complemento; solo dejan de estar ligadas a ese movimiento.",
    });
  };

  if (data.data === null) {
    return (
      <div className="page">
        <p>
          <Link to="/cfdi">← CFDI</Link>
        </p>
        {data.error !== null ? (
          <ErrorState
            message={data.error.message}
            onRetry={data.reload}
          />
        ) : (
          <Loading />
        )}
      </div>
    );
  }
  const document = data.data;
  const amount = cfdiAmount(document);
  const counterpart = cfdiCounterpart(document);
  const type = document.expected_type;
  const otherDirection: CfdiDirection = document.direction === "issued" ? "received" : "issued";

  return (
    <div className="page">
      <p>
        <Link to="/cfdi">← CFDI</Link>
      </p>
      <PageHeader
        title={cfdiTitle(document)}
        lead={counterpart.name}
      />
      {message !== null && <Notice tone="success">{message}</Notice>}
      {notices.map((notice) => (
        <Notice key={notice}>{notice}</Notice>
      ))}
      {submit.error !== null && dialog?.kind !== "create" && dialog?.kind !== "search" && (
        <Notice tone="error">{submit.error.message}</Notice>
      )}
      {document.warnings.map((warning) => (
        <Notice
          key={warning}
          tone="warning"
        >
          {warning}
        </Notice>
      ))}
      <Card>
        <div className="stack">
          <div className="cluster cluster--tight">
            <p className="amount-large">
              <Money
                cents={amount.cents}
                currency={amount.currency}
                baseCurrency={space.base_currency}
              />
            </p>
            <Badge tone={CFDI_STATUS_TONES[document.status]}>{cfdiStatusLabel(document)}</Badge>
          </div>
          <CfdiFacts
            spaceId={space.id}
            document={document}
          />
          {canCapture && document.direction !== null && document.linked_transactions === 0 && (
            <p className="muted">
              ¿El sentido está mal?{" "}
              <button
                type="button"
                className="link-button"
                onClick={() => setDialog({ kind: "direction" })}
              >
                Cambiarlo a {otherDirection === "issued" ? "emitido" : "recibido"}
              </button>
            </p>
          )}
        </div>
      </Card>
      {document.direction === null && (
        <CfdiDirectionCard
          canCapture={canCapture}
          isOwner={space.role === "owner"}
          busy={submit.busy}
          onAnswer={(direction) =>
            act(
              () => setCfdiDirection(space.id, document.id, direction),
              direction === "issued" ? "Quedó como emitido." : "Quedó como recibido.",
            )
          }
        />
      )}
      {document.kind === "P" ? (
        <CfdiPaymentGroupsCard
          document={document}
          baseCurrency={space.base_currency}
          canCapture={canCapture}
          busy={submit.busy}
          actions={{
            link: (payment, transaction) =>
              act(
                () =>
                  linkCfdi(space.id, document.id, {
                    transaction_id: transaction.id,
                    payment_number: payment.number,
                  }),
                "El pago quedó ligado al movimiento con todas sus facturas.",
              ),
            create: (payment) => setDialog({ kind: "create", payment }),
            searchOther: (payment) => setDialog({ kind: "search", payment }),
            unlink: askUnlinkPayment,
            ignore: () => act(() => ignoreCfdi(space.id, document.id), "El CFDI quedó ignorado."),
            restore: () =>
              act(() => restoreCfdi(space.id, document.id), "El CFDI volvió a pendiente."),
          }}
        />
      ) : (
        <CfdiInvoiceCard
          document={document}
          baseCurrency={space.base_currency}
          canCapture={canCapture}
          busy={submit.busy}
          actions={{
            link: (transaction) =>
              act(
                () => linkCfdi(space.id, document.id, { transaction_id: transaction.id }),
                "La factura quedó ligada al movimiento.",
              ),
            create: () => setDialog({ kind: "create" }),
            searchOther: () => setDialog({ kind: "search" }),
            unlink: askUnlinkInvoice,
            ignore: () => act(() => ignoreCfdi(space.id, document.id), "El CFDI quedó ignorado."),
            restore: () =>
              act(() => restoreCfdi(space.id, document.id), "El CFDI volvió a pendiente."),
          }}
        />
      )}
      <CfdiPaymentsCard document={document} />
      {dialog?.kind === "create" && type !== "" && options.data !== null && (
        <CfdiTransactionDialog
          spaceId={space.id}
          document={document}
          type={type}
          options={options.data}
          payment={dialog.payment}
          onClose={() => setDialog(null)}
          onSaved={(detail) => handleSaved(detail, "El movimiento quedó creado y ligado al CFDI.")}
        />
      )}
      {dialog?.kind === "search" && type !== "" && (
        <LinkOtherDialog
          spaceId={space.id}
          document={document}
          type={type}
          baseCurrency={space.base_currency}
          payment={dialog.payment}
          onClose={() => setDialog(null)}
          onLinked={(detail) => handleSaved(detail, "El CFDI quedó ligado al movimiento.")}
        />
      )}
      {dialog?.kind === "unlink" && (
        <ConfirmDialog
          title="¿Soltar el movimiento?"
          confirmLabel="Soltar"
          busy={submit.busy}
          error={submit.error?.message ?? null}
          onConfirm={() => {
            const input = dialog.input;
            act(() => unlinkCfdi(space.id, document.id, input), "Se soltó el movimiento.");
          }}
          onCancel={() => setDialog(null)}
        >
          {dialog.explanation}
        </ConfirmDialog>
      )}
      {dialog?.kind === "direction" && (
        <ConfirmDialog
          title="¿Cambiar el sentido?"
          confirmLabel={otherDirection === "issued" ? "Es emitido" : "Es recibido"}
          busy={submit.busy}
          error={submit.error?.message ?? null}
          onConfirm={() =>
            act(
              () => setCfdiDirection(space.id, document.id, otherDirection),
              otherDirection === "issued" ? "Quedó como emitido." : "Quedó como recibido.",
            )
          }
          onCancel={() => setDialog(null)}
        >
          Cambia en qué total cuenta y qué tipo de movimiento le toca.
        </ConfirmDialog>
      )}
    </div>
  );
}

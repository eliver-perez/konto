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
  CFDI_STATUS_LABELS,
  CFDI_STATUS_TONES,
  cfdiAmount,
  cfdiCounterpart,
  cfdiTitle,
} from "../../lib/cfdiLabels";
import type { CfdiDetail, CfdiDirection } from "../../lib/cfdiTypes";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { CfdiDirectionCard } from "./CfdiDirectionCard";
import { CfdiFacts } from "./CfdiFacts";
import { CfdiLinkCard } from "./CfdiLinkCard";
import { CfdiPaymentsCard } from "./CfdiPaymentsCard";
import { CfdiTransactionDialog } from "./CfdiTransactionDialog";
import { LinkOtherDialog } from "./LinkOtherDialog";

/** Diálogo abierto en la pantalla. */
type OpenDialog = "create" | "search" | "unlink" | "direction" | null;

/**
 * Detalle de un CFDI (sección 11): sus datos y el XML, la pregunta de sentido si no la tiene, el
 * movimiento ligado o los que podrían serlo, y sus pagos. Desde aquí se liga, se crea el
 * movimiento, se suelta, se ignora y se corrige el sentido. Cualquier miembro lo ve; las acciones
 * son de quien captura.
 */
export function CfdiDetailPage() {
  const { id = "" } = useParams();
  const space = useCurrentSpace();
  const load = useCallback(() => fetchCfdi(space.id, id), [space.id, id]);
  const data = useLoad(load);
  const options = useLedgerOptions(space.id);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();
  const canCapture = space.role !== "viewer";

  /** Corre una acción sobre el CFDI y muestra el detalle como quedó. */
  const act = (task: () => Promise<CfdiDetail>, text: string) => {
    void submit.run(async () => {
      const detail = await task();
      data.replace(detail);
      setDialog(null);
      setMessage(text);
    });
  };

  /** Recibe el detalle de un diálogo que ya guardó. */
  const handleSaved = (detail: CfdiDetail, text: string) => {
    data.replace(detail);
    setDialog(null);
    setMessage(text);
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
      {submit.error !== null && dialog !== "create" && dialog !== "search" && (
        <Notice tone="error">{submit.error.message}</Notice>
      )}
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
            <Badge tone={CFDI_STATUS_TONES[document.status]}>
              {CFDI_STATUS_LABELS[document.status]}
            </Badge>
          </div>
          <CfdiFacts
            spaceId={space.id}
            document={document}
          />
          {canCapture && document.direction !== null && document.transaction === null && (
            <p className="muted">
              ¿El sentido está mal?{" "}
              <button
                type="button"
                className="link-button"
                onClick={() => setDialog("direction")}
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
      <CfdiLinkCard
        document={document}
        baseCurrency={space.base_currency}
        canCapture={canCapture}
        busy={submit.busy}
        actions={{
          link: (transaction) =>
            act(
              () => linkCfdi(space.id, document.id, transaction.id),
              "El CFDI quedó ligado al movimiento.",
            ),
          create: () => setDialog("create"),
          searchOther: () => setDialog("search"),
          unlink: () => setDialog("unlink"),
          ignore: () => act(() => ignoreCfdi(space.id, document.id), "El CFDI quedó ignorado."),
          restore: () =>
            act(() => restoreCfdi(space.id, document.id), "El CFDI volvió a pendiente."),
        }}
      />
      <CfdiPaymentsCard document={document} />
      {dialog === "create" && type !== "" && options.data !== null && (
        <CfdiTransactionDialog
          spaceId={space.id}
          document={document}
          type={type}
          options={options.data}
          onClose={() => setDialog(null)}
          onSaved={(detail) => handleSaved(detail, "El movimiento quedó creado y ligado al CFDI.")}
        />
      )}
      {dialog === "search" && type !== "" && (
        <LinkOtherDialog
          spaceId={space.id}
          document={document}
          type={type}
          baseCurrency={space.base_currency}
          onClose={() => setDialog(null)}
          onLinked={(detail) => handleSaved(detail, "El CFDI quedó ligado al movimiento.")}
        />
      )}
      {dialog === "unlink" && (
        <ConfirmDialog
          title="¿Soltar el movimiento?"
          confirmLabel="Soltar"
          busy={submit.busy}
          error={submit.error?.message ?? null}
          onConfirm={() =>
            act(() => unlinkCfdi(space.id, document.id), "El CFDI quedó sin movimiento.")
          }
          onCancel={() => setDialog(null)}
        >
          El movimiento no cambia; el CFDI vuelve a pendiente para ligarlo con otro.
        </ConfirmDialog>
      )}
      {dialog === "direction" && (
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

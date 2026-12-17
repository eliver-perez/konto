import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { Notice } from "../../components/Notice";
import type { CfdiDetail } from "../../lib/cfdiTypes";
import { CfdiIgnoredCard } from "./CfdiIgnoredCard";
import { type CfdiPaymentActions, CfdiPaymentGroupItem } from "./CfdiPaymentGroupItem";

/** Propiedades de CfdiPaymentGroupsCard. */
interface CfdiPaymentGroupsCardProps {
  document: CfdiDetail;
  baseCurrency: string;
  canCapture: boolean;
  busy: boolean;
  actions: CfdiPaymentActions & { ignore: () => void; restore: () => void };
}

/**
 * Los pagos de un complemento y sus movimientos (paso 4 del prompt de la etapa 8). Cada pago se
 * liga con un movimiento y eso liga, en un paso, todas las facturas que paga. Si los importes del
 * complemento no cuadran, lo dice y no se liga. Sin movimientos ligados, se puede ignorar (por
 * ejemplo, si se canceló ante el SAT).
 */
export function CfdiPaymentGroupsCard({
  document,
  baseCurrency,
  canCapture,
  busy,
  actions,
}: CfdiPaymentGroupsCardProps) {
  if (document.status === "ignored") {
    return (
      <CfdiIgnoredCard
        canCapture={canCapture}
        busy={busy}
        onRestore={actions.restore}
      />
    );
  }
  const type = document.expected_type;
  return (
    <Card title="Movimientos de los pagos">
      <div className="stack">
        {document.payment_error !== null && (
          <Notice
            tone="error"
            title="Los importes del complemento no cuadran"
          >
            {document.payment_error} No se aplica a sus facturas ni se liga.
          </Notice>
        )}
        {document.payment_groups.length === 0 ? (
          <p className="muted">El complemento no trae pagos.</p>
        ) : type === "" ? (
          <p className="muted">Di primero si lo emitiste o lo recibiste para ligar sus pagos.</p>
        ) : (
          <ul
            className="upload-results"
            aria-label="Pagos"
          >
            {document.payment_groups.map((payment) => (
              <CfdiPaymentGroupItem
                key={payment.number}
                payment={payment}
                numbered={document.payment_groups.length > 1}
                type={type}
                baseCurrency={baseCurrency}
                canCapture={canCapture}
                busy={busy}
                actions={actions}
              />
            ))}
          </ul>
        )}
        {canCapture && document.linked_transactions === 0 && (
          <div className="cluster">
            <Button
              variant="secondary"
              disabled={busy}
              onClick={actions.ignore}
            >
              Ignorar
            </Button>
          </div>
        )}
      </div>
    </Card>
  );
}
